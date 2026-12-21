package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Target identifies a conversation: a channel or a direct message.
type Target struct {
	ChannelID string
	DMID      string
}

func (t Target) args() (any, any) {
	var c, d any
	if t.ChannelID != "" {
		c = t.ChannelID
	}
	if t.DMID != "" {
		d = t.DMID
	}
	return c, d
}

// Message is a chat message.
type Message struct {
	ID               string
	ChannelID        *string
	DMID             *string
	AuthorID         *string
	Kind             string
	Content          string
	ReplyToID        *string
	MentionsEveryone bool
	CreatedAt        time.Time
	EditedAt         *time.Time
	DeletedAt        *time.Time
	PinnedAt         *time.Time
	PinnedBy         *string
	// WebhookID and AuthorName identify webhook messages (AuthorID is nil).
	WebhookID  *string
	AuthorName *string
	// AppID and AppData are set on messages an app created (dice rolls);
	// clients draw them from the data, Content is the plain text form.
	AppID   *string
	AppData json.RawMessage
	// ReplyCount is the number of visible messages that reply to this one.
	ReplyCount int
	Mentions   []string
	// MentionRoles are the roles the message mentions (the author was
	// allowed to); members are not listed.
	MentionRoles []string
	Attachments  []File
	LinkPreviews []LinkPreview
	Reactions    []Reaction
}

const messageColumns = `m.id::text, m.channel_id::text, m.dm_id::text, m.author_id::text, m.kind, m.content,
	m.reply_to_id::text, m.mentions_everyone, m.created_at, m.edited_at, m.deleted_at, m.pinned_at, m.pinned_by::text,
	m.webhook_id::text, m.author_name, m.app_id, m.app_data, m.mention_roles::text[]`

func scanMessage(row pgx.Row) (*Message, error) {
	m := &Message{}
	err := row.Scan(&m.ID, &m.ChannelID, &m.DMID, &m.AuthorID, &m.Kind, &m.Content, &m.ReplyToID,
		&m.MentionsEveryone, &m.CreatedAt, &m.EditedAt, &m.DeletedAt, &m.PinnedAt, &m.PinnedBy, &m.WebhookID, &m.AuthorName,
		&m.AppID, &m.AppData, &m.MentionRoles)
	if err != nil {
		return nil, mapErr(err)
	}
	return m, nil
}

// NewMessage holds the data of a message to insert.
type NewMessage struct {
	Target           Target
	AuthorID         *string
	Kind             string
	Content          string
	ReplyToID        *string
	MentionsEveryone bool
	Mentions         []string
	// MentionRoles are stored with the message; RoleMembers (members of
	// these roles, not stored) get their mention counters raised like
	// mentioned users, except the author.
	MentionRoles  []string
	RoleMembers   []string
	AttachmentIDs []string
	WebhookID     *string
	AuthorName    *string
	// AppID and AppData mark a message created by an app (both or neither).
	AppID   *string
	AppData json.RawMessage
	// ID and CreatedAt are set for copies of another server's message
	// (shared channels); empty means a new id and the current time.
	ID        string
	CreatedAt *time.Time
}

// ErrAttachmentUnavailable is returned when an attachment is not an unused
// upload of the author.
var ErrAttachmentUnavailable = errors.New("store: attachment unavailable")

// CreateMessage inserts a message with its mentions and attachments and
// updates mention counters.
func (s *Store) CreateMessage(ctx context.Context, n NewMessage) (*Message, error) {
	var out *Message
	err := s.InTx(ctx, func(tx *Store) error {
		if n.ReplyToID != nil {
			var ok bool
			ch, dm := n.Target.args()
			if err := tx.q.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM messages WHERE id = $1 AND channel_id IS NOT DISTINCT FROM $2::uuid
					AND dm_id IS NOT DISTINCT FROM $3::uuid)`, *n.ReplyToID, ch, dm).Scan(&ok); err != nil {
				return mapErr(err)
			}
			if !ok {
				n.ReplyToID = nil
			}
		}
		ch, dm := n.Target.args()
		var id any
		if n.ID != "" {
			id = n.ID
		}
		m, err := scanMessage(tx.q.QueryRow(ctx, `
			INSERT INTO messages AS m (id, channel_id, dm_id, author_id, kind, content, reply_to_id, mentions_everyone, webhook_id, author_name, created_at, app_id, app_data, mention_roles)
			VALUES (coalesce($10::uuid, uuidv7()), $1, $2, $3, $4, $5, $6, $7, $8, $9, coalesce($11::timestamptz, now()), $12, $13, $14::uuid[]) RETURNING `+messageColumns,
			ch, dm, n.AuthorID, n.Kind, n.Content, n.ReplyToID, n.MentionsEveryone, n.WebhookID, n.AuthorName, id, n.CreatedAt, n.AppID, appData(n.AppData),
			idArray(n.MentionRoles)))
		if err != nil {
			return err
		}
		for _, uid := range n.Mentions {
			if _, err := tx.exec(ctx, `INSERT INTO message_mentions (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, m.ID, uid); err != nil {
				return err
			}
			if err := tx.bumpMentions(ctx, uid, n.Target); err != nil {
				return err
			}
		}
		m.Mentions = n.Mentions
		var members []string
		for _, uid := range n.RoleMembers {
			author := n.AuthorID != nil && *n.AuthorID == uid
			if !author && !slices.Contains(n.Mentions, uid) && !slices.Contains(members, uid) {
				members = append(members, uid)
			}
		}
		if err := tx.bumpMentionsOf(ctx, members, n.Target); err != nil {
			return err
		}
		for i, fid := range n.AttachmentIDs {
			// Only unattached uploads of the author (expires_at is set until
			// the file is attached) can be used.
			if err := tx.execOne(ctx, `
				UPDATE files SET expires_at = NULL
				WHERE id = $1 AND uploader_id IS NOT DISTINCT FROM $2::uuid AND purpose = 'attachment'
				  AND deleted_at IS NULL AND expires_at IS NOT NULL`, fid, n.AuthorID); err != nil {
				if errors.Is(err, ErrNotFound) {
					return ErrAttachmentUnavailable
				}
				return err
			}
			if _, err := tx.exec(ctx, `INSERT INTO message_attachments (message_id, file_id, position) VALUES ($1, $2, $3)`,
				m.ID, fid, i); err != nil {
				return err
			}
		}
		if n.Target.DMID != "" {
			if _, err := tx.exec(ctx, `UPDATE dm_conversations SET last_message_at = $2 WHERE id = $1`, n.Target.DMID, m.CreatedAt); err != nil {
				return err
			}
		}
		out = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(n.AttachmentIDs) > 0 {
		if err := s.loadMessageExtras(ctx, []*Message{out}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// idArray passes a list of ids to PostgreSQL (an empty array, not NULL).
func idArray(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

// appData passes app data to PostgreSQL (NULL when empty).
func appData(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func (s *Store) bumpMentions(ctx context.Context, userID string, t Target) error {
	ch, dm := t.args()
	if t.ChannelID != "" {
		_, err := s.exec(ctx, `
			INSERT INTO read_states (user_id, channel_id, mention_count) VALUES ($1, $2, 1)
			ON CONFLICT (user_id, channel_id) WHERE channel_id IS NOT NULL
			DO UPDATE SET mention_count = read_states.mention_count + 1, updated_at = now()`, userID, ch)
		return err
	}
	_, err := s.exec(ctx, `
		INSERT INTO read_states (user_id, dm_id, mention_count) VALUES ($1, $2, 1)
		ON CONFLICT (user_id, dm_id) WHERE dm_id IS NOT NULL
		DO UPDATE SET mention_count = read_states.mention_count + 1, updated_at = now()`, userID, dm)
	return err
}

// bumpMentionsOf raises the mention counters of many users in a channel at
// once (members of mentioned roles).
func (s *Store) bumpMentionsOf(ctx context.Context, userIDs []string, t Target) error {
	if len(userIDs) == 0 || t.ChannelID == "" {
		return nil
	}
	_, err := s.exec(ctx, `
		INSERT INTO read_states (user_id, channel_id, mention_count) SELECT u, $2, 1 FROM unnest($1::uuid[]) AS u
		ON CONFLICT (user_id, channel_id) WHERE channel_id IS NOT NULL
		DO UPDATE SET mention_count = read_states.mention_count + 1, updated_at = now()`, userIDs, t.ChannelID)
	return err
}

// GetMessage returns a message with attachments and previews.
func (s *Store) GetMessage(ctx context.Context, id string) (*Message, error) {
	m, err := scanMessage(s.q.QueryRow(ctx, `SELECT `+messageColumns+` FROM messages m WHERE m.id = $1`, id))
	if err != nil {
		return nil, err
	}
	if err := s.loadMessageExtras(ctx, []*Message{m}); err != nil {
		return nil, err
	}
	return m, nil
}

// MessagePage selects a window of messages. Exactly one of Before, After
// and Around may be set; none returns the newest messages.
type MessagePage struct {
	Before string
	After  string
	Around string
	Limit  int
}

// ListMessages returns messages of a conversation, newest first (or oldest
// first for After).
func (s *Store) ListMessages(ctx context.Context, t Target, p MessagePage) ([]*Message, error) {
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 50
	}
	ch, dm := t.args()
	where := `m.channel_id IS NOT DISTINCT FROM $1::uuid AND m.dm_id IS NOT DISTINCT FROM $2::uuid AND m.deleted_at IS NULL`
	var rows pgx.Rows
	var err error
	switch {
	case p.Around != "":
		half := p.Limit / 2
		rows, err = s.q.Query(ctx, `
			(SELECT `+messageColumns+` FROM messages m WHERE `+where+` AND m.id <= $3 ORDER BY m.id DESC LIMIT $4)
			UNION ALL
			(SELECT `+messageColumns+` FROM messages m WHERE `+where+` AND m.id > $3 ORDER BY m.id ASC LIMIT $5)
			ORDER BY 1 DESC`, ch, dm, p.Around, p.Limit-half, half)
	case p.After != "":
		rows, err = s.q.Query(ctx, `SELECT `+messageColumns+` FROM messages m WHERE `+where+` AND m.id > $3
			ORDER BY m.id ASC LIMIT $4`, ch, dm, p.After, p.Limit)
	case p.Before != "":
		rows, err = s.q.Query(ctx, `SELECT `+messageColumns+` FROM messages m WHERE `+where+` AND m.id < $3
			ORDER BY m.id DESC LIMIT $4`, ch, dm, p.Before, p.Limit)
	default:
		rows, err = s.q.Query(ctx, `SELECT `+messageColumns+` FROM messages m WHERE `+where+`
			ORDER BY m.id DESC LIMIT $3`, ch, dm, p.Limit)
	}
	if err != nil {
		return nil, mapErr(err)
	}
	msgs, err := collectMessages(rows)
	if err != nil {
		return nil, err
	}
	return msgs, s.loadMessageExtras(ctx, msgs)
}

func collectMessages(rows pgx.Rows) ([]*Message, error) {
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, mapErr(rows.Err())
}

// loadMessageExtras loads mentions, attachments, link previews and reactions.
func (s *Store) loadMessageExtras(ctx context.Context, msgs []*Message) error {
	if len(msgs) == 0 {
		return nil
	}
	ids := make([]string, len(msgs))
	byID := make(map[string]*Message, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
		byID[m.ID] = m
		m.Mentions, m.Attachments, m.LinkPreviews, m.Reactions, m.ReplyCount = nil, nil, nil, nil, 0
	}
	if err := s.loadReplyCounts(ctx, ids, byID); err != nil {
		return err
	}
	if err := s.loadReactions(ctx, ids, byID); err != nil {
		return err
	}
	rows, err := s.q.Query(ctx, `SELECT message_id::text, user_id::text FROM message_mentions WHERE message_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return mapErr(err)
	}
	for rows.Next() {
		var mid, uid string
		if err := rows.Scan(&mid, &uid); err != nil {
			rows.Close()
			return mapErr(err)
		}
		byID[mid].Mentions = append(byID[mid].Mentions, uid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return mapErr(err)
	}

	rows, err = s.q.Query(ctx, `
		SELECT ma.message_id::text, `+fileColumns+` FROM message_attachments ma
		JOIN files f ON f.id = ma.file_id
		WHERE ma.message_id = ANY($1::uuid[]) AND f.deleted_at IS NULL
		ORDER BY ma.message_id, ma.position`, ids)
	if err != nil {
		return mapErr(err)
	}
	for rows.Next() {
		var mid string
		f := File{}
		if err := rows.Scan(append([]any{&mid}, f.scanTargets()...)...); err != nil {
			rows.Close()
			return mapErr(err)
		}
		byID[mid].Attachments = append(byID[mid].Attachments, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return mapErr(err)
	}

	rows, err = s.q.Query(ctx, `
		SELECT mlp.message_id::text, `+linkPreviewColumns+` FROM message_link_previews mlp
		JOIN link_previews lp ON lp.url_hash = mlp.url_hash
		WHERE mlp.message_id = ANY($1::uuid[]) AND lp.status = 'ok'
		ORDER BY mlp.message_id, mlp.position`, ids)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var mid string
		lp := LinkPreview{}
		if err := rows.Scan(append([]any{&mid}, lp.scanTargets()...)...); err != nil {
			return mapErr(err)
		}
		byID[mid].LinkPreviews = append(byID[mid].LinkPreviews, lp)
	}
	return mapErr(rows.Err())
}

// EditMessage replaces the content and mentions of a message. Edits do not
// raise mention counters.
func (s *Store) EditMessage(ctx context.Context, id, content string, mentionsEveryone bool, mentions, mentionRoles []string) (*Message, error) {
	err := s.InTx(ctx, func(tx *Store) error {
		if err := tx.execOne(ctx, `
			UPDATE messages SET content = $2, mentions_everyone = $3, mention_roles = $4::uuid[], edited_at = now()
			WHERE id = $1 AND deleted_at IS NULL`, id, content, mentionsEveryone, idArray(mentionRoles)); err != nil {
			return err
		}
		if _, err := tx.exec(ctx, `DELETE FROM message_mentions WHERE message_id = $1`, id); err != nil {
			return err
		}
		for _, uid := range mentions {
			if _, err := tx.exec(ctx, `INSERT INTO message_mentions (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, uid); err != nil {
				return err
			}
		}
		_, err := tx.exec(ctx, `DELETE FROM message_link_previews WHERE message_id = $1`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetMessage(ctx, id)
}

// DeleteMessage soft-deletes a message, clears its content and marks its
// attachments for removal. It returns the ids of the removed files.
func (s *Store) DeleteMessage(ctx context.Context, id string, by *string) ([]string, error) {
	var files []string
	err := s.InTx(ctx, func(tx *Store) error {
		if err := tx.execOne(ctx, `
			UPDATE messages SET content = '', deleted_at = now(), deleted_by = $2, mentions_everyone = false,
				mention_roles = '{}', pinned_at = NULL, pinned_by = NULL
			WHERE id = $1 AND deleted_at IS NULL`, id, by); err != nil {
			return err
		}
		rows, err := tx.q.Query(ctx, `
			UPDATE files SET deleted_at = now()
			WHERE id IN (SELECT file_id FROM message_attachments WHERE message_id = $1) AND deleted_at IS NULL
			RETURNING id::text`, id)
		if err != nil {
			return mapErr(err)
		}
		files, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return mapErr(err)
		}
		for _, q := range []string{
			`DELETE FROM message_mentions WHERE message_id = $1`,
			`DELETE FROM message_attachments WHERE message_id = $1`,
			`DELETE FROM message_link_previews WHERE message_id = $1`,
		} {
			if _, err := tx.exec(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}

// LastMessageAt returns the creation time of the author's last message in
// a channel (for slow mode).
func (s *Store) LastMessageAt(ctx context.Context, channelID, authorID string) (*time.Time, error) {
	var t *time.Time
	err := s.q.QueryRow(ctx, `
		SELECT max(created_at) FROM messages WHERE channel_id = $1 AND author_id = $2 AND deleted_at IS NULL`,
		channelID, authorID).Scan(&t)
	return t, mapErr(err)
}

// SearchMessages runs a full-text search over the given conversations.
func (s *Store) SearchMessages(ctx context.Context, channelIDs, dmIDs []string, query, authorID, before string, limit int) ([]*Message, error) {
	if limit <= 0 || limit > 50 {
		limit = 25
	}
	if channelIDs == nil {
		channelIDs = []string{}
	}
	if dmIDs == nil {
		dmIDs = []string{}
	}
	rows, err := s.q.Query(ctx, `
		SELECT `+messageColumns+` FROM messages m
		WHERE (m.channel_id = ANY($1::uuid[]) OR m.dm_id = ANY($2::uuid[]))
		  AND m.deleted_at IS NULL
		  AND ($3 = '' OR m.search_vector @@ plainto_tsquery('simple', $3))
		  AND ($4 = '' OR m.author_id::text = $4)
		  AND ($5 = '' OR m.id < $5::uuid)
		ORDER BY m.id DESC LIMIT $6`, channelIDs, dmIDs, query, authorID, before, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	msgs, err := collectMessages(rows)
	if err != nil {
		return nil, err
	}
	return msgs, s.loadMessageExtras(ctx, msgs)
}

// PurgeExpiredMessages hard-deletes messages older than the retention
// period: per channel if set, else the global value (0 = keep forever).
func (s *Store) PurgeExpiredMessages(ctx context.Context, globalDays int) (int64, error) {
	return s.exec(ctx, `
		DELETE FROM messages m USING (
			SELECT m2.id FROM messages m2
			LEFT JOIN channels c ON c.id = m2.channel_id
			WHERE COALESCE(c.retention_days, NULLIF($1, 0)) IS NOT NULL
			  AND m2.created_at < now() - make_interval(days => COALESCE(c.retention_days, $1))
			LIMIT 5000
		) old WHERE m.id = old.id`, globalDays)
}

// ---------------------------------------------------------------------------
// Read states
// ---------------------------------------------------------------------------

// ReadState is the unread information of one conversation.
type ReadState struct {
	ChannelID         *string `json:"channel_id,omitempty"`
	DMID              *string `json:"dm_id,omitempty"`
	LastReadMessageID *string `json:"last_read_message_id"`
	MentionCount      int     `json:"mention_count"`
	UnreadCount       int     `json:"unread_count"`
	LastMessageID     *string `json:"last_message_id"`
}

// MarkRead stores the last read message and resets the mention counter.
func (s *Store) MarkRead(ctx context.Context, userID string, t Target, messageID string) error {
	if t.ChannelID != "" {
		_, err := s.exec(ctx, `
			INSERT INTO read_states (user_id, channel_id, last_read_message_id, mention_count) VALUES ($1, $2, $3, 0)
			ON CONFLICT (user_id, channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET
				last_read_message_id = GREATEST(read_states.last_read_message_id, EXCLUDED.last_read_message_id),
				mention_count = 0, updated_at = now()`, userID, t.ChannelID, messageID)
		return err
	}
	_, err := s.exec(ctx, `
		INSERT INTO read_states (user_id, dm_id, last_read_message_id, mention_count) VALUES ($1, $2, $3, 0)
		ON CONFLICT (user_id, dm_id) WHERE dm_id IS NOT NULL DO UPDATE SET
			last_read_message_id = GREATEST(read_states.last_read_message_id, EXCLUDED.last_read_message_id),
			mention_count = 0, updated_at = now()`, userID, t.DMID, messageID)
	return err
}

// ReadStates returns unread counts (capped at 100) for the given channels
// and all DMs of the user.
func (s *Store) ReadStates(ctx context.Context, userID string, channelIDs []string) ([]ReadState, error) {
	if channelIDs == nil {
		channelIDs = []string{}
	}
	rows, err := s.q.Query(ctx, `
		WITH targets AS (
			SELECT c.id AS channel_id, NULL::uuid AS dm_id FROM channels c WHERE c.id = ANY($2::uuid[]) AND c.kind <> 'category'
			UNION ALL
			SELECT NULL::uuid, d.id FROM dm_conversations d WHERE d.user_low_id = $1 OR d.user_high_id = $1
		)
		SELECT t.channel_id::text, t.dm_id::text, rs.last_read_message_id::text, COALESCE(rs.mention_count, 0),
			(SELECT count(*) FROM (
				SELECT 1 FROM messages m
				WHERE m.channel_id IS NOT DISTINCT FROM t.channel_id AND m.dm_id IS NOT DISTINCT FROM t.dm_id
				  AND m.deleted_at IS NULL AND m.author_id IS DISTINCT FROM $1
				  AND (rs.last_read_message_id IS NULL OR m.id > rs.last_read_message_id)
				LIMIT 100) x),
			(SELECT m.id::text FROM messages m
			 WHERE m.channel_id IS NOT DISTINCT FROM t.channel_id AND m.dm_id IS NOT DISTINCT FROM t.dm_id
			 ORDER BY m.id DESC LIMIT 1)
		FROM targets t
		LEFT JOIN read_states rs ON rs.user_id = $1
			AND rs.channel_id IS NOT DISTINCT FROM t.channel_id AND rs.dm_id IS NOT DISTINCT FROM t.dm_id`,
		userID, channelIDs)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []ReadState
	for rows.Next() {
		var r ReadState
		if err := rows.Scan(&r.ChannelID, &r.DMID, &r.LastReadMessageID, &r.MentionCount, &r.UnreadCount, &r.LastMessageID); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, r)
	}
	return out, mapErr(rows.Err())
}

// ---------------------------------------------------------------------------
// Direct messages
// ---------------------------------------------------------------------------

// DM is a direct message conversation between two users.
type DM struct {
	ID            string
	UserLowID     string
	UserHighID    string
	CreatedAt     time.Time
	LastMessageAt *time.Time
}

// Other returns the other participant.
func (d *DM) Other(userID string) string {
	if d.UserLowID == userID {
		return d.UserHighID
	}
	return d.UserLowID
}

// Has reports whether a user participates.
func (d *DM) Has(userID string) bool { return d.UserLowID == userID || d.UserHighID == userID }

const dmColumns = `d.id::text, d.user_low_id::text, d.user_high_id::text, d.created_at, d.last_message_at`

func scanDM(row pgx.Row) (*DM, error) {
	d := &DM{}
	if err := row.Scan(&d.ID, &d.UserLowID, &d.UserHighID, &d.CreatedAt, &d.LastMessageAt); err != nil {
		return nil, mapErr(err)
	}
	return d, nil
}

// GetOrCreateDM returns the conversation between two users and whether it
// was created by this call.
func (s *Store) GetOrCreateDM(ctx context.Context, a, b string) (*DM, bool, error) {
	low, high := a, b
	if high < low {
		low, high = high, low
	}
	n, err := s.exec(ctx, `INSERT INTO dm_conversations (user_low_id, user_high_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, low, high)
	if err != nil {
		return nil, false, err
	}
	d, err := scanDM(s.q.QueryRow(ctx, `SELECT `+dmColumns+` FROM dm_conversations d WHERE d.user_low_id = $1 AND d.user_high_id = $2`, low, high))
	return d, n == 1, err
}

// GetDM returns a conversation.
func (s *Store) GetDM(ctx context.Context, id string) (*DM, error) {
	return scanDM(s.q.QueryRow(ctx, `SELECT `+dmColumns+` FROM dm_conversations d WHERE d.id = $1`, id))
}

// ListDMs returns the conversations of a user, most recent first.
func (s *Store) ListDMs(ctx context.Context, userID string) ([]DM, error) {
	rows, err := s.q.Query(ctx, `
		SELECT `+dmColumns+` FROM dm_conversations d WHERE d.user_low_id = $1 OR d.user_high_id = $1
		ORDER BY COALESCE(d.last_message_at, d.created_at) DESC LIMIT 500`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []DM
	for rows.Next() {
		d, err := scanDM(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, mapErr(rows.Err())
}

// DMIDs returns the ids of all conversations of a user.
func (s *Store) DMIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT id::text FROM dm_conversations WHERE user_low_id = $1 OR user_high_id = $1`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return ids, mapErr(err)
}

// ---------------------------------------------------------------------------
// Calls
// ---------------------------------------------------------------------------

// CreateCall records a ringing call.
func (s *Store) CreateCall(ctx context.Context, dmID, callerID, calleeID string, video bool) (string, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO calls (dm_id, caller_id, callee_id, with_video) VALUES ($1, $2, $3, $4) RETURNING id::text`,
		dmID, callerID, calleeID, video).Scan(&id)
	return id, mapErr(err)
}

// AnswerCall marks a call as active.
func (s *Store) AnswerCall(ctx context.Context, id string) error {
	return s.execOne(ctx, `UPDATE calls SET status = 'active', answered_at = now() WHERE id = $1 AND status = 'ringing'`, id)
}

// EndCall stores the final state of a call.
func (s *Store) EndCall(ctx context.Context, id, status, reason string, transport *string) error {
	return s.execOne(ctx, `
		UPDATE calls SET status = $2, end_reason = $3, transport = COALESCE($4, transport), ended_at = now()
		WHERE id = $1 AND ended_at IS NULL`, id, status, reason, transport)
}

// FailDanglingCalls ends calls left open by a restart.
func (s *Store) FailDanglingCalls(ctx context.Context) error {
	_, err := s.exec(ctx, `
		UPDATE calls SET status = CASE WHEN status = 'ringing' THEN 'missed' ELSE 'ended' END,
			end_reason = 'server_restart', ended_at = now()
		WHERE ended_at IS NULL`)
	return err
}
