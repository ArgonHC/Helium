-- Helium database schema, migration 000004: default channels.
--
-- A fresh installation starts with one text channel and one voice channel so
-- that the first users can chat and talk before an administrator has set up
-- the channel structure. Installations that already have channels are left
-- untouched.

BEGIN;

INSERT INTO channels (kind, name, topic, position)
SELECT v.kind, v.name, v.topic, v.position
FROM (VALUES
        ('text',  'general', 'General discussion', 0),
        ('voice', 'Lounge',  NULL,                 1)
     ) AS v (kind, name, topic, position)
WHERE NOT EXISTS (SELECT 1 FROM channels);

COMMIT;
