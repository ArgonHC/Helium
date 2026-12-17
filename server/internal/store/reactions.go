package store

import (
	"context"
	"errors"
)

// Reaction groups the users that reacted to a message with one emoji, in
// the order in which they reacted.
type Reaction struct {
	Emoji   string
	UserIDs []string
}

// ErrReactionLimit means a message already carries the maximum number of
// different emojis.
var ErrReactionLimit = errors.New("store: reaction limit reached")

// AddReaction stores the reaction of a user. A new emoji is only accepted
// while the message has fewer than maxEmojis different emojis; reacting
// with an emoji that is already there always works. added is false if the
// user had already reacted with this emoji.
func (s *Store) AddReaction(ctx context.Context, messageID, userID, emoji string, maxEmojis int) (added bool, err error) {
	var existed bool
	err = s.q.QueryRow(ctx, `
		WITH ins AS (
			INSERT INTO message_reactions (message_id, emoji, user_id)
			SELECT $1::uuid, $2::text, $3::uuid
			WHERE EXISTS (SELECT 1 FROM message_reactions WHERE message_id = $1 AND emoji = $2)
				OR (SELECT count(DISTINCT emoji) FROM message_reactions WHERE message_id = $1) < $4::int
			ON CONFLICT DO NOTHING
			RETURNING 1
		)
		SELECT EXISTS (SELECT 1 FROM ins),
			EXISTS (SELECT 1 FROM message_reactions WHERE message_id = $1 AND emoji = $2 AND user_id = $3)`,
		messageID, emoji, userID, maxEmojis).Scan(&added, &existed)
	if err != nil {
		return false, mapErr(err)
	}
	if !added && !existed {
		return false, ErrReactionLimit
	}
	return added, nil
}

// RemoveReaction deletes the reaction of a user. removed is false if there
// was none.
func (s *Store) RemoveReaction(ctx context.Context, messageID, userID, emoji string) (removed bool, err error) {
	n, err := s.exec(ctx, `DELETE FROM message_reactions WHERE message_id = $1 AND emoji = $2 AND user_id = $3`,
		messageID, emoji, userID)
	return n > 0, err
}

// loadReactions fills the reactions of messages, ordered by the time each
// emoji was first used.
func (s *Store) loadReactions(ctx context.Context, ids []string, byID map[string]*Message) error {
	rows, err := s.q.Query(ctx, `
		SELECT message_id::text, emoji, array_agg(user_id::text ORDER BY created_at, user_id)
		FROM message_reactions WHERE message_id = ANY($1::uuid[])
		GROUP BY message_id, emoji
		ORDER BY message_id, min(created_at), emoji`, ids)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var mid string
		var r Reaction
		if err := rows.Scan(&mid, &r.Emoji, &r.UserIDs); err != nil {
			return mapErr(err)
		}
		byID[mid].Reactions = append(byID[mid].Reactions, r)
	}
	return mapErr(rows.Err())
}
