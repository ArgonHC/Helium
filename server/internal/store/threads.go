package store

import (
	"context"
	"errors"
	"time"
)

// ErrPinLimit means a conversation already has the maximum number of pins.
var ErrPinLimit = errors.New("store: pin limit reached")

// loadReplyCounts fills ReplyCount for messages.
func (s *Store) loadReplyCounts(ctx context.Context, ids []string, byID map[string]*Message) error {
	rows, err := s.q.Query(ctx, `
		SELECT reply_to_id::text, count(*) FROM messages
		WHERE reply_to_id = ANY($1::uuid[]) AND deleted_at IS NULL
		GROUP BY reply_to_id`, ids)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return mapErr(err)
		}
		byID[id].ReplyCount = n
	}
	return mapErr(rows.Err())
}

// ListReplies returns the visible replies to a message, oldest first,
// starting after the given message id (empty for the first page).
func (s *Store) ListReplies(ctx context.Context, rootID, after string, limit int) ([]*Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.q.Query(ctx, `
		SELECT `+messageColumns+` FROM messages m
		WHERE m.reply_to_id = $1 AND m.deleted_at IS NULL AND ($2 = '' OR m.id > $2::uuid)
		ORDER BY m.id LIMIT $3`, rootID, after, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	msgs, err := collectMessages(rows)
	if err != nil {
		return nil, err
	}
	return msgs, s.loadMessageExtras(ctx, msgs)
}

// SetPinned pins (by != nil) or unpins a visible message. Pinning fails with
// ErrPinLimit when the conversation already has maxPins pinned messages.
func (s *Store) SetPinned(ctx context.Context, id string, by *string, maxPins int) error {
	if by == nil {
		return s.execOne(ctx, `UPDATE messages SET pinned_at = NULL, pinned_by = NULL WHERE id = $1 AND deleted_at IS NULL`, id)
	}
	n, err := s.exec(ctx, `
		UPDATE messages m SET pinned_at = now(), pinned_by = $2
		WHERE m.id = $1 AND m.deleted_at IS NULL AND m.pinned_at IS NULL
		  AND (SELECT count(*) FROM messages p
		       WHERE p.pinned_at IS NOT NULL
		         AND p.channel_id IS NOT DISTINCT FROM m.channel_id AND p.dm_id IS NOT DISTINCT FROM m.dm_id) < $3`,
		id, *by, maxPins)
	if err != nil || n > 0 {
		return err
	}
	var pinned bool
	if err := s.q.QueryRow(ctx, `SELECT pinned_at IS NOT NULL FROM messages WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&pinned); err != nil {
		return mapErr(err)
	}
	if pinned {
		return nil
	}
	return ErrPinLimit
}

// ListPins returns the pinned messages of a conversation, latest pin first.
func (s *Store) ListPins(ctx context.Context, t Target) ([]*Message, error) {
	ch, dm := t.args()
	rows, err := s.q.Query(ctx, `
		SELECT `+messageColumns+` FROM messages m
		WHERE m.channel_id IS NOT DISTINCT FROM $1::uuid AND m.dm_id IS NOT DISTINCT FROM $2::uuid
		  AND m.pinned_at IS NOT NULL AND m.deleted_at IS NULL
		ORDER BY m.pinned_at DESC LIMIT 100`, ch, dm)
	if err != nil {
		return nil, mapErr(err)
	}
	msgs, err := collectMessages(rows)
	if err != nil {
		return nil, err
	}
	return msgs, s.loadMessageExtras(ctx, msgs)
}

// MediaItem is one attachment of a conversation with its message.
type MediaItem struct {
	MessageID string
	AuthorID  *string
	CreatedAt time.Time
	File      File
}

// ListMedia returns the attachments of a conversation, newest message
// first, for up to limit messages. With mediaOnly only images and videos are
// returned. before is a message id.
func (s *Store) ListMedia(ctx context.Context, t Target, before string, mediaOnly bool, limit int) ([]MediaItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	ch, dm := t.args()
	rows, err := s.q.Query(ctx, `
		WITH page AS (
			SELECT m.id, m.author_id, m.created_at FROM messages m
			WHERE m.channel_id IS NOT DISTINCT FROM $1::uuid AND m.dm_id IS NOT DISTINCT FROM $2::uuid
			  AND m.deleted_at IS NULL AND ($3 = '' OR m.id < $3::uuid)
			  AND EXISTS (
				SELECT 1 FROM message_attachments ma JOIN files f ON f.id = ma.file_id AND f.deleted_at IS NULL
				WHERE ma.message_id = m.id AND (NOT $4 OR f.mime_type LIKE 'image/%' OR f.mime_type LIKE 'video/%'))
			ORDER BY m.id DESC LIMIT $5)
		SELECT m.id::text, m.author_id::text, m.created_at, `+fileColumns+`
		FROM page m
		JOIN message_attachments ma ON ma.message_id = m.id
		JOIN files f ON f.id = ma.file_id AND f.deleted_at IS NULL
		WHERE NOT $4 OR f.mime_type LIKE 'image/%' OR f.mime_type LIKE 'video/%'
		ORDER BY m.id DESC, ma.position`, ch, dm, before, mediaOnly, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []MediaItem
	for rows.Next() {
		var it MediaItem
		if err := rows.Scan(append([]any{&it.MessageID, &it.AuthorID, &it.CreatedAt}, it.File.scanTargets()...)...); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, it)
	}
	return out, mapErr(rows.Err())
}

// ReadReceiptsEnabled reports whether all given users share read receipts.
func (s *Store) ReadReceiptsEnabled(ctx context.Context, userIDs ...string) (bool, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = ANY($1::uuid[]) AND read_receipts`, userIDs).Scan(&n)
	return n == len(userIDs), mapErr(err)
}

// PeerReadStates returns, per DM of the user, the last message the other
// participant has read. DMs where either side turned read receipts off are
// left out.
func (s *Store) PeerReadStates(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := s.q.Query(ctx, `
		SELECT d.id::text, rs.last_read_message_id::text
		FROM dm_conversations d
		JOIN users me ON me.id = $1 AND me.read_receipts
		JOIN users peer ON peer.read_receipts
			AND peer.id = CASE WHEN d.user_low_id = $1 THEN d.user_high_id ELSE d.user_low_id END
		JOIN read_states rs ON rs.dm_id = d.id AND rs.user_id = peer.id AND rs.last_read_message_id IS NOT NULL
		WHERE d.user_low_id = $1 OR d.user_high_id = $1`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var dm, msg string
		if err := rows.Scan(&dm, &msg); err != nil {
			return nil, mapErr(err)
		}
		out[dm] = msg
	}
	return out, mapErr(rows.Err())
}
