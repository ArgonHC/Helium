package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Soundboard app
// ---------------------------------------------------------------------------

// ErrSoundLimit is returned when the server already has the maximum number
// of sounds.
var ErrSoundLimit = errors.New("store: sound limit reached")

// Sound is a soundboard sound.
type Sound struct {
	ID         string
	Name       string
	Emoji      *string
	Volume     int
	FileID     string
	DurationMS int
	CreatedBy  *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

const soundColumns = `s.id::text, s.name, s.emoji, s.volume, s.file_id::text, s.duration_ms, s.created_by::text, s.created_at, s.updated_at`

func scanSound(row pgx.Row) (*Sound, error) {
	var s Sound
	if err := row.Scan(&s.ID, &s.Name, &s.Emoji, &s.Volume, &s.FileID, &s.DurationMS, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

// ListSounds returns all sounds sorted by name.
func (s *Store) ListSounds(ctx context.Context) ([]Sound, error) {
	rows, err := s.q.Query(ctx, `SELECT `+soundColumns+` FROM soundboard_sounds s ORDER BY lower(s.name), s.id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []Sound{}
	for rows.Next() {
		snd, err := scanSound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *snd)
	}
	return out, mapErr(rows.Err())
}

// GetSound returns a sound.
func (s *Store) GetSound(ctx context.Context, id string) (*Sound, error) {
	return scanSound(s.q.QueryRow(ctx, `SELECT `+soundColumns+` FROM soundboard_sounds s WHERE s.id = $1`, id))
}

// CreateSound adds a sound unless the server already has max sounds
// (ErrSoundLimit) or the name is taken (ErrConflict).
func (s *Store) CreateSound(ctx context.Context, snd Sound, max int) (*Sound, error) {
	out, err := scanSound(s.q.QueryRow(ctx, `
		INSERT INTO soundboard_sounds AS s (name, emoji, volume, file_id, duration_ms, created_by)
		SELECT $1, $2, $3, $4, $5, $6 WHERE (SELECT count(*) FROM soundboard_sounds) < $7
		RETURNING `+soundColumns, snd.Name, snd.Emoji, snd.Volume, snd.FileID, snd.DurationMS, snd.CreatedBy, max))
	if errors.Is(err, ErrNotFound) {
		return nil, ErrSoundLimit
	}
	return out, err
}

// UpdateSound changes the name, emoji and volume of a sound (ErrConflict
// if the name is taken).
func (s *Store) UpdateSound(ctx context.Context, id, name string, emoji *string, volume int) (*Sound, error) {
	return scanSound(s.q.QueryRow(ctx, `
		UPDATE soundboard_sounds s SET name = $2, emoji = $3, volume = $4, updated_at = now()
		WHERE s.id = $1 RETURNING `+soundColumns, id, name, emoji, volume))
}

// DeleteSound removes a sound and marks its file deleted.
func (s *Store) DeleteSound(ctx context.Context, id string) (*Sound, error) {
	var out *Sound
	err := s.InTx(ctx, func(tx *Store) error {
		snd, err := scanSound(tx.q.QueryRow(ctx, `DELETE FROM soundboard_sounds s WHERE s.id = $1 RETURNING `+soundColumns, id))
		if err != nil {
			return err
		}
		out = snd
		return tx.MarkFileDeleted(ctx, snd.FileID)
	})
	return out, err
}

// PurgeSounds deletes all sounds and marks their files deleted (uninstall).
func (s *Store) PurgeSounds(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE files SET deleted_at = now() WHERE purpose = 'sound' AND deleted_at IS NULL`); err != nil {
		return err
	}
	_, err := s.exec(ctx, `DELETE FROM soundboard_sounds`)
	return err
}
