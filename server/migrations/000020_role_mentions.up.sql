-- Helium database schema, migration 000020: role mentions.
--
-- Messages mention roles as <@&role-id>. The roles a message really
-- mentions (the author was allowed to) are kept with the message, so
-- clients highlight it for the members of these roles. Members are not
-- listed per message: their mention counters are raised when the message
-- is sent. Ids of deleted roles stay and are ignored.

BEGIN;

ALTER TABLE messages ADD COLUMN mention_roles uuid[] NOT NULL DEFAULT '{}';

COMMIT;
