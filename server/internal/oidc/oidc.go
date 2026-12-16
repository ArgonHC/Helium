// Package oidc implements single sign-on with an OpenID Connect provider
// (authorization code flow with PKCE, state and nonce).
package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/redis/go-redis/v9"
	"golang.org/x/oauth2"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const (
	flowTTL      = 10 * time.Minute
	providerKey  = "oidc"
	linkTokenTTL = 5 * time.Minute
)

// Config configures the provider.
type Config struct {
	ProviderName    string
	IssuerURL       string
	ClientID        string
	ClientSecret    string
	RedirectURL     string
	AutoCreateUsers bool
	AdminGroup      string
}

// Claims are the identity claims used by Helium.
type Claims struct {
	Subject           string   `json:"sub"`
	Email             string   `json:"email"`
	EmailVerified     bool     `json:"email_verified"`
	PreferredUsername string   `json:"preferred_username"`
	Name              string   `json:"name"`
	Groups            []string `json:"groups"`
}

// Service performs the OIDC flow. The provider is discovered lazily so
// that Helium starts even if the identity provider is temporarily down.
type Service struct {
	cfg   Config
	rdb   *redis.Client
	store *store.Store

	mu       sync.Mutex
	provider *gooidc.Provider
	verifier *gooidc.IDTokenVerifier
	oauth    *oauth2.Config
}

// New creates the service.
func New(cfg Config, rdb *redis.Client, s *store.Store) *Service {
	return &Service{cfg: cfg, rdb: rdb, store: s}
}

// ProviderName is shown on the login button.
func (s *Service) ProviderName() string { return s.cfg.ProviderName }

func (s *Service) init(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider != nil {
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := gooidc.NewProvider(dctx, s.cfg.IssuerURL)
	if err != nil {
		return fmt.Errorf("oidc: discovery failed: %w", err)
	}
	s.provider = p
	s.verifier = p.Verifier(&gooidc.Config{ClientID: s.cfg.ClientID})
	s.oauth = &oauth2.Config{
		ClientID:     s.cfg.ClientID,
		ClientSecret: s.cfg.ClientSecret,
		RedirectURL:  s.cfg.RedirectURL,
		Endpoint:     p.Endpoint(),
		Scopes:       []string{gooidc.ScopeOpenID, "profile", "email", "groups"},
	}
	return nil
}

type flowState struct {
	Verifier   string `json:"v"`
	Nonce      string `json:"n"`
	LinkUserID string `json:"l,omitempty"`
	Binding    string `json:"b"`
}

// Start begins a login (or account link) and returns the provider URL plus
// a browser binding value that the caller stores in a short-lived cookie.
func (s *Service) Start(ctx context.Context, linkUserID string) (redirectURL, state, binding string, err error) {
	if err := s.init(ctx); err != nil {
		return "", "", "", apperr.New(502, "oidc_unavailable", "The identity provider is not reachable.")
	}
	state = keys.RandomToken(24)
	binding = keys.RandomToken(24)
	fs := flowState{Verifier: oauth2.GenerateVerifier(), Nonce: keys.RandomToken(24), LinkUserID: linkUserID, Binding: binding}
	b, _ := json.Marshal(fs)
	if err := s.rdb.Set(ctx, "oidc:state:"+state, b, flowTTL).Err(); err != nil {
		return "", "", "", err
	}
	u := s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(fs.Verifier), gooidc.Nonce(fs.Nonce))
	return u, state, binding, nil
}

// Result of a completed callback.
type Result struct {
	Claims     Claims
	LinkUserID string
}

// Callback validates state and binding, exchanges the code and verifies
// the ID token.
func (s *Service) Callback(ctx context.Context, state, binding, code string) (*Result, error) {
	invalid := apperr.BadRequest("oidc_invalid", "The single sign-on response is invalid or expired. Please try again.")
	if state == "" || code == "" || binding == "" {
		return nil, invalid
	}
	if err := s.init(ctx); err != nil {
		return nil, apperr.New(502, "oidc_unavailable", "The identity provider is not reachable.")
	}
	raw, err := s.rdb.GetDel(ctx, "oidc:state:"+state).Bytes()
	if err != nil {
		return nil, invalid
	}
	var fs flowState
	if err := json.Unmarshal(raw, &fs); err != nil || fs.Binding != binding {
		return nil, invalid
	}
	ectx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok, err := s.oauth.Exchange(ectx, code, oauth2.VerifierOption(fs.Verifier))
	if err != nil {
		return nil, invalid
	}
	rawID, ok := tok.Extra("id_token").(string)
	if !ok {
		return nil, invalid
	}
	idt, err := s.verifier.Verify(ectx, rawID)
	if err != nil || idt.Nonce != fs.Nonce {
		return nil, invalid
	}
	var c Claims
	if err := idt.Claims(&c); err != nil || c.Subject == "" {
		return nil, invalid
	}
	// Merge userinfo claims (some providers only put groups there).
	if ui, err := s.provider.UserInfo(ectx, oauth2.StaticTokenSource(tok)); err == nil && ui.Subject == c.Subject {
		var extra Claims
		if err := ui.Claims(&extra); err == nil {
			if len(c.Groups) == 0 {
				c.Groups = extra.Groups
			}
			if c.PreferredUsername == "" {
				c.PreferredUsername = extra.PreferredUsername
			}
			if c.Email == "" {
				c.Email, c.EmailVerified = extra.Email, extra.EmailVerified
			}
			if c.Name == "" {
				c.Name = extra.Name
			}
		}
	}
	return &Result{Claims: c, LinkUserID: fs.LinkUserID}, nil
}

// IsAdmin reports whether the claims grant the administrator role.
func (s *Service) IsAdmin(c Claims) bool {
	if s.cfg.AdminGroup == "" {
		return false
	}
	for _, g := range c.Groups {
		if g == s.cfg.AdminGroup {
			return true
		}
	}
	return false
}

// AutoCreate reports whether unknown identities may create accounts.
func (s *Service) AutoCreate() bool { return s.cfg.AutoCreateUsers }

// Provider returns the identity provider key stored with identities.
func (s *Service) Provider() string { return providerKey }

// NewLinkToken creates a one-time token that lets a signed-in user start
// the browser redirect for linking their account.
func (s *Service) NewLinkToken(ctx context.Context, userID string) (string, error) {
	t := keys.RandomToken(24)
	return t, s.rdb.Set(ctx, "oidc:link:"+t, userID, linkTokenTTL).Err()
}

// ConsumeLinkToken returns the user id for a link token.
func (s *Service) ConsumeLinkToken(ctx context.Context, token string) (string, error) {
	if token == "" || len(token) > 64 {
		return "", errors.New("invalid link token")
	}
	return s.rdb.GetDel(ctx, "oidc:link:"+token).Result()
}

var usernameClean = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// SuggestUsername derives a valid, unused user name from the claims.
func (s *Service) SuggestUsername(ctx context.Context, c Claims) (string, error) {
	base := c.PreferredUsername
	if base == "" {
		base, _, _ = strings.Cut(c.Email, "@")
	}
	base = usernameClean.ReplaceAllString(base, "")
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 3 {
		base = "user"
	}
	candidate := base
	for i := 2; i < 1000; i++ {
		_, err := s.store.GetUserByLogin(ctx, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s%d", base, i)
	}
	return base + strings.ToLower(keys.RandomToken(3)), nil
}
