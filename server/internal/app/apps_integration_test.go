package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ArgonHC/Helium/server/internal/store"
)

// waitMatch reads frames until one of type typ satisfies match.
func (c *wsClient) waitMatch(typ string, match func(frame) bool) frame {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			c.t.Fatalf("waiting for %s: %v", typ, err)
		}
		var f frame
		if err := json.Unmarshal(data, &f); err != nil {
			c.t.Fatalf("invalid frame %s", data)
		}
		if f.T == typ && match(f) {
			return f
		}
	}
}

func TestApps(t *testing.T) {
	a, base := setup(t)
	createUser(t, a, "boss", "user")
	createUser(t, a, "mod", "moderator")
	createUser(t, a, "ulla", "user")
	createUser(t, a, "uwe", "user")
	ctx := context.Background()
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
	mod, modID := login(t, base, "mod")
	ulla, ullaID := login(t, base, "ulla")
	uwe, uweID := login(t, base, "uwe")
	roles := map[string]string{}
	for _, key := range []string{"moderator", "user"} {
		r, err := a.Store.GetRoleBySystemKey(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		roles[key] = r.ID
	}

	// --- Catalog: only for MANAGE_SERVER; nothing is installed yet.
	ulla.expect(ulla.do("GET", "/api/admin/apps", nil), 403, "member reads catalog")
	r := boss.expect(boss.do("GET", "/api/admin/apps", nil), 200, "catalog")
	var raid map[string]any
	for _, it := range r.body["apps"].([]any) {
		if m := it.(map[string]any); m["id"] == "raid-voices" {
			raid = m
		}
	}
	if raid == nil || raid["installed"] != false {
		t.Fatalf("raid-voices missing or installed: %v", r.body)
	}
	grantable := map[string]bool{}
	for _, it := range r.body["roles"].([]any) {
		grantable[str(it.(map[string]any), "name")] = true
	}
	if !grantable["Moderator"] || !grantable["Server Manager"] || grantable["Administrator"] {
		t.Fatalf("unexpected grantable roles: %v", grantable)
	}
	if r = ulla.expect(ulla.do("GET", "/api/apps/raid-voices/roles", nil), 404, "disabled app"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	boss.expect(boss.do("POST", "/api/admin/apps/nope/install", nil), 404, "unknown app")

	ws, ready := dialWS(t, base, ulla.token)
	if list, _ := ready.D["apps"].([]any); len(list) != 0 {
		t.Fatalf("apps in ready payload: %v", ready.D["apps"])
	}
	ws2, _ := dialWS(t, base, uwe.token)

	// --- Install: enabled, default roles, assign granted to moderators.
	r = boss.expect(boss.do("POST", "/api/admin/apps/raid-voices/install", nil), 201, "install")
	app := r.body["app"].(map[string]any)
	if app["installed"] != true || app["enabled"] != true {
		t.Fatalf("unexpected app: %v", app)
	}
	assign := app["grants"].(map[string]any)["assign"].([]any)
	if len(assign) != 1 || assign[0] != roles["moderator"] {
		t.Fatalf("assign should be seeded to moderators: %v", assign)
	}
	boss.expect(boss.do("POST", "/api/admin/apps/raid-voices/install", nil), 409, "install twice")
	ev := ws.waitFor("apps.update")
	if list := ev.D["apps"].([]any); len(list) != 1 || list[0].(map[string]any)["id"] != "raid-voices" {
		t.Fatalf("unexpected apps.update: %v", ev.D)
	}

	// --- Voice channel from migration 000004.
	r = ulla.expect(ulla.do("GET", "/api/channels", nil), 200, "channels")
	var voiceID string
	for _, it := range r.body["channels"].([]any) {
		if m := it.(map[string]any); m["kind"] == "voice" {
			voiceID = str(m, "id")
		}
	}
	rolesURL := "/api/apps/raid-voices/channels/" + voiceID + "/roles/"
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "tank"}), 400, "assign outside voice")
	if f := ws.request("voice.join", "j1", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("ulla join: %v", f)
	}
	if f := ws2.request("voice.join", "j2", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("uwe join: %v", f)
	}

	// --- Members pick roles without priority for themselves only.
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "tank"}), 204, "self assign")
	ws.waitMatch("raid.roles", func(f frame) bool { return f.D["roles"].(map[string]any)[ullaID] == "tank" })
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "leader"}), 403, "self assign priority role")
	ulla.expect(ulla.do("PUT", rolesURL+uweID, map[string]string{"role": "healer"}), 403, "assign someone else")
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "ghost"}), 422, "unknown role")
	mod.expect(mod.do("PUT", rolesURL+modID, map[string]string{"role": "healer"}), 400, "target not connected")

	// --- A priority role makes the member a priority speaker.
	mod.expect(mod.do("PUT", rolesURL+uweID, map[string]string{"role": "leader"}), 204, "moderator assigns leader")
	ws.waitMatch("voice.state", func(f frame) bool { return f.D["user_id"] == uweID && f.D["priority_speaker"] == true })
	r = ulla.expect(ulla.do("GET", "/api/apps/raid-voices/roles", nil), 200, "roles")
	if got := r.body["roles"].(map[string]any)[voiceID].(map[string]any); got[ullaID] != "tank" || got[uweID] != "leader" {
		t.Fatalf("unexpected roles: %v", got)
	}

	// --- Settings: validation, removed roles lose their assignments.
	settings := map[string]any{
		"roles": []map[string]any{
			{"key": "leader", "name": "", "icon": "crown", "color": "#E2A03F", "priority": true},
			{"key": "caller", "name": "Caller", "icon": "flag", "color": "#336699", "priority": false},
		},
		"ducking_db": 20, "self_assign": false,
	}
	bad := map[string]any{"roles": settings["roles"], "ducking_db": 3, "self_assign": true}
	if r = boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"settings": bad}), 422, "invalid ducking"); str(r.body, "field") != "settings.ducking_db" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"settings": map[string]any{
		"roles": []map[string]any{{"key": "x", "name": "", "icon": "crown", "color": "#000000"}}, "ducking_db": 12,
	}}), 422, "custom role without name")
	r = boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"settings": settings}), 200, "update settings")
	if set := r.body["app"].(map[string]any)["settings"].(map[string]any); set["ducking_db"] != 20.0 ||
		set["roles"].([]any)[0].(map[string]any)["color"] != "#e2a03f" {
		t.Fatalf("settings not normalised: %v", set)
	}
	r = ulla.expect(ulla.do("GET", "/api/apps/raid-voices/roles", nil), 200, "roles after settings change")
	if got := r.body["roles"].(map[string]any)[voiceID].(map[string]any); len(got) != 1 || got[uweID] != "leader" {
		t.Fatalf("removed role kept: %v", got)
	}
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "caller"}), 403, "self assignment off")
	ulla.expect(ulla.do("DELETE", rolesURL+ullaID, nil), 204, "removing an absent role")

	// --- Grants: the user role may assign now.
	boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"grants": map[string]any{"nope": []string{}}}), 422, "unknown permission")
	r = boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"grants": map[string]any{"assign": []string{roles["user"]}}}), 200, "grant")
	if g := r.body["app"].(map[string]any)["grants"].(map[string]any)["assign"].([]any); len(g) != 1 || g[0] != roles["user"] {
		t.Fatalf("unexpected grants: %v", g)
	}
	ulla.expect(ulla.do("PUT", rolesURL+ullaID, map[string]string{"role": "caller"}), 204, "granted assignment")
	mod.expect(mod.do("DELETE", "/api/apps/raid-voices/channels/"+voiceID+"/roles", nil), 403, "moderator lost the grant")

	// --- Disabling keeps data but drops priorities; enabling restores them.
	boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"enabled": false}), 200, "disable")
	ws.waitMatch("voice.state", func(f frame) bool { return f.D["user_id"] == uweID && f.D["priority_speaker"] == false })
	ulla.expect(ulla.do("GET", "/api/apps/raid-voices/roles", nil), 404, "roles while disabled")
	boss.expect(boss.do("PATCH", "/api/admin/apps/raid-voices", map[string]any{"enabled": true}), 200, "enable")
	ws.waitMatch("voice.state", func(f frame) bool { return f.D["user_id"] == uweID && f.D["priority_speaker"] == true })

	ulla.expect(ulla.do("DELETE", "/api/apps/raid-voices/channels/"+voiceID+"/roles", nil), 204, "clear channel")
	ws.waitMatch("voice.state", func(f frame) bool { return f.D["user_id"] == uweID && f.D["priority_speaker"] == false })

	// --- Uninstall deletes settings, grants and data.
	ulla.expect(ulla.do("PUT", rolesURL+uweID, map[string]string{"role": "leader"}), 204, "assign before uninstall")
	boss.expect(boss.do("DELETE", "/api/admin/apps/raid-voices", nil), 204, "uninstall")
	boss.expect(boss.do("DELETE", "/api/admin/apps/raid-voices", nil), 404, "uninstall twice")
	if list, err := a.Store.ListRaidAssignments(ctx); err != nil || len(list) != 0 {
		t.Fatalf("assignments left after uninstall: %v %v", list, err)
	}
	ws.waitMatch("apps.update", func(f frame) bool { return len(f.D["apps"].([]any)) == 0 })
	r = boss.expect(boss.do("POST", "/api/admin/apps/raid-voices/install", nil), 201, "reinstall")
	if set := r.body["app"].(map[string]any)["settings"].(map[string]any); len(set["roles"].([]any)) != 5 {
		t.Fatalf("reinstall should start from defaults: %v", set)
	}
}
