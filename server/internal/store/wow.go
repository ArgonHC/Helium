package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// WoW Forever app
// ---------------------------------------------------------------------------

// ErrWoWCharacterLimit is returned when a member already has the maximum
// number of characters.
var ErrWoWCharacterLimit = errors.New("store: character limit reached")

// WoWCharacter is a World of Warcraft: Forever character linked by a member.
type WoWCharacter struct {
	ID           string
	UserID       string
	Region       string
	Slug         string
	IsMain       bool
	Profile      json.RawMessage
	AvatarFileID *string
	FetchedAt    time.Time
	CheckedAt    time.Time
	// LastError is "not_found" or "failed" after a refresh failed.
	LastError *string
	CreatedAt time.Time
}

const wowCharacterColumns = `c.id::text, c.user_id::text, c.region, c.slug, c.is_main, c.profile,
	c.avatar_file_id::text, c.fetched_at, c.checked_at, c.last_error, c.created_at`

func scanWoWCharacter(row pgx.Row) (*WoWCharacter, error) {
	var c WoWCharacter
	if err := row.Scan(&c.ID, &c.UserID, &c.Region, &c.Slug, &c.IsMain, &c.Profile,
		&c.AvatarFileID, &c.FetchedAt, &c.CheckedAt, &c.LastError, &c.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (s *Store) queryWoWCharacters(ctx context.Context, sql string, args ...any) ([]WoWCharacter, error) {
	rows, err := s.q.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []WoWCharacter{}
	for rows.Next() {
		c, err := scanWoWCharacter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, mapErr(rows.Err())
}

// ListWoWCharacters returns the characters of a member, main first.
func (s *Store) ListWoWCharacters(ctx context.Context, userID string) ([]WoWCharacter, error) {
	return s.queryWoWCharacters(ctx, `SELECT `+wowCharacterColumns+` FROM wow_characters c
		WHERE c.user_id = $1 ORDER BY c.is_main DESC, c.created_at, c.id`, userID)
}

// ListWoWMains returns the main character of every member who has one.
func (s *Store) ListWoWMains(ctx context.Context) ([]WoWCharacter, error) {
	return s.queryWoWCharacters(ctx, `SELECT `+wowCharacterColumns+` FROM wow_characters c WHERE c.is_main`)
}

// StaleWoWCharacters returns characters last checked before a time, oldest
// first.
func (s *Store) StaleWoWCharacters(ctx context.Context, before time.Time, limit int) ([]WoWCharacter, error) {
	return s.queryWoWCharacters(ctx, `SELECT `+wowCharacterColumns+` FROM wow_characters c
		WHERE c.checked_at < $1 ORDER BY c.checked_at, c.id LIMIT $2`, before, limit)
}

// GetWoWCharacter returns a character by id.
func (s *Store) GetWoWCharacter(ctx context.Context, id string) (*WoWCharacter, error) {
	return scanWoWCharacter(s.q.QueryRow(ctx, `SELECT `+wowCharacterColumns+` FROM wow_characters c WHERE c.id = $1`, id))
}

// CreateWoWCharacter adds a character to a member, who may have at most max
// characters. The first character becomes the main. A character that
// another member (or the same one) already linked is a conflict.
func (s *Store) CreateWoWCharacter(ctx context.Context, c WoWCharacter, max int) (*WoWCharacter, error) {
	var out *WoWCharacter
	err := s.InTx(ctx, func(tx *Store) error {
		// Serialise additions per member, so the limit and the main hold.
		if err := tx.execOne(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, c.UserID); err != nil {
			return err
		}
		var count int
		var hasMain bool
		if err := tx.q.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(is_main), false) FROM wow_characters WHERE user_id = $1`,
			c.UserID).Scan(&count, &hasMain); err != nil {
			return mapErr(err)
		}
		if count >= max {
			return ErrWoWCharacterLimit
		}
		var err error
		out, err = scanWoWCharacter(tx.q.QueryRow(ctx, `
			INSERT INTO wow_characters AS c (user_id, region, slug, is_main, profile, avatar_file_id)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING `+wowCharacterColumns, c.UserID, c.Region, c.Slug, !hasMain, c.Profile, c.AvatarFileID))
		return err
	})
	return out, err
}

// UpdateWoWCharacter stores a successful refresh. A new avatar replaces the
// old one (marked deleted); a nil avatar keeps the current one.
func (s *Store) UpdateWoWCharacter(ctx context.Context, id string, profile json.RawMessage, avatarFileID *string) error {
	return s.InTx(ctx, func(tx *Store) error {
		var old *string
		if err := tx.q.QueryRow(ctx, `SELECT avatar_file_id::text FROM wow_characters WHERE id = $1 FOR UPDATE`, id).Scan(&old); err != nil {
			return mapErr(err)
		}
		if err := tx.execOne(ctx, `
			UPDATE wow_characters SET profile = $2, avatar_file_id = coalesce($3, avatar_file_id),
				fetched_at = now(), checked_at = now(), last_error = NULL
			WHERE id = $1`, id, profile, avatarFileID); err != nil {
			return err
		}
		if avatarFileID != nil && old != nil && *old != *avatarFileID {
			_, err := tx.exec(ctx, `UPDATE files SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, *old)
			return err
		}
		return nil
	})
}

// MarkWoWCharacterFailed records a failed refresh ("not_found" or "failed");
// the stored data stays.
func (s *Store) MarkWoWCharacterFailed(ctx context.Context, id, reason string) error {
	return s.execOne(ctx, `UPDATE wow_characters SET checked_at = now(), last_error = $2 WHERE id = $1`, id, reason)
}

// SetWoWMain makes a character the main of its member.
func (s *Store) SetWoWMain(ctx context.Context, userID, id string) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `UPDATE wow_characters SET is_main = false WHERE user_id = $1 AND is_main AND id <> $2`, userID, id); err != nil {
			return err
		}
		return tx.execOne(ctx, `UPDATE wow_characters SET is_main = true WHERE id = $2 AND user_id = $1`, userID, id)
	})
}

// DeleteWoWCharacter removes a character and its avatar. When it was the
// main, the member's oldest remaining character becomes the main.
func (s *Store) DeleteWoWCharacter(ctx context.Context, id string) (*WoWCharacter, error) {
	var gone *WoWCharacter
	err := s.InTx(ctx, func(tx *Store) error {
		var err error
		gone, err = scanWoWCharacter(tx.q.QueryRow(ctx, `DELETE FROM wow_characters AS c WHERE c.id = $1 RETURNING `+wowCharacterColumns, id))
		if err != nil {
			return err
		}
		if gone.AvatarFileID != nil {
			if _, err := tx.exec(ctx, `UPDATE files SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, *gone.AvatarFileID); err != nil {
				return err
			}
		}
		if gone.IsMain {
			_, err = tx.exec(ctx, `
				UPDATE wow_characters SET is_main = true WHERE id = (
					SELECT id FROM wow_characters WHERE user_id = $1 ORDER BY created_at, id LIMIT 1)`, gone.UserID)
		}
		return err
	})
	return gone, err
}

// WoWClassIcons returns the file id of each stored class icon.
func (s *Store) WoWClassIcons(ctx context.Context) (map[int]string, error) {
	rows, err := s.q.Query(ctx, `SELECT class_id, file_id::text FROM wow_class_icons`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var file string
		if err := rows.Scan(&id, &file); err != nil {
			return nil, mapErr(err)
		}
		out[id] = file
	}
	return out, mapErr(rows.Err())
}

// SetWoWClassIcon stores the icon of a class, replacing an older one.
func (s *Store) SetWoWClassIcon(ctx context.Context, classID int, fileID string) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `
			UPDATE files SET deleted_at = now() WHERE deleted_at IS NULL
			AND id = (SELECT file_id FROM wow_class_icons WHERE class_id = $1 AND file_id <> $2)`, classID, fileID); err != nil {
			return err
		}
		_, err := tx.exec(ctx, `
			INSERT INTO wow_class_icons (class_id, file_id) VALUES ($1, $2)
			ON CONFLICT (class_id) DO UPDATE SET file_id = EXCLUDED.file_id, fetched_at = now()`, classID, fileID)
		return err
	})
}

// PurgeWoW deletes all characters and class icons (uninstall).
func (s *Store) PurgeWoW(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE files SET deleted_at = now() WHERE purpose = 'wow_media' AND deleted_at IS NULL`); err != nil {
		return err
	}
	if _, err := s.exec(ctx, `DELETE FROM wow_characters`); err != nil {
		return err
	}
	_, err := s.exec(ctx, `DELETE FROM wow_class_icons`)
	return err
}

// CleanWoWMedia marks images deleted that no character or class icon uses
// any more (left behind by deleted accounts or failed saves).
func (s *Store) CleanWoWMedia(ctx context.Context) (int64, error) {
	return s.exec(ctx, `
		UPDATE files f SET deleted_at = now()
		WHERE f.purpose = 'wow_media' AND f.deleted_at IS NULL AND f.created_at < now() - interval '1 hour'
		  AND NOT EXISTS (SELECT 1 FROM wow_characters c WHERE c.avatar_file_id = f.id)
		  AND NOT EXISTS (SELECT 1 FROM wow_class_icons i WHERE i.file_id = f.id)`)
}
