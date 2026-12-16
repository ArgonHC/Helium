package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Recovery codes
// ---------------------------------------------------------------------------

// ReplaceRecoveryCodes deletes all codes of a user and stores new hashes.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID string, hashes [][]byte) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id = $1`, userID); err != nil {
			return err
		}
		for _, h := range hashes {
			if _, err := tx.exec(ctx, `INSERT INTO mfa_recovery_codes (user_id, code_hash) VALUES ($1, $2)`, userID, h); err != nil {
				return err
			}
		}
		return nil
	})
}

// UseRecoveryCode marks a matching unused code as used. Returns false if
// no unused code matches.
func (s *Store) UseRecoveryCode(ctx context.Context, userID string, hash []byte) (bool, error) {
	n, err := s.exec(ctx, `
		UPDATE mfa_recovery_codes SET used_at = now()
		WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL`, userID, hash)
	return n == 1, err
}

// CountUnusedRecoveryCodes returns the number of remaining codes.
func (s *Store) CountUnusedRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM mfa_recovery_codes WHERE user_id = $1 AND used_at IS NULL`, userID).Scan(&n)
	return n, mapErr(err)
}

// DeleteRecoveryCodes removes all codes of a user.
func (s *Store) DeleteRecoveryCodes(ctx context.Context, userID string) error {
	_, err := s.exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id = $1`, userID)
	return err
}

// ---------------------------------------------------------------------------
// Passkeys (WebAuthn credentials)
// ---------------------------------------------------------------------------

// Passkey is a row of webauthn_credentials.
type Passkey struct {
	ID             string
	UserID         string
	CredentialID   []byte
	Name           string
	Credential     []byte // JSON of the full credential record
	BackupEligible bool
	BackupState    bool
	CloneWarning   bool
	SignCount      int64
	Transports     []string
	CreatedAt      time.Time
	LastUsedAt     *time.Time
}

const passkeyColumns = `c.id::text, c.user_id::text, c.credential_id, c.name, c.credential, c.backup_eligible,
	c.backup_state, c.clone_warning, c.sign_count, c.transports, c.created_at, c.last_used_at`

func scanPasskey(row pgx.Row) (*Passkey, error) {
	p := &Passkey{}
	if err := row.Scan(&p.ID, &p.UserID, &p.CredentialID, &p.Name, &p.Credential, &p.BackupEligible,
		&p.BackupState, &p.CloneWarning, &p.SignCount, &p.Transports, &p.CreatedAt, &p.LastUsedAt); err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// ListPasskeys returns the passkeys of a user.
func (s *Store) ListPasskeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.q.Query(ctx, `SELECT `+passkeyColumns+` FROM webauthn_credentials c WHERE c.user_id = $1 ORDER BY c.created_at`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		p, err := scanPasskey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, mapErr(rows.Err())
}

// CountPasskeys returns how many passkeys a user has.
func (s *Store) CountPasskeys(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, userID).Scan(&n)
	return n, mapErr(err)
}

// NewPasskey holds the data of a freshly registered credential.
type NewPasskey struct {
	UserID          string
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          []byte
	SignCount       int64
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	Name            string
	Credential      []byte
}

// CreatePasskey stores a credential.
func (s *Store) CreatePasskey(ctx context.Context, n NewPasskey) (*Passkey, error) {
	if len(n.AAGUID) != 16 {
		n.AAGUID = nil
	}
	if n.Transports == nil {
		n.Transports = []string{}
	}
	return scanPasskey(s.q.QueryRow(ctx, `
		INSERT INTO webauthn_credentials AS c (user_id, credential_id, public_key, attestation_type, aaguid,
			sign_count, transports, backup_eligible, backup_state, name, credential)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING `+passkeyColumns,
		n.UserID, n.CredentialID, n.PublicKey, n.AttestationType, n.AAGUID, n.SignCount, n.Transports,
		n.BackupEligible, n.BackupState, n.Name, n.Credential))
}

// GetPasskeyByCredentialID finds a credential by its WebAuthn id.
func (s *Store) GetPasskeyByCredentialID(ctx context.Context, credentialID []byte) (*Passkey, error) {
	return scanPasskey(s.q.QueryRow(ctx, `SELECT `+passkeyColumns+` FROM webauthn_credentials c WHERE c.credential_id = $1`, credentialID))
}

// UpdatePasskeyAfterLogin stores the new counter and flags.
func (s *Store) UpdatePasskeyAfterLogin(ctx context.Context, id string, signCount int64, backupState, cloneWarning bool, credential []byte) error {
	return s.execOne(ctx, `
		UPDATE webauthn_credentials SET sign_count = $2, backup_state = $3, clone_warning = clone_warning OR $4,
			credential = $5, last_used_at = now()
		WHERE id = $1`, id, signCount, backupState, cloneWarning, credential)
}

// RenamePasskey changes the label of a passkey.
func (s *Store) RenamePasskey(ctx context.Context, userID, id, name string) error {
	return s.execOne(ctx, `UPDATE webauthn_credentials SET name = $3 WHERE id = $2 AND user_id = $1`, userID, id, name)
}

// DeletePasskey removes a passkey of a user.
func (s *Store) DeletePasskey(ctx context.Context, userID, id string) error {
	return s.execOne(ctx, `DELETE FROM webauthn_credentials WHERE id = $2 AND user_id = $1`, userID, id)
}

// ---------------------------------------------------------------------------
// OIDC identities
// ---------------------------------------------------------------------------

// OIDCIdentity links an external identity to a user.
type OIDCIdentity struct {
	ID          string
	UserID      string
	Provider    string
	Subject     string
	Email       *string
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

func scanIdentity(row pgx.Row) (*OIDCIdentity, error) {
	i := &OIDCIdentity{}
	if err := row.Scan(&i.ID, &i.UserID, &i.Provider, &i.Subject, &i.Email, &i.CreatedAt, &i.LastLoginAt); err != nil {
		return nil, mapErr(err)
	}
	return i, nil
}

const identityColumns = `id::text, user_id::text, provider, subject, email::text, created_at, last_login_at`

// GetIdentity finds an identity by provider and subject.
func (s *Store) GetIdentity(ctx context.Context, provider, subject string) (*OIDCIdentity, error) {
	return scanIdentity(s.q.QueryRow(ctx, `SELECT `+identityColumns+` FROM oidc_identities WHERE provider = $1 AND subject = $2`, provider, subject))
}

// CreateIdentity links an identity to a user.
func (s *Store) CreateIdentity(ctx context.Context, userID, provider, subject string, email *string) (*OIDCIdentity, error) {
	return scanIdentity(s.q.QueryRow(ctx, `
		INSERT INTO oidc_identities (user_id, provider, subject, email, last_login_at)
		VALUES ($1, $2, $3, $4, now()) RETURNING `+identityColumns, userID, provider, subject, email))
}

// TouchIdentity records a login through an identity.
func (s *Store) TouchIdentity(ctx context.Context, id string, email *string) error {
	return s.execOne(ctx, `UPDATE oidc_identities SET last_login_at = now(), email = $2 WHERE id = $1`, id, email)
}

// ListIdentities returns the identities linked to a user.
func (s *Store) ListIdentities(ctx context.Context, userID string) ([]OIDCIdentity, error) {
	rows, err := s.q.Query(ctx, `SELECT `+identityColumns+` FROM oidc_identities WHERE user_id = $1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []OIDCIdentity
	for rows.Next() {
		i, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, mapErr(rows.Err())
}

// DeleteIdentity unlinks an identity from a user.
func (s *Store) DeleteIdentity(ctx context.Context, userID, id string) error {
	return s.execOne(ctx, `DELETE FROM oidc_identities WHERE id = $2 AND user_id = $1`, userID, id)
}
