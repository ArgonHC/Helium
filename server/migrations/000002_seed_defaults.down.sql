-- Reverts migration 000002.
BEGIN;

DELETE FROM server_settings;
DELETE FROM roles WHERE system_key IS NOT NULL;

COMMIT;
