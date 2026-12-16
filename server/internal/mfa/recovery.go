package mfa

import (
	"strings"

	"github.com/ArgonHC/Helium/server/internal/keys"
)

// RecoveryCodeCount is the number of codes generated per user.
const RecoveryCodeCount = 10

// Crockford-style alphabet without ambiguous characters (0/O, 1/I/L, U).
const recoveryAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789"

// NewRecoveryCodes returns RecoveryCodeCount codes formatted XXXXX-XXXXX
// (10 symbols from a 30-symbol alphabet, about 49 bits each, plus the
// account-level rate limit on attempts).
func NewRecoveryCodes() []string {
	codes := make([]string, RecoveryCodeCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
	}
	return codes
}

func newRecoveryCode() string {
	var b strings.Builder
	n := len(recoveryAlphabet)
	limit := 256 - 256%n // rejection sampling avoids modulo bias
	for b.Len() < 11 {
		for _, r := range keys.RandomBytes(16) {
			if int(r) >= limit {
				continue
			}
			if b.Len() == 5 {
				b.WriteByte('-')
			}
			b.WriteByte(recoveryAlphabet[int(r)%n])
			if b.Len() == 11 {
				break
			}
		}
	}
	return b.String()
}

// NormalizeRecoveryCode upper-cases and strips separators and spaces.
func NormalizeRecoveryCode(code string) string {
	code = strings.ToUpper(code)
	var b strings.Builder
	for _, r := range code {
		if strings.ContainsRune(recoveryAlphabet, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HashRecoveryCode returns HMAC-SHA-256(key, normalized code).
func HashRecoveryCode(key []byte, code string) []byte {
	return keys.HMAC(key, NormalizeRecoveryCode(code))
}
