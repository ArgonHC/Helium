-- Reverts migration 000014: the Podcaster app. Its recording files are
-- marked deleted so the file worker removes their blobs. Unfinished
-- recordings in <data dir>/recordings are not touched.

BEGIN;

DROP TABLE IF EXISTS podcaster_tracks;
DROP TABLE IF EXISTS podcaster_recordings;
DELETE FROM apps WHERE id = 'podcaster';
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose = 'recording';

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound'));

COMMIT;
