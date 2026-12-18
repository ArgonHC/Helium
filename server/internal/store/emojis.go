package store

import (
	"context"
	"errors"
	"time"
)

// ErrEmojiLimit means the server already has the maximum number of emojis.
var ErrEmojiLimit = errors.New("store: emoji limit reached")

// CustomEmoji is a server emoji (an uploaded image with a name).
type CustomEmoji struct {
	ID        string
	Name      string
	FileID    string
	CreatedBy *string
	CreatedAt time.Time
}

const emojiColumns = `e.id::text, e.name, e.file_id::text, e.created_by::text, e.created_at`

func (e *CustomEmoji) scanTargets() []any {
	return []any{&e.ID, &e.Name, &e.FileID, &e.CreatedBy, &e.CreatedAt}
}

// ListEmojis returns all custom emojis by name.
func (s *Store) ListEmojis(ctx context.Context) ([]CustomEmoji, error) {
	rows, err := s.q.Query(ctx, `SELECT `+emojiColumns+` FROM custom_emojis e ORDER BY e.name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []CustomEmoji
	for rows.Next() {
		var e CustomEmoji
		if err := rows.Scan(e.scanTargets()...); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, e)
	}
	return out, mapErr(rows.Err())
}

// GetEmoji returns one custom emoji.
func (s *Store) GetEmoji(ctx context.Context, id string) (*CustomEmoji, error) {
	var e CustomEmoji
	if err := s.q.QueryRow(ctx, `SELECT `+emojiColumns+` FROM custom_emojis e WHERE e.id = $1`, id).Scan(e.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return &e, nil
}

// CreateEmoji adds an emoji unless the server already has max emojis.
// A taken name returns ErrConflict.
func (s *Store) CreateEmoji(ctx context.Context, name, fileID, by string, max int) (*CustomEmoji, error) {
	var e CustomEmoji
	err := s.q.QueryRow(ctx, `
		INSERT INTO custom_emojis AS e (name, file_id, created_by)
		SELECT $1, $2, $3 WHERE (SELECT count(*) FROM custom_emojis) < $4
		RETURNING `+emojiColumns, name, fileID, by, max).Scan(e.scanTargets()...)
	if errors.Is(mapErr(err), ErrNotFound) {
		return nil, ErrEmojiLimit
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return &e, nil
}

// RenameEmoji changes the name of an emoji (ErrConflict if it is taken).
func (s *Store) RenameEmoji(ctx context.Context, id, name string) (*CustomEmoji, error) {
	var e CustomEmoji
	if err := s.q.QueryRow(ctx, `UPDATE custom_emojis e SET name = $2 WHERE e.id = $1 RETURNING `+emojiColumns, id, name).Scan(e.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return &e, nil
}

// DeleteEmoji removes an emoji, its reactions and marks its image deleted.
func (s *Store) DeleteEmoji(ctx context.Context, id string) (*CustomEmoji, error) {
	var e CustomEmoji
	err := s.InTx(ctx, func(tx *Store) error {
		if err := tx.q.QueryRow(ctx, `DELETE FROM custom_emojis e WHERE e.id = $1 RETURNING `+emojiColumns, id).Scan(e.scanTargets()...); err != nil {
			return mapErr(err)
		}
		if _, err := tx.exec(ctx, `DELETE FROM message_reactions WHERE emoji = $1`, "c:"+id); err != nil {
			return err
		}
		return tx.MarkFileDeleted(ctx, e.FileID)
	})
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// EmojiExists reports whether a custom emoji exists.
func (s *Store) EmojiExists(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM custom_emojis WHERE id = $1)`, id).Scan(&ok)
	return ok, mapErr(err)
}
