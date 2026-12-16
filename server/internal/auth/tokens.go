// Package auth implements password hashing, access tokens and the
// authentication service (login, MFA, sessions, registration).
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AccessTokenTTL is the lifetime of an access token.
const AccessTokenTTL = 10 * time.Minute

const audience = "helium"

// Claims are the claims of a Helium access token.
type Claims struct {
	SessionID     string `json:"sid"`
	SecurityStamp string `json:"stm"`
	// MFAEnrollment is set when the account must enrol a second factor
	// before it can use anything but the enrolment endpoints.
	MFAEnrollment bool `json:"enr,omitempty"`
	jwt.RegisteredClaims
}

// TokenIssuer signs and verifies access tokens (HS256).
type TokenIssuer struct {
	key    []byte
	issuer string
	now    func() time.Time
}

// NewTokenIssuer creates an issuer. key must be at least 32 bytes.
func NewTokenIssuer(key []byte, issuer string) (*TokenIssuer, error) {
	if len(key) < 32 {
		return nil, errors.New("auth: token key too short")
	}
	return &TokenIssuer{key: key, issuer: issuer, now: time.Now}, nil
}

// Issue creates a signed access token.
func (t *TokenIssuer) Issue(userID, sessionID, stamp string, mfaEnrollment bool) (string, time.Time, error) {
	now := t.now()
	exp := now.Add(AccessTokenTTL)
	claims := Claims{
		SessionID:     sessionID,
		SecurityStamp: stamp,
		MFAEnrollment: mfaEnrollment,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    t.issuer,
			Subject:   userID,
			Audience:  jwt.ClaimStrings{audience},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-5 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.key)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: sign token: %w", err)
	}
	return s, exp, nil
}

// ErrInvalidToken is returned for malformed, expired or forged tokens.
var ErrInvalidToken = errors.New("auth: invalid access token")

// Parse verifies a token and returns its claims.
func (t *TokenIssuer) Parse(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(audience),
		jwt.WithIssuer(t.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(t.now),
		jwt.WithLeeway(5*time.Second),
	)
	if err != nil || claims.Subject == "" || claims.SessionID == "" {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
