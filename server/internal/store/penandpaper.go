package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Pen & Paper app
// ---------------------------------------------------------------------------

// ErrCharacterLimit is returned when a member already has the maximum
// number of characters.
var ErrCharacterLimit = errors.New("store: character limit reached")

// PnPCharacter is a character sheet of a member.
type PnPCharacter struct {
	ID        string
	OwnerID   string
	Name      string
	Sheet     json.RawMessage
	CreatedAt time.Time
	UpdatedAt time.Time
}

const pnpCharacterColumns = `c.id::text, c.owner_id::text, c.name, c.sheet, c.created_at, c.updated_at`

func scanPnPCharacter(row pgx.Row) (*PnPCharacter, error) {
	var c PnPCharacter
	if err := row.Scan(&c.ID, &c.OwnerID, &c.Name, &c.Sheet, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

// ListPnPCharacters returns all characters, oldest first.
func (s *Store) ListPnPCharacters(ctx context.Context) ([]PnPCharacter, error) {
	rows, err := s.q.Query(ctx, `SELECT `+pnpCharacterColumns+` FROM pnp_characters c ORDER BY c.id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []PnPCharacter{}
	for rows.Next() {
		c, err := scanPnPCharacter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, mapErr(rows.Err())
}

// GetPnPCharacter returns a character.
func (s *Store) GetPnPCharacter(ctx context.Context, id string) (*PnPCharacter, error) {
	return scanPnPCharacter(s.q.QueryRow(ctx, `SELECT `+pnpCharacterColumns+` FROM pnp_characters c WHERE c.id = $1`, id))
}

// CreatePnPCharacter adds a character unless its owner already has max
// characters (ErrCharacterLimit).
func (s *Store) CreatePnPCharacter(ctx context.Context, ownerID, name string, sheet json.RawMessage, max int) (*PnPCharacter, error) {
	var out *PnPCharacter
	err := s.InTx(ctx, func(tx *Store) error {
		// Serialises the creations of one member, so the limit holds.
		if _, err := tx.exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pnp_characters:' || $1::text, 0))`, ownerID); err != nil {
			return err
		}
		c, err := scanPnPCharacter(tx.q.QueryRow(ctx, `
			INSERT INTO pnp_characters AS c (owner_id, name, sheet)
			SELECT $1, $2, $3 WHERE (SELECT count(*) FROM pnp_characters WHERE owner_id = $1) < $4
			RETURNING `+pnpCharacterColumns, ownerID, name, sheet, max))
		if errors.Is(err, ErrNotFound) {
			return ErrCharacterLimit
		}
		out = c
		return err
	})
	return out, err
}

// UpdatePnPCharacter replaces the name and sheet of a character.
func (s *Store) UpdatePnPCharacter(ctx context.Context, id, name string, sheet json.RawMessage) (*PnPCharacter, error) {
	return scanPnPCharacter(s.q.QueryRow(ctx, `
		UPDATE pnp_characters c SET name = $2, sheet = $3, updated_at = now() WHERE c.id = $1
		RETURNING `+pnpCharacterColumns, id, name, sheet))
}

// DeletePnPCharacter removes a character.
func (s *Store) DeletePnPCharacter(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM pnp_characters WHERE id = $1`, id)
}

// PnPTable is the stored state of a channel's table.
type PnPTable struct {
	ChannelID string
	State     json.RawMessage
	MapFileID *string
	UpdatedAt time.Time
}

// ListPnPTables returns all tables.
func (s *Store) ListPnPTables(ctx context.Context) ([]PnPTable, error) {
	rows, err := s.q.Query(ctx, `SELECT channel_id::text, state, map_file_id::text, updated_at FROM pnp_tables`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []PnPTable{}
	for rows.Next() {
		var t PnPTable
		if err := rows.Scan(&t.ChannelID, &t.State, &t.MapFileID, &t.UpdatedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, t)
	}
	return out, mapErr(rows.Err())
}

// SavePnPTable stores the state of a table. A map image that is replaced
// or removed is marked deleted.
func (s *Store) SavePnPTable(ctx context.Context, t PnPTable) error {
	return s.InTx(ctx, func(tx *Store) error {
		var old *string
		err := tx.q.QueryRow(ctx, `SELECT map_file_id::text FROM pnp_tables WHERE channel_id = $1 FOR UPDATE`, t.ChannelID).Scan(&old)
		if err != nil && !errors.Is(mapErr(err), ErrNotFound) {
			return mapErr(err)
		}
		if _, err := tx.exec(ctx, `
			INSERT INTO pnp_tables (channel_id, state, map_file_id, updated_at) VALUES ($1, $2, $3, now())
			ON CONFLICT (channel_id) DO UPDATE SET state = EXCLUDED.state, map_file_id = EXCLUDED.map_file_id, updated_at = now()`,
			t.ChannelID, t.State, t.MapFileID); err != nil {
			return err
		}
		if old != nil && (t.MapFileID == nil || *t.MapFileID != *old) {
			if err := tx.MarkFileDeleted(ctx, *old); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		return nil
	})
}

// DeletePnPTable removes a table and marks its map image deleted.
func (s *Store) DeletePnPTable(ctx context.Context, channelID string) error {
	return s.InTx(ctx, func(tx *Store) error {
		var file *string
		err := tx.q.QueryRow(ctx, `DELETE FROM pnp_tables WHERE channel_id = $1 RETURNING map_file_id::text`, channelID).Scan(&file)
		if err != nil {
			if errors.Is(mapErr(err), ErrNotFound) {
				return nil
			}
			return mapErr(err)
		}
		if file != nil {
			if err := tx.MarkFileDeleted(ctx, *file); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		return nil
	})
}

// PnPSecretRoll is a roll seen only by the member and the game masters.
type PnPSecretRoll struct {
	ID        string
	ChannelID string
	UserID    string
	Roll      json.RawMessage
	CreatedAt time.Time
}

// AddPnPSecretRoll stores a secret roll and keeps the newest keep rolls of
// the channel.
func (s *Store) AddPnPSecretRoll(ctx context.Context, channelID, userID string, roll json.RawMessage, keep int) (*PnPSecretRoll, error) {
	var out PnPSecretRoll
	err := s.InTx(ctx, func(tx *Store) error {
		if err := tx.q.QueryRow(ctx, `
			INSERT INTO pnp_secret_rolls (channel_id, user_id, roll) VALUES ($1, $2, $3)
			RETURNING id::text, channel_id::text, user_id::text, roll, created_at`, channelID, userID, roll).
			Scan(&out.ID, &out.ChannelID, &out.UserID, &out.Roll, &out.CreatedAt); err != nil {
			return mapErr(err)
		}
		_, err := tx.exec(ctx, `
			DELETE FROM pnp_secret_rolls WHERE channel_id = $1 AND id NOT IN (
				SELECT id FROM pnp_secret_rolls WHERE channel_id = $1 ORDER BY id DESC LIMIT $2)`, channelID, keep)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListPnPSecretRolls returns the newest secret rolls of a channel, newest
// first; with userID only that member's rolls.
func (s *Store) ListPnPSecretRolls(ctx context.Context, channelID, userID string, limit int) ([]PnPSecretRoll, error) {
	var user any
	if userID != "" {
		user = userID
	}
	rows, err := s.q.Query(ctx, `
		SELECT id::text, channel_id::text, user_id::text, roll, created_at FROM pnp_secret_rolls
		WHERE channel_id = $1 AND ($2::uuid IS NULL OR user_id = $2::uuid) ORDER BY id DESC LIMIT $3`, channelID, user, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []PnPSecretRoll{}
	for rows.Next() {
		var r PnPSecretRoll
		if err := rows.Scan(&r.ID, &r.ChannelID, &r.UserID, &r.Roll, &r.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, r)
	}
	return out, mapErr(rows.Err())
}

// PurgePnP deletes the characters, tables, secret rolls and map images of
// the Pen & Paper app (uninstall). Dice roll messages stay.
func (s *Store) PurgePnP(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE files SET deleted_at = now() WHERE purpose = 'pnp_map' AND deleted_at IS NULL`); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM pnp_secret_rolls`, `DELETE FROM pnp_tables`, `DELETE FROM pnp_characters`} {
		if _, err := s.exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
