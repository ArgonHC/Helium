-- Helium database schema, migration 000005: message reactions and social
-- links on user profiles.
--
-- A reaction is one emoji that one user put on one message. The emoji is
-- stored as its Unicode sequence; the server validates it before inserting.
-- Social links are a small JSON object that maps a platform key (steam,
-- battlenet, ...) to the account name or id that the user entered; the
-- server validates and normalizes every value.

BEGIN;

CREATE TABLE message_reactions (
    message_id uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    emoji      text        NOT NULL CHECK (octet_length(emoji) BETWEEN 1 AND 64),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (message_id, emoji, user_id)
);

CREATE INDEX message_reactions_user_idx ON message_reactions (user_id);

ALTER TABLE users
    ADD COLUMN social_links jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD CONSTRAINT users_social_links_object CHECK (jsonb_typeof(social_links) = 'object');

COMMIT;
