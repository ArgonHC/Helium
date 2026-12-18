-- Helium database schema, migration 000008: notification settings.
--
-- notification_overrides holds a user's choice for one channel or direct
-- message: the notification level and an optional mute (muted_until NULL
-- with muted = true mutes until the user turns it off again).
-- notification_prefs holds the quiet hours: a daily window in the user's
-- time zone (minutes after midnight; the window may pass midnight) on the
-- weekdays in quiet_days (bit 0 = Monday ... bit 6 = Sunday, the day the
-- window starts).

BEGIN;

CREATE TABLE notification_overrides (
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    channel_id  uuid        NULL REFERENCES channels (id) ON DELETE CASCADE,
    dm_id       uuid        NULL REFERENCES dm_conversations (id) ON DELETE CASCADE,
    level       text        NOT NULL DEFAULT 'default' CHECK (level IN ('default', 'all', 'mentions', 'none')),
    muted       boolean     NOT NULL DEFAULT false,
    muted_until timestamptz NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notification_overrides_target CHECK ((channel_id IS NULL) <> (dm_id IS NULL))
);

CREATE UNIQUE INDEX notification_overrides_channel_idx ON notification_overrides (user_id, channel_id) WHERE channel_id IS NOT NULL;
CREATE UNIQUE INDEX notification_overrides_dm_idx ON notification_overrides (user_id, dm_id) WHERE dm_id IS NOT NULL;
-- Members that want every message of a channel.
CREATE INDEX notification_overrides_all_idx ON notification_overrides (channel_id) WHERE level = 'all';

CREATE TABLE notification_prefs (
    user_id             uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    quiet_enabled       boolean     NOT NULL DEFAULT false,
    quiet_start         smallint    NOT NULL DEFAULT 1320 CHECK (quiet_start BETWEEN 0 AND 1439),
    quiet_end           smallint    NOT NULL DEFAULT 420 CHECK (quiet_end BETWEEN 0 AND 1439),
    quiet_days          smallint    NOT NULL DEFAULT 127 CHECK (quiet_days BETWEEN 1 AND 127),
    timezone            text        NOT NULL DEFAULT 'UTC' CHECK (char_length(timezone) BETWEEN 1 AND 64),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notification_prefs_window CHECK (quiet_start <> quiet_end)
);

COMMIT;
