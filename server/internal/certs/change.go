package certs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// DomainChange records a domain change made in the admin panel (internal
// setting server.domain). It overrides HELIUM_DOMAIN as long as .env still
// contains the domain from before the change (From): once the update
// script wrote the new domain into .env, both agree, and if an
// administrator edits .env by hand later, .env wins.
type DomainChange struct {
	Domain    string    `json:"domain"`
	From      string    `json:"from"`
	Previous  string    `json:"previous"`
	ChangedAt time.Time `json:"changed_at"`
}

// EffectiveDomain returns the domain this server runs under and the
// domain before the last change ("" = none), given HELIUM_DOMAIN.
func EffectiveDomain(ctx context.Context, st *store.Store, envDomain string) (domain, previous string, err error) {
	ch, err := loadChange(ctx, st)
	if err != nil || ch == nil {
		return envDomain, "", err
	}
	domain, previous = ResolveDomain(envDomain, *ch)
	return domain, previous, nil
}

// SettleDomain is EffectiveDomain for the server start. Once .env names the
// new domain (the update script wrote it there), it records that, so a
// later edit of .env back to the old domain wins like any other edit.
func SettleDomain(ctx context.Context, st *store.Store, envDomain string) (domain, previous string, err error) {
	ch, err := loadChange(ctx, st)
	if err != nil || ch == nil {
		return envDomain, "", err
	}
	if envDomain == ch.Domain && ch.From != ch.Domain {
		ch.From = ch.Domain
		value, _ := json.Marshal(ch)
		if err := st.SetSetting(ctx, SettingDomain, value, nil); err != nil {
			return "", "", err
		}
	}
	domain, previous = ResolveDomain(envDomain, *ch)
	return domain, previous, nil
}

// ResetDomain forgets the domain set in the admin panel, so HELIUM_DOMAIN
// and HELIUM_TLS_MODE from .env apply again from the next start on (the
// way back when the new domain does not work). It reports whether there
// was anything to forget.
func ResetDomain(ctx context.Context, st *store.Store) (*DomainChange, error) {
	ch, err := loadChange(ctx, st)
	if err != nil {
		return nil, err
	}
	if _, err := st.DeleteSettings(ctx, SettingDomain, settingMode, settingRenewal); err != nil {
		return nil, err
	}
	return ch, nil
}

func loadChange(ctx context.Context, st *store.Store) (*DomainChange, error) {
	raw, err := st.GetSetting(ctx, SettingDomain)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ch DomainChange
	if json.Unmarshal(raw, &ch) != nil || ch.Domain == "" {
		return nil, nil
	}
	return &ch, nil
}

// ResolveDomain applies a DomainChange to HELIUM_DOMAIN.
func ResolveDomain(envDomain string, ch DomainChange) (domain, previous string) {
	switch envDomain {
	case ch.Domain:
		return envDomain, ch.Previous
	case ch.From:
		return ch.Domain, ch.Previous
	}
	// .env names a third domain: it was edited after the change.
	return envDomain, ""
}

// Errors of a domain change.
var (
	ErrUnchanged          = apperr.Conflict("tls_domain_unchanged", "This is already the domain of the server.")
	ErrMissingCertificate = apperr.New(http.StatusUnprocessableEntity, "tls_certificate_missing",
		"Get a certificate for the new domain first.")
)

// Switch makes domain the domain of this server from the next start on.
// The domain needs a valid certificate; its source is renewed afterwards.
// envDomain is HELIUM_DOMAIN.
func (m *Manager) Switch(ctx context.Context, raw, envDomain string, by *string) (*DomainChange, error) {
	domain, err := NormalizeDomain(raw)
	if err != nil {
		return nil, ErrDomain
	}
	if domain == m.o.Domain {
		return nil, ErrUnchanged
	}
	c, err := m.o.Store.GetTLSCertificate(ctx, domain)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrMissingCertificate
	}
	if err != nil {
		return nil, err
	}
	now := m.o.Now()
	if now.After(c.NotAfter) {
		return nil, ErrExpired
	}
	ch := &DomainChange{Domain: domain, From: envDomain, Previous: m.o.Domain, ChangedAt: now}
	value, _ := json.Marshal(ch)
	mode, _ := json.Marshal(Source(c.Source))
	renewal, _ := json.Marshal(RenewalState{})
	err = m.o.Store.InTx(ctx, func(tx *store.Store) error {
		if err := tx.SetSetting(ctx, SettingDomain, value, by); err != nil {
			return err
		}
		if err := tx.SetSetting(ctx, settingMode, mode, by); err != nil {
			return err
		}
		return tx.SetSetting(ctx, settingRenewal, renewal, by)
	})
	if err != nil {
		return nil, err
	}
	m.o.Audit.Log(ctx, audit.Event{Action: "server.domain_changed", Outcome: audit.Success, TargetType: "domain", TargetID: domain,
		Metadata: map[string]any{"from": m.o.Domain, "to": domain, "source": c.Source}})
	return ch, nil
}
