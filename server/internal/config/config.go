// Package config loads and validates the server configuration from
// environment variables (see .env.example and docker-compose.yml).
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the complete runtime configuration of "helium serve".
type Config struct {
	Domain string
	// EnvDomain is HELIUM_DOMAIN; Domain differs from it after a domain
	// change in the admin panel (see SetDomain).
	EnvDomain string
	PublicURL string // https://domain[:port], used for WebAuthn and OIDC redirects
	PublicIP  netip.Addr
	HTTPAddr  string
	// InternalAddr serves the TLS certificates to the reverse proxy
	// (GET /internal/tls/certificate); empty disables the listener. It must
	// only be reachable inside the stack.
	InternalAddr   string
	LogLevel       slog.Level
	TrustedProxies []netip.Prefix

	DatabaseURL string
	RedisURL    string

	JWTSecret     []byte
	EncryptionKey []byte // 32 bytes
	TURNSecret    string
	TURNPort      int
	TURNTTL       time.Duration
	SFUUDPPort    int

	DataDir   string
	BackupDir string

	UploadMaxMB      int
	EncryptUploads   bool
	ClamAVAddr       string
	LinkPreviews     bool
	RegistrationMode string

	UpdateCheckEnabled  bool
	UpdateCheckInterval time.Duration
	UpdateRepository    string
	GitHubToken         string

	OIDC OIDCConfig

	TLS TLSConfig

	SMTPURL  string
	SMTPFrom string

	// MetricsToken enables GET /metrics (Prometheus) for requests that
	// send it as a bearer token; empty disables the endpoint.
	MetricsToken string
}

// OIDCConfig configures optional single sign-on.
type OIDCConfig struct {
	Enabled         bool
	ProviderName    string
	IssuerURL       string
	ClientID        string
	ClientSecret    string
	AutoCreateUsers bool
	AdminGroup      string
}

// TLSConfig configures the certificates the server manages for Caddy.
type TLSConfig struct {
	// Mode (auto, acme or internal) picks the certificate source until an
	// administrator chooses one in the admin panel.
	Mode          string
	ACMEDirectory string
	ACMEEmail     string
	// ProxyHTTPAddr is the reverse proxy's plain HTTP address inside the
	// stack; challenge requests are tested through it before Let's Encrypt
	// is asked. Empty skips the test.
	ProxyHTTPAddr string
}

// SetDomain switches the configuration to another domain (a domain change
// made in the admin panel). The port of PublicURL is kept.
func (c *Config) SetDomain(domain string) {
	port := ""
	if u, err := url.Parse(c.PublicURL); err == nil {
		port = u.Port()
	}
	host := domain
	if ip, err := netip.ParseAddr(domain); err == nil && ip.Is6() {
		host = "[" + domain + "]"
	}
	c.Domain = domain
	c.PublicURL = "https://" + host
	if port != "" && port != "443" {
		c.PublicURL += ":" + port
	}
}

// RedirectURL is the OIDC callback URL that must be registered at the IdP.
func (c *Config) OIDCRedirectURL() string {
	return c.PublicURL + "/api/auth/oidc/callback"
}

type loader struct {
	errs []error
}

func (l *loader) fail(format string, args ...any) {
	l.errs = append(l.errs, fmt.Errorf(format, args...))
}

func (l *loader) str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func (l *loader) required(key string) string {
	v := l.str(key, "")
	if v == "" {
		l.fail("%s is required", key)
	}
	return v
}

func (l *loader) boolean(key string, def bool) bool {
	v := l.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.fail("%s: invalid boolean %q", key, v)
		return def
	}
	return b
}

func (l *loader) integer(key string, def, minV, maxV int) int {
	v := l.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minV || n > maxV {
		l.fail("%s: must be an integer between %d and %d", key, minV, maxV)
		return def
	}
	return n
}

func (l *loader) duration(key string, def, minV time.Duration) time.Duration {
	v := l.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < minV {
		l.fail("%s: must be a duration of at least %s", key, minV)
		return def
	}
	return d
}

// ParseLogLevel converts debug|info|warn|error to a slog level.
func ParseLogLevel(s string) (slog.Level, error) {
	var lvl slog.Level
	err := lvl.UnmarshalText([]byte(strings.ToUpper(strings.TrimSpace(s))))
	return lvl, err
}

// LogLevelFromEnv reads HELIUM_LOG_LEVEL (default info).
func LogLevelFromEnv() slog.Level {
	lvl, err := ParseLogLevel(os.Getenv("HELIUM_LOG_LEVEL"))
	if err != nil || os.Getenv("HELIUM_LOG_LEVEL") == "" {
		return slog.LevelInfo
	}
	return lvl
}

// DatabaseURLFromEnv returns HELIUM_DATABASE_URL, for commands that only
// need the database (migrate, admin).
func DatabaseURLFromEnv() (string, error) {
	v := strings.TrimSpace(os.Getenv("HELIUM_DATABASE_URL"))
	if v == "" {
		return "", errors.New("HELIUM_DATABASE_URL is required")
	}
	return v, nil
}

// HTTPAddrFromEnv returns HELIUM_HTTP_ADDR (default :8080).
func HTTPAddrFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("HELIUM_HTTP_ADDR")); v != "" {
		return v
	}
	return ":8080"
}

// EncryptionKeyFromEnv decodes HELIUM_ENCRYPTION_KEY (base64, 32 bytes).
func EncryptionKeyFromEnv() ([]byte, error) {
	return decodeKey(os.Getenv("HELIUM_ENCRYPTION_KEY"))
}

func decodeKey(v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, errors.New("HELIUM_ENCRYPTION_KEY is required")
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(v); err == nil {
			if len(b) != 32 {
				return nil, fmt.Errorf("HELIUM_ENCRYPTION_KEY must decode to 32 bytes, got %d", len(b))
			}
			return b, nil
		}
	}
	return nil, errors.New("HELIUM_ENCRYPTION_KEY must be base64 encoded (32 random bytes)")
}

// Load reads and validates the full configuration.
func Load() (*Config, error) {
	l := &loader{}
	c := &Config{}

	c.Domain = strings.ToLower(l.required("HELIUM_DOMAIN"))
	if c.Domain != "" && (strings.ContainsAny(c.Domain, "/:@ ") || len(c.Domain) > 253) {
		l.fail("HELIUM_DOMAIN must be a bare host name or IP address")
	}
	c.EnvDomain = c.Domain
	httpsPort := l.integer("HELIUM_HTTPS_PORT", 443, 1, 65535)
	c.PublicURL = l.str("HELIUM_PUBLIC_URL", "")
	if c.PublicURL == "" {
		host := c.Domain
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
			host = "[" + host + "]"
		}
		c.PublicURL = "https://" + host
		if httpsPort != 443 {
			c.PublicURL += ":" + strconv.Itoa(httpsPort)
		}
	} else if u, err := url.Parse(c.PublicURL); err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" {
		l.fail("HELIUM_PUBLIC_URL must look like https://host[:port]")
	}
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")

	if ip := l.required("HELIUM_PUBLIC_IP"); ip != "" {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			l.fail("HELIUM_PUBLIC_IP: invalid IP address %q", ip)
		}
		c.PublicIP = addr
	}
	c.HTTPAddr = l.str("HELIUM_HTTP_ADDR", ":8080")
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		l.fail("HELIUM_HTTP_ADDR: %v", err)
	}
	c.InternalAddr = l.str("HELIUM_INTERNAL_ADDR", "")
	switch c.InternalAddr {
	case "off":
		c.InternalAddr = ""
	case "":
		// Same interface as the API, port 8081.
		if host, _, err := net.SplitHostPort(c.HTTPAddr); err == nil {
			c.InternalAddr = net.JoinHostPort(host, "8081")
		}
	default:
		if _, _, err := net.SplitHostPort(c.InternalAddr); err != nil {
			l.fail("HELIUM_INTERNAL_ADDR: %v", err)
		}
	}
	c.TLS = TLSConfig{
		Mode:          strings.ToLower(l.str("HELIUM_TLS_MODE", "auto")),
		ACMEDirectory: l.str("HELIUM_ACME_CA", "https://acme-v02.api.letsencrypt.org/directory"),
		ACMEEmail:     l.str("LETSENCRYPT_EMAIL", ""),
		ProxyHTTPAddr: l.str("HELIUM_PROXY_HTTP_ADDR", "caddy:80"),
	}
	switch c.TLS.Mode {
	case "auto", "acme", "internal":
	default:
		l.fail("HELIUM_TLS_MODE must be auto, acme or internal")
	}
	if u, err := url.Parse(c.TLS.ACMEDirectory); err != nil || u.Scheme != "https" || u.Host == "" {
		l.fail("HELIUM_ACME_CA must be an https URL")
	}
	if c.TLS.ProxyHTTPAddr == "off" {
		c.TLS.ProxyHTTPAddr = ""
	}
	lvl, err := ParseLogLevel(l.str("HELIUM_LOG_LEVEL", "info"))
	if err != nil {
		l.fail("HELIUM_LOG_LEVEL: expected debug, info, warn or error")
	}
	c.LogLevel = lvl
	c.TrustedProxies = parseTrustedProxies(l, l.str("HELIUM_TRUSTED_PROXIES", "private"))

	c.DatabaseURL = l.required("HELIUM_DATABASE_URL")
	c.RedisURL = l.required("HELIUM_REDIS_URL")

	jwt := l.required("HELIUM_JWT_SECRET")
	if jwt != "" && len(jwt) < 32 {
		l.fail("HELIUM_JWT_SECRET must be at least 32 characters")
	}
	c.JWTSecret = []byte(jwt)
	if key, err := decodeKey(os.Getenv("HELIUM_ENCRYPTION_KEY")); err != nil {
		l.fail("%v", err)
	} else {
		c.EncryptionKey = key
	}
	c.TURNSecret = l.required("HELIUM_TURN_SECRET")
	if c.TURNSecret != "" && len(c.TURNSecret) < 24 {
		l.fail("HELIUM_TURN_SECRET must be at least 24 characters")
	}
	c.TURNPort = l.integer("HELIUM_TURN_PORT", 3478, 1, 65535)
	c.TURNTTL = l.duration("HELIUM_TURN_CREDENTIAL_TTL", 12*time.Hour, 10*time.Minute)
	c.SFUUDPPort = l.integer("HELIUM_SFU_UDP_PORT", 50000, 1024, 65535)

	c.DataDir = l.str("HELIUM_DATA_DIR", "/data")
	c.BackupDir = l.str("HELIUM_BACKUP_DIR", "/backups")

	c.UploadMaxMB = l.integer("HELIUM_UPLOAD_MAX_MB", 100, 1, 10240)
	c.EncryptUploads = l.boolean("HELIUM_ENCRYPT_UPLOADS", false)
	c.ClamAVAddr = l.str("HELIUM_CLAMAV_ADDR", "")
	c.LinkPreviews = l.boolean("HELIUM_LINK_PREVIEWS", false)
	c.RegistrationMode = l.str("HELIUM_REGISTRATION_MODE", "invite")
	switch c.RegistrationMode {
	case "closed", "invite", "open":
	default:
		l.fail("HELIUM_REGISTRATION_MODE must be closed, invite or open")
	}

	c.UpdateCheckEnabled = l.boolean("HELIUM_UPDATE_CHECK_ENABLED", true)
	c.UpdateCheckInterval = l.duration("HELIUM_UPDATE_CHECK_INTERVAL", 6*time.Hour, 15*time.Minute)
	c.UpdateRepository = l.str("HELIUM_UPDATE_REPOSITORY", "ArgonHC/Helium")
	if parts := strings.Split(c.UpdateRepository, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		l.fail("HELIUM_UPDATE_REPOSITORY must look like owner/repo")
	}
	c.GitHubToken = l.str("HELIUM_GITHUB_TOKEN", "")

	c.OIDC = OIDCConfig{
		Enabled:         l.boolean("HELIUM_OIDC_ENABLED", false),
		ProviderName:    l.str("HELIUM_OIDC_PROVIDER_NAME", "SSO"),
		IssuerURL:       l.str("HELIUM_OIDC_ISSUER_URL", ""),
		ClientID:        l.str("HELIUM_OIDC_CLIENT_ID", ""),
		ClientSecret:    l.str("HELIUM_OIDC_CLIENT_SECRET", ""),
		AutoCreateUsers: l.boolean("HELIUM_OIDC_AUTO_CREATE_USERS", false),
		AdminGroup:      l.str("HELIUM_OIDC_ADMIN_GROUP", ""),
	}
	if c.OIDC.Enabled {
		if u, err := url.Parse(c.OIDC.IssuerURL); err != nil || u.Scheme != "https" || u.Host == "" {
			l.fail("HELIUM_OIDC_ISSUER_URL must be an https URL when OIDC is enabled")
		}
		if c.OIDC.ClientID == "" || c.OIDC.ClientSecret == "" {
			l.fail("HELIUM_OIDC_CLIENT_ID and HELIUM_OIDC_CLIENT_SECRET are required when OIDC is enabled")
		}
	}

	c.SMTPURL = l.str("HELIUM_SMTP_URL", "")
	c.SMTPFrom = l.str("HELIUM_SMTP_FROM", "")

	c.MetricsToken = l.str("HELIUM_METRICS_TOKEN", "")
	if c.MetricsToken != "" && len(c.MetricsToken) < 24 {
		l.fail("HELIUM_METRICS_TOKEN must be at least 24 characters")
	}

	if len(l.errs) > 0 {
		return nil, errors.Join(l.errs...)
	}
	return c, nil
}

var privateRanges = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8",
	"fc00::/7", "::1/128",
}

func parseTrustedProxies(l *loader, v string) []netip.Prefix {
	var out []netip.Prefix
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		switch item {
		case "":
			continue
		case "none":
			return nil
		case "private":
			for _, r := range privateRanges {
				out = append(out, netip.MustParsePrefix(r))
			}
			continue
		}
		if p, err := netip.ParsePrefix(item); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(item); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		l.fail("HELIUM_TRUSTED_PROXIES: invalid entry %q", item)
	}
	return out
}
