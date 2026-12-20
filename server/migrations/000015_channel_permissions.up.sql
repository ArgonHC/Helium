-- Helium database schema, migration 000015: "everyone" channel overwrites.
--
-- A permission overwrite without role and user applies to every member of
-- the server, whatever roles they have. It is evaluated before the role and
-- user overwrites of the same channel, so a private channel or category is
-- "everyone: deny VIEW_CHANNEL" plus "role X: allow VIEW_CHANNEL". Roles
-- that are created later stay locked out until they are allowed explicitly.

BEGIN;

ALTER TABLE channel_permission_overwrites DROP CONSTRAINT overwrites_one_target;
ALTER TABLE channel_permission_overwrites ADD CONSTRAINT overwrites_one_target
    CHECK (num_nonnulls(role_id, user_id) <= 1);

CREATE UNIQUE INDEX overwrites_channel_everyone_idx ON channel_permission_overwrites (channel_id)
    WHERE role_id IS NULL AND user_id IS NULL;

COMMIT;
