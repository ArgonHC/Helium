-- Reverts migration 000012: the WoW Forever app. Its images are marked
-- deleted so the file worker removes their blobs.

BEGIN;

DROP TABLE IF EXISTS wow_class_icons;
DROP TABLE IF EXISTS wow_characters;
DELETE FROM apps WHERE id = 'wow-forever';
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose = 'wow_media';

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji'));

COMMIT;
