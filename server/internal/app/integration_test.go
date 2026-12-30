package app_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArgonHC/Helium/server/internal/app"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/config"
	"github.com/ArgonHC/Helium/server/internal/db"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/mfa"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/updates"
)

// The integration test needs a disposable PostgreSQL database and Redis:
//
//	HELIUM_TEST_DATABASE_URL      schema owner (migrations), required
//	HELIUM_TEST_APP_DATABASE_URL  runtime role (helium_app), optional
//	HELIUM_TEST_REDIS_URL         Redis, required
//
// The database is reset (all migrations down, then up) on every run.

const adminPassword = "Correct-Horse-Battery-9"

type client struct {
	t      *testing.T
	base   string
	token  string
	cookie string
}

type resp struct {
	status int
	body   map[string]any
	header http.Header
}

func (c *client) do(method, path string, body any, hdr ...string) resp {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := resp{status: res.StatusCode, header: res.Header}
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			c.t.Fatalf("%s %s: invalid JSON %q", method, path, raw)
		}
	}
	for _, sc := range res.Cookies() {
		if sc.Name == "helium_refresh" && sc.Value != "" {
			c.cookie = "helium_refresh=" + sc.Value
		}
	}
	return out
}

func (c *client) expect(r resp, status int, what string) resp {
	c.t.Helper()
	if r.status != status {
		c.t.Fatalf("%s: status %d, want %d: %v", what, r.status, status, r.body)
	}
	return r
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func totpCode(t *testing.T, secret string) string {
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return mfa.CodeAt(raw, mfa.Step(time.Now()))
}

func setup(t *testing.T) (*app.App, string) {
	ownerURL := os.Getenv("HELIUM_TEST_DATABASE_URL")
	redisURL := os.Getenv("HELIUM_TEST_REDIS_URL")
	if ownerURL == "" || redisURL == "" {
		t.Skip("HELIUM_TEST_DATABASE_URL and HELIUM_TEST_REDIS_URL are not set")
	}
	appURL := os.Getenv("HELIUM_TEST_APP_DATABASE_URL")
	if appURL == "" {
		appURL = ownerURL
	}
	if err := db.MigrateDownAll(ownerURL); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if _, err := db.MigrateUp(ownerURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	cfg := &config.Config{
		Domain: "localhost", PublicURL: "https://localhost", PublicIP: netip.MustParseAddr("127.0.0.1"),
		DatabaseURL: appURL, RedisURL: redisURL,
		JWTSecret: keys.RandomBytes(32), EncryptionKey: keys.RandomBytes(32), TURNSecret: keys.RandomToken(24),
		UploadMaxMB: 25, RegistrationMode: "open", UpdateCheckInterval: 24 * time.Hour,
		UpdateRepository: "ArgonHC/Helium", DataDir: t.TempDir(), BackupDir: t.TempDir(), TURNPort: 3478, TURNTTL: time.Hour,
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		t.Fatalf("app: %v", err)
	}
	t.Cleanup(a.Close)
	if err := a.Redis.FlushDB(ctx).Err(); err != nil {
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
	srv := httptest.NewServer(a.Handler(time.Now()))
	t.Cleanup(srv.Close)
	return a, srv.URL
}

func TestIntegration(t *testing.T) {
	a, base := setup(t)
	admin := &client{t: t, base: base}

	// --- Admin login: TOTP enrolment is mandatory for administrators.
	r := admin.expect(admin.do("POST", "/api/auth/login", map[string]string{"login": "admin", "password": "wrong-password-1"}), 401, "wrong password")
	if str(r.body, "code") != "invalid_credentials" {
		t.Fatalf("unexpected error %v", r.body)
	}
	r = admin.expect(admin.do("POST", "/api/auth/login", map[string]string{"login": "admin", "password": adminPassword}), 200, "login")
	if r.body["mfa_enrollment_required"] != true {
		t.Fatal("admin must enrol MFA")
	}
	admin.token = str(r.body, "access_token")
	admin.expect(admin.do("GET", "/api/admin/users", nil), 403, "enrolment gate")

	r = admin.expect(admin.do("POST", "/api/users/me/mfa/totp/setup", map[string]any{}), 200, "totp setup")
	secret := str(r.body, "secret")
	admin.expect(admin.do("POST", "/api/users/me/mfa/totp/enable", map[string]any{
		"code": totpCode(t, secret), "reauth": map[string]string{"password": "not-the-password"},
	}), 403, "totp enable without reauth")
	r = admin.expect(admin.do("POST", "/api/users/me/mfa/totp/enable", map[string]any{
		"code": totpCode(t, secret), "reauth": map[string]string{"password": adminPassword},
	}), 200, "totp enable")
	codes, _ := r.body["recovery_codes"].([]any)
	if len(codes) == 0 {
		t.Fatal("no recovery codes")
	}
	admin.token = str(r.body["token"].(map[string]any), "access_token")
	admin.expect(admin.do("GET", "/api/admin/users", nil), 200, "admin api after enrolment")

	// --- Refresh rotation, CSRF and reuse detection.
	stolen := admin.cookie
	admin.expect(admin.do("POST", "/api/auth/refresh", nil), 403, "refresh without CSRF header")
	admin.expect(admin.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1", "Origin", "https://evil.example"), 403, "cross-origin refresh")
	admin.expect(admin.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1"), 200, "refresh")
	attacker := &client{t: t, base: base, cookie: stolen}
	attacker.expect(attacker.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1"), 401, "reused refresh token")
	admin.expect(admin.do("POST", "/api/auth/refresh", nil, "X-Helium-Request", "1"), 401, "session revoked after reuse")

	// --- Second login requires TOTP; recovery codes work once.
	r = admin.expect(admin.do("POST", "/api/auth/login", map[string]string{"login": "admin", "password": adminPassword}), 200, "login 2")
	if str(r.body, "status") != "mfa_required" {
		t.Fatalf("expected MFA challenge: %v", r.body)
	}
	challenge := str(r.body, "challenge")
	admin.expect(admin.do("POST", "/api/auth/mfa/verify", map[string]string{"challenge": challenge, "method": "totp", "code": "000000"}), 401, "wrong code")
	r = admin.expect(admin.do("POST", "/api/auth/mfa/verify", map[string]string{"challenge": challenge, "method": "recovery_code", "code": codes[0].(string)}), 200, "recovery code")
	admin.token = str(r.body, "access_token")
	r = admin.expect(admin.do("POST", "/api/auth/login", map[string]string{"login": "admin", "password": adminPassword}), 200, "login 3")
	admin.expect(admin.do("POST", "/api/auth/mfa/verify", map[string]string{"challenge": str(r.body, "challenge"), "method": "recovery_code", "code": codes[0].(string)}), 401, "recovery code reuse")

	// --- Open registration with approval.
	anon := &client{t: t, base: base}
	r = anon.expect(anon.do("POST", "/api/auth/register", map[string]string{"username": "alice", "password": "Another-Long-Pass-77"}), 202, "register")
	anon.expect(anon.do("POST", "/api/auth/login", map[string]string{"login": "alice", "password": "Another-Long-Pass-77"}), 403, "pending login")
	r = admin.expect(admin.do("GET", "/api/admin/users?status=pending_approval", nil), 200, "pending list")
	alice := str(r.body["users"].([]any)[0].(map[string]any), "id")
	admin.expect(admin.do("POST", "/api/admin/users/"+alice+"/approve", nil), 200, "approve")
	r = admin.expect(admin.do("PATCH", "/api/admin/users/"+alice, map[string]any{"display_name": "Alice A."}), 200, "admin edits user")
	if got := str(r.body["user"].(map[string]any), "display_name"); got != "Alice A." {
		t.Fatalf("display name after admin edit = %q", got)
	}
	user := &client{t: t, base: base}
	r = user.expect(user.do("POST", "/api/auth/login", map[string]string{"login": "alice", "password": "Another-Long-Pass-77"}), 200, "alice login")
	user.token = str(r.body, "access_token")
	user.expect(user.do("GET", "/api/admin/users", nil), 403, "user denied admin API")

	// --- Invites with a role, single use.
	r = admin.expect(admin.do("GET", "/api/admin/roles", nil), 200, "roles")
	roleIDs := map[string]string{}
	for _, it := range r.body["roles"].([]any) {
		m := it.(map[string]any)
		roleIDs[str(m, "system_key")] = str(m, "id")
	}
	r = admin.expect(admin.do("POST", "/api/admin/invites", map[string]any{"role_id": roleIDs["moderator"], "max_uses": 1}), 201, "invite")
	code := str(r.body["invite"].(map[string]any), "code")
	anon.expect(anon.do("POST", "/api/auth/register", map[string]string{"username": "bob", "password": "Bobs-Strong-Pass-12", "invite_code": code}), 200, "invite registration")
	anon.expect(anon.do("POST", "/api/auth/register", map[string]string{"username": "carol", "password": "Carols-Strong-Pass-12", "invite_code": code}), 400, "invite exhausted")

	// --- Hierarchy and last-administrator protection.
	r = admin.expect(admin.do("GET", "/api/users/me", nil), 200, "me")
	adminID := str(r.body["user"].(map[string]any), "id")
	admin.expect(admin.do("DELETE", "/api/admin/users/"+adminID, nil), 403, "delete self")
	admin.expect(admin.do("PUT", "/api/admin/users/"+adminID+"/roles", map[string]any{"role_ids": []string{roleIDs["user"]}}), 409, "last admin")

	// --- Settings validation.
	admin.expect(admin.do("PATCH", "/api/admin/settings", map[string]any{"registration.mode": "invite"}), 200, "setting")
	admin.expect(admin.do("PATCH", "/api/admin/settings", map[string]any{"registration.mode": "everyone"}), 422, "invalid setting")
	anon.expect(anon.do("POST", "/api/auth/register", map[string]string{"username": "dave", "password": "Daves-Strong-Pass-12"}), 403, "invite required")

	// --- Notification settings: quiet hours, channel level and DM mute.
	user.expect(user.do("PUT", "/api/users/me/quiet-hours", map[string]any{"enabled": true, "start": 600, "end": 600, "days": 127, "timezone": "UTC"}), 422, "empty quiet window")
	user.expect(user.do("PUT", "/api/users/me/quiet-hours", map[string]any{"enabled": true, "start": 1320, "end": 420, "days": 31, "timezone": "Mars/Base"}), 422, "unknown time zone")
	user.expect(user.do("PUT", "/api/users/me/quiet-hours", map[string]any{"enabled": true, "start": 1320, "end": 420, "days": 31, "timezone": "Europe/Berlin"}), 200, "quiet hours")
	r = user.expect(user.do("GET", "/api/channels", nil), 200, "channels")
	general := str(r.body["channels"].([]any)[0].(map[string]any), "id")
	user.expect(user.do("PUT", "/api/channels/"+general+"/notifications", map[string]any{"level": "loud"}), 422, "unknown level")
	user.expect(user.do("PUT", "/api/channels/"+general+"/notifications", map[string]any{"muted": true, "muted_until": time.Now().Add(-time.Minute)}), 422, "mute in the past")
	user.expect(user.do("PUT", "/api/channels/"+general+"/notifications", map[string]any{"level": "all"}), 200, "follow channel")
	r = user.expect(user.do("POST", "/api/dms", map[string]any{"user_id": adminID}), 201, "open DM")
	dm := str(r.body, "id")
	user.expect(user.do("PUT", "/api/dms/"+dm+"/notifications", map[string]any{"level": "all"}), 422, "DM level")
	user.expect(user.do("PUT", "/api/dms/"+dm+"/notifications", map[string]any{"muted": true}), 200, "mute DM")
	r = user.expect(user.do("GET", "/api/users/me/notifications", nil), 200, "notification settings")
	if q := r.body["quiet_hours"].(map[string]any); q["timezone"] != "Europe/Berlin" || q["days"] != float64(31) {
		t.Fatalf("quiet hours = %v", q)
	}
	if n := len(r.body["overrides"].([]any)); n != 2 {
		t.Fatalf("overrides = %d, want 2", n)
	}
	ctx := context.Background()
	if ids, err := a.Store.ChannelFollowers(ctx, general); err != nil || len(ids) != 1 || ids[0] != alice {
		t.Fatalf("followers = %v, %v", ids, err)
	}
	prefs, err := a.Store.PushPrefs(ctx, []string{alice, adminID}, store.Target{DMID: dm})
	if err != nil || !prefs[alice].Override.Muted || prefs[adminID].Override != nil || !prefs[alice].Quiet.Enabled {
		t.Fatalf("push prefs = %+v, %v", prefs, err)
	}
	user.expect(user.do("PUT", "/api/channels/"+general+"/notifications", map[string]any{"level": "default"}), 200, "reset channel")
	if ids, _ := a.Store.ChannelFollowers(ctx, general); len(ids) != 0 {
		t.Fatalf("followers after reset = %v", ids)
	}

	// --- Push to the mobile apps.
	r = anon.expect(anon.do("GET", "/api/client", nil), 200, "client info")
	if str(r.body, "app") != "helium" || r.header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("client info = %v %v", r.body, r.header)
	}
	// Installers of the apps: known after an update check, public.
	r = anon.expect(anon.do("GET", "/api/client/downloads", nil), 200, "downloads before a check")
	if len(r.body["downloads"].([]any)) != 0 || str(r.body, "releases_url") != "https://github.com/ArgonHC/Helium/releases" {
		t.Fatalf("downloads = %v", r.body)
	}
	if err := a.Settings.SetInternal(ctx, settings.UpdatesDownloads, []updates.Download{
		{Platform: "windows", Version: "0.4.0", URL: "https://github.com/ArgonHC/Helium/releases/download/v0.4.0/Helium_0.4.0_x64-setup.exe"},
		{Platform: "macos", Version: "0.4.0", URL: "https://github.com/someone/fork/releases/download/v0.4.0/Helium_0.4.0_universal.dmg"},
	}); err != nil {
		t.Fatal(err)
	}
	r = anon.expect(anon.do("GET", "/api/client/downloads", nil), 200, "downloads")
	if list := r.body["downloads"].([]any); len(list) != 1 || list[0].(map[string]any)["platform"] != "windows" {
		t.Fatalf("downloads = %v", r.body)
	}
	r = user.expect(user.do("GET", "/api/push/native", nil), 200, "native push status")
	if r.body["android"] != false || r.body["ios"] != false {
		t.Fatalf("native push status = %v", r.body)
	}
	// FCM tokens are case-sensitive (unlike hex APNs tokens).
	fcmToken := "fcm-Token_" + strings.Repeat("Xy", 70)
	user.expect(user.do("POST", "/api/push/devices", map[string]any{"platform": "android", "token": "short"}), 422, "invalid device token")
	user.expect(user.do("POST", "/api/push/devices", map[string]any{"platform": "windows", "token": fcmToken}), 422, "unknown platform")
	user.expect(user.do("POST", "/api/push/devices", map[string]any{"platform": "android", "token": fcmToken}), 204, "register device")
	user.expect(user.do("POST", "/api/push/devices", map[string]any{"platform": "ios", "token": strings.Repeat("AB", 32), "sandbox": true}), 204, "register iOS device")
	if devs, err := a.Store.PushDevices(ctx, alice); err != nil || len(devs) != 2 {
		t.Fatalf("push devices = %+v, %v", devs, err)
	}
	user.expect(user.do("GET", "/api/admin/push", nil), 403, "push settings need ManageServer")
	r = admin.expect(admin.do("GET", "/api/admin/push", nil), 200, "push settings")
	if r.body["fcm"] != nil || r.body["devices"].(map[string]any)["android"] != float64(1) {
		t.Fatalf("push settings = %v", r.body)
	}
	admin.expect(admin.do("PUT", "/api/admin/push", map[string]any{"fcm_service_account": `{"type":"service_account"}`}), 422, "invalid service account")
	user.expect(user.do("DELETE", "/api/push/devices", map[string]any{"token": strings.Repeat("ab", 32)}), 204, "unregister iOS device")
	if devs, _ := a.Store.PushDevices(ctx, alice); len(devs) != 1 || devs[0].Platform != "android" || devs[0].Token != fcmToken {
		t.Fatalf("push devices after removal = %+v", devs)
	}
	user.expect(user.do("DELETE", "/api/push/devices", map[string]any{"token": fcmToken}), 204, "unregister Android device")
	if n, _ := a.Store.PushDevices(ctx, alice); len(n) != 0 {
		t.Fatalf("push devices after removing Android = %+v", n)
	}

	// --- Incoming webhooks and bot accounts.
	var textChannel string
	r = user.expect(user.do("GET", "/api/channels", nil), 200, "channels")
	for _, c := range r.body["channels"].([]any) {
		if ch := c.(map[string]any); ch["kind"] == "text" {
			textChannel = str(ch, "id")
			break
		}
	}
	r = admin.expect(admin.do("POST", "/api/admin/webhooks", map[string]any{"channel_id": textChannel, "name": "CI"}), 201, "create webhook")
	hookURL := strings.TrimPrefix(str(r.body, "url"), a.Config.PublicURL)
	anon.expect(anon.do("POST", hookURL+"x", map[string]any{"content": "hi"}), 404, "webhook with wrong token")
	anon.expect(anon.do("POST", hookURL, map[string]any{"text": "  "}), 422, "empty webhook message")
	r = anon.expect(anon.do("POST", hookURL+"?wait=true", map[string]any{"text": "Deploy finished", "username": "GitHub"}), 200, "execute webhook")
	if r.body["author_id"] != nil || str(r.body, "author_name") != "GitHub" || str(r.body, "webhook_id") == "" {
		t.Fatalf("unexpected webhook message: %v", r.body)
	}
	r = admin.expect(admin.do("POST", "/api/admin/bots", map[string]any{"username": "deploy-bot"}), 201, "create bot")
	botID := str(r.body["bot"].(map[string]any), "user_id")
	bot := &client{t: t, base: base}
	botAuth := []string{"Authorization", "Bot " + str(r.body, "token")}
	r = bot.expect(bot.do("GET", "/api/users/me", nil, botAuth...), 200, "bot profile")
	if r.body["user"].(map[string]any)["is_bot"] != true {
		t.Fatalf("bot profile: %v", r.body)
	}
	bot.expect(bot.do("POST", "/api/channels/"+textChannel+"/messages", map[string]any{"content": "Beep"}, botAuth...), 201, "bot message")
	bot.expect(bot.do("GET", "/api/admin/users", nil, botAuth...), 403, "bot outside its endpoints")
	admin.expect(admin.do("POST", "/api/admin/users/"+botID+"/password", map[string]any{"password": "Bots-Never-Login-12"}), 400, "bot password")
	admin.expect(admin.do("DELETE", "/api/admin/bots/"+botID+"/token", nil), 204, "revoke bot token")
	bot.expect(bot.do("GET", "/api/users/me", nil, botAuth...), 401, "revoked bot token")

	// --- Disabling revokes access immediately.
	admin.expect(admin.do("POST", "/api/admin/users/"+alice+"/disable", nil), 200, "disable")
	user.expect(user.do("GET", "/api/users/me", nil), 401, "disabled user token")

	// --- Audit log is queryable and the hash chain verifies.
	r = admin.expect(admin.do("GET", "/api/admin/audit?action=auth.&limit=3", nil), 200, "audit")
	if len(r.body["entries"].([]any)) != 3 || r.body["next_before"] == nil {
		t.Fatalf("unexpected audit page: %v", r.body)
	}
	r = admin.expect(admin.do("GET", "/api/admin/audit/verify", nil), 200, "audit verify")
	if r.body["valid"] != true {
		t.Fatalf("audit chain invalid: %v", r.body)
	}
	broken, _, err := a.Store.VerifyAudit(context.Background())
	if err != nil || broken != nil {
		t.Fatalf("VerifyAudit: %v %v", broken, err)
	}

	// --- Backups: listing, signed dump download and deletion.
	backupName := "scheduled-20260101-033000"
	backupDir := filepath.Join(a.Config.BackupDir, backupName)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"manifest.json": `{"format":1,"kind":"scheduled","created_at":"2026-01-01T03:30:00Z","version":"1.0.0","commit":"x","database":"helium","includes_uploads":false}`,
		"database.dump": "PGDMP test archive",
	} {
		if err := os.WriteFile(filepath.Join(backupDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	anon.expect(anon.do("GET", "/api/admin/backups", nil), 401, "backups without token")
	r = admin.expect(admin.do("GET", "/api/admin/backups", nil), 200, "list backups")
	if list := r.body["backups"].([]any); len(list) != 1 || list[0].(map[string]any)["complete"] != true {
		t.Fatalf("unexpected backups: %v", r.body)
	}
	r = admin.expect(admin.do("POST", "/api/admin/backups/"+backupName+"/download", nil), 200, "backup link")
	link := str(r.body, "url")
	dl, err := http.Get(base + link)
	if err != nil {
		t.Fatal(err)
	}
	dump, _ := io.ReadAll(dl.Body)
	_ = dl.Body.Close()
	if dl.StatusCode != 200 || string(dump) != "PGDMP test archive" ||
		!strings.Contains(dl.Header.Get("Content-Disposition"), "helium-"+backupName+".dump") {
		t.Fatalf("unexpected dump download: %d %v %q", dl.StatusCode, dl.Header, dump)
	}
	anon.expect(anon.do("GET", strings.Replace(link, "sig=", "sig=x", 1), nil), 403, "tampered dump link")
	admin.expect(admin.do("POST", "/api/admin/backups/not-a-backup/download", nil), 404, "invalid backup name")
	admin.expect(admin.do("DELETE", "/api/admin/backups/"+backupName, nil), 204, "delete backup")
	admin.expect(admin.do("DELETE", "/api/admin/backups/"+backupName, nil), 404, "delete missing backup")

	// --- Backup schedule: validation, write-only secrets and the next run.
	r = admin.expect(admin.do("GET", "/api/admin/backup-schedule", nil), 200, "backup schedule")
	if r.body["schedule"].(map[string]any)["enabled"] != false || r.body["next_run_at"] != nil {
		t.Fatalf("unexpected default schedule: %v", r.body)
	}
	schedule := map[string]any{
		"enabled": true, "interval_hours": 24, "hour": 3, "keep": 7, "target": "s3", "remote_keep": 30,
		"s3": map[string]any{"endpoint": "https://s3.example.com", "region": "eu-central-1", "bucket": "helium-backups", "access_key": "AKIDEXAMPLE"},
	}
	r = admin.expect(admin.do("PUT", "/api/admin/backup-schedule", schedule), 422, "S3 without secret key")
	if str(r.body, "field") != "s3.secret_key" {
		t.Fatalf("unexpected schedule error: %v", r.body)
	}
	schedule["s3_secret_key"] = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
	r = admin.expect(admin.do("PUT", "/api/admin/backup-schedule", schedule), 200, "save schedule")
	if r.body["has_s3_secret_key"] != true || r.body["next_run_at"] == nil || strings.Contains(fmt.Sprint(r.body), "EXAMPLEKEY") {
		t.Fatalf("unexpected saved schedule: %v", r.body)
	}
	delete(schedule, "s3_secret_key")
	schedule["keep"] = 5
	r = admin.expect(admin.do("PUT", "/api/admin/backup-schedule", schedule), 200, "keep stored secret")
	if r.body["has_s3_secret_key"] != true || r.body["schedule"].(map[string]any)["keep"] != float64(5) {
		t.Fatalf("stored secret was not kept: %v", r.body)
	}

	// --- Status overview and the Prometheus endpoint (off without a token).
	r = admin.expect(admin.do("GET", "/api/admin/status", nil), 200, "status")
	if checks := r.body["checks"].([]any); len(checks) < 4 || checks[0].(map[string]any)["status"] != "ok" {
		t.Fatalf("unexpected status: %v", r.body)
	}
	anon.expect(anon.do("GET", "/metrics", nil), 404, "metrics without token configured")

	// --- Problem details and security headers.
	r = anon.expect(anon.do("GET", "/api/does-not-exist", nil), 404, "not found")
	if str(r.body, "code") != "not_found" || r.header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(r.header.Get("Content-Type"), "problem+json") {
		t.Fatalf("unexpected error response: %v %v", r.body, r.header)
	}
}
