package app_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// testMP3 builds an MPEG 1 layer III file (128 kbit/s, 44.1 kHz) of silent
// frames; each frame lasts 1152 samples (about 26 ms).
func testMP3(frames int) []byte {
	var b bytes.Buffer
	for range frames {
		f := make([]byte, 417)
		copy(f, []byte{0xff, 0xfb, 0x90, 0x00})
		b.Write(f)
	}
	return b.Bytes()
}

// testWAV builds a 16 bit mono PCM file at 8 kHz.
func testWAV(ms int) []byte {
	var b bytes.Buffer
	data := 8000 * 2 * ms / 1000
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+data))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(8000), uint32(16000), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(data))
	b.Write(make([]byte, data))
	return b.Bytes()
}

func TestSoundboard(t *testing.T) {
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
	userRole, err := a.Store.GetRoleBySystemKey(ctx, "user")
	if err != nil {
		t.Fatal(err)
	}
	boss, _ := login(t, base, "boss")
	mod, modID := login(t, base, "mod")
	ulla, ullaID := login(t, base, "ulla")
	uwe, _ := login(t, base, "uwe")

	const sounds = "/api/apps/soundboard/sounds"
	upload := func(c *client, name, emoji string, data []byte, file string) resp {
		q := url.Values{"name": {name}, "volume": {"80"}}
		if emoji != "" {
			q.Set("emoji", emoji)
		}
		return c.upload(sounds+"?"+q.Encode(), file, data)
	}

	// --- Not installed yet.
	if r := mod.expect(mod.do("GET", sounds, nil), 404, "disabled"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}

	// --- Install: play goes to moderators, manage to server managers.
	r := boss.expect(boss.do("POST", "/api/admin/apps/"+soundboard.ID+"/install", nil), 201, "install")
	app := r.body["app"].(map[string]any)
	grants := app["grants"].(map[string]any)
	if play := grants["play"].([]any); len(play) != 1 || play[0] != modRole.ID {
		t.Fatalf("play should be seeded to moderators: %v", grants)
	}
	if manage := grants["manage"].([]any); len(manage) != 1 || manage[0] != managers.ID {
		t.Fatalf("manage should be seeded to server managers: %v", grants)
	}
	if set := app["settings"].(map[string]any); set["cooldown_seconds"] != float64(3) || set["max_duration_seconds"] != float64(10) {
		t.Fatalf("unexpected settings: %v", set)
	}
	bad := map[string]any{"settings": map[string]any{"cooldown_seconds": 0, "max_duration_seconds": 10}}
	boss.expect(boss.do("PATCH", "/api/admin/apps/soundboard", bad), 422, "invalid cooldown")

	wsMod, _ := dialWS(t, base, mod.token)
	wsUwe, _ := dialWS(t, base, uwe.token)

	// --- Upload: manage permission, valid audio, within the length limit.
	ulla.expect(upload(ulla, "Air horn", "📯", testMP3(100), "horn.mp3"), 403, "member uploads")
	mod.expect(upload(mod, "Air horn", "📯", testMP3(100), "horn.mp3"), 403, "moderator uploads")
	r = boss.expect(upload(boss, "  Air   horn ", "📯", testMP3(100), "horn.mp3"), 201, "upload mp3")
	horn := r.body["sound"].(map[string]any)
	if horn["name"] != "Air horn" || horn["emoji"] != "📯" || horn["volume"] != float64(80) || horn["duration_ms"] != float64(2612) || str(horn, "url") == "" {
		t.Fatalf("unexpected sound: %v", horn)
	}
	wsUwe.waitFor("soundboard.sounds")
	if r = boss.expect(upload(boss, "Text", "", []byte("this is not audio, just some text"), "x.mp3"), 422, "not audio"); str(r.body, "code") != "sound_invalid" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = boss.expect(upload(boss, "Long", "", testMP3(400), "long.mp3"), 422, "too long"); str(r.body, "code") != "sound_too_long" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = boss.expect(upload(boss, "AIR HORN", "", testMP3(10), "dup.mp3"), 409, "duplicate"); str(r.body, "code") != "sound_name_taken" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if r = boss.expect(upload(boss, "Words", "abc", testMP3(10), "w.mp3"), 422, "emoji"); str(r.body, "field") != "emoji" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = boss.expect(upload(boss, "Applause", "", testWAV(1500), "applause.wav"), 201, "upload wav")
	applause := r.body["sound"].(map[string]any)
	if applause["duration_ms"] != float64(1500) || applause["emoji"] != nil {
		t.Fatalf("unexpected sound: %v", applause)
	}
	// The stored file can be downloaded through its signed URL.
	res, err := http.Get(base + str(applause, "url"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(got, testWAV(1500)) {
		t.Fatalf("download: %d, %d bytes", res.StatusCode, len(got))
	}

	// --- Listing needs play or manage.
	r = mod.expect(mod.do("GET", sounds, nil), 200, "list")
	if list := r.body["sounds"].([]any); len(list) != 2 || list[0].(map[string]any)["name"] != "Air horn" || list[1].(map[string]any)["name"] != "Applause" {
		t.Fatalf("unexpected list: %v", r.body)
	}
	ulla.expect(ulla.do("GET", sounds, nil), 403, "member lists")

	// --- Playing: in a voice channel, audible, with a cooldown.
	r = mod.expect(mod.do("GET", "/api/channels", nil), 200, "channels")
	var voiceID string
	for _, it := range r.body["channels"].([]any) {
		if m := it.(map[string]any); m["kind"] == "voice" {
			voiceID = str(m, "id")
		}
	}
	playURL := sounds + "/" + str(horn, "id") + "/play"
	if r = mod.expect(mod.do("POST", playURL, nil), 400, "not in voice"); str(r.body, "code") != "soundboard_not_in_voice" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if f := wsMod.request("voice.join", "j1", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("mod join: %v", f)
	}
	if f := wsUwe.request("voice.join", "j2", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("uwe join: %v", f)
	}
	mod.expect(mod.do("POST", playURL, nil), 204, "play")
	ev := wsUwe.waitFor("soundboard.play")
	snd := ev.D["sound"].(map[string]any)
	if ev.D["user_id"] != modID || ev.D["channel_id"] != voiceID || snd["name"] != "Air horn" || snd["volume"] != float64(80) || str(snd, "url") == "" {
		t.Fatalf("unexpected play event: %v", ev.D)
	}
	r = mod.expect(mod.do("POST", sounds+"/"+str(applause, "id")+"/play", nil), 429, "cooldown")
	if str(r.body, "code") != "soundboard_cooldown" || r.header.Get("Retry-After") == "" {
		t.Fatalf("unexpected cooldown answer: %v %v", r.body, r.header)
	}
	uwe.expect(uwe.do("POST", playURL, nil), 403, "member plays")

	// --- Members of other roles can get the play permission; server-muted members cannot play.
	grant := map[string]any{"grants": map[string]any{"play": []string{modRole.ID, userRole.ID}, "manage": []string{managers.ID}}}
	boss.expect(boss.do("PATCH", "/api/admin/apps/soundboard", grant), 200, "grant play")
	wsUlla, _ := dialWS(t, base, ulla.token)
	if f := wsUlla.request("voice.join", "j3", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("ulla join: %v", f)
	}
	mod.expect(mod.do("PUT", "/api/moderation/users/"+ullaID+"/voice", map[string]bool{"server_mute": true}), 200, "server mute")
	if r = ulla.expect(ulla.do("POST", playURL, nil), 403, "muted"); str(r.body, "code") != "soundboard_muted" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	mod.expect(mod.do("PUT", "/api/moderation/users/"+ullaID+"/voice", map[string]bool{"server_mute": false}), 200, "server unmute")
	ulla.expect(ulla.do("POST", playURL, nil), 204, "member plays")
	wsUwe.waitMatch("soundboard.play", func(f frame) bool { return f.D["user_id"] == ullaID })

	// --- Edit and delete (manage permission).
	editURL := sounds + "/" + str(horn, "id")
	ulla.expect(ulla.do("PUT", editURL, map[string]any{"name": "Horn", "volume": 50}), 403, "member edits")
	boss.expect(boss.do("PUT", editURL, map[string]any{"name": "applause", "volume": 50}), 409, "rename to taken name")
	r = boss.expect(boss.do("PUT", editURL, map[string]any{"name": "Horn", "emoji": nil, "volume": 50}), 200, "edit")
	if s := r.body["sound"].(map[string]any); s["name"] != "Horn" || s["emoji"] != nil || s["volume"] != float64(50) {
		t.Fatalf("unexpected sound: %v", s)
	}
	boss.expect(boss.do("DELETE", sounds+"/"+str(applause, "id"), nil), 204, "delete")
	var deleted bool
	if err := a.Pool.QueryRow(ctx, `SELECT f.deleted_at IS NOT NULL FROM files f WHERE f.purpose = 'sound' AND f.size_bytes = $1`, len(testWAV(1500))).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("file of deleted sound: %v %v", deleted, err)
	}
	boss.expect(boss.do("DELETE", sounds+"/"+str(applause, "id"), nil), 404, "delete twice")
	var audited int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'app.soundboard.%'`).Scan(&audited); err != nil || audited != 4 {
		t.Fatalf("audit entries: %d %v", audited, err)
	}

	// --- Disable, then uninstall: sounds and files are purged.
	off := false
	boss.expect(boss.do("PATCH", "/api/admin/apps/soundboard", map[string]any{"enabled": &off}), 200, "disable")
	if r = mod.expect(mod.do("POST", editURL+"/play", nil), 404, "play disabled"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	boss.expect(boss.do("DELETE", "/api/admin/apps/soundboard", nil), 204, "uninstall")
	var left, live int
	if err := a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM soundboard_sounds), (SELECT count(*) FROM files WHERE purpose = 'sound' AND deleted_at IS NULL)`).Scan(&left, &live); err != nil || left != 0 || live != 0 {
		t.Fatalf("after uninstall: %d sounds, %d files, %v", left, live, err)
	}
}
