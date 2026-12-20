-- Helium database schema, migration 000015: push to the mobile apps.
--
-- The Android and iOS apps register a device token (Firebase Cloud
-- Messaging on Android, Apple Push Notification service on iOS). Like Web
-- Push subscriptions, a token belongs to the session that registered it and
-- disappears when the session ends.

BEGIN;

CREATE TABLE push_devices (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    session_id      uuid        NULL REFERENCES sessions (id) ON DELETE CASCADE,
    platform        text        NOT NULL CHECK (platform IN ('android', 'ios')),
    token           text        NOT NULL UNIQUE CHECK (char_length(token) BETWEEN 16 AND 4096),
    -- iOS development builds receive pushes through the APNs sandbox.
    sandbox         boolean     NOT NULL DEFAULT false,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_success_at timestamptz NULL,
    failure_count   integer     NOT NULL DEFAULT 0 CHECK (failure_count >= 0)
);

CREATE INDEX push_devices_user_idx ON push_devices (user_id);

COMMIT;
