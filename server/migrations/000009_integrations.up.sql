-- Helium database schema, migration 000009: webhooks and bot accounts.
--
-- Incoming webhooks post into one channel. Their messages have no author;
-- webhook_id and author_name (the webhook's name or the name sent with the
-- request) identify them. Bot accounts are users with is_bot = true that
-- authenticate with a long-lived token (stored as SHA-256 hash, like
-- webhook tokens) instead of a password.

BEGIN;

ALTER TABLE users ADD COLUMN is_bot boolean NOT NULL DEFAULT false;

CREATE TABLE bot_tokens (
    user_id      uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_by   uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NULL
);

CREATE TABLE webhooks (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    channel_id   uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    name         text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 32),
    token_hash   bytea       NOT NULL CHECK (octet_length(token_hash) = 32),
    created_by   uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NULL
);

CREATE INDEX webhooks_channel_idx ON webhooks (channel_id);

ALTER TABLE messages
    ADD COLUMN webhook_id  uuid NULL REFERENCES webhooks (id) ON DELETE SET NULL,
    ADD COLUMN author_name text NULL CHECK (char_length(author_name) BETWEEN 1 AND 32);

COMMIT;
