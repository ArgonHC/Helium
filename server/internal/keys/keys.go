// Package keys derives purpose-specific keys from the root secrets and
// provides authenticated encryption (AES-256-GCM) for data at rest.
package keys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// Purposes for HKDF key derivation. Never reuse one key for two purposes.
const (
	PurposeTOTP          = "helium/v1/totp"
	PurposeRecoveryHMAC  = "helium/v1/recovery-hmac"
	PurposeFilesKEK      = "helium/v1/files-kek"
	PurposeVAPID         = "helium/v1/vapid"
	PurposeJWT           = "helium/v1/jwt"
	PurposeTokenHMAC     = "helium/v1/token-hmac"
	PurposeBackupSecrets = "helium/v1/backup-secrets"
	PurposeFederation    = "helium/v1/federation-ed25519"
	PurposeAppSecrets    = "helium/v1/app-secrets"
	PurposePushSecrets   = "helium/v1/push-secrets"
)

// CurrentVersion is the key version byte written in front of ciphertexts.
const CurrentVersion byte = 1

// Derive returns a 32-byte key for purpose, derived with HKDF-SHA-256.
func Derive(root []byte, purpose string) []byte {
	k, err := hkdf.Key(sha256.New, root, []byte("helium"), purpose, 32)
	if err != nil {
		// Only possible for invalid lengths, which are constant here.
		panic(fmt.Sprintf("hkdf: %v", err))
	}
	return k
}

// Box encrypts and decrypts small values (secrets, keys) with AES-256-GCM.
// Ciphertext format: version(1) || nonce(12) || sealed.
type Box struct {
	aead cipher.AEAD
}

// NewBox creates a Box from a 32-byte key.
func NewBox(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, errors.New("keys: AES-256 key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plaintext; aad binds the ciphertext to its context (for
// example the owning user id) so it cannot be swapped between rows.
func (b *Box) Seal(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out = append(out, CurrentVersion)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plaintext, aad), nil
}

// ErrDecrypt is returned for tampered, truncated or foreign ciphertexts.
var ErrDecrypt = errors.New("keys: decryption failed")

// Open decrypts a value produced by Seal.
func (b *Box) Open(ciphertext, aad []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(ciphertext) < 1+ns+b.aead.Overhead() || ciphertext[0] != CurrentVersion {
		return nil, ErrDecrypt
	}
	pt, err := b.aead.Open(nil, ciphertext[1:1+ns], ciphertext[1+ns:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// RandomBytes returns n bytes from the operating system CSPRNG.
func RandomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	return b
}

// RandomToken returns a URL-safe random token with n bytes of entropy.
func RandomToken(n int) string {
	return base64.RawURLEncoding.EncodeToString(RandomBytes(n))
}

// SHA256 returns the SHA-256 digest of s.
func SHA256(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// HMAC returns HMAC-SHA-256(key, msg).
func HMAC(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}
