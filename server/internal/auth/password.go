package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the Argon2id cost parameters.
type Argon2Params struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultArgon2Params: m = 64 MiB, t = 3, p = 2 (stronger than the OWASP
// minimum of m = 19 MiB, t = 2, p = 1).
var DefaultArgon2Params = Argon2Params{Memory: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLength: 16, KeyLength: 32}

// Password length limits (in characters).
const (
	MinPasswordLength = 12
	MaxPasswordLength = 256
)

var (
	ErrInvalidHash      = errors.New("auth: invalid password hash")
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	ErrPasswordTooLong  = fmt.Errorf("password must be at most %d characters", MaxPasswordLength)
	ErrPasswordCommon   = errors.New("password is too common")
)

// Hasher hashes and verifies passwords with Argon2id. A semaphore bounds the
// number of concurrent hashes so that login bursts cannot exhaust memory.
type Hasher struct {
	params Argon2Params
	sem    chan struct{}
	dummy  string
}

// NewHasher creates a Hasher allowing `concurrency` parallel computations.
func NewHasher(params Argon2Params, concurrency int) *Hasher {
	if concurrency < 1 {
		concurrency = 1
	}
	h := &Hasher{params: params, sem: make(chan struct{}, concurrency)}
	h.dummy, _ = h.hash("helium-dummy-password-for-timing")
	return h
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.sem }

// Hash returns a PHC-formatted Argon2id hash of password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	return h.hash(password)
}

func (h *Hasher) hash(password string) (string, error) {
	salt := make([]byte, h.params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, h.params.Iterations, h.params.Memory, h.params.Parallelism, h.params.KeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		h.params.Memory, h.params.Iterations, h.params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify checks password against an encoded hash in constant time. needsRehash
// is true if the hash uses weaker parameters than the current ones.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (ok, needsRehash bool, err error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, false, err
	}
	defer h.release()
	other := argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Parallelism, uint32(len(key)))
	ok = subtle.ConstantTimeCompare(key, other) == 1
	needsRehash = params.Memory < h.params.Memory || params.Iterations < h.params.Iterations ||
		params.Parallelism < h.params.Parallelism || uint32(len(key)) < h.params.KeyLength
	return ok, needsRehash, nil
}

// VerifyDummy burns the same time as a real verification. It is used when
// the account does not exist, so response times do not reveal usernames.
func (h *Hasher) VerifyDummy(ctx context.Context, password string) {
	_, _, _ = h.Verify(ctx, password, h.dummy)
}

func decodeHash(encoded string) (Argon2Params, []byte, []byte, error) {
	var p Argon2Params
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, nil, nil, ErrInvalidHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Iterations, &p.Parallelism); err != nil {
		return p, nil, nil, ErrInvalidHash
	}
	if p.Memory < 8*1024 || p.Memory > 4*1024*1024 || p.Iterations < 1 || p.Iterations > 64 || p.Parallelism < 1 {
		return p, nil, nil, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return p, nil, nil, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 {
		return p, nil, nil, ErrInvalidHash
	}
	return p, salt, key, nil
}

// commonPasswords is a short deny list of the most frequently breached
// passwords that satisfy the length requirement.
var commonPasswords = map[string]struct{}{
	"123456789012": {}, "1234567890123": {}, "12345678901234": {}, "qwertyuiopas": {},
	"qwerty123456": {}, "password1234": {}, "password12345": {}, "passwordpassword": {},
	"111111111111": {}, "000000000000": {}, "123123123123": {}, "abcdefghijkl": {},
	"iloveyou1234": {}, "administrator": {}, "administrator1": {}, "changemechangeme": {},
	"letmeinletmein": {}, "welcome12345": {}, "qwertyuiop123": {}, "1q2w3e4r5t6y": {},
	"helium123456": {}, "heliumhelium": {}, "passwort1234": {}, "hallo1234567": {},
}

// ValidatePassword enforces the password policy.
func ValidatePassword(password string, minLength int, username string) error {
	if minLength < MinPasswordLength {
		minLength = MinPasswordLength
	}
	n := utf8.RuneCountInString(password)
	if n < minLength {
		return fmt.Errorf("password must be at least %d characters", minLength)
	}
	if n > MaxPasswordLength {
		return ErrPasswordTooLong
	}
	lower := strings.ToLower(password)
	if _, ok := commonPasswords[lower]; ok {
		return ErrPasswordCommon
	}
	if username != "" && strings.Contains(lower, strings.ToLower(username)) && n < len(username)+8 {
		return errors.New("password must not be based on the user name")
	}
	distinct := map[rune]struct{}{}
	for _, r := range password {
		distinct[r] = struct{}{}
	}
	if len(distinct) < 5 {
		return errors.New("password must contain at least 5 different characters")
	}
	return nil
}
