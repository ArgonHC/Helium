-- Helium database schema, migration 000003: authentication refinements.
--
-- 1. The WebAuthn library needs the complete credential record (flags,
--    attestation data, authenticator attachment) to validate assertions.
--    The indexed columns of 000001 stay for lookups and the admin UI.
-- 2. Additional session revocation reasons used by the backend.

BEGIN;

ALTER TABLE webauthn_credentials
    ADD COLUMN credential jsonb NOT NULL DEFAULT '{}'
        CHECK (jsonb_typeof(credential) = 'object' AND pg_column_size(credential) <= 65536),
    ADD COLUMN clone_warning boolean NOT NULL DEFAULT false;

ALTER TABLE sessions DROP CONSTRAINT sessions_revoked_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoked_reason_check CHECK (revoked_reason IN
    ('logout', 'logout_all', 'admin', 'password_change', 'token_reuse', 'expired', 'account_disabled',
     'banned', 'mfa_reset', 'guest_expired'));

COMMIT;
