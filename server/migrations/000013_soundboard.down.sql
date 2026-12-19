-- Reverts migration 000013: the Soundboard app. Its sound files are marked
-- deleted so the file worker removes their blobs.

BEGIN;

DROP TABLE IF EXISTS soundboard_sounds;
DELETE FROM apps WHERE id = 'soundboard';
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose = 'sound';

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media'));

COMMIT;
