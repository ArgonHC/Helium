package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Account states.
const (
	StatusPendingApproval = "pending_approval"
	StatusActive          = "active"
	StatusDisabled        = "disabled"
)

// User is a row of the users table.
type User struct {
	ID                string
	Username          string
	Email             *string
	EmailVerifiedAt   *time.Time
	DisplayName       *string
	PasswordHash      *string
	PasswordChangedAt *time.Time
	AccountStatus     string
	IsGuest           bool
	GuestExpiresAt    *time.Time
	IsBot             bool
	// HomeServerID and HomeUserID are set for accounts of users from a
	// trusted Helium server (federation): the server id of their home
	// server and their user id there.
	HomeServerID       *string
	HomeUserID         *string
	PresencePreference string
	StatusText         *string
	AvatarFileID       *string
	Locale             string
	SocialLinks        map[string]string
	ReadReceipts       bool
	// TimeoutUntil is set while the user is timed out (see TimedOut).
	TimeoutUntil     *time.Time
	TOTPSecretEnc    []byte
	TOTPEnabledAt    *time.Time
	MFARequired      bool
	ServerMuted      bool
	ServerDeafened   bool
	SecurityStamp    string
	FailedLoginCount int
	LockedUntil      *time.Time
	LastLoginAt      *time.Time
	LastSeenAt       *time.Time
	ApprovedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// TOTPEnabled reports whether TOTP is active.
func (u *User) TOTPEnabled() bool { return u.TOTPEnabledAt != nil && len(u.TOTPSecretEnc) > 0 }

// Name returns the display name or the username.
func (u *User) Name() string {
	if u.DisplayName != nil && *u.DisplayName != "" {
		return *u.DisplayName
	}
	return u.Username
}

const userColumns = `u.id::text, u.username::text, u.email::text, u.email_verified_at, u.display_name,
	u.password_hash, u.password_changed_at, u.account_status, u.is_guest, u.guest_expires_at, u.is_bot,
	u.home_server_id::text, u.home_user_id::text, u.presence_preference, u.status_text, u.avatar_file_id::text, u.locale, u.social_links, u.read_receipts, u.timeout_until, u.totp_secret_enc,
	u.totp_enabled_at, u.mfa_required, u.server_muted, u.server_deafened, u.security_stamp::text,
	u.failed_login_count, u.locked_until, u.last_login_at, u.last_seen_at, u.approved_at,
	u.created_at, u.updated_at`

// scanTargets returns the destinations for userColumns, in order.
func (u *User) scanTargets() []any {
	return []any{&u.ID, &u.Username, &u.Email, &u.EmailVerifiedAt, &u.DisplayName,
		&u.PasswordHash, &u.PasswordChangedAt, &u.AccountStatus, &u.IsGuest, &u.GuestExpiresAt, &u.IsBot,
		&u.HomeServerID, &u.HomeUserID, &u.PresencePreference, &u.StatusText, &u.AvatarFileID, &u.Locale, &u.SocialLinks, &u.ReadReceipts, &u.TimeoutUntil, &u.TOTPSecretEnc,
		&u.TOTPEnabledAt, &u.MFARequired, &u.ServerMuted, &u.ServerDeafened, &u.SecurityStamp,
		&u.FailedLoginCount, &u.LockedUntil, &u.LastLoginAt, &u.LastSeenAt, &u.ApprovedAt,
		&u.CreatedAt, &u.UpdatedAt}
}

func scanUser(row pgx.Row) (*User, error) {
	u := &User{}
	if err := row.Scan(u.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return u, nil
}

// NewUser holds the fields for creating an account.
type NewUser struct {
	Username       string
	Email          *string
	DisplayName    *string
	PasswordHash   *string
	AccountStatus  string
	IsGuest        bool
	GuestExpiresAt *time.Time
	IsBot          bool
	MFARequired    bool
	Locale         string
	CreatedBy      *string
	InviteID       *string
	HomeServerID   *string
	HomeUserID     *string
}

// CreateUser inserts a user.
func (s *Store) CreateUser(ctx context.Context, n NewUser) (*User, error) {
	if n.AccountStatus == "" {
		n.AccountStatus = StatusActive
	}
	if n.Locale == "" {
		n.Locale = "en"
	}
	var changed *time.Time
	if n.PasswordHash != nil {
		now := time.Now()
		changed = &now
	}
	return scanUser(s.q.QueryRow(ctx, `
		INSERT INTO users AS u (username, email, display_name, password_hash, password_changed_at,
			account_status, is_guest, guest_expires_at, mfa_required, locale, created_by, invite_id, is_bot,
			home_server_id, home_user_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING `+userColumns,
		n.Username, n.Email, n.DisplayName, n.PasswordHash, changed, n.AccountStatus, n.IsGuest,
		n.GuestExpiresAt, n.MFARequired, n.Locale, n.CreatedBy, n.InviteID, n.IsBot, n.HomeServerID, n.HomeUserID))
}

// GetUser returns a user by id.
func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id))
}

// GetUserByLogin finds a user by user name or e-mail (case-insensitive).
func (s *Store) GetUserByLogin(ctx context.Context, login string) (*User, error) {
	login = strings.TrimSpace(login)
	if strings.Contains(login, "@") {
		return scanUser(s.q.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.email = $1`, login))
	}
	return scanUser(s.q.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.username = $1`, login))
}

// UserFilter filters ListUsers.
type UserFilter struct {
	Query  string
	Status string
	RoleID string
	Limit  int
	Offset int
}

// UserWithRoles is a user plus its role ids (for admin listings).
type UserWithRoles struct {
	User
	RoleIDs []string
}

// ListUsers returns users ordered by user name and the total count.
func (s *Store) ListUsers(ctx context.Context, f UserFilter) ([]UserWithRoles, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	where := `WHERE ($1 = '' OR u.username ILIKE '%' || $1 || '%' OR u.display_name ILIKE '%' || $1 || '%' OR u.email ILIKE '%' || $1 || '%')
		AND (u.account_status = $2 OR ($2 = '' AND u.account_status <> 'remote'))
		AND ($3 = '' OR EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id AND ur.role_id::text = $3))`
	query := escapeLike(f.Query)
	var total int
	if err := s.q.QueryRow(ctx, `SELECT count(*) FROM users u `+where, query, f.Status, f.RoleID).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	rows, err := s.q.Query(ctx, `
		SELECT `+userColumns+`,
			coalesce((SELECT array_agg(ur.role_id::text ORDER BY ur.role_id) FROM user_roles ur WHERE ur.user_id = u.id), '{}')
		FROM users u `+where+`
		ORDER BY u.username LIMIT $4 OFFSET $5`, query, f.Status, f.RoleID, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	var out []UserWithRoles
	for rows.Next() {
		var r UserWithRoles
		u := &r.User
		if err := rows.Scan(append(u.scanTargets(), &r.RoleIDs)...); err != nil {
			return nil, 0, mapErr(err)
		}
		out = append(out, r)
	}
	return out, total, mapErr(rows.Err())
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(strings.TrimSpace(s))
}

// Profile holds the self-service profile fields of a user.
type Profile struct {
	DisplayName *string
	StatusText  *string
	Presence    string
	Locale      string
	SocialLinks map[string]string
	// ReadReceipts shares (and shows) read positions in direct messages.
	ReadReceipts bool
}

// UpdateProfile updates the self-service profile fields.
func (s *Store) UpdateProfile(ctx context.Context, id string, p Profile) (*User, error) {
	links := p.SocialLinks
	if links == nil {
		links = map[string]string{}
	}
	return scanUser(s.q.QueryRow(ctx, `
		UPDATE users u SET display_name = $2, status_text = $3, presence_preference = $4, locale = $5, social_links = $6,
			read_receipts = $7
		WHERE u.id = $1 RETURNING `+userColumns, id, p.DisplayName, p.StatusText, p.Presence, p.Locale, links, p.ReadReceipts))
}

// AdminUpdateUser updates administrative fields.
func (s *Store) AdminUpdateUser(ctx context.Context, id string, email, displayName *string, mfaRequired bool, guestExpiresAt *time.Time) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `
		UPDATE users u SET email = $2, display_name = $3, mfa_required = $4,
			guest_expires_at = CASE WHEN u.is_guest THEN $5::timestamptz ELSE NULL END
		WHERE u.id = $1 RETURNING `+userColumns, id, email, displayName, mfaRequired, guestExpiresAt))
}

// SetAccountStatus changes the account status. Disabling rotates the
// security stamp so outstanding access tokens stop working.
func (s *Store) SetAccountStatus(ctx context.Context, id, status string, approver *string) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `
		UPDATE users u SET account_status = $2,
			security_stamp = CASE WHEN $2 = 'disabled' THEN gen_random_uuid() ELSE u.security_stamp END,
			approved_by = CASE WHEN u.account_status = 'pending_approval' AND $2 = 'active' THEN $3 ELSE u.approved_by END,
			approved_at = CASE WHEN u.account_status = 'pending_approval' AND $2 = 'active' THEN now() ELSE u.approved_at END
		WHERE u.id = $1 RETURNING `+userColumns, id, status, approver))
}

// SetPassword stores a new password hash, rotates the security stamp and
// clears lockouts.
func (s *Store) SetPassword(ctx context.Context, id, hash string) error {
	return s.execOne(ctx, `
		UPDATE users SET password_hash = $2, password_changed_at = now(), security_stamp = gen_random_uuid(),
			failed_login_count = 0, locked_until = NULL
		WHERE id = $1`, id, hash)
}

// RehashPassword replaces the hash after a parameter upgrade (no stamp change).
func (s *Store) RehashPassword(ctx context.Context, id, hash string) error {
	return s.execOne(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, hash)
}

// RecordLoginFailure increments the failure counter and applies an
// exponential lockout after 5 failures (1, 2, 4 ... minutes, max 1 hour).
func (s *Store) RecordLoginFailure(ctx context.Context, id string) (int, *time.Time, error) {
	var count int
	var locked *time.Time
	err := s.q.QueryRow(ctx, `
		UPDATE users SET failed_login_count = failed_login_count + 1,
			locked_until = CASE WHEN failed_login_count + 1 >= 5
				THEN now() + least(interval '1 minute' * power(2, least(failed_login_count + 1 - 5, 10)), interval '1 hour')
				ELSE locked_until END
		WHERE id = $1 RETURNING failed_login_count, locked_until`, id).Scan(&count, &locked)
	return count, locked, mapErr(err)
}

// RecordLoginSuccess resets the failure counter.
func (s *Store) RecordLoginSuccess(ctx context.Context, id string) error {
	return s.execOne(ctx, `
		UPDATE users SET failed_login_count = 0, locked_until = NULL, last_login_at = now(), last_seen_at = now()
		WHERE id = $1`, id)
}

// RotateSecurityStamp invalidates all access tokens of the user.
func (s *Store) RotateSecurityStamp(ctx context.Context, id string) (string, error) {
	var stamp string
	err := s.q.QueryRow(ctx, `UPDATE users SET security_stamp = gen_random_uuid() WHERE id = $1 RETURNING security_stamp::text`, id).Scan(&stamp)
	return stamp, mapErr(err)
}

// SecurityStamp returns the current stamp and status of a user.
func (s *Store) SecurityStamp(ctx context.Context, id string) (string, string, error) {
	var stamp, status string
	err := s.q.QueryRow(ctx, `SELECT security_stamp::text, account_status FROM users WHERE id = $1`, id).Scan(&stamp, &status)
	return stamp, status, mapErr(err)
}

// EnableTOTP stores the encrypted secret and marks TOTP as enabled.
func (s *Store) EnableTOTP(ctx context.Context, id string, secretEnc []byte) error {
	return s.execOne(ctx, `UPDATE users SET totp_secret_enc = $2, totp_enabled_at = now() WHERE id = $1`, id, secretEnc)
}

// DisableTOTP removes the TOTP secret.
func (s *Store) DisableTOTP(ctx context.Context, id string) error {
	return s.execOne(ctx, `UPDATE users SET totp_secret_enc = NULL, totp_enabled_at = NULL WHERE id = $1`, id)
}

// DeleteUser removes a user (cascades to sessions, roles, credentials).
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM users WHERE id = $1`, id)
}

// TouchUser updates last_seen_at at most once per minute.
func (s *Store) TouchUser(ctx context.Context, id string) error {
	_, err := s.exec(ctx, `UPDATE users SET last_seen_at = now() WHERE id = $1 AND (last_seen_at IS NULL OR last_seen_at < now() - interval '1 minute')`, id)
	return err
}

// ExpireGuests disables guest accounts whose expiry passed and returns their ids.
func (s *Store) ExpireGuests(ctx context.Context) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		UPDATE users SET account_status = 'disabled', security_stamp = gen_random_uuid()
		WHERE is_guest AND guest_expires_at < now() AND account_status <> 'disabled'
		RETURNING id::text`)
	if err != nil {
		return nil, mapErr(err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CountUsers returns the number of user accounts (without users of other
// servers known only from shared channels).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM users WHERE account_status <> 'remote'`).Scan(&n)
	return n, mapErr(err)
}

// CountActiveAdministrators counts active, non-guest users holding a role
// with the ADMINISTRATOR bit, optionally excluding one user.
func (s *Store) CountActiveAdministrators(ctx context.Context, excludeUserID string) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `
		SELECT count(DISTINCT u.id) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles r ON r.id = ur.role_id
		WHERE (r.permissions & 1) = 1 AND u.account_status = 'active' AND NOT u.is_guest
		  AND ($1 = '' OR u.id::text <> $1)`, excludeUserID).Scan(&n)
	return n, mapErr(err)
}
