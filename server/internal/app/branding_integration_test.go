package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/store"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 180, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// getPublic fetches a path without credentials.
func getPublic(t *testing.T, base, path string) (*http.Response, []byte) {
	t.Helper()
	res, err := http.Get(base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, body
}

func TestBranding(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	createUser(t, a, "boss", "user")
	createUser(t, a, "ulla", "user")
	managers, err := a.Store.CreateRole(ctx, store.RoleInput{Name: "Server Manager", Permissions: 1 << 1, Position: 600})
	if err != nil {
		t.Fatal(err)
	}
	bossUser, err := a.Store.GetUserByLogin(ctx, "boss")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.AddUserRole(ctx, bossUser.ID, managers.ID, nil); err != nil {
		t.Fatal(err)
	}
	boss, _ := login(t, base, "boss")
	ulla, _ := login(t, base, "ulla")
	ws, ready := dialWS(t, base, ulla.token)
	if server := ready.D["server"].(map[string]any); server["icon_url"] != nil || server["name"] != "Helium" {
		t.Fatalf("unexpected server in ready: %v", server)
	}

	// --- Server icon: MANAGE_SERVER only, public and cacheable.
	ulla.expect(ulla.upload("/api/admin/branding/icon", "icon.png", testPNG(t, 64, 64)), 403, "member sets icon")
	boss.expect(boss.upload("/api/admin/branding/icon", "icon.txt", []byte("not an image at all")), 422, "text as icon")
	r := boss.expect(boss.upload("/api/admin/branding/icon", "icon.png", testPNG(t, 1024, 512)), 200, "set icon")
	iconURL := str(r.body, "icon_url")
	if !strings.HasPrefix(iconURL, "/api/branding/icon/") {
		t.Fatalf("unexpected icon url %q", iconURL)
	}
	if ev := ws.waitFor("server.update"); ev.D["icon_url"] != iconURL || ev.D["name"] != "Helium" {
		t.Fatalf("unexpected server.update: %v", ev.D)
	}
	res, body := getPublic(t, base, iconURL)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/webp" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("icon: %d %v", res.StatusCode, res.Header)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(body)); err != nil || format != "webp" || cfg.Width != 512 || cfg.Height != 256 {
		t.Fatalf("icon image: %v %s %+v", err, format, cfg)
	}
	if r = ulla.expect(ulla.do("GET", "/api/auth/config", nil), 200, "auth config"); str(r.body, "server_icon_url") != iconURL {
		t.Fatalf("auth config icon: %v", r.body["server_icon_url"])
	}

	// Replacing the icon retires the old file.
	r = boss.expect(boss.upload("/api/admin/branding/icon", "icon.png", testPNG(t, 64, 64)), 200, "replace icon")
	newIcon := str(r.body, "icon_url")
	if newIcon == iconURL {
		t.Fatal("icon url did not change")
	}
	ws.waitFor("server.update")
	if res, _ = getPublic(t, base, iconURL); res.StatusCode != 404 {
		t.Fatalf("old icon still served: %d", res.StatusCode)
	}
	oldID := strings.TrimPrefix(iconURL, "/api/branding/icon/")
	if _, err := a.Store.GetFile(ctx, oldID); err == nil {
		t.Fatal("old icon file not deleted")
	}
	if res, _ = getPublic(t, base, "/api/branding/icon/"+bossUser.ID); res.StatusCode != 404 {
		t.Fatalf("other id served: %d", res.StatusCode)
	}

	// Removing it restores the Helium logo.
	boss.expect(boss.do("DELETE", "/api/admin/branding/icon", nil), 204, "remove icon")
	if ev := ws.waitFor("server.update"); ev.D["icon_url"] != nil {
		t.Fatalf("icon still set: %v", ev.D)
	}
	if res, _ = getPublic(t, base, newIcon); res.StatusCode != 404 {
		t.Fatalf("removed icon still served: %d", res.StatusCode)
	}

	// Renaming the server reaches connected members right away.
	boss.expect(boss.do("PATCH", "/api/admin/settings", map[string]any{"server.name": "Gilde"}), 200, "rename server")
	if ev := ws.waitFor("server.update"); ev.D["name"] != "Gilde" {
		t.Fatalf("unexpected server.update: %v", ev.D)
	}

	// --- Dashboard banners.
	r = ulla.expect(ulla.do("GET", "/api/banners", nil), 200, "list banners")
	if list := r.body["banners"].([]any); len(list) != 0 || r.body["interval_seconds"] != float64(6) {
		t.Fatalf("unexpected banners: %v", r.body)
	}
	create := func(c *client, title, text, link string, data []byte) resp {
		q := url.Values{}
		for k, v := range map[string]string{"title": title, "text": text, "link_url": link} {
			if v != "" {
				q.Set(k, v)
			}
		}
		return c.upload("/api/admin/banners?"+q.Encode(), "banner.png", data)
	}
	ulla.expect(create(ulla, "", "", "", testPNG(t, 300, 100)), 403, "member creates banner")
	for _, link := range []string{"javascript:alert(1)", "//evil.example", "ftp://example.com/x", "/a b", "https://user:pw@example.com/"} {
		if r = boss.expect(create(boss, "", "", link, testPNG(t, 300, 100)), 422, "bad link "+link); str(r.body, "field") != "link_url" {
			t.Fatalf("bad link %q: %v", link, r.body)
		}
	}
	boss.expect(create(boss, strings.Repeat("x", 81), "", "", testPNG(t, 300, 100)), 422, "long title")
	boss.expect(create(boss, "", "", "", []byte("%PDF-1.7 not an image")), 422, "pdf banner")

	r = boss.expect(create(boss, "  Raid night  ", "Friday 20:00\nBring flasks", "/events", testPNG(t, 3000, 1000)), 201, "create banner")
	first := r.body
	if first["title"] != "Raid night" || first["text"] != "Friday 20:00\nBring flasks" || first["link_url"] != "/events" ||
		first["width"] != float64(2400) || first["height"] != float64(800) || !strings.HasPrefix(str(first, "image_url"), "/api/files/") {
		t.Fatalf("unexpected banner: %v", first)
	}
	if ev := ws.waitFor("banners.update"); len(ev.D["banners"].([]any)) != 1 {
		t.Fatalf("unexpected banners.update: %v", ev.D)
	}
	r = boss.expect(create(boss, "", "", "https://example.com/news?a=1", testPNG(t, 600, 200)), 201, "second banner")
	second := r.body
	if second["title"] != nil || second["link_url"] != "https://example.com/news?a=1" {
		t.Fatalf("unexpected banner: %v", second)
	}
	ws.waitFor("banners.update")

	// Edit the caption, swap the image, reorder.
	r = boss.expect(boss.do("PATCH", "/api/admin/banners/"+str(second, "id"), map[string]any{"title": "News", "text": "", "link_url": nil}), 200, "edit banner")
	if r.body["title"] != "News" || r.body["text"] != nil || r.body["link_url"] != nil {
		t.Fatalf("unexpected edit: %v", r.body)
	}
	ulla.expect(ulla.do("PATCH", "/api/admin/banners/"+str(second, "id"), map[string]any{"title": "x"}), 403, "member edits banner")
	r = boss.expect(boss.upload("/api/admin/banners/"+str(second, "id")+"/image", "b.png", testPNG(t, 900, 300)), 200, "replace image")
	if r.body["width"] != float64(900) || r.body["image_url"] == second["image_url"] {
		t.Fatalf("image not replaced: %v", r.body)
	}
	boss.expect(boss.do("PUT", "/api/admin/banners/order", map[string]any{"ids": []string{str(second, "id")}}), 422, "order misses a banner")
	boss.expect(boss.do("PUT", "/api/admin/banners/order", map[string]any{"ids": []string{str(second, "id"), str(second, "id")}}), 422, "order repeats a banner")
	r = boss.expect(boss.do("PUT", "/api/admin/banners/order", map[string]any{"ids": []string{str(second, "id"), str(first, "id")}}), 200, "reorder")
	if list := r.body["banners"].([]any); list[0].(map[string]any)["id"] != second["id"] {
		t.Fatalf("order not applied: %v", list)
	}

	// Slide interval.
	boss.expect(boss.do("PATCH", "/api/admin/settings", map[string]any{"dashboard.banner_interval_seconds": 2}), 422, "interval too short")
	boss.expect(boss.do("PATCH", "/api/admin/settings", map[string]any{"dashboard.banner_interval_seconds": 0}), 200, "autoplay off")
	// Earlier changes are still queued; the last update carries the interval.
	for ws.waitFor("banners.update").D["interval_seconds"] != float64(0) {
	}

	// The limit holds.
	firstBanner, err := a.Store.GetBanner(ctx, str(first, "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.CreateBanner(ctx, firstBanner.FileID, store.BannerText{}, bossUser.ID, 2); err != store.ErrBannerLimit {
		t.Fatalf("limit not enforced: %v", err)
	}

	// Delete.
	boss.expect(boss.do("DELETE", "/api/admin/banners/"+str(first, "id"), nil), 204, "delete banner")
	boss.expect(boss.do("DELETE", "/api/admin/banners/"+str(first, "id"), nil), 404, "delete twice")
	if _, err := a.Store.GetFile(ctx, firstBanner.FileID); err == nil {
		t.Fatal("banner file not deleted")
	}
	r = ulla.expect(ulla.do("GET", "/api/banners", nil), 200, "list banners")
	if list := r.body["banners"].([]any); len(list) != 1 || r.body["interval_seconds"] != float64(0) {
		t.Fatalf("unexpected banners: %v", r.body)
	}
}
