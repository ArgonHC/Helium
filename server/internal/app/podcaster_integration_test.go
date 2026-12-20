package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/pion/rtp"

	"github.com/ArgonHC/Helium/server/internal/apps/podcaster"
	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// silentOpus is a 20 ms Opus frame that decodes to silence.
var silentOpus = []byte{0xF8, 0xFF, 0xFE}

func TestPodcaster(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	createUser(t, a, "boss", "user")
	createUser(t, a, "mod", "moderator")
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
	uwe, uweID := login(t, base, "uwe")

	const api = "/api/apps/podcaster"
	if r := mod.expect(mod.do("GET", api+"/active", nil), 404, "not installed"); str(r.body, "code") != "app_disabled" {
		t.Fatalf("unexpected error: %v", r.body)
	}

	// --- Install: both permissions go to moderators.
	r := boss.expect(boss.do("POST", "/api/admin/apps/"+podcaster.ID+"/install", nil), 201, "install")
	app := r.body["app"].(map[string]any)
	grants := app["grants"].(map[string]any)
	for _, perm := range []string{"record", "recordings"} {
		if g := grants[perm].([]any); len(g) != 1 || g[0] != modRole.ID {
			t.Fatalf("%s should be seeded to moderators: %v", perm, grants)
		}
	}
	if set := app["settings"].(map[string]any); set["max_duration_minutes"] != float64(240) || set["retention_days"] != float64(30) {
		t.Fatalf("unexpected settings: %v", set)
	}
	bad := map[string]any{"settings": map[string]any{"max_duration_minutes": 5, "retention_days": 30}}
	boss.expect(boss.do("PATCH", "/api/admin/apps/podcaster", bad), 422, "invalid duration")

	r = mod.expect(mod.do("GET", "/api/channels", nil), 200, "channels")
	var voiceID string
	for _, it := range r.body["channels"].([]any) {
		if m := it.(map[string]any); m["kind"] == "voice" {
			voiceID = str(m, "id")
		}
	}
	wsMod, _ := dialWS(t, base, mod.token)
	wsUwe, _ := dialWS(t, base, uwe.token)
	start := map[string]any{"channel_id": voiceID, "title": "  Folge   1 "}

	// --- Starting needs the record permission and being in the channel.
	uwe.expect(uwe.do("POST", api+"/recordings", start), 403, "member starts")
	if r = mod.expect(mod.do("POST", api+"/recordings", start), 400, "not in voice"); str(r.body, "code") != "podcaster_not_in_voice" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	mod.expect(mod.do("POST", api+"/recordings", map[string]any{"channel_id": "nope"}), 422, "bad channel")
	if f := wsMod.request("voice.join", "j1", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("mod join: %v", f)
	}
	if f := wsUwe.request("voice.join", "j2", map[string]any{"channel_id": voiceID}); f.T != "ack" {
		t.Fatalf("uwe join: %v", f)
	}
	r = mod.expect(mod.do("POST", api+"/recordings", start), 201, "start")
	rec := r.body["recording"].(map[string]any)
	recID := str(rec, "id")
	if rec["title"] != "Folge 1" || rec["channel_id"] != voiceID || rec["started_by"] != modID {
		t.Fatalf("unexpected recording: %v", rec)
	}
	// Everyone who can see the channel learns about it.
	ev := wsUwe.waitMatch("podcaster.recording", func(f frame) bool { return f.D["recording"] != nil })
	if got := ev.D["recording"].(map[string]any); got["id"] != recID || ev.D["channel_id"] != voiceID || str(got, "ends_at") == "" {
		t.Fatalf("unexpected event: %v", ev.D)
	}
	if r = mod.expect(mod.do("POST", api+"/recordings", start), 409, "twice"); str(r.body, "code") != "podcaster_already_recording" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	r = uwe.expect(uwe.do("GET", api+"/active", nil), 200, "active")
	if list := r.body["recordings"].([]any); len(list) != 1 || list[0].(map[string]any)["id"] != recID {
		t.Fatalf("unexpected active list: %v", r.body)
	}

	// --- Audio arrives through the SFU tap: mod speaks two seconds, uwe
	// one second from the first second on.
	tap := a.SFU.AudioTapOf(voiceID)
	if tap == nil {
		t.Fatal("no audio tap on the recorded channel")
	}
	began, err := time.Parse(time.RFC3339Nano, str(rec, "started_at"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		tap.WriteAudio(modID, &rtp.Packet{Header: rtp.Header{SSRC: 1, SequenceNumber: uint16(i), Timestamp: uint32(i * 960)}, Payload: silentOpus},
			began.Add(time.Duration(i)*20*time.Millisecond))
	}
	for i := range 50 {
		tap.WriteAudio(uweID, &rtp.Packet{Header: rtp.Header{SSRC: 2, SequenceNumber: uint16(i), Timestamp: uint32(i * 960)}, Payload: silentOpus},
			began.Add(time.Second+time.Duration(i)*20*time.Millisecond))
	}

	// --- Stopping: members without the permission cannot.
	stopURL := api + "/recordings/" + recID + "/stop"
	uwe.expect(uwe.do("POST", stopURL, nil), 403, "member stops")
	mod.expect(mod.do("POST", stopURL, nil), 204, "stop")
	ev = wsUwe.waitMatch("podcaster.recording", func(f frame) bool { return f.D["recording"] == nil })
	if ev.D["reason"] != "stopped" || ev.D["stopped_by"] != modID {
		t.Fatalf("unexpected stop event: %v", ev.D)
	}
	if r = mod.expect(mod.do("POST", stopURL, nil), 409, "stop twice"); str(r.body, "code") != "podcaster_not_recording" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	if a.SFU.AudioTapOf(voiceID) != nil {
		t.Fatal("the tap stays attached after the recording")
	}

	// --- The finished recording: a ZIP with one track per speaker and,
	// with opusdec and lame installed, a mixed MP3.
	uwe.expect(uwe.do("GET", api+"/recordings", nil), 403, "member lists")
	var done map[string]any
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r = mod.expect(mod.do("GET", api+"/recordings", nil), 200, "list")
		list := r.body["recordings"].([]any)
		if len(list) == 1 && list[0].(map[string]any)["status"] == "ready" {
			done = list[0].(map[string]any)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if done == nil {
		t.Fatalf("recording not processed: %v", r.body)
	}
	tracks := done["tracks"].([]any)
	if len(tracks) != 2 || tracks[0].(map[string]any)["name"] != "mod" || tracks[1].(map[string]any)["user_id"] != uweID ||
		tracks[0].(map[string]any)["duration_ms"] != float64(2000) || tracks[1].(map[string]any)["duration_ms"] != float64(2000) {
		t.Fatalf("unexpected tracks: %v", tracks)
	}
	if done["stop_reason"] != "stopped" || done["stopped_by"] != modID || done["title"] != "Folge 1" || done["channel_name"] == "" {
		t.Fatalf("unexpected recording: %v", done)
	}
	get := func(path string) []byte {
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("download %s: %d", path, res.StatusCode)
		}
		return body
	}
	archive := done["archive"].(map[string]any)
	data := get(str(archive, "url"))
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "01 mod.opus" || zr.File[1].Name != "02 uwe.opus" || archive["size"] != float64(len(data)) {
		t.Fatalf("unexpected archive: %v %v", zr, err)
	}
	f, _ := zr.File[1].Open()
	head := make([]byte, 36)
	_, _ = io.ReadFull(f, head)
	f.Close()
	if !bytes.HasPrefix(head, []byte("OggS")) || !bytes.Contains(head, []byte("OpusHead")) {
		t.Fatalf("track is not Ogg Opus: %q", head)
	}
	if mix, ok := done["mix"].(map[string]any); ok {
		audio, err := soundboard.Probe(get(str(mix, "url")))
		if err != nil || audio.Format != "mp3" || audio.Duration < 1950*time.Millisecond || audio.Duration > 2150*time.Millisecond {
			t.Fatalf("unexpected mix: %+v %v", audio, err)
		}
	} else if done["mix_error"] != "unavailable" {
		t.Fatalf("no mix: %v", done)
	}

	// --- Rename and delete need the recordings permission.
	recURL := api + "/recordings/" + recID
	uwe.expect(uwe.do("PATCH", recURL, map[string]any{"title": "x"}), 403, "member renames")
	r = mod.expect(mod.do("PATCH", recURL, map[string]any{"title": " Pilot "}), 200, "rename")
	if got := r.body["recording"].(map[string]any); got["title"] != "Pilot" {
		t.Fatalf("unexpected rename: %v", got)
	}
	mod.expect(mod.do("PATCH", recURL, map[string]any{"title": string(bytes.Repeat([]byte("x"), 101))}), 422, "long title")
	uwe.expect(uwe.do("DELETE", recURL, nil), 403, "member deletes")
	mod.expect(mod.do("DELETE", recURL, nil), 204, "delete")
	mod.expect(mod.do("DELETE", recURL, nil), 404, "delete twice")
	var live int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM files WHERE purpose = 'recording' AND deleted_at IS NULL`).Scan(&live); err != nil || live != 0 {
		t.Fatalf("files of the deleted recording: %d %v", live, err)
	}

	// --- A channel that gets end-to-end encryption stops being recorded,
	// and such channels cannot be recorded.
	r = mod.expect(mod.do("POST", api+"/recordings", map[string]any{"channel_id": voiceID}), 201, "start again")
	setE2EE := func(on bool) {
		if _, err := a.Pool.Exec(ctx, `UPDATE channels SET e2ee_enabled = $2 WHERE id = $1`, voiceID, on); err != nil {
			t.Fatal(err)
		}
		if err := a.Channels.Reload(ctx); err != nil {
			t.Fatal(err)
		}
	}
	setE2EE(true)
	ev = wsUwe.waitMatch("podcaster.recording", func(f frame) bool { return f.D["recording"] == nil })
	if ev.D["reason"] != "e2ee" {
		t.Fatalf("unexpected stop event: %v", ev.D)
	}
	if r = mod.expect(mod.do("POST", api+"/recordings", map[string]any{"channel_id": voiceID}), 400, "e2ee"); str(r.body, "code") != "podcaster_e2ee" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	setE2EE(false)

	// --- Other roles can get the record permission; disabling the app
	// stops a running recording.
	grant := map[string]any{"grants": map[string]any{"record": []string{modRole.ID, userRole.ID}, "recordings": []string{modRole.ID}}}
	boss.expect(boss.do("PATCH", "/api/admin/apps/podcaster", grant), 200, "grant record")
	r = uwe.expect(uwe.do("POST", api+"/recordings", map[string]any{"channel_id": voiceID}), 201, "member starts")
	uweRec := str(r.body["recording"].(map[string]any), "id")
	off := false
	boss.expect(boss.do("PATCH", "/api/admin/apps/podcaster", map[string]any{"enabled": &off}), 200, "disable")
	ev = wsUwe.waitMatch("podcaster.recording", func(f frame) bool { return f.D["recording"] == nil })
	if ev.D["reason"] != "app_disabled" {
		t.Fatalf("unexpected stop event: %v", ev.D)
	}
	var status string
	for range 100 {
		if err := a.Pool.QueryRow(ctx, `SELECT status FROM podcaster_recordings WHERE id = $1`, uweRec).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != "ready" {
		t.Fatalf("recording after disable: %s", status)
	}
	var audited int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'app.podcaster.%'`).Scan(&audited); err != nil || audited != 7 {
		t.Fatalf("audit entries: %d %v", audited, err)
	}

	// --- Uninstall removes every recording and its files.
	boss.expect(boss.do("DELETE", "/api/admin/apps/podcaster", nil), 204, "uninstall")
	var left int
	if err := a.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM podcaster_recordings), (SELECT count(*) FROM files WHERE purpose = 'recording' AND deleted_at IS NULL)`).Scan(&left, &live); err != nil || left != 0 || live != 0 {
		t.Fatalf("after uninstall: %d recordings, %d files, %v", left, live, err)
	}
}
