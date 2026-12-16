-- Helium database schema, migration 000001: initial schema.
--
-- Requirements: PostgreSQL 18+ (uses the built-in uuidv7() function).
--
-- Conventions:
--   * Primary keys are UUIDv7 (time-ordered, index-friendly, safe to expose).
--   * Enumerations are text columns guarded by CHECK constraints so that new
--     values can be added with a simple constraint swap instead of ALTER TYPE.
--   * Migrations run as the schema owner (POSTGRES_USER). The application
--     connects as the least-privileged role "helium_app", which receives only
--     DML rights and can never UPDATE/DELETE/TRUNCATE the audit log.

BEGIN;

CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- The login role is created (with a password) by deploy/postgres/initdb on
-- first cluster start. Create it here as NOLOGIN if it does not exist yet so
-- that migrations also work against an externally managed database.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'helium_app') THEN
        CREATE ROLE helium_app NOLOGIN;
    END IF;
END
$$;

-- ---------------------------------------------------------------------------
-- Helper functions
-- ---------------------------------------------------------------------------

CREATE FUNCTION helium_touch_updated_at() RETURNS trigger
    LANGUAGE plpgsql AS
$$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END
$$;

-- ---------------------------------------------------------------------------
-- Server settings (key/value, authoritative runtime configuration)
-- ---------------------------------------------------------------------------

CREATE TABLE server_settings (
    key        text        PRIMARY KEY CHECK (key ~ '^[a-z0-9_]+(\.[a-z0-9_]+)*$' AND char_length(key) <= 64),
    value      jsonb       NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid        NULL
);

CREATE TRIGGER server_settings_touch BEFORE UPDATE ON server_settings
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

-- ---------------------------------------------------------------------------
-- Roles (RBAC). permissions is a 63-bit flag set, see docs/architecture.md.
-- ---------------------------------------------------------------------------

CREATE TABLE roles (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    name        citext      NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 64),
    system_key  text        NULL UNIQUE CHECK (system_key IN ('administrator', 'moderator', 'user', 'guest')),
    description text        NULL CHECK (char_length(description) <= 256),
    permissions bigint      NOT NULL DEFAULT 0 CHECK (permissions >= 0),
    -- Hierarchy: a member may only moderate/assign roles strictly below
    -- their own highest position.
    position    integer     NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 10000),
    color       integer     NULL CHECK (color BETWEEN 0 AND 16777215),
    hoist       boolean     NOT NULL DEFAULT false,
    mentionable boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER roles_touch BEFORE UPDATE ON roles
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

-- ---------------------------------------------------------------------------
-- Files (avatars, attachments). storage_key is always server-generated; user
-- supplied names never reach the filesystem.
-- ---------------------------------------------------------------------------

CREATE TABLE files (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    uploader_id       uuid        NULL,
    purpose           text        NOT NULL CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system')),
    storage_key       text        NOT NULL UNIQUE
        CHECK (storage_key ~ '^[0-9a-f]{2}/[0-9a-f]{2}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
    original_name     text        NOT NULL CHECK (char_length(original_name) BETWEEN 1 AND 255),
    mime_type         text        NOT NULL CHECK (mime_type ~ '^[a-z0-9.+-]+/[a-z0-9.+-]+$'),
    size_bytes        bigint      NOT NULL CHECK (size_bytes >= 0),
    sha256            bytea       NOT NULL CHECK (octet_length(sha256) = 32),
    width             integer     NULL CHECK (width > 0),
    height            integer     NULL CHECK (height > 0),
    duration_ms       integer     NULL CHECK (duration_ms >= 0),
    -- Optional encryption at rest: a random per-file data key, wrapped
    -- (AES-256-GCM) with a key derived from ENCRYPTION_KEY.
    is_encrypted      boolean     NOT NULL DEFAULT false,
    wrapped_key       bytea       NULL,
    key_version       smallint    NULL CHECK (key_version > 0),
    scan_status       text        NOT NULL DEFAULT 'skipped'
        CHECK (scan_status IN ('pending', 'clean', 'infected', 'error', 'skipped')),
    metadata_stripped boolean     NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz NULL,
    deleted_at        timestamptz NULL,
    CONSTRAINT files_encryption_consistent CHECK (
        (is_encrypted AND wrapped_key IS NOT NULL AND key_version IS NOT NULL)
        OR (NOT is_encrypted AND wrapped_key IS NULL AND key_version IS NULL)
    )
);

CREATE INDEX files_uploader_quota_idx ON files (uploader_id) INCLUDE (size_bytes) WHERE deleted_at IS NULL;
CREATE INDEX files_created_at_idx ON files (created_at) WHERE deleted_at IS NULL;
CREATE INDEX files_expires_at_idx ON files (expires_at) WHERE expires_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX files_sha256_idx ON files (sha256) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- Users
-- ---------------------------------------------------------------------------

CREATE TABLE users (
    id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
    username            citext      NOT NULL UNIQUE CHECK (username ~ '^[A-Za-z0-9_.-]{3,32}$'),
    email               citext      NULL UNIQUE
        CHECK (email IS NULL OR (char_length(email) <= 254 AND email ~ '^[^@[:space:]]+@[^@[:space:]]+$')),
    email_verified_at   timestamptz NULL,
    display_name        text        NULL CHECK (char_length(display_name) BETWEEN 1 AND 64),
    -- NULL for accounts that authenticate exclusively via OIDC or passkeys.
    password_hash       text        NULL CHECK (password_hash IS NULL OR password_hash LIKE '$argon2id$%'),
    password_changed_at timestamptz NULL,
    account_status      text        NOT NULL DEFAULT 'active'
        CHECK (account_status IN ('pending_approval', 'active', 'disabled')),
    is_guest            boolean     NOT NULL DEFAULT false,
    guest_expires_at    timestamptz NULL,
    presence_preference text        NOT NULL DEFAULT 'online'
        CHECK (presence_preference IN ('online', 'away', 'dnd', 'invisible')),
    status_text         text        NULL CHECK (char_length(status_text) <= 128),
    avatar_file_id      uuid        NULL REFERENCES files (id) ON DELETE SET NULL,
    locale              text        NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'de')),
    -- TOTP secret, AES-256-GCM encrypted with a key derived from ENCRYPTION_KEY.
    totp_secret_enc     bytea       NULL,
    totp_enabled_at     timestamptz NULL,
    -- Per-user MFA enforcement (in addition to the server-wide settings).
    mfa_required        boolean     NOT NULL DEFAULT false,
    -- Server-side voice sanctions applied by moderators.
    server_muted        boolean     NOT NULL DEFAULT false,
    server_deafened     boolean     NOT NULL DEFAULT false,
    -- Rotated on password change / "log out everywhere"; embedded in access
    -- tokens so that all outstanding tokens become invalid immediately.
    security_stamp      uuid        NOT NULL DEFAULT gen_random_uuid(),
    failed_login_count  integer     NOT NULL DEFAULT 0 CHECK (failed_login_count >= 0),
    locked_until        timestamptz NULL,
    last_login_at       timestamptz NULL,
    last_seen_at        timestamptz NULL,
    invite_id           uuid        NULL,
    created_by          uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    approved_by         uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    approved_at         timestamptz NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_totp_consistent CHECK (totp_enabled_at IS NULL OR totp_secret_enc IS NOT NULL),
    CONSTRAINT users_guest_expiry CHECK (is_guest OR guest_expires_at IS NULL)
);

CREATE INDEX users_username_trgm_idx ON users USING gin (username gin_trgm_ops);
CREATE INDEX users_display_name_trgm_idx ON users USING gin (display_name gin_trgm_ops);
CREATE INDEX users_pending_idx ON users (created_at) WHERE account_status = 'pending_approval';
CREATE INDEX users_guest_expiry_idx ON users (guest_expires_at) WHERE is_guest AND guest_expires_at IS NOT NULL;

CREATE TRIGGER users_touch BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

ALTER TABLE files
    ADD CONSTRAINT files_uploader_fk FOREIGN KEY (uploader_id) REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE server_settings
    ADD CONSTRAINT server_settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL;

CREATE TABLE user_roles (
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_id     uuid        NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    assigned_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX user_roles_role_idx ON user_roles (role_id);

-- ---------------------------------------------------------------------------
-- Authentication: MFA recovery codes, passkeys, OIDC identities, sessions
-- ---------------------------------------------------------------------------

CREATE TABLE mfa_recovery_codes (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- HMAC-SHA-256 of the high-entropy code; plaintext is shown exactly once.
    code_hash  bytea       NOT NULL CHECK (octet_length(code_hash) = 32),
    used_at    timestamptz NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, code_hash)
);

CREATE TABLE webauthn_credentials (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id    bytea       NOT NULL UNIQUE CHECK (octet_length(credential_id) BETWEEN 16 AND 1023),
    public_key       bytea       NOT NULL,
    attestation_type text        NOT NULL DEFAULT 'none',
    aaguid           bytea       NULL CHECK (aaguid IS NULL OR octet_length(aaguid) = 16),
    sign_count       bigint      NOT NULL DEFAULT 0 CHECK (sign_count >= 0),
    transports       text[]      NOT NULL DEFAULT '{}',
    backup_eligible  boolean     NOT NULL DEFAULT false,
    backup_state     boolean     NOT NULL DEFAULT false,
    name             text        NOT NULL DEFAULT 'Passkey' CHECK (char_length(name) BETWEEN 1 AND 64),
    created_at       timestamptz NOT NULL DEFAULT now(),
    last_used_at     timestamptz NULL
);

CREATE INDEX webauthn_credentials_user_idx ON webauthn_credentials (user_id);

CREATE TABLE oidc_identities (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider      text        NOT NULL CHECK (provider ~ '^[a-z0-9_-]{1,32}$'),
    subject       text        NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 255),
    email         citext      NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz NULL,
    UNIQUE (provider, subject)
);

CREATE INDEX oidc_identities_user_idx ON oidc_identities (user_id);

CREATE TABLE sessions (
    id                          uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id                     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 of the opaque refresh token (HttpOnly, Secure, SameSite=Strict cookie).
    refresh_token_hash          bytea       NOT NULL UNIQUE CHECK (octet_length(refresh_token_hash) = 32),
    -- Previous token hash, kept for one rotation to detect refresh-token reuse
    -- (a reused old token revokes the whole session).
    previous_refresh_token_hash bytea       NULL CHECK (octet_length(previous_refresh_token_hash) = 32),
    auth_method                 text        NOT NULL CHECK (auth_method IN ('password', 'passkey', 'oidc')),
    mfa_verified_at             timestamptz NULL,
    user_agent                  text        NULL CHECK (char_length(user_agent) <= 512),
    device_label                text        NULL CHECK (char_length(device_label) <= 128),
    ip_address                  inet        NULL,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    last_seen_at                timestamptz NOT NULL DEFAULT now(),
    expires_at                  timestamptz NOT NULL,
    revoked_at                  timestamptz NULL,
    revoked_reason              text        NULL CHECK (revoked_reason IN
        ('logout', 'logout_all', 'admin', 'password_change', 'token_reuse', 'expired', 'account_disabled', 'banned')),
    CHECK (expires_at > created_at)
);

CREATE INDEX sessions_user_active_idx ON sessions (user_id, last_seen_at DESC) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX sessions_previous_token_idx ON sessions (previous_refresh_token_hash)
    WHERE previous_refresh_token_hash IS NOT NULL;
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- ---------------------------------------------------------------------------
-- Invites
-- ---------------------------------------------------------------------------

CREATE TABLE invites (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    -- SHA-256 of the invite code; the code itself is shown once at creation.
    code_hash       bytea       NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    -- First characters of the code, to recognise an invite in the admin UI.
    code_hint       text        NOT NULL CHECK (char_length(code_hint) BETWEEN 4 AND 8),
    label           text        NULL CHECK (char_length(label) <= 128),
    role_id         uuid        NULL REFERENCES roles (id) ON DELETE SET NULL,
    creates_guest   boolean     NOT NULL DEFAULT false,
    guest_ttl_hours integer     NULL CHECK (guest_ttl_hours BETWEEN 1 AND 8760),
    max_uses        integer     NULL CHECK (max_uses > 0),
    use_count       integer     NOT NULL DEFAULT 0 CHECK (use_count >= 0),
    expires_at      timestamptz NULL,
    revoked_at      timestamptz NULL,
    created_by      uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invites_use_limit CHECK (max_uses IS NULL OR use_count <= max_uses),
    CONSTRAINT invites_guest_ttl CHECK (creates_guest OR guest_ttl_hours IS NULL)
);

CREATE TABLE invite_uses (
    invite_id  uuid        NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    ip_address inet        NULL,
    used_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (invite_id, user_id)
);

ALTER TABLE users
    ADD CONSTRAINT users_invite_fk FOREIGN KEY (invite_id) REFERENCES invites (id) ON DELETE SET NULL;

-- ---------------------------------------------------------------------------
-- Channels
-- ---------------------------------------------------------------------------

CREATE TABLE channels (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    parent_id          uuid        NULL REFERENCES channels (id) ON DELETE CASCADE,
    kind               text        NOT NULL CHECK (kind IN ('category', 'voice', 'text')),
    name               text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    topic              text        NULL CHECK (char_length(topic) <= 1024),
    position           integer     NOT NULL DEFAULT 0,
    is_temporary       boolean     NOT NULL DEFAULT false,
    owner_id           uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    is_afk             boolean     NOT NULL DEFAULT false,
    max_participants   integer     NULL CHECK (max_participants BETWEEN 1 AND 1000),
    -- Argon2id hash of the channel password, NULL = no password.
    password_hash      text        NULL CHECK (password_hash IS NULL OR password_hash LIKE '$argon2id$%'),
    -- Opus encoder target bitrate in bit/s.
    audio_bitrate      integer     NOT NULL DEFAULT 64000 CHECK (audio_bitrate BETWEEN 16000 AND 320000),
    audio_stereo       boolean     NOT NULL DEFAULT false,
    -- Music mode: disables browser voice processing hints, DTX and VAD gating.
    audio_music_mode   boolean     NOT NULL DEFAULT false,
    video_enabled      boolean     NOT NULL DEFAULT true,
    e2ee_enabled       boolean     NOT NULL DEFAULT false,
    force_push_to_talk boolean     NOT NULL DEFAULT false,
    slowmode_seconds   integer     NOT NULL DEFAULT 0 CHECK (slowmode_seconds BETWEEN 0 AND 21600),
    retention_days     integer     NULL CHECK (retention_days > 0),
    created_by         uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT channels_category_top_level CHECK (kind <> 'category' OR (parent_id IS NULL AND NOT is_temporary)),
    CONSTRAINT channels_afk_is_voice CHECK (NOT is_afk OR (kind = 'voice' AND NOT is_temporary)),
    CONSTRAINT channels_voice_options CHECK (
        kind = 'voice' OR (max_participants IS NULL AND NOT audio_stereo AND NOT audio_music_mode
                           AND NOT e2ee_enabled AND NOT force_push_to_talk)
    ),
    CONSTRAINT channels_no_self_parent CHECK (parent_id IS DISTINCT FROM id)
);

CREATE INDEX channels_parent_idx ON channels (parent_id, position);
CREATE INDEX channels_temporary_idx ON channels (created_at) WHERE is_temporary;
CREATE UNIQUE INDEX channels_single_afk_idx ON channels ((true)) WHERE is_afk;

CREATE TRIGGER channels_touch BEFORE UPDATE ON channels
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

-- Prevent cycles in the channel tree and enforce the nesting rules:
-- categories are roots, everything else may hang below a category or below
-- another non-category channel (sub-channels), up to a depth of 8.
CREATE FUNCTION helium_channels_check_tree() RETURNS trigger
    LANGUAGE plpgsql AS
$$
DECLARE
    depth   integer := 0;
    cursor_ uuid := NEW.parent_id;
    p_kind  text;
BEGIN
    IF NEW.parent_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT kind INTO p_kind FROM channels WHERE id = NEW.parent_id;
    IF p_kind IS NULL THEN
        RAISE EXCEPTION 'parent channel % does not exist', NEW.parent_id USING ERRCODE = 'foreign_key_violation';
    END IF;
    WHILE cursor_ IS NOT NULL LOOP
        IF cursor_ = NEW.id THEN
            RAISE EXCEPTION 'channel hierarchy cycle detected' USING ERRCODE = 'check_violation';
        END IF;
        depth := depth + 1;
        IF depth > 8 THEN
            RAISE EXCEPTION 'channel hierarchy too deep' USING ERRCODE = 'check_violation';
        END IF;
        SELECT parent_id INTO cursor_ FROM channels WHERE id = cursor_;
    END LOOP;
    RETURN NEW;
END
$$;

CREATE TRIGGER channels_check_tree BEFORE INSERT OR UPDATE OF parent_id ON channels
    FOR EACH ROW EXECUTE FUNCTION helium_channels_check_tree();

-- Per-channel permission overwrites for a role or a single user.
-- Effective = (base | allow_roles) & ~deny_roles, then user allow/deny.
CREATE TABLE channel_permission_overwrites (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    channel_id uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    role_id    uuid        NULL REFERENCES roles (id) ON DELETE CASCADE,
    user_id    uuid        NULL REFERENCES users (id) ON DELETE CASCADE,
    allow_bits bigint      NOT NULL DEFAULT 0 CHECK (allow_bits >= 0),
    deny_bits  bigint      NOT NULL DEFAULT 0 CHECK (deny_bits >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT overwrites_one_target CHECK (num_nonnulls(role_id, user_id) = 1),
    CONSTRAINT overwrites_disjoint CHECK ((allow_bits & deny_bits) = 0)
);

CREATE UNIQUE INDEX overwrites_channel_role_idx ON channel_permission_overwrites (channel_id, role_id) WHERE role_id IS NOT NULL;
CREATE UNIQUE INDEX overwrites_channel_user_idx ON channel_permission_overwrites (channel_id, user_id) WHERE user_id IS NOT NULL;

CREATE TRIGGER overwrites_touch BEFORE UPDATE ON channel_permission_overwrites
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

-- ---------------------------------------------------------------------------
-- Direct messages and P2P calls
-- ---------------------------------------------------------------------------

CREATE TABLE dm_conversations (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    -- The two participants, stored in canonical order.
    user_low_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_high_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_message_at timestamptz NULL,
    CONSTRAINT dm_canonical_order CHECK (user_low_id < user_high_id),
    UNIQUE (user_low_id, user_high_id)
);

CREATE INDEX dm_conversations_high_idx ON dm_conversations (user_high_id);

CREATE TABLE calls (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    dm_id       uuid        NULL REFERENCES dm_conversations (id) ON DELETE SET NULL,
    caller_id   uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    callee_id   uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    with_video  boolean     NOT NULL DEFAULT false,
    status      text        NOT NULL DEFAULT 'ringing'
        CHECK (status IN ('ringing', 'active', 'ended', 'missed', 'declined', 'failed')),
    -- 'p2p' if ICE selected a host/srflx pair, 'relay' if TURN was used.
    transport   text        NULL CHECK (transport IN ('p2p', 'relay')),
    started_at  timestamptz NOT NULL DEFAULT now(),
    answered_at timestamptz NULL,
    ended_at    timestamptz NULL,
    end_reason  text        NULL CHECK (char_length(end_reason) <= 64)
);

CREATE INDEX calls_caller_idx ON calls (caller_id, started_at DESC);
CREATE INDEX calls_callee_idx ON calls (callee_id, started_at DESC);

-- ---------------------------------------------------------------------------
-- Messages
-- ---------------------------------------------------------------------------

CREATE TABLE messages (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    channel_id         uuid        NULL REFERENCES channels (id) ON DELETE CASCADE,
    dm_id              uuid        NULL REFERENCES dm_conversations (id) ON DELETE CASCADE,
    author_id          uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    kind               text        NOT NULL DEFAULT 'default' CHECK (kind IN ('default', 'system', 'call')),
    content            text        NOT NULL DEFAULT '' CHECK (char_length(content) <= 4000),
    reply_to_id        uuid        NULL REFERENCES messages (id) ON DELETE SET NULL,
    mentions_everyone  boolean     NOT NULL DEFAULT false,
    created_at         timestamptz NOT NULL DEFAULT now(),
    edited_at          timestamptz NULL,
    deleted_at         timestamptz NULL,
    deleted_by         uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    search_vector      tsvector    GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED,
    CONSTRAINT messages_one_target CHECK (num_nonnulls(channel_id, dm_id) = 1)
);

CREATE INDEX messages_channel_idx ON messages (channel_id, id DESC) WHERE channel_id IS NOT NULL;
CREATE INDEX messages_dm_idx ON messages (dm_id, id DESC) WHERE dm_id IS NOT NULL;
CREATE INDEX messages_author_idx ON messages (author_id, created_at DESC);
CREATE INDEX messages_created_at_idx ON messages (created_at);
CREATE INDEX messages_search_idx ON messages USING gin (search_vector);
CREATE INDEX messages_reply_idx ON messages (reply_to_id) WHERE reply_to_id IS NOT NULL;

CREATE TABLE message_mentions (
    message_id uuid NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (message_id, user_id)
);

CREATE INDEX message_mentions_user_idx ON message_mentions (user_id, message_id DESC);

CREATE TABLE message_attachments (
    message_id uuid     NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    file_id    uuid     NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    position   smallint NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 9),
    PRIMARY KEY (message_id, file_id),
    UNIQUE (message_id, position)
);

CREATE INDEX message_attachments_file_idx ON message_attachments (file_id);

-- Privacy-preserving link previews: fetched by the server-side proxy only,
-- images are re-hosted as files so clients never contact third parties.
CREATE TABLE link_previews (
    url_hash      bytea       PRIMARY KEY CHECK (octet_length(url_hash) = 32),
    url           text        NOT NULL CHECK (char_length(url) <= 2048),
    status        text        NOT NULL CHECK (status IN ('ok', 'no_metadata', 'blocked', 'error')),
    title         text        NULL CHECK (char_length(title) <= 300),
    description   text        NULL CHECK (char_length(description) <= 1000),
    site_name     text        NULL CHECK (char_length(site_name) <= 100),
    image_file_id uuid        NULL REFERENCES files (id) ON DELETE SET NULL,
    fetched_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);

CREATE INDEX link_previews_expires_idx ON link_previews (expires_at);

CREATE TABLE message_link_previews (
    message_id uuid     NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    url_hash   bytea    NOT NULL REFERENCES link_previews (url_hash) ON DELETE CASCADE,
    position   smallint NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 4),
    PRIMARY KEY (message_id, url_hash)
);

CREATE INDEX message_link_previews_hash_idx ON message_link_previews (url_hash);

-- Unread tracking per user and conversation.
CREATE TABLE read_states (
    user_id              uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    channel_id           uuid        NULL REFERENCES channels (id) ON DELETE CASCADE,
    dm_id                uuid        NULL REFERENCES dm_conversations (id) ON DELETE CASCADE,
    last_read_message_id uuid        NULL,
    mention_count        integer     NOT NULL DEFAULT 0 CHECK (mention_count >= 0),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT read_states_one_target CHECK (num_nonnulls(channel_id, dm_id) = 1)
);

CREATE UNIQUE INDEX read_states_channel_idx ON read_states (user_id, channel_id) WHERE channel_id IS NOT NULL;
CREATE UNIQUE INDEX read_states_dm_idx ON read_states (user_id, dm_id) WHERE dm_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Moderation
-- ---------------------------------------------------------------------------

CREATE TABLE bans (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NULL REFERENCES users (id) ON DELETE CASCADE,
    ip_range   cidr        NULL,
    reason     text        NULL CHECK (char_length(reason) <= 512),
    created_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- NULL = permanent ban.
    expires_at timestamptz NULL,
    revoked_at timestamptz NULL,
    revoked_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT bans_has_target CHECK (num_nonnulls(user_id, ip_range) >= 1),
    CONSTRAINT bans_expiry_after_creation CHECK (expires_at IS NULL OR expires_at > created_at)
);

CREATE INDEX bans_user_active_idx ON bans (user_id) WHERE revoked_at IS NULL AND user_id IS NOT NULL;
CREATE INDEX bans_ip_active_idx ON bans USING gist (ip_range inet_ops) WHERE revoked_at IS NULL AND ip_range IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Per-user preferences
-- ---------------------------------------------------------------------------

CREATE TABLE user_settings (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    -- Client preferences (PTT binding, VAD threshold, sound pack, theme, ...).
    -- Validated against a JSON schema by the backend.
    settings   jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(settings) = 'object' AND pg_column_size(settings) <= 16384),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER user_settings_touch BEFORE UPDATE ON user_settings
    FOR EACH ROW EXECUTE FUNCTION helium_touch_updated_at();

CREATE TABLE user_volume_overrides (
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_user_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- Local playback volume in percent (0..200).
    volume         smallint    NOT NULL CHECK (volume BETWEEN 0 AND 200),
    locally_muted  boolean     NOT NULL DEFAULT false,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, target_user_id),
    CHECK (user_id <> target_user_id)
);

CREATE TABLE push_subscriptions (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    session_id      uuid        NULL REFERENCES sessions (id) ON DELETE CASCADE,
    endpoint        text        NOT NULL UNIQUE CHECK (endpoint ~ '^https://' AND char_length(endpoint) <= 2048),
    p256dh          bytea       NOT NULL CHECK (octet_length(p256dh) = 65),
    auth_secret     bytea       NOT NULL CHECK (octet_length(auth_secret) = 16),
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_success_at timestamptz NULL,
    failure_count   integer     NOT NULL DEFAULT 0 CHECK (failure_count >= 0)
);

CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (user_id);

-- ---------------------------------------------------------------------------
-- Tamper-evident, append-only audit log
-- ---------------------------------------------------------------------------

CREATE TABLE audit_log (
    id             bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- No foreign keys: entries must survive deletion of the referenced rows.
    actor_id       uuid        NULL,
    actor_username text        NULL CHECK (char_length(actor_username) <= 64),
    actor_ip       inet        NULL,
    user_agent     text        NULL CHECK (char_length(user_agent) <= 512),
    action         text        NOT NULL CHECK (action ~ '^[a-z_]+(\.[a-z_]+)+$' AND char_length(action) <= 64),
    outcome        text        NOT NULL DEFAULT 'success' CHECK (outcome IN ('success', 'failure', 'denied')),
    target_type    text        NULL CHECK (char_length(target_type) <= 32),
    target_id      text        NULL CHECK (char_length(target_id) <= 128),
    metadata       jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object' AND pg_column_size(metadata) <= 16384),
    prev_hash      bytea       NOT NULL,
    hash           bytea       NOT NULL
);

CREATE INDEX audit_log_occurred_idx ON audit_log (occurred_at DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, occurred_at DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX audit_log_action_idx ON audit_log (action, occurred_at DESC);
CREATE INDEX audit_log_target_idx ON audit_log (target_type, target_id) WHERE target_id IS NOT NULL;
CREATE INDEX audit_log_actor_ip_idx ON audit_log USING gist (actor_ip inet_ops) WHERE actor_ip IS NOT NULL;
CREATE INDEX audit_log_metadata_idx ON audit_log USING gin (metadata jsonb_path_ops);

-- Canonical serialisation of an audit row used for the hash chain.
CREATE FUNCTION helium_audit_canonical(r audit_log) RETURNS text
    LANGUAGE sql IMMUTABLE AS
$$
SELECT concat_ws(E'\x1f',
                 r.id::text,
                 to_char(r.occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
                 coalesce(r.actor_id::text, ''),
                 coalesce(r.actor_username, ''),
                 coalesce(host(r.actor_ip), ''),
                 coalesce(r.user_agent, ''),
                 r.action,
                 r.outcome,
                 coalesce(r.target_type, ''),
                 coalesce(r.target_id, ''),
                 r.metadata::text)
$$;

-- Every row stores SHA-256(prev_hash || canonical(row)). Inserts are
-- serialised with a transaction-scoped advisory lock so the chain is linear.
CREATE FUNCTION helium_audit_chain() RETURNS trigger
    LANGUAGE plpgsql AS
$$
DECLARE
    last_hash bytea;
BEGIN
    PERFORM pg_advisory_xact_lock(7212345601);
    NEW.occurred_at := clock_timestamp();
    SELECT hash INTO last_hash FROM audit_log ORDER BY id DESC LIMIT 1;
    NEW.prev_hash := coalesce(last_hash, '\x0000000000000000000000000000000000000000000000000000000000000000'::bytea);
    NEW.hash := sha256(NEW.prev_hash || convert_to(helium_audit_canonical(NEW), 'UTF8'));
    RETURN NEW;
END
$$;

CREATE TRIGGER audit_log_chain BEFORE INSERT ON audit_log
    FOR EACH ROW EXECUTE FUNCTION helium_audit_chain();

CREATE FUNCTION helium_audit_immutable() RETURNS trigger
    LANGUAGE plpgsql AS
$$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only (% rejected)', TG_OP USING ERRCODE = 'insufficient_privilege';
END
$$;

CREATE TRIGGER audit_log_no_update BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION helium_audit_immutable();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION helium_audit_immutable();

-- Verifies the whole chain. Returns the id of the first inconsistent row, or
-- NULL if the chain is intact. Used by the admin panel's integrity check.
CREATE FUNCTION helium_audit_verify() RETURNS bigint
    LANGUAGE plpgsql STABLE AS
$$
DECLARE
    r        audit_log;
    expected bytea := '\x0000000000000000000000000000000000000000000000000000000000000000'::bytea;
BEGIN
    FOR r IN SELECT * FROM audit_log ORDER BY id LOOP
        IF r.prev_hash <> expected
           OR r.hash <> sha256(r.prev_hash || convert_to(helium_audit_canonical(r), 'UTF8')) THEN
            RETURN r.id;
        END IF;
        expected := r.hash;
    END LOOP;
    RETURN NULL;
END
$$;

-- ---------------------------------------------------------------------------
-- Privileges for the application role
-- ---------------------------------------------------------------------------

REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO helium_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO helium_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO helium_app;
GRANT EXECUTE ON FUNCTION helium_audit_verify() TO helium_app;

-- The application may only append to and read the audit log.
REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM helium_app;

-- Tables created by later migrations (run by the same owner) inherit DML grants.
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO helium_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO helium_app;

-- The migration bookkeeping table is read-only for the application.
DO $$
BEGIN
    IF to_regclass('public.schema_migrations') IS NOT NULL THEN
        REVOKE ALL ON public.schema_migrations FROM helium_app;
        GRANT SELECT ON public.schema_migrations TO helium_app;
    END IF;
END
$$;

COMMIT;
