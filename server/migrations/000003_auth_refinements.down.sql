-- Reverts migration 000003.
BEGIN;

UPDATE sessions SET revoked_reason = 'admin' WHERE revoked_reason = 'mfa_reset';
UPDATE sessions SET revoked_reason = 'account_disabled' WHERE revoked_reason = 'guest_expired';
ALTER TABLE sessions DROP CONSTRAINT sessions_revoked_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoked_reason_check CHECK (revoked_reason IN
    ('logout', 'logout_all', 'admin', 'password_change', 'token_reuse', 'expired', 'account_disabled', 'banned'));

ALTER TABLE webauthn_credentials
    DROP COLUMN IF EXISTS clone_warning,
    DROP COLUMN IF EXISTS credential;

COMMIT;
