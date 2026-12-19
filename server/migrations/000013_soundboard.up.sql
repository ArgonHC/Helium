-- Helium database schema, migration 000013: the Soundboard app.
--
-- Sounds are stored once for the whole server (files with purpose 'sound')
-- and played to everyone in a voice channel. Each client downloads and
-- plays a sound itself; the server only checks permissions and announces
-- what is played.

BEGIN;

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound'));

CREATE TABLE soundboard_sounds (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    name        text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 32),
    -- An emoji shown on the button (Unicode, optional).
    emoji       text        NULL CHECK (octet_length(emoji) BETWEEN 1 AND 32),
    -- Playback volume in percent.
    volume      smallint    NOT NULL DEFAULT 100 CHECK (volume BETWEEN 1 AND 100),
    file_id     uuid        NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    duration_ms integer     NOT NULL CHECK (duration_ms > 0),
    created_by  uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX soundboard_sounds_name_idx ON soundboard_sounds (lower(name));

COMMIT;
