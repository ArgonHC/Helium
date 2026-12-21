package certs

import (
	"context"
	"errors"
	"time"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const (
	// maintainIdle is the time between checks when nothing is due.
	maintainIdle = time.Hour
	// proxyWait: the proxy starts after the server (it waits for the
	// health check), so the first certificate waits for it.
	proxyWait = 10 * time.Second
)

var systemActor = &audit.Actor{Username: "system"}

// Run keeps the certificate of the current domain valid until ctx ends:
// it creates a certificate when there is none, renews Let's Encrypt and
// self-signed certificates and removes expired certificates of other
// domains.
func (m *Manager) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-m.wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		timer.Reset(m.maintain(ctx))
	}
}

// Wake runs the maintenance soon.
func (m *Manager) Wake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// maintain runs one maintenance pass and returns when to run again.
func (m *Manager) maintain(ctx context.Context) time.Duration {
	domain, now := m.o.Domain, m.o.Now()
	if gone, err := m.o.Store.DeleteExpiredTLSCertificates(ctx, domain, now); err != nil {
		m.log.Warn("tls: removing expired certificates failed", "error", err)
	} else {
		for _, d := range gone {
			m.forget(d)
			m.log.Info("tls: removed expired certificate", "domain", d)
		}
	}

	c, err := m.o.Store.GetTLSCertificate(ctx, domain)
	if errors.Is(err, store.ErrNotFound) {
		// Never leave the domain without a certificate: a self-signed one
		// keeps the admin panel reachable while Let's Encrypt is asked.
		if c, err = m.createSelfSigned(ctx, domain, nil); err == nil {
			m.log.Info("tls: created a self-signed certificate", "domain", domain)
		}
	}
	if err != nil {
		m.log.Error("tls: loading the certificate failed", "domain", domain, "error", err)
		return time.Minute
	}

	switch m.mode(ctx) {
	case SelfSigned:
		if Source(c.Source) != SelfSigned || renewDue(c.NotBefore, c.NotAfter, now) {
			if c, err = m.createSelfSigned(ctx, domain, nil); err != nil {
				m.log.Error("tls: renewing the self-signed certificate failed", "domain", domain, "error", err)
				return time.Minute
			}
			m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.renewed", Outcome: audit.Success, Actor: systemActor,
				TargetType: "domain", TargetID: domain, Metadata: map[string]any{"source": SelfSigned, "not_after": c.NotAfter}})
		}
		return maintainIdle
	case Custom:
		// Own certificates are replaced by the administrator; the admin
		// page warns before they expire.
		return maintainIdle
	}

	if Source(c.Source) == LetsEncrypt && !renewDue(c.NotBefore, c.NotAfter, now) {
		return maintainIdle
	}
	if IsLocalName(domain) {
		return maintainIdle
	}
	rs, err := m.renewalState(ctx)
	if err != nil {
		return time.Minute
	}
	if rs.NextAttempt != nil && now.Before(*rs.NextAttempt) {
		return min(maintainIdle, rs.NextAttempt.Sub(now))
	}
	if j := m.Job(); j != nil && j.State == JobRunning {
		return time.Minute
	}
	if err := m.checkProxy(ctx, domain); err != nil {
		if m.proxyRetry.IsZero() {
			m.proxyRetry = now
		} else if now.Sub(m.proxyRetry) > 5*time.Minute {
			m.log.Warn("tls: waiting for the reverse proxy before asking Let's Encrypt", "error", err)
			m.proxyRetry = now
		}
		return proxyWait
	}
	m.proxyRetry = time.Time{}

	m.log.Info("tls: requesting a certificate from the ACME CA", "domain", domain, "directory", m.o.ACMEDirectory)
	nop := func(string) {}
	var warnings []Warning
	c, problem := m.obtain(ctx, domain, nil, nop, func(w Warning) { warnings = append(warnings, w) })
	now = m.o.Now()
	if problem != nil {
		rs.LastAttempt, rs.LastError = &now, problem
		rs.Failures++
		wait := renewBackoff(rs.Failures)
		next := now.Add(wait)
		rs.NextAttempt = &next
		m.saveRenewalState(ctx, rs)
		m.log.Warn("tls: obtaining the certificate failed", "domain", domain, "error", problem.Error(), "retry_in", wait.String())
		m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.renewed", Outcome: audit.Failure, Actor: systemActor,
			TargetType: "domain", TargetID: domain, Metadata: map[string]any{"source": LetsEncrypt, "error": problem.Code, "detail": problem.Detail}})
		return wait
	}
	m.saveRenewalState(ctx, &RenewalState{LastAttempt: &now, LastSuccess: &now})
	m.log.Info("tls: obtained a certificate", "domain", domain, "not_after", c.NotAfter)
	m.o.Audit.Log(ctx, audit.Event{Action: "tls.certificate.renewed", Outcome: audit.Success, Actor: systemActor,
		TargetType: "domain", TargetID: domain, Metadata: map[string]any{"source": LetsEncrypt, "issuer": c.Issuer, "not_after": c.NotAfter}})
	return maintainIdle
}

// renewBackoff spaces failed attempts so that Let's Encrypt's limit of
// five failed validations per hour is never reached.
func renewBackoff(failures int) time.Duration {
	steps := []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour, 3 * time.Hour}
	if failures >= 1 && failures <= len(steps) {
		return steps[failures-1]
	}
	return 6 * time.Hour
}
