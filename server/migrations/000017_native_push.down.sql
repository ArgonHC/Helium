-- Reverts migration 000015: push to the mobile apps.

BEGIN;

DROP TABLE IF EXISTS push_devices;

COMMIT;
