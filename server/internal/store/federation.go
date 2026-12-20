package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Federation peer states.
const (
	// PeerPending: added here, but the other server has not added this one
	// yet (or removed it again).
	PeerPending = "pending"
	// PeerActive: both servers have added each other.
	PeerActive = "active"
)

// FederationPeer is a row of federation_peers: another Helium server.
type FederationPeer struct {
	ID        string
	ServerID  string
	URL       string
	Name      string
	PublicKey []byte
	Status    string
	// TrustInbound: users of the peer may sign in on this server.
	TrustInbound bool
	// RemoteTrustsUs: the peer lets users of this server sign in there.
	RemoteTrustsUs  bool
	DefaultRoleID   *string
	RequireApproval bool
	RemoteVersion   *string
	OnlineUsers     *int
	LastSeenAt      *time.Time
	LastError       *string
	ActivatedAt     *time.Time
	CreatedBy       *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	// Accounts is the number of local accounts of the peer's users, not
	// counting authors known only from shared channels (only filled by
	// ListFederationPeers).
	Accounts int
}

const peerColumns = `p.id::text, p.server_id::text, p.url, p.name, p.public_key, p.status, p.trust_inbound,
	p.remote_trusts_us, p.default_role_id::text, p.require_approval, p.remote_version, p.online_users,
	p.last_seen_at, p.last_error, p.activated_at, p.created_by::text, p.created_at, p.updated_at`

func (p *FederationPeer) scanTargets() []any {
	return []any{&p.ID, &p.ServerID, &p.URL, &p.Name, &p.PublicKey, &p.Status, &p.TrustInbound,
		&p.RemoteTrustsUs, &p.DefaultRoleID, &p.RequireApproval, &p.RemoteVersion, &p.OnlineUsers,
		&p.LastSeenAt, &p.LastError, &p.ActivatedAt, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt}
}

func scanPeer(row pgx.Row) (*FederationPeer, error) {
	p := &FederationPeer{}
	if err := row.Scan(p.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// ListFederationPeers returns all peers ordered by name, with the number of
// local accounts of their users.
func (s *Store) ListFederationPeers(ctx context.Context) ([]FederationPeer, error) {
	rows, err := s.q.Query(ctx, `
		SELECT `+peerColumns+`, (SELECT count(*) FROM users u WHERE u.home_server_id = p.server_id AND u.account_status <> 'remote')
		FROM federation_peers p ORDER BY lower(p.name), p.url`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []FederationPeer
	for rows.Next() {
		var p FederationPeer
		if err := rows.Scan(append(p.scanTargets(), &p.Accounts)...); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, p)
	}
	return out, mapErr(rows.Err())
}

// GetFederationPeer returns a peer by its row id.
func (s *Store) GetFederationPeer(ctx context.Context, id string) (*FederationPeer, error) {
	return scanPeer(s.q.QueryRow(ctx, `SELECT `+peerColumns+` FROM federation_peers p WHERE p.id = $1`, id))
}

// GetFederationPeerByServerID returns a peer by the other server's id.
func (s *Store) GetFederationPeerByServerID(ctx context.Context, serverID string) (*FederationPeer, error) {
	return scanPeer(s.q.QueryRow(ctx, `SELECT `+peerColumns+` FROM federation_peers p WHERE p.server_id = $1`, serverID))
}

// NewFederationPeer holds the fields for adding a peer.
type NewFederationPeer struct {
	ServerID        string
	URL             string
	Name            string
	PublicKey       []byte
	TrustInbound    bool
	DefaultRoleID   *string
	RequireApproval bool
	CreatedBy       *string
}

// CreateFederationPeer adds a peer in the pending state.
func (s *Store) CreateFederationPeer(ctx context.Context, n NewFederationPeer) (*FederationPeer, error) {
	return scanPeer(s.q.QueryRow(ctx, `
		INSERT INTO federation_peers AS p (server_id, url, name, public_key, trust_inbound, default_role_id, require_approval, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING `+peerColumns,
		n.ServerID, n.URL, n.Name, n.PublicKey, n.TrustInbound, n.DefaultRoleID, n.RequireApproval, n.CreatedBy))
}

// UpdateFederationPeerSettings changes the local trust decision and the
// settings for accounts of the peer's users.
func (s *Store) UpdateFederationPeerSettings(ctx context.Context, id string, trustInbound bool, defaultRoleID *string, requireApproval bool) (*FederationPeer, error) {
	return scanPeer(s.q.QueryRow(ctx, `
		UPDATE federation_peers p SET trust_inbound = $2, default_role_id = $3, require_approval = $4
		WHERE p.id = $1 RETURNING `+peerColumns, id, trustInbound, defaultRoleID, requireApproval))
}

// UpdateFederationPeerIdentity stores a freshly fetched name, URL and key.
func (s *Store) UpdateFederationPeerIdentity(ctx context.Context, id, name, url string, key []byte) (*FederationPeer, error) {
	return scanPeer(s.q.QueryRow(ctx, `
		UPDATE federation_peers p SET name = $2, url = $3, public_key = $4, last_error = NULL
		WHERE p.id = $1 RETURNING `+peerColumns, id, name, url, key))
}

// PeerContact is what a successful exchange with a peer reported.
type PeerContact struct {
	Name           string
	RemoteTrustsUs bool
	// OnlineUsers and Version are only known from our own sync requests.
	OnlineUsers *int
	Version     *string
}

// RecordFederationContact marks a peer active after a verified exchange and
// stores what it reported. It returns whether the peer was pending before.
func (s *Store) RecordFederationContact(ctx context.Context, id string, c PeerContact) (bool, error) {
	var wasPending bool
	err := s.q.QueryRow(ctx, `
		UPDATE federation_peers p SET
			name = $2, remote_trusts_us = $3,
			online_users = COALESCE($4, p.online_users), remote_version = COALESCE($5, p.remote_version),
			last_seen_at = now(), last_error = NULL, status = 'active',
			activated_at = COALESCE(p.activated_at, now())
		FROM (SELECT status FROM federation_peers WHERE id = $1 FOR UPDATE) old
		WHERE p.id = $1
		RETURNING old.status = 'pending'`, id, c.Name, c.RemoteTrustsUs, c.OnlineUsers, c.Version).Scan(&wasPending)
	return wasPending, mapErr(err)
}

// RecordFederationError stores the reason the last exchange failed.
func (s *Store) RecordFederationError(ctx context.Context, id, code string) error {
	_, err := s.exec(ctx, `UPDATE federation_peers SET last_error = $2 WHERE id = $1`, id, code)
	return err
}

// SetFederationPeerPending moves a peer back to pending (the other server
// no longer knows this one) and reports whether it was active.
func (s *Store) SetFederationPeerPending(ctx context.Context, id, code string) (bool, error) {
	var wasActive bool
	err := s.q.QueryRow(ctx, `
		UPDATE federation_peers p SET status = 'pending', last_error = $2, remote_trusts_us = false, online_users = NULL
		FROM (SELECT status FROM federation_peers WHERE id = $1 FOR UPDATE) old
		WHERE p.id = $1
		RETURNING old.status = 'active'`, id, code).Scan(&wasActive)
	return wasActive, mapErr(err)
}

// DeleteFederationPeer removes a peer.
func (s *Store) DeleteFederationPeer(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM federation_peers WHERE id = $1`, id)
}

// GetUserByHome returns the local account of a user of another server.
func (s *Store) GetUserByHome(ctx context.Context, serverID, userID string) (*User, error) {
	return scanUser(s.q.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.home_server_id = $1 AND u.home_user_id = $2`, serverID, userID))
}

// FederatedUserIDs returns the local account ids of a peer's users.
func (s *Store) FederatedUserIDs(ctx context.Context, serverID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT id::text FROM users WHERE home_server_id = $1`, serverID)
	if err != nil {
		return nil, mapErr(err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// FederatedAccount maps a local account to the user id on its home server.
type FederatedAccount struct {
	UserID     string
	HomeUserID string
}

// FederatedAccountsWithSessions returns the accounts of a peer's users that
// have a session that is still usable, so their home server can confirm
// they are still allowed to sign in.
func (s *Store) FederatedAccountsWithSessions(ctx context.Context, serverID string, limit int) ([]FederatedAccount, error) {
	rows, err := s.q.Query(ctx, `
		SELECT u.id::text, u.home_user_id::text FROM users u
		WHERE u.home_server_id = $1 AND EXISTS (
			SELECT 1 FROM sessions s WHERE s.user_id = u.id AND s.revoked_at IS NULL AND s.expires_at > now())
		ORDER BY u.last_seen_at DESC NULLS LAST LIMIT $2`, serverID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FederatedAccount, error) {
		var a FederatedAccount
		err := r.Scan(&a.UserID, &a.HomeUserID)
		return a, err
	})
}

// UsableHomeUsers filters ids down to this server's own users (not
// accounts of other servers' users) who may sign in on other servers:
// active, not a bot or guest, and not banned.
func (s *Store) UsableHomeUsers(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.q.Query(ctx, `
		SELECT u.id::text FROM users u
		WHERE u.id = ANY($1::uuid[]) AND u.home_server_id IS NULL AND u.account_status = 'active'
		  AND NOT u.is_bot AND NOT u.is_guest
		  AND NOT EXISTS (SELECT 1 FROM bans b WHERE b.user_id = u.id AND b.revoked_at IS NULL
			AND (b.expires_at IS NULL OR b.expires_at > now()))`, ids)
	if err != nil {
		return nil, mapErr(err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
