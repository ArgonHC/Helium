-- Reverts migration 000020: role mentions. The <@&role-id> text stays in
-- the messages.

BEGIN;

ALTER TABLE messages DROP COLUMN IF EXISTS mention_roles;

COMMIT;
