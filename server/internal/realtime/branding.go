package realtime

import (
	"context"

	"github.com/ArgonHC/Helium/server/internal/settings"
)

// DefaultBannerInterval is the default number of seconds between slides of
// the dashboard banners.
const DefaultBannerInterval = 6

// ServerView describes this server to its members ("server" in the ready
// payload and the server.update event).
type ServerView struct {
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	DefaultLocale string  `json:"default_locale"`
	Version       string  `json:"version"`
	IconURL       *string `json:"icon_url"`
}

// ServerIconURL returns the public, cacheable address of the server icon
// (nil when the server uses the Helium logo). The file id in the path
// changes with every new icon.
func ServerIconURL(fileID string) *string {
	if fileID == "" {
		return nil
	}
	u := "/api/branding/icon/" + fileID
	return &u
}

// ServerView returns the current server description.
func (h *Hub) ServerView(ctx context.Context) ServerView {
	set := h.Settings
	return ServerView{
		Name:          set.String(ctx, settings.ServerName, "Helium"),
		Description:   set.String(ctx, settings.ServerDescription, ""),
		DefaultLocale: set.String(ctx, settings.ServerDefaultLocale, "en"),
		Version:       h.ServerVer,
		IconURL:       ServerIconURL(set.String(ctx, settings.ServerIconFileID, "")),
	}
}

// ServerChanged sends the server description to everyone (after a change
// of the name, description, default language or icon).
func (h *Hub) ServerChanged(ctx context.Context) {
	h.PublishAll("server.update", h.ServerView(ctx))
}

// BannerView is a dashboard banner. The image URL is signed and has to be
// renewed like every file URL.
type BannerView struct {
	ID       string  `json:"id"`
	ImageURL string  `json:"image_url"`
	Width    *int    `json:"width"`
	Height   *int    `json:"height"`
	Title    *string `json:"title"`
	Text     *string `json:"text"`
	LinkURL  *string `json:"link_url"`
}

// BannersView lists the dashboard banners in display order.
type BannersView struct {
	Banners []BannerView `json:"banners"`
	// Seconds between slides (0 = only manually).
	IntervalSeconds int64 `json:"interval_seconds"`
}

// Banners returns the dashboard banners.
func (h *Hub) Banners(ctx context.Context) (BannersView, error) {
	list, err := h.Store.ListBanners(ctx)
	if err != nil {
		return BannersView{}, err
	}
	out := BannersView{
		Banners:         make([]BannerView, len(list)),
		IntervalSeconds: h.Settings.Int(ctx, settings.DashboardBannerInterval, DefaultBannerInterval),
	}
	for i, b := range list {
		out.Banners[i] = BannerView{
			ID: b.ID, ImageURL: h.Files.URL(b.FileID), Width: b.Width, Height: b.Height,
			Title: b.Title, Text: b.Body, LinkURL: b.LinkURL,
		}
	}
	return out, nil
}

// BannersChanged sends the dashboard banners to everyone.
func (h *Hub) BannersChanged(ctx context.Context) {
	v, err := h.Banners(ctx)
	if err != nil {
		h.Log.Warn("load banners", "error", err)
		return
	}
	h.PublishAll("banners.update", v)
}
