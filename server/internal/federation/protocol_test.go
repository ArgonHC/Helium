package federation

import (
	"crypto/ed25519"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNormalizeURL(t *testing.T) {
	good := map[string]string{
		"chat.example.com":               "https://chat.example.com",
		" https://Chat.Example.com/ ":    "https://chat.example.com",
		"https://chat.example.com:443":   "https://chat.example.com",
		"https://chat.example.com:8443/": "https://chat.example.com:8443",
		"https://[2001:db8::1]:8443":     "https://[2001:db8::1]:8443",
		"192.0.2.10":                     "https://192.0.2.10",
	}
	for in, want := range good {
		got, err := NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "http://chat.example.com", "https://chat.example.com/path", "https://user:pw@chat.example.com",
		"https://chat.example.com/?q=1", "https://chat.example.com/#x", "https://chat.example.com:0", "https://chat.example.com:99999",
		"ftp://chat.example.com", "https://", "https://exa mple.com",
	} {
		if got, err := NormalizeURL(in); err == nil {
			t.Errorf("NormalizeURL(%q) = %q, want an error", in, got)
		}
	}
}

func TestFingerprint(t *testing.T) {
	pub := make([]byte, 32)
	fp := Fingerprint(pub)
	groups := strings.Split(fp, " ")
	if len(groups) != 8 {
		t.Fatalf("fingerprint %q: want 8 groups", fp)
	}
	for _, g := range groups {
		if len(g) != 4 || strings.ToUpper(g) != g {
			t.Fatalf("fingerprint %q: bad group %q", fp, g)
		}
	}
	other := make([]byte, 32)
	other[0] = 1
	if Fingerprint(other) == fp {
		t.Fatal("different keys must have different fingerprints")
	}
}

func TestCleanName(t *testing.T) {
	if got := CleanName("  My\u202eServer\x00 "); got != "MyServer" {
		t.Fatalf("CleanName = %q", got)
	}
	if got := CleanName(""); got != "Helium" {
		t.Fatalf("empty name = %q", got)
	}
	if got := CleanName(strings.Repeat("ä", 80)); len([]rune(got)) != 64 {
		t.Fatalf("long name has %d runes", len([]rune(got)))
	}
}

func TestRequestSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, otherPriv, _ := ed25519.GenerateKey(nil)
	sender := "0193f6a2-0000-7000-8000-000000000001"
	audience := "0193f6a2-0000-7000-8000-000000000002"
	body := []byte(`{"name":"A"}`)
	now := time.Now()
	nonce := "nonce-0123456789abcdef"

	parse := func(h http.Header) *SignedRequest {
		t.Helper()
		sr, err := ParseRequest(h)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return sr
	}
	h := SignRequest(priv, "POST", "/api/federation/v1/sync", sender, audience, body, nonce, now)
	if err := parse(h).Verify(pub, "POST", "/api/federation/v1/sync", body, now); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := parse(h).Verify(pub, "POST", "/api/federation/v1/token", body, now); err == nil {
		t.Fatal("signature accepted for another path")
	}
	if err := parse(h).Verify(pub, "POST", "/api/federation/v1/sync", []byte(`{"name":"B"}`), now); err == nil {
		t.Fatal("signature accepted for another body")
	}
	if err := parse(h).Verify(pub, "POST", "/api/federation/v1/sync", body, now.Add(10*time.Minute)); err == nil {
		t.Fatal("stale signature accepted")
	}
	forged := SignRequest(otherPriv, "POST", "/api/federation/v1/sync", sender, audience, body, nonce, now)
	if err := parse(forged).Verify(pub, "POST", "/api/federation/v1/sync", body, now); err == nil {
		t.Fatal("signature of another key accepted")
	}
	// The audience is part of the signed message.
	h2 := SignRequest(priv, "POST", "/api/federation/v1/sync", sender, audience, body, nonce, now)
	h2.Set(HeaderAudience, "0193f6a2-0000-7000-8000-000000000003")
	if err := parse(h2).Verify(pub, "POST", "/api/federation/v1/sync", body, now); err == nil {
		t.Fatal("signature accepted for another audience")
	}
	if _, err := ParseRequest(http.Header{}); err == nil {
		t.Fatal("missing headers accepted")
	}
}

func TestResponseSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	body := []byte(`{"ok":true}`)
	now := time.Now()
	h := SignResponse(priv, 200, "request-nonce-0123456789", body, now)
	if err := VerifyResponse(pub, 200, "request-nonce-0123456789", h, body, now); err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
	if err := VerifyResponse(pub, 404, "request-nonce-0123456789", h, body, now); err == nil {
		t.Fatal("response accepted with another status")
	}
	if err := VerifyResponse(pub, 200, "another-nonce-0123456789", h, body, now); err == nil {
		t.Fatal("response accepted for another request")
	}
	if err := VerifyResponse(pub, 200, "request-nonce-0123456789", h, []byte(`{"ok":false}`), now); err == nil {
		t.Fatal("tampered response accepted")
	}
}

func TestValidateInfo(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	info := &Info{Protocol: Protocol, ServerID: "0193F6A2-0000-7000-8000-000000000001", Name: " Raid ", URL: "https://a.example.com", PublicKey: EncodeKey(pub)}
	key, err := ValidateInfo(info)
	if err != nil || !key.Equal(pub) {
		t.Fatalf("valid info rejected: %v", err)
	}
	if info.Name != "Raid" || info.ServerID != "0193f6a2-0000-7000-8000-000000000001" {
		t.Fatalf("info not normalized: %+v", info)
	}
	for _, bad := range []Info{
		{Protocol: 2, ServerID: info.ServerID, URL: info.URL, PublicKey: info.PublicKey},
		{Protocol: Protocol, ServerID: "x", URL: info.URL, PublicKey: info.PublicKey},
		{Protocol: Protocol, ServerID: info.ServerID, URL: "http://a.example.com", PublicKey: info.PublicKey},
		{Protocol: Protocol, ServerID: info.ServerID, URL: info.URL, PublicKey: "AAAA"},
	} {
		if _, err := ValidateInfo(&bad); err == nil {
			t.Errorf("invalid info accepted: %+v", bad)
		}
	}
}
