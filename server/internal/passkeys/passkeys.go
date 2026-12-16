// Package passkeys implements WebAuthn registration and authentication
// (passkeys and hardware security keys).
package passkeys

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const ceremonyTTL = 5 * time.Minute

// MaxPasskeysPerUser limits stored credentials per account.
const MaxPasskeysPerUser = 20

// ErrCeremony is returned when a WebAuthn response does not verify.
var ErrCeremony = apperr.Unauthorized("passkey_invalid", "The passkey could not be verified.")

// Service wraps the WebAuthn relying party.
type Service struct {
	wa    *webauthn.WebAuthn
	store *store.Store
	rdb   *redis.Client
}

// New creates the relying party for rpID (the domain) and origin (https://domain[:port]).
func New(s *store.Store, rdb *redis.Client, rpID, origin, displayName string) (*Service, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: displayName,
		RPOrigins:     []string{origin},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTTL, TimeoutUVD: ceremonyTTL},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTTL, TimeoutUVD: ceremonyTTL},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("passkeys: %w", err)
	}
	return &Service{wa: wa, store: s, rdb: rdb}, nil
}

// waUser adapts a Helium user to the webauthn.User interface.
type waUser struct {
	u     *store.User
	creds []webauthn.Credential
	rows  []store.Passkey
}

func (w *waUser) WebAuthnID() []byte {
	id, err := uuid.Parse(w.u.ID)
	if err != nil {
		return []byte(w.u.ID)
	}
	b := id
	return b[:]
}
func (w *waUser) WebAuthnName() string                       { return w.u.Username }
func (w *waUser) WebAuthnDisplayName() string                { return w.u.Name() }
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (s *Service) loadUser(ctx context.Context, u *store.User) (*waUser, error) {
	rows, err := s.store.ListPasskeys(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	w := &waUser{u: u, rows: rows}
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal(r.Credential, &c); err != nil || len(c.ID) == 0 {
			continue
		}
		w.creds = append(w.creds, c)
	}
	return w, nil
}

func (s *Service) saveSession(ctx context.Context, key string, sd *webauthn.SessionData) error {
	b, err := json.Marshal(sd)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, key, b, ceremonyTTL).Err()
}

// takeSession loads and deletes ceremony data (single use).
func (s *Service) takeSession(ctx context.Context, key string) (*webauthn.SessionData, error) {
	b, err := s.rdb.GetDel(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, apperr.Unauthorized("passkey_ceremony_expired", "The passkey request expired. Please try again.")
	}
	if err != nil {
		return nil, err
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(b, &sd); err != nil {
		return nil, err
	}
	return &sd, nil
}

// BeginRegistration returns PublicKeyCredentialCreationOptions for the user.
func (s *Service) BeginRegistration(ctx context.Context, u *store.User) (*protocol.CredentialCreation, error) {
	w, err := s.loadUser(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(w.rows) >= MaxPasskeysPerUser {
		return nil, apperr.Conflict("passkey_limit", fmt.Sprintf("At most %d passkeys can be registered.", MaxPasskeysPerUser))
	}
	exclusions := make([]protocol.CredentialDescriptor, 0, len(w.creds))
	for _, c := range w.creds {
		exclusions = append(exclusions, c.Descriptor())
	}
	creation, sd, err := s.wa.BeginRegistration(w,
		webauthn.WithExclusions(exclusions),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementPreferred,
			UserVerification: protocol.VerificationRequired,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
	)
	if err != nil {
		return nil, fmt.Errorf("passkeys: begin registration: %w", err)
	}
	return creation, s.saveSession(ctx, "wa:reg:"+u.ID, sd)
}

// FinishRegistration verifies the attestation response and stores the passkey.
func (s *Service) FinishRegistration(ctx context.Context, u *store.User, name string, response []byte) (*store.Passkey, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Passkey"
	}
	if utf8.RuneCountInString(name) > 64 {
		return nil, apperr.Invalid("name", "The name must be at most 64 characters.")
	}
	sd, err := s.takeSession(ctx, "wa:reg:"+u.ID)
	if err != nil {
		return nil, err
	}
	w, err := s.loadUser(ctx, u)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return nil, ErrCeremony
	}
	cred, err := s.wa.CreateCredential(w, *sd, parsed)
	if err != nil {
		return nil, ErrCeremony
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}
	p, err := s.store.CreatePasskey(ctx, store.NewPasskey{
		UserID:          u.ID,
		CredentialID:    cred.ID,
		PublicKey:       cred.PublicKey,
		AttestationType: cred.AttestationType,
		AAGUID:          cred.Authenticator.AAGUID,
		SignCount:       int64(cred.Authenticator.SignCount),
		Transports:      transports,
		BackupEligible:  cred.Flags.BackupEligible,
		BackupState:     cred.Flags.BackupState,
		Name:            name,
		Credential:      raw,
	})
	if errors.Is(err, store.ErrConflict) {
		return nil, apperr.Conflict("passkey_exists", "This passkey is already registered.")
	}
	return p, err
}

// BeginLogin starts an assertion for a known user (second factor). key
// binds the ceremony to the MFA challenge.
func (s *Service) BeginLogin(ctx context.Context, u *store.User, key string) (*protocol.CredentialAssertion, error) {
	w, err := s.loadUser(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(w.creds) == 0 {
		return nil, apperr.BadRequest("no_passkeys", "This account has no passkeys.")
	}
	assertion, sd, err := s.wa.BeginLogin(w, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, fmt.Errorf("passkeys: begin login: %w", err)
	}
	return assertion, s.saveSession(ctx, "wa:login:"+key, sd)
}

// FinishLogin verifies an assertion for a known user.
func (s *Service) FinishLogin(ctx context.Context, u *store.User, key string, response []byte) error {
	sd, err := s.takeSession(ctx, "wa:login:"+key)
	if err != nil {
		return err
	}
	w, err := s.loadUser(ctx, u)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return ErrCeremony
	}
	cred, err := s.wa.ValidateLogin(w, *sd, parsed)
	if err != nil {
		return ErrCeremony
	}
	return s.afterLogin(ctx, cred)
}

// BeginDiscoverableLogin starts a passwordless login. It returns the
// assertion options and a ceremony id the client must send back.
func (s *Service) BeginDiscoverableLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error) {
	assertion, sd, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", fmt.Errorf("passkeys: begin discoverable login: %w", err)
	}
	id := keys.RandomToken(24)
	return assertion, id, s.saveSession(ctx, "wa:disc:"+id, sd)
}

// FinishDiscoverableLogin verifies a passwordless assertion and returns the user id.
func (s *Service) FinishDiscoverableLogin(ctx context.Context, ceremonyID string, response []byte) (string, error) {
	if len(ceremonyID) < 16 || len(ceremonyID) > 64 {
		return "", ErrCeremony
	}
	sd, err := s.takeSession(ctx, "wa:disc:"+ceremonyID)
	if err != nil {
		return "", err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return "", ErrCeremony
	}
	var userID string
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		id, err := uuid.FromBytes(userHandle)
		if err != nil {
			return nil, err
		}
		u, err := s.store.GetUser(ctx, id.String())
		if err != nil {
			return nil, err
		}
		userID = u.ID
		return s.loadUser(ctx, u)
	}
	_, cred, err := s.wa.ValidatePasskeyLogin(handler, *sd, parsed)
	if err != nil || userID == "" {
		return "", ErrCeremony
	}
	return userID, s.afterLogin(ctx, cred)
}

func (s *Service) afterLogin(ctx context.Context, cred *webauthn.Credential) error {
	row, err := s.store.GetPasskeyByCredentialID(ctx, cred.ID)
	if err != nil {
		return ErrCeremony
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	if cred.Authenticator.CloneWarning {
		// A non-increasing signature counter indicates a cloned
		// authenticator: refuse the login and flag the credential.
		_ = s.store.UpdatePasskeyAfterLogin(ctx, row.ID, row.SignCount, cred.Flags.BackupState, true, raw)
		return apperr.Unauthorized("passkey_clone_warning", "This passkey looks cloned and was blocked. Contact an administrator.")
	}
	if row.CloneWarning {
		return apperr.Unauthorized("passkey_clone_warning", "This passkey was blocked. Contact an administrator.")
	}
	return s.store.UpdatePasskeyAfterLogin(ctx, row.ID, int64(cred.Authenticator.SignCount), cred.Flags.BackupState, false, raw)
}
