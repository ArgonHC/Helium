package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/acme"
)

func TestNormalizeDomain(t *testing.T) {
	ok := map[string]string{
		"chat.example.com":          "chat.example.com",
		"  Chat.Example.COM.  ":     "chat.example.com",
		"https://chat.example.com/": "chat.example.com",
		"https://chat.example.com":  "chat.example.com",
		"bücher.example":            "xn--bcher-kva.example",
		"192.168.1.10":              "192.168.1.10",
		"localhost":                 "localhost",
		"a-b.c-d.example":           "a-b.c-d.example",
	}
	for in, want := range ok {
		got, err := NormalizeDomain(in)
		if err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "https://chat.example.com:8443", "chat.example.com/path", "-bad.example", "bad-.example",
		"under_score.example", "a..b", "1.2.3", "user@chat.example.com", "chat example.com", strings.Repeat("a", 64) + ".example",
		"https://user:pw@chat.example.com", "fe80::1%eth0", "2001:db8::1", "[2001:db8::1]"} {
		if got, err := NormalizeDomain(in); err == nil {
			t.Errorf("NormalizeDomain(%q) = %q, want error", in, got)
		}
	}
}

func TestIsLocalName(t *testing.T) {
	for d, want := range map[string]bool{
		"localhost": true, "helium.local": true, "box.lan": true, "nord.helium.test": true, "10.0.0.5": true, "2001:db8::1": true,
		"server": true, "chat.example.com": false, "helium.argonhc.de": false,
	} {
		if got := IsLocalName(d); got != want {
			t.Errorf("IsLocalName(%q) = %v", d, got)
		}
	}
}

func TestPublicURL(t *testing.T) {
	cases := []struct{ base, domain, want string }{
		{"https://old.example.com", "new.example.com", "https://new.example.com"},
		{"https://old.example.com:8443", "new.example.com", "https://new.example.com:8443"},
		{"https://old.example.com:443", "2001:db8::1", "https://[2001:db8::1]"},
	}
	for _, c := range cases {
		if got := PublicURL(c.base, c.domain); got != c.want {
			t.Errorf("PublicURL(%q, %q) = %q, want %q", c.base, c.domain, got, c.want)
		}
	}
}

func TestResolveDomain(t *testing.T) {
	ch := DomainChange{Domain: "new.example.com", From: "old.example.com", Previous: "old.example.com"}
	cases := []struct{ env, domain, previous string }{
		{"old.example.com", "new.example.com", "old.example.com"}, // .env not updated yet
		{"new.example.com", "new.example.com", "old.example.com"}, // update.sh copied it into .env
		{"other.example.com", "other.example.com", ""},            // .env edited by hand later
	}
	for _, c := range cases {
		d, p := ResolveDomain(c.env, ch)
		if d != c.domain || p != c.previous {
			t.Errorf("ResolveDomain(%q) = %q, %q; want %q, %q", c.env, d, p, c.domain, c.previous)
		}
	}
}

func TestDefaultMode(t *testing.T) {
	if DefaultMode("auto", "chat.example.com") != LetsEncrypt || DefaultMode("auto", "192.168.1.5") != SelfSigned ||
		DefaultMode("internal", "chat.example.com") != SelfSigned || DefaultMode("acme", "box.lan") != LetsEncrypt {
		t.Fatal("unexpected default mode")
	}
}

func TestSelfSignedCertificate(t *testing.T) {
	now := time.Now()
	for _, domain := range []string{"chat.example.com", "192.168.1.10"} {
		der, keyDER, err := SelfSignedCertificate(domain, now)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.VerifyHostname(domain); err != nil {
			t.Errorf("%s: %v", domain, err)
		}
		if c.IsCA || c.NotAfter.Sub(now) > 366*24*time.Hour {
			t.Errorf("%s: CA %v, not after %v", domain, c.IsCA, c.NotAfter)
		}
		pool := x509.NewCertPool()
		pool.AddCert(c)
		if _, err := c.Verify(x509.VerifyOptions{Roots: pool, DNSName: domain}); err != nil && !strings.Contains(domain, ".1") {
			t.Errorf("%s: self-verify: %v", domain, err)
		}
		chain, key, warnings, err := ValidateCustom(domain, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
			string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})), now)
		if err != nil || len(chain) != 1 || len(key) == 0 {
			t.Fatalf("%s: ValidateCustom: %v", domain, err)
		}
		if len(warnings) != 1 || warnings[0].Code != "untrusted" {
			t.Errorf("%s: warnings %v", domain, warnings)
		}
	}
}

// testCA issues certificates for tests.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T) *testCA {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return &testCA{cert: c, key: key}
}

func (ca *testCA) issue(t *testing.T, name string, notBefore, notAfter time.Time) (certPEM, keyPEM string) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: notBefore, NotAfter: notAfter, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := x509.MarshalECPrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: k}))
}

func TestValidateCustom(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	certPEM, keyPEM := ca.issue(t, "chat.example.com", now.Add(-60*time.Hour), now.Add(12*time.Hour))
	chain, _, warnings, err := ValidateCustom("chat.example.com", certPEM, keyPEM, now)
	if err != nil || len(chain) != 2 {
		t.Fatalf("valid chain: %d, %v", len(chain), err)
	}
	// Not trusted (test CA) and less than a third of its lifetime is left.
	if len(warnings) != 2 {
		t.Errorf("warnings %v", warnings)
	}
	// Leaf after the intermediate is reordered.
	blocks := strings.SplitAfter(certPEM, "-----END CERTIFICATE-----\n")
	if chain, _, _, err = ValidateCustom("chat.example.com", blocks[1]+blocks[0], keyPEM, now); err != nil {
		t.Fatalf("reversed chain: %v", err)
	} else if leaf, _ := x509.ParseCertificate(chain[0]); leaf.Subject.CommonName != "chat.example.com" {
		t.Fatalf("leaf not first: %s", leaf.Subject.CommonName)
	}

	_, otherKey := ca.issue(t, "chat.example.com", now.Add(-time.Hour), now.Add(24*time.Hour))
	expiredCert, expiredKey := ca.issue(t, "chat.example.com", now.Add(-48*time.Hour), now.Add(-time.Hour))
	cases := []struct {
		name, domain, cert, key string
		want                    error
	}{
		{"other name", "other.example.com", certPEM, keyPEM, ErrNameMismatch},
		{"wrong key", "chat.example.com", certPEM, otherKey, ErrKeyMismatch},
		{"expired", "chat.example.com", expiredCert, expiredKey, ErrExpired},
		{"garbage cert", "chat.example.com", "hello", keyPEM, ErrCertificatePEM},
		{"garbage key", "chat.example.com", certPEM, "hello", ErrKeyPEM},
		{"key in cert field", "chat.example.com", certPEM + keyPEM, keyPEM, ErrCertificatePEM},
	}
	for _, c := range cases {
		if _, _, _, err := ValidateCustom(c.domain, c.cert, c.key, now); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestRenewDue(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	if renewDue(now.Add(-10*day), now.Add(80*day), now) {
		t.Error("90-day certificate with 80 days left is not due")
	}
	if !renewDue(now.Add(-70*day), now.Add(20*day), now) {
		t.Error("90-day certificate with 20 days left is due")
	}
	if renewDue(now.Add(-2*day), now.Add(4*day), now) || !renewDue(now.Add(-5*day), now.Add(day), now) {
		t.Error("6-day certificates renew with two days left")
	}
}

func TestRenewBackoff(t *testing.T) {
	var total time.Duration
	for i := 1; i <= 5; i++ {
		total += renewBackoff(i)
	}
	// Let's Encrypt allows five failed validations per hour.
	if renewBackoff(1) < time.Minute || renewBackoff(4) < renewBackoff(3) || total < 4*time.Hour || renewBackoff(20) != 6*time.Hour {
		t.Fatalf("unexpected backoff, total %v", total)
	}
}

func TestACMEProblem(t *testing.T) {
	p := acmeProblem(&acme.AuthorizationError{Errors: []error{&acme.Error{Detail: "Connection refused"}}})
	if p.Code != "acme_challenge_failed" || p.Detail != "Connection refused" {
		t.Errorf("authorization: %+v", p)
	}
	p = acmeProblem(&acme.Error{ProblemType: "urn:ietf:params:acme:error:rateLimited", Detail: "too many"})
	if p.Code != "acme_rate_limited" || p.Detail != "too many" {
		t.Errorf("rate limit: %+v", p)
	}
	if p = acmeProblem(errors.New("dial tcp: no route")); p.Code != "acme_unreachable" {
		t.Errorf("network: %+v", p)
	}
}
