package keys

import (
	"bytes"
	"testing"
)

func TestBoxRoundTrip(t *testing.T) {
	box, err := NewBox(Derive(bytes.Repeat([]byte{7}, 32), PurposeTOTP))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := box.Seal([]byte("secret"), []byte("user-1"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := box.Open(ct, []byte("user-1"))
	if err != nil || string(pt) != "secret" {
		t.Fatalf("round trip failed: %v %q", err, pt)
	}
	if _, err := box.Open(ct, []byte("user-2")); err == nil {
		t.Fatal("ciphertext must be bound to its associated data")
	}
	ct[len(ct)-1] ^= 1
	if _, err := box.Open(ct, []byte("user-1")); err == nil {
		t.Fatal("tampered ciphertext must not decrypt")
	}
}

func TestDeriveSeparatesPurposes(t *testing.T) {
	root := bytes.Repeat([]byte{1}, 32)
	if bytes.Equal(Derive(root, PurposeTOTP), Derive(root, PurposeFilesKEK)) {
		t.Fatal("different purposes must yield different keys")
	}
	if !bytes.Equal(Derive(root, PurposeTOTP), Derive(root, PurposeTOTP)) {
		t.Fatal("derivation must be deterministic")
	}
}
