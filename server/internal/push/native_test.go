package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/keys"
)

func pkcs8PEM(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func serviceAccount(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "helium-test", "client_email": "push@helium-test.iam.gserviceaccount.com",
		"private_key": pkcs8PEM(t, k), "token_uri": fcmTokenURL,
	})
	return string(b)
}

func p8Key(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k, pkcs8PEM(t, k)
}

type memSettings map[string]json.RawMessage

func (m memSettings) Raw(_ context.Context, key string) (json.RawMessage, error) { return m[key], nil }
func (m memSettings) SetInternal(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	m[key] = b
	return err
}

func testService(t *testing.T, st SettingsStore) *Service {
	t.Helper()
	box, err := keys.NewBox(keys.Derive([]byte(strings.Repeat("k", 32)), keys.PurposePushSecrets))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{settings: st, box: box, providerClient: http.DefaultClient, log: slog.New(slog.DiscardHandler)}
}

func TestNativeInputValidation(t *testing.T) {
	_, p8 := p8Key(t)
	sa := serviceAccount(t)
	bad := `{"type":"authorized_user"}`
	empty := ""
	tests := []struct {
		name  string
		in    NativeInput
		field string
	}{
		{"not a service account", NativeInput{FCMServiceAccount: &bad}, "fcm_service_account"},
		{"short key id", NativeInput{APNs: &APNsInput{KeyID: "ABC", TeamID: "TEAM123456", BundleID: "a.b", PrivateKey: p8}}, "apns.key_id"},
		{"bundle id", NativeInput{APNs: &APNsInput{KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "helium", PrivateKey: p8}}, "apns.bundle_id"},
		{"missing key", NativeInput{APNs: &APNsInput{KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "a.b"}}, "apns.private_key"},
		{"rsa as p8", NativeInput{APNs: &APNsInput{KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "a.b", PrivateKey: "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"}}, "apns.private_key"},
		{"valid", NativeInput{FCMServiceAccount: &sa, APNs: &APNsInput{KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "io.github.x.helium", PrivateKey: p8}}, ""},
		{"remove fcm", NativeInput{FCMServiceAccount: &empty}, ""},
	}
	for _, tt := range tests {
		_, err := tt.in.apply(NativeConfig{})
		if tt.field == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tt.name, err)
			}
			continue
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Field != tt.field {
			t.Errorf("%s: error = %v, want field %s", tt.name, err, tt.field)
		}
	}
}

func TestConfigureNativeRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := memSettings{}
	s := testService(t, st)
	sa := serviceAccount(t)
	_, p8 := p8Key(t)
	if err := s.ConfigureNative(ctx, NativeInput{FCMServiceAccount: &sa, APNs: &APNsInput{
		KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "io.github.x.helium", PrivateKey: p8,
	}}); err != nil {
		t.Fatal(err)
	}
	if got := s.NativeStatus(); !got.Android || !got.IOS {
		t.Fatalf("status = %+v, want both platforms", got)
	}
	raw := string(st[nativeKey])
	if strings.Contains(raw, "PRIVATE KEY") {
		t.Fatal("secrets are stored in plain text")
	}
	// Changing the APNs IDs without a new key keeps the stored key.
	if err := s.ConfigureNative(ctx, NativeInput{APNs: &APNsInput{KeyID: "KEY7654321", TeamID: "TEAM123456", BundleID: "io.github.x.helium"}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.loadNative(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APNs.KeyID != "KEY7654321" || cfg.APNs.Key != strings.TrimSpace(p8) || cfg.FCM == nil || cfg.FCM.ProjectID != "helium-test" {
		t.Fatalf("unexpected config %+v %+v", cfg.FCM, cfg.APNs)
	}
	empty := ""
	if err := s.ConfigureNative(ctx, NativeInput{FCMServiceAccount: &empty, RemoveAPNs: true}); err != nil {
		t.Fatal(err)
	}
	if got := s.NativeStatus(); got.Android || got.IOS {
		t.Fatalf("status after removal = %+v", got)
	}
}

func TestFCMSend(t *testing.T) {
	var got fcmRequest
	var auth, path string
	status, answer := http.StatusOK, `{"name":"projects/p/messages/1"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := &fcmClient{project: "helium-test", endpoint: srv.URL, client: srv.Client(),
		tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "at", Expiry: time.Now().Add(time.Hour)})}
	m := nativeMessage{Title: "Ann", Body: "hi", URL: "/dms/1?message=2", Tag: "dm:1", Kind: "dm"}
	if r := c.send(context.Background(), "device-token-0123456789", m); !r.OK || r.Err != nil {
		t.Fatalf("send = %+v", r)
	}
	if auth != "Bearer at" || path != "/v1/projects/helium-test/messages:send" {
		t.Fatalf("auth %q path %q", auth, path)
	}
	if got.Message.Token != "device-token-0123456789" || got.Message.Notification["title"] != "Ann" || got.Message.Data["url"] != m.URL ||
		got.Message.Android.Priority != "HIGH" || got.Message.Android.Notification.ChannelID != "messages" {
		t.Fatalf("payload %+v", got.Message)
	}
	status, answer = http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`
	if r := c.send(context.Background(), "device-token-0123456789", m); r.OK || !r.Gone {
		t.Fatalf("unregistered token: %+v", r)
	}
	status, answer = http.StatusServiceUnavailable, `{"error":{"code":503,"status":"UNAVAILABLE","message":"try later"}}`
	if r := c.send(context.Background(), "device-token-0123456789", m); r.OK || r.Gone || r.Err == nil {
		t.Fatalf("unavailable: %+v", r)
	}
}

func TestAPNsSend(t *testing.T) {
	key, p8 := p8Key(t)
	var hdr http.Header
	var path string
	var body apnsPayload
	status, answer := http.StatusOK, ""
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr, path = r.Header.Clone(), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	c, err := newAPNsClient(APNsConfig{KeyID: "KEY1234567", TeamID: "TEAM123456", BundleID: "io.github.x.helium", Key: p8}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	c.sandbox = srv.URL
	token := strings.Repeat("ab", 32)
	m := nativeMessage{Title: "Ann", Body: "hi", URL: "/channels/1", Tag: "channel:1", Kind: "mention"}
	if r := c.send(context.Background(), token, true, m); !r.OK {
		t.Fatalf("send = %+v", r)
	}
	if path != "/3/device/"+token || hdr.Get("apns-topic") != "io.github.x.helium" || hdr.Get("apns-push-type") != "alert" || hdr.Get("apns-collapse-id") == "" {
		t.Fatalf("path %q headers %v", path, hdr)
	}
	if body.APS.Alert.Title != "Ann" || body.URL != "/channels/1" || body.APS.Sound != "default" {
		t.Fatalf("body %+v", body)
	}
	raw := strings.TrimPrefix(hdr.Get("Authorization"), "bearer ")
	parsed, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"ES256"}))
	if err != nil || parsed.Header["kid"] != "KEY1234567" {
		t.Fatalf("provider token: %v %v", err, parsed)
	}
	if iss, _ := parsed.Claims.GetIssuer(); iss != "TEAM123456" {
		t.Fatalf("iss = %q", iss)
	}
	first := raw
	if r := c.send(context.Background(), token, true, m); !r.OK || strings.TrimPrefix(hdr.Get("Authorization"), "bearer ") != first {
		t.Fatal("provider token was not reused")
	}
	status, answer = http.StatusGone, `{"reason":"Unregistered","timestamp":1}`
	if r := c.send(context.Background(), token, true, m); r.OK || !r.Gone {
		t.Fatalf("unregistered: %+v", r)
	}
	status, answer = http.StatusForbidden, `{"reason":"ExpiredProviderToken"}`
	if r := c.send(context.Background(), token, true, m); r.OK || r.Gone {
		t.Fatalf("expired provider token: %+v", r)
	}
	if c.token != "" {
		t.Fatal("provider token not reset after ExpiredProviderToken")
	}
}
