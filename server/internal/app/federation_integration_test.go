package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ArgonHC/Helium/server/internal/app"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/config"
	"github.com/ArgonHC/Helium/server/internal/db"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// The federation test runs two complete servers in this process. The second
// one uses the database <test database>_peer (created when missing, which
// needs the CREATEDB privilege) and the next Redis database.

type fedServer struct {
	app  *app.App
	base string
	// tls trusts the test certificate (the same for all test servers).
	tls *http.Client
}

type fedClient struct {
	t      *testing.T
	http   *http.Client
	base   string
	token  string
	cookie map[string]string
}

func (c *fedClient) do(method, rawURL string, body any, hdr ...string) (int, map[string]any, http.Header) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	if strings.HasPrefix(rawURL, "/") {
		rawURL = c.base + rawURL
	}
	req, err := http.NewRequest(method, rawURL, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	var cookies []string
	for k, v := range c.cookie {
		cookies = append(cookies, k+"="+v)
	}
	if len(cookies) > 0 {
		req.Header.Set("Cookie", strings.Join(cookies, "; "))
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, sc := range res.Cookies() {
		if sc.MaxAge < 0 || sc.Value == "" {
			delete(c.cookie, sc.Name)
		} else {
			c.cookie[sc.Name] = sc.Value
		}
	}
	var out map[string]any
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 && raw[0] == '{' {
		_ = json.Unmarshal(raw, &out)
	}
	if len(raw) > 0 && raw[0] == '[' {
		var list []any
		_ = json.Unmarshal(raw, &list)
		out = map[string]any{"list": list}
	}
	return res.StatusCode, out, res.Header
}

func (c *fedClient) must(want int, what, method, path string, body any, hdr ...string) map[string]any {
	c.t.Helper()
	status, out, _ := c.do(method, path, body, hdr...)
	if status != want {
		c.t.Fatalf("%s: status %d, want %d: %v", what, status, want, out)
	}
	return out
}

// withDatabase returns url with another database name.
func withDatabase(t *testing.T, raw, name string) string {
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func peerDatabase(t *testing.T, ownerURL string) string {
	ctx := context.Background()
	u, err := url.Parse(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/") + "_peer"
	if v := os.Getenv("HELIUM_TEST_PEER_DATABASE_URL"); v != "" {
		return v
	}
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Skipf("cannot create the peer database %s: %v", name, err)
		}
	}
	return withDatabase(t, ownerURL, name)
}

func nextRedisDB(t *testing.T, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(u.Path, "/"))
	u.Path = "/" + strconv.Itoa((n+1)%16)
	return u.String()
}

func startFedServer(t *testing.T, ownerURL, redisURL, name string) *fedServer {
	t.Helper()
	ctx := context.Background()
	if err := db.MigrateDownAll(ownerURL); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if _, err := db.MigrateUp(ownerURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	var handler http.Handler = http.NotFoundHandler()
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	base := "https://" + ts.Listener.Addr().String()
	cfg := &config.Config{
		Domain: "localhost", PublicURL: base, PublicIP: netip.MustParseAddr("127.0.0.1"),
		DatabaseURL: ownerURL, RedisURL: redisURL,
		JWTSecret: keys.RandomBytes(32), EncryptionKey: keys.RandomBytes(32), TURNSecret: keys.RandomToken(24),
		UploadMaxMB: 25, RegistrationMode: "open", UpdateCheckInterval: 24 * time.Hour,
		UpdateRepository: "ArgonHC/Helium", DataDir: t.TempDir(), BackupDir: t.TempDir(), TURNPort: 3478, TURNTTL: time.Hour,
	}
	var logOut io.Writer = io.Discard
	if os.Getenv("HELIUM_TEST_LOG") != "" {
		logOut = os.Stderr
	}
	a, err := app.New(ctx, cfg, slog.New(slog.NewTextHandler(logOut, nil)).With("server", name))
	if err != nil {
		t.Fatalf("app: %v", err)
	}
	t.Cleanup(a.Close)
	if err := a.Redis.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	if err := a.Settings.Update(ctx, map[string]json.RawMessage{
		settings.ServerName: json.RawMessage(strconv.Quote(name)), settings.MFARequiredForAdmins: json.RawMessage("false"),
	}, nil); err != nil {
		t.Fatal(err)
	}
	role, err := a.Store.GetRoleBySystemKey(ctx, "administrator")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Auth.CreateUser(ctx, auth.CreateUserInput{Username: "admin", Password: adminPassword, RoleIDs: []string{role.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := a.InitRealtime(ctx); err != nil {
		t.Fatalf("realtime: %v", err)
	}
	handler = a.Handler(time.Now())
	ts.StartTLS()
	t.Cleanup(ts.Close)
	a.Federation.SetHTTPClient(noRedirects(ts.Client()))
	return &fedServer{app: a, base: base, tls: ts.Client()}
}

func noRedirects(c *http.Client) *http.Client {
	return &http.Client{Transport: c.Transport, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (s *fedServer) client(t *testing.T, base *http.Client) *fedClient {
	return &fedClient{t: t, http: base, base: s.base, cookie: map[string]string{}}
}

func (c *fedClient) login(user, password string) {
	c.t.Helper()
	out := c.must(200, "login "+user, "POST", "/api/auth/login", map[string]string{"login": user, "password": password})
	c.token, _ = out["access_token"].(string)
}

func peerByURL(t *testing.T, c *fedClient, u string) map[string]any {
	t.Helper()
	out := c.must(200, "list peers", "GET", "/api/admin/federation", nil)
	peers, _ := out["peers"].([]any)
	for _, p := range peers {
		m := p.(map[string]any)
		if m["url"] == u {
			return m
		}
	}
	t.Fatalf("peer %s not listed: %v", u, out)
	return nil
}

func TestFederation(t *testing.T) {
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

	// Alice is a member of B.
	userRole, err := b.app.Store.GetRoleBySystemKey(ctx, "user")
	if err != nil {
		t.Fatal(err)
	}
	alice, err := b.app.Auth.CreateUser(ctx, auth.CreateUserInput{Username: "alice", DisplayName: "Alice", Password: adminPassword, RoleIDs: []string{userRole.ID}})
	if err != nil {
		t.Fatal(err)
	}

	// --- A adds B and trusts B's users. B has not added A yet.
	adminA.must(400, "self", "POST", "/api/admin/federation/preview", map[string]string{"url": a.base})
	preview := adminA.must(200, "preview B", "POST", "/api/admin/federation/preview", map[string]string{"url": strings.TrimPrefix(b.base, "https://")})
	if preview["name"] != "Server B" || preview["url"] != b.base {
		t.Fatalf("preview: %v", preview)
	}
	adminA.must(409, "wrong fingerprint", "POST", "/api/admin/federation/peers", map[string]any{
		"url": b.base, "fingerprint": "0000 0000 0000 0000 0000 0000 0000 0000", "trust_inbound": true, "default_role_id": nil, "require_approval": false,
	})
	peerB := adminA.must(201, "add B", "POST", "/api/admin/federation/peers", map[string]any{
		"url": b.base, "fingerprint": preview["fingerprint"], "trust_inbound": true, "default_role_id": nil, "require_approval": false,
	})
	if peerB["status"] != "pending" || peerB["last_error"] != "not_added" {
		t.Fatalf("B must wait for the other side: %v", peerB)
	}
	adminA.must(409, "add twice", "POST", "/api/admin/federation/preview", map[string]string{"url": b.base})
	cfg := adminA.must(200, "auth config", "GET", "/api/auth/config", nil)
	if list, _ := cfg["federation"].([]any); len(list) != 0 {
		t.Fatalf("pending servers must not be offered for sign-in: %v", cfg["federation"])
	}

	// --- B adds A without trusting A's users: the connection becomes active
	// on both sides, with trust from A to B only.
	previewA := adminB.must(200, "preview A", "POST", "/api/admin/federation/preview", map[string]string{"url": a.base})
	peerA := adminB.must(201, "add A", "POST", "/api/admin/federation/peers", map[string]any{
		"url": a.base, "fingerprint": previewA["fingerprint"], "trust_inbound": false, "default_role_id": nil, "require_approval": false,
	})
	if peerA["status"] != "active" || peerA["trust"] != "outbound" {
		t.Fatalf("A on B: %v", peerA)
	}
	peerB = peerByURL(t, adminA, b.base)
	if peerB["status"] != "active" || peerB["trust"] != "inbound" {
		t.Fatalf("B on A: %v", peerB)
	}
	// The activating request already carried B's online count and version.
	if peerB["online_users"] == nil || peerB["remote_version"] == nil {
		t.Fatalf("B on A has no status from the activating sync: %v", peerB)
	}
	peerBID := peerB["id"].(string)
	serverA, _ := adminA.must(200, "identity", "GET", "/api/admin/federation", nil)["server"].(map[string]any)
	serverAID := serverA["server_id"].(string)
	servers := adminA.must(200, "connected servers", "GET", "/api/federation/servers", nil)
	if list, _ := servers["list"].([]any); len(list) != 1 || list[0].(map[string]any)["trust"] != "inbound" {
		t.Fatalf("connected servers: %v", servers)
	}

	// Unsigned and foreign requests are rejected.
	anon := a.client(t, browser)
	if status, _, _ := anon.do("POST", "/api/federation/v1/sync", map[string]any{}); status != 401 {
		t.Fatalf("unsigned sync: %d", status)
	}

	// --- Alice signs in on A with her account of B.
	signIn := func(c *fedClient, expectError string) map[string]any {
		t.Helper()
		guest := a.client(t, browser)
		status, _, hdr := guest.do("GET", "/api/auth/federation/start?server="+peerBID, nil)
		loc, _ := url.Parse(hdr.Get("Location"))
		if expectError != "" && status == http.StatusSeeOther {
			if !strings.Contains(loc.Fragment, "error="+expectError) {
				t.Fatalf("start: want error %s, got %s", expectError, loc)
			}
			return nil
		}
		if status != http.StatusFound || !strings.HasPrefix(loc.String(), b.base+"/federation/authorize?") {
			t.Fatalf("start: %d %s", status, loc)
		}
		q := loc.Query()
		if q.Get("server") != serverAID {
			t.Fatalf("authorize server %q, want %q", q.Get("server"), serverAID)
		}
		info := c.must(200, "authorize info", "GET", "/api/federation/authorize?server="+serverAID+"&state="+q.Get("state"), nil)
		if info["user_allowed"] != true {
			t.Fatalf("authorize info: %v", info)
		}
		out := c.must(200, "authorize", "POST", "/api/federation/authorize", map[string]string{"server": serverAID, "state": q.Get("state"), "nonce": q.Get("nonce")})
		callback := out["redirect"].(string)
		status, _, hdr = guest.do("GET", callback, nil)
		loc, _ = url.Parse(hdr.Get("Location"))
		if expectError != "" {
			if status != http.StatusSeeOther || !strings.Contains(loc.Fragment, "error="+expectError) {
				t.Fatalf("callback: want error %s, got %d %s", expectError, status, loc)
			}
			return nil
		}
		if status != http.StatusSeeOther || loc.Fragment != "sso=1" {
			t.Fatalf("callback: %d %s", status, loc)
		}
		// Replaying the callback fails.
		if _, _, hdr2 := guest.do("GET", callback, nil); !strings.Contains(hdr2.Get("Location"), "error=federation_login_expired") {
			t.Fatalf("replayed callback: %s", hdr2.Get("Location"))
		}
		sess := guest.must(200, "refresh", "POST", "/api/auth/refresh", nil, "X-Helium-Request", "1", "Origin", a.base)
		guest.token, _ = sess["access_token"].(string)
		return map[string]any{"client": guest, "user": sess["user"]}
	}
	aliceB := b.client(t, browser)
	aliceB.login("alice", adminPassword)
	if peerA = peerByURL(t, adminB, a.base); peerA["remote_trusts_us"] != true {
		t.Fatalf("B must know that A trusts it: %v", peerA)
	}
	res := signIn(aliceB, "")
	aliceA := res["client"].(*fedClient)
	user := res["user"].(map[string]any)
	if user["username"] != "alice" || user["display_name"] != "Alice" || user["home_server_id"] == nil {
		t.Fatalf("federated account: %v", user)
	}
	aliceA.must(200, "API as federated user", "GET", "/api/users/me", nil)
	// Trust is not transitive: A's account of alice cannot sign in elsewhere.
	aliceA.must(403, "not a home user", "POST", "/api/federation/authorize", map[string]string{"server": peerB["server_id"].(string), "state": keys.RandomToken(24), "nonce": keys.RandomToken(24)})
	// Local password changes are refused for federated accounts.
	aliceA.must(403, "password change", "POST", "/api/users/me/password", map[string]string{"current_password": "", "new_password": "Another-Long-Password-1"})

	// A second sign-in reuses the account.
	res = signIn(aliceB, "")
	if res["user"].(map[string]any)["id"] != user["id"] {
		t.Fatal("second sign-in created another account")
	}
	aliceA = res["client"].(*fedClient)

	// --- A withdraws trust: the session ends and new sign-ins fail.
	adminA.must(200, "withdraw trust", "PATCH", "/api/admin/federation/peers/"+peerBID, map[string]any{"trust_inbound": false, "default_role_id": nil, "require_approval": false})
	if status, _, _ := aliceA.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1", "Origin", a.base); status != 401 {
		t.Fatalf("refresh after trust withdrawal: %d", status)
	}
	signIn(aliceB, "federation_untrusted")

	// --- Trust again, with approval for new accounts.
	adminA.must(200, "trust again", "PATCH", "/api/admin/federation/peers/"+peerBID, map[string]any{"trust_inbound": true, "default_role_id": nil, "require_approval": true})
	res = signIn(aliceB, "")
	aliceA = res["client"].(*fedClient)

	// --- B disables alice: A ends her sessions at the next sync.
	if _, err := b.app.Store.SetAccountStatus(ctx, alice.ID, store.StatusDisabled, nil); err != nil {
		t.Fatal(err)
	}
	b.app.Auth.InvalidateUser(ctx, alice.ID)
	if err := a.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := aliceA.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1", "Origin", a.base); status != 401 {
		t.Fatalf("refresh after the home server disabled the user: %d", status)
	}
	if _, err := b.app.Store.SetAccountStatus(ctx, alice.ID, store.StatusActive, nil); err != nil {
		t.Fatal(err)
	}
	b.app.Auth.InvalidateUser(ctx, alice.ID)
	aliceB.login("alice", adminPassword)

	// New accounts wait for approval.
	bob, err := b.app.Auth.CreateUser(ctx, auth.CreateUserInput{Username: "bob", Password: adminPassword, RoleIDs: []string{userRole.ID}})
	if err != nil {
		t.Fatal(err)
	}
	bobB := b.client(t, browser)
	bobB.login("bob", adminPassword)
	signIn(bobB, "account_pending")
	local, err := a.app.Store.GetUserByHome(ctx, peerB["server_id"].(string), bob.ID)
	if err != nil || local.AccountStatus != store.StatusPendingApproval {
		t.Fatalf("bob's account on A: %+v, %v", local, err)
	}

	// --- B removes A: A notices at the next sync and ends the sessions.
	res = signIn(aliceB, "")
	aliceA = res["client"].(*fedClient)
	adminB.must(204, "remove A", "DELETE", "/api/admin/federation/peers/"+peerA["id"].(string), nil)
	if err := a.app.Federation.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	peerB = peerByURL(t, adminA, b.base)
	if peerB["status"] != "pending" || peerB["last_error"] != "remote_removed" {
		t.Fatalf("B on A after removal: %v", peerB)
	}
	if status, _, _ := aliceA.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1", "Origin", a.base); status != 401 {
		t.Fatalf("refresh after the connection was removed: %d", status)
	}
}
