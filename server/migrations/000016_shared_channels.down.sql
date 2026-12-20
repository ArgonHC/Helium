BEGIN;

DROP TRIGGER IF EXISTS message_reactions_share_seq ON message_reactions;
DROP FUNCTION IF EXISTS helium_reaction_share_seq();
DROP TRIGGER IF EXISTS messages_share_seq ON messages;
DROP FUNCTION IF EXISTS helium_message_share_seq();
DROP INDEX IF EXISTS messages_share_seq_idx;
ALTER TABLE messages DROP COLUMN IF EXISTS share_seq;
DROP SEQUENCE IF EXISTS message_share_seq;

DROP TABLE IF EXISTS federation_files;
DROP TABLE IF EXISTS channel_links;
DROP TABLE IF EXISTS channel_shares;

-- Accounts known only from shared channels have no way to sign in.
UPDATE users SET account_status = 'disabled' WHERE account_status = 'remote';
ALTER TABLE users DROP COLUMN IF EXISTS remote_avatar_sha256;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_remote_has_home;
ALTER TABLE users DROP CONSTRAINT users_account_status_check;
ALTER TABLE users ADD CONSTRAINT users_account_status_check
    CHECK (account_status IN ('pending_approval', 'active', 'disabled'));

COMMIT;
