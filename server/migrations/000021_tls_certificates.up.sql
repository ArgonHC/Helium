-- Helium database schema, migration 000021: TLS certificates.
--
-- The Helium server manages the HTTPS certificates itself (Let's Encrypt,
-- its own local CA or a certificate uploaded by an administrator) and hands
-- them to Caddy during the TLS handshake (GET /internal/tls/certificate on
-- the internal listener). There is one row per host name: the current
-- domain, a new domain that is being prepared in the admin panel and the
-- previous domain, which keeps working until its certificate expires so
-- that old links are redirected.

BEGIN;

CREATE TABLE tls_certificates (
    domain     text        PRIMARY KEY CHECK (char_length(domain) BETWEEN 1 AND 253 AND domain = lower(domain)),
    source     text        NOT NULL CHECK (source IN ('letsencrypt', 'self_signed', 'custom')),
    -- PEM: the leaf certificate followed by its intermediates.
    chain_pem  text        NOT NULL CHECK (char_length(chain_pem) <= 65536),
    -- PKCS #8 private key, sealed with AES-256-GCM (keys purpose
    -- helium/v1/tls-keys, additional data = domain).
    key_sealed bytea       NOT NULL,
    issuer     text        NOT NULL CHECK (char_length(issuer) <= 512),
    not_before timestamptz NOT NULL,
    not_after  timestamptz NOT NULL,
    created_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

COMMIT;
