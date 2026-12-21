package store

import (
	"context"
	"time"
)

// TLSCertificate is a certificate for one host name (migration 000021).
type TLSCertificate struct {
	Domain    string
	Source    string
	ChainPEM  string
	KeySealed []byte
	Issuer    string
	NotBefore time.Time
	NotAfter  time.Time
	CreatedBy *string
	CreatedAt time.Time
}

const tlsCertificateColumns = `domain, source, chain_pem, key_sealed, issuer, not_before, not_after, created_by::text, created_at`

func scanTLSCertificate(row interface{ Scan(...any) error }) (*TLSCertificate, error) {
	var c TLSCertificate
	err := row.Scan(&c.Domain, &c.Source, &c.ChainPEM, &c.KeySealed, &c.Issuer, &c.NotBefore, &c.NotAfter, &c.CreatedBy, &c.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

// GetTLSCertificate returns the certificate for domain.
func (s *Store) GetTLSCertificate(ctx context.Context, domain string) (*TLSCertificate, error) {
	return scanTLSCertificate(s.q.QueryRow(ctx, `SELECT `+tlsCertificateColumns+` FROM tls_certificates WHERE domain = $1`, domain))
}

// ListTLSCertificates returns all stored certificates, newest first.
func (s *Store) ListTLSCertificates(ctx context.Context) ([]*TLSCertificate, error) {
	rows, err := s.q.Query(ctx, `SELECT `+tlsCertificateColumns+` FROM tls_certificates ORDER BY created_at DESC, domain`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []*TLSCertificate
	for rows.Next() {
		c, err := scanTLSCertificate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, mapErr(rows.Err())
}

// PutTLSCertificate stores (or replaces) the certificate of c.Domain.
func (s *Store) PutTLSCertificate(ctx context.Context, c *TLSCertificate) error {
	_, err := s.exec(ctx, `
		INSERT INTO tls_certificates (domain, source, chain_pem, key_sealed, issuer, not_before, not_after, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (domain) DO UPDATE SET source = EXCLUDED.source, chain_pem = EXCLUDED.chain_pem,
			key_sealed = EXCLUDED.key_sealed, issuer = EXCLUDED.issuer, not_before = EXCLUDED.not_before,
			not_after = EXCLUDED.not_after, created_by = EXCLUDED.created_by, created_at = now()`,
		c.Domain, c.Source, c.ChainPEM, c.KeySealed, c.Issuer, c.NotBefore, c.NotAfter, c.CreatedBy)
	return err
}

// DeleteTLSCertificate removes the certificate of domain.
func (s *Store) DeleteTLSCertificate(ctx context.Context, domain string) error {
	return s.execOne(ctx, `DELETE FROM tls_certificates WHERE domain = $1`, domain)
}

// DeleteExpiredTLSCertificates removes expired certificates of other host
// names than keep and returns their domains.
func (s *Store) DeleteExpiredTLSCertificates(ctx context.Context, keep string, now time.Time) ([]string, error) {
	rows, err := s.q.Query(ctx, `DELETE FROM tls_certificates WHERE domain <> $1 AND not_after < $2 RETURNING domain`, keep, now)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// DomainImpact counts what a domain change affects.
type DomainImpact struct {
	// Passkeys are bound to the domain and stop working.
	Passkeys     int `json:"passkeys"`
	PasskeyUsers int `json:"passkey_users"`
	// FederationPeers learn the new address with the next sync.
	FederationPeers int `json:"federation_peers"`
	// Webhooks: their URLs change.
	Webhooks int `json:"webhooks"`
	// PushDevices: the apps must be pointed to the new address.
	PushDevices int `json:"push_devices"`
}

// CountDomainImpact counts passkeys, connected servers, webhooks and app
// devices.
func (s *Store) CountDomainImpact(ctx context.Context) (*DomainImpact, error) {
	var d DomainImpact
	err := s.q.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM webauthn_credentials),
		       (SELECT count(DISTINCT user_id) FROM webauthn_credentials),
		       (SELECT count(*) FROM federation_peers),
		       (SELECT count(*) FROM webhooks),
		       (SELECT count(*) FROM push_devices)`).Scan(&d.Passkeys, &d.PasskeyUsers, &d.FederationPeers, &d.Webhooks, &d.PushDevices)
	return &d, mapErr(err)
}
