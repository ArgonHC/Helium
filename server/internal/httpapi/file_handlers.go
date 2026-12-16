package httpapi

import (
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

type fileView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	MimeType  string     `json:"mime_type"`
	Size      int64      `json:"size"`
	Width     *int       `json:"width,omitempty"`
	Height    *int       `json:"height,omitempty"`
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (a *API) viewFile(f *store.File) fileView {
	return fileView{ID: f.ID, Name: f.OriginalName, MimeType: f.MimeType, Size: f.SizeBytes,
		Width: f.Width, Height: f.Height, URL: a.Files.URL(f.ID), ExpiresAt: f.ExpiresAt}
}

// filePart returns the first multipart part named "file".
func (a *API) filePart(w http.ResponseWriter, r *http.Request, limit int64) (io.Reader, string, error) {
	// Large uploads on slow links need more than the server-wide timeout.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(30 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(31 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", apperr.BadRequest("invalid_multipart", "Expected a multipart/form-data body with a file field.")
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, "", apperr.Invalid("file", "The file field is missing.")
		}
		if err != nil {
			return nil, "", apperr.BadRequest("invalid_multipart", "The multipart body is invalid.")
		}
		if part.FormName() == "file" {
			return part, part.FileName(), nil
		}
		_ = part.Close()
	}
}

func (a *API) uploadFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	if !a.subject(r).Base().Has(rbac.AttachFiles) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	limit := a.Settings.Int(ctx, settings.UploadsMaxFileBytes, 100<<20)
	body, name, err := a.filePart(w, r, limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeAttachment, Name: name, Body: body})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.viewFile(f))
}

// downloadFile serves a file by signed URL. The signature is the
// capability: links are only handed out to users who can see the message.
func (a *API) downloadFile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	if !a.Files.VerifyURL(id, q.Get("exp"), q.Get("sig")) {
		a.fail(w, r, apperr.Forbidden("invalid_signature", "The link has expired."))
		return
	}
	f, err := a.Store.GetFile(r.Context(), id)
	if err != nil || f.ScanStatus == "infected" {
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	blob, err := a.Files.Open(f)
	if err != nil {
		a.Log.Error("open file", "file", id, "error", err)
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	defer blob.Close()

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(30 * time.Minute))
	h := w.Header()
	h.Set("Content-Type", f.MimeType)
	disposition := "attachment"
	if files.Inline(f.MimeType) {
		disposition = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.OriginalName}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=3600, immutable")
	h.Set("ETag", `"`+hex.EncodeToString(f.SHA256[:16])+`"`)
	http.ServeContent(w, r, "", blob.ModTime, blob)
}

func (a *API) setAvatar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, 10<<20)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeAvatar, Name: "avatar", Body: body})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.Store.SetAvatar(ctx, u.ID, &f.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "user.avatar_changed", Outcome: audit.Success, TargetType: "user", TargetID: u.ID})
	a.Hub.UserChanged(ctx, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"avatar_file_id": f.ID, "avatar_url": a.Files.URL(f.ID)})
}

func (a *API) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	if _, err := a.Store.SetAvatar(ctx, u.ID, nil); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.UserChanged(ctx, u.ID)
	noContent(w)
}
