package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/fedchat"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// upload sends a file as a multipart attachment and returns its id.
func (c *fedClient) upload(name string, data []byte) string {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	req, err := http.NewRequest("POST", c.base+"/api/files", &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusCreated {
		c.t.Fatalf("upload: status %d: %s", res.StatusCode, raw)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		c.t.Fatal(err)
	}
	return out.ID
}

func errorCode(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	code, _ := out["code"].(string)
	return code
}

func findByKey(list []any, key, value string) map[string]any {
	for _, v := range list {
		if m, ok := v.(map[string]any); ok && m[key] == value {
			return m
		}
	}
	return nil
}

func TestSharedChannels(t *testing.T) {
	ownerURL := os.Getenv("HELIUM_TEST_DATABASE_URL")
	redisURL := os.Getenv("HELIUM_TEST_REDIS_URL")
	if ownerURL == "" || redisURL == "" {
		t.Skip("HELIUM_TEST_DATABASE_URL and HELIUM_TEST_REDIS_URL are not set")
	}
	ctx := context.Background()
	a := startFedServer(t, ownerURL, redisURL, "Server A")
	b := startFedServer(t, peerDatabase(t, ownerURL), nextRedisDB(t, redisURL), "Server B")
	browser := noRedirects(a.tls)

	adminA := a.client(t, browser)
	adminA.login("admin", adminPassword)
	adminB := b.client(t, browser)
	adminB.login("admin", adminPassword)

	newMember := func(s *fedServer, name string) (*store.User, *fedClient) {
		t.Helper()
		role, err := s.app.Store.GetRoleBySystemKey(ctx, "user")
		if err != nil {
			t.Fatal(err)
		}
		u, err := s.app.Auth.CreateUser(ctx, auth.CreateUserInput{Username: name, DisplayName: strings.ToUpper(name[:1]) + name[1:], Password: adminPassword, RoleIDs: []string{role.ID}})
		if err != nil {
			t.Fatal(err)
		}
		c := s.client(t, browser)
		c.login(name, adminPassword)
		return u, c
	}
	carol, carolA := newMember(a, "carol")
	dave, daveB := newMember(b, "dave")

	// --- Connect both servers without trusting each other's users.
	preview := adminA.must(200, "preview B", "POST", "/api/admin/federation/preview", map[string]string{"url": b.base})
	adminA.must(201, "add B", "POST", "/api/admin/federation/peers", map[string]any{
		"url": b.base, "fingerprint": preview["fingerprint"], "trust_inbound": false, "default_role_id": nil, "require_approval": false,
	})
	previewA := adminB.must(200, "preview A", "POST", "/api/admin/federation/preview", map[string]string{"url": a.base})
	adminB.must(201, "add A", "POST", "/api/admin/federation/peers", map[string]any{
		"url": a.base, "fingerprint": previewA["fingerprint"], "trust_inbound": false, "default_role_id": nil, "require_approval": false,
	})
	peerB := peerByURL(t, adminA, b.base)
	if peerB["status"] != "active" {
		t.Fatalf("B on A: %v", peerB)
	}
	peerBID := peerB["id"].(string)
	serverA, _ := adminA.must(200, "identity", "GET", "/api/admin/federation", nil)["server"].(map[string]any)
	serverAID := serverA["server_id"].(string)
	serverB, _ := adminB.must(200, "identity", "GET", "/api/admin/federation", nil)["server"].(map[string]any)
	serverBID := serverB["server_id"].(string)

	// --- A shares a text channel with B.
	lobby := adminA.must(201, "create channel", "POST", "/api/channels", map[string]any{"kind": "text", "name": "lobby", "topic": "Everyone welcome"})
	lobbyID := lobby["id"].(string)
	voice := adminA.must(201, "create voice channel", "POST", "/api/channels", map[string]any{"kind": "voice", "name": "talk"})
	if status, _, _ := adminA.do("POST", "/api/admin/federation/peers/"+peerBID+"/shares", map[string]string{"channel_id": voice["id"].(string)}); status != 422 {
		t.Fatalf("sharing a voice channel: %d", status)
	}
	share := adminA.must(201, "share", "POST", "/api/admin/federation/peers/"+peerBID+"/shares", map[string]string{"channel_id": lobbyID})
	if _, out, _ := adminA.do("POST", "/api/admin/federation/peers/"+peerBID+"/shares", map[string]string{"channel_id": lobbyID}); errorCode(out) != "shared_channel_exists" {
		t.Fatalf("sharing twice: %v", out)
	}
	if status, _, _ := carolA.do("POST", "/api/admin/federation/peers/"+peerBID+"/shares", map[string]string{"channel_id": lobbyID}); status != 403 {
		t.Fatalf("member shares a channel: %d", status)
	}

	// Carol writes before B accepts: the message arrives with the history.
	early := carolA.must(201, "early message", "POST", "/api/channels/"+lobbyID+"/messages", map[string]any{"content": "Hello from A"})
	earlyID := early["id"].(string)

	// --- The offer reaches B with the next sync.
	if err := a.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	overviewB := adminB.must(200, "overview B", "GET", "/api/admin/federation", nil)
	links, _ := overviewB["links"].([]any)
	offer := findByKey(links, "remote_channel_id", lobbyID)
	if offer == nil || offer["offered"] != true || offer["channel_id"] != nil || offer["remote_name"] != "lobby" {
		t.Fatalf("offer on B: %v", overviewB["links"])
	}
	linkID := offer["id"].(string)
	if status, _, _ := daveB.do("POST", "/api/admin/federation/links/"+linkID+"/accept", map[string]any{"name": "x"}); status != 403 {
		t.Fatalf("member accepts: %d", status)
	}
	accepted := adminB.must(200, "accept", "POST", "/api/admin/federation/links/"+linkID+"/accept", map[string]any{"name": "a-lobby"})
	copyID, _ := accepted["channel_id"].(string)
	if copyID == "" {
		t.Fatalf("accepted link: %v", accepted)
	}

	// The copy carries A's history and shows where it comes from.
	got, err := b.app.Store.GetMessage(ctx, earlyID)
	if err != nil || got.ChannelID == nil || *got.ChannelID != copyID || got.Content != "Hello from A" {
		t.Fatalf("history on B: %+v, %v", got, err)
	}
	carolOnB, err := b.app.Store.GetUserByHome(ctx, serverAID, carol.ID)
	if err != nil || carolOnB.AccountStatus != store.StatusRemote || got.AuthorID == nil || *got.AuthorID != carolOnB.ID {
		t.Fatalf("carol on B: %+v, %v (author %v)", carolOnB, err, got.AuthorID)
	}
	if !strings.HasPrefix(carolOnB.Username, "carol.") {
		t.Fatalf("user name of carol on B: %s", carolOnB.Username)
	}
	ch := daveB.must(200, "copy on B", "GET", "/api/channels/"+copyID, nil)
	fed, _ := ch["federation"].(map[string]any)
	host, _ := fed["host"].(map[string]any)
	if fed == nil || fed["available"] != true || host["server_id"] != serverAID || ch["topic"] != "Everyone welcome" {
		t.Fatalf("copy view on B: %v", ch)
	}
	// Clients know authors of other servers, marked as such.
	users, _ := daveB.must(200, "users on B", "GET", "/api/users", nil)["users"].([]any)
	if u := findByKey(users, "id", carolOnB.ID); u == nil || u["is_remote"] != true {
		t.Fatalf("carol in B's directory: %v", u)
	}
	if u := findByKey(users, "id", dave.ID); u == nil || u["is_remote"] != false {
		t.Fatalf("dave in B's directory: %v", u)
	}

	// A knows that B subscribed.
	overviewA := adminA.must(200, "overview A", "GET", "/api/admin/federation", nil)
	sh := findByKey(overviewA["shares"].([]any), "id", share["id"].(string))
	if sh == nil || sh["subscribed"] != true {
		t.Fatalf("share on A: %v", overviewA["shares"])
	}
	chA := carolA.must(200, "lobby on A", "GET", "/api/channels/"+lobbyID, nil)
	if fedA, _ := chA["federation"].(map[string]any); fedA == nil || fedA["host"] != nil || len(fedA["servers"].([]any)) != 1 {
		t.Fatalf("lobby view on A: %v", chA)
	}

	// --- Dave writes on B: the message is stored on A first.
	hi := daveB.must(201, "dave writes", "POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "Hi from B", "reply_to_id": earlyID})
	hiID := hi["id"].(string)
	onA, err := a.app.Store.GetMessage(ctx, hiID)
	if err != nil || onA.ChannelID == nil || *onA.ChannelID != lobbyID || onA.Content != "Hi from B" || onA.ReplyToID == nil || *onA.ReplyToID != earlyID {
		t.Fatalf("dave's message on A: %+v, %v", onA, err)
	}
	daveOnA, err := a.app.Store.GetUserByHome(ctx, serverBID, dave.ID)
	if err != nil || daveOnA.AccountStatus != store.StatusRemote || *onA.AuthorID != daveOnA.ID {
		t.Fatalf("dave on A: %+v, %v", daveOnA, err)
	}
	// Remote accounts cannot sign in.
	if status, _, _ := a.client(t, browser).do("POST", "/api/auth/login", map[string]string{"login": daveOnA.Username, "password": adminPassword}); status == 200 {
		t.Fatal("a remote account signed in")
	}

	// --- Carol answers on A and mentions dave: B gets the message with the
	// mention mapped to dave's own account.
	answer := carolA.must(201, "carol answers", "POST", "/api/channels/"+lobbyID+"/messages", map[string]any{"content": "Welcome <@" + daveOnA.ID + ">!", "reply_to_id": hiID})
	answerID := answer["id"].(string)
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = b.app.Store.GetMessage(ctx, answerID)
	if err != nil || got.Content != "Welcome <@"+dave.ID+">!" || !slices.Contains(got.Mentions, dave.ID) || got.ReplyToID == nil || *got.ReplyToID != hiID {
		t.Fatalf("carol's answer on B: %+v, %v", got, err)
	}

	// --- Dave edits his message; carol cannot edit it on A.
	daveB.must(200, "dave edits", "PATCH", "/api/messages/"+hiID, map[string]any{"content": "Hi from B (edited)"})
	if onA, _ = a.app.Store.GetMessage(ctx, hiID); onA.Content != "Hi from B (edited)" || onA.EditedAt == nil {
		t.Fatalf("edit on A: %+v", onA)
	}
	if status, _, _ := carolA.do("PATCH", "/api/messages/"+hiID, map[string]any{"content": "hijacked"}); status != 403 {
		t.Fatalf("carol edits dave's message: %d", status)
	}
	carolA.must(200, "carol edits", "PATCH", "/api/messages/"+answerID, map[string]any{"content": "Welcome, <@" + daveOnA.ID + ">!"})
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ = b.app.Store.GetMessage(ctx, answerID); got.Content != "Welcome, <@"+dave.ID+">!" || got.EditedAt == nil {
		t.Fatalf("carol's edit on B: %+v", got)
	}
	// Dave's own message keeps its content on B.
	if got, _ = b.app.Store.GetMessage(ctx, hiID); got.Content != "Hi from B (edited)" {
		t.Fatalf("dave's message on B: %+v", got)
	}

	// --- Reactions in both directions.
	thumbs := url.PathEscape("👍")
	party := url.PathEscape("🎉")
	daveB.do("PUT", "/api/messages/"+answerID+"/reactions/"+thumbs, nil)
	carolA.do("PUT", "/api/messages/"+hiID+"/reactions/"+party, nil)
	carolA.do("PUT", "/api/messages/"+answerID+"/reactions/"+thumbs, nil)
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	reactions := func(s *fedServer, id string) map[string][]string {
		m, err := s.app.Store.GetMessage(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, r := range m.Reactions {
			out[r.Emoji] = r.UserIDs
		}
		return out
	}
	if r := reactions(a, answerID)["👍"]; !slices.Equal(r, []string{daveOnA.ID, carol.ID}) {
		t.Fatalf("reactions on A: %v", reactions(a, answerID))
	}
	if r := reactions(b, answerID)["👍"]; !slices.Equal(r, []string{dave.ID, carolOnB.ID}) {
		t.Fatalf("reactions on B: %v", reactions(b, answerID))
	}
	if r := reactions(b, hiID)["🎉"]; !slices.Equal(r, []string{carolOnB.ID}) {
		t.Fatalf("carol's reaction on B: %v", reactions(b, hiID))
	}
	daveB.do("DELETE", "/api/messages/"+answerID+"/reactions/"+thumbs, nil)
	if r := reactions(a, answerID)["👍"]; !slices.Equal(r, []string{carol.ID}) {
		t.Fatalf("removed reaction on A: %v", reactions(a, answerID))
	}
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	if r := reactions(b, answerID)["👍"]; !slices.Equal(r, []string{carolOnB.ID}) {
		t.Fatalf("removed reaction on B: %v", reactions(b, answerID))
	}

	// --- Attachments in both directions.
	fileB := bytes.Repeat([]byte("dave's notes\n"), 100)
	fileIDB := daveB.upload("notes.txt", fileB)
	withFile := daveB.must(201, "dave sends a file", "POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "", "attachment_ids": []string{fileIDB}})
	onA, err = a.app.Store.GetMessage(ctx, withFile["id"].(string))
	if err != nil || len(onA.Attachments) != 1 || onA.Attachments[0].OriginalName != "notes.txt" {
		t.Fatalf("dave's file on A: %+v, %v", onA, err)
	}
	if sum := sha256.Sum256(fileB); !bytes.Equal(onA.Attachments[0].SHA256, sum[:]) {
		t.Fatal("dave's file on A has other content")
	}
	fileA := bytes.Repeat([]byte("carol's plan\n"), 50)
	fileIDA := carolA.upload("plan.txt", fileA)
	withFileA := carolA.must(201, "carol sends a file", "POST", "/api/channels/"+lobbyID+"/messages", map[string]any{"content": "The plan", "attachment_ids": []string{fileIDA}})
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = b.app.Store.GetMessage(ctx, withFileA["id"].(string))
	if err != nil || len(got.Attachments) != 1 || got.Attachments[0].OriginalName != "plan.txt" {
		t.Fatalf("carol's file on B: %+v, %v", got, err)
	}
	if sum := sha256.Sum256(fileA); !bytes.Equal(got.Attachments[0].SHA256, sum[:]) {
		t.Fatal("carol's file on B has other content")
	}
	// Files that are not part of a shared channel cannot be downloaded by
	// the other server.
	private := carolA.upload("private.txt", []byte("secret"))
	if _, err := b.app.Store.FederationFile(ctx, serverAID, private); err == nil {
		t.Fatal("unexpected copy of a private file")
	}
	if f, err := a.app.SharedChannels.FileFor(ctx, mustPeer(t, a, serverBID), private); err == nil {
		t.Fatalf("private file offered to B: %+v", f)
	}

	// --- Deletions.
	// Dave deletes his message: gone on A too.
	daveB.must(204, "dave deletes", "DELETE", "/api/messages/"+withFile["id"].(string), nil)
	if onA, _ = a.app.Store.GetMessage(ctx, withFile["id"].(string)); onA.DeletedAt == nil {
		t.Fatal("dave's deletion did not reach A")
	}
	// A moderator of B removes carol's message on B only, and it stays
	// removed when A changes it later.
	adminB.must(204, "B removes carol's message", "DELETE", "/api/messages/"+withFileA["id"].(string), nil)
	if onA, _ = a.app.Store.GetMessage(ctx, withFileA["id"].(string)); onA.DeletedAt != nil {
		t.Fatal("B's moderator removed carol's message on A")
	}
	carolA.must(200, "carol edits the removed message", "PATCH", "/api/messages/"+withFileA["id"].(string), map[string]any{"content": "The new plan"})
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ = b.app.Store.GetMessage(ctx, withFileA["id"].(string)); got.DeletedAt == nil {
		t.Fatal("a message removed on B came back")
	}
	// Carol deletes her answer on A: gone on B.
	carolA.must(204, "carol deletes", "DELETE", "/api/messages/"+answerID, nil)
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ = b.app.Store.GetMessage(ctx, answerID); got.DeletedAt == nil {
		t.Fatal("carol's deletion did not reach B")
	}

	// --- A times dave out: B's server cannot write for him.
	adminA.must(200, "time out dave", "PUT", "/api/moderation/users/"+daveOnA.ID+"/timeout", map[string]any{"duration_seconds": 600})
	if _, out, _ := daveB.do("POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "Can I still talk?"}); errorCode(out) != "timed_out" {
		t.Fatalf("message of a timed out user: %v", out)
	}
	adminA.must(200, "lift timeout", "DELETE", "/api/moderation/users/"+daveOnA.ID+"/timeout", nil)
	daveB.must(201, "dave writes again", "POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "Thanks"})

	// --- A forged request for another server's user is refused.
	forged := fedchat.User{ServerID: serverAID, UserID: carol.ID, Username: "carol"}
	err = b.app.Federation.Call(ctx, mustPeer(t, b, serverAID), fedchat.PathSend, fedchat.SendRequest{
		ChannelID: lobbyID, ID: uuid.Must(uuid.NewV7()).String(), Author: "x", Users: map[string]fedchat.User{"x": forged}, Content: "forged",
	}, nil)
	if e, ok := apperr.As(err); !ok || e.Code != "shared_channel_foreign_user" {
		t.Fatalf("forged author: %v", err)
	}

	// --- A stops sharing: the copy on B stays readable but closed.
	adminA.must(204, "unshare", "DELETE", "/api/admin/federation/shares/"+share["id"].(string), nil)
	if err := a.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	ch = daveB.must(200, "copy after unshare", "GET", "/api/channels/"+copyID, nil)
	if fed, _ := ch["federation"].(map[string]any); fed == nil || fed["available"] != false {
		t.Fatalf("copy after unshare: %v", ch)
	}
	if _, out, _ := daveB.do("POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "Anyone?"}); errorCode(out) != "shared_channel_unavailable" {
		t.Fatalf("writing in a withdrawn copy: %v", out)
	}
	list := daveB.must(200, "history after unshare", "GET", "/api/channels/"+copyID+"/messages", nil)
	if msgs, _ := list["messages"].([]any); len(msgs) == 0 {
		t.Fatal("the copy lost its history")
	}
	if status, _, _ := adminB.do("POST", "/api/admin/federation/links/"+linkID+"/accept", map[string]any{}); status == 200 {
		t.Fatal("accepted a withdrawn offer again")
	}

	// --- Sharing again lets B continue; leaving deletes the copy.
	share = adminA.must(201, "share again", "POST", "/api/admin/federation/peers/"+peerBID+"/shares", map[string]string{"channel_id": lobbyID})
	if err := a.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	// B's sync reports its existing copy; A resumes the delivery.
	if err := b.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	back := carolA.must(201, "carol writes after resharing", "POST", "/api/channels/"+lobbyID+"/messages", map[string]any{"content": "We are back"})
	if err := a.app.SharedChannels.DeliverNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err = b.app.Store.GetMessage(ctx, back["id"].(string)); err != nil || got.Content != "We are back" {
		t.Fatalf("message after resharing: %+v, %v", got, err)
	}
	daveB.must(201, "dave writes after resharing", "POST", "/api/channels/"+copyID+"/messages", map[string]any{"content": "Great"})

	adminB.must(204, "leave", "POST", "/api/admin/federation/links/"+linkID+"/leave", nil)
	if status, _, _ := daveB.do("GET", "/api/channels/"+copyID, nil); status != 404 {
		t.Fatalf("copy after leaving: %d", status)
	}
	overviewA = adminA.must(200, "overview A after leave", "GET", "/api/admin/federation", nil)
	if sh = findByKey(overviewA["shares"].([]any), "id", share["id"].(string)); sh == nil || sh["subscribed"] != false {
		t.Fatalf("share after B left: %v", overviewA["shares"])
	}
	// The offer stays and can be accepted again.
	overviewB = adminB.must(200, "overview B after leave", "GET", "/api/admin/federation", nil)
	if l := findByKey(overviewB["links"].([]any), "id", linkID); l == nil || l["offered"] != true || l["channel_id"] != nil {
		t.Fatalf("offer after leaving: %v", overviewB["links"])
	}
}

func mustPeer(t *testing.T, s *fedServer, serverID string) *store.FederationPeer {
	t.Helper()
	p, err := s.app.Federation.Peer(context.Background(), serverID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
