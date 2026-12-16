package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Channel kinds.
const (
	ChannelCategory = "category"
	ChannelVoice    = "voice"
	ChannelText     = "text"
)

// Channel is a category, voice or text channel.
type Channel struct {
	ID              string
	ParentID        *string
	Kind            string
	Name            string
	Topic           *string
	Position        int
	IsTemporary     bool
	OwnerID         *string
	IsAFK           bool
	MaxParticipants *int
	PasswordHash    *string
	AudioBitrate    int
	AudioStereo     bool
	AudioMusicMode  bool
	VideoEnabled    bool
	E2EEEnabled     bool
	ForcePushToTalk bool
	SlowmodeSeconds int
	RetentionDays   *int
	CreatedBy       *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

const channelColumns = `c.id::text, c.parent_id::text, c.kind, c.name, c.topic, c.position, c.is_temporary,
	c.owner_id::text, c.is_afk, c.max_participants, c.password_hash, c.audio_bitrate, c.audio_stereo,
	c.audio_music_mode, c.video_enabled, c.e2ee_enabled, c.force_push_to_talk, c.slowmode_seconds,
	c.retention_days, c.created_by::text, c.created_at, c.updated_at`

func scanChannel(row pgx.Row) (*Channel, error) {
	c := &Channel{}
	err := row.Scan(&c.ID, &c.ParentID, &c.Kind, &c.Name, &c.Topic, &c.Position, &c.IsTemporary,
		&c.OwnerID, &c.IsAFK, &c.MaxParticipants, &c.PasswordHash, &c.AudioBitrate, &c.AudioStereo,
		&c.AudioMusicMode, &c.VideoEnabled, &c.E2EEEnabled, &c.ForcePushToTalk, &c.SlowmodeSeconds,
		&c.RetentionDays, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return c, nil
}

// ListChannels returns all channels ordered by position.
func (s *Store) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.q.Query(ctx, `SELECT `+channelColumns+` FROM channels c ORDER BY c.position, c.created_at`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, mapErr(rows.Err())
}

// GetChannel returns one channel.
func (s *Store) GetChannel(ctx context.Context, id string) (*Channel, error) {
	return scanChannel(s.q.QueryRow(ctx, `SELECT `+channelColumns+` FROM channels c WHERE c.id = $1`, id))
}

// ChannelInput holds the writable channel fields.
type ChannelInput struct {
	ParentID        *string
	Kind            string
	Name            string
	Topic           *string
	Position        int
	IsTemporary     bool
	OwnerID         *string
	IsAFK           bool
	MaxParticipants *int
	PasswordHash    *string
	AudioBitrate    int
	AudioStereo     bool
	AudioMusicMode  bool
	VideoEnabled    bool
	E2EEEnabled     bool
	ForcePushToTalk bool
	SlowmodeSeconds int
	RetentionDays   *int
	CreatedBy       *string
}

// CreateChannel inserts a channel.
func (s *Store) CreateChannel(ctx context.Context, in ChannelInput) (*Channel, error) {
	return scanChannel(s.q.QueryRow(ctx, `
		INSERT INTO channels AS c (parent_id, kind, name, topic, position, is_temporary, owner_id, is_afk,
			max_participants, password_hash, audio_bitrate, audio_stereo, audio_music_mode, video_enabled,
			e2ee_enabled, force_push_to_talk, slowmode_seconds, retention_days, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		RETURNING `+channelColumns,
		in.ParentID, in.Kind, in.Name, in.Topic, in.Position, in.IsTemporary, in.OwnerID, in.IsAFK,
		in.MaxParticipants, in.PasswordHash, in.AudioBitrate, in.AudioStereo, in.AudioMusicMode, in.VideoEnabled,
		in.E2EEEnabled, in.ForcePushToTalk, in.SlowmodeSeconds, in.RetentionDays, in.CreatedBy))
}

// UpdateChannel replaces the writable fields of a channel (kind, temporary
// flag, owner and creator are immutable).
func (s *Store) UpdateChannel(ctx context.Context, id string, in ChannelInput) (*Channel, error) {
	return scanChannel(s.q.QueryRow(ctx, `
		UPDATE channels c SET parent_id = $2, name = $3, topic = $4, position = $5, is_afk = $6,
			max_participants = $7, password_hash = $8, audio_bitrate = $9, audio_stereo = $10,
			audio_music_mode = $11, video_enabled = $12, e2ee_enabled = $13, force_push_to_talk = $14,
			slowmode_seconds = $15, retention_days = $16
		WHERE c.id = $1 RETURNING `+channelColumns,
		id, in.ParentID, in.Name, in.Topic, in.Position, in.IsAFK, in.MaxParticipants, in.PasswordHash,
		in.AudioBitrate, in.AudioStereo, in.AudioMusicMode, in.VideoEnabled, in.E2EEEnabled,
		in.ForcePushToTalk, in.SlowmodeSeconds, in.RetentionDays))
}

// SetChannelPositions updates the parent and position of several channels
// atomically (drag and drop reordering).
func (s *Store) SetChannelPositions(ctx context.Context, items []ChannelPosition) error {
	return s.InTx(ctx, func(tx *Store) error {
		for _, it := range items {
			if err := tx.execOne(ctx, `UPDATE channels SET parent_id = $2, position = $3 WHERE id = $1`,
				it.ID, it.ParentID, it.Position); err != nil {
				return err
			}
		}
		return nil
	})
}

// ChannelPosition is one entry of a reorder request.
type ChannelPosition struct {
	ID       string
	ParentID *string
	Position int
}

// DeleteChannel removes a channel and its sub-channels.
func (s *Store) DeleteChannel(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM channels WHERE id = $1`, id)
}

// CountTemporaryChannels counts temporary channels owned by a user.
func (s *Store) CountTemporaryChannels(ctx context.Context, ownerID string) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM channels WHERE is_temporary AND owner_id = $1`, ownerID).Scan(&n)
	return n, mapErr(err)
}

// ---------------------------------------------------------------------------
// Permission overwrites
// ---------------------------------------------------------------------------

// ChannelOverwrite is a permission overwrite row.
type ChannelOverwrite struct {
	ID        string
	ChannelID string
	RoleID    *string
	UserID    *string
	Allow     int64
	Deny      int64
}

// ListOverwrites returns all overwrites of all channels.
func (s *Store) ListOverwrites(ctx context.Context) ([]ChannelOverwrite, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id::text, channel_id::text, role_id::text, user_id::text, allow_bits, deny_bits
		FROM channel_permission_overwrites ORDER BY channel_id, id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []ChannelOverwrite
	for rows.Next() {
		var o ChannelOverwrite
		if err := rows.Scan(&o.ID, &o.ChannelID, &o.RoleID, &o.UserID, &o.Allow, &o.Deny); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, o)
	}
	return out, mapErr(rows.Err())
}

// ReplaceOverwrites replaces all overwrites of a channel.
func (s *Store) ReplaceOverwrites(ctx context.Context, channelID string, list []ChannelOverwrite) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `DELETE FROM channel_permission_overwrites WHERE channel_id = $1`, channelID); err != nil {
			return err
		}
		for _, o := range list {
			if _, err := tx.exec(ctx, `
				INSERT INTO channel_permission_overwrites (channel_id, role_id, user_id, allow_bits, deny_bits)
				VALUES ($1, $2, $3, $4, $5)`, channelID, o.RoleID, o.UserID, o.Allow, o.Deny); err != nil {
				return err
			}
		}
		return nil
	})
}
