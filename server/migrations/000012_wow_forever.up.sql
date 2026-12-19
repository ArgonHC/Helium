-- Helium database schema, migration 000012: the WoW Forever app.
--
-- Members link their World of Warcraft: Forever characters. The server reads
-- them from the Blizzard API (profile, professions, avatar) and refreshes
-- them in the background; "profile" holds the normalised result with
-- localised names. A character belongs to one member (unique per region),
-- and a member marks at most one character as main.
--
-- Images (character avatars, class icons) are re-hosted as files with
-- purpose 'wow_media', so browsers never contact Blizzard.

BEGIN;

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media'));

CREATE TABLE wow_characters (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    region         text        NOT NULL CHECK (region IN ('eu', 'us', 'kr', 'tw')),
    slug           text        NOT NULL CHECK (char_length(slug) BETWEEN 3 AND 80),
    is_main        boolean     NOT NULL DEFAULT false,
    profile        jsonb       NOT NULL CHECK (jsonb_typeof(profile) = 'object'),
    avatar_file_id uuid        NULL REFERENCES files (id) ON DELETE SET NULL,
    -- fetched_at: last successful update; checked_at: last attempt.
    fetched_at     timestamptz NOT NULL DEFAULT now(),
    checked_at     timestamptz NOT NULL DEFAULT now(),
    last_error     text        NULL CHECK (last_error IN ('not_found', 'failed')),
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (region, slug)
);

CREATE INDEX wow_characters_user_idx ON wow_characters (user_id);
CREATE UNIQUE INDEX wow_characters_main_idx ON wow_characters (user_id) WHERE is_main;
CREATE INDEX wow_characters_checked_idx ON wow_characters (checked_at);

CREATE TABLE wow_class_icons (
    class_id   integer     PRIMARY KEY CHECK (class_id > 0),
    file_id    uuid        NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    fetched_at timestamptz NOT NULL DEFAULT now()
);

COMMIT;
