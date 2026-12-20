-- Reverts migration 000018: server icon and dashboard banners. The icon and
-- banner files are marked deleted so the file worker removes their blobs.

BEGIN;

DROP TABLE IF EXISTS dashboard_banners;
DELETE FROM server_settings WHERE key IN ('server.icon_file_id', 'dashboard.banner_interval_seconds');
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose IN ('server_icon', 'banner');

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound', 'recording'));

COMMIT;
