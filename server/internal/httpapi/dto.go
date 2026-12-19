package httpapi

import (
	"encoding/base64"
	"time"

	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// userView is the public representation of a user for its owner and for
// administrators.
type userView struct {
	ID                 string            `json:"id"`
	Username           string            `json:"username"`
	DisplayName        *string           `json:"display_name"`
	Email              *string           `json:"email,omitempty"`
	AccountStatus      string            `json:"account_status"`
	IsGuest            bool              `json:"is_guest"`
	GuestExpiresAt     *time.Time        `json:"guest_expires_at,omitempty"`
	IsBot              bool              `json:"is_bot"`
	HomeServerID       *string           `json:"home_server_id"`
	PresencePreference string            `json:"presence"`
	StatusText         *string           `json:"status_text"`
	SocialLinks        map[string]string `json:"social_links"`
	ReadReceipts       bool              `json:"read_receipts"`
	AvatarFileID       *string           `json:"avatar_file_id"`
	Locale             string            `json:"locale"`
	TOTPEnabled        bool              `json:"totp_enabled"`
	MFARequired        bool              `json:"mfa_required"`
	HasPassword        bool              `json:"has_password"`
	ServerMuted        bool              `json:"server_muted"`
	ServerDeafened     bool              `json:"server_deafened"`
	LockedUntil        *time.Time        `json:"locked_until,omitempty"`
	LastLoginAt        *time.Time        `json:"last_login_at"`
	LastSeenAt         *time.Time        `json:"last_seen_at"`
	CreatedAt          time.Time         `json:"created_at"`
	RoleIDs            []string          `json:"role_ids,omitempty"`
}

func viewUser(u *store.User) userView {
	v := userView{
		ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
		AccountStatus: u.AccountStatus, IsGuest: u.IsGuest, GuestExpiresAt: u.GuestExpiresAt, IsBot: u.IsBot,
		HomeServerID: u.HomeServerID, PresencePreference: u.PresencePreference, StatusText: u.StatusText, SocialLinks: u.SocialLinks, ReadReceipts: u.ReadReceipts, AvatarFileID: u.AvatarFileID,
		Locale: u.Locale, TOTPEnabled: u.TOTPEnabled(), MFARequired: u.MFARequired,
		HasPassword: u.PasswordHash != nil, ServerMuted: u.ServerMuted, ServerDeafened: u.ServerDeafened,
		LockedUntil: u.LockedUntil, LastLoginAt: u.LastLoginAt, LastSeenAt: u.LastSeenAt, CreatedAt: u.CreatedAt,
	}
	if v.SocialLinks == nil {
		v.SocialLinks = map[string]string{}
	}
	return v
}

type roleView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	SystemKey   *string   `json:"system_key"`
	Description *string   `json:"description"`
	Permissions int64     `json:"permissions"`
	PermNames   []string  `json:"permission_names"`
	Position    int       `json:"position"`
	Color       *int      `json:"color"`
	Hoist       bool      `json:"hoist"`
	Mentionable bool      `json:"mentionable"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func viewRole(r *store.Role) roleView {
	return roleView{
		ID: r.ID, Name: r.Name, SystemKey: r.SystemKey, Description: r.Description,
		Permissions: r.Permissions, PermNames: rbac.Permissions(r.Permissions).Names(), Position: r.Position,
		Color: r.Color, Hoist: r.Hoist, Mentionable: r.Mentionable, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

type sessionView struct {
	ID          string     `json:"id"`
	AuthMethod  string     `json:"auth_method"`
	DeviceLabel *string    `json:"device_label"`
	UserAgent   *string    `json:"user_agent"`
	IPAddress   *string    `json:"ip_address"`
	MFAVerified bool       `json:"mfa_verified"`
	CreatedAt   time.Time  `json:"created_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Current     bool       `json:"current"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

func viewSession(s *store.Session, currentID string) sessionView {
	v := sessionView{
		ID: s.ID, AuthMethod: s.AuthMethod, DeviceLabel: s.DeviceLabel, UserAgent: s.UserAgent,
		MFAVerified: s.MFAVerifiedAt != nil, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt,
		ExpiresAt: s.ExpiresAt, Current: s.ID == currentID, RevokedAt: s.RevokedAt,
	}
	if s.IPAddress != nil {
		ip := s.IPAddress.String()
		v.IPAddress = &ip
	}
	return v
}

type passkeyView struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	CredentialID   string     `json:"credential_id"`
	BackupEligible bool       `json:"backup_eligible"`
	BackupState    bool       `json:"backup_state"`
	CloneWarning   bool       `json:"clone_warning"`
	Transports     []string   `json:"transports"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
}

func viewPasskey(p *store.Passkey) passkeyView {
	t := p.Transports
	if t == nil {
		t = []string{}
	}
	return passkeyView{
		ID: p.ID, Name: p.Name, CredentialID: base64.RawURLEncoding.EncodeToString(p.CredentialID),
		BackupEligible: p.BackupEligible, BackupState: p.BackupState, CloneWarning: p.CloneWarning,
		Transports: t, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt,
	}
}

type inviteView struct {
	ID            string     `json:"id"`
	CodeHint      string     `json:"code_hint"`
	Label         *string    `json:"label"`
	RoleID        *string    `json:"role_id"`
	CreatesGuest  bool       `json:"creates_guest"`
	GuestTTLHours *int       `json:"guest_ttl_hours"`
	MaxUses       *int       `json:"max_uses"`
	UseCount      int        `json:"use_count"`
	ExpiresAt     *time.Time `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
	CreatedBy     *string    `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	Usable        bool       `json:"usable"`
	Code          string     `json:"code,omitempty"`
	URL           string     `json:"url,omitempty"`
}

func viewInvite(i *store.Invite, now time.Time) inviteView {
	return inviteView{
		ID: i.ID, CodeHint: i.CodeHint, Label: i.Label, RoleID: i.RoleID, CreatesGuest: i.CreatesGuest,
		GuestTTLHours: i.GuestTTLHours, MaxUses: i.MaxUses, UseCount: i.UseCount, ExpiresAt: i.ExpiresAt,
		RevokedAt: i.RevokedAt, CreatedBy: i.CreatedBy, CreatedAt: i.CreatedAt, Usable: i.Usable(now),
	}
}

type identityView struct {
	ID          string     `json:"id"`
	Provider    string     `json:"provider"`
	Email       *string    `json:"email"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
}
