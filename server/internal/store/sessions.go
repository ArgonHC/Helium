package store

import (
	"context"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
)

// Session is a row of the sessions table.
type Session struct {
	ID            string
	UserID        string
	AuthMethod    string
	MFAVerifiedAt *time.Time
	UserAgent     *string
	DeviceLabel   *string
	IPAddress     *netip.Addr
	CreatedAt     time.Time
	LastSeenAt    time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
	RevokedReason *string
}

const sessionColumns = `s.id::text, s.user_id::text, s.auth_method, s.mfa_verified_at, s.user_agent,
	s.device_label, s.ip_address, s.created_at, s.last_seen_at, s.expires_at, s.revoked_at, s.revoked_reason`

func scanSession(row pgx.Row) (*Session, error) {
	x := &Session{}
	if err := row.Scan(&x.ID, &x.UserID, &x.AuthMethod, &x.MFAVerifiedAt, &x.UserAgent, &x.DeviceLabel,
		&x.IPAddress, &x.CreatedAt, &x.LastSeenAt, &x.ExpiresAt, &x.RevokedAt, &x.RevokedReason); err != nil {
		return nil, mapErr(err)
	}
	return x, nil
}

// NewSession holds the fields for creating a session.
type NewSession struct {
	UserID           string
	RefreshTokenHash []byte
	AuthMethod       string
	MFAVerified      bool
	UserAgent        string
	DeviceLabel      string
	IP               *netip.Addr
	ExpiresAt        time.Time
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// CreateSession inserts a session.
func (s *Store) CreateSession(ctx context.Context, n NewSession) (*Session, error) {
	var mfa *time.Time
	if n.MFAVerified {
		now := time.Now()
		mfa = &now
	}
	return scanSession(s.q.QueryRow(ctx, `
		INSERT INTO sessions AS s (user_id, refresh_token_hash, auth_method, mfa_verified_at, user_agent,
			device_label, ip_address, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+sessionColumns,
		n.UserID, n.RefreshTokenHash, n.AuthMethod, mfa, nullIfEmpty(truncate(n.UserAgent, 512)),
		nullIfEmpty(truncate(n.DeviceLabel, 128)), n.IP, n.ExpiresAt))
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// GetSession returns a session by id.
func (s *Store) GetSession(ctx context.Context, id string) (*Session, error) {
	return scanSession(s.q.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions s WHERE s.id = $1`, id))
}

// GetSessionByRefreshHash finds a session by its current refresh token.
func (s *Store) GetSessionByRefreshHash(ctx context.Context, hash []byte) (*Session, error) {
	return scanSession(s.q.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions s WHERE s.refresh_token_hash = $1`, hash))
}

// GetSessionByPreviousHash finds a session whose previous (already rotated)
// refresh token matches: a sign of token theft.
func (s *Store) GetSessionByPreviousHash(ctx context.Context, hash []byte) (*Session, error) {
	return scanSession(s.q.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions s WHERE s.previous_refresh_token_hash = $1`, hash))
}

// RotateRefreshToken atomically replaces the refresh token if oldHash is
// still current. Returns ErrNotFound if another request rotated it first.
func (s *Store) RotateRefreshToken(ctx context.Context, id string, oldHash, newHash []byte, ip *netip.Addr, idleUntil time.Time) error {
	return s.execOne(ctx, `
		UPDATE sessions SET refresh_token_hash = $3, previous_refresh_token_hash = $2,
			last_seen_at = now(), ip_address = coalesce($4, ip_address)
		WHERE id = $1 AND refresh_token_hash = $2 AND revoked_at IS NULL AND expires_at > now()
		  AND last_seen_at > $5`, id, oldHash, newHash, ip, idleUntil)
}

// MarkSessionMFAVerified records a completed second factor.
func (s *Store) MarkSessionMFAVerified(ctx context.Context, id string) error {
	return s.execOne(ctx, `UPDATE sessions SET mfa_verified_at = now() WHERE id = $1`, id)
}

// RevokeSession revokes one session of a user.
func (s *Store) RevokeSession(ctx context.Context, userID, id, reason string) error {
	return s.execOne(ctx, `
		UPDATE sessions SET revoked_at = now(), revoked_reason = $3
		WHERE id = $2 AND user_id = $1 AND revoked_at IS NULL`, userID, id, reason)
}

// RevokeUserSessions revokes all sessions of a user except one (may be
// empty) and returns the revoked ids.
func (s *Store) RevokeUserSessions(ctx context.Context, userID, exceptID, reason string) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		UPDATE sessions SET revoked_at = now(), revoked_reason = $3
		WHERE user_id = $1 AND revoked_at IS NULL AND ($2 = '' OR id::text <> $2)
		RETURNING id::text`, userID, exceptID, reason)
	if err != nil {
		return nil, mapErr(err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ListActiveSessions returns the user's sessions that are not revoked or expired.
func (s *Store) ListActiveSessions(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.q.Query(ctx, `
		SELECT `+sessionColumns+` FROM sessions s
		WHERE s.user_id = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
		ORDER BY s.last_seen_at DESC LIMIT 100`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, mapErr(rows.Err())
}

// DeleteStaleSessions removes sessions that expired or were revoked more
// than 30 days ago.
func (s *Store) DeleteStaleSessions(ctx context.Context) (int64, error) {
	return s.exec(ctx, `
		DELETE FROM sessions
		WHERE expires_at < now() - interval '30 days' OR revoked_at < now() - interval '30 days'`)
}
