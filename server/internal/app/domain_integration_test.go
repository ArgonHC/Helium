package app_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ArgonHC/Helium/server/internal/certs"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// selfIssued returns a certificate for name (signed by a throwaway CA, so
// not trusted) and its key in PEM.
func selfIssued(t *testing.T, name string) (string, string) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour)}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(60 * 24 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

func TestDomainAndCertificates(t *testing.T) {
	a, base := setup(t)
	ctx := context.Background()
	if err := a.Settings.Update(ctx, map[string]json.RawMessage{settings.MFARequiredForAdmins: json.RawMessage("false")}, nil); err != nil {
		t.Fatal(err)
	}
	createUser(t, a, "ulla", "user")
	admin, _ := login(t, base, "admin")
	ulla, _ := login(t, base, "ulla")

	// --- Status: administrators only.
	ulla.expect(ulla.do("GET", "/api/admin/domain", nil), 403, "member reads domain")
	r := admin.expect(admin.do("GET", "/api/admin/domain", nil), 200, "domain status")
	st := r.body["status"].(map[string]any)
	if str(st, "domain") != "localhost" || str(st, "mode") != "self_signed" || str(r.body, "env_domain") != "localhost" {
		t.Fatalf("status = %v", r.body)
	}
	if _, ok := r.body["impact"].(map[string]any)["passkeys"]; !ok {
		t.Fatalf("impact missing: %v", r.body)
	}

	// --- Let's Encrypt only for public names; input is validated.
	r = admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{"domain": "localhost", "source": "letsencrypt"}), 422, "LE for localhost")
	if str(r.body, "code") != "tls_domain_not_public" {
		t.Fatalf("LE for localhost: %v", r.body)
	}
	admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{"domain": "not a domain", "source": "self_signed"}), 422, "invalid domain")
	admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{"domain": "localhost", "source": "magic"}), 422, "invalid source")
	ulla.expect(ulla.do("POST", "/api/admin/domain/certificates", map[string]any{"domain": "localhost", "source": "self_signed"}), 403, "member issues")

	// --- Self-signed for the current domain: served to the proxy at once.
	r = admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{"domain": "LocalHost", "source": "self_signed"}), 200, "self-signed")
	if str(r.body, "state") != "succeeded" || str(r.body["certificate"].(map[string]any), "role") != "current" {
		t.Fatalf("self-signed job: %v", r.body)
	}
	bundle, err := a.Certs.Bundle(ctx, "localhost")
	if err != nil || !strings.Contains(string(bundle), "BEGIN CERTIFICATE") || !strings.Contains(string(bundle), "BEGIN PRIVATE KEY") {
		t.Fatalf("bundle: %v %q", err, bundle)
	}
	if b, _ := a.Certs.Bundle(ctx, "elsewhere.example.com"); b != nil {
		t.Fatal("bundle for an unknown name")
	}
	if b, _ := a.Certs.Bundle(ctx, ""); b != nil {
		t.Fatal("bundle without server name for a host name domain")
	}

	// --- Own certificate for a new domain.
	certPEM, keyPEM := selfIssued(t, "chat.example.com")
	_, otherKey := selfIssued(t, "chat.example.com")
	r = admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{
		"domain": "chat.example.com", "source": "custom", "certificate": certPEM, "private_key": otherKey}), 422, "wrong key")
	if str(r.body, "code") != "tls_key_mismatch" {
		t.Fatalf("wrong key: %v", r.body)
	}
	r = admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{
		"domain": "other.example.com", "source": "custom", "certificate": certPEM, "private_key": keyPEM}), 422, "wrong name")
	if str(r.body, "code") != "tls_name_mismatch" {
		t.Fatalf("wrong name: %v", r.body)
	}
	admin.expect(admin.do("POST", "/api/admin/domain/switch", map[string]any{"domain": "chat.example.com"}), 422, "switch without certificate")
	r = admin.expect(admin.do("POST", "/api/admin/domain/certificates", map[string]any{
		"domain": "chat.example.com", "source": "custom", "certificate": certPEM, "private_key": keyPEM}), 200, "own certificate")
	cert := r.body["certificate"].(map[string]any)
	if str(cert, "role") != "prepared" || cert["trusted"] != false || len(r.body["warnings"].([]any)) != 1 {
		t.Fatalf("own certificate job: %v", r.body)
	}
	if b, _ := a.Certs.Bundle(ctx, "CHAT.example.com."); b == nil {
		t.Fatal("prepared certificate is not served")
	}
	r = admin.expect(admin.do("GET", "/api/admin/domain", nil), 200, "status with two certificates")
	if n := len(r.body["status"].(map[string]any)["certificates"].([]any)); n != 2 {
		t.Fatalf("certificates = %d", n)
	}

	// --- Domain change: stored for the next start, then the server restarts.
	admin.expect(admin.do("POST", "/api/admin/domain/switch", map[string]any{"domain": "localhost"}), 409, "switch to the same domain")
	admin.expect(admin.do("DELETE", "/api/admin/domain/certificates/localhost", nil), 409, "delete current certificate")
	ulla.expect(ulla.do("POST", "/api/admin/domain/switch", map[string]any{"domain": "chat.example.com"}), 403, "member switches")
	r = admin.expect(admin.do("POST", "/api/admin/domain/switch", map[string]any{"domain": "chat.example.com"}), 202, "switch")
	if str(r.body, "public_url") != "https://chat.example.com" || r.body["restarting"] != true {
		t.Fatalf("switch: %v", r.body)
	}
	domain, previous, err := certs.EffectiveDomain(ctx, a.Store, "localhost")
	if err != nil || domain != "chat.example.com" || previous != "localhost" {
		t.Fatalf("effective domain = %q, %q, %v", domain, previous, err)
	}
	if domain, _, _ = certs.EffectiveDomain(ctx, a.Store, "edited.example.com"); domain != "edited.example.com" {
		t.Fatalf(".env edited later: %q", domain)
	}
	// Once .env caught up (update.sh), editing it back to the old domain wins.
	if domain, _, err = certs.SettleDomain(ctx, a.Store, "localhost"); err != nil || domain != "chat.example.com" {
		t.Fatalf("settle before update: %q, %v", domain, err)
	}
	if domain, _, err = certs.SettleDomain(ctx, a.Store, "chat.example.com"); err != nil || domain != "chat.example.com" {
		t.Fatalf("settle after update: %q, %v", domain, err)
	}
	if domain, _, _ = certs.EffectiveDomain(ctx, a.Store, "localhost"); domain != "localhost" {
		t.Fatalf(".env edited back after the update: %q", domain)
	}
	// helium domain reset: .env applies again.
	if ch, err := certs.ResetDomain(ctx, a.Store); err != nil || ch == nil || ch.Domain != "chat.example.com" {
		t.Fatalf("reset: %v, %v", ch, err)
	}
	if domain, previous, _ = certs.EffectiveDomain(ctx, a.Store, "localhost"); domain != "localhost" || previous != "" {
		t.Fatalf("after reset: %q, %q", domain, previous)
	}
	if ch, err := certs.ResetDomain(ctx, a.Store); err != nil || ch != nil {
		t.Fatalf("second reset: %v, %v", ch, err)
	}
	rows, err := a.Store.QueryAudit(ctx, store.AuditFilter{Action: "server.domain_changed", Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit: %d, %v", len(rows), err)
	}

	// --- Unused certificates can be deleted; challenges are public.
	admin.expect(admin.do("DELETE", "/api/admin/domain/certificates/chat.example.com", nil), 204, "delete prepared certificate")
	if res, _ := getPublic(t, base, "/.well-known/acme-challenge/unknown-token"); res.StatusCode != 404 {
		t.Fatalf("unknown challenge: %d", res.StatusCode)
	}
	if r = ulla.expect(ulla.do("GET", "/api/client", nil), 200, "client info"); str(r.body, "url") != "https://localhost" {
		t.Fatalf("client info url: %v", r.body)
	}
}
