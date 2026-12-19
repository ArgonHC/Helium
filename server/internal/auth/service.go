package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/mfa"
	"github.com/ArgonHC/Helium/server/internal/passkeys"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Authentication methods recorded on sessions.
const (
	MethodPassword = "password"
	MethodPasskey  = "passkey"
	MethodOIDC     = "oidc"
	// MethodFederation: authenticated by the user's home server (a trusted
	// Helium server, see internal/federation).
	MethodFederation = "federation"
)

const (
	mfaChallengeTTL  = 5 * time.Minute
	mfaMaxAttempts   = 5
	totpSetupTTL     = 15 * time.Minute
	stampCacheTTL    = time.Minute
	freshSessionTime = 10 * time.Minute
)

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// Client describes the HTTP client performing a request.
type Client struct {
	IP        *netip.Addr
	UserAgent string
}

func (c Client) ipKey() string {
	if c.IP == nil {
		return "unknown"
	}
	return c.IP.String()
}

// IssuedSession is the result of a successful authentication.
type IssuedSession struct {
	SessionID             string
	AccessToken           string
	AccessExpiresAt       time.Time
	RefreshToken          string
	RefreshExpiresAt      time.Time
	User                  *store.User
	MFAEnrollmentRequired bool
}

// Challenge is returned when a second factor is required.
type Challenge struct {
	Token   string   `json:"challenge"`
	Methods []string `json:"methods"`
}

// LoginResult contains either a session or an MFA challenge.
type LoginResult struct {
	Session   *IssuedSession
	Challenge *Challenge
}

// Principal is an authenticated request identity.
type Principal struct {
	UserID        string
	SessionID     string
	MFAEnrollment bool
	ExpiresAt     time.Time // expiry of the access token
}

// Service implements authentication flows.
type Service struct {
	store       *store.Store
	rdb         *redis.Client
	hasher      *Hasher
	tokens      *TokenIssuer
	settings    *settings.Service
	audit       *audit.Logger
	limiter     *ratelimit.Limiter
	passkeys    *passkeys.Service
	totpBox     *keys.Box
	recoveryKey []byte
	issuer      string
	log         *slog.Logger
	now         func() time.Time
}

// Deps bundles the dependencies of Service.
type Deps struct {
	Store         *store.Store
	Redis         *redis.Client
	Hasher        *Hasher
	Tokens        *TokenIssuer
	Settings      *settings.Service
	Audit         *audit.Logger
	Limiter       *ratelimit.Limiter
	Passkeys      *passkeys.Service
	EncryptionKey []byte
	Issuer        string
	Log           *slog.Logger
}

// NewService creates the authentication service.
func NewService(d Deps) (*Service, error) {
	box, err := keys.NewBox(keys.Derive(d.EncryptionKey, keys.PurposeTOTP))
	if err != nil {
		return nil, err
	}
	return &Service{
		store: d.Store, rdb: d.Redis, hasher: d.Hasher, tokens: d.Tokens, settings: d.Settings,
		audit: d.Audit, limiter: d.Limiter, passkeys: d.Passkeys, totpBox: box,
		recoveryKey: keys.Derive(d.EncryptionKey, keys.PurposeRecoveryHMAC),
		issuer:      d.Issuer, log: d.Log, now: time.Now,
	}, nil
}

// Hasher exposes the password hasher (used by admin flows and the CLI).
func (s *Service) Hasher() *Hasher { return s.hasher }

func (s *Service) rateLimit(ctx context.Context, key string, lim ratelimit.Limit) error {
	ok, retry, err := s.limiter.Allow(ctx, key, lim)
	if err != nil {
		// Fail closed for authentication endpoints.
		return apperr.New(503, "unavailable", "The server is temporarily unavailable.")
	}
	if !ok {
		return apperr.RateLimited(retry)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Account checks
// ---------------------------------------------------------------------------

// checkAccount verifies that a user may sign in (status, guest expiry, bans).
func (s *Service) checkAccount(ctx context.Context, u *store.User, client Client) error {
	switch u.AccountStatus {
	case store.StatusPendingApproval:
		return apperr.ErrAccountPending
	case store.StatusDisabled:
		return apperr.ErrAccountDisabled
	}
	if u.IsGuest && u.GuestExpiresAt != nil && !s.now().Before(*u.GuestExpiresAt) {
		return apperr.Forbidden("guest_expired", "This guest account has expired.")
	}
	ban, err := s.store.ActiveBan(ctx, u.ID, client.IP)
	if err == nil && ban != nil {
		return apperr.ErrBanned
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if u.HomeServerID != nil {
		return s.checkHomeServer(ctx, *u.HomeServerID)
	}
	return nil
}

// ErrFederationUntrusted is returned for users of a server that is no longer
// connected or trusted.
var ErrFederationUntrusted = apperr.Forbidden("federation_untrusted", "This server no longer trusts your home server.")

// checkHomeServer verifies that users of another Helium server may still
// sign in: the connection must be active and trusted.
func (s *Service) checkHomeServer(ctx context.Context, serverID string) error {
	p, err := s.store.GetFederationPeerByServerID(ctx, serverID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrFederationUntrusted
	}
	if err != nil {
		return err
	}
	if p.Status != store.PeerActive || !p.TrustInbound {
		return ErrFederationUntrusted
	}
	return nil
}

// errHomeServerLogin rejects local sign-in methods for accounts of users of
// another server: they always authenticate at their home server, so that
// disabling them there takes effect here.
var errHomeServerLogin = apperr.Forbidden("federation_login_required", "Sign in with your home server.")

// Roles returns the rbac roles of a user.
func (s *Service) Roles(ctx context.Context, userID string) ([]rbac.Role, error) {
	rows, err := s.store.UserRoles(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]rbac.Role, len(rows))
	for i, r := range rows {
		out[i] = rbac.Role{ID: r.ID, Permissions: rbac.Permissions(r.Permissions), Position: r.Position}
	}
	return out, nil
}

// MFARequired reports whether the user must use a second factor.
func (s *Service) MFARequired(ctx context.Context, u *store.User) (bool, error) {
	if u.MFARequired || s.settings.Bool(ctx, settings.MFARequiredForAll, false) {
		return true, nil
	}
	if !s.settings.Bool(ctx, settings.MFARequiredForAdmins, true) {
		return false, nil
	}
	roles, err := s.Roles(ctx, u.ID)
	if err != nil {
		return false, err
	}
	return rbac.Base(rbac.Subject{Roles: roles, IsGuest: u.IsGuest}).Has(rbac.Administrator), nil
}

// MFAMethods lists the second factors a user has configured.
func (s *Service) MFAMethods(ctx context.Context, u *store.User) ([]string, error) {
	var methods []string
	if u.TOTPEnabled() {
		methods = append(methods, "totp")
	}
	if s.settings.Bool(ctx, settings.PasskeysEnabled, true) {
		n, err := s.store.CountPasskeys(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			methods = append(methods, "passkey")
		}
	}
	if u.TOTPEnabled() {
		n, err := s.store.CountUnusedRecoveryCodes(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			methods = append(methods, "recovery_code")
		}
	}
	return methods, nil
}

// ---------------------------------------------------------------------------
// Password login
// ---------------------------------------------------------------------------

// Login verifies user name/e-mail and password.
func (s *Service) Login(ctx context.Context, client Client, login, password string) (*LoginResult, error) {
	login = strings.TrimSpace(login)
	if login == "" || password == "" || len(login) > 254 || len(password) > MaxPasswordLength*4 {
		return nil, apperr.ErrInvalidCredentials
	}
	if err := s.rateLimit(ctx, "login:ip:"+client.ipKey(), ratelimit.LoginIP); err != nil {
		return nil, err
	}
	actor := &audit.Actor{IP: client.IP, UserAgent: client.UserAgent, Username: truncateRunes(login, 64)}

	u, err := s.store.GetUserByLogin(ctx, login)
	if errors.Is(err, store.ErrNotFound) {
		s.hasher.VerifyDummy(ctx, password)
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Failure, Actor: actor,
			Metadata: map[string]any{"reason": "unknown_user"}})
		return nil, apperr.ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	actor.UserID, actor.Username = u.ID, u.Username

	if u.LockedUntil != nil && s.now().Before(*u.LockedUntil) {
		s.hasher.VerifyDummy(ctx, password)
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Denied, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"reason": "locked"}})
		e := apperr.New(429, "account_locked", "Too many failed sign-in attempts. Try again later.")
		e.RetryAfter = u.LockedUntil.Sub(s.now())
		return nil, e
	}
	if u.PasswordHash == nil {
		s.hasher.VerifyDummy(ctx, password)
		return nil, apperr.ErrInvalidCredentials
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, *u.PasswordHash)
	if err != nil && !errors.Is(err, ErrInvalidHash) {
		return nil, err
	}
	if !ok {
		count, locked, ferr := s.store.RecordLoginFailure(ctx, u.ID)
		if ferr != nil {
			return nil, ferr
		}
		meta := map[string]any{"reason": "wrong_password", "failed_count": count}
		if locked != nil {
			meta["locked_until"] = locked.UTC().Format(time.RFC3339)
		}
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Failure, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: meta})
		return nil, apperr.ErrInvalidCredentials
	}
	// Only now, with a correct password, reveal account state.
	if err := s.checkAccount(ctx, u, client); err != nil {
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Denied, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"reason": errCode(err)}})
		return nil, err
	}
	if rehash {
		if h, err := s.hasher.Hash(ctx, password); err == nil {
			_ = s.store.RehashPassword(ctx, u.ID, h)
		}
	}
	if err := s.store.RecordLoginSuccess(ctx, u.ID); err != nil {
		return nil, err
	}

	methods, err := s.MFAMethods(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(methods) > 0 {
		ch, err := s.newChallenge(ctx, u.ID, MethodPassword)
		if err != nil {
			return nil, err
		}
		s.audit.Log(ctx, audit.Event{Action: "auth.login.mfa_challenge", Actor: actor, TargetType: "user", TargetID: u.ID})
		return &LoginResult{Challenge: &Challenge{Token: ch, Methods: methods}}, nil
	}
	sess, err := s.IssueSession(ctx, client, u, MethodPassword, false)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.login.success", Actor: actor, TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": MethodPassword, "session_id": sess.SessionID}})
	return &LoginResult{Session: sess}, nil
}

func errCode(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return "error"
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---------------------------------------------------------------------------
// MFA challenge
// ---------------------------------------------------------------------------

type challengeData struct {
	UserID   string `json:"u"`
	Method   string `json:"m"`
	Attempts int    `json:"a"`
}

func challengeKey(token string) string {
	return "mfa:chal:" + fmt.Sprintf("%x", keys.SHA256(token))
}

func (s *Service) newChallenge(ctx context.Context, userID, method string) (string, error) {
	token := keys.RandomToken(32)
	b, _ := json.Marshal(challengeData{UserID: userID, Method: method})
	if err := s.rdb.Set(ctx, challengeKey(token), b, mfaChallengeTTL).Err(); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) loadChallenge(ctx context.Context, token string) (*challengeData, error) {
	if len(token) < 20 || len(token) > 100 {
		return nil, apperr.ErrChallengeExpired
	}
	b, err := s.rdb.Get(ctx, challengeKey(token)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, apperr.ErrChallengeExpired
	}
	if err != nil {
		return nil, err
	}
	var c challengeData
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, apperr.ErrChallengeExpired
	}
	return &c, nil
}

// failChallenge counts a failed attempt and deletes the challenge after
// mfaMaxAttempts failures.
func (s *Service) failChallenge(ctx context.Context, token string, c *challengeData) {
	c.Attempts++
	if c.Attempts >= mfaMaxAttempts {
		s.rdb.Del(ctx, challengeKey(token))
		return
	}
	b, _ := json.Marshal(c)
	s.rdb.Set(ctx, challengeKey(token), b, redis.KeepTTL)
}

// VerifyMFA completes a login with a TOTP code or a recovery code.
func (s *Service) VerifyMFA(ctx context.Context, client Client, token, method, code string) (*IssuedSession, error) {
	c, err := s.loadChallenge(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := s.rateLimit(ctx, "mfa:user:"+c.UserID, ratelimit.MFAVerify); err != nil {
		return nil, err
	}
	u, err := s.store.GetUser(ctx, c.UserID)
	if err != nil {
		return nil, apperr.ErrChallengeExpired
	}
	actor := &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent}
	var verr error
	switch method {
	case "totp":
		verr = s.checkTOTP(ctx, u, code)
	case "recovery_code":
		verr = s.useRecoveryCode(ctx, u, code)
	default:
		return nil, apperr.Invalid("method", "Unsupported verification method.")
	}
	if verr != nil {
		s.failChallenge(ctx, token, c)
		s.audit.Log(ctx, audit.Event{Action: "auth.mfa.failure", Outcome: audit.Failure, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"method": method}})
		return nil, verr
	}
	return s.completeChallenge(ctx, client, token, c, u, method, actor)
}

func (s *Service) completeChallenge(ctx context.Context, client Client, token string, c *challengeData, u *store.User, method string, actor *audit.Actor) (*IssuedSession, error) {
	// Single use: delete before issuing the session.
	if n, err := s.rdb.Del(ctx, challengeKey(token)).Result(); err != nil || n == 0 {
		return nil, apperr.ErrChallengeExpired
	}
	if err := s.checkAccount(ctx, u, client); err != nil {
		return nil, err
	}
	sess, err := s.IssueSession(ctx, client, u, c.Method, true)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.login.success", Actor: actor, TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": c.Method, "second_factor": method, "session_id": sess.SessionID}})
	return sess, nil
}

// BeginMFAPasskey starts a passkey assertion for an MFA challenge.
func (s *Service) BeginMFAPasskey(ctx context.Context, token string) (any, error) {
	c, err := s.loadChallenge(ctx, token)
	if err != nil {
		return nil, err
	}
	u, err := s.store.GetUser(ctx, c.UserID)
	if err != nil {
		return nil, apperr.ErrChallengeExpired
	}
	return s.passkeys.BeginLogin(ctx, u, challengeKey(token))
}

// FinishMFAPasskey completes an MFA challenge with a passkey assertion.
func (s *Service) FinishMFAPasskey(ctx context.Context, client Client, token string, response []byte) (*IssuedSession, error) {
	c, err := s.loadChallenge(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := s.rateLimit(ctx, "mfa:user:"+c.UserID, ratelimit.MFAVerify); err != nil {
		return nil, err
	}
	u, err := s.store.GetUser(ctx, c.UserID)
	if err != nil {
		return nil, apperr.ErrChallengeExpired
	}
	actor := &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent}
	if err := s.passkeys.FinishLogin(ctx, u, challengeKey(token), response); err != nil {
		s.failChallenge(ctx, token, c)
		s.audit.Log(ctx, audit.Event{Action: "auth.mfa.failure", Outcome: audit.Failure, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"method": "passkey"}})
		return nil, err
	}
	return s.completeChallenge(ctx, client, token, c, u, "passkey", actor)
}

// CompletePasskeyLogin finishes a passwordless passkey login (user
// verification counts as two factors).
func (s *Service) CompletePasskeyLogin(ctx context.Context, client Client, userID string) (*IssuedSession, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return nil, apperr.ErrInvalidCredentials
	}
	actor := &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent}
	err = s.checkAccount(ctx, u, client)
	if err == nil && u.HomeServerID != nil {
		err = errHomeServerLogin
	}
	if err != nil {
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Denied, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"reason": errCode(err), "method": MethodPasskey}})
		return nil, err
	}
	if err := s.store.RecordLoginSuccess(ctx, u.ID); err != nil {
		return nil, err
	}
	sess, err := s.IssueSession(ctx, client, u, MethodPasskey, true)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.login.success", Actor: actor, TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": MethodPasskey, "session_id": sess.SessionID}})
	return sess, nil
}

func (s *Service) totpSecret(u *store.User) ([]byte, error) {
	return s.totpBox.Open(u.TOTPSecretEnc, []byte(u.ID))
}

func (s *Service) checkTOTP(ctx context.Context, u *store.User, code string) error {
	if !u.TOTPEnabled() {
		return apperr.ErrMFAInvalid
	}
	secret, err := s.totpSecret(u)
	if err != nil {
		s.log.Error("cannot decrypt TOTP secret (wrong ENCRYPTION_KEY?)", "user_id", u.ID)
		return apperr.ErrMFAInvalid
	}
	step, ok := mfa.Validate(secret, code, s.now())
	if !ok {
		return apperr.ErrMFAInvalid
	}
	// Replay protection: every time step can be used only once.
	set, err := s.rdb.SetNX(ctx, fmt.Sprintf("mfa:totp:%s:%d", u.ID, step), 1, 3*mfa.Period).Result()
	if err != nil {
		return err
	}
	if !set {
		return apperr.ErrMFAInvalid
	}
	return nil
}

func (s *Service) useRecoveryCode(ctx context.Context, u *store.User, code string) error {
	if len(mfa.NormalizeRecoveryCode(code)) != 10 {
		return apperr.ErrMFAInvalid
	}
	ok, err := s.store.UseRecoveryCode(ctx, u.ID, mfa.HashRecoveryCode(s.recoveryKey, code))
	if err != nil {
		return err
	}
	if !ok {
		return apperr.ErrMFAInvalid
	}
	remaining, _ := s.store.CountUnusedRecoveryCodes(ctx, u.ID)
	s.audit.Log(ctx, audit.Event{Action: "auth.mfa.recovery_code_used", TargetType: "user", TargetID: u.ID,
		Actor: &audit.Actor{UserID: u.ID, Username: u.Username}, Metadata: map[string]any{"remaining": remaining}})
	return nil
}

// ---------------------------------------------------------------------------
// Sessions and tokens
// ---------------------------------------------------------------------------

// IssueSession creates a session and tokens for an authenticated user.
func (s *Service) IssueSession(ctx context.Context, client Client, u *store.User, method string, mfaVerified bool) (*IssuedSession, error) {
	ttl := time.Duration(s.settings.Int(ctx, settings.SessionTTLHours, 720)) * time.Hour
	refresh := keys.RandomToken(32)
	sess, err := s.store.CreateSession(ctx, store.NewSession{
		UserID:           u.ID,
		RefreshTokenHash: keys.SHA256(refresh),
		AuthMethod:       method,
		MFAVerified:      mfaVerified,
		UserAgent:        client.UserAgent,
		DeviceLabel:      DeviceLabel(client.UserAgent),
		IP:               client.IP,
		ExpiresAt:        s.now().Add(ttl),
	})
	if err != nil {
		return nil, err
	}
	return s.issueTokens(ctx, u, sess, refresh)
}

func (s *Service) issueTokens(ctx context.Context, u *store.User, sess *store.Session, refresh string) (*IssuedSession, error) {
	enroll := false
	if sess.MFAVerifiedAt == nil {
		required, err := s.MFARequired(ctx, u)
		if err != nil {
			return nil, err
		}
		enroll = required
	}
	access, exp, err := s.tokens.Issue(u.ID, sess.ID, u.SecurityStamp, enroll)
	if err != nil {
		return nil, err
	}
	return &IssuedSession{
		SessionID: sess.ID, AccessToken: access, AccessExpiresAt: exp,
		RefreshToken: refresh, RefreshExpiresAt: sess.ExpiresAt, User: u, MFAEnrollmentRequired: enroll,
	}, nil
}

// Refresh rotates the refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, client Client, refresh string) (*IssuedSession, error) {
	if len(refresh) < 32 || len(refresh) > 128 {
		return nil, apperr.ErrSessionInvalid
	}
	if err := s.rateLimit(ctx, "refresh:ip:"+client.ipKey(), ratelimit.Refresh); err != nil {
		return nil, err
	}
	hash := keys.SHA256(refresh)
	sess, err := s.store.GetSessionByRefreshHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		// A rotated token presented again means it was copied: revoke the
		// whole session.
		if old, perr := s.store.GetSessionByPreviousHash(ctx, hash); perr == nil && old.RevokedAt == nil {
			_ = s.revoke(ctx, old.UserID, old.ID, "token_reuse")
			s.audit.Log(ctx, audit.Event{Action: "auth.session.token_reuse", Outcome: audit.Denied,
				Actor:      &audit.Actor{UserID: old.UserID, IP: client.IP, UserAgent: client.UserAgent},
				TargetType: "session", TargetID: old.ID})
		}
		return nil, apperr.ErrSessionInvalid
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	idle := time.Duration(s.settings.Int(ctx, settings.SessionIdleHours, 168)) * time.Hour
	if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) || now.Sub(sess.LastSeenAt) > idle {
		return nil, apperr.ErrSessionInvalid
	}
	u, err := s.store.GetUser(ctx, sess.UserID)
	if err != nil {
		return nil, apperr.ErrSessionInvalid
	}
	if err := s.checkAccount(ctx, u, client); err != nil {
		_ = s.revoke(ctx, u.ID, sess.ID, revokeReasonFor(err))
		return nil, err
	}
	next := keys.RandomToken(32)
	if err := s.store.RotateRefreshToken(ctx, sess.ID, hash, keys.SHA256(next), client.IP, now.Add(-idle)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, apperr.ErrSessionInvalid
		}
		return nil, err
	}
	_ = s.store.TouchUser(ctx, u.ID)
	return s.issueTokens(ctx, u, sess, next)
}

func revokeReasonFor(err error) string {
	switch errCode(err) {
	case "banned":
		return "banned"
	case "account_disabled", "guest_expired", "account_pending":
		return "account_disabled"
	case "federation_untrusted":
		return "federation"
	}
	return "admin"
}

func revokedKey(sessionID string) string { return "sess:revoked:" + sessionID }
func stampKey(userID string) string      { return "user:stamp:" + userID }

func (s *Service) revoke(ctx context.Context, userID, sessionID, reason string) error {
	err := s.store.RevokeSession(ctx, userID, sessionID, reason)
	s.rdb.Set(ctx, revokedKey(sessionID), 1, AccessTokenTTL+time.Minute)
	return err
}

// Logout revokes the session belonging to a refresh token.
func (s *Service) Logout(ctx context.Context, refresh string) error {
	if refresh == "" {
		return nil
	}
	sess, err := s.store.GetSessionByRefreshHash(ctx, keys.SHA256(refresh))
	if err != nil {
		return nil //nolint:nilerr // logging out an unknown session is a no-op
	}
	if err := s.revoke(ctx, sess.UserID, sess.ID, "logout"); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.logout", Actor: &audit.Actor{UserID: sess.UserID},
		TargetType: "session", TargetID: sess.ID})
	return nil
}

// RevokeSession revokes one session of a user.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID, reason string) error {
	if err := s.revoke(ctx, userID, sessionID, reason); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return apperr.ErrNotFound
		}
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.session.revoked", TargetType: "session", TargetID: sessionID,
		Metadata: map[string]any{"user_id": userID, "reason": reason}})
	return nil
}

// RevokeAllSessions revokes all sessions of a user except exceptID and
// invalidates outstanding access tokens.
func (s *Service) RevokeAllSessions(ctx context.Context, userID, exceptID, reason string) (int, error) {
	ids, err := s.store.RevokeUserSessions(ctx, userID, exceptID, reason)
	if err != nil {
		return 0, err
	}
	pipe := s.rdb.Pipeline()
	for _, id := range ids {
		pipe.Set(ctx, revokedKey(id), 1, AccessTokenTTL+time.Minute)
	}
	if len(ids) > 0 {
		if _, err := pipe.Exec(ctx); err != nil {
			s.log.Warn("failed to cache revoked sessions", "error", err)
		}
	}
	return len(ids), nil
}

// InvalidateUser drops the cached security stamp after a change.
func (s *Service) InvalidateUser(ctx context.Context, userID string) {
	s.rdb.Del(ctx, stampKey(userID))
}

// Authenticate validates an access token.
func (s *Service) Authenticate(ctx context.Context, token string) (*Principal, error) {
	claims, err := s.tokens.Parse(token)
	if err != nil {
		return nil, apperr.ErrUnauthenticated
	}
	revoked, err := s.rdb.Exists(ctx, revokedKey(claims.SessionID)).Result()
	if err != nil {
		return nil, err
	}
	if revoked > 0 {
		return nil, apperr.ErrSessionInvalid
	}
	stamp, status, err := s.cachedStamp(ctx, claims.Subject)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, apperr.ErrSessionInvalid
		}
		return nil, err
	}
	if stamp != claims.SecurityStamp || status != store.StatusActive {
		return nil, apperr.ErrSessionInvalid
	}
	p := &Principal{UserID: claims.Subject, SessionID: claims.SessionID, MFAEnrollment: claims.MFAEnrollment}
	if claims.ExpiresAt != nil {
		p.ExpiresAt = claims.ExpiresAt.Time
	}
	return p, nil
}

func (s *Service) cachedStamp(ctx context.Context, userID string) (string, string, error) {
	if v, err := s.rdb.Get(ctx, stampKey(userID)).Result(); err == nil {
		if stamp, status, ok := strings.Cut(v, "|"); ok {
			return stamp, status, nil
		}
	}
	stamp, status, err := s.store.SecurityStamp(ctx, userID)
	if err != nil {
		return "", "", err
	}
	s.rdb.Set(ctx, stampKey(userID), stamp+"|"+status, stampCacheTTL)
	return stamp, status, nil
}

// AccessTokenFor issues a fresh access token for an existing session (after
// a change that rotated the security stamp or completed MFA enrolment).
func (s *Service) AccessTokenFor(ctx context.Context, userID, sessionID string) (string, time.Time, bool, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return "", time.Time{}, false, err
	}
	sess, err := s.store.GetSession(ctx, sessionID)
	if err != nil || sess.UserID != userID || sess.RevokedAt != nil {
		return "", time.Time{}, false, apperr.ErrSessionInvalid
	}
	issued, err := s.issueTokens(ctx, u, sess, "")
	if err != nil {
		return "", time.Time{}, false, err
	}
	return issued.AccessToken, issued.AccessExpiresAt, issued.MFAEnrollmentRequired, nil
}

// ---------------------------------------------------------------------------
// Re-authentication for sensitive changes
// ---------------------------------------------------------------------------

// Reauth proves the identity of a signed-in user before sensitive changes:
// the password if the account has one, otherwise a TOTP code, otherwise a
// session younger than 10 minutes (passkey/SSO-only accounts).
type Reauth struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// VerifyReauth checks a Reauth payload.
func (s *Service) VerifyReauth(ctx context.Context, u *store.User, sessionID string, r Reauth) error {
	if err := s.rateLimit(ctx, "reauth:user:"+u.ID, ratelimit.MFAVerify); err != nil {
		return err
	}
	switch {
	case u.PasswordHash != nil:
		ok, _, err := s.hasher.Verify(ctx, r.Password, *u.PasswordHash)
		if err != nil && !errors.Is(err, ErrInvalidHash) {
			return err
		}
		if !ok {
			return apperr.Forbidden("reauthentication_failed", "The password is incorrect.")
		}
		return nil
	case u.TOTPEnabled():
		if err := s.checkTOTP(ctx, u, r.Code); err != nil {
			return apperr.Forbidden("reauthentication_failed", "The verification code is invalid.")
		}
		return nil
	default:
		sess, err := s.store.GetSession(ctx, sessionID)
		if err != nil || s.now().Sub(sess.CreatedAt) > freshSessionTime {
			return apperr.ErrReauthRequired
		}
		return nil
	}
}

// ---------------------------------------------------------------------------
// Password management
// ---------------------------------------------------------------------------

// ChangePassword changes the password of a signed-in user and signs out
// all other sessions.
func (s *Service) ChangePassword(ctx context.Context, u *store.User, sessionID, current, next string) error {
	if u.HomeServerID != nil {
		return errHomeServerLogin
	}
	if err := s.rateLimit(ctx, "pwchange:user:"+u.ID, ratelimit.PasswordChange); err != nil {
		return err
	}
	if u.PasswordHash != nil {
		ok, _, err := s.hasher.Verify(ctx, current, *u.PasswordHash)
		if err != nil && !errors.Is(err, ErrInvalidHash) {
			return err
		}
		if !ok {
			s.audit.Log(ctx, audit.Event{Action: "auth.password.change_failed", Outcome: audit.Failure, TargetType: "user", TargetID: u.ID})
			return apperr.Forbidden("reauthentication_failed", "The current password is incorrect.")
		}
	} else if err := s.VerifyReauth(ctx, u, sessionID, Reauth{}); err != nil {
		return err
	}
	if err := ValidatePassword(next, int(s.settings.Int(ctx, settings.PasswordMinLength, MinPasswordLength)), u.Username); err != nil {
		return apperr.Invalid("new_password", err.Error())
	}
	hash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	if err := s.store.SetPassword(ctx, u.ID, hash); err != nil {
		return err
	}
	s.InvalidateUser(ctx, u.ID)
	n, err := s.RevokeAllSessions(ctx, u.ID, sessionID, "password_change")
	if err != nil {
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.password.changed", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"revoked_sessions": n}})
	return nil
}

// SetPasswordAdmin sets a password on behalf of an administrator (or the
// CLI) and signs the user out everywhere.
func (s *Service) SetPasswordAdmin(ctx context.Context, u *store.User, password string) error {
	if u.IsBot {
		return apperr.BadRequest("invalid_bot", "Bot accounts sign in with their token and have no password.")
	}
	if u.HomeServerID != nil {
		return apperr.BadRequest("federated_account", "Users of another server sign in there and have no password here.")
	}
	if err := ValidatePassword(password, int(s.settings.Int(ctx, settings.PasswordMinLength, MinPasswordLength)), u.Username); err != nil {
		return apperr.Invalid("password", err.Error())
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	if err := s.store.SetPassword(ctx, u.ID, hash); err != nil {
		return err
	}
	s.InvalidateUser(ctx, u.ID)
	_, err = s.RevokeAllSessions(ctx, u.ID, "", "admin")
	return err
}

// ---------------------------------------------------------------------------
// TOTP enrolment and recovery codes
// ---------------------------------------------------------------------------

// TOTPSetup is shown to the user while enrolling an authenticator app.
type TOTPSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"otpauth_uri"`
}

func totpSetupKey(userID string) string { return "mfa:totp-setup:" + userID }

// BeginTOTP generates a new secret and keeps it pending until confirmed.
func (s *Service) BeginTOTP(ctx context.Context, u *store.User) (*TOTPSetup, error) {
	if u.TOTPEnabled() {
		return nil, apperr.Conflict("totp_already_enabled", "Two-factor authentication is already enabled.")
	}
	secret := mfa.NewSecret()
	enc, err := s.totpBox.Seal(secret, []byte(u.ID))
	if err != nil {
		return nil, err
	}
	if err := s.rdb.Set(ctx, totpSetupKey(u.ID), enc, totpSetupTTL).Err(); err != nil {
		return nil, err
	}
	issuer := s.settings.String(ctx, settings.ServerName, "Helium")
	return &TOTPSetup{Secret: mfa.EncodeSecret(secret), URI: mfa.URI(secret, issuer, u.Username)}, nil
}

// EnableTOTP confirms the pending secret with a code and returns new
// recovery codes (shown once).
func (s *Service) EnableTOTP(ctx context.Context, u *store.User, sessionID, code string) ([]string, error) {
	if err := s.rateLimit(ctx, "mfa:user:"+u.ID, ratelimit.MFAVerify); err != nil {
		return nil, err
	}
	enc, err := s.rdb.Get(ctx, totpSetupKey(u.ID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, apperr.BadRequest("totp_setup_expired", "The setup expired. Please start again.")
	}
	if err != nil {
		return nil, err
	}
	secret, err := s.totpBox.Open(enc, []byte(u.ID))
	if err != nil {
		return nil, apperr.BadRequest("totp_setup_expired", "The setup expired. Please start again.")
	}
	step, ok := mfa.Validate(secret, code, s.now())
	if !ok {
		return nil, apperr.ErrMFAInvalid
	}
	s.rdb.SetNX(ctx, fmt.Sprintf("mfa:totp:%s:%d", u.ID, step), 1, 3*mfa.Period)
	if err := s.store.EnableTOTP(ctx, u.ID, enc); err != nil {
		return nil, err
	}
	s.rdb.Del(ctx, totpSetupKey(u.ID))
	codes, err := s.replaceRecoveryCodes(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if sessionID != "" {
		_ = s.store.MarkSessionMFAVerified(ctx, sessionID)
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.mfa.enabled", TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"method": "totp"}})
	return codes, nil
}

func (s *Service) replaceRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	codes := mfa.NewRecoveryCodes()
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = mfa.HashRecoveryCode(s.recoveryKey, c)
	}
	if err := s.store.ReplaceRecoveryCodes(ctx, userID, hashes); err != nil {
		return nil, err
	}
	return codes, nil
}

// RegenerateRecoveryCodes replaces all recovery codes.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, u *store.User) ([]string, error) {
	if !u.TOTPEnabled() {
		return nil, apperr.BadRequest("totp_not_enabled", "Enable two-factor authentication first.")
	}
	codes, err := s.replaceRecoveryCodes(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.mfa.recovery_codes_regenerated", TargetType: "user", TargetID: u.ID})
	return codes, nil
}

// DisableTOTP removes TOTP. If MFA is required, another factor (passkey)
// must remain.
func (s *Service) DisableTOTP(ctx context.Context, u *store.User, byAdmin bool) error {
	if !u.TOTPEnabled() {
		return apperr.BadRequest("totp_not_enabled", "Two-factor authentication is not enabled.")
	}
	if !byAdmin {
		required, err := s.MFARequired(ctx, u)
		if err != nil {
			return err
		}
		passkeyCount, err := s.store.CountPasskeys(ctx, u.ID)
		if err != nil {
			return err
		}
		if required && passkeyCount == 0 {
			return apperr.Forbidden("mfa_required", "Two-factor authentication is required for your account.")
		}
	}
	if err := s.store.DisableTOTP(ctx, u.ID); err != nil {
		return err
	}
	if err := s.store.DeleteRecoveryCodes(ctx, u.ID); err != nil {
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.mfa.disabled", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": "totp", "by_admin": byAdmin}})
	return nil
}

// ---------------------------------------------------------------------------
// Validation helpers shared with the API
// ---------------------------------------------------------------------------

// ValidateUsername checks the user name format.
func ValidateUsername(name string) error {
	if !usernameRe.MatchString(name) {
		return apperr.Invalid("username", "User names have 3-32 characters: letters, digits, '.', '_' and '-'.")
	}
	return nil
}

// NormalizeEmail validates an optional e-mail address.
func NormalizeEmail(email string) (*string, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, nil
	}
	if len(email) > 254 || !emailRe.MatchString(email) {
		return nil, apperr.Invalid("email", "The e-mail address is invalid.")
	}
	return &email, nil
}

// DeviceLabel derives a short "Browser on OS" label from a User-Agent.
func DeviceLabel(ua string) string {
	if ua == "" {
		return ""
	}
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	case strings.Contains(ua, "curl/"):
		browser = "curl"
	}
	os := ""
	switch {
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		os = "iOS"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Mac OS X"):
		os = "macOS"
	case strings.Contains(ua, "CrOS"):
		os = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	if os == "" {
		return browser
	}
	return browser + " on " + os
}
