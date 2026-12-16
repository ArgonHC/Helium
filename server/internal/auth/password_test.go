package auth

import (
	"context"
	"strings"
	"testing"
)

var testParams = Argon2Params{Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}

func TestHashVerify(t *testing.T) {
	ctx := context.Background()
	h := NewHasher(testParams, 2)
	enc, err := h.Hash(ctx, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=8192,t=1,p=1$") {
		t.Fatalf("unexpected encoding %s", enc)
	}
	ok, rehash, err := h.Verify(ctx, "correct horse battery staple", enc)
	if err != nil || !ok || rehash {
		t.Fatalf("verify failed: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
	ok, _, _ = h.Verify(ctx, "wrong password!!", enc)
	if ok {
		t.Fatal("wrong password accepted")
	}
	stronger := NewHasher(Argon2Params{Memory: 16 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}, 1)
	_, rehash, _ = stronger.Verify(ctx, "correct horse battery staple", enc)
	if !rehash {
		t.Fatal("weaker hash should need rehash")
	}
	if _, _, err := h.Verify(ctx, "x", "$2a$10$bcrypt"); err == nil {
		t.Fatal("non-argon2id hash must be rejected")
	}
}

func TestValidatePassword(t *testing.T) {
	cases := map[string]bool{
		"short":                   false,
		"password1234":            false,
		"aaaaaaaaaaaaaaaa":        false,
		"Tr0ub4dor&3-horse":       true,
		strings.Repeat("ab", 200): false,
	}
	for pw, want := range cases {
		if got := ValidatePassword(pw, 12, "alice") == nil; got != want {
			t.Errorf("ValidatePassword(%q) = %v, want %v", pw, got, want)
		}
	}
}
