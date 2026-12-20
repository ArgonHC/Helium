-- Reverts migration 000015: "everyone" channel overwrites are removed, so
-- channels that were private only through them become visible again.

BEGIN;

DELETE FROM channel_permission_overwrites WHERE role_id IS NULL AND user_id IS NULL;
DROP INDEX IF EXISTS overwrites_channel_everyone_idx;

ALTER TABLE channel_permission_overwrites DROP CONSTRAINT overwrites_one_target;
ALTER TABLE channel_permission_overwrites ADD CONSTRAINT overwrites_one_target
    CHECK (num_nonnulls(role_id, user_id) = 1);

COMMIT;
