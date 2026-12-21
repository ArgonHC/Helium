package httpapi

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/certs"
)

// Domain and HTTPS certificate (admin page "Domain & certificate").

// acmeChallenge answers Let's Encrypt HTTP-01 challenges.
func (a *API) acmeChallenge(w http.ResponseWriter, r *http.Request) {
	keyAuth, ok := a.Certs.ChallengeResponse(chi.URLParam(r, "token"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(keyAuth))
}

func (a *API) adminGetDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := a.Certs.Status(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	impact, err := a.Store.CountDomainImpact(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     st,
		"env_domain": a.Config.EnvDomain,
		"impact":     impact,
		"oidc":       a.OIDC != nil,
	})
}

// Own certificates are PEM text; a long chain with an RSA key stays far
// below this.
const certificateBodyLimit = 256 << 10

func (a *API) adminIssueCertificate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain      string `json:"domain"`
		Source      string `json:"source"`
		Certificate string `json:"certificate"`
		PrivateKey  string `json:"private_key"`
	}
	if err := decodeLimit(w, r, &req, certificateBodyLimit); err != nil {
		a.fail(w, r, err)
		return
	}
	u := userFrom(r.Context())
	job, err := a.Certs.Issue(r.Context(), certs.IssueRequest{
		Domain: req.Domain, Source: certs.Source(req.Source), CertificatePEM: req.Certificate, KeyPEM: req.PrivateKey, By: &u.ID,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if job.State == certs.JobRunning {
		status = http.StatusAccepted
	}
	writeJSON(w, status, job)
}

func (a *API) adminDeleteCertificate(w http.ResponseWriter, r *http.Request) {
	if err := a.Certs.Discard(r.Context(), chi.URLParam(r, "domain")); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

// adminSwitchDomain stores the new domain and restarts the server, which
// then uses it everywhere (sign-in, passkeys, links, federation).
func (a *API) adminSwitchDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	u := userFrom(r.Context())
	ch, err := a.Certs.Switch(r.Context(), req.Domain, a.Config.EnvDomain, &u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if a.Restart == nil {
		a.fail(w, r, apperr.New(http.StatusInternalServerError, "restart_unavailable", "Restart the server to use the new domain."))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"domain":     ch.Domain,
		"public_url": certs.PublicURL(a.Config.PublicURL, ch.Domain),
		"restarting": true,
	})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	// Give the answer a moment to leave before the graceful shutdown.
	time.AfterFunc(500*time.Millisecond, a.Restart)
}

// movedTo returns the public URL when the request came in on the domain
// used before the last domain change ("" otherwise). The web app then
// redirects to the new address.
func (a *API) movedTo(r *http.Request) string {
	prev := a.Certs.PreviousDomain()
	if prev == "" {
		return ""
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(strings.ToLower(host), "[]"), ".")
	if host != prev {
		return ""
	}
	return a.Config.PublicURL
}
