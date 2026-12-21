package certs

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Errors returned to the admin panel.
var (
	ErrDomain = apperr.Invalid("domain", "Enter a host name (chat.example.com) or an IP address.")
	ErrSource = apperr.Invalid("source", "Choose Let's Encrypt, self-signed or an own certificate.")
	// ErrNotPublic: Let's Encrypt only certifies public DNS names.
	ErrNotPublic = apperr.New(http.StatusUnprocessableEntity, "tls_domain_not_public",
		"Let's Encrypt only issues certificates for public domain names. Use a self-signed certificate for IP addresses and local names.")
	ErrBusy = apperr.Conflict("tls_busy", "A certificate is being issued. Wait until it is finished.")
	// Own certificates.
	ErrCertificatePEM = apperr.New(http.StatusUnprocessableEntity, "tls_certificate_invalid",
		"The certificate could not be read. Paste the PEM text (-----BEGIN CERTIFICATE-----), the server certificate first, then the intermediates.")
	ErrKeyPEM = apperr.New(http.StatusUnprocessableEntity, "tls_key_invalid",
		"The private key could not be read. Paste an unencrypted PEM key (-----BEGIN PRIVATE KEY-----).")
	ErrKeyMismatch  = apperr.New(http.StatusUnprocessableEntity, "tls_key_mismatch", "The private key does not belong to the certificate.")
	ErrNameMismatch = apperr.New(http.StatusUnprocessableEntity, "tls_name_mismatch",
		"The certificate is not valid for this domain.")
	ErrExpired = apperr.New(http.StatusUnprocessableEntity, "tls_certificate_expired", "The certificate has expired or is not valid yet.")
)

// Job states.
const (
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// Steps of a Let's Encrypt job.
const (
	StepDNS       = "dns"
	StepProxy     = "proxy"
	StepAccount   = "account"
	StepChallenge = "challenge"
	StepFinalize  = "finalize"
)

// Problem is a failure with a stable code (translated by the admin page)
// and, for errors of the CA, its English detail.
type Problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

func (p *Problem) Error() string {
	if p.Detail == "" {
		return p.Code
	}
	return p.Code + ": " + p.Detail
}

// Warning is a hint next to a successful result.
type Warning struct {
	Code   string   `json:"code"`
	Values []string `json:"values,omitempty"`
}

// Job is a certificate request from the admin panel. Let's Encrypt jobs
// run in the background and are polled; the others finish at once.
type Job struct {
	ID          string           `json:"id"`
	Domain      string           `json:"domain"`
	Source      Source           `json:"source"`
	State       string           `json:"state"`
	Step        string           `json:"step,omitempty"`
	Error       *Problem         `json:"error,omitempty"`
	Warnings    []Warning        `json:"warnings,omitempty"`
	Certificate *CertificateInfo `json:"certificate,omitempty"`
	StartedAt   time.Time        `json:"started_at"`
	FinishedAt  *time.Time       `json:"finished_at,omitempty"`
}

// Job returns a copy of the last job (nil = none since the start).
func (m *Manager) Job() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil {
		return nil
	}
	j := *m.job
	j.Warnings = append([]Warning(nil), m.job.Warnings...)
	return &j
}

func (m *Manager) updateJob(fn func(j *Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil {
		fn(m.job)
	}
}

// IssueRequest asks for a certificate.
type IssueRequest struct {
	Domain string
	Source Source
	// CertificatePEM and KeyPEM of an own certificate (Source Custom).
	CertificatePEM string
	KeyPEM         string
	By             *string
}

// Issue obtains, creates or imports a certificate for req.Domain, which is
// the current domain or a new one that is prepared for a domain change.
// For the current domain the new certificate is served at once and its
// source is renewed from now on.
func (m *Manager) Issue(ctx context.Context, req IssueRequest) (*Job, error) {
	domain, err := NormalizeDomain(req.Domain)
	if err != nil {
		return nil, ErrDomain
	}
	if !req.Source.Valid() {
		return nil, ErrSource
	}
	if req.Source == LetsEncrypt && IsLocalName(domain) {
		return nil, ErrNotPublic
	}
	now := m.o.Now()
	job := &Job{ID: randomID(), Domain: domain, Source: req.Source, State: JobRunning, StartedAt: now}

	m.mu.Lock()
	if m.job != nil && m.job.State == JobRunning {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	m.job = job
	m.mu.Unlock()

	if req.Source == LetsEncrypt {
		job.Step = StepDNS
		go m.runACMEJob(job.ID, domain, req.By)
		return m.Job(), nil
	}

	var c *store.TLSCertificate
	var warnings []Warning
	if req.Source == SelfSigned {
		c, err = m.createSelfSigned(ctx, domain, req.By)
	} else {
		c, warnings, err = m.importCustom(ctx, domain, req.CertificatePEM, req.KeyPEM, req.By)
	}
	if err != nil {
		m.mu.Lock()
		m.job = nil
		m.mu.Unlock()
		return nil, err
	}
	m.finish(ctx, job.ID, c, warnings, nil, req.By)
	return m.Job(), nil
}

// finish records the result of a job.
func (m *Manager) finish(ctx context.Context, jobID string, c *store.TLSCertificate, warnings []Warning, problem *Problem, by *string) {
	var info *CertificateInfo
	if c != nil {
		if c.Domain == m.o.Domain {
			if err := m.setMode(ctx, Source(c.Source), by); err != nil {
				m.log.Warn("tls: storing source failed", "error", err)
			}
			m.saveRenewalState(ctx, &RenewalState{LastSuccess: ptrTime(m.o.Now())})
		}
		info, _ = m.info(c)
		m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.issued", Outcome: audit.Success, TargetType: "domain", TargetID: c.Domain,
			Metadata: map[string]any{"source": c.Source, "issuer": c.Issuer, "not_after": c.NotAfter}})
	}
	if problem != nil {
		m.log.Warn("tls: certificate request failed", "error", problem.Error())
	}
	now := m.o.Now()
	m.updateJob(func(j *Job) {
		if j.ID != jobID {
			return
		}
		j.FinishedAt = &now
		j.Warnings = append(j.Warnings, warnings...)
		j.Certificate = info
		j.Step = ""
		if problem != nil {
			j.State, j.Error = JobFailed, problem
		} else {
			j.State = JobSucceeded
		}
	})
}

func (m *Manager) runACMEJob(jobID, domain string, by *string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	step := func(s string) { m.updateJob(func(j *Job) { j.Step = s }) }
	warn := func(w Warning) { m.updateJob(func(j *Job) { j.Warnings = append(j.Warnings, w) }) }
	c, problem := m.obtain(ctx, domain, by, step, warn)
	if problem != nil {
		m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.issued", Outcome: audit.Failure, TargetType: "domain", TargetID: domain,
			Metadata: map[string]any{"source": LetsEncrypt, "error": problem.Code, "detail": problem.Detail}})
	}
	m.finish(ctx, jobID, c, nil, problem, by)
	if c != nil && domain == m.o.Domain {
		m.Wake()
	}
}

// Discard deletes the certificate of a domain that is not in use.
func (m *Manager) Discard(ctx context.Context, raw string) error {
	domain, err := NormalizeDomain(raw)
	if err != nil {
		return ErrDomain
	}
	if domain == m.o.Domain {
		return apperr.Conflict("tls_domain_in_use", "The certificate of the current domain cannot be deleted.")
	}
	if err := m.o.Store.DeleteTLSCertificate(ctx, domain); err != nil {
		return err
	}
	m.forget(domain)
	m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.deleted", Outcome: audit.Success, TargetType: "domain", TargetID: domain})
	return nil
}

// ---------------------------------------------------------------------------
// Self-signed certificates
// ---------------------------------------------------------------------------

// selfSignedLifetime stays below the 825 days Apple platforms accept for
// trusted server certificates; the certificate is renewed 30 days before
// it expires.
const selfSignedLifetime = 365 * 24 * time.Hour

func (m *Manager) createSelfSigned(ctx context.Context, domain string, by *string) (*store.TLSCertificate, error) {
	der, keyDER, err := SelfSignedCertificate(domain, m.o.Now())
	if err != nil {
		return nil, err
	}
	return m.save(ctx, domain, SelfSigned, [][]byte{der}, keyDER, by)
}

// SelfSignedCertificate creates a self-signed certificate for domain and
// returns it and its PKCS #8 key (DER).
func SelfSignedCertificate(domain string, now time.Time) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: domain, Organization: []string{"Helium (self-signed)"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(selfSignedLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(domain); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{domain}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return der, keyDER, nil
}

// ---------------------------------------------------------------------------
// Own certificates
// ---------------------------------------------------------------------------

func (m *Manager) importCustom(ctx context.Context, domain, certPEM, keyPEM string, by *string) (*store.TLSCertificate, []Warning, error) {
	chainDER, keyDER, warnings, err := ValidateCustom(domain, certPEM, keyPEM, m.o.Now())
	if err != nil {
		return nil, nil, err
	}
	c, err := m.save(ctx, domain, Custom, chainDER, keyDER, by)
	return c, warnings, err
}

// ValidateCustom checks an uploaded certificate chain and key for domain
// and returns the chain and the key (PKCS #8) in DER.
func ValidateCustom(domain, certPEM, keyPEM string, now time.Time) ([][]byte, []byte, []Warning, error) {
	chain, err := parseChain([]byte(certPEM))
	if err != nil {
		return nil, nil, nil, ErrCertificatePEM
	}
	if strings.Contains(certPEM, "PRIVATE KEY") {
		// Pasted the key into the certificate field: never store it there.
		return nil, nil, nil, ErrCertificatePEM
	}
	key, err := parseKey([]byte(keyPEM))
	if err != nil {
		return nil, nil, nil, ErrKeyPEM
	}
	leaf := chain[0]
	pub, ok := key.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(leaf.PublicKey) {
		// The leaf may be in another position; accept it first.
		found := false
		for i, c := range chain[1:] {
			if ok && pub.Equal(c.PublicKey) {
				chain[0], chain[i+1] = chain[i+1], chain[0]
				leaf, found = chain[0], true
				break
			}
		}
		if !found {
			return nil, nil, nil, ErrKeyMismatch
		}
	}
	if err := leaf.VerifyHostname(domain); err != nil {
		return nil, nil, nil, ErrNameMismatch
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, nil, nil, ErrExpired
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, nil, ErrKeyPEM
	}
	// A TLS handshake with this pair must work (algorithms Go and Caddy
	// support).
	chainDER := make([][]byte, len(chain))
	for i, c := range chain {
		chainDER[i] = c.Raw
	}
	if _, err := tls.X509KeyPair([]byte(encodeChain(chainDER)), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return nil, nil, nil, ErrKeyMismatch
	}
	var warnings []Warning
	if !trusted(chain, domain, now) {
		warnings = append(warnings, Warning{Code: "untrusted"})
	}
	if renewDue(leaf.NotBefore, leaf.NotAfter, now) {
		warnings = append(warnings, Warning{Code: "expires_soon", Values: []string{leaf.NotAfter.UTC().Format(time.RFC3339)}})
	}
	return chainDER, keyDER, warnings, nil
}

func parseKey(keyPEM []byte) (crypto.Signer, error) {
	rest := keyPEM
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			return nil, errors.New("certs: no private key")
		}
		if !strings.HasSuffix(b.Type, "PRIVATE KEY") {
			continue
		}
		if k, err := x509.ParsePKCS8PrivateKey(b.Bytes); err == nil {
			switch k := k.(type) {
			case *ecdsa.PrivateKey:
				return k, nil
			case *rsa.PrivateKey:
				return k, nil
			case ed25519.PrivateKey:
				return k, nil
			}
			return nil, errors.New("certs: unsupported key type")
		}
		if k, err := x509.ParseECPrivateKey(b.Bytes); err == nil {
			return k, nil
		}
		if k, err := x509.ParsePKCS1PrivateKey(b.Bytes); err == nil {
			return k, nil
		}
		return nil, errors.New("certs: unreadable private key")
	}
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func ptrTime(t time.Time) *time.Time { return &t }
