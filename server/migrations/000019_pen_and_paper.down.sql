-- Reverts migration 000019: the Pen & Paper app. Map images are marked
-- deleted so the file worker removes their blobs; dice roll messages keep
-- their text.

BEGIN;

DROP TABLE IF EXISTS pnp_secret_rolls;
DROP TABLE IF EXISTS pnp_tables;
DROP TABLE IF EXISTS pnp_characters;
DELETE FROM apps WHERE id = 'pen-and-paper';
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose = 'pnp_map';

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound', 'recording',
                       'server_icon', 'banner'));

ALTER TABLE messages
    DROP CONSTRAINT messages_app_data_pair,
    DROP COLUMN app_data,
    DROP COLUMN app_id;

COMMIT;
