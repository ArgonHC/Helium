-- Reverts migration 000021: TLS certificates. Caddy of an older version
-- obtains its own certificates again.

BEGIN;

DROP TABLE IF EXISTS tls_certificates;

COMMIT;
