package store

import (
	"context"
	"encoding/json"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Invites
// ---------------------------------------------------------------------------

// Invite is a row of the invites table.
type Invite struct {
	ID            string
	CodeHint      string
	Label         *string
	RoleID        *string
	CreatesGuest  bool
	GuestTTLHours *int
	MaxUses       *int
	UseCount      int
	ExpiresAt     *time.Time
	RevokedAt     *time.Time
	CreatedBy     *string
	CreatedAt     time.Time
}

// Usable reports whether the invite can still be redeemed.
func (i *Invite) Usable(now time.Time) bool {
	if i.RevokedAt != nil {
		return false
	}
	if i.ExpiresAt != nil && !now.Before(*i.ExpiresAt) {
		return false
	}
	return i.MaxUses == nil || i.UseCount < *i.MaxUses
}

const inviteColumns = `i.id::text, i.code_hint, i.label, i.role_id::text, i.creates_guest, i.guest_ttl_hours,
	i.max_uses, i.use_count, i.expires_at, i.revoked_at, i.created_by::text, i.created_at`

func scanInvite(row pgx.Row) (*Invite, error) {
	i := &Invite{}
	if err := row.Scan(&i.ID, &i.CodeHint, &i.Label, &i.RoleID, &i.CreatesGuest, &i.GuestTTLHours,
		&i.MaxUses, &i.UseCount, &i.ExpiresAt, &i.RevokedAt, &i.CreatedBy, &i.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	return i, nil
}

// NewInvite holds the fields for creating an invite.
type NewInvite struct {
	CodeHash      []byte
	CodeHint      string
	Label         *string
	RoleID        *string
	CreatesGuest  bool
	GuestTTLHours *int
	MaxUses       *int
	ExpiresAt     *time.Time
	CreatedBy     *string
}

// CreateInvite inserts an invite.
func (s *Store) CreateInvite(ctx context.Context, n NewInvite) (*Invite, error) {
	return scanInvite(s.q.QueryRow(ctx, `
		INSERT INTO invites AS i (code_hash, code_hint, label, role_id, creates_guest, guest_ttl_hours, max_uses, expires_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+inviteColumns,
		n.CodeHash, n.CodeHint, n.Label, n.RoleID, n.CreatesGuest, n.GuestTTLHours, n.MaxUses, n.ExpiresAt, n.CreatedBy))
}

// ListInvites returns invites, newest first.
func (s *Store) ListInvites(ctx context.Context, includeInactive bool) ([]Invite, error) {
	rows, err := s.q.Query(ctx, `
		SELECT `+inviteColumns+` FROM invites i
		WHERE $1 OR (i.revoked_at IS NULL AND (i.expires_at IS NULL OR i.expires_at > now())
			AND (i.max_uses IS NULL OR i.use_count < i.max_uses))
		ORDER BY i.created_at DESC LIMIT 500`, includeInactive)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, mapErr(rows.Err())
}

// GetInviteByHash finds an invite by the hash of its code.
func (s *Store) GetInviteByHash(ctx context.Context, hash []byte) (*Invite, error) {
	return scanInvite(s.q.QueryRow(ctx, `SELECT `+inviteColumns+` FROM invites i WHERE i.code_hash = $1`, hash))
}

// ConsumeInvite atomically increments the use counter of a usable invite.
func (s *Store) ConsumeInvite(ctx context.Context, id string) error {
	return s.execOne(ctx, `
		UPDATE invites SET use_count = use_count + 1
		WHERE id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
		  AND (max_uses IS NULL OR use_count < max_uses)`, id)
}

// RecordInviteUse links a redeemed invite to the new user.
func (s *Store) RecordInviteUse(ctx context.Context, inviteID, userID string, ip *netip.Addr) error {
	_, err := s.exec(ctx, `INSERT INTO invite_uses (invite_id, user_id, ip_address) VALUES ($1, $2, $3)`, inviteID, userID, ip)
	return err
}

// RevokeInvite revokes an invite.
func (s *Store) RevokeInvite(ctx context.Context, id string) error {
	return s.execOne(ctx, `UPDATE invites SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
}

// ---------------------------------------------------------------------------
// Bans
// ---------------------------------------------------------------------------

// Ban is an active ban.
type Ban struct {
	ID        string
	Reason    *string
	ExpiresAt *time.Time
}

// ActiveBan returns an active ban for the user or IP address, if any.
func (s *Store) ActiveBan(ctx context.Context, userID string, ip *netip.Addr) (*Ban, error) {
	b := &Ban{}
	err := s.q.QueryRow(ctx, `
		SELECT id::text, reason, expires_at FROM bans
		WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
		  AND ((user_id IS NOT NULL AND user_id::text = $1) OR (ip_range IS NOT NULL AND $2::inet IS NOT NULL AND $2::inet <<= ip_range))
		ORDER BY expires_at DESC NULLS FIRST LIMIT 1`, userID, ip).Scan(&b.ID, &b.Reason, &b.ExpiresAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return b, nil
}

// ---------------------------------------------------------------------------
// Server settings
// ---------------------------------------------------------------------------

// AllSettings returns all settings as raw JSON values.
func (s *Store) AllSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.q.Query(ctx, `SELECT key, value FROM server_settings`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, mapErr(err)
		}
		out[k] = json.RawMessage(v)
	}
	return out, mapErr(rows.Err())
}

// GetSetting returns one raw setting value.
func (s *Store) GetSetting(ctx context.Context, key string) (json.RawMessage, error) {
	var v []byte
	err := s.q.QueryRow(ctx, `SELECT value FROM server_settings WHERE key = $1`, key).Scan(&v)
	return v, mapErr(err)
}

// SetSetting upserts a setting.
func (s *Store) SetSetting(ctx context.Context, key string, value json.RawMessage, by *string) error {
	_, err := s.exec(ctx, `
		INSERT INTO server_settings (key, value, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by`, key, []byte(value), by)
	return err
}

// DeleteSettings removes settings; it reports how many existed.
func (s *Store) DeleteSettings(ctx context.Context, keys ...string) (int64, error) {
	return s.exec(ctx, `DELETE FROM server_settings WHERE key = ANY($1)`, keys)
}

// SetSettingIfAbsent inserts a setting only if it does not exist yet.
func (s *Store) SetSettingIfAbsent(ctx context.Context, key string, value json.RawMessage) (bool, error) {
	n, err := s.exec(ctx, `INSERT INTO server_settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`, key, []byte(value))
	return n == 1, err
}

// ---------------------------------------------------------------------------
// Per-user preferences
// ---------------------------------------------------------------------------

// GetUserSettings returns the client preferences JSON object.
func (s *Store) GetUserSettings(ctx context.Context, userID string) (json.RawMessage, error) {
	var v []byte
	err := s.q.QueryRow(ctx, `SELECT settings FROM user_settings WHERE user_id = $1`, userID).Scan(&v)
	if err != nil {
		if mapErr(err) == ErrNotFound {
			return json.RawMessage(`{}`), nil
		}
		return nil, mapErr(err)
	}
	return v, nil
}

// PutUserSettings replaces the client preferences.
func (s *Store) PutUserSettings(ctx context.Context, userID string, settings json.RawMessage) error {
	_, err := s.exec(ctx, `
		INSERT INTO user_settings (user_id, settings) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET settings = EXCLUDED.settings`, userID, []byte(settings))
	return err
}

// VolumeOverride is a per-user playback volume.
type VolumeOverride struct {
	TargetUserID string `json:"user_id"`
	Volume       int    `json:"volume"`
	LocallyMuted bool   `json:"muted"`
}

// ListVolumeOverrides returns all overrides set by a user.
func (s *Store) ListVolumeOverrides(ctx context.Context, userID string) ([]VolumeOverride, error) {
	rows, err := s.q.Query(ctx, `SELECT target_user_id::text, volume, locally_muted FROM user_volume_overrides WHERE user_id = $1`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []VolumeOverride{}
	for rows.Next() {
		var v VolumeOverride
		if err := rows.Scan(&v.TargetUserID, &v.Volume, &v.LocallyMuted); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, v)
	}
	return out, mapErr(rows.Err())
}

// PutVolumeOverride upserts an override; volume 100 and not muted deletes it.
func (s *Store) PutVolumeOverride(ctx context.Context, userID string, v VolumeOverride) error {
	if v.Volume == 100 && !v.LocallyMuted {
		_, err := s.exec(ctx, `DELETE FROM user_volume_overrides WHERE user_id = $1 AND target_user_id = $2`, userID, v.TargetUserID)
		return err
	}
	_, err := s.exec(ctx, `
		INSERT INTO user_volume_overrides (user_id, target_user_id, volume, locally_muted) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, target_user_id) DO UPDATE SET volume = EXCLUDED.volume,
			locally_muted = EXCLUDED.locally_muted, updated_at = now()`, userID, v.TargetUserID, v.Volume, v.LocallyMuted)
	return err
}
