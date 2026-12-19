package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/profile"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const maxUserSettingsBytes = 16 << 10

// reauthBody is embedded in requests for sensitive changes.
type reauthBody struct {
	Reauth auth.Reauth `json:"reauth"`
}

func (a *API) verifyReauth(r *http.Request, re auth.Reauth) error {
	p := principalFrom(r.Context())
	return a.Auth.VerifyReauth(r.Context(), userFrom(r.Context()), p.SessionID, re)
}

// tokenRefresh is returned when a change affects the current access token.
type tokenRefresh struct {
	AccessToken           string    `json:"access_token"`
	ExpiresAt             time.Time `json:"expires_at"`
	MFAEnrollmentRequired bool      `json:"mfa_enrollment_required"`
}

func (a *API) freshToken(r *http.Request) (*tokenRefresh, error) {
	p := principalFrom(r.Context())
	tok, exp, enroll, err := a.Auth.AccessTokenFor(r.Context(), p.UserID, p.SessionID)
	if err != nil {
		return nil, err
	}
	return &tokenRefresh{AccessToken: tok, ExpiresAt: exp, MFAEnrollmentRequired: enroll}, nil
}

// ---------------------------------------------------------------------------
// Profile
// ---------------------------------------------------------------------------

func (a *API) getMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	roles, err := a.Store.UserRoles(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v := viewUser(u)
	v.RoleIDs = make([]string, len(roles))
	for i, role := range roles {
		v.RoleIDs[i] = role.ID
	}
	perms := a.permissions(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":                    v,
		"permissions":             int64(perms),
		"permission_names":        perms.Names(),
		"mfa_enrollment_required": principalFrom(r.Context()).MFAEnrollment,
	})
}

func (a *API) myPermissions(w http.ResponseWriter, r *http.Request) {
	perms := a.permissions(r)
	writeJSON(w, http.StatusOK, map[string]any{"permissions": int64(perms), "permission_names": perms.Names()})
}

func validateStatusText(s string) (*string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(s) > 128 {
		return nil, apperr.Invalid("status_text", "The status must be at most 128 characters.")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return nil, apperr.Invalid("status_text", "The status contains invalid characters.")
		}
	}
	return &s, nil
}

func (a *API) updateMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName *string `json:"display_name"`
		StatusText  *string `json:"status_text"`
		Presence    *string `json:"presence"`
		Locale      *string `json:"locale"`
		// SocialLinks replaces all links of the profile when present.
		SocialLinks *map[string]string `json:"social_links"`
		// ReadReceipts shares and shows read positions in direct messages.
		ReadReceipts *bool `json:"read_receipts"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	displayName, statusText, presence, locale, links := u.DisplayName, u.StatusText, u.PresencePreference, u.Locale, u.SocialLinks
	var err error
	if req.DisplayName != nil {
		if !a.permissions(r).Has(rbac.ChangeNickname) {
			a.fail(w, r, apperr.Forbidden("forbidden", "You may not change your display name."))
			return
		}
		if displayName, err = auth.ValidateDisplayName(*req.DisplayName); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.StatusText != nil {
		if statusText, err = validateStatusText(*req.StatusText); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if req.Presence != nil {
		switch *req.Presence {
		case "online", "away", "dnd", "invisible":
			presence = *req.Presence
		default:
			a.fail(w, r, apperr.Invalid("presence", "Unknown presence value."))
			return
		}
	}
	if req.Locale != nil {
		if *req.Locale != "en" && *req.Locale != "de" {
			a.fail(w, r, apperr.Invalid("locale", "Supported languages are en and de."))
			return
		}
		locale = *req.Locale
	}
	if req.SocialLinks != nil {
		if links, err = profile.NormalizeLinks(*req.SocialLinks); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	receipts := u.ReadReceipts
	if req.ReadReceipts != nil {
		receipts = *req.ReadReceipts
	}
	updated, err := a.Store.UpdateProfile(ctx, u.ID, store.Profile{
		DisplayName: displayName, StatusText: statusText, Presence: presence, Locale: locale, SocialLinks: links,
		ReadReceipts: receipts,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.DisplayName != nil {
		a.Audit.Log(ctx, audit.Event{Action: "user.profile.updated", TargetType: "user", TargetID: u.ID,
			Metadata: map[string]any{"display_name": updated.DisplayName}})
	}
	a.Hub.UserChanged(ctx, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": viewUser(updated)})
}

// ---------------------------------------------------------------------------
// Password and sessions
// ---------------------------------------------------------------------------

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := principalFrom(ctx)
	if err := a.Auth.ChangePassword(ctx, userFrom(ctx), p.SessionID, req.CurrentPassword, req.NewPassword); err != nil {
		a.fail(w, r, err)
		return
	}
	// The security stamp changed: hand out a token for the current session.
	tok, err := a.freshToken(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.DisconnectOtherSessions(p.UserID, p.SessionID, "password_changed")
	writeJSON(w, http.StatusOK, tok)
}

func (a *API) listSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := principalFrom(ctx)
	list, err := a.Store.ListActiveSessions(ctx, p.UserID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]sessionView, len(list))
	for i := range list {
		out[i] = viewSession(&list[i], p.SessionID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (a *API) revokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	p := principalFrom(r.Context())
	if err := a.Auth.RevokeSession(r.Context(), p.UserID, id, "logout"); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.DisconnectSession(p.UserID, id, "session_revoked")
	noContent(w)
}

func (a *API) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := principalFrom(ctx)
	n, err := a.Auth.RevokeAllSessions(ctx, p.UserID, p.SessionID, "logout_all")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.session.revoked_all", TargetType: "user", TargetID: p.UserID,
		Metadata: map[string]any{"count": n, "kept_current": true}})
	a.Hub.DisconnectOtherSessions(p.UserID, p.SessionID, "session_revoked")
	writeJSON(w, http.StatusOK, map[string]any{"revoked": n})
}

// ---------------------------------------------------------------------------
// Two-factor authentication
// ---------------------------------------------------------------------------

func (a *API) mfaStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	required, err := a.Auth.MFARequired(ctx, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	codes, err := a.Store.CountUnusedRecoveryCodes(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pk, err := a.Store.CountPasskeys(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"required": required, "totp_enabled": u.TOTPEnabled(), "recovery_codes_remaining": codes,
		"passkeys": pk, "has_password": u.PasswordHash != nil,
	})
}

func (a *API) totpSetup(w http.ResponseWriter, r *http.Request) {
	setup, err := a.Auth.BeginTOTP(r.Context(), userFrom(r.Context()))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

func (a *API) totpEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code   string      `json:"code"`
		Reauth auth.Reauth `json:"reauth"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	p := principalFrom(ctx)
	codes, err := a.Auth.EnableTOTP(ctx, userFrom(ctx), p.SessionID, req.Code)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tok, err := a.freshToken(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes, "token": tok})
}

func (a *API) totpDisable(w http.ResponseWriter, r *http.Request) {
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Auth.DisableTOTP(r.Context(), userFrom(r.Context()), false); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) regenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	codes, err := a.Auth.RegenerateRecoveryCodes(r.Context(), userFrom(r.Context()))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// ---------------------------------------------------------------------------
// Passkeys
// ---------------------------------------------------------------------------

func (a *API) listPasskeys(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListPasskeys(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]passkeyView, len(list))
	for i := range list {
		out[i] = viewPasskey(&list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": out})
}

func (a *API) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := a.passkeysEnabled(ctx); err != nil {
		a.fail(w, r, err)
		return
	}
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	opts, err := a.Passkeys.BeginRegistration(ctx, userFrom(ctx))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

func validPasskeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Passkey", nil
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", apperr.Invalid("name", "The name must be at most 64 characters.")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", apperr.Invalid("name", "The name contains invalid characters.")
		}
	}
	return name, nil
}

func (a *API) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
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
	name, err := validPasskeyName(req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	u := userFrom(ctx)
	pk, err := a.Passkeys.FinishRegistration(ctx, u, name, req.Credential)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.passkey.added", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"passkey_id": pk.ID, "name": pk.Name}})
	// A passkey with user verification satisfies the MFA requirement.
	p := principalFrom(ctx)
	if err := a.Store.MarkSessionMFAVerified(ctx, p.SessionID); err != nil {
		a.fail(w, r, err)
		return
	}
	tok, err := a.freshToken(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"passkey": viewPasskey(pk), "token": tok})
}

func (a *API) renamePasskey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	name, err := validPasskeyName(req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.RenamePasskey(r.Context(), userFrom(r.Context()).ID, id, name); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

// remainingLoginMethods counts how a user could still sign in.
func (a *API) remainingLoginMethods(r *http.Request, u *store.User) (passkeyCount, identityCount int, err error) {
	ctx := r.Context()
	if passkeyCount, err = a.Store.CountPasskeys(ctx, u.ID); err != nil {
		return 0, 0, err
	}
	ids, err := a.Store.ListIdentities(ctx, u.ID)
	if err != nil {
		return 0, 0, err
	}
	return passkeyCount, len(ids), nil
}

func (a *API) deletePasskey(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	pkCount, idCount, err := a.remainingLoginMethods(r, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if pkCount <= 1 {
		if u.PasswordHash == nil && idCount == 0 {
			a.fail(w, r, apperr.Conflict("last_login_method", "This passkey is your only way to sign in."))
			return
		}
		required, err := a.Auth.MFARequired(ctx, u)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if required && !u.TOTPEnabled() {
			a.fail(w, r, apperr.Forbidden("mfa_required", "Two-factor authentication is required for your account."))
			return
		}
	}
	if err := a.Store.DeletePasskey(ctx, u.ID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.passkey.removed", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"passkey_id": id}})
	noContent(w)
}

// ---------------------------------------------------------------------------
// Linked SSO identities
// ---------------------------------------------------------------------------

func (a *API) listIdentities(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListIdentities(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]identityView, len(list))
	for i, id := range list {
		out[i] = identityView{ID: id.ID, Provider: id.Provider, Email: id.Email, CreatedAt: id.CreatedAt, LastLoginAt: id.LastLoginAt}
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": out})
}

// linkIdentity returns a one-time URL that starts the provider redirect
// for linking the current account.
func (a *API) linkIdentity(w http.ResponseWriter, r *http.Request) {
	if a.OIDC == nil {
		a.fail(w, r, apperr.NotFound("oidc_disabled", "Single sign-on is not configured."))
		return
	}
	if userFrom(r.Context()).HomeServerID != nil {
		a.fail(w, r, apperr.Forbidden("federation_login_required", "Sign in with your home server."))
		return
	}
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	token, err := a.OIDC.NewLinkToken(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": "/api/auth/oidc/start?link=" + token})
}

func (a *API) unlinkIdentity(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req reauthBody
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.verifyReauth(r, req.Reauth); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	pkCount, idCount, err := a.remainingLoginMethods(r, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if u.PasswordHash == nil && pkCount == 0 && idCount <= 1 {
		a.fail(w, r, apperr.Conflict("last_login_method", "Set a password or add a passkey before unlinking your only sign-in method."))
		return
	}
	if err := a.Store.DeleteIdentity(ctx, u.ID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.oidc.unlinked", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"identity_id": id}})
	noContent(w)
}

// ---------------------------------------------------------------------------
// Client settings and per-user volumes
// ---------------------------------------------------------------------------

func (a *API) getUserSettings(w http.ResponseWriter, r *http.Request) {
	raw, err := a.Store.GetUserSettings(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": raw})
}

func (a *API) putUserSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings json.RawMessage `json:"settings"`
	}
	if err := decodeLimit(w, r, &req, maxUserSettingsBytes+1024); err != nil {
		a.fail(w, r, err)
		return
	}
	trimmed := bytes.TrimSpace(req.Settings)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		a.fail(w, r, apperr.Invalid("settings", "Settings must be a JSON object."))
		return
	}
	if len(trimmed) > maxUserSettingsBytes {
		a.fail(w, r, apperr.Invalid("settings", "Settings are too large."))
		return
	}
	if err := a.Store.PutUserSettings(r.Context(), userFrom(r.Context()).ID, trimmed); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) listVolumes(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListVolumeOverrides(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.VolumeOverride{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"volumes": list})
}

func (a *API) putVolume(w http.ResponseWriter, r *http.Request) {
	target, err := pathID(r, "userId")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Volume int  `json:"volume"`
		Muted  bool `json:"muted"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Volume < 0 || req.Volume > 200 {
		a.fail(w, r, apperr.Invalid("volume", "The volume must be between 0 and 200."))
		return
	}
	u := userFrom(r.Context())
	if target == u.ID {
		a.fail(w, r, apperr.Invalid("user_id", "You cannot set your own volume."))
		return
	}
	err = a.Store.PutVolumeOverride(r.Context(), u.ID, store.VolumeOverride{TargetUserID: target, Volume: req.Volume, LocallyMuted: req.Muted})
	if errors.Is(err, store.ErrConstraint) || errors.Is(err, store.ErrNotFound) {
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}
