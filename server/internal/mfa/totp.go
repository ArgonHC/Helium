// Package mfa implements TOTP (RFC 6238) and single-use recovery codes.
package mfa

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 default; required by authenticator apps
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/keys"
)

// TOTP parameters (compatible with all common authenticator apps).
const (
	Digits    = 6
	Period    = 30 * time.Second
	Skew      = 1  // accepted time steps before/after the current one
	SecretLen = 20 // 160-bit secret
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random TOTP secret.
func NewSecret() []byte {
	return keys.RandomBytes(SecretLen)
}

// EncodeSecret returns the base32 form shown to users for manual entry.
func EncodeSecret(secret []byte) string {
	return b32.EncodeToString(secret)
}

// URI builds the otpauth:// URI encoded in the enrolment QR code.
func URI(secret []byte, issuer, account string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", EncodeSecret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(Digits))
	q.Set("period", fmt.Sprint(int(Period.Seconds())))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Step returns the time step number for t.
func Step(t time.Time) int64 {
	return t.Unix() / int64(Period.Seconds())
}

// CodeAt computes the code for a time step (RFC 4226 dynamic truncation).
func CodeAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < Digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", Digits, value%mod)
}

// Validate checks a code against the current time with ±Skew steps. It
// returns the matched step so callers can reject replays of the same step.
func Validate(secret []byte, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != Digits {
		return 0, false
	}
	current := Step(now)
	var matched int64
	found := 0
	for delta := int64(-Skew); delta <= Skew; delta++ {
		step := current + delta
		if subtle.ConstantTimeCompare([]byte(CodeAt(secret, step)), []byte(code)) == 1 {
			matched = step
			found = 1
		}
	}
	return matched, found == 1
}
