package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/oidc"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/version"
)

const (
	refreshCookie = "helium_refresh"
	oidcCookie    = "helium_oidc"
	webauthnLimit = 64 << 10
)

// ---------------------------------------------------------------------------
// Health
// ---------------------------------------------------------------------------

// health reports liveness and dependency status. It deliberately does not
// reveal the version to anonymous clients.
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	status := map[string]string{"database": "ok", "redis": "ok"}
	healthy := true
	if err := a.Store.Pool().Ping(ctx); err != nil {
		status["database"], healthy = "unavailable", false
	}
	if err := a.Redis.Ping(ctx).Err(); err != nil {
		status["redis"], healthy = "unavailable", false
	}
	code := http.StatusOK
	overall := "ok"
	if !healthy {
		code, overall = http.StatusServiceUnavailable, "degraded"
	}
	writeJSON(w, code, map[string]any{"status": overall, "checks": status})
}

// ---------------------------------------------------------------------------
// Session responses and the refresh cookie
// ---------------------------------------------------------------------------

type sessionResponse struct {
	Status                string    `json:"status"`
	AccessToken           string    `json:"access_token"`
	ExpiresAt             time.Time `json:"expires_at"`
	MFAEnrollmentRequired bool      `json:"mfa_enrollment_required"`
	User                  userView  `json:"user"`
}

func (a *API) setRefreshCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookie, Value: token, Path: "/api/auth", Expires: expires,
		MaxAge: int(time.Until(expires).Seconds()), HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func clearCookie(w http.ResponseWriter, name, path string, sameSite http.SameSite) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, HttpOnly: true, Secure: true, SameSite: sameSite})
}

func (a *API) writeSession(w http.ResponseWriter, s *auth.IssuedSession) {
	if s.RefreshToken != "" {
		a.setRefreshCookie(w, s.RefreshToken, s.RefreshExpiresAt)
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Status: "ok", AccessToken: s.AccessToken, ExpiresAt: s.AccessExpiresAt,
		MFAEnrollmentRequired: s.MFAEnrollmentRequired, User: viewUser(s.User),
	})
}

func (a *API) writeLoginResult(w http.ResponseWriter, res *auth.LoginResult) {
	if res.Challenge != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "mfa_required", "challenge": res.Challenge.Token, "methods": res.Challenge.Methods,
		})
		return
	}
	a.writeSession(w, res.Session)
}

// ---------------------------------------------------------------------------
// Public configuration for the login page
// ---------------------------------------------------------------------------

func (a *API) authConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp := map[string]any{
		"server_name":         a.Settings.String(ctx, settings.ServerName, "Helium"),
		"server_description":  a.Settings.String(ctx, settings.ServerDescription, ""),
		"server_icon_url":     realtime.ServerIconURL(a.Settings.String(ctx, settings.ServerIconFileID, "")),
		"default_locale":      a.Settings.String(ctx, settings.ServerDefaultLocale, "en"),
		"registration_mode":   a.Settings.String(ctx, settings.RegistrationMode, "invite"),
		"requires_approval":   a.Settings.Bool(ctx, settings.RegistrationRequireApprove, true),
		"passkeys_enabled":    a.Settings.Bool(ctx, settings.PasskeysEnabled, true),
		"password_min_length": a.Settings.Int(ctx, settings.PasswordMinLength, auth.MinPasswordLength),
		"oidc":                nil,
	}
	if moved := a.movedTo(r); moved != "" {
		// Opened on the domain from before a domain change.
		resp["moved_to"] = moved
	}
	if a.OIDC != nil {
		resp["oidc"] = map[string]any{"name": a.OIDC.ProviderName(), "auto_create": a.OIDC.AutoCreate()}
	}
	servers, err := a.Federation.LoginServers(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	resp["federation"] = servers
	writeJSON(w, http.StatusOK, resp)
}

// ---------------------------------------------------------------------------
// Password login and MFA
// ---------------------------------------------------------------------------

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := a.Auth.Login(r.Context(), clientFrom(r), req.Login, req.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeLoginResult(w, res)
}

func (a *API) mfaVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Challenge string `json:"challenge"`
		Method    string `json:"method"`
		Code      string `json:"code"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	sess, err := a.Auth.VerifyMFA(r.Context(), clientFrom(r), req.Challenge, req.Method, req.Code)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSession(w, sess)
}

func (a *API) mfaPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Challenge string `json:"challenge"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	opts, err := a.Auth.BeginMFAPasskey(r.Context(), req.Challenge)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

// passkeyFinishRequest carries the browser's WebAuthn response unchanged.
type passkeyFinishRequest struct {
	Challenge  string          `json:"challenge,omitempty"`
	CeremonyID string          `json:"ceremony_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	Credential json.RawMessage `json:"credential"`
}

func decodePasskeyFinish(w http.ResponseWriter, r *http.Request) (*passkeyFinishRequest, error) {
	var req passkeyFinishRequest
	if err := decodeLimit(w, r, &req, webauthnLimit); err != nil {
		return nil, err
	}
	if len(req.Credential) == 0 {
		return nil, apperr.Invalid("credential", "The passkey response is missing.")
	}
	return &req, nil
}

func (a *API) mfaPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	req, err := decodePasskeyFinish(w, r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sess, err := a.Auth.FinishMFAPasskey(r.Context(), clientFrom(r), req.Challenge, req.Credential)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSession(w, sess)
}

// ---------------------------------------------------------------------------
// Passwordless passkey login (discoverable credentials)
// ---------------------------------------------------------------------------

func (a *API) passkeysEnabled(ctx context.Context) error {
	if !a.Settings.Bool(ctx, settings.PasskeysEnabled, true) {
		return apperr.Forbidden("passkeys_disabled", "Passkeys are disabled on this server.")
	}
	return nil
}

func (a *API) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := a.passkeysEnabled(ctx); err != nil {
		a.fail(w, r, err)
		return
	}
	key := "passkey:ip:unknown"
	if ip := clientIPFrom(ctx); ip != nil {
		key = "passkey:ip:" + ip.String()
	}
	if ok, retry, err := a.Limiter.Allow(ctx, key, ratelimit.PasskeyBegin); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	opts, id, err := a.Passkeys.BeginDiscoverableLogin(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ceremony_id": id, "options": opts})
}

func (a *API) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := a.passkeysEnabled(ctx); err != nil {
		a.fail(w, r, err)
		return
	}
	req, err := decodePasskeyFinish(w, r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	userID, err := a.Passkeys.FinishDiscoverableLogin(ctx, req.CeremonyID, req.Credential)
	if err != nil {
		a.Audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Failure,
			Actor:    &audit.Actor{IP: clientIPFrom(ctx), UserAgent: r.UserAgent()},
			Metadata: map[string]any{"reason": "passkey_invalid", "method": auth.MethodPasskey}})
		a.fail(w, r, err)
		return
	}
	sess, err := a.Auth.CompletePasskeyLogin(ctx, clientFrom(r), userID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSession(w, sess)
}

// ---------------------------------------------------------------------------
// Refresh and logout (cookie authenticated)
// ---------------------------------------------------------------------------

func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(refreshCookie)
	if err != nil || c.Value == "" {
		a.fail(w, r, apperr.ErrSessionInvalid)
		return
	}
	sess, err := a.Auth.Refresh(r.Context(), clientFrom(r), c.Value)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Status == http.StatusUnauthorized || errors.Is(err, apperr.ErrAccountDisabled) ||
			errors.Is(err, apperr.ErrBanned) {
			clearCookie(w, refreshCookie, "/api/auth", http.SameSiteStrictMode)
		}
		a.fail(w, r, err)
		return
	}
	a.writeSession(w, sess)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(refreshCookie); err == nil {
		if err := a.Auth.Logout(r.Context(), c.Value); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	clearCookie(w, refreshCookie, "/api/auth", http.SameSiteStrictMode)
	noContent(w)
}

// ---------------------------------------------------------------------------
// Registration and invites
// ---------------------------------------------------------------------------

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		InviteCode  string `json:"invite_code"`
		Locale      string `json:"locale"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := a.Auth.Register(r.Context(), clientFrom(r), auth.RegisterInput{
		Username: req.Username, Email: req.Email, DisplayName: req.DisplayName,
		Password: req.Password, InviteCode: req.InviteCode, Locale: req.Locale,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if res.PendingApproval {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "pending_approval"})
		return
	}
	// Everyone's member list shows the new account right away.
	a.Hub.UserChanged(r.Context(), res.User.ID)
	a.writeSession(w, res.Session)
}

func (a *API) invitePreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inv, err := a.Auth.LookupInvite(ctx, chi.URLParam(r, "code"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	resp := map[string]any{
		"server_name":   a.Settings.String(ctx, settings.ServerName, "Helium"),
		"creates_guest": inv.CreatesGuest,
		"expires_at":    inv.ExpiresAt,
		"role":          nil,
	}
	if inv.RoleID != nil {
		if role, err := a.Store.GetRole(ctx, *inv.RoleID); err == nil {
			resp["role"] = role.Name
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------------------------------------------------------------------------
// OIDC single sign-on (browser redirects)
// ---------------------------------------------------------------------------

// oidcRedirect sends the browser back to the web app. Results travel in the
// URL fragment, which browsers never send to servers or proxies.
func (a *API) oidcRedirect(w http.ResponseWriter, r *http.Request, path string, fragment url.Values) {
	target := a.Config.PublicURL + path
	if len(fragment) > 0 {
		target += "#" + fragment.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (a *API) oidcError(w http.ResponseWriter, r *http.Request, err error) {
	code := "oidc_failed"
	if e, ok := apperr.As(err); ok {
		code = e.Code
	} else {
		a.Log.Error("oidc callback failed", "error", err)
	}
	a.oidcRedirect(w, r, "/login", url.Values{"error": {code}})
}

func (a *API) oidcStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.OIDC == nil {
		a.fail(w, r, apperr.NotFound("oidc_disabled", "Single sign-on is not configured."))
		return
	}
	linkUserID := ""
	if token := r.URL.Query().Get("link"); token != "" {
		uid, err := a.OIDC.ConsumeLinkToken(ctx, token)
		if err != nil {
			a.oidcError(w, r, apperr.BadRequest("oidc_link_expired", "The link request expired. Please try again."))
			return
		}
		linkUserID = uid
	}
	target, _, binding, err := a.OIDC.Start(ctx, linkUserID)
	if err != nil {
		a.oidcError(w, r, err)
		return
	}
	// SameSite=Lax: the callback is a top-level cross-site navigation.
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: binding, Path: "/api/auth/oidc", MaxAge: 600,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *API) oidcCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.OIDC == nil {
		a.fail(w, r, apperr.NotFound("oidc_disabled", "Single sign-on is not configured."))
		return
	}
	clearCookie(w, oidcCookie, "/api/auth/oidc", http.SameSiteLaxMode)
	q := r.URL.Query()
	if q.Get("error") != "" {
		a.oidcError(w, r, apperr.BadRequest("oidc_denied", "The identity provider denied the sign-in."))
		return
	}
	binding := ""
	if c, err := r.Cookie(oidcCookie); err == nil {
		binding = c.Value
	}
	res, err := a.OIDC.Callback(ctx, q.Get("state"), binding, q.Get("code"))
	if err != nil {
		a.oidcError(w, r, err)
		return
	}
	client := clientFrom(r)
	provider := a.OIDC.Provider()
	var email *string
	if res.Claims.Email != "" && res.Claims.EmailVerified {
		email = &res.Claims.Email
	}

	ident, err := a.Store.GetIdentity(ctx, provider, res.Claims.Subject)
	switch {
	case err == nil && res.LinkUserID != "":
		if ident.UserID != res.LinkUserID {
			a.oidcError(w, r, apperr.Conflict("oidc_identity_in_use", "This identity is linked to another account."))
			return
		}
		a.oidcRedirect(w, r, "/settings/security", url.Values{"linked": {"1"}})
		return
	case err == nil:
		_ = a.Store.TouchIdentity(ctx, ident.ID, email)
		u, err := a.Store.GetUser(ctx, ident.UserID)
		if err != nil {
			a.oidcError(w, r, err)
			return
		}
		a.oidcSyncAdmin(ctx, u, res.Claims)
		a.oidcFinishLogin(w, r, client, u)
		return
	case !errors.Is(err, store.ErrNotFound):
		a.oidcError(w, r, err)
		return
	}

	// Unknown identity: link to the signed-in account or create one.
	if res.LinkUserID != "" {
		created, err := a.Store.CreateIdentity(ctx, res.LinkUserID, provider, res.Claims.Subject, email)
		if err != nil {
			a.oidcError(w, r, err)
			return
		}
		a.Audit.Log(ctx, audit.Event{Action: "auth.oidc.linked", Actor: &audit.Actor{UserID: res.LinkUserID, IP: client.IP, UserAgent: client.UserAgent},
			TargetType: "user", TargetID: res.LinkUserID, Metadata: map[string]any{"identity_id": created.ID, "provider": provider}})
		a.oidcRedirect(w, r, "/settings/security", url.Values{"linked": {"1"}})
		return
	}
	if !a.OIDC.AutoCreate() {
		a.oidcError(w, r, apperr.Forbidden("oidc_not_linked", "No account is linked to this identity. Sign in and link it in your security settings."))
		return
	}
	u, err := a.oidcCreateUser(ctx, client, res.Claims, email)
	if err != nil {
		a.oidcError(w, r, err)
		return
	}
	a.Hub.UserChanged(ctx, u.ID)
	a.oidcFinishLogin(w, r, client, u)
}

func (a *API) oidcFinishLogin(w http.ResponseWriter, r *http.Request, client auth.Client, u *store.User) {
	res, err := a.Auth.ExternalLogin(r.Context(), client, u, auth.MethodOIDC)
	a.finishExternalLogin(w, r, res, err, a.oidcError)
}

func (a *API) oidcCreateUser(ctx context.Context, client auth.Client, c oidc.Claims, email *string) (*store.User, error) {
	username, err := a.OIDC.SuggestUsername(ctx, c)
	if err != nil {
		return nil, err
	}
	roleKey := "user"
	if a.OIDC.IsAdmin(c) {
		roleKey = "administrator"
	}
	role, err := a.Store.GetRoleBySystemKey(ctx, roleKey)
	if err != nil {
		return nil, err
	}
	display := ""
	if dn, err := auth.ValidateDisplayName(c.Name); err == nil && dn != nil {
		display = *dn
	}
	emailStr := ""
	if email != nil {
		// Only verified addresses are stored; a duplicate leaves it empty.
		if _, err := a.Store.GetUserByLogin(ctx, *email); errors.Is(err, store.ErrNotFound) {
			emailStr = *email
		}
	}
	actorCtx := audit.WithActor(ctx, audit.Actor{Username: username, IP: client.IP, UserAgent: client.UserAgent})
	u, err := a.Auth.CreateUser(actorCtx, auth.CreateUserInput{
		Username: username, Email: emailStr, DisplayName: display, RoleIDs: []string{role.ID},
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.Store.CreateIdentity(ctx, u.ID, a.OIDC.Provider(), c.Subject, email); err != nil {
		return nil, err
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.oidc.user_created", Actor: &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent},
		TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"role": roleKey}})
	return u, nil
}

// oidcSyncAdmin grants the administrator role to members of the configured
// admin group. Removal is left to administrators so that a misconfigured
// provider cannot lock everyone out.
func (a *API) oidcSyncAdmin(ctx context.Context, u *store.User, c oidc.Claims) {
	if !a.OIDC.IsAdmin(c) || u.IsGuest {
		return
	}
	role, err := a.Store.GetRoleBySystemKey(ctx, "administrator")
	if err != nil {
		return
	}
	roles, err := a.Store.UserRoles(ctx, u.ID)
	if err != nil {
		return
	}
	for _, r := range roles {
		if r.ID == role.ID {
			return
		}
	}
	if err := a.Store.AddUserRole(ctx, u.ID, role.ID, nil); err == nil {
		a.Audit.Log(ctx, audit.Event{Action: "user.roles.changed", Actor: &audit.Actor{UserID: u.ID, Username: u.Username},
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"added": []string{role.ID}, "source": "oidc_admin_group"}})
	}
}

// ---------------------------------------------------------------------------
// Version helper used by authenticated system endpoints
// ---------------------------------------------------------------------------

func versionInfo() map[string]string {
	return map[string]string{"version": version.Version, "commit": version.Commit, "build_date": version.BuildDate}
}
