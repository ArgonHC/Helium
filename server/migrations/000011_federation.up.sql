-- Helium database schema, migration 000011: server federation.
--
-- federation_peers lists the other Helium servers an administrator has
-- connected to this one. A connection becomes active once both
-- administrators have entered each other's URL (see docs/architecture.md,
-- "Federation"). trust_inbound is this server's own decision ("users of
-- the peer may sign in here"); remote_trusts_us is what the peer reported
-- about its decision. Both together give the trust direction.
--
-- Accounts created for users of a trusted server carry home_server_id (the
-- peer's server id, not the row id, so that removing and re-adding a peer
-- keeps the mapping) and home_user_id (the user's id on that server).

BEGIN;

CREATE TABLE federation_peers (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    server_id        uuid        NOT NULL UNIQUE,
    url              text        NOT NULL UNIQUE CHECK (url ~ '^https://[^/?#@[:space:]]+$' AND char_length(url) <= 255),
    name             text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    -- Ed25519 public key fetched from the peer's URL when it was added.
    public_key       bytea       NOT NULL CHECK (octet_length(public_key) = 32),
    status           text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active')),
    trust_inbound    boolean     NOT NULL DEFAULT false,
    remote_trusts_us boolean     NOT NULL DEFAULT false,
    -- Role of accounts created for the peer's users (NULL = the "user" role).
    default_role_id  uuid        NULL REFERENCES roles (id) ON DELETE SET NULL,
    require_approval boolean     NOT NULL DEFAULT false,
    remote_version   text        NULL CHECK (char_length(remote_version) <= 32),
    online_users     integer     NULL CHECK (online_users >= 0),
    last_seen_at     timestamptz NULL,
    last_error       text        NULL CHECK (char_length(last_error) <= 64),
    activated_at     timestamptz NULL,
    created_by       uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER federation_peers_touch BEFORE UPDATE ON federation_peers
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

ALTER TABLE users
    ADD COLUMN home_server_id uuid NULL,
    ADD COLUMN home_user_id   uuid NULL,
    ADD CONSTRAINT users_home_consistent CHECK ((home_server_id IS NULL) = (home_user_id IS NULL));

CREATE UNIQUE INDEX users_home_identity_idx ON users (home_server_id, home_user_id) WHERE home_server_id IS NOT NULL;

ALTER TABLE sessions DROP CONSTRAINT sessions_auth_method_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_auth_method_check CHECK (auth_method IN
    ('password', 'passkey', 'oidc', 'federation'));

ALTER TABLE sessions DROP CONSTRAINT sessions_revoked_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoked_reason_check CHECK (revoked_reason IN
    ('logout', 'logout_all', 'admin', 'password_change', 'token_reuse', 'expired', 'account_disabled',
     'banned', 'mfa_reset', 'guest_expired', 'federation'));

-- The server's stable federation identity (its key pair is derived from
-- ENCRYPTION_KEY).
INSERT INTO server_settings (key, value)
VALUES ('federation.server_id', to_jsonb(gen_random_uuid()::text))
ON CONFLICT (key) DO NOTHING;

COMMIT;
