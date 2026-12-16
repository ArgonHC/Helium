// Package apperr defines errors that carry an HTTP status and a stable,
// machine-readable code for API clients.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Error is an error safe to show to API clients.
type Error struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
	Field      string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// New creates an Error.
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// As extracts an *Error from err.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Common constructors.
func BadRequest(code, msg string) *Error   { return New(http.StatusBadRequest, code, msg) }
func Unauthorized(code, msg string) *Error { return New(http.StatusUnauthorized, code, msg) }
func Forbidden(code, msg string) *Error    { return New(http.StatusForbidden, code, msg) }
func NotFound(code, msg string) *Error     { return New(http.StatusNotFound, code, msg) }
func Conflict(code, msg string) *Error     { return New(http.StatusConflict, code, msg) }

// Invalid reports a validation error for a request field.
func Invalid(field, msg string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: msg, Field: field}
}

// RateLimited reports that the client must slow down.
func RateLimited(retry time.Duration) *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many requests, please try again later.", RetryAfter: retry}
}

// Frequently used errors.
var (
	ErrInvalidCredentials = Unauthorized("invalid_credentials", "Invalid user name or password.")
	ErrUnauthenticated    = Unauthorized("unauthenticated", "Authentication required.")
	ErrSessionInvalid     = Unauthorized("session_invalid", "Your session has expired. Please sign in again.")
	ErrForbidden          = Forbidden("forbidden", "You do not have permission to do this.")
	ErrAccountPending     = Forbidden("account_pending", "Your account is waiting for approval by an administrator.")
	ErrAccountDisabled    = Forbidden("account_disabled", "This account is disabled.")
	ErrBanned             = Forbidden("banned", "You are banned from this server.")
	ErrMFAInvalid         = Unauthorized("mfa_invalid", "The verification code is invalid.")
	ErrChallengeExpired   = Unauthorized("mfa_challenge_expired", "The sign-in attempt expired. Please sign in again.")
	ErrMFAEnrollment      = Forbidden("mfa_enrollment_required", "Set up two-factor authentication to continue.")
	ErrReauthRequired     = Forbidden("reauthentication_required", "Confirm your identity to continue.")
	ErrNotFound           = NotFound("not_found", "The requested resource does not exist.")
)
