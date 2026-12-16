package mfa

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B test vectors (SHA-1, 8 digits truncated to 6).
func TestCodeAtRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	vectors := map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	}
	for ts, want := range vectors {
		if got := CodeAt(secret, ts/30); got != want {
			t.Errorf("t=%d: got %s want %s", ts, got, want)
		}
	}
}

func TestValidateSkew(t *testing.T) {
	secret := NewSecret()
	now := time.Unix(1_700_000_000, 0)
	prev := CodeAt(secret, Step(now)-1)
	step, ok := Validate(secret, prev, now)
	if !ok || step != Step(now)-1 {
		t.Fatal("previous step should be accepted")
	}
	if _, ok := Validate(secret, CodeAt(secret, Step(now)-3), now); ok {
		t.Fatal("old code must be rejected")
	}
	if _, ok := Validate(secret, "12345", now); ok {
		t.Fatal("short code must be rejected")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes := NewRecoveryCodes()
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' || seen[c] {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	key := []byte("k")
	if string(HashRecoveryCode(key, codes[0])) != string(HashRecoveryCode(key, strings.ToLower(strings.ReplaceAll(codes[0], "-", " ")))) {
		t.Fatal("normalisation should ignore case and separators")
	}
	if !strings.Contains(URI(NewSecret(), "Helium", "alice"), "otpauth://totp/Helium:alice?") {
		t.Fatal("bad otpauth URI")
	}
}
