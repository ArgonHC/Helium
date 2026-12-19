package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apps/wowforever"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// fakeBlizzard serves the parts of the Blizzard API the app uses.
func fakeBlizzard(t *testing.T, level *atomic.Int32) *httptest.Server {
	t.Helper()
	img := func(c color.RGBA) []byte {
		m := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for x := range 8 {
			for y := range 8 {
				m.Set(x, y, c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, m); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	type char struct {
		name, surname, faction string
		classID                int
		class                  string
	}
	chars := map[string]char{
		"gernhart-reinholzend": {"Gernhart", "Reinholzend", "ALLIANCE", 1, "Warrior"},
		"thrall-durotan":       {"Thrall", "Durotan", "HORDE", 7, "Shaman"},
		"jaina-proudmoore":     {"Jaina", "Proudmoore", "ALLIANCE", 8, "Mage"},
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if id, secret, _ := r.BasicAuth(); id != "helium-client" || secret != "helium-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"fake-token","token_type":"bearer","expires_in":86399}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/render/") {
			w.Header().Set("Content-Type", "image/png")
			shade := uint8(len(r.URL.Path) * 7)
			if strings.Contains(r.URL.Path, "gernhart") {
				shade = uint8(level.Load())
			}
			_, _ = w.Write(img(color.RGBA{shade, 80, 120, 255}))
			return
		}
		if r.Header.Get("Authorization") != "Bearer fake-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/data/wow/media/playable-class/"); ok {
			fmt.Fprintf(w, `{"assets":[{"key":"icon","value":"%s/render/class-%s.png"}]}`, srv.URL, id)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/profile/wow/character/")
		if !ok || r.URL.Query().Get("namespace") != "profile-forever-eu" {
			http.NotFound(w, r)
			return
		}
		slug, sub, _ := strings.Cut(rest, "/")
		c, ok := chars[slug]
		if !ok {
			http.NotFound(w, r)
			return
		}
		switch sub {
		case "":
			lvl := 60
			if slug == "gernhart-reinholzend" {
				lvl = int(level.Load())
			}
			fmt.Fprintf(w, `{"id":%d,"name":%q,"surname":%q,"level":%d,
				"gender":{"type":"MALE","name":{"en_US":"Male","de_DE":"Männlich"}},
				"faction":{"type":%q,"name":{"en_US":"Faction"}},
				"race":{"id":1,"name":{"en_US":"Human","de_DE":"Mensch"}},
				"character_class":{"id":%d,"name":{"en_US":%q}},
				"ruleset":{"id":2,"name":{"en_US":"Normal"}},
				"last_login_timestamp":1765000000000}`, len(slug), c.name, c.surname, lvl, c.faction, c.classID, c.class)
		case "professions":
			_, _ = w.Write([]byte(`{"primaries":[{"profession":{"id":164,"name":{"en_US":"Blacksmithing","de_DE":"Schmiedekunst"}},"skill_points":120,"max_skill_points":150}],
				"secondaries":[{"profession":{"id":185,"name":{"en_US":"Cooking"}},"skill_points":40,"max_skill_points":75}]}`))
		case "character-media":
			fmt.Fprintf(w, `{"assets":[{"key":"avatar","value":"%s/render/%s-avatar.png"},{"key":"main-raw","value":"%s/render/%s-main.png"}]}`,
				srv.URL, slug, srv.URL, slug)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWoWForever(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	var level atomic.Int32
	level.Store(42)
	bz := fakeBlizzard(t, &level)
	a.WoW.Client.HTTP = bz.Client()
	a.WoW.Client.TokenURL = bz.URL + "/token"
	a.WoW.Client.APIURL = func(string) string { return bz.URL }
	a.WoW.Client.MediaHost = func(host string) bool { return host == "127.0.0.1" }

	createUser(t, a, "boss", "user")
	createUser(t, a, "mod", "moderator")
	createUser(t, a, "ulla", "user")
	createUser(t, a, "uwe", "user")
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
	mod, _ := login(t, base, "mod")
	ulla, ullaID := login(t, base, "ulla")
	uwe, _ := login(t, base, "uwe")

	// --- Install: works without credentials, but characters need them.
	boss.expect(boss.do("POST", "/api/admin/apps/"+wowforever.ID+"/install", nil), 201, "install")
	ws, _ := dialWS(t, base, uwe.token)
	add := func(c *client, character string) resp {
		return c.do("POST", "/api/apps/wow-forever/characters", map[string]string{"character": character})
	}
	if r := ulla.expect(add(ulla, "Gernhart Reinholzend"), 503, "no credentials"); str(r.body, "code") != "wow_not_configured" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	settings := map[string]any{"region": "eu", "client_id": "helium-client", "client_secret": "wrong", "max_characters": 2, "show_in_voice": true}
	if r := boss.expect(boss.do("PATCH", "/api/admin/apps/wow-forever", map[string]any{"settings": settings}), 422, "bad secret"); str(r.body, "code") != "wow_credentials_invalid" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	settings["client_secret"] = "helium-secret"
	r := boss.expect(boss.do("PATCH", "/api/admin/apps/wow-forever", map[string]any{"settings": settings}), 200, "configure")
	admin := r.body["app"].(map[string]any)["settings"].(map[string]any)
	if admin["has_client_secret"] != true || admin["client_secret"] != nil || admin["client_id"] != "helium-client" {
		t.Fatalf("unexpected admin settings: %v", admin)
	}
	r = ulla.expect(ulla.do("GET", "/api/apps", nil), 200, "apps")
	for _, it := range r.body["apps"].([]any) {
		if m := it.(map[string]any); m["id"] == "wow-forever" {
			pub := m["settings"].(map[string]any)
			if pub["configured"] != true || pub["client_id"] != nil || pub["client_secret"] != nil {
				t.Fatalf("unexpected public settings: %v", pub)
			}
		}
	}

	// --- Add by armory link: the first character becomes the main.
	r = ulla.expect(add(ulla, "https://worldofwarcraft.blizzard.com/de-de/forever/eu/armory/character/gernhart-reinholzend"), 201, "add")
	gern := r.body["character"].(map[string]any)
	if gern["is_main"] != true || gern["name"] != "Gernhart" || gern["level"] != float64(42) || gern["avatar_url"] == nil ||
		gern["class"].(map[string]any)["id"] != float64(1) || len(gern["professions"].([]any)) != 2 {
		t.Fatalf("unexpected character: %v", gern)
	}
	if race := gern["race"].(map[string]any)["name"].(map[string]any); race["de_DE"] != "Mensch" {
		t.Fatalf("localised names missing: %v", race)
	}
	ev := ws.waitMatch("wow.characters", func(f frame) bool { return f.D["user_id"] == ullaID })
	if main := ev.D["main"].(map[string]any); main["name"] != "Gernhart" || main["faction"] != "ALLIANCE" {
		t.Fatalf("unexpected event: %v", ev.D)
	}
	// The avatar is a signed file; the class icon is public.
	res, err := http.Get(base + str(gern, "avatar_url"))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("avatar: %v %v", res, err)
	}
	res.Body.Close()
	res, err = http.Get(base + "/api/apps/wow-forever/class-icons/1")
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("class icon: %v %v", res, err)
	}
	res.Body.Close()
	if res, _ = http.Get(base + "/api/apps/wow-forever/class-icons/9"); res.StatusCode != 404 {
		t.Fatalf("unknown class icon: %d", res.StatusCode)
	}
	res.Body.Close()

	// --- Errors: unknown, taken, invalid input, limit.
	if r = ulla.expect(add(ulla, "Nobody Here"), 404, "unknown"); str(r.body, "code") != "wow_character_not_found" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = uwe.expect(add(uwe, "gernhart-reinholzend"), 409, "taken"); str(r.body, "code") != "wow_character_taken" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = uwe.expect(add(uwe, "Gernhart"), 422, "no surname"); str(r.body, "field") != "character" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = ulla.expect(add(ulla, "Thrall Durotan"), 201, "second")
	thrall := r.body["character"].(map[string]any)
	if thrall["is_main"] != false {
		t.Fatalf("second character must not be the main: %v", thrall)
	}
	if r = ulla.expect(add(ulla, "Jaina Proudmoore"), 409, "limit"); str(r.body, "code") != "wow_character_limit" {
		t.Fatalf("unexpected error: %v", r.body)
	}

	// --- Main, lists and mains.
	ulla.expect(ulla.do("PUT", "/api/apps/wow-forever/characters/"+str(thrall, "id")+"/main", nil), 204, "set main")
	uwe.expect(uwe.do("PUT", "/api/apps/wow-forever/characters/"+str(thrall, "id")+"/main", nil), 403, "foreign main")
	ws.waitMatch("wow.characters", func(f frame) bool {
		m, _ := f.D["main"].(map[string]any)
		return m != nil && m["name"] == "Thrall"
	})
	r = uwe.expect(uwe.do("GET", "/api/apps/wow-forever/characters?user_id="+ullaID, nil), 200, "list")
	list := r.body["characters"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["name"] != "Thrall" {
		t.Fatalf("main should come first: %v", list)
	}
	r = uwe.expect(uwe.do("GET", "/api/apps/wow-forever/mains", nil), 200, "mains")
	if m := r.body["mains"].(map[string]any)[ullaID].(map[string]any); m["name"] != "Thrall" || m["class"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("unexpected mains: %v", r.body)
	}
	if r = uwe.expect(uwe.do("GET", "/api/apps/wow-forever/characters", nil), 200, "own list"); len(r.body["characters"].([]any)) != 0 {
		t.Fatalf("uwe has no characters: %v", r.body)
	}

	// --- Background refresh picks up changes; a vanished character keeps its data.
	level.Store(43)
	if _, err := a.Pool.Exec(ctx, `UPDATE wow_characters SET checked_at = now() - interval '7 hours'`); err != nil {
		t.Fatal(err)
	}
	var oldAvatar string
	if err := a.Pool.QueryRow(ctx, `SELECT avatar_file_id::text FROM wow_characters WHERE slug = 'gernhart-reinholzend'`).Scan(&oldAvatar); err != nil {
		t.Fatal(err)
	}
	if err := a.WoW.RefreshStale(ctx); err != nil {
		t.Fatal(err)
	}
	r = ulla.expect(ulla.do("GET", "/api/apps/wow-forever/characters", nil), 200, "after refresh")
	for _, it := range r.body["characters"].([]any) {
		c := it.(map[string]any)
		if c["name"] == "Gernhart" && (c["level"] != float64(43) || c["error"] != nil) {
			t.Fatalf("refresh did not update: %v", c)
		}
	}
	var deleted bool
	if err := a.Pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM files WHERE id = $1`, oldAvatar).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("the replaced avatar should be deleted: %v %v", deleted, err)
	}
	// Manual refresh right after a refresh returns the stored data.
	ulla.expect(ulla.do("POST", "/api/apps/wow-forever/characters/"+str(gern, "id")+"/refresh", nil), 200, "manual refresh")
	uwe.expect(uwe.do("POST", "/api/apps/wow-forever/characters/"+str(gern, "id")+"/refresh", nil), 403, "foreign refresh")

	// --- Removing: own characters, or with the manage permission.
	uwe.expect(uwe.do("DELETE", "/api/apps/wow-forever/characters/"+str(thrall, "id"), nil), 403, "foreign delete")
	mod.expect(mod.do("DELETE", "/api/apps/wow-forever/characters/"+str(thrall, "id"), nil), 403, "moderator without manage")
	modRole, err := a.Store.GetRoleBySystemKey(ctx, "moderator")
	if err != nil {
		t.Fatal(err)
	}
	boss.expect(boss.do("PATCH", "/api/admin/apps/wow-forever", map[string]any{"grants": map[string][]string{"manage": {modRole.ID}}}), 200, "grant manage")
	mod.expect(mod.do("DELETE", "/api/apps/wow-forever/characters/"+str(thrall, "id"), nil), 204, "moderator removes main")
	ev = ws.waitMatch("wow.characters", func(f frame) bool {
		m, _ := f.D["main"].(map[string]any)
		return m != nil && m["name"] == "Gernhart"
	})
	var audited int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'app.wow_forever.character_removed'`).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("removal by a moderator should be audited: %d %v", audited, err)
	}
	ulla.expect(ulla.do("DELETE", "/api/apps/wow-forever/characters/"+str(gern, "id"), nil), 204, "remove own")
	ws.waitMatch("wow.characters", func(f frame) bool { return f.D["user_id"] == ullaID && f.D["main"] == nil })

	// --- Uninstall deletes characters and images.
	ulla.expect(add(ulla, "Jaina Proudmoore"), 201, "add again")
	boss.expect(boss.do("DELETE", "/api/admin/apps/wow-forever", nil), 204, "uninstall")
	var chars, media int
	if err := a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM wow_characters), (SELECT count(*) FROM files WHERE purpose = 'wow_media' AND deleted_at IS NULL)`).Scan(&chars, &media); err != nil {
		t.Fatal(err)
	}
	if chars != 0 || media != 0 {
		t.Fatalf("uninstall left %d characters and %d images", chars, media)
	}
	if r = ulla.expect(ulla.do("GET", "/api/apps/wow-forever/mains", nil), 404, "uninstalled"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}
}
