package certs

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/ArgonHC/Helium/server/internal/store"
)

// acmeAccount is stored in the internal setting tls.acme_account.
type acmeAccount struct {
	// Key is the sealed PKCS #8 account key.
	Key       []byte `json:"key"`
	URL       string `json:"url,omitempty"`
	Directory string `json:"directory,omitempty"`
}

const accountKeyAAD = "acme-account"

// obtain gets a certificate for domain from the ACME CA (HTTP-01) and
// stores it. step reports progress and warn adds hints.
func (m *Manager) obtain(ctx context.Context, domain string, by *string, step func(string), warn func(Warning)) (*store.TLSCertificate, *Problem) {
	m.issueMu.Lock()
	defer m.issueMu.Unlock()

	step(StepDNS)
	if p := m.checkDNS(ctx, domain, warn); p != nil {
		return nil, p
	}
	step(StepProxy)
	if err := m.checkProxy(ctx, domain); err != nil {
		return nil, &Problem{Code: "proxy_unreachable", Detail: err.Error()}
	}
	step(StepAccount)
	client, err := m.acmeClient(ctx)
	if err != nil {
		return nil, acmeProblem(err)
	}
	step(StepChallenge)
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domain))
	if err != nil {
		return nil, acmeProblem(err)
	}
	for _, u := range order.AuthzURLs {
		z, err := client.GetAuthorization(ctx, u)
		if err != nil {
			return nil, acmeProblem(err)
		}
		if z.Status == acme.StatusValid {
			continue
		}
		var chal *acme.Challenge
		for _, c := range z.Challenges {
			if c.Type == "http-01" {
				chal = c
				break
			}
		}
		if chal == nil {
			return nil, &Problem{Code: "acme_failed", Detail: "The CA offers no http-01 challenge for " + domain + "."}
		}
		keyAuth, err := client.HTTP01ChallengeResponse(chal.Token)
		if err != nil {
			return nil, acmeProblem(err)
		}
		m.tokens.Store(chal.Token, keyAuth)
		defer m.tokens.Delete(chal.Token)
		if _, err := client.Accept(ctx, chal); err != nil {
			return nil, acmeProblem(err)
		}
		if _, err := client.WaitAuthorization(ctx, z.URI); err != nil {
			return nil, acmeProblem(err)
		}
	}
	step(StepFinalize)
	if order, err = client.WaitOrder(ctx, order.URI); err != nil {
		return nil, acmeProblem(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, &Problem{Code: "acme_failed", Detail: err.Error()}
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{domain}}, key)
	if err != nil {
		return nil, &Problem{Code: "acme_failed", Detail: err.Error()}
	}
	der, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return nil, acmeProblem(err)
	}
	if len(der) == 0 {
		return nil, &Problem{Code: "acme_failed", Detail: "The CA sent no certificate."}
	}
	leaf, err := x509.ParseCertificate(der[0])
	if err != nil || leaf.VerifyHostname(domain) != nil {
		return nil, &Problem{Code: "acme_failed", Detail: "The CA sent a certificate for another name."}
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, &Problem{Code: "acme_failed", Detail: err.Error()}
	}
	c, err := m.save(ctx, domain, LetsEncrypt, der, keyDER, by)
	if err != nil {
		return nil, &Problem{Code: "internal_error", Detail: err.Error()}
	}
	return c, nil
}

// checkDNS makes sure domain has an address record and warns when none of
// them is HELIUM_PUBLIC_IP (a proxy or port forwarding can still work).
func (m *Manager) checkDNS(ctx context.Context, domain string, warn func(Warning)) *Problem {
	lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ips, err := m.o.LookupIP(lctx, domain)
	if err != nil || len(ips) == 0 {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return &Problem{Code: "dns_no_record", Detail: detail}
	}
	if !m.o.PublicIP.IsValid() {
		return nil
	}
	var found bool
	var list []string
	for _, ip := range ips {
		ip = ip.Unmap()
		found = found || ip == m.o.PublicIP.Unmap()
		list = append(list, ip.String())
	}
	if !found {
		slices.Sort(list)
		warn(Warning{Code: "dns_mismatch", Values: slices.Compact(list)})
	}
	return nil
}

// checkProxy sends a challenge request through the reverse proxy and
// checks that it reaches this server, before the CA is asked (failed
// validations count against the CA's rate limits).
func (m *Manager) checkProxy(ctx context.Context, domain string) error {
	if m.o.ProxyHTTPAddr == "" {
		return nil
	}
	token, want := randomID()+randomID(), randomID()
	m.tokens.Store(token, want)
	defer m.tokens.Delete(token)
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, "http://"+m.o.ProxyHTTPAddr+"/.well-known/acme-challenge/"+token, nil)
	if err != nil {
		return err
	}
	req.Host = HostForURL(domain)
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("the reverse proxy at %s is not reachable: %w", m.o.ProxyHTTPAddr, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != want {
		return fmt.Errorf("the reverse proxy at %s does not forward /.well-known/acme-challenge/ to Helium (HTTP %d); update the Caddyfile", m.o.ProxyHTTPAddr, resp.StatusCode)
	}
	return nil
}

// acmeClient returns a client with a registered account.
func (m *Manager) acmeClient(ctx context.Context) (*acme.Client, error) {
	var acct acmeAccount
	var key crypto.Signer
	if raw, err := m.o.Store.GetSetting(ctx, settingAccount); err == nil && json.Unmarshal(raw, &acct) == nil && len(acct.Key) > 0 {
		if der, err := m.box.Open(acct.Key, []byte(accountKeyAAD)); err == nil {
			if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
				key, _ = k.(crypto.Signer)
			}
		}
	}
	if key == nil {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			return nil, err
		}
		if acct.Key, err = m.box.Seal(der, []byte(accountKeyAAD)); err != nil {
			return nil, err
		}
		key, acct.URL = k, ""
	}
	client := &acme.Client{Key: key, DirectoryURL: m.o.ACMEDirectory, UserAgent: m.o.UserAgent}
	// The account may be gone (another CA, or a test CA that was reset):
	// look it up and register it again if needed.
	reg, err := client.GetReg(ctx, "")
	if errors.Is(err, acme.ErrNoAccount) {
		reg, err = m.register(ctx, client)
	}
	if err != nil {
		return nil, err
	}
	if reg.URI != acct.URL || acct.Directory != m.o.ACMEDirectory {
		acct.URL, acct.Directory = reg.URI, m.o.ACMEDirectory
		raw, _ := json.Marshal(acct)
		if err := m.o.Store.SetSetting(ctx, settingAccount, raw, nil); err != nil {
			return nil, err
		}
	}
	return client, nil
}

func (m *Manager) register(ctx context.Context, client *acme.Client) (*acme.Account, error) {
	a := &acme.Account{}
	if m.o.ACMEEmail != "" {
		a.Contact = []string{"mailto:" + m.o.ACMEEmail}
	}
	reg, err := client.Register(ctx, a, acme.AcceptTOS)
	var ae *acme.Error
	if err != nil && len(a.Contact) > 0 && errors.As(err, &ae) && strings.Contains(ae.ProblemType, "Contact") {
		// The CA refuses the address (for example example.com): the
		// address is optional.
		m.log.Warn("tls: the CA refused the contact address, registering without it", "email", m.o.ACMEEmail, "error", ae.Detail)
		reg, err = client.Register(ctx, &acme.Account{}, acme.AcceptTOS)
	}
	if errors.Is(err, acme.ErrAccountAlreadyExists) {
		return client.GetReg(ctx, "")
	}
	return reg, err
}

// acmeProblem turns an ACME error into a Problem.
func acmeProblem(err error) *Problem {
	var aze *acme.AuthorizationError
	var oe *acme.OrderError
	var ae *acme.Error
	switch {
	case errors.As(err, &aze):
		var details []string
		for _, e := range aze.Errors {
			var ce *acme.Error
			if errors.As(e, &ce) && ce.Detail != "" {
				details = append(details, ce.Detail)
			} else {
				details = append(details, e.Error())
			}
		}
		return &Problem{Code: "acme_challenge_failed", Detail: strings.Join(details, "; ")}
	case errors.As(err, &oe):
		if oe.Problem != nil {
			return &Problem{Code: "acme_failed", Detail: oe.Problem.Detail}
		}
		return &Problem{Code: "acme_failed", Detail: "order " + oe.Status}
	case errors.As(err, &ae):
		code := "acme_failed"
		if strings.HasSuffix(ae.ProblemType, ":rateLimited") {
			code = "acme_rate_limited"
		}
		return &Problem{Code: code, Detail: ae.Detail}
	case errors.Is(err, context.DeadlineExceeded):
		return &Problem{Code: "acme_timeout"}
	}
	return &Problem{Code: "acme_unreachable", Detail: err.Error()}
}
