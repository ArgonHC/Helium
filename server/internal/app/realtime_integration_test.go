package app_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ArgonHC/Helium/server/internal/app"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/store"
)

type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
	ctx  context.Context
}

type frame struct {
	T  string         `json:"t"`
	ID string         `json:"id"`
	D  map[string]any `json:"d"`
}

func dialWS(t *testing.T, base, token string) (*wsClient, frame) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	u := "ws" + strings.TrimPrefix(base, "http") + "/ws"
	conn, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{
		Subprotocols: []string{"helium.v1"},
		HTTPHeader:   http.Header{"Origin": []string{"https://localhost"}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	conn.SetReadLimit(4 << 20)
	t.Cleanup(func() { conn.CloseNow() })
	c := &wsClient{t: t, conn: conn, ctx: ctx}
	c.send("auth", "", map[string]string{"token": token})
	ready := c.waitFor("ready")
	return c, ready
}

func (c *wsClient) send(typ, id string, data any) {
	c.t.Helper()
	b, _ := json.Marshal(map[string]any{"t": typ, "id": id, "d": data})
	if err := c.conn.Write(c.ctx, websocket.MessageText, b); err != nil {
		c.t.Fatalf("ws write: %v", err)
	}
}

// waitFor reads frames until one of the given type (or an ack/error for
// id) arrives.
func (c *wsClient) waitFor(typ string) frame {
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
		if f.T == typ {
			return f
		}
	}
}

func (c *wsClient) request(typ, id string, data any) frame {
	c.t.Helper()
	c.send(typ, id, data)
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	for {
		_, raw, err := c.conn.Read(ctx)
		if err != nil {
			c.t.Fatalf("waiting for reply to %s: %v", typ, err)
		}
		var f frame
		_ = json.Unmarshal(raw, &f)
		if (f.T == "ack" || f.T == "error") && f.ID == id {
			return f
		}
	}
}

func createUser(t *testing.T, a *app.App, name, roleKey string) {
	t.Helper()
	ctx := context.Background()
	role, err := a.Store.GetRoleBySystemKey(ctx, roleKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Auth.CreateUser(ctx, auth.CreateUserInput{Username: name, Password: adminPassword, RoleIDs: []string{role.ID}}); err != nil {
		t.Fatal(err)
	}
}

func login(t *testing.T, base, name string) (*client, string) {
	c := &client{t: t, base: base}
	r := c.expect(c.do("POST", "/api/auth/login", map[string]string{"login": name, "password": adminPassword}), 200, name+" login")
	if r.body["mfa_enrollment_required"] == true {
		t.Fatalf("%s must not need MFA enrolment", name)
	}
	c.token = str(r.body, "access_token")
	r = c.expect(c.do("GET", "/api/users/me", nil), 200, "me")
	return c, str(r.body["user"].(map[string]any), "id")
}

// pngWithText builds a PNG that carries a tEXt chunk with secret.
func pngWithText(t *testing.T, secret string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := range 16 {
		img.Set(i, i, color.RGBA{255, 0, 0, 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	data := []byte("Comment\x00" + secret)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	body := append([]byte("tEXt"), data...)
	chunk = append(chunk, body...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(body))
	at := 8 + 25 // after the signature and IHDR
	out := append([]byte{}, b[:at]...)
	out = append(out, chunk...)
	return append(out, b[at:]...)
}

func (c *client) upload(path, name string, content []byte) resp {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &body)
	if strings.HasSuffix(path, "/avatar") || strings.HasSuffix(path, "/branding/icon") || strings.HasSuffix(path, "/image") {
		req.Method = "PUT"
	}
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

func TestRealtime(t *testing.T) {
	a, base := setup(t)
	createUser(t, a, "mod", "moderator")
	createUser(t, a, "ulla", "user")
	createUser(t, a, "uwe", "user")
	ctx := context.Background()
	mgr, err := a.Store.CreateRole(ctx, store.RoleInput{Name: "Channel Manager", Permissions: 1 << 3, Position: 400})
	if err != nil {
		t.Fatal(err)
	}
	modUser, err := a.Store.GetUserByLogin(ctx, "mod")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.AddUserRole(ctx, modUser.ID, mgr.ID, nil); err != nil {
		t.Fatal(err)
	}
	mod, modID := login(t, base, "mod")
	ulla, ullaID := login(t, base, "ulla")
	uwe, uweID := login(t, base, "uwe")

	// --- Channels: moderators manage, members cannot.
	ulla.expect(ulla.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "nope"}), 403, "member creates channel")
	r := mod.expect(mod.do("POST", "/api/channels", map[string]any{"kind": "category", "name": "Lobby"}), 201, "category")
	catID := str(r.body, "id")
	r = mod.expect(mod.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "general", "parent_id": catID}), 201, "text channel")
	textID := str(r.body, "id")
	r = mod.expect(mod.do("POST", "/api/channels", map[string]any{
		"kind": "voice", "name": "Talk", "parent_id": catID, "password": "secret-pw", "audio_bitrate": 96000,
	}), 201, "voice channel")
	voiceID := str(r.body, "id")
	if r.body["has_password"] != true {
		t.Fatalf("password not reported: %v", r.body)
	}
	mod.expect(mod.do("POST", "/api/channels", map[string]any{"kind": "text", "name": "x", "max_participants": 3}), 422, "voice option on text")
	r = ulla.expect(ulla.do("GET", "/api/channels", nil), 200, "list channels")
	// The two default channels of migration 000004 plus the three above.
	if n := len(r.body["channels"].([]any)); n != 5 {
		t.Fatalf("expected 5 visible channels, got %d", n)
	}

	// --- Temporary channels are limited per user.
	uwe.expect(uwe.do("POST", "/api/channels", map[string]any{"kind": "voice", "name": "Uwe's room", "temporary": true, "parent_id": catID}), 201, "temp channel")
	uwe.expect(uwe.do("POST", "/api/channels", map[string]any{"kind": "voice", "name": "Second", "temporary": true, "parent_id": catID}), 403, "temp channel limit")

	// --- WebSocket: ready payload and live message delivery.
	ws, ready := dialWS(t, base, ulla.token)
	if ready.D["user_id"] != ullaID || len(ready.D["channels"].([]any)) < 3 {
		t.Fatalf("unexpected ready payload: %v", ready.D)
	}
	r = uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{
		"content": "hello <@" + ullaID + "> see https://example.invalid/page", "nonce": "n1",
	}), 201, "send message")
	msgID := str(r.body, "id")
	if r.body["nonce"] != "n1" {
		t.Fatalf("nonce not echoed: %v", r.body)
	}
	ev := ws.waitFor("message.created")
	if ev.D["id"] != msgID {
		t.Fatalf("unexpected event: %v", ev.D)
	}
	if m, _ := ev.D["mentions"].([]any); len(m) != 1 || m[0] != ullaID {
		t.Fatalf("mention not parsed: %v", ev.D["mentions"])
	}
	r = ulla.expect(ulla.do("GET", "/api/read-states", nil), 200, "read states")
	mentions := -1.0
	for _, s := range r.body["read_states"].([]any) {
		m := s.(map[string]any)
		if m["channel_id"] == textID {
			mentions, _ = m["mention_count"].(float64)
		}
	}
	if mentions != 1 {
		t.Fatalf("mention count = %v, want 1", mentions)
	}
	ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/ack", map[string]string{"message_id": msgID}), 204, "ack")
	ws.waitFor("read_state.updated")

	r = ulla.expect(ulla.do("GET", "/api/channels/"+textID+"/messages?limit=10", nil), 200, "history")
	if len(r.body["messages"].([]any)) != 1 {
		t.Fatalf("history: %v", r.body)
	}
	r = ulla.expect(ulla.do("GET", "/api/search?q=hello", nil), 200, "search")
	if len(r.body["messages"].([]any)) != 1 {
		t.Fatalf("search: %v", r.body)
	}
	ulla.expect(ulla.do("PATCH", "/api/messages/"+msgID, map[string]string{"content": "hijack"}), 403, "edit foreign message")
	uwe.expect(uwe.do("PATCH", "/api/messages/"+msgID, map[string]string{"content": "hello again"}), 200, "edit own message")
	ws.waitFor("message.updated")

	// --- Reactions: one per user and emoji, live events, part of the message view.
	thumbs := "/api/messages/" + msgID + "/reactions/" + url.PathEscape("👍")
	ulla.expect(ulla.do("PUT", thumbs, nil), 204, "react")
	ev = ws.waitFor("reaction.added")
	if ev.D["message_id"] != msgID || ev.D["emoji"] != "👍" || ev.D["user_id"] != ullaID || ev.D["channel_id"] != textID {
		t.Fatalf("unexpected reaction event: %v", ev.D)
	}
	ulla.expect(ulla.do("PUT", thumbs, nil), 204, "react again")
	uwe.expect(uwe.do("PUT", thumbs, nil), 204, "second user reacts")
	ulla.expect(ulla.do("PUT", "/api/messages/"+msgID+"/reactions/lol", nil), 422, "not an emoji")
	r = ulla.expect(ulla.do("GET", "/api/messages/"+msgID, nil), 200, "message with reactions")
	if rs, _ := r.body["reactions"].([]any); len(rs) != 1 || len(rs[0].(map[string]any)["user_ids"].([]any)) != 2 {
		t.Fatalf("unexpected reactions: %v", r.body["reactions"])
	}
	ulla.expect(ulla.do("DELETE", thumbs, nil), 204, "remove reaction")
	if ev = ws.waitFor("reaction.removed"); ev.D["user_id"] != ullaID {
		t.Fatalf("unexpected reaction removal: %v", ev.D)
	}

	// --- Social links are normalized and part of the directory.
	r = uwe.expect(uwe.do("PATCH", "/api/users/me", map[string]any{"social_links": map[string]string{
		"steam": "https://steamcommunity.com/id/uwe-plays/", "battlenet": "Uwe#2345", "twitch": "",
	}}), 200, "social links")
	if links := r.body["user"].(map[string]any)["social_links"].(map[string]any); links["steam"] != "uwe-plays" || len(links) != 2 {
		t.Fatalf("unexpected social links: %v", links)
	}
	if ev = ws.waitFor("user.updated"); ev.D["social_links"].(map[string]any)["battlenet"] != "Uwe#2345" {
		t.Fatalf("social links not published: %v", ev.D)
	}
	r = uwe.expect(uwe.do("PATCH", "/api/users/me", map[string]any{"social_links": map[string]string{"battlenet": "Uwe"}}), 422, "invalid BattleTag")
	if r.body["field"] != "social_links.battlenet" {
		t.Fatalf("unexpected error field: %v", r.body)
	}
	ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "   "}), 422, "empty message")
	ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": strings.Repeat("a", 4001)}), 422, "too long")

	// --- Uploads: metadata is stripped, links are signed.
	r = uwe.upload("/api/files", "../../photo.png", pngWithText(t, "GPS-SECRET"))
	uwe.expect(r, 201, "upload")
	fileID, fileURL := str(r.body, "id"), str(r.body, "url")
	if str(r.body, "name") != "photo.png" || str(r.body, "mime_type") != "image/png" {
		t.Fatalf("unexpected file view: %v", r.body)
	}
	res, err := http.Get(base + fileURL)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || bytes.Contains(content, []byte("GPS-SECRET")) || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download: status %d, metadata stripped=%v", res.StatusCode, !bytes.Contains(content, []byte("GPS-SECRET")))
	}
	if _, err := png.Decode(bytes.NewReader(content)); err != nil {
		t.Fatalf("downloaded PNG is invalid: %v", err)
	}
	res, _ = http.Get(base + strings.Replace(fileURL, "sig=", "sig=x", 1))
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("tampered signature: status %d", res.StatusCode)
	}
	r = uwe.upload("/api/files", "evil.html", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>"))
	uwe.expect(r, 415, "blocked type")
	uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"attachment_ids": []string{fileID}}), 201, "message with attachment")
	ws.waitFor("message.created")
	uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"attachment_ids": []string{fileID}}), 422, "attachment reuse")
	r = uwe.upload("/api/users/me/avatar", "me.png", pngWithText(t, "x"))
	uwe.expect(r, 200, "avatar")

	// --- Moderation of messages.
	mod.expect(mod.do("DELETE", "/api/messages/"+msgID, nil), 204, "moderator deletes message")
	ev = ws.waitFor("message.deleted")
	if ev.D["id"] != msgID {
		t.Fatalf("unexpected delete event: %v", ev.D)
	}

	// --- Direct messages.
	r = ulla.expect(ulla.do("POST", "/api/dms", map[string]string{"user_id": uweID}), 201, "open DM")
	dmID := str(r.body, "id")
	ulla.expect(ulla.do("POST", "/api/dms", map[string]string{"user_id": uweID}), 200, "open DM again")
	uwe.expect(uwe.do("POST", "/api/dms/"+dmID+"/messages", map[string]any{"content": "psst"}), 201, "send DM")
	ev = ws.waitFor("message.created")
	if ev.D["dm_id"] != dmID {
		t.Fatalf("unexpected DM event: %v", ev.D)
	}
	mod.expect(mod.do("GET", "/api/dms/"+dmID+"/messages", nil), 404, "foreign DM")

	// --- DM read receipts: shared only while both participants allow them.
	r = ulla.expect(ulla.do("POST", "/api/dms/"+dmID+"/messages", map[string]any{"content": "seen?"}), 201, "send DM back")
	seenID := str(r.body, "id")
	// Sending marks the conversation as read for the sender, which the peer sees.
	if ev = ws.waitFor("dm.read"); ev.D["user_id"] != uweID {
		t.Fatalf("unexpected read receipt after send: %v", ev.D)
	}
	uwe.expect(uwe.do("POST", "/api/dms/"+dmID+"/ack", map[string]string{"message_id": seenID}), 204, "peer acks DM")
	if ev = ws.waitFor("dm.read"); ev.D["dm_id"] != dmID || ev.D["user_id"] != uweID || ev.D["last_read_message_id"] != seenID {
		t.Fatalf("unexpected read receipt: %v", ev.D)
	}
	r = ulla.expect(ulla.do("GET", "/api/dms", nil), 200, "list DMs")
	if d := r.body["dms"].([]any)[0].(map[string]any); d["peer_last_read_message_id"] != seenID {
		t.Fatalf("peer read state missing: %v", d)
	}
	r = uwe.expect(uwe.do("PATCH", "/api/users/me", map[string]any{"read_receipts": false}), 200, "turn off read receipts")
	if r.body["user"].(map[string]any)["read_receipts"] != false {
		t.Fatalf("read receipts not saved: %v", r.body)
	}
	r = ulla.expect(ulla.do("GET", "/api/dms", nil), 200, "list DMs without receipts")
	if d := r.body["dms"].([]any)[0].(map[string]any); d["peer_last_read_message_id"] != nil {
		t.Fatalf("peer read state shared although turned off: %v", d)
	}

	// --- Threads: replies are listed per message and update its reply count.
	r = ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "thread root"}), 201, "thread root")
	rootID := str(r.body, "id")
	r = uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "a reply", "reply_to_id": rootID}), 201, "reply")
	replyID := str(r.body, "id")
	if ev = ws.waitFor("message.updated"); ev.D["id"] != rootID || ev.D["reply_count"] != 1.0 {
		t.Fatalf("reply count not published: %v", ev.D)
	}
	r = ulla.expect(ulla.do("GET", "/api/messages/"+rootID+"/replies", nil), 200, "thread")
	if reps := r.body["replies"].([]any); len(reps) != 1 || reps[0].(map[string]any)["id"] != replyID || r.body["message"].(map[string]any)["id"] != rootID {
		t.Fatalf("unexpected thread: %v", r.body)
	}
	uwe.expect(uwe.do("DELETE", "/api/messages/"+replyID, nil), 204, "delete reply")
	if ev = ws.waitFor("message.updated"); ev.D["id"] != rootID || ev.D["reply_count"] != 0.0 {
		t.Fatalf("reply count not lowered: %v", ev.D)
	}

	// --- Pins: channel pins need MANAGE_MESSAGES, DM participants can pin.
	ulla.expect(ulla.do("PUT", "/api/messages/"+rootID+"/pin", nil), 403, "member pins in channel")
	r = mod.expect(mod.do("PUT", "/api/messages/"+rootID+"/pin", nil), 200, "moderator pins")
	if r.body["pinned_at"] == nil || r.body["pinned_by"] != modID {
		t.Fatalf("pin not recorded: %v", r.body)
	}
	if ev = ws.waitFor("message.updated"); ev.D["id"] != rootID || ev.D["pinned_at"] == nil {
		t.Fatalf("pin not published: %v", ev.D)
	}
	r = ulla.expect(ulla.do("GET", "/api/channels/"+textID+"/pins", nil), 200, "channel pins")
	if pins := r.body["messages"].([]any); len(pins) != 1 || pins[0].(map[string]any)["id"] != rootID {
		t.Fatalf("unexpected pins: %v", r.body)
	}
	mod.expect(mod.do("DELETE", "/api/messages/"+rootID+"/pin", nil), 200, "moderator unpins")
	ulla.expect(ulla.do("PUT", "/api/messages/"+seenID+"/pin", nil), 200, "pin in DM")
	r = uwe.expect(uwe.do("GET", "/api/dms/"+dmID+"/pins", nil), 200, "DM pins")
	if len(r.body["messages"].([]any)) != 1 {
		t.Fatalf("unexpected DM pins: %v", r.body)
	}
	mod.expect(mod.do("GET", "/api/dms/"+dmID+"/pins", nil), 404, "foreign DM pins")

	// --- Media gallery: attachments with their message, images only by default.
	r = ulla.expect(ulla.do("GET", "/api/channels/"+textID+"/media", nil), 200, "media")
	items := r.body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["attachment"].(map[string]any)["id"] != fileID {
		t.Fatalf("unexpected media: %v", r.body)
	}
	r = ulla.expect(ulla.do("GET", "/api/channels/"+textID+"/media?before="+str(items[0].(map[string]any), "message_id"), nil), 200, "media page 2")
	if len(r.body["items"].([]any)) != 0 {
		t.Fatalf("unexpected second media page: %v", r.body)
	}

	// --- Word filter: whole words and wildcards, MANAGE_MESSAGES bypasses it.
	if err := a.Settings.Update(ctx, map[string]json.RawMessage{
		"moderation.word_filter_enabled": json.RawMessage(`true`), "moderation.blocked_words": json.RawMessage(`["darn", "*heck*"]`),
	}, nil); err != nil {
		t.Fatal(err)
	}
	r = ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "Oh DARN it"}), 422, "blocked word")
	if r.body["code"] != "blocked_word" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "darning socks"}), 201, "word inside another word")
	ulla.expect(ulla.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "what the hecking"}), 422, "wildcard word")
	ulla.expect(ulla.do("POST", "/api/dms/"+dmID+"/messages", map[string]any{"content": "darn"}), 422, "blocked word in DM")
	mod.expect(mod.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "darn"}), 201, "moderator bypass")

	// --- Custom emojis: MANAGE_SERVER uploads, everyone reacts, deleting removes reactions.
	emojiRole, err := a.Store.CreateRole(ctx, store.RoleInput{Name: "Emoji Manager", Permissions: 1 << 1, Position: 450})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.AddUserRole(ctx, modUser.ID, emojiRole.ID, nil); err != nil {
		t.Fatal(err)
	}
	a.Hub.UserChanged(ctx, modUser.ID)
	ulla.expect(ulla.upload("/api/emojis?name=nope", "nope.png", pngWithText(t, "x")), 403, "member uploads emoji")
	r = mod.expect(mod.upload("/api/emojis?name=Party_Blob", "blob.png", pngWithText(t, "x")), 201, "upload emoji")
	emojiID := str(r.body, "id")
	if r.body["name"] != "party_blob" || str(r.body, "url") == "" {
		t.Fatalf("unexpected emoji: %v", r.body)
	}
	if ev = ws.waitFor("emojis.update"); len(ev.D["emojis"].([]any)) != 1 {
		t.Fatalf("emoji list not published: %v", ev.D)
	}
	mod.expect(mod.upload("/api/emojis?name=party_blob", "blob.png", pngWithText(t, "x")), 409, "duplicate emoji name")
	mod.expect(mod.upload("/api/emojis?name=x", "blob.png", pngWithText(t, "x")), 422, "short emoji name")
	custom := "/api/messages/" + rootID + "/reactions/" + url.PathEscape("c:"+emojiID)
	ulla.expect(ulla.do("PUT", custom, nil), 204, "react with custom emoji")
	ulla.expect(ulla.do("PUT", "/api/messages/"+rootID+"/reactions/"+url.PathEscape("c:"+modID), nil), 422, "unknown custom emoji")
	mod.expect(mod.do("PATCH", "/api/emojis/"+emojiID, map[string]string{"name": "blob"}), 200, "rename emoji")
	mod.expect(mod.do("DELETE", "/api/emojis/"+emojiID, nil), 204, "delete emoji")
	r = ulla.expect(ulla.do("GET", "/api/messages/"+rootID, nil), 200, "message after emoji deletion")
	if len(r.body["reactions"].([]any)) != 0 {
		t.Fatalf("custom reaction kept: %v", r.body["reactions"])
	}

	// --- Events: members create, others answer, reminders reach going and maybe.
	start := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	r = ulla.expect(ulla.do("POST", "/api/events", map[string]any{"title": "Raid night", "starts_at": start, "channel_id": textID}), 201, "create event")
	eventID := str(r.body, "id")
	if rs := r.body["rsvps"].([]any); len(rs) != 1 || rs[0].(map[string]any)["status"] != "going" {
		t.Fatalf("creator not going: %v", r.body)
	}
	ws.waitFor("event.updated")
	ulla.expect(ulla.do("POST", "/api/events", map[string]any{"title": "Old", "starts_at": "2020-01-01T10:00:00Z"}), 422, "event in the past")
	uwe.expect(uwe.do("PUT", "/api/events/"+eventID+"/rsvp", map[string]string{"status": "maybe"}), 200, "rsvp maybe")
	uwe.expect(uwe.do("PUT", "/api/events/"+eventID+"/rsvp", map[string]string{"status": "sure"}), 422, "invalid rsvp")
	uwe.expect(uwe.do("PUT", "/api/events/"+eventID, map[string]any{"title": "Mine now", "starts_at": start}), 403, "edit foreign event")
	r = uwe.expect(uwe.do("GET", "/api/events", nil), 200, "list events")
	if evs := r.body["events"].([]any); len(evs) != 1 || len(evs[0].(map[string]any)["rsvps"].([]any)) != 2 {
		t.Fatalf("unexpected events: %v", r.body)
	}
	due, err := a.Store.ClaimReminders(ctx)
	if err != nil || len(due) != 1 || len(due[0].UserIDs) != 2 {
		t.Fatalf("reminders: %v %v", due, err)
	}
	a.Hub.SendEventReminders(ctx, due)
	if ev = ws.waitFor("event.reminder"); ev.D["id"] != eventID {
		t.Fatalf("unexpected reminder: %v", ev.D)
	}
	if again, _ := a.Store.ClaimReminders(ctx); len(again) != 0 {
		t.Fatalf("reminder sent twice: %v", again)
	}
	ulla.expect(ulla.do("DELETE", "/api/events/"+eventID, nil), 204, "delete event")
	if ev = ws.waitFor("event.deleted"); ev.D["id"] != eventID {
		t.Fatalf("unexpected deletion: %v", ev.D)
	}

	// --- Timeouts: MUTE_MEMBERS and a higher role; the member can read but not write.
	ulla.expect(ulla.do("PUT", "/api/moderation/users/"+uweID+"/timeout", map[string]any{"duration_seconds": 600}), 403, "member times out")
	mod.expect(mod.do("PUT", "/api/moderation/users/"+uweID+"/timeout", map[string]any{"duration_seconds": 10}), 422, "too short timeout")
	r = mod.expect(mod.do("PUT", "/api/moderation/users/"+uweID+"/timeout", map[string]any{"duration_seconds": 600, "reason": "spam"}), 200, "timeout")
	if r.body["timeout_until"] == nil {
		t.Fatalf("timeout not returned: %v", r.body)
	}
	for ev = ws.waitFor("user.updated"); ev.D["id"] != uweID; ev = ws.waitFor("user.updated") {
	}
	if ev.D["timeout_until"] == nil {
		t.Fatalf("timeout not published: %v", ev.D)
	}
	r = uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "let me talk"}), 403, "timed out member writes")
	if r.body["code"] != "timed_out" {
		t.Fatalf("unexpected error: %v", r.body)
	}
	uwe.expect(uwe.do("PUT", "/api/messages/"+rootID+"/reactions/"+url.PathEscape("👍"), nil), 403, "timed out member reacts")
	uwe.expect(uwe.do("GET", "/api/channels/"+textID+"/messages", nil), 200, "timed out member reads")
	mod.expect(mod.do("DELETE", "/api/moderation/users/"+uweID+"/timeout", nil), 200, "lift timeout")
	uwe.expect(uwe.do("POST", "/api/channels/"+textID+"/messages", map[string]any{"content": "thanks"}), 201, "write after timeout")
	past := time.Now().Add(-time.Second)
	if err := a.Store.SetTimeout(ctx, uweID, &past); err != nil {
		t.Fatal(err)
	}
	if ids, err := a.Store.ExpireTimeouts(ctx); err != nil || len(ids) != 1 || ids[0] != uweID {
		t.Fatalf("expired timeouts: %v %v", ids, err)
	}

	// --- Voice: password, join reply, SFU offer, moderation kick.
	f := ws.request("voice.join", "j1", map[string]any{"channel_id": voiceID})
	if f.T != "error" || f.D["code"] != "wrong_password" {
		t.Fatalf("join without password: %v", f)
	}
	f = ws.request("voice.join", "j2", map[string]any{"channel_id": voiceID, "password": "secret-pw"})
	if f.T != "ack" || f.D["channel_id"] != voiceID || len(f.D["ice_servers"].([]any)) == 0 {
		t.Fatalf("join: %v", f)
	}
	if audio := f.D["audio"].(map[string]any); audio["bitrate"].(float64) != 96000 {
		t.Fatalf("audio config: %v", audio)
	}
	offer := ws.waitFor("rtc.offer")
	if !strings.Contains(offer.D["sdp"].(string), "opus") {
		t.Fatal("subscriber offer has no Opus")
	}
	r = mod.expect(mod.do("GET", "/api/channels/"+voiceID+"/voice", nil), 200, "voice states")
	if len(r.body["voice_states"].([]any)) != 1 {
		t.Fatalf("voice states: %v", r.body)
	}
	mod.expect(mod.do("PUT", "/api/moderation/users/"+ullaID+"/voice", map[string]bool{"server_mute": true}), 200, "server mute")
	mod.expect(mod.do("POST", "/api/moderation/users/"+ullaID+"/voice-kick", nil), 204, "voice kick")
	ws.waitFor("voice.kicked")
	ulla.expect(ulla.do("PUT", "/api/moderation/users/"+uweID+"/voice", map[string]bool{"server_mute": true}), 403, "member mutes member")

	// --- Peer-to-peer calls: ring, accept, relay signaling, hang up.
	ws2, _ := dialWS(t, base, uwe.token)
	f = ws.request("call.invite", "c1", map[string]any{"user_id": uweID, "video": false})
	if f.T != "ack" {
		t.Fatalf("call invite: %v", f)
	}
	callID := f.D["call_id"]
	in := ws2.waitFor("call.incoming")
	if in.D["call_id"] != callID || in.D["from"] != ullaID {
		t.Fatalf("incoming call: %v", in.D)
	}
	if f = ws2.request("call.accept", "c2", map[string]any{"call_id": callID}); f.T != "ack" {
		t.Fatalf("accept: %v", f)
	}
	ws.waitFor("call.accepted")
	ws.send("call.signal", "", map[string]any{"call_id": callID, "data": map[string]string{"type": "offer", "sdp": "v=0"}})
	sig := ws2.waitFor("call.signal")
	if d, _ := sig.D["data"].(map[string]any); d["type"] != "offer" {
		t.Fatalf("relayed signal: %v", sig.D)
	}
	if f = ws.request("call.hangup", "c3", map[string]any{"call_id": callID, "transport": "p2p"}); f.T != "ack" {
		t.Fatalf("hangup: %v", f)
	}
	ws2.waitFor("call.ended")
	notice := ws2.waitFor("message.created")
	if notice.D["kind"] != "call" || notice.D["dm_id"] != dmID {
		t.Fatalf("call notice: %v", notice.D)
	}

	// --- Bans end sessions and connections.
	mod.expect(mod.do("POST", "/api/moderation/users/"+ullaID+"/ban", map[string]any{"reason": "test", "duration_hours": 1}), 201, "ban")
	ws.waitFor("session.revoked")
	ulla.expect(ulla.do("GET", "/api/users/me", nil), 401, "banned token")
	relogin := &client{t: t, base: base}
	relogin.expect(relogin.do("POST", "/api/auth/login", map[string]string{"login": "ulla", "password": adminPassword}), 403, "banned login")
	r = mod.expect(mod.do("GET", "/api/moderation/bans", nil), 200, "list bans")
	if len(r.body["bans"].([]any)) == 0 {
		t.Fatal("ban not listed")
	}
}
