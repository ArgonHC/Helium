-- Reverts migration 000005: drops message reactions and profile social links.

BEGIN;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_social_links_object,
    DROP COLUMN IF EXISTS social_links;

DROP TABLE IF EXISTS message_reactions;

COMMIT;
