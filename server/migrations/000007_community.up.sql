-- Helium database schema, migration 000007: custom server emojis, member
-- timeouts, events with RSVPs and reminders, and the word filter settings.
--
-- Custom emojis are small images (files with purpose 'emoji'). Messages
-- reference them as <:name:id>, reactions as "c:<id>". A timeout is a time
-- until which a member cannot write, react, talk or start calls; the server
-- clears it when it has passed. Events are server-wide; channel_id is an
-- optional place (for example a voice channel). Members answer with going,
-- maybe or declined; going and maybe get a reminder remind_minutes before
-- the start.

BEGIN;

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji'));

CREATE TABLE custom_emojis (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    name       text        NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9_]{2,32}$'),
    file_id    uuid        NOT NULL REFERENCES files (id),
    created_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE users ADD COLUMN timeout_until timestamptz NULL;

CREATE INDEX users_timeout_idx ON users (timeout_until) WHERE timeout_until IS NOT NULL;

CREATE TABLE events (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    title          text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    description    text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
    location       text        NULL CHECK (char_length(location) <= 200),
    channel_id     uuid        NULL REFERENCES channels (id) ON DELETE SET NULL,
    starts_at      timestamptz NOT NULL,
    ends_at        timestamptz NULL CHECK (ends_at IS NULL OR ends_at > starts_at),
    remind_minutes integer     NOT NULL DEFAULT 15 CHECK (remind_minutes BETWEEN 0 AND 10080),
    reminded_at    timestamptz NULL,
    created_by     uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX events_starts_idx ON events (starts_at);
CREATE INDEX events_reminder_idx ON events (starts_at) WHERE reminded_at IS NULL AND remind_minutes > 0;

CREATE TRIGGER events_touch BEFORE UPDATE ON events
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

CREATE TABLE event_rsvps (
    event_id   uuid        NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status     text        NOT NULL CHECK (status IN ('going', 'maybe', 'declined')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, user_id)
);

CREATE INDEX event_rsvps_user_idx ON event_rsvps (user_id);

INSERT INTO server_settings (key, value) VALUES
    ('moderation.word_filter_enabled', 'false'),
    ('moderation.blocked_words',       '[]')
ON CONFLICT (key) DO NOTHING;

COMMIT;
