package auth

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// RegisterInput is a self-registration request.
type RegisterInput struct {
	Username    string
	Email       string
	DisplayName string
	Password    string
	InviteCode  string
	Locale      string
}

// RegisterResult reports the outcome of a registration.
type RegisterResult struct {
	User            *store.User
	PendingApproval bool
	Session         *IssuedSession
}

// InviteHash returns the stored hash of an invite code.
func InviteHash(code string) []byte {
	return keys.SHA256(strings.TrimSpace(code))
}

// LookupInvite returns a usable invite for a code.
func (s *Service) LookupInvite(ctx context.Context, code string) (*store.Invite, error) {
	code = strings.TrimSpace(code)
	if len(code) < 16 || len(code) > 64 {
		return nil, apperr.BadRequest("invite_invalid", "This invite link is invalid or has expired.")
	}
	inv, err := s.store.GetInviteByHash(ctx, InviteHash(code))
	if errors.Is(err, store.ErrNotFound) || (err == nil && !inv.Usable(s.now())) {
		return nil, apperr.BadRequest("invite_invalid", "This invite link is invalid or has expired.")
	}
	return inv, err
}

// Register creates an account according to the registration mode.
func (s *Service) Register(ctx context.Context, client Client, in RegisterInput) (*RegisterResult, error) {
	if err := s.rateLimit(ctx, "register:ip:"+client.ipKey(), ratelimit.Registration); err != nil {
		return nil, err
	}
	mode := s.settings.String(ctx, settings.RegistrationMode, "invite")
	var invite *store.Invite
	if in.InviteCode != "" {
		inv, err := s.LookupInvite(ctx, in.InviteCode)
		if err != nil {
			return nil, err
		}
		invite = inv
	}
	switch {
	case mode == "closed":
		return nil, apperr.Forbidden("registration_closed", "Registration is closed. Ask an administrator for an account.")
	case mode == "invite" && invite == nil:
		return nil, apperr.Forbidden("invite_required", "An invite link is required to register.")
	}

	in.Username = strings.TrimSpace(in.Username)
	if err := ValidateUsername(in.Username); err != nil {
		return nil, err
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	displayName, err := ValidateDisplayName(in.DisplayName)
	if err != nil {
		return nil, err
	}
	if err := ValidatePassword(in.Password, int(s.settings.Int(ctx, settings.PasswordMinLength, MinPasswordLength)), in.Username); err != nil {
		return nil, apperr.Invalid("password", err.Error())
	}
	locale := in.Locale
	if locale != "de" {
		locale = s.settings.String(ctx, settings.ServerDefaultLocale, "en")
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return nil, err
	}

	status := store.StatusActive
	if invite == nil && s.settings.Bool(ctx, settings.RegistrationRequireApprove, true) {
		status = store.StatusPendingApproval
	}
	roleKey := s.settings.String(ctx, settings.RegistrationDefaultRole, "user")
	isGuest := roleKey == "guest"
	var guestExpires *time.Time
	if invite != nil && invite.CreatesGuest {
		isGuest = true
	}
	if isGuest {
		hours := s.settings.Int(ctx, settings.GuestDefaultTTLHours, 24)
		if invite != nil && invite.GuestTTLHours != nil {
			hours = int64(*invite.GuestTTLHours)
		}
		t := s.now().Add(time.Duration(hours) * time.Hour)
		guestExpires = &t
	}

	var created *store.User
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		var inviteID *string
		roleID := ""
		if invite != nil {
			if err := tx.ConsumeInvite(ctx, invite.ID); err != nil {
				return apperr.BadRequest("invite_invalid", "This invite link is invalid or has expired.")
			}
			inviteID = &invite.ID
			if invite.RoleID != nil {
				roleID = *invite.RoleID
			}
		}
		if roleID == "" {
			key := "user"
			if isGuest {
				key = "guest"
			}
			r, err := tx.GetRoleBySystemKey(ctx, key)
			if err != nil {
				return err
			}
			roleID = r.ID
		}
		u, err := tx.CreateUser(ctx, store.NewUser{
			Username: in.Username, Email: email, DisplayName: displayName, PasswordHash: &hash,
			AccountStatus: status, IsGuest: isGuest, GuestExpiresAt: guestExpires, Locale: locale, InviteID: inviteID,
		})
		if err != nil {
			return mapUserConflict(err)
		}
		if err := tx.AddUserRole(ctx, u.ID, roleID, nil); err != nil {
			return err
		}
		if invite != nil {
			if err := tx.RecordInviteUse(ctx, invite.ID, u.ID, client.IP); err != nil {
				return err
			}
		}
		created = u
		return nil
	})
	if err != nil {
		return nil, err
	}

	actor := &audit.Actor{UserID: created.ID, Username: created.Username, IP: client.IP, UserAgent: client.UserAgent}
	meta := map[string]any{"status": status, "guest": isGuest}
	if invite != nil {
		meta["invite_id"] = invite.ID
		s.audit.Log(ctx, audit.Event{Action: "invite.used", Actor: actor, TargetType: "invite", TargetID: invite.ID})
	}
	s.audit.Log(ctx, audit.Event{Action: "user.registered", Actor: actor, TargetType: "user", TargetID: created.ID, Metadata: meta})

	res := &RegisterResult{User: created, PendingApproval: status == store.StatusPendingApproval}
	if !res.PendingApproval {
		sess, err := s.IssueSession(ctx, client, created, MethodPassword, false)
		if err != nil {
			return nil, err
		}
		res.Session = sess
	}
	return res, nil
}

// mapUserConflict turns unique violations into field errors.
func mapUserConflict(err error) error {
	if !errors.Is(err, store.ErrConflict) {
		return err
	}
	switch store.ConflictConstraint(err) {
	case "users_email_key":
		return apperr.Conflict("email_taken", "This e-mail address is already in use.")
	default:
		return apperr.Conflict("username_taken", "This user name is already taken.")
	}
}

// ValidateDisplayName checks an optional display name.
func ValidateDisplayName(name string) (*string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(name) > 64 {
		return nil, apperr.Invalid("display_name", "The display name must be at most 64 characters.")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return nil, apperr.Invalid("display_name", "The display name contains invalid characters.")
		}
	}
	return &name, nil
}

// CreateUserInput is used by administrators and the CLI.
type CreateUserInput struct {
	Username       string
	Email          string
	DisplayName    string
	Password       string // empty = no password (passkey/SSO only)
	RoleIDs        []string
	IsGuest        bool
	GuestExpiresAt *time.Time
	MFARequired    bool
	CreatedBy      *string
	// BotTokenHash makes the account a bot that signs in with this token
	// (SHA-256) instead of a password.
	BotTokenHash []byte
}

// CreateUser creates an active account directly.
func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (*store.User, error) {
	in.Username = strings.TrimSpace(in.Username)
	if err := ValidateUsername(in.Username); err != nil {
		return nil, err
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	displayName, err := ValidateDisplayName(in.DisplayName)
	if err != nil {
		return nil, err
	}
	bot := len(in.BotTokenHash) > 0
	if bot && (in.Password != "" || in.IsGuest || in.Email != "") {
		return nil, apperr.BadRequest("invalid_bot", "Bot accounts have no password, e-mail or guest expiry.")
	}
	var hash *string
	if in.Password != "" {
		if err := ValidatePassword(in.Password, int(s.settings.Int(ctx, settings.PasswordMinLength, MinPasswordLength)), in.Username); err != nil {
			return nil, apperr.Invalid("password", err.Error())
		}
		h, err := s.hasher.Hash(ctx, in.Password)
		if err != nil {
			return nil, err
		}
		hash = &h
	}
	if in.IsGuest && in.GuestExpiresAt == nil {
		t := s.now().Add(time.Duration(s.settings.Int(ctx, settings.GuestDefaultTTLHours, 24)) * time.Hour)
		in.GuestExpiresAt = &t
	}
	if !in.IsGuest {
		in.GuestExpiresAt = nil
	}
	var created *store.User
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		u, err := tx.CreateUser(ctx, store.NewUser{
			Username: in.Username, Email: email, DisplayName: displayName, PasswordHash: hash,
			AccountStatus: store.StatusActive, IsGuest: in.IsGuest, GuestExpiresAt: in.GuestExpiresAt, IsBot: bot,
			MFARequired: in.MFARequired, CreatedBy: in.CreatedBy,
			Locale: s.settings.String(ctx, settings.ServerDefaultLocale, "en"),
		})
		if err != nil {
			return mapUserConflict(err)
		}
		for _, rid := range in.RoleIDs {
			if err := tx.AddUserRole(ctx, u.ID, rid, in.CreatedBy); err != nil {
				return err
			}
		}
		if bot {
			if err := tx.SetBotToken(ctx, u.ID, in.BotTokenHash, in.CreatedBy); err != nil {
				return err
			}
		}
		created = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "user.created", TargetType: "user", TargetID: created.ID,
		Metadata: map[string]any{"username": created.Username, "roles": in.RoleIDs, "guest": in.IsGuest, "bot": bot}})
	return created, nil
}

// ExternalLogin signs in a user who was authenticated by an external
// identity provider (OIDC). Configured second factors are still required;
// the provider counts as the first factor only.
func (s *Service) ExternalLogin(ctx context.Context, client Client, u *store.User, method string) (*LoginResult, error) {
	actor := &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent}
	if err := s.checkAccount(ctx, u, client); err != nil {
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Denied, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"reason": errCode(err), "method": method}})
		return nil, err
	}
	if err := s.store.RecordLoginSuccess(ctx, u.ID); err != nil {
		return nil, err
	}
	methods, err := s.MFAMethods(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(methods) > 0 {
		ch, err := s.newChallenge(ctx, u.ID, method)
		if err != nil {
			return nil, err
		}
		s.audit.Log(ctx, audit.Event{Action: "auth.login.mfa_challenge", Actor: actor, TargetType: "user", TargetID: u.ID,
			Metadata: map[string]any{"method": method}})
		return &LoginResult{Challenge: &Challenge{Token: ch, Methods: methods}}, nil
	}
	sess, err := s.IssueSession(ctx, client, u, method, false)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.login.success", Actor: actor, TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": method, "session_id": sess.SessionID}})
	return &LoginResult{Session: sess}, nil
}

// FederatedLogin signs in the account of a user who was authenticated by
// their home server. When the home server verified a second factor, the
// session counts as MFA-verified; otherwise second factors configured here
// are required, as for OIDC.
func (s *Service) FederatedLogin(ctx context.Context, client Client, u *store.User, mfaVerified bool) (*LoginResult, error) {
	if !mfaVerified {
		return s.ExternalLogin(ctx, client, u, MethodFederation)
	}
	actor := &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent}
	if err := s.checkAccount(ctx, u, client); err != nil {
		s.audit.Log(ctx, audit.Event{Action: "auth.login.failure", Outcome: audit.Denied, Actor: actor,
			TargetType: "user", TargetID: u.ID, Metadata: map[string]any{"reason": errCode(err), "method": MethodFederation}})
		return nil, err
	}
	if err := s.store.RecordLoginSuccess(ctx, u.ID); err != nil {
		return nil, err
	}
	sess, err := s.IssueSession(ctx, client, u, MethodFederation, true)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.login.success", Actor: actor, TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"method": MethodFederation, "second_factor": "home_server", "session_id": sess.SessionID}})
	return &LoginResult{Session: sess}, nil
}

// ResetMFA removes every second factor of a user (TOTP, recovery codes and
// passkeys) and signs the user out everywhere. Used by administrators and
// the CLI when a user lost their devices.
func (s *Service) ResetMFA(ctx context.Context, u *store.User) error {
	keys, err := s.store.ListPasskeys(ctx, u.ID)
	if err != nil {
		return err
	}
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.DisableTOTP(ctx, u.ID); err != nil {
			return err
		}
		if err := tx.DeleteRecoveryCodes(ctx, u.ID); err != nil {
			return err
		}
		for _, k := range keys {
			if err := tx.DeletePasskey(ctx, u.ID, k.ID); err != nil {
				return err
			}
		}
		_, err := tx.RotateSecurityStamp(ctx, u.ID)
		return err
	})
	if err != nil {
		return err
	}
	s.InvalidateUser(ctx, u.ID)
	n, err := s.RevokeAllSessions(ctx, u.ID, "", "mfa_reset")
	if err != nil {
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "auth.mfa.reset", TargetType: "user", TargetID: u.ID,
		Metadata: map[string]any{"passkeys_removed": len(keys), "totp_removed": u.TOTPEnabled(), "revoked_sessions": n}})
	return nil
}
