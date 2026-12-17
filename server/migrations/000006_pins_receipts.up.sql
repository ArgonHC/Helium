-- Helium database schema, migration 000006: pinned messages and read
-- receipts in direct messages.
--
-- A pinned message keeps the time and the user who pinned it. Read receipts
-- are on by default; a user who turns them off neither shares nor sees them.

BEGIN;

ALTER TABLE messages
    ADD COLUMN pinned_at timestamptz NULL,
    ADD COLUMN pinned_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL;

CREATE INDEX messages_channel_pins_idx ON messages (channel_id, pinned_at DESC) WHERE pinned_at IS NOT NULL AND channel_id IS NOT NULL;
CREATE INDEX messages_dm_pins_idx ON messages (dm_id, pinned_at DESC) WHERE pinned_at IS NOT NULL AND dm_id IS NOT NULL;

ALTER TABLE users ADD COLUMN read_receipts boolean NOT NULL DEFAULT true;

COMMIT;
