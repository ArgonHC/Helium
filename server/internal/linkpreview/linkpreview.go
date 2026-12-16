// Package linkpreview fetches OpenGraph metadata for links in messages.
// Requests go through netguard (no internal addresses), images are
// re-hosted as files so that clients never contact third parties.
package linkpreview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/netguard"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const (
	maxHTMLBytes  = 1 << 20
	maxImageBytes = 5 << 20
	okTTL         = 24 * time.Hour
	errorTTL      = time.Hour
)

// Service resolves previews.
type Service struct {
	store    *store.Store
	files    *files.Service
	settings *settings.Service
	limiter  *ratelimit.Limiter
	client   *http.Client
	log      *slog.Logger
}

// New creates the service.
func New(st *store.Store, f *files.Service, set *settings.Service, l *ratelimit.Limiter, log *slog.Logger) *Service {
	return &Service{
		store: st, files: f, settings: set, limiter: l, log: log,
		client: netguard.NewClient(netguard.Options{
			Timeout: 8 * time.Second, MaxRedirects: 3,
			UserAgent: "Mozilla/5.0 (compatible; HeliumLinkPreview/1.0; +https://github.com/ArgonHC/Helium)",
		}),
	}
}

// Hash returns the cache key of a URL.
func Hash(u string) []byte {
	h := sha256.Sum256([]byte(u))
	return h[:]
}

// Attach resolves the URLs and attaches successful previews to a message.
func (s *Service) Attach(ctx context.Context, messageID string, urls []string) bool {
	if !s.settings.Bool(ctx, settings.LinkPreviewsEnabled, false) {
		return false
	}
	var hashes [][]byte
	for _, raw := range urls {
		u, ok := normalize(raw)
		if !ok {
			continue
		}
		p, err := s.Resolve(ctx, u)
		if err != nil {
			s.log.Debug("link preview failed", "error", err)
			continue
		}
		if p.Status == "ok" {
			hashes = append(hashes, p.URLHash)
		}
	}
	if len(hashes) == 0 {
		return false
	}
	if err := s.store.AttachLinkPreviews(ctx, messageID, hashes); err != nil {
		s.log.Error("attach link previews", "error", err)
		return false
	}
	return true
}

func normalize(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	s := u.String()
	return s, len(s) <= 2048
}

// Resolve returns a cached preview or fetches a new one.
func (s *Service) Resolve(ctx context.Context, u string) (*store.LinkPreview, error) {
	hash := Hash(u)
	if p, err := s.store.GetLinkPreview(ctx, hash); err == nil {
		return p, nil
	}
	if ok, _, err := s.limiter.Allow(ctx, "linkpreview", ratelimit.LinkPreview); err == nil && !ok {
		return nil, context.DeadlineExceeded
	}
	p := s.fetch(ctx, u)
	p.URLHash, p.URL = hash, u
	ttl := okTTL
	if p.Status != "ok" {
		ttl = errorTTL
	}
	p.ExpiresAt = time.Now().Add(ttl)
	if err := s.store.PutLinkPreview(ctx, *p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) get(ctx context.Context, u, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "en;q=0.9, *;q=0.5")
	return s.client.Do(req)
}

func (s *Service) fetch(ctx context.Context, u string) *store.LinkPreview {
	p := &store.LinkPreview{Status: "error"}
	resp, err := s.get(ctx, u, "text/html,application/xhtml+xml;q=0.9,image/*;q=0.8")
	if err != nil {
		if strings.Contains(err.Error(), netguard.ErrForbiddenAddress.Error()) {
			p.Status = "blocked"
		}
		return p
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return p
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch {
	case strings.HasPrefix(ct, "image/"):
		if id := s.storeImage(ctx, resp.Body); id != nil {
			p.Status, p.ImageFileID = "ok", id
			p.Title = clip(lastSegment(resp.Request.URL), 300)
		} else {
			p.Status = "no_metadata"
		}
		return p
	case ct == "text/html" || ct == "application/xhtml+xml":
	default:
		p.Status = "no_metadata"
		return p
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTMLBytes))
	if err != nil {
		return p
	}
	meta := parse(body, resp.Header.Get("Content-Type"))
	if meta.title == "" && meta.description == "" {
		p.Status = "no_metadata"
		return p
	}
	p.Status = "ok"
	p.Title = clip(meta.title, 300)
	p.Description = clip(meta.description, 1000)
	p.SiteName = clip(meta.siteName, 100)
	if meta.image != "" {
		if img, err := resp.Request.URL.Parse(meta.image); err == nil && (img.Scheme == "https" || img.Scheme == "http") {
			if r, err := s.get(ctx, img.String(), "image/*"); err == nil {
				if r.StatusCode == http.StatusOK {
					p.ImageFileID = s.storeImage(ctx, r.Body)
				}
				r.Body.Close()
			}
		}
	}
	return p
}

// storeImage stores a raster image (JPEG, PNG, GIF, WebP) as a file.
func (s *Service) storeImage(ctx context.Context, r io.Reader) *string {
	data, err := io.ReadAll(io.LimitReader(r, maxImageBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxImageBytes {
		return nil
	}
	switch mimetype.Detect(data).String() {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return nil
	}
	f, err := s.files.Upload(ctx, files.UploadInput{
		Purpose: files.PurposeLinkPreview, Name: "preview", Body: bytes.NewReader(data), SkipQuota: true, MaxBytes: maxImageBytes,
	})
	if err != nil {
		return nil
	}
	return &f.ID
}

type metadata struct {
	title, description, siteName, image string
}

// parse extracts OpenGraph / Twitter / HTML metadata from the document head.
func parse(body []byte, contentType string) metadata {
	var m metadata
	var docTitle, metaDesc string
	r, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		r = bytes.NewReader(body)
	}
	z := html.NewTokenizer(r)
	inTitle := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			goto done
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if tag == "body" {
				goto done
			}
			if tag == "title" {
				inTitle = true
				continue
			}
			if tag != "meta" || !hasAttr {
				continue
			}
			var prop, content string
			for {
				k, v, more := z.TagAttr()
				switch strings.ToLower(string(k)) {
				case "property", "name":
					prop = strings.ToLower(string(v))
				case "content":
					content = strings.TrimSpace(string(v))
				}
				if !more {
					break
				}
			}
			switch prop {
			case "og:title":
				m.title = content
			case "twitter:title":
				if m.title == "" {
					m.title = content
				}
			case "og:description":
				m.description = content
			case "twitter:description":
				if m.description == "" {
					m.description = content
				}
			case "description":
				metaDesc = content
			case "og:site_name":
				m.siteName = content
			case "og:image", "og:image:url", "og:image:secure_url":
				if m.image == "" {
					m.image = content
				}
			case "twitter:image":
				if m.image == "" {
					m.image = content
				}
			}
		case html.TextToken:
			if inTitle && docTitle == "" {
				docTitle = strings.TrimSpace(string(z.Text()))
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "title":
				inTitle = false
			case "head":
				goto done
			}
		}
	}
done:
	if m.title == "" {
		m.title = docTitle
	}
	if m.description == "" {
		m.description = metaDesc
	}
	m.title = collapse(m.title)
	m.description = collapse(m.description)
	m.siteName = collapse(m.siteName)
	return m
}

func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func clip(s string, n int) *string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	if s == "" {
		return nil
	}
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n-1]) + "…"
	}
	return &s
}

func lastSegment(u *url.URL) string {
	p := strings.TrimSuffix(u.Path, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return u.Host
	}
	if dec, err := url.PathUnescape(p); err == nil {
		return dec
	}
	return p
}
