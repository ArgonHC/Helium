BEGIN;

DELETE FROM server_settings WHERE key = 'federation.server_id';

UPDATE sessions SET revoked_reason = 'admin' WHERE revoked_reason = 'federation';
ALTER TABLE sessions DROP CONSTRAINT sessions_revoked_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoked_reason_check CHECK (revoked_reason IN
    ('logout', 'logout_all', 'admin', 'password_change', 'token_reuse', 'expired', 'account_disabled',
     'banned', 'mfa_reset', 'guest_expired'));

DELETE FROM sessions WHERE auth_method = 'federation';
ALTER TABLE sessions DROP CONSTRAINT sessions_auth_method_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_auth_method_check CHECK (auth_method IN ('password', 'passkey', 'oidc'));

DROP INDEX IF EXISTS users_home_identity_idx;
ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_home_consistent,
    DROP COLUMN IF EXISTS home_user_id,
    DROP COLUMN IF EXISTS home_server_id;

DROP TABLE IF EXISTS federation_peers;

COMMIT;
