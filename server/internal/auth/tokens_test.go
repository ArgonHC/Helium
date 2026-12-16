package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTokens(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	iss, err := NewTokenIssuer(key, "chat.example.com")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := iss.Issue("user-1", "sess-1", "stamp", true)
	if err != nil {
		t.Fatal(err)
	}
	c, err := iss.Parse(tok)
	if err != nil || c.Subject != "user-1" || c.SessionID != "sess-1" || !c.MFAEnrollment {
		t.Fatalf("parse failed: %+v %v", c, err)
	}
	other, _ := NewTokenIssuer([]byte(strings.Repeat("x", 32)), "chat.example.com")
	if _, err := other.Parse(tok); err == nil {
		t.Fatal("token signed with another key accepted")
	}
	iss.now = func() time.Time { return time.Now().Add(AccessTokenTTL + time.Minute) }
	if _, err := iss.Parse(tok); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := iss.Parse("eyJhbGciOiJub25lIn0.eyJzdWIiOiJ4In0."); err == nil {
		t.Fatal("alg=none accepted")
	}
}
