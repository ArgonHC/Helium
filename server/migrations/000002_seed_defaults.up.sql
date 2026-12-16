-- Helium database schema, migration 000002: system roles and default settings.
--
-- Permission bits (keep in sync with server/internal/rbac/permissions.go and
-- docs/architecture.md, section "RBAC"):
--    0 ADMINISTRATOR          11 MUTE_MEMBERS           22 SCREEN_SHARE
--    1 MANAGE_SERVER          12 DEAFEN_MEMBERS         23 SEND_MESSAGES
--    2 MANAGE_ROLES           13 MOVE_MEMBERS           24 ATTACH_FILES
--    3 MANAGE_CHANNELS        14 MANAGE_MESSAGES        25 EMBED_LINKS
--    4 MANAGE_USERS           15 PRIORITY_SPEAKER       26 MENTION_EVERYONE
--    5 VIEW_AUDIT_LOG         16 BYPASS_CHANNEL_LIMITS  27 CREATE_TEMP_CHANNELS
--    6 MANAGE_INVITES         17 VIEW_CHANNEL           28 DIRECT_MESSAGES
--    7 MANAGE_UPDATES         18 CONNECT                29 P2P_CALLS
--    8 MANAGE_BACKUPS         19 SPEAK                  30 CHANGE_NICKNAME
--    9 KICK_MEMBERS           20 USE_VOICE_ACTIVITY
--   10 BAN_MEMBERS            21 VIDEO

BEGIN;

INSERT INTO roles (name, system_key, description, position, color, hoist, permissions) VALUES
    ('Administrator', 'administrator',
     'Full access to server configuration, updates, roles, users and audit logs.',
     1000, 15158332, true,
     -- All defined bits (0..30).
     (1::bigint << 31) - 1),
    ('Moderator', 'moderator',
     'Kick, ban, server-mute, move users, delete messages, priority speaker.',
     500, 3447003, true,
       (1::bigint << 9)   -- KICK_MEMBERS
     | (1::bigint << 10)  -- BAN_MEMBERS
     | (1::bigint << 11)  -- MUTE_MEMBERS
     | (1::bigint << 12)  -- DEAFEN_MEMBERS
     | (1::bigint << 13)  -- MOVE_MEMBERS
     | (1::bigint << 14)  -- MANAGE_MESSAGES
     | (1::bigint << 15)  -- PRIORITY_SPEAKER
     | (1::bigint << 16)  -- BYPASS_CHANNEL_LIMITS
     | (1::bigint << 17)  -- VIEW_CHANNEL
     | (1::bigint << 18)  -- CONNECT
     | (1::bigint << 19)  -- SPEAK
     | (1::bigint << 20)  -- USE_VOICE_ACTIVITY
     | (1::bigint << 21)  -- VIDEO
     | (1::bigint << 22)  -- SCREEN_SHARE
     | (1::bigint << 23)  -- SEND_MESSAGES
     | (1::bigint << 24)  -- ATTACH_FILES
     | (1::bigint << 25)  -- EMBED_LINKS
     | (1::bigint << 26)  -- MENTION_EVERYONE
     | (1::bigint << 27)  -- CREATE_TEMP_CHANNELS
     | (1::bigint << 28)  -- DIRECT_MESSAGES
     | (1::bigint << 29)  -- P2P_CALLS
     | (1::bigint << 30)),-- CHANGE_NICKNAME
    ('User', 'user',
     'Regular member: voice, video, screen share, chat, uploads, temporary channels.',
     100, NULL, false,
       (1::bigint << 17)  -- VIEW_CHANNEL
     | (1::bigint << 18)  -- CONNECT
     | (1::bigint << 19)  -- SPEAK
     | (1::bigint << 20)  -- USE_VOICE_ACTIVITY
     | (1::bigint << 21)  -- VIDEO
     | (1::bigint << 22)  -- SCREEN_SHARE
     | (1::bigint << 23)  -- SEND_MESSAGES
     | (1::bigint << 24)  -- ATTACH_FILES
     | (1::bigint << 25)  -- EMBED_LINKS
     | (1::bigint << 27)  -- CREATE_TEMP_CHANNELS
     | (1::bigint << 28)  -- DIRECT_MESSAGES
     | (1::bigint << 29)  -- P2P_CALLS
     | (1::bigint << 30)),-- CHANGE_NICKNAME
    ('Guest', 'guest',
     'Restricted, usually temporary account: no uploads, no DMs, no temporary channels.',
     10, 9807270, false,
       (1::bigint << 17)  -- VIEW_CHANNEL
     | (1::bigint << 18)  -- CONNECT
     | (1::bigint << 19)  -- SPEAK
     | (1::bigint << 20)  -- USE_VOICE_ACTIVITY
     | (1::bigint << 23));-- SEND_MESSAGES

-- Runtime settings. Values from the environment are applied on first start
-- only; afterwards the admin panel (this table) is authoritative.
INSERT INTO server_settings (key, value) VALUES
    ('server.name',                       '"Helium"'),
    ('server.description',               '""'),
    ('server.default_locale',             '"en"'),
    ('registration.mode',                 '"invite"'),          -- closed | invite | open
    ('registration.require_approval',     'true'),
    ('registration.default_role',         '"user"'),
    ('security.mfa_required_for_admins',  'true'),
    ('security.mfa_required_for_all',     'false'),
    ('security.passkeys_enabled',         'true'),
    ('security.password_min_length',      '12'),
    ('security.session_ttl_hours',        '720'),
    ('security.session_idle_timeout_hours','168'),
    ('security.ban_ip_on_ban',            'false'),
    ('guests.default_ttl_hours',          '24'),
    ('uploads.enabled',                   'true'),
    ('uploads.max_file_bytes',            '104857600'),
    ('uploads.user_quota_bytes',          '1073741824'),
    ('uploads.server_quota_bytes',        '53687091200'),
    ('uploads.encrypt_at_rest',           'false'),
    ('uploads.virus_scan',                'false'),
    ('uploads.blocked_mime_types',        '["application/x-msdownload","application/x-dosexec","application/x-sh","text/html","image/svg+xml"]'),
    ('retention.message_days',            '0'),                 -- 0 = keep forever
    ('retention.file_days',               '0'),
    ('link_previews.enabled',             'false'),
    ('voice.default_bitrate',             '64000'),
    ('voice.max_bitrate',                 '320000'),
    ('voice.active_speakers',             '3'),                 -- forwarded audio streams (3..5)
    ('voice.afk_channel_id',              'null'),
    ('voice.afk_timeout_minutes',         '15'),
    ('voice.temp_channels_enabled',       'true'),
    ('voice.max_temp_channels_per_user',  '1'),
    ('video.max_bitrate',                 '2500000'),
    ('video.screen_share_max_fps',        '30'),
    ('updates.check_enabled',             'true'),
    ('updates.check_interval_hours',      '6'),
    ('updates.state',                     '{}');

COMMIT;
