// Package certs manages the HTTPS certificates of Helium.
//
// The server owns the certificates: it obtains them from Let's Encrypt
// (ACME, HTTP-01 challenge), creates self-signed ones or stores a
// certificate an administrator uploaded. Caddy asks for the certificate of
// every new TLS connection (get_certificate http in the Caddyfile), so a
// new certificate or a new domain needs no proxy reload. Caddy never
// obtains certificates itself.
package certs

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Source says where a certificate comes from.
type Source string

// Certificate sources.
const (
	LetsEncrypt Source = "letsencrypt"
	SelfSigned  Source = "self_signed"
	Custom      Source = "custom"
)

// Valid reports whether s is a known source.
func (s Source) Valid() bool { return s == LetsEncrypt || s == SelfSigned || s == Custom }

// Internal settings (server_settings, not editable through the settings
// API).
const (
	// SettingDomain holds the DomainChange of the last domain change in
	// the admin panel.
	SettingDomain = "server.domain"
	// settingMode is the source used (and renewed) for the current domain
	// once an administrator picked one; until then HELIUM_TLS_MODE decides.
	settingMode = "tls.mode"
	// settingAccount is the ACME account (sealed key and URL).
	settingAccount = "tls.acme_account"
	// settingRenewal is the state of automatic renewals (RenewalState).
	settingRenewal = "tls.renewal"
)

// PurposeTLSKeys seals the private keys of certificates.
const PurposeTLSKeys = "helium/v1/tls-keys"

// LetsEncryptProduction is the directory of Let's Encrypt.
const LetsEncryptProduction = "https://acme-v02.api.letsencrypt.org/directory"

// Options configure a Manager.
type Options struct {
	Store   *store.Store
	Audit   *audit.Logger
	Log     *slog.Logger
	RootKey []byte

	// Domain is the effective domain of this server; PreviousDomain the
	// one before the last change (see EffectiveDomain).
	Domain         string
	PreviousDomain string
	// PublicURL is https://Domain[:port].
	PublicURL string
	PublicIP  netip.Addr

	// EnvMode is HELIUM_TLS_MODE (auto, acme or internal). It decides the
	// source until an administrator picks one in the admin panel.
	EnvMode       string
	ACMEDirectory string
	ACMEEmail     string
	// ProxyHTTPAddr is the plain HTTP address of the reverse proxy inside
	// the stack (caddy:80). Before Let's Encrypt is asked, the server
	// checks there that challenge requests reach it. Empty skips the check.
	ProxyHTTPAddr string
	UserAgent     string

	// LookupIP resolves new domains (nil = the system resolver).
	LookupIP func(ctx context.Context, host string) ([]netip.Addr, error)
	// Now returns the current time (nil = time.Now).
	Now func() time.Time
}

// Manager stores, issues, renews and serves the certificates.
type Manager struct {
	o   Options
	box *keys.Box
	log *slog.Logger

	mu    sync.Mutex
	cache map[string]cacheEntry
	job   *Job

	// tokens maps ACME HTTP-01 tokens to their key authorization.
	tokens sync.Map
	// issueMu allows one ACME order at a time.
	issueMu sync.Mutex
	// wake triggers a maintenance run.
	wake chan struct{}
	// proxyRetry: the proxy was not reachable at startup; try again then.
	proxyRetry time.Time
}

type cacheEntry struct {
	bundle []byte
	until  time.Time // for negative entries
}

// New creates a Manager.
func New(o Options) (*Manager, error) {
	box, err := keys.NewBox(keys.Derive(o.RootKey, PurposeTLSKeys))
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.ACMEDirectory == "" {
		o.ACMEDirectory = LetsEncryptProduction
	}
	if o.LookupIP == nil {
		o.LookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Manager{o: o, box: box, log: o.Log, cache: map[string]cacheEntry{}, wake: make(chan struct{}, 1)}, nil
}

// Domain returns the current domain.
func (m *Manager) Domain() string { return m.o.Domain }

// PreviousDomain returns the domain before the last change ("" = none).
func (m *Manager) PreviousDomain() string { return m.o.PreviousDomain }

// ---------------------------------------------------------------------------
// Serving certificates to the proxy
// ---------------------------------------------------------------------------

const (
	negativeTTL   = 30 * time.Second
	maxCacheItems = 1024
)

// Bundle returns the PEM bundle (chain and private key) for a TLS
// handshake with serverName, or nil if there is none. Connections without
// server name (to an IP address) get the certificate of the current domain
// when that is an IP address.
func (m *Manager) Bundle(ctx context.Context, serverName string) ([]byte, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(serverName)), ".")
	if name == "" {
		if !IsIP(m.o.Domain) {
			return nil, nil
		}
		name = m.o.Domain
	}
	if len(name) > 253 {
		return nil, nil
	}
	now := m.o.Now()
	m.mu.Lock()
	e, ok := m.cache[name]
	m.mu.Unlock()
	if ok && (e.bundle != nil || now.Before(e.until)) {
		return e.bundle, nil
	}
	c, err := m.o.Store.GetTLSCertificate(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		m.remember(name, cacheEntry{until: now.Add(negativeTTL)})
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bundle, err := m.bundleOf(c)
	if err != nil {
		return nil, err
	}
	m.remember(name, cacheEntry{bundle: bundle})
	return bundle, nil
}

func (m *Manager) remember(name string, e cacheEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cache) >= maxCacheItems {
		for k, v := range m.cache {
			if v.bundle == nil {
				delete(m.cache, k)
			}
		}
	}
	m.cache[name] = e
}

func (m *Manager) forget(domain string) {
	m.mu.Lock()
	delete(m.cache, domain)
	m.mu.Unlock()
}

func (m *Manager) bundleOf(c *store.TLSCertificate) ([]byte, error) {
	der, err := m.box.Open(c.KeySealed, []byte(c.Domain))
	if err != nil {
		return nil, err
	}
	out := []byte(strings.TrimSpace(c.ChainPEM) + "\n")
	return append(out, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})...), nil
}

// InternalHandler serves GET /internal/tls/certificate for the proxy
// (Caddy's get_certificate http module). It must only be reachable inside
// the stack: the answers contain private keys.
func (m *Manager) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/tls/certificate", func(w http.ResponseWriter, r *http.Request) {
		bundle, err := m.Bundle(r.Context(), r.URL.Query().Get("server_name"))
		if err != nil {
			m.log.Error("tls: loading certificate failed", "server_name", r.URL.Query().Get("server_name"), "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if bundle == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/x-pem-file")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(bundle)
	})
	mux.HandleFunc("GET /internal/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

// ChallengeResponse returns the key authorization for an ACME HTTP-01
// token (GET /.well-known/acme-challenge/{token}).
func (m *Manager) ChallengeResponse(token string) (string, bool) {
	v, ok := m.tokens.Load(token)
	if !ok {
		return "", false
	}
	return v.(string), true
}

// ---------------------------------------------------------------------------
// Status
// ---------------------------------------------------------------------------

// Role of a stored certificate.
const (
	RoleCurrent  = "current"
	RolePrevious = "previous"
	RolePrepared = "prepared"
)

// CertificateInfo describes a stored certificate (without its key).
type CertificateInfo struct {
	Domain    string    `json:"domain"`
	Role      string    `json:"role"`
	Source    Source    `json:"source"`
	Issuer    string    `json:"issuer"`
	Names     []string  `json:"names"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	// Trusted: browsers accept the certificate without a warning (it
	// chains to a public root).
	Trusted     bool   `json:"trusted"`
	Fingerprint string `json:"fingerprint_sha256"`
	// CertificatePEM is the leaf certificate, for download (to trust a
	// self-signed certificate on a device).
	CertificatePEM string    `json:"certificate_pem"`
	CreatedAt      time.Time `json:"created_at"`
}

// RenewalState is the state of automatic certificate maintenance for the
// current domain.
type RenewalState struct {
	LastAttempt *time.Time `json:"last_attempt,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	LastError   *Problem   `json:"last_error,omitempty"`
	Failures    int        `json:"failures"`
	NextAttempt *time.Time `json:"next_attempt,omitempty"`
}

// Status is shown on the admin page.
type Status struct {
	Domain         string `json:"domain"`
	PublicURL      string `json:"public_url"`
	PreviousDomain string `json:"previous_domain,omitempty"`
	PublicIP       string `json:"public_ip"`
	// Mode is the source used and renewed for the current domain.
	Mode Source `json:"mode"`
	// ACMETestCA: the ACME directory is not Let's Encrypt's production
	// directory (staging or a test CA), its certificates are not trusted.
	ACMEDirectory string            `json:"acme_directory"`
	ACMETestCA    bool              `json:"acme_test_ca"`
	Certificates  []CertificateInfo `json:"certificates"`
	Renewal       *RenewalState     `json:"renewal,omitempty"`
	Job           *Job              `json:"job,omitempty"`
}

// Status returns the domain and certificate status.
func (m *Manager) Status(ctx context.Context) (*Status, error) {
	rows, err := m.o.Store.ListTLSCertificates(ctx)
	if err != nil {
		return nil, err
	}
	st := &Status{
		Domain: m.o.Domain, PublicURL: m.o.PublicURL, PreviousDomain: m.o.PreviousDomain, Mode: m.mode(ctx),
		ACMEDirectory: m.o.ACMEDirectory, ACMETestCA: m.o.ACMEDirectory != LetsEncryptProduction,
		Certificates: []CertificateInfo{},
	}
	if m.o.PublicIP.IsValid() {
		st.PublicIP = m.o.PublicIP.String()
	}
	for _, c := range rows {
		info, err := m.info(c)
		if err != nil {
			m.log.Warn("tls: stored certificate unreadable", "domain", c.Domain, "error", err)
			continue
		}
		st.Certificates = append(st.Certificates, *info)
	}
	if rs, err := m.renewalState(ctx); err == nil && (rs.LastAttempt != nil || rs.LastError != nil) {
		st.Renewal = rs
	}
	st.Job = m.Job()
	return st, nil
}

func (m *Manager) info(c *store.TLSCertificate) (*CertificateInfo, error) {
	chain, err := parseChain([]byte(c.ChainPEM))
	if err != nil {
		return nil, err
	}
	leaf := chain[0]
	role := RolePrepared
	switch c.Domain {
	case m.o.Domain:
		role = RoleCurrent
	case m.o.PreviousDomain:
		role = RolePrevious
	}
	sum := sha256.Sum256(leaf.Raw)
	names := append([]string{}, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return &CertificateInfo{
		Domain: c.Domain, Role: role, Source: Source(c.Source), Issuer: c.Issuer, Names: names,
		NotBefore: c.NotBefore, NotAfter: c.NotAfter, Trusted: trusted(chain, c.Domain, m.o.Now()),
		Fingerprint: strings.ToUpper(hex.EncodeToString(sum[:])), CreatedAt: c.CreatedAt,
		CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})),
	}, nil
}

// mode returns the source of the current domain.
func (m *Manager) mode(ctx context.Context) Source {
	if raw, err := m.o.Store.GetSetting(ctx, settingMode); err == nil {
		var s Source
		if json.Unmarshal(raw, &s) == nil && s.Valid() {
			return s
		}
	}
	return DefaultMode(m.o.EnvMode, m.o.Domain)
}

// DefaultMode is the source HELIUM_TLS_MODE selects for domain.
func DefaultMode(envMode, domain string) Source {
	switch envMode {
	case "acme":
		return LetsEncrypt
	case "internal":
		return SelfSigned
	}
	if IsLocalName(domain) {
		return SelfSigned
	}
	return LetsEncrypt
}

func (m *Manager) setMode(ctx context.Context, s Source, by *string) error {
	raw, _ := json.Marshal(s)
	return m.o.Store.SetSetting(ctx, settingMode, raw, by)
}

func (m *Manager) renewalState(ctx context.Context) (*RenewalState, error) {
	var rs RenewalState
	raw, err := m.o.Store.GetSetting(ctx, settingRenewal)
	if errors.Is(err, store.ErrNotFound) {
		return &rs, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &rs); err != nil {
		return &RenewalState{}, nil
	}
	return &rs, nil
}

func (m *Manager) saveRenewalState(ctx context.Context, rs *RenewalState) {
	raw, _ := json.Marshal(rs)
	if err := m.o.Store.SetSetting(ctx, settingRenewal, raw, nil); err != nil {
		m.log.Warn("tls: storing renewal state failed", "error", err)
	}
}

// ---------------------------------------------------------------------------
// Certificate helpers
// ---------------------------------------------------------------------------

func parseChain(chainPEM []byte) ([]*x509.Certificate, error) {
	var chain []*x509.Certificate
	rest := chainPEM
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, err
		}
		chain = append(chain, c)
	}
	if len(chain) == 0 {
		return nil, errors.New("certs: no certificate in PEM data")
	}
	return chain, nil
}

func encodeChain(chain [][]byte) string {
	var b strings.Builder
	for _, der := range chain {
		b.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	return b.String()
}

// trusted reports whether chain verifies for domain against the system
// roots.
func trusted(chain []*x509.Certificate, domain string, now time.Time) bool {
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	_, err := chain[0].Verify(x509.VerifyOptions{
		DNSName: domain, Intermediates: inter, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err == nil
}

func issuerName(c *x509.Certificate) string {
	if c.Issuer.CommonName != "" && len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0] + " (" + c.Issuer.CommonName + ")"
	}
	if c.Issuer.CommonName != "" {
		return c.Issuer.CommonName
	}
	s := c.Issuer.String()
	if len(s) > 512 {
		s = s[:512]
	}
	return s
}

// renewDue reports whether a certificate should be replaced: less than a
// third of its lifetime (at most 30 days) is left.
func renewDue(notBefore, notAfter, now time.Time) bool {
	window := min(notAfter.Sub(notBefore)/3, 30*24*time.Hour)
	return notAfter.Sub(now) < window
}

// store saves a certificate and makes it the one served for its domain.
func (m *Manager) save(ctx context.Context, domain string, source Source, chainDER [][]byte, keyDER []byte, by *string) (*store.TLSCertificate, error) {
	leaf, err := x509.ParseCertificate(chainDER[0])
	if err != nil {
		return nil, err
	}
	sealed, err := m.box.Seal(keyDER, []byte(domain))
	if err != nil {
		return nil, err
	}
	c := &store.TLSCertificate{
		Domain: domain, Source: string(source), ChainPEM: encodeChain(chainDER), KeySealed: sealed,
		Issuer: issuerName(leaf), NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, CreatedBy: by, CreatedAt: m.o.Now(),
	}
	if err := m.o.Store.PutTLSCertificate(ctx, c); err != nil {
		return nil, err
	}
	m.forget(domain)
	return c, nil
}
