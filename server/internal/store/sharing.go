package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// StatusRemote is the account status of users of another server who are
// known here only as authors in shared channels. They cannot sign in.
const StatusRemote = "remote"

// ---------------------------------------------------------------------------
// Host side: channels shared with other servers
// ---------------------------------------------------------------------------

// ChannelShare is a row of channel_shares with the names of the channel
// and the server.
type ChannelShare struct {
	ID              string
	ChannelID       string
	PeerID          string
	SubscribedAt    *time.Time
	DeliveredSeq    int64
	LastDeliveredAt *time.Time
	LastError       *string
	CreatedBy       *string
	CreatedAt       time.Time
	ChannelName     string
	ChannelTopic    *string
	PeerServerID    string
	PeerName        string
}

const shareColumns = `s.id::text, s.channel_id::text, s.peer_id::text, s.subscribed_at, s.delivered_seq,
	s.last_delivered_at, s.last_error, s.created_by::text, s.created_at, c.name, c.topic, p.server_id::text, p.name`

const shareFrom = `channel_shares s JOIN channels c ON c.id = s.channel_id JOIN federation_peers p ON p.id = s.peer_id`

func scanShare(row pgx.Row) (*ChannelShare, error) {
	s := &ChannelShare{}
	err := row.Scan(&s.ID, &s.ChannelID, &s.PeerID, &s.SubscribedAt, &s.DeliveredSeq, &s.LastDeliveredAt, &s.LastError,
		&s.CreatedBy, &s.CreatedAt, &s.ChannelName, &s.ChannelTopic, &s.PeerServerID, &s.PeerName)
	if err != nil {
		return nil, mapErr(err)
	}
	return s, nil
}

func collectShares(rows pgx.Rows, err error) ([]ChannelShare, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []ChannelShare{}
	for rows.Next() {
		s, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, mapErr(rows.Err())
}

// CreateChannelShare shares a channel with a peer (ErrConflict if it
// already is).
func (s *Store) CreateChannelShare(ctx context.Context, channelID, peerID string, by *string) (*ChannelShare, error) {
	var id string
	if err := s.q.QueryRow(ctx, `INSERT INTO channel_shares (channel_id, peer_id, created_by) VALUES ($1, $2, $3) RETURNING id::text`,
		channelID, peerID, by).Scan(&id); err != nil {
		return nil, mapErr(err)
	}
	return s.GetChannelShare(ctx, id)
}

// GetChannelShare returns a share by id.
func (s *Store) GetChannelShare(ctx context.Context, id string) (*ChannelShare, error) {
	return scanShare(s.q.QueryRow(ctx, `SELECT `+shareColumns+` FROM `+shareFrom+` WHERE s.id = $1`, id))
}

// GetChannelShareFor returns the share of a channel with a peer.
func (s *Store) GetChannelShareFor(ctx context.Context, channelID, peerID string) (*ChannelShare, error) {
	return scanShare(s.q.QueryRow(ctx, `SELECT `+shareColumns+` FROM `+shareFrom+` WHERE s.channel_id = $1 AND s.peer_id = $2`,
		channelID, peerID))
}

// ListChannelShares returns all shares ordered by server and channel name.
func (s *Store) ListChannelShares(ctx context.Context) ([]ChannelShare, error) {
	return collectShares(s.q.Query(ctx, `SELECT `+shareColumns+` FROM `+shareFrom+` ORDER BY lower(p.name), lower(c.name)`))
}

// SharesOfPeer returns the channels shared with a peer.
func (s *Store) SharesOfPeer(ctx context.Context, peerID string) ([]ChannelShare, error) {
	return collectShares(s.q.Query(ctx, `SELECT `+shareColumns+` FROM `+shareFrom+` WHERE s.peer_id = $1 ORDER BY lower(c.name)`, peerID))
}

// SubscribedShares returns the shares of a channel whose servers have
// accepted it (all channels when channelID is empty).
func (s *Store) SubscribedShares(ctx context.Context, channelID string) ([]ChannelShare, error) {
	return collectShares(s.q.Query(ctx, `SELECT `+shareColumns+` FROM `+shareFrom+`
		WHERE s.subscribed_at IS NOT NULL AND ($1 = '' OR s.channel_id::text = $1) AND p.status = 'active'
		ORDER BY s.id`, channelID))
}

// DeleteChannelShare removes a share and returns it.
func (s *Store) DeleteChannelShare(ctx context.Context, id string) (*ChannelShare, error) {
	sh, err := s.GetChannelShare(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.execOne(ctx, `DELETE FROM channel_shares WHERE id = $1`, id); err != nil {
		return nil, err
	}
	return sh, nil
}

// SubscribeChannelShare marks a share as accepted by the other server,
// which has received everything up to seq.
func (s *Store) SubscribeChannelShare(ctx context.Context, id string, seq int64) error {
	return s.execOne(ctx, `
		UPDATE channel_shares SET subscribed_at = now(), delivered_seq = $2, last_error = NULL, last_delivered_at = now()
		WHERE id = $1`, id, seq)
}

// UnsubscribeChannelShare marks a share as no longer accepted.
func (s *Store) UnsubscribeChannelShare(ctx context.Context, id string) (bool, error) {
	n, err := s.exec(ctx, `UPDATE channel_shares SET subscribed_at = NULL, last_error = NULL WHERE id = $1 AND subscribed_at IS NOT NULL`, id)
	return n > 0, err
}

// SetChannelShareDelivered records a successful delivery up to seq.
func (s *Store) SetChannelShareDelivered(ctx context.Context, id string, seq int64) error {
	_, err := s.exec(ctx, `
		UPDATE channel_shares SET delivered_seq = greatest(delivered_seq, $2), last_delivered_at = now(), last_error = NULL
		WHERE id = $1`, id, seq)
	return err
}

// SetChannelShareError records a failed delivery.
func (s *Store) SetChannelShareError(ctx context.Context, id, code string) error {
	_, err := s.exec(ctx, `UPDATE channel_shares SET last_error = $2 WHERE id = $1`, id, code)
	return err
}

// ChannelMaxShareSeq returns the highest change number of a channel.
func (s *Store) ChannelMaxShareSeq(ctx context.Context, channelID string) (int64, error) {
	var seq int64
	err := s.q.QueryRow(ctx, `SELECT coalesce(max(share_seq), 0) FROM messages WHERE channel_id = $1`, channelID).Scan(&seq)
	return seq, mapErr(err)
}

// SharedMessage is a message with its change number.
type SharedMessage struct {
	*Message
	Seq int64
}

// SharedMessagesAfter returns the messages of a channel changed after seq
// (deleted ones included), in change order.
func (s *Store) SharedMessagesAfter(ctx context.Context, channelID string, after int64, limit int) ([]SharedMessage, error) {
	rows, err := s.q.Query(ctx, `SELECT `+messageColumns+`, m.share_seq FROM messages m
		WHERE m.channel_id = $1 AND m.share_seq > $2 ORDER BY m.share_seq LIMIT $3`, channelID, after, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []SharedMessage
	var msgs []*Message
	for rows.Next() {
		m := &Message{}
		var seq int64
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.DMID, &m.AuthorID, &m.Kind, &m.Content, &m.ReplyToID,
			&m.MentionsEveryone, &m.CreatedAt, &m.EditedAt, &m.DeletedAt, &m.PinnedAt, &m.PinnedBy, &m.WebhookID, &m.AuthorName,
			&m.AppID, &m.AppData, &m.MentionRoles, &seq); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, SharedMessage{Message: m, Seq: seq})
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	rows.Close()
	return out, s.loadMessageExtras(ctx, msgs)
}

// FileSharedWith reports whether a peer may download a file: an attachment
// of a visible message in a channel the peer has accepted, or the avatar of
// a user.
func (s *Store) FileSharedWith(ctx context.Context, fileID, peerID string) (bool, error) {
	var ok bool
	err := s.q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM message_attachments ma
			JOIN messages m ON m.id = ma.message_id AND m.deleted_at IS NULL
			JOIN channel_shares s ON s.channel_id = m.channel_id AND s.peer_id = $2 AND s.subscribed_at IS NOT NULL
			WHERE ma.file_id = $1
		) OR EXISTS (SELECT 1 FROM users WHERE avatar_file_id = $1)`, fileID, peerID).Scan(&ok)
	return ok, mapErr(err)
}

// ---------------------------------------------------------------------------
// Subscriber side: channels offered by other servers
// ---------------------------------------------------------------------------

// ChannelLink is a row of channel_links.
type ChannelLink struct {
	ID              string
	ServerID        string
	ServerName      string
	RemoteChannelID string
	RemoteName      string
	RemoteTopic     *string
	Offered         bool
	ChannelID       *string
	AcceptedBy      *string
	AcceptedAt      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

const linkColumns = `l.id::text, l.server_id::text, l.server_name, l.remote_channel_id::text, l.remote_name, l.remote_topic,
	l.offered, l.channel_id::text, l.accepted_by::text, l.accepted_at, l.created_at, l.updated_at`

func scanLink(row pgx.Row) (*ChannelLink, error) {
	l := &ChannelLink{}
	err := row.Scan(&l.ID, &l.ServerID, &l.ServerName, &l.RemoteChannelID, &l.RemoteName, &l.RemoteTopic,
		&l.Offered, &l.ChannelID, &l.AcceptedBy, &l.AcceptedAt, &l.CreatedAt, &l.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return l, nil
}

func collectLinks(rows pgx.Rows, err error) ([]ChannelLink, error) {
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []ChannelLink{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, mapErr(rows.Err())
}

// ChannelOffer is a channel a host offers to this server.
type ChannelOffer struct {
	RemoteChannelID string
	Name            string
	Topic           *string
}

// SyncChannelOffers stores the complete list of channels a host offers:
// new offers are added, names are updated, and links that are no longer
// offered are withdrawn (removed when nothing was accepted). It reports
// whether any accepted channel changed its state.
func (s *Store) SyncChannelOffers(ctx context.Context, serverID, serverName string, offers []ChannelOffer) (changed bool, err error) {
	err = s.InTx(ctx, func(tx *Store) error {
		keep := make([]string, 0, len(offers))
		for _, o := range offers {
			keep = append(keep, o.RemoteChannelID)
			var accepted, wasOffered bool
			err := tx.q.QueryRow(ctx, `
				WITH old AS (SELECT offered FROM channel_links WHERE server_id = $1 AND remote_channel_id = $3)
				INSERT INTO channel_links AS l (server_id, server_name, remote_channel_id, remote_name, remote_topic)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (server_id, remote_channel_id) DO UPDATE SET server_name = EXCLUDED.server_name,
					remote_name = EXCLUDED.remote_name, remote_topic = EXCLUDED.remote_topic, offered = true
				RETURNING l.channel_id IS NOT NULL, coalesce((SELECT offered FROM old), false)`,
				serverID, serverName, o.RemoteChannelID, o.Name, o.Topic).Scan(&accepted, &wasOffered)
			if err != nil {
				return mapErr(err)
			}
			if accepted && !wasOffered {
				changed = true
			}
		}
		if _, err := tx.exec(ctx, `DELETE FROM channel_links WHERE server_id = $1 AND channel_id IS NULL AND NOT (remote_channel_id::text = ANY($2))`,
			serverID, keep); err != nil {
			return err
		}
		n, err := tx.exec(ctx, `UPDATE channel_links SET offered = false
			WHERE server_id = $1 AND offered AND NOT (remote_channel_id::text = ANY($2))`, serverID, keep)
		if err != nil {
			return err
		}
		if n > 0 {
			changed = true
		}
		_, err = tx.exec(ctx, `UPDATE channel_links SET server_name = $2 WHERE server_id = $1 AND server_name <> $2`, serverID, serverName)
		return err
	})
	return changed, err
}

// WithdrawChannelOffers marks all channels of a host as no longer offered
// (the connection was removed). It reports whether an accepted channel
// was affected.
func (s *Store) WithdrawChannelOffers(ctx context.Context, serverID string) (bool, error) {
	var n int64
	err := s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `DELETE FROM channel_links WHERE server_id = $1 AND channel_id IS NULL`, serverID); err != nil {
			return err
		}
		var err error
		n, err = tx.exec(ctx, `UPDATE channel_links SET offered = false WHERE server_id = $1 AND offered`, serverID)
		return err
	})
	return n > 0, err
}

// ListChannelLinks returns all offered and accepted channels.
func (s *Store) ListChannelLinks(ctx context.Context) ([]ChannelLink, error) {
	return collectLinks(s.q.Query(ctx, `SELECT `+linkColumns+` FROM channel_links l ORDER BY lower(l.server_name), lower(l.remote_name)`))
}

// GetChannelLink returns a link by id.
func (s *Store) GetChannelLink(ctx context.Context, id string) (*ChannelLink, error) {
	return scanLink(s.q.QueryRow(ctx, `SELECT `+linkColumns+` FROM channel_links l WHERE l.id = $1`, id))
}

// GetChannelLinkByRemote returns the link of a host's channel.
func (s *Store) GetChannelLinkByRemote(ctx context.Context, serverID, remoteChannelID string) (*ChannelLink, error) {
	return scanLink(s.q.QueryRow(ctx, `SELECT `+linkColumns+` FROM channel_links l WHERE l.server_id = $1 AND l.remote_channel_id = $2`,
		serverID, remoteChannelID))
}

// GetChannelLinkByChannel returns the link of a local copy.
func (s *Store) GetChannelLinkByChannel(ctx context.Context, channelID string) (*ChannelLink, error) {
	return scanLink(s.q.QueryRow(ctx, `SELECT `+linkColumns+` FROM channel_links l WHERE l.channel_id = $1`, channelID))
}

// AcceptedRemoteChannels returns the host channel ids of a server that
// have a local copy here.
func (s *Store) AcceptedRemoteChannels(ctx context.Context, serverID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT remote_channel_id::text FROM channel_links WHERE server_id = $1 AND channel_id IS NOT NULL ORDER BY 1`, serverID)
	if err != nil {
		return nil, mapErr(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if ids == nil {
		ids = []string{}
	}
	return ids, mapErr(err)
}

// AcceptChannelLink connects an offer with its new local channel.
func (s *Store) AcceptChannelLink(ctx context.Context, id, channelID string, by *string) error {
	return s.execOne(ctx, `UPDATE channel_links SET channel_id = $2, accepted_by = $3, accepted_at = now()
		WHERE id = $1 AND channel_id IS NULL AND offered`, id, channelID, by)
}

// ReleaseChannelLink detaches the local channel from a link; links that are
// no longer offered are removed.
func (s *Store) ReleaseChannelLink(ctx context.Context, id string) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `DELETE FROM channel_links WHERE id = $1 AND NOT offered`, id); err != nil {
			return err
		}
		_, err := tx.exec(ctx, `UPDATE channel_links SET channel_id = NULL, accepted_by = NULL, accepted_at = NULL WHERE id = $1`, id)
		return err
	})
}

// ChannelFederation describes how a channel takes part in federation, for
// the channel cache.
type ChannelFederation struct {
	// HostServerID and HostName are set for local copies of another
	// server's channel.
	HostServerID *string
	HostName     *string
	// Available is false for local copies whose host stopped sharing them
	// or is not connected.
	Available bool
	// Servers that accepted a channel of this server (id and name).
	Servers []ServerRef
}

// ServerRef names another server.
type ServerRef struct {
	ServerID string `json:"server_id"`
	Name     string `json:"name"`
}

// ChannelFederations returns the federation state of all shared and linked
// channels by channel id.
func (s *Store) ChannelFederations(ctx context.Context) (map[string]*ChannelFederation, error) {
	out := map[string]*ChannelFederation{}
	rows, err := s.q.Query(ctx, `
		SELECT s.channel_id::text, p.server_id::text, p.name FROM channel_shares s
		JOIN federation_peers p ON p.id = s.peer_id
		WHERE s.subscribed_at IS NOT NULL AND p.status = 'active'
		ORDER BY lower(p.name)`)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var ch string
		var ref ServerRef
		if err := rows.Scan(&ch, &ref.ServerID, &ref.Name); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		f := out[ch]
		if f == nil {
			f = &ChannelFederation{Available: true}
			out[ch] = f
		}
		f.Servers = append(f.Servers, ref)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	rows, err = s.q.Query(ctx, `
		SELECT l.channel_id::text, l.server_id::text, coalesce(p.name, l.server_name), l.offered AND coalesce(p.status = 'active', false)
		FROM channel_links l LEFT JOIN federation_peers p ON p.server_id = l.server_id
		WHERE l.channel_id IS NOT NULL`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ch, sid, name string
		var avail bool
		if err := rows.Scan(&ch, &sid, &name, &avail); err != nil {
			return nil, mapErr(err)
		}
		out[ch] = &ChannelFederation{HostServerID: &sid, HostName: &name, Available: avail}
	}
	return out, mapErr(rows.Err())
}

// ---------------------------------------------------------------------------
// Users of other servers
// ---------------------------------------------------------------------------

// UpdateRemoteProfile updates the name of an account with the status
// remote. It reports whether something changed.
func (s *Store) UpdateRemoteProfile(ctx context.Context, id string, displayName *string, isBot bool) (bool, error) {
	n, err := s.exec(ctx, `
		UPDATE users SET display_name = $2, is_bot = $3
		WHERE id = $1 AND account_status = 'remote' AND (display_name IS DISTINCT FROM $2 OR is_bot <> $3)`,
		id, displayName, isBot)
	return n > 0, err
}

// SetRemoteAvatar replaces the avatar copied from a user's server.
func (s *Store) SetRemoteAvatar(ctx context.Context, id string, fileID *string, sha256Hex *string) error {
	_, err := s.exec(ctx, `UPDATE users SET avatar_file_id = $2, remote_avatar_sha256 = $3 WHERE id = $1 AND account_status = 'remote'`,
		id, fileID, sha256Hex)
	return err
}

// RemoteAvatarSHA256 returns the hash of the copied avatar of a user.
func (s *Store) RemoteAvatarSHA256(ctx context.Context, id string) (*string, error) {
	var sum *string
	err := s.q.QueryRow(ctx, `SELECT remote_avatar_sha256 FROM users WHERE id = $1`, id).Scan(&sum)
	return sum, mapErr(err)
}

// ActivateRemoteUser turns an account known from shared channels into a
// regular account of a federated user (first sign-in) with a role.
func (s *Store) ActivateRemoteUser(ctx context.Context, id, status, roleID string) (*User, error) {
	err := s.InTx(ctx, func(tx *Store) error {
		if err := tx.execOne(ctx, `UPDATE users SET account_status = $2, remote_avatar_sha256 = NULL
			WHERE id = $1 AND account_status = 'remote'`, id, status); err != nil {
			return err
		}
		return tx.AddUserRole(ctx, id, roleID, nil)
	})
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

// RemoteUserIDs filters ids down to accounts with the status remote.
func (s *Store) RemoteUserIDs(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.q.Query(ctx, `SELECT id::text FROM users WHERE id = ANY($1::uuid[]) AND account_status = 'remote'`, ids)
	if err != nil {
		return nil, mapErr(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return out, mapErr(err)
}

// ---------------------------------------------------------------------------
// Files copied from other servers
// ---------------------------------------------------------------------------

// FederationFile returns the local copy of another server's file.
func (s *Store) FederationFile(ctx context.Context, serverID, remoteID string) (*File, error) {
	return scanFile(s.q.QueryRow(ctx, `SELECT `+fileColumns+` FROM federation_files ff JOIN files f ON f.id = ff.file_id
		WHERE ff.server_id = $1 AND ff.remote_id = $2 AND f.deleted_at IS NULL`, serverID, remoteID))
}

// PutFederationFile remembers the local copy of another server's file.
func (s *Store) PutFederationFile(ctx context.Context, serverID, remoteID, fileID string) error {
	_, err := s.exec(ctx, `
		INSERT INTO federation_files (server_id, remote_id, file_id) VALUES ($1, $2, $3)
		ON CONFLICT (server_id, remote_id) DO UPDATE SET file_id = EXCLUDED.file_id, created_at = now()`,
		serverID, remoteID, fileID)
	return err
}

// ---------------------------------------------------------------------------
// Local copies of messages
// ---------------------------------------------------------------------------

// MirroredMessage is the state of a host's message, with local ids.
type MirroredMessage struct {
	ID               string
	ChannelID        string
	AuthorID         *string
	AuthorName       *string
	Content          string
	ReplyToID        *string
	MentionsEveryone bool
	Mentions         []string
	// AttachmentIDs are local files (copies); used when the message is new.
	AttachmentIDs []string
	Reactions     []Reaction
	CreatedAt     time.Time
	EditedAt      *time.Time
	DeletedAt     *time.Time
	// CountMentions bumps the mention counters of new messages.
	CountMentions bool
}

// Mirror outcomes.
const (
	MirrorUnchanged = iota
	MirrorCreated
	MirrorUpdated
	MirrorDeleted
	MirrorReactions
)

// ErrForeignMessage is returned when a mirrored message id belongs to
// another conversation.
var ErrForeignMessage = errors.New("store: message belongs to another conversation")

// UpsertMirroredMessage applies the state of a host's message to the local
// copy. Local deletions stick; attachments only come with new messages.
func (s *Store) UpsertMirroredMessage(ctx context.Context, in MirroredMessage) (int, error) {
	outcome, err := s.upsertMirrored(ctx, in)
	if errors.Is(err, ErrConflict) && outcome == MirrorCreated {
		// Another delivery stored the message at the same time.
		outcome, err = s.upsertMirrored(ctx, in)
	}
	return outcome, err
}

func (s *Store) upsertMirrored(ctx context.Context, in MirroredMessage) (int, error) {
	outcome := MirrorUnchanged
	err := s.InTx(ctx, func(tx *Store) error {
		var channelID *string
		var content string
		var editedAt, deletedAt *time.Time
		var everyone bool
		err := tx.q.QueryRow(ctx, `SELECT channel_id::text, content, edited_at, deleted_at, mentions_everyone
			FROM messages WHERE id = $1 FOR UPDATE`, in.ID).Scan(&channelID, &content, &editedAt, &deletedAt, &everyone)
		if errors.Is(err, pgx.ErrNoRows) {
			if in.DeletedAt != nil {
				return nil
			}
			outcome = MirrorCreated
			return tx.insertMirrored(ctx, in)
		}
		if err != nil {
			return mapErr(err)
		}
		if channelID == nil || *channelID != in.ChannelID {
			return ErrForeignMessage
		}
		if deletedAt != nil {
			return nil
		}
		if in.DeletedAt != nil {
			if err := tx.execOne(ctx, `
				UPDATE messages SET content = '', deleted_at = $2, mentions_everyone = false, pinned_at = NULL, pinned_by = NULL
				WHERE id = $1`, in.ID, *in.DeletedAt); err != nil {
				return err
			}
			for _, q := range []string{
				`UPDATE files SET deleted_at = now() WHERE id IN (SELECT file_id FROM message_attachments WHERE message_id = $1) AND deleted_at IS NULL`,
				`DELETE FROM message_mentions WHERE message_id = $1`,
				`DELETE FROM message_attachments WHERE message_id = $1`,
				`DELETE FROM message_link_previews WHERE message_id = $1`,
			} {
				if _, err := tx.exec(ctx, q, in.ID); err != nil {
					return err
				}
			}
			outcome = MirrorDeleted
			return nil
		}
		if content != in.Content || everyone != in.MentionsEveryone || !sameTime(editedAt, in.EditedAt) {
			if _, err := tx.exec(ctx, `UPDATE messages SET content = $2, mentions_everyone = $3, edited_at = $4 WHERE id = $1`,
				in.ID, in.Content, in.MentionsEveryone, in.EditedAt); err != nil {
				return err
			}
			if _, err := tx.exec(ctx, `DELETE FROM message_mentions WHERE message_id = $1`, in.ID); err != nil {
				return err
			}
			for _, uid := range in.Mentions {
				if _, err := tx.exec(ctx, `INSERT INTO message_mentions (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, in.ID, uid); err != nil {
					return err
				}
			}
			if content != in.Content {
				if _, err := tx.exec(ctx, `DELETE FROM message_link_previews WHERE message_id = $1`, in.ID); err != nil {
					return err
				}
			}
			outcome = MirrorUpdated
		}
		changed, err := tx.replaceReactions(ctx, in.ID, in.Reactions)
		if err != nil {
			return err
		}
		if changed && outcome == MirrorUnchanged {
			outcome = MirrorReactions
		}
		return nil
	})
	return outcome, err
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func (s *Store) insertMirrored(ctx context.Context, in MirroredMessage) error {
	if in.ReplyToID != nil {
		var ok bool
		if err := s.q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE id = $1 AND channel_id = $2)`,
			*in.ReplyToID, in.ChannelID).Scan(&ok); err != nil {
			return mapErr(err)
		}
		if !ok {
			in.ReplyToID = nil
		}
	}
	if _, err := s.exec(ctx, `
		INSERT INTO messages (id, channel_id, author_id, kind, content, reply_to_id, mentions_everyone, author_name, created_at, edited_at)
		VALUES ($1, $2, $3, 'default', $4, $5, $6, $7, $8, $9)`,
		in.ID, in.ChannelID, in.AuthorID, in.Content, in.ReplyToID, in.MentionsEveryone, in.AuthorName, in.CreatedAt, in.EditedAt); err != nil {
		return err
	}
	target := Target{ChannelID: in.ChannelID}
	for _, uid := range in.Mentions {
		if _, err := s.exec(ctx, `INSERT INTO message_mentions (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, in.ID, uid); err != nil {
			return err
		}
		if in.CountMentions {
			if err := s.bumpMentions(ctx, uid, target); err != nil {
				return err
			}
		}
	}
	for i, fid := range in.AttachmentIDs {
		if _, err := s.exec(ctx, `UPDATE files SET expires_at = NULL WHERE id = $1`, fid); err != nil {
			return err
		}
		if _, err := s.exec(ctx, `INSERT INTO message_attachments (message_id, file_id, position) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			in.ID, fid, i); err != nil {
			return err
		}
	}
	_, err := s.replaceReactions(ctx, in.ID, in.Reactions)
	return err
}

// replaceReactions sets the reactions of a message (keeping their order)
// and reports whether they changed.
func (s *Store) replaceReactions(ctx context.Context, messageID string, want []Reaction) (bool, error) {
	cur := map[string]*Message{messageID: {ID: messageID}}
	if err := s.loadReactions(ctx, []string{messageID}, cur); err != nil {
		return false, err
	}
	if reactionsEqual(cur[messageID].Reactions, want) {
		return false, nil
	}
	if _, err := s.exec(ctx, `DELETE FROM message_reactions WHERE message_id = $1`, messageID); err != nil {
		return false, err
	}
	base := time.Now()
	n := 0
	for _, r := range want {
		for _, uid := range r.UserIDs {
			if _, err := s.exec(ctx, `INSERT INTO message_reactions (message_id, emoji, user_id, created_at) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, messageID, r.Emoji, uid, base.Add(time.Duration(n)*time.Microsecond)); err != nil {
				return false, err
			}
			n++
		}
	}
	return true, nil
}

func reactionsEqual(a, b []Reaction) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Emoji != b[i].Emoji || !slices.Equal(a[i].UserIDs, b[i].UserIDs) {
			return false
		}
	}
	return true
}
