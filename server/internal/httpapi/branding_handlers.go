package httpapi

import (
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// MaxBanners is the number of banners the dashboard can show.
const MaxBanners = 10

const (
	maxBannerTitle = 80
	maxBannerText  = 200
	maxBannerLink  = 2048
)

// ---------------------------------------------------------------------------
// Server icon
// ---------------------------------------------------------------------------

// serverIcon serves the server icon without authentication: the sign-in
// page and the browser tab show it too. The path carries the file id, so
// the response can be cached for good.
func (a *API) serverIcon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if a.Settings.String(ctx, settings.ServerIconFileID, "") != id {
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	f, err := a.Store.GetFile(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	blob, err := a.Files.Open(f)
	if err != nil {
		a.Log.Error("open server icon", "file", f.ID, "error", err)
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	defer blob.Close()
	h := w.Header()
	h.Set("Content-Type", f.MimeType)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("ETag", `"`+hex.EncodeToString(f.SHA256[:16])+`"`)
	http.ServeContent(w, r, "", blob.ModTime, blob)
}

// adminSetServerIcon replaces the Helium logo with an uploaded image
// (multipart field "file", at most 5 MiB). It is scaled to fit 512x512 and
// stored as WebP.
func (a *API) adminSetServerIcon(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, files.MaxServerIconBytes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeServerIcon, Name: "server-icon", Body: body, SkipQuota: true})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.Store.SetServerIcon(ctx, &f.ID, &u.ID); err != nil {
		_ = a.Store.MarkFileDeleted(ctx, f.ID)
		a.fail(w, r, err)
		return
	}
	a.Settings.Invalidate()
	a.Audit.Log(ctx, audit.Event{Action: "server.icon_changed", Outcome: audit.Success, TargetType: "settings", TargetID: settings.ServerIconFileID})
	a.Hub.ServerChanged(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"icon_url": realtime.ServerIconURL(f.ID)})
}

// adminDeleteServerIcon restores the Helium logo.
func (a *API) adminDeleteServerIcon(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	prev, err := a.Store.SetServerIcon(ctx, nil, &u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Settings.Invalidate()
	if prev != "" {
		a.Audit.Log(ctx, audit.Event{Action: "server.icon_removed", Outcome: audit.Success, TargetType: "settings", TargetID: settings.ServerIconFileID})
		a.Hub.ServerChanged(ctx)
	}
	noContent(w)
}

// ---------------------------------------------------------------------------
// Dashboard banners
// ---------------------------------------------------------------------------

func (a *API) listBanners(w http.ResponseWriter, r *http.Request) {
	v, err := a.Hub.Banners(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func bannerView(a *API, b *store.Banner) realtime.BannerView {
	return realtime.BannerView{
		ID: b.ID, ImageURL: a.Files.URL(b.FileID), Width: b.Width, Height: b.Height,
		Title: b.Title, Text: b.Body, LinkURL: b.LinkURL,
	}
}

// bannerText validates the caption and link of a banner. Empty values mean
// none.
func bannerText(title, text, link string) (store.BannerText, error) {
	var out store.BannerText
	clean := func(field, v string, maxLen int, multiline bool) (*string, error) {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, nil
		}
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > maxLen {
			return nil, apperr.Invalid(field, "The text is too long.")
		}
		for _, r := range v {
			if (unicode.IsControl(r) && !(multiline && r == '\n')) || unicode.Is(unicode.Cf, r) && r != '\u200d' {
				return nil, apperr.Invalid(field, "The text contains invalid characters.")
			}
		}
		return &v, nil
	}
	var err error
	if out.Title, err = clean("title", title, maxBannerTitle, false); err != nil {
		return out, err
	}
	if out.Body, err = clean("text", text, maxBannerText, true); err != nil {
		return out, err
	}
	if out.LinkURL, err = bannerLink(link); err != nil {
		return out, err
	}
	return out, nil
}

// bannerLink accepts an http(s) URL or a path inside the app ("/events").
func bannerLink(raw string) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	bad := apperr.Invalid("link_url", "Enter an http(s) address or a path that starts with /.")
	if len(raw) > maxBannerLink || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil, bad
	}
	if strings.HasPrefix(raw, "/") {
		if strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "/\\") || strings.Contains(raw, "\\") {
			return nil, bad
		}
		if _, err := url.Parse(raw); err != nil {
			return nil, bad
		}
		return &raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return nil, bad
	}
	s := u.String()
	return &s, nil
}

// adminCreateBanner uploads a banner image (multipart field "file", at most
// 15 MiB) with optional ?title=, ?text= and ?link_url=.
func (a *API) adminCreateBanner(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	q := r.URL.Query()
	text, err := bannerText(q.Get("title"), q.Get("text"), q.Get("link_url"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, files.MaxBannerBytes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeBanner, Name: "banner", Body: body, SkipQuota: true})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	b, err := a.Store.CreateBanner(ctx, f.ID, text, u.ID, MaxBanners)
	if err != nil {
		_ = a.Store.MarkFileDeleted(ctx, f.ID)
		if errors.Is(err, store.ErrBannerLimit) {
			err = apperr.BadRequest("banner_limit", "The dashboard already has the maximum number of banners.")
		}
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "banner.created", Outcome: audit.Success, TargetType: "banner", TargetID: b.ID})
	a.Hub.BannersChanged(ctx)
	writeJSON(w, http.StatusCreated, bannerView(a, b))
}

// adminUpdateBanner replaces the caption and link of a banner.
func (a *API) adminUpdateBanner(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Title   *string `json:"title"`
		Text    *string `json:"text"`
		LinkURL *string `json:"link_url"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	text, err := bannerText(str(req.Title), str(req.Text), str(req.LinkURL))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	b, err := a.Store.UpdateBanner(ctx, id, text)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "banner.updated", Outcome: audit.Success, TargetType: "banner", TargetID: b.ID})
	a.Hub.BannersChanged(ctx)
	writeJSON(w, http.StatusOK, bannerView(a, b))
}

// adminReplaceBannerImage swaps the image of a banner (multipart field
// "file").
func (a *API) adminReplaceBannerImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	if _, err := a.Store.GetBanner(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, files.MaxBannerBytes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeBanner, Name: "banner", Body: body, SkipQuota: true})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	b, err := a.Store.ReplaceBannerImage(ctx, id, f.ID)
	if err != nil {
		_ = a.Store.MarkFileDeleted(ctx, f.ID)
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "banner.updated", Outcome: audit.Success, TargetType: "banner", TargetID: b.ID,
		Metadata: map[string]any{"image": true}})
	a.Hub.BannersChanged(ctx)
	writeJSON(w, http.StatusOK, bannerView(a, b))
}

// adminOrderBanners stores the display order; ids must list every banner.
func (a *API) adminOrderBanners(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	bad := apperr.Invalid("ids", "List every banner exactly once.")
	if len(req.IDs) > MaxBanners {
		a.fail(w, r, bad)
		return
	}
	seen := make(map[string]bool, len(req.IDs))
	for i, id := range req.IDs {
		id = strings.ToLower(id)
		if !isUUID(id) || seen[id] {
			a.fail(w, r, bad)
			return
		}
		seen[id] = true
		req.IDs[i] = id
	}
	ctx := r.Context()
	if err := a.Store.SetBannerOrder(ctx, req.IDs); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			err = bad
		}
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "banner.reordered", Outcome: audit.Success, TargetType: "banner"})
	a.Hub.BannersChanged(ctx)
	v, err := a.Hub.Banners(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *API) adminDeleteBanner(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.Store.DeleteBanner(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "banner.deleted", Outcome: audit.Success, TargetType: "banner", TargetID: id})
	a.Hub.BannersChanged(ctx)
	noContent(w)
}
