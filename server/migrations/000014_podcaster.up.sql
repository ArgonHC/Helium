-- Helium database schema, migration 000014: the Podcaster app.
--
-- Members with the record permission record a voice channel on the server.
-- Every speaker gets a track of their own (the Opus packets as received,
-- aligned with silence); after the recording the server stores the tracks
-- as a ZIP file and a mixed MP3 file (files with purpose 'recording').

BEGIN;

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound', 'recording'));

CREATE TABLE podcaster_recordings (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    -- The channel; its name is kept in case the channel is deleted.
    channel_id      uuid        NULL REFERENCES channels (id) ON DELETE SET NULL,
    channel_name    text        NOT NULL,
    title           text        NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    -- recording -> processing -> ready | failed
    status          text        NOT NULL DEFAULT 'recording'
                                CHECK (status IN ('recording', 'processing', 'ready', 'failed')),
    started_by      uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    stopped_by      uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    -- stopped, empty, max_duration, channel_deleted, e2ee, app_disabled, restart
    stop_reason     text        NULL,
    started_at      timestamptz NOT NULL DEFAULT now(),
    ended_at        timestamptz NULL,
    duration_ms     bigint      NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    -- Audio channels of the tracks and the mix (1 = mono, 2 = stereo).
    audio_channels  smallint    NOT NULL DEFAULT 1 CHECK (audio_channels IN (1, 2)),
    archive_file_id uuid        NULL REFERENCES files (id) ON DELETE SET NULL,
    mix_file_id     uuid        NULL REFERENCES files (id) ON DELETE SET NULL,
    -- Why there is no mixed file: the tools are missing, or mixing failed.
    mix_error       text        NULL CHECK (mix_error IN ('unavailable', 'failed')),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- At most one running recording per channel.
CREATE UNIQUE INDEX podcaster_recordings_active_idx ON podcaster_recordings (channel_id) WHERE status = 'recording';
CREATE INDEX podcaster_recordings_status_idx ON podcaster_recordings (status) WHERE status IN ('recording', 'processing');

-- The speakers of a finished recording, in the order of their tracks.
CREATE TABLE podcaster_tracks (
    recording_id uuid     NOT NULL REFERENCES podcaster_recordings (id) ON DELETE CASCADE,
    position     smallint NOT NULL CHECK (position > 0),
    user_id      uuid     NULL REFERENCES users (id) ON DELETE SET NULL,
    -- Display name at the time of the recording (also the file name).
    user_name    text     NOT NULL,
    duration_ms  bigint   NOT NULL CHECK (duration_ms >= 0),
    size_bytes   bigint   NOT NULL CHECK (size_bytes >= 0),
    PRIMARY KEY (recording_id, position)
);

COMMIT;
