package turn

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // TURN REST API
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestCredentials(t *testing.T) {
	i := New("s3cret-shared-with-coturn", "chat.example.org", 3478, 12*time.Hour)
	fixed := time.Unix(1_700_000_000, 0)
	i.now = func() time.Time { return fixed }
	servers, exp := i.Credentials("user-1")
	if !exp.Equal(fixed.Add(12 * time.Hour)) {
		t.Fatalf("expiry %v", exp)
	}
	if len(servers) != 2 || servers[0].URLs[0] != "stun:chat.example.org:3478" {
		t.Fatalf("unexpected servers %+v", servers)
	}
	turn := servers[1]
	if turn.Username != "1700043200:user-1" {
		t.Fatalf("username %q", turn.Username)
	}
	mac := hmac.New(sha1.New, []byte("s3cret-shared-with-coturn"))
	mac.Write([]byte(turn.Username))
	if turn.Credential != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatal("credential mismatch")
	}
	if !strings.HasSuffix(turn.URLs[1], "?transport=tcp") {
		t.Fatal("missing TCP fallback")
	}
	v6 := New("x", "2001:db8::1", 3478, time.Hour)
	s, _ := v6.Credentials("u")
	if s[0].URLs[0] != "stun:[2001:db8::1]:3478" {
		t.Fatalf("ipv6 url %q", s[0].URLs[0])
	}
}
