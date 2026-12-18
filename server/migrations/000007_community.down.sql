-- Reverts migration 000007: custom emojis, timeouts, events and the word
-- filter settings. Emoji files are marked deleted so the file worker
-- removes their blobs.

BEGIN;

DELETE FROM server_settings WHERE key IN ('moderation.word_filter_enabled', 'moderation.blocked_words');

DROP TABLE IF EXISTS event_rsvps;
DROP TABLE IF EXISTS events;

DROP INDEX IF EXISTS users_timeout_idx;
ALTER TABLE users DROP COLUMN IF EXISTS timeout_until;

DROP TABLE IF EXISTS custom_emojis;
DELETE FROM message_reactions WHERE emoji LIKE 'c:%';
UPDATE files SET purpose = 'system', deleted_at = COALESCE(deleted_at, now()) WHERE purpose = 'emoji';

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system'));

COMMIT;
