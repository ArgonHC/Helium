package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Role is a row of the roles table.
type Role struct {
	ID          string
	Name        string
	SystemKey   *string
	Description *string
	Permissions int64
	Position    int
	Color       *int
	Hoist       bool
	Mentionable bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const roleColumns = `r.id::text, r.name::text, r.system_key, r.description, r.permissions, r.position,
	r.color, r.hoist, r.mentionable, r.created_at, r.updated_at`

func scanRole(row pgx.Row) (*Role, error) {
	r := &Role{}
	if err := row.Scan(&r.ID, &r.Name, &r.SystemKey, &r.Description, &r.Permissions, &r.Position,
		&r.Color, &r.Hoist, &r.Mentionable, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return r, nil
}

func (s *Store) queryRoles(ctx context.Context, sql string, args ...any) ([]Role, error) {
	rows, err := s.q.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, mapErr(rows.Err())
}

// ListRoles returns all roles, highest position first.
func (s *Store) ListRoles(ctx context.Context) ([]Role, error) {
	return s.queryRoles(ctx, `SELECT `+roleColumns+` FROM roles r ORDER BY r.position DESC, r.name`)
}

// GetRole returns a role by id.
func (s *Store) GetRole(ctx context.Context, id string) (*Role, error) {
	return scanRole(s.q.QueryRow(ctx, `SELECT `+roleColumns+` FROM roles r WHERE r.id = $1`, id))
}

// GetRoleBySystemKey returns one of the built-in roles.
func (s *Store) GetRoleBySystemKey(ctx context.Context, key string) (*Role, error) {
	return scanRole(s.q.QueryRow(ctx, `SELECT `+roleColumns+` FROM roles r WHERE r.system_key = $1`, key))
}

// GetRoleByName finds a role by name (case-insensitive).
func (s *Store) GetRoleByName(ctx context.Context, name string) (*Role, error) {
	return scanRole(s.q.QueryRow(ctx, `SELECT `+roleColumns+` FROM roles r WHERE r.name = $1`, name))
}

// RoleInput holds editable role fields.
type RoleInput struct {
	Name        string
	Description *string
	Permissions int64
	Position    int
	Color       *int
	Hoist       bool
	Mentionable bool
}

// CreateRole inserts a custom role.
func (s *Store) CreateRole(ctx context.Context, in RoleInput) (*Role, error) {
	return scanRole(s.q.QueryRow(ctx, `
		INSERT INTO roles AS r (name, description, permissions, position, color, hoist, mentionable)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+roleColumns,
		in.Name, in.Description, in.Permissions, in.Position, in.Color, in.Hoist, in.Mentionable))
}

// UpdateRole updates a role.
func (s *Store) UpdateRole(ctx context.Context, id string, in RoleInput) (*Role, error) {
	return scanRole(s.q.QueryRow(ctx, `
		UPDATE roles r SET name = $2, description = $3, permissions = $4, position = $5, color = $6,
			hoist = $7, mentionable = $8
		WHERE r.id = $1 RETURNING `+roleColumns,
		id, in.Name, in.Description, in.Permissions, in.Position, in.Color, in.Hoist, in.Mentionable))
}

// DeleteRole removes a custom role. System roles cannot be deleted.
func (s *Store) DeleteRole(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM roles WHERE id = $1 AND system_key IS NULL`, id)
}

// UserRoles returns the roles of a user, highest first.
func (s *Store) UserRoles(ctx context.Context, userID string) ([]Role, error) {
	return s.queryRoles(ctx, `
		SELECT `+roleColumns+` FROM roles r JOIN user_roles ur ON ur.role_id = r.id
		WHERE ur.user_id = $1 ORDER BY r.position DESC`, userID)
}

// AddUserRole grants a role (no-op if already granted).
func (s *Store) AddUserRole(ctx context.Context, userID, roleID string, by *string) error {
	_, err := s.exec(ctx, `INSERT INTO user_roles (user_id, role_id, assigned_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		userID, roleID, by)
	return err
}

// RemoveUserRole revokes a role.
func (s *Store) RemoveUserRole(ctx context.Context, userID, roleID string) error {
	_, err := s.exec(ctx, `DELETE FROM user_roles WHERE user_id = $1 AND role_id = $2`, userID, roleID)
	return err
}

// RoleMember is an active user who holds at least one of some roles, with
// all of their roles (ID, Permissions and Position are set) for permission
// checks.
type RoleMember struct {
	ID      string
	IsGuest bool
	Roles   []Role
}

// RoleMembers lists the active users that hold at least one of the roles.
func (s *Store) RoleMembers(ctx context.Context, roleIDs []string) ([]RoleMember, error) {
	if len(roleIDs) == 0 {
		return nil, nil
	}
	rows, err := s.q.Query(ctx, `
		SELECT u.id::text, u.is_guest, r.id::text, r.permissions, r.position
		FROM users u JOIN user_roles ur ON ur.user_id = u.id JOIN roles r ON r.id = ur.role_id
		WHERE u.account_status = 'active'
		  AND u.id IN (SELECT user_id FROM user_roles WHERE role_id = ANY($1::uuid[]))
		ORDER BY u.id`, roleIDs)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []RoleMember
	for rows.Next() {
		var id string
		var guest bool
		var r Role
		if err := rows.Scan(&id, &guest, &r.ID, &r.Permissions, &r.Position); err != nil {
			return nil, mapErr(err)
		}
		if n := len(out); n == 0 || out[n-1].ID != id {
			out = append(out, RoleMember{ID: id, IsGuest: guest})
		}
		last := &out[len(out)-1]
		last.Roles = append(last.Roles, r)
	}
	return out, mapErr(rows.Err())
}
