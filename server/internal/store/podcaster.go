package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Podcaster app
// ---------------------------------------------------------------------------

// Recording statuses.
const (
	RecordingActive     = "recording"
	RecordingProcessing = "processing"
	RecordingReady      = "ready"
	RecordingFailed     = "failed"
)

// Recording is a recording of a voice channel.
type Recording struct {
	ID            string
	ChannelID     *string
	ChannelName   string
	Title         *string
	Status        string
	StartedBy     *string
	StoppedBy     *string
	StopReason    *string
	StartedAt     time.Time
	EndedAt       *time.Time
	DurationMS    int64
	AudioChannels int
	ArchiveFileID *string
	ArchiveBytes  *int64
	MixFileID     *string
	MixBytes      *int64
	MixError      *string
	UpdatedAt     time.Time
	Tracks        []RecordingTrack
}

// RecordingTrack is the track of one speaker.
type RecordingTrack struct {
	Position   int
	UserID     *string
	UserName   string
	DurationMS int64
	SizeBytes  int64
}

const recordingColumns = `r.id::text, r.channel_id::text, r.channel_name, r.title, r.status, r.started_by::text, r.stopped_by::text,
	r.stop_reason, r.started_at, r.ended_at, r.duration_ms, r.audio_channels, r.archive_file_id::text, af.size_bytes,
	r.mix_file_id::text, mf.size_bytes, r.mix_error, r.updated_at`

const recordingFrom = ` FROM podcaster_recordings r
	LEFT JOIN files af ON af.id = r.archive_file_id AND af.deleted_at IS NULL
	LEFT JOIN files mf ON mf.id = r.mix_file_id AND mf.deleted_at IS NULL`

func scanRecording(row pgx.Row) (*Recording, error) {
	var r Recording
	if err := row.Scan(&r.ID, &r.ChannelID, &r.ChannelName, &r.Title, &r.Status, &r.StartedBy, &r.StoppedBy,
		&r.StopReason, &r.StartedAt, &r.EndedAt, &r.DurationMS, &r.AudioChannels, &r.ArchiveFileID, &r.ArchiveBytes,
		&r.MixFileID, &r.MixBytes, &r.MixError, &r.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &r, nil
}

func (s *Store) queryRecordings(ctx context.Context, where string, args ...any) ([]Recording, error) {
	rows, err := s.q.Query(ctx, `SELECT `+recordingColumns+recordingFrom+` `+where, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []Recording{}
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	return out, s.loadTracks(ctx, out)
}

func (s *Store) loadTracks(ctx context.Context, recs []Recording) error {
	if len(recs) == 0 {
		return nil
	}
	ids := make([]string, len(recs))
	idx := make(map[string]int, len(recs))
	for i := range recs {
		ids[i] = recs[i].ID
		idx[recs[i].ID] = i
		recs[i].Tracks = []RecordingTrack{}
	}
	rows, err := s.q.Query(ctx, `
		SELECT recording_id::text, position, user_id::text, user_name, duration_ms, size_bytes
		FROM podcaster_tracks WHERE recording_id = ANY($1::uuid[]) ORDER BY recording_id, position`, ids)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var t RecordingTrack
		if err := rows.Scan(&id, &t.Position, &t.UserID, &t.UserName, &t.DurationMS, &t.SizeBytes); err != nil {
			return mapErr(err)
		}
		recs[idx[id]].Tracks = append(recs[idx[id]].Tracks, t)
	}
	return mapErr(rows.Err())
}

// GetRecording returns a recording with its tracks.
func (s *Store) GetRecording(ctx context.Context, id string) (*Recording, error) {
	out, err := s.queryRecordings(ctx, `WHERE r.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// ListRecordings returns recordings, newest first, older than the
// recording before (all if empty).
func (s *Store) ListRecordings(ctx context.Context, before string, limit int) ([]Recording, error) {
	if before == "" {
		return s.queryRecordings(ctx, `ORDER BY r.id DESC LIMIT $1`, limit)
	}
	return s.queryRecordings(ctx, `WHERE r.id < $1 ORDER BY r.id DESC LIMIT $2`, before, limit)
}

// UnfinishedRecordings returns recordings that are running or processing.
func (s *Store) UnfinishedRecordings(ctx context.Context) ([]Recording, error) {
	return s.queryRecordings(ctx, `WHERE r.status IN ('recording', 'processing') ORDER BY r.id`)
}

// CreateRecording starts a recording (ErrConflict if the channel is
// recorded already).
func (s *Store) CreateRecording(ctx context.Context, r Recording) (*Recording, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO podcaster_recordings (channel_id, channel_name, title, started_by, started_at, audio_channels)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id::text`,
		r.ChannelID, r.ChannelName, r.Title, r.StartedBy, r.StartedAt, r.AudioChannels).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return s.GetRecording(ctx, id)
}

// StopRecording moves a running recording to processing (ErrNotFound if it
// is not running).
func (s *Store) StopRecording(ctx context.Context, id string, stoppedBy *string, reason string, endedAt time.Time, durationMS int64) error {
	return s.execOne(ctx, `
		UPDATE podcaster_recordings SET status = 'processing', stopped_by = $2, stop_reason = $3, ended_at = $4,
			duration_ms = $5, updated_at = now()
		WHERE id = $1 AND status = 'recording'`, id, stoppedBy, reason, endedAt, durationMS)
}

// FinishRecording stores the files and tracks of a processed recording
// (ErrNotFound if it was deleted in the meantime).
func (s *Store) FinishRecording(ctx context.Context, id string, archiveFileID, mixFileID, mixError *string, durationMS int64, tracks []RecordingTrack) error {
	return s.InTx(ctx, func(tx *Store) error {
		if err := tx.execOne(ctx, `
			UPDATE podcaster_recordings SET status = 'ready', archive_file_id = $2, mix_file_id = $3, mix_error = $4,
				duration_ms = $5, updated_at = now()
			WHERE id = $1 AND status = 'processing'`, id, archiveFileID, mixFileID, mixError, durationMS); err != nil {
			return err
		}
		for _, t := range tracks {
			if _, err := tx.exec(ctx, `
				INSERT INTO podcaster_tracks (recording_id, position, user_id, user_name, duration_ms, size_bytes)
				VALUES ($1, $2, (SELECT id FROM users WHERE id = $3), $4, $5, $6)`,
				id, t.Position, t.UserID, t.UserName, t.DurationMS, t.SizeBytes); err != nil {
				return err
			}
		}
		return nil
	})
}

// FailRecording marks a recording that could not be processed.
func (s *Store) FailRecording(ctx context.Context, id string) error {
	_, err := s.exec(ctx, `
		UPDATE podcaster_recordings SET status = 'failed', ended_at = COALESCE(ended_at, now()), updated_at = now()
		WHERE id = $1 AND status IN ('recording', 'processing')`, id)
	return err
}

// RenameRecording changes the title of a recording (nil removes it).
func (s *Store) RenameRecording(ctx context.Context, id string, title *string) error {
	return s.execOne(ctx, `UPDATE podcaster_recordings SET title = $2, updated_at = now() WHERE id = $1`, id, title)
}

// DeleteRecording removes a finished recording and marks its files deleted
// (ErrNotFound if it does not exist or is not finished).
func (s *Store) DeleteRecording(ctx context.Context, id string) error {
	return s.InTx(ctx, func(tx *Store) error {
		var archive, mix *string
		err := tx.q.QueryRow(ctx, `
			DELETE FROM podcaster_recordings WHERE id = $1 AND status IN ('ready', 'failed')
			RETURNING archive_file_id::text, mix_file_id::text`, id).Scan(&archive, &mix)
		if err != nil {
			return mapErr(err)
		}
		_, err = tx.exec(ctx, `UPDATE files SET deleted_at = now() WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL`,
			nonNil(archive, mix))
		return err
	})
}

func nonNil(ids ...*string) []string {
	out := []string{}
	for _, id := range ids {
		if id != nil {
			out = append(out, *id)
		}
	}
	return out
}

// PurgeExpiredRecordings deletes finished recordings that ended more than
// days ago (days > 0) and marks recording files that belong to no
// recording deleted (left over when processing was interrupted).
func (s *Store) PurgeExpiredRecordings(ctx context.Context, days int) (int64, error) {
	var n int64
	err := s.InTx(ctx, func(tx *Store) error {
		if days > 0 {
			rows, err := tx.q.Query(ctx, `
				DELETE FROM podcaster_recordings
				WHERE status IN ('ready', 'failed') AND ended_at < now() - make_interval(days => $1)
				RETURNING archive_file_id::text, mix_file_id::text`, days)
			if err != nil {
				return mapErr(err)
			}
			var ids []string
			for rows.Next() {
				var a, m *string
				if err := rows.Scan(&a, &m); err != nil {
					rows.Close()
					return mapErr(err)
				}
				n++
				ids = append(ids, nonNil(a, m)...)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return mapErr(err)
			}
			if _, err := tx.exec(ctx, `UPDATE files SET deleted_at = now() WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL`, ids); err != nil {
				return err
			}
		}
		_, err := tx.exec(ctx, `
			UPDATE files f SET deleted_at = now()
			WHERE f.purpose = 'recording' AND f.deleted_at IS NULL AND f.created_at < now() - interval '1 day'
			  AND NOT EXISTS (SELECT 1 FROM podcaster_recordings r WHERE r.archive_file_id = f.id OR r.mix_file_id = f.id)`)
		return err
	})
	return n, err
}

// PurgeRecordings deletes all recordings and marks their files deleted
// (uninstall).
func (s *Store) PurgeRecordings(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE files SET deleted_at = now() WHERE purpose = 'recording' AND deleted_at IS NULL`); err != nil {
		return err
	}
	_, err := s.exec(ctx, `DELETE FROM podcaster_recordings`)
	return err
}
