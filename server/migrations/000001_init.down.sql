-- Reverts migration 000001. Destroys all Helium data. The cluster-wide role
-- "helium_app" is intentionally kept (it may be shared by other databases).
BEGIN;

ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM helium_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE USAGE, SELECT ON SEQUENCES FROM helium_app;

-- CASCADE also drops helium_audit_canonical(audit_log), which depends on the row type.
DROP TABLE IF EXISTS audit_log CASCADE;
DROP FUNCTION IF EXISTS helium_audit_verify();
DROP FUNCTION IF EXISTS helium_audit_immutable();
DROP FUNCTION IF EXISTS helium_audit_chain();

DROP TABLE IF EXISTS push_subscriptions;
DROP TABLE IF EXISTS user_volume_overrides;
DROP TABLE IF EXISTS user_settings;
DROP TABLE IF EXISTS bans;
DROP TABLE IF EXISTS read_states;
DROP TABLE IF EXISTS message_link_previews;
DROP TABLE IF EXISTS link_previews;
DROP TABLE IF EXISTS message_attachments;
DROP TABLE IF EXISTS message_mentions;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS calls;
DROP TABLE IF EXISTS dm_conversations;
DROP TABLE IF EXISTS channel_permission_overwrites;
DROP TABLE IF EXISTS channels;
DROP FUNCTION IF EXISTS helium_channels_check_tree();
ALTER TABLE IF EXISTS users DROP CONSTRAINT IF EXISTS users_invite_fk;
DROP TABLE IF EXISTS invite_uses;
DROP TABLE IF EXISTS invites;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS oidc_identities;
DROP TABLE IF EXISTS webauthn_credentials;
DROP TABLE IF EXISTS mfa_recovery_codes;
DROP TABLE IF EXISTS user_roles;
ALTER TABLE IF EXISTS files DROP CONSTRAINT IF EXISTS files_uploader_fk;
ALTER TABLE IF EXISTS server_settings DROP CONSTRAINT IF EXISTS server_settings_updated_by_fk;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS files;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS server_settings;
DROP FUNCTION IF EXISTS helium_touch_updated_at();

COMMIT;
