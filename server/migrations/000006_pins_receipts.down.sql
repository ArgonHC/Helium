-- Reverts migration 000006: drops pinned messages and read receipt settings.

BEGIN;

ALTER TABLE users DROP COLUMN IF EXISTS read_receipts;

DROP INDEX IF EXISTS messages_dm_pins_idx;
DROP INDEX IF EXISTS messages_channel_pins_idx;

ALTER TABLE messages
    DROP COLUMN IF EXISTS pinned_by,
    DROP COLUMN IF EXISTS pinned_at;

COMMIT;
