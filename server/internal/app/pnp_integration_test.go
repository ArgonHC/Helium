package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apps/penandpaper"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// putFile uploads a file with PUT (multipart field "file").
func (c *client) putFile(path, name string, content []byte) resp {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req, _ := http.NewRequest("PUT", c.base+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := resp{status: res.StatusCode, header: res.Header}
	raw, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func figuresByName(table map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, f := range table["figures"].([]any) {
		m := f.(map[string]any)
		out[str(m, "name")] = m
	}
	return out
}

func TestPenAndPaper(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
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
	modRole, err := a.Store.GetRoleBySystemKey(ctx, "moderator")
	if err != nil {
		t.Fatal(err)
	}
	boss, _ := login(t, base, "boss")
	mod, _ := login(t, base, "mod")
	ulla, ullaID := login(t, base, "ulla")
	uwe, _ := login(t, base, "uwe")
	general := str(channelsByName(ulla)["general"], "id")

	const api = "/api/apps/pen-and-paper"
	roll := func(c *client, body map[string]any) resp {
		if _, ok := body["dm_id"]; !ok {
			body["channel_id"] = general
		}
		return c.do("POST", api+"/rolls", body)
	}

	// --- Not installed yet.
	if r := ulla.expect(roll(ulla, map[string]any{"input": "20"}), 404, "disabled"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}

	// --- Install: the game master permission goes to moderators.
	r := boss.expect(boss.do("POST", "/api/admin/apps/"+penandpaper.ID+"/install", nil), 201, "install")
	app := r.body["app"].(map[string]any)
	if gm := app["grants"].(map[string]any)["gm"].([]any); len(gm) != 1 || gm[0] != modRole.ID {
		t.Fatalf("gm should be seeded to moderators: %v", app["grants"])
	}
	if set := app["settings"].(map[string]any); set["max_characters"] != float64(5) || set["secret_rolls"] != true || set["reveal_npcs"] != false {
		t.Fatalf("unexpected settings: %v", set)
	}
	boss.expect(boss.do("PATCH", "/api/admin/apps/"+penandpaper.ID, map[string]any{"settings": map[string]any{"max_characters": 0}}), 422, "invalid settings")

	wsUwe, _ := dialWS(t, base, uwe.token)
	wsMod, _ := dialWS(t, base, mod.token)

	// --- Dice rolls in the chat.
	r = ulla.expect(roll(ulla, map[string]any{"input": "2d6 + 3 Fireball"}), 201, "roll")
	msg := r.body["message"].(map[string]any)
	appData := msg["app"].(map[string]any)
	data := appData["data"].(map[string]any)
	results := data["results"].([]any)
	total := results[0].(map[string]any)["total"].(float64)
	if appData["id"] != penandpaper.ID || data["notation"] != "2d6+3" || data["label"] != "Fireball" || len(results) != 1 || total < 5 || total > 15 {
		t.Fatalf("unexpected roll: %v", msg)
	}
	if content := str(msg, "content"); content == "" || content[:4] != "🎲" {
		t.Fatalf("roll text: %q", content)
	}
	ev := wsUwe.waitFor("message.created")
	if ev.D["app"] == nil || ev.D["id"] != msg["id"] {
		t.Fatalf("roll event without app data: %v", ev.D)
	}
	if r = ulla.expect(ulla.do("PATCH", "/api/messages/"+str(msg, "id"), map[string]any{"content": "🎲 20"}), 403, "edit roll"); str(r.body, "code") != "message_not_editable" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = ulla.expect(ulla.do("GET", "/api/channels/"+general+"/messages", nil), 200, "history")
	if hist := r.body["messages"].([]any); len(hist) == 0 || hist[len(hist)-1].(map[string]any)["app"] == nil && hist[0].(map[string]any)["app"] == nil {
		t.Fatalf("history lost the app data: %v", r.body)
	}
	if r = ulla.expect(roll(ulla, map[string]any{"input": "lots of dice"}), 422, "bad notation"); str(r.body, "code") != "dice_syntax" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = ulla.expect(roll(ulla, map[string]any{"input": "500d6"}), 422, "too many dice"); str(r.body, "code") != "dice_limit" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = ulla.expect(roll(ulla, map[string]any{"input": "6x4d6dl1"}), 201, "stats")
	if data = r.body["message"].(map[string]any)["app"].(map[string]any)["data"].(map[string]any); data["notation"] != "6x4d6dl1" || len(data["results"].([]any)) != 6 {
		t.Fatalf("unexpected repeat: %v", data)
	}

	// --- Characters.
	sheet := penandpaper.DefaultSheet()
	sheet.Level = 5
	sheet.Abilities["dex"] = 16
	sheet.Skills = map[string]int{"stealth": 2}
	sheet.HPMax, sheet.HP = 30, 30
	sheet.Attacks = []penandpaper.Attack{{Name: "Shortbow", Bonus: 6, Damage: "1d6+3"}}
	r = ulla.expect(ulla.do("POST", api+"/characters", map[string]any{"name": "Lia", "sheet": sheet}), 201, "create character")
	lia := r.body["character"].(map[string]any)
	liaID := str(lia, "id")
	attackID := str(lia["sheet"].(map[string]any)["attacks"].([]any)[0].(map[string]any), "id")
	ev = wsUwe.waitFor("pnp.characters")
	if ev.D["character"].(map[string]any)["id"] != liaID {
		t.Fatalf("unexpected character event: %v", ev.D)
	}
	ulla.expect(ulla.do("POST", api+"/characters", map[string]any{"name": "", "sheet": sheet}), 422, "nameless character")
	boss.expect(boss.do("PATCH", "/api/admin/apps/"+penandpaper.ID, map[string]any{"settings": map[string]any{"max_characters": 1, "secret_rolls": true}}), 200, "limit characters")
	if r = ulla.expect(ulla.do("POST", api+"/characters", map[string]any{"name": "Second", "sheet": sheet}), 409, "character limit"); str(r.body, "code") != "pnp_character_limit" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = uwe.expect(uwe.do("GET", api+"/characters", nil), 200, "list characters")
	if list := r.body["characters"].([]any); len(list) != 1 {
		t.Fatalf("unexpected characters: %v", list)
	}
	uwe.expect(uwe.do("PUT", api+"/characters/"+liaID, map[string]any{"name": "Mine", "sheet": sheet}), 403, "foreign character")

	// Checks from the sheet: stealth with expertise is +3 +6.
	r = ulla.expect(roll(ulla, map[string]any{"check": "skill:stealth", "character_id": liaID, "mode": "adv"}), 201, "stealth check")
	data = r.body["message"].(map[string]any)["app"].(map[string]any)["data"].(map[string]any)
	if data["notation"] != "2d20kh1+9" || data["kind"] != "skill" || data["name"] != "stealth" || data["character"].(map[string]any)["name"] != "Lia" {
		t.Fatalf("unexpected check: %v", data)
	}
	r = ulla.expect(roll(ulla, map[string]any{"check": "attack:" + attackID, "character_id": liaID, "extra": "+1d4"}), 201, "attack")
	data = r.body["message"].(map[string]any)["app"].(map[string]any)["data"].(map[string]any)
	if data["notation"] != "1d20+6+1d4" || len(data["damage"].([]any)) != 1 {
		t.Fatalf("unexpected attack: %v", data)
	}
	uwe.expect(roll(uwe, map[string]any{"check": "skill:stealth", "character_id": liaID}), 403, "foreign check")
	mod.expect(roll(mod, map[string]any{"check": "save:dex", "character_id": liaID}), 201, "game master check")
	ulla.expect(roll(ulla, map[string]any{"check": "skill:cooking", "character_id": liaID}), 422, "unknown check")

	// --- Secret rolls: the member and the game masters see them.
	r = ulla.expect(roll(ulla, map[string]any{"input": "1d20 Perception", "secret": true}), 201, "secret roll")
	if r.body["secret_roll"] == nil || r.body["message"] != nil {
		t.Fatalf("secret roll became a message: %v", r.body)
	}
	ev = wsMod.waitFor("pnp.secret_roll")
	if ev.D["roll"].(map[string]any)["user_id"] != ullaID {
		t.Fatalf("unexpected secret roll event: %v", ev.D)
	}
	secretCount := func(c *client) int {
		r := c.expect(c.do("GET", api+"/tables/"+general+"/secret-rolls", nil), 200, "secret rolls")
		return len(r.body["rolls"].([]any))
	}
	if secretCount(mod) != 1 || secretCount(ulla) != 1 || secretCount(uwe) != 0 {
		t.Fatal("secret rolls are visible to the wrong members")
	}
	boss.expect(boss.do("PATCH", "/api/admin/apps/"+penandpaper.ID, map[string]any{"settings": map[string]any{"max_characters": 1, "secret_rolls": false}}), 200, "secret rolls off")
	if r = ulla.expect(roll(ulla, map[string]any{"input": "1d20", "secret": true}), 403, "secret off"); str(r.body, "code") != "pnp_secret_rolls_off" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	mod.expect(roll(mod, map[string]any{"input": "1d20", "secret": true}), 201, "game master secret roll")

	// --- The table: figures, hidden NPCs, combat.
	table := func(c *client) map[string]any {
		r := c.expect(c.do("GET", api+"/tables/"+general, nil), 200, "table")
		return r.body["table"].(map[string]any)
	}
	tableURL := api + "/tables/" + general
	ulla.expect(ulla.do("POST", tableURL+"/figures", map[string]any{"character_id": liaID}), 201, "seat Lia")
	if r = ulla.expect(ulla.do("POST", tableURL+"/figures", map[string]any{"character_id": liaID}), 409, "seat twice"); str(r.body, "code") != "pnp_character_seated" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	uwe.expect(uwe.do("POST", tableURL+"/figures", map[string]any{"name": "Dragon", "hp_max": 300, "ac": 20, "color": "#ff0000"}), 403, "player adds NPC")
	r = mod.expect(mod.do("POST", tableURL+"/figures", map[string]any{"name": "Goblin", "hp_max": 7, "ac": 15, "init_bonus": 2,
		"color": "#22aa44", "hidden": true, "count": 2}), 201, "add goblins")
	if ids := r.body["figure_ids"].([]any); len(ids) != 2 {
		t.Fatalf("unexpected figures: %v", r.body)
	}
	if figs := figuresByName(table(uwe)); len(figs) != 1 || figs["Lia"] == nil || figs["Lia"]["hp"] != float64(30) {
		t.Fatalf("players see hidden figures: %v", figs)
	}
	figs := figuresByName(table(mod))
	gob1, gob2, liaFig := str(figs["Goblin 1"], "id"), str(figs["Goblin 2"], "id"), str(figs["Lia"], "id")
	if gob1 == "" || gob2 == "" || figs["Goblin 1"]["hp"] != float64(7) {
		t.Fatalf("game master view: %v", figs)
	}
	mod.expect(mod.do("PATCH", tableURL+"/figures/"+gob1, map[string]any{"hidden": false, "initiative": 10}), 204, "reveal goblin")
	ev = wsUwe.waitMatch("pnp.table", func(f frame) bool { return len(f.D["table"].(map[string]any)["figures"].([]any)) == 2 })
	if g := figuresByName(ev.D["table"].(map[string]any))["Goblin 1"]; g["hp"] != nil || g["ac"] != nil || g["health"] != "unhurt" {
		t.Fatalf("players see NPC numbers: %v", g)
	}
	uwe.expect(uwe.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"initiative": 3}), 403, "foreign figure")
	ulla.expect(ulla.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"initiative": 25}), 204, "own initiative")
	ulla.expect(ulla.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"hidden": true}), 403, "player hides")
	ulla.expect(ulla.do("POST", tableURL+"/combat", map[string]any{"action": "start"}), 403, "player starts combat")
	mod.expect(mod.do("POST", tableURL+"/combat", map[string]any{"action": "start"}), 204, "start combat")
	tab := table(mod)
	combat := tab["combat"].(map[string]any)
	if combat["round"] != float64(1) || combat["turn"] != liaFig {
		t.Fatalf("unexpected combat: %v", combat)
	}
	for _, f := range tab["figures"].([]any) {
		if f.(map[string]any)["initiative"] == nil {
			t.Fatalf("figure without initiative after start: %v", f)
		}
	}
	// Lia's player ends her turn, but not someone else's.
	ulla.expect(ulla.do("POST", tableURL+"/combat", map[string]any{"action": "next"}), 204, "end own turn")
	ulla.expect(ulla.do("POST", tableURL+"/combat", map[string]any{"action": "next"}), 403, "end foreign turn")
	// Damage: temporary hit points first, characters store it on the sheet.
	mod.expect(mod.do("PATCH", tableURL+"/figures/"+gob1, map[string]any{"hp_delta": -4}), 204, "hit goblin")
	ulla.expect(ulla.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"hp_delta": -12, "conditions": []string{"prone"}}), 204, "hurt Lia")
	r = ulla.expect(ulla.do("GET", api+"/characters", nil), 200, "characters")
	liaSheet := r.body["characters"].([]any)[0].(map[string]any)["sheet"].(map[string]any)
	if liaSheet["hp"] != float64(18) || liaSheet["conditions"].([]any)[0] != "prone" {
		t.Fatalf("figure damage did not reach the sheet: %v", liaSheet)
	}
	figs = figuresByName(table(uwe))
	if figs["Goblin 1"]["health"] != "bloodied" || figs["Lia"]["hp"] != float64(18) {
		t.Fatalf("unexpected health: %v", figs)
	}
	ulla.expect(ulla.do("PATCH", api+"/characters/"+liaID, map[string]any{"hp_delta": 5}), 200, "heal on the sheet")

	// --- Battle map.
	ulla.expect(ulla.putFile(tableURL+"/map", "map.png", pngWithText(t, "map")), 403, "player uploads map")
	mod.expect(mod.putFile(tableURL+"/map", "map.txt", []byte("not an image")), 422, "map not an image")
	mod.expect(mod.putFile(tableURL+"/map", "map.png", pngWithText(t, "map")), 204, "upload map")
	mod.expect(mod.do("PATCH", tableURL+"/map", map[string]any{"grid": 8}), 422, "grid too small")
	mod.expect(mod.do("PATCH", tableURL+"/map", map[string]any{"grid": 10, "offset_x": 2}), 204, "grid")
	m := table(uwe)["map"].(map[string]any)
	if m["width"] != float64(16) || m["cols"] != float64(2) || m["rows"] != float64(2) || str(m, "url") == "" {
		t.Fatalf("unexpected map: %v", m)
	}
	ulla.expect(ulla.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"pos": map[string]int{"x": 1, "y": 1}}), 204, "move Lia")
	ulla.expect(ulla.do("PATCH", tableURL+"/figures/"+liaFig, map[string]any{"pos": map[string]int{"x": 5, "y": 1}}), 422, "off the map")
	if pos := figuresByName(table(uwe))["Lia"]["pos"].(map[string]any); pos["x"] != float64(1) {
		t.Fatalf("unexpected position: %v", pos)
	}

	// --- End combat, leave and delete.
	mod.expect(mod.do("POST", tableURL+"/combat", map[string]any{"action": "end"}), 204, "end combat")
	tab = table(mod)
	if tab["combat"] != nil || figuresByName(tab)["Goblin 2"]["initiative"] != nil {
		t.Fatalf("combat not ended: %v", tab)
	}
	ulla.expect(ulla.do("DELETE", tableURL+"/figures/"+gob1, nil), 403, "player removes NPC")
	uwe.expect(uwe.do("DELETE", tableURL+"/figures/"+gob2, nil), 404, "player removes hidden NPC")
	mod.expect(mod.do("DELETE", tableURL+"/figures/"+gob2, nil), 204, "remove goblin")
	ulla.expect(ulla.do("DELETE", api+"/characters/"+liaID, nil), 204, "delete Lia")
	if figs := figuresByName(table(mod)); len(figs) != 1 || figs["Goblin 1"] == nil {
		t.Fatalf("deleted character still seated: %v", figs)
	}

	// --- Uninstall: app data goes, roll messages stay.
	boss.expect(boss.do("DELETE", "/api/admin/apps/"+penandpaper.ID, nil), 204, "uninstall")
	var tables, files, rolls int
	if err := a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pnp_tables), (SELECT count(*) FROM files WHERE purpose = 'pnp_map' AND deleted_at IS NULL),
		(SELECT count(*) FROM messages WHERE app_id = 'pen-and-paper')`).Scan(&tables, &files, &rolls); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || files != 0 || rolls != 5 {
		t.Fatalf("after uninstall: %d tables, %d maps, %d roll messages", tables, files, rolls)
	}
}
