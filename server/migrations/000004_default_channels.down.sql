-- Reverts migration 000004: removes the default channels if they are still
-- the untouched seed rows (no creator, no messages).

BEGIN;

DELETE FROM channels c
WHERE c.created_by IS NULL
  AND NOT c.is_temporary
  AND c.parent_id IS NULL
  AND ((c.kind = 'text' AND c.name = 'general') OR (c.kind = 'voice' AND c.name = 'Lounge'))
  AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.channel_id = c.id);

COMMIT;
