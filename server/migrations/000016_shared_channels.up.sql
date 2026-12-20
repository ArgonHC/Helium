-- Helium database schema, migration 000016: text channels shared between
-- federated servers.
--
-- The server that owns a channel (the host) shares it with connected
-- servers (channel_shares). A server that accepts a shared channel keeps a
-- local copy of it in a channel of its own (channel_links); messages there
-- carry the host's message ids. Changes on the host get a number from
-- message_share_seq (see helium_message_share_seq), and the host sends the
-- current state of every changed message to the subscribed servers in that
-- order (delivered_seq). See docs/architecture.md, "Shared channels".
--
-- Authors from other servers are stored as accounts with the status
-- 'remote': they have a home server and cannot sign in (until they sign in
-- through federation, which turns them into a regular account).

BEGIN;

ALTER TABLE users DROP CONSTRAINT users_account_status_check;
ALTER TABLE users ADD CONSTRAINT users_account_status_check
    CHECK (account_status IN ('pending_approval', 'active', 'disabled', 'remote'));
ALTER TABLE users ADD CONSTRAINT users_remote_has_home CHECK (account_status <> 'remote' OR home_server_id IS NOT NULL);
-- SHA-256 (hex) of the avatar copied from the user's server, to notice
-- changes without downloading it again.
ALTER TABLE users ADD COLUMN remote_avatar_sha256 text NULL CHECK (remote_avatar_sha256 ~ '^[0-9a-f]{64}$');

-- Host side: a local text channel shared with a connected server.
CREATE TABLE channel_shares (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    channel_id        uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    peer_id           uuid        NOT NULL REFERENCES federation_peers (id) ON DELETE CASCADE,
    -- Set while the other server has accepted the channel.
    subscribed_at     timestamptz NULL,
    -- The highest message_share_seq the other server has received.
    delivered_seq     bigint      NOT NULL DEFAULT 0,
    last_delivered_at timestamptz NULL,
    last_error        text        NULL CHECK (char_length(last_error) <= 64),
    created_by        uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (channel_id, peer_id)
);

CREATE INDEX channel_shares_peer_idx ON channel_shares (peer_id);

-- Subscriber side: a channel another server offers to this one. server_id
-- is the host's server id (not the peer row), so that removing and adding
-- the server again keeps the local copy.
CREATE TABLE channel_links (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    server_id         uuid        NOT NULL,
    -- The host's name when it last offered the channel.
    server_name       text        NOT NULL CHECK (char_length(server_name) BETWEEN 1 AND 64),
    remote_channel_id uuid        NOT NULL,
    remote_name       text        NOT NULL CHECK (char_length(remote_name) BETWEEN 1 AND 100),
    remote_topic      text        NULL CHECK (char_length(remote_topic) <= 1024),
    -- The host still offers the channel.
    offered           boolean     NOT NULL DEFAULT true,
    -- The local copy, once an administrator accepted the channel.
    channel_id        uuid        NULL UNIQUE REFERENCES channels (id) ON DELETE SET NULL,
    accepted_by       uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    accepted_at       timestamptz NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (server_id, remote_channel_id)
);

CREATE TRIGGER channel_links_touch BEFORE UPDATE ON channel_links
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

-- Files copied from another server (attachments and avatars), so that a
-- file is only downloaded once.
CREATE TABLE federation_files (
    server_id  uuid        NOT NULL,
    remote_id  uuid        NOT NULL,
    file_id    uuid        NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (server_id, remote_id)
);

CREATE INDEX federation_files_file_idx ON federation_files (file_id);

-- Change numbers of messages in shared channels.
CREATE SEQUENCE message_share_seq;
ALTER TABLE messages ADD COLUMN share_seq bigint NULL;
CREATE INDEX messages_share_seq_idx ON messages (channel_id, share_seq) WHERE share_seq IS NOT NULL;

-- Numbers a message of a shared channel when it is created or its content,
-- edit time or deletion changes (or share_seq is set explicitly, see the
-- reaction trigger). The advisory lock serialises the changes of one
-- channel until commit, so a reader that sees number n has also seen every
-- smaller number of that channel.
CREATE FUNCTION helium_message_share_seq() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.channel_id IS NULL THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE'
        AND NEW.share_seq IS NOT DISTINCT FROM OLD.share_seq
        AND NEW.content IS NOT DISTINCT FROM OLD.content
        AND NEW.edited_at IS NOT DISTINCT FROM OLD.edited_at
        AND NEW.deleted_at IS NOT DISTINCT FROM OLD.deleted_at THEN
        RETURN NEW;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM channel_shares WHERE channel_id = NEW.channel_id) THEN
        IF TG_OP = 'UPDATE' THEN
            NEW.share_seq := OLD.share_seq;
        ELSE
            NEW.share_seq := NULL;
        END IF;
        RETURN NEW;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('helium.share:' || NEW.channel_id::text, 0));
    NEW.share_seq := nextval('message_share_seq');
    RETURN NEW;
END $$;

CREATE TRIGGER messages_share_seq BEFORE INSERT OR UPDATE ON messages
    FOR EACH ROW EXECUTE FUNCTION helium_message_share_seq();

-- A reaction change renumbers its message (in shared channels).
CREATE FUNCTION helium_reaction_share_seq() RETURNS trigger
    LANGUAGE plpgsql AS $$
DECLARE
    mid uuid;
BEGIN
    IF TG_OP = 'DELETE' THEN
        mid := OLD.message_id;
    ELSE
        mid := NEW.message_id;
    END IF;
    UPDATE messages SET share_seq = coalesce(share_seq, 0) - 1
    WHERE id = mid AND channel_id IN (SELECT channel_id FROM channel_shares);
    RETURN NULL;
END $$;

CREATE TRIGGER message_reactions_share_seq AFTER INSERT OR DELETE ON message_reactions
    FOR EACH ROW EXECUTE FUNCTION helium_reaction_share_seq();

COMMIT;
