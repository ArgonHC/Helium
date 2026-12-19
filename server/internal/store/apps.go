package store

import (
	"context"
	"encoding/json"
	"time"
)

// ---------------------------------------------------------------------------
// Apps
// ---------------------------------------------------------------------------

// App is an installed app (a row of the apps table).
type App struct {
	ID          string
	Enabled     bool
	Settings    json.RawMessage
	InstalledBy *string
	InstalledAt time.Time
	UpdatedAt   time.Time
	// Grants maps an app permission to the ids of the roles that hold it.
	Grants map[string][]string
}

// ListApps returns all installed apps with their grants.
func (s *Store) ListApps(ctx context.Context) ([]App, error) {
	rows, err := s.q.Query(ctx, `SELECT id, enabled, settings, installed_by::text, installed_at, updated_at FROM apps ORDER BY id`)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []App
	index := map[string]int{}
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Enabled, &a.Settings, &a.InstalledBy, &a.InstalledAt, &a.UpdatedAt); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		a.Grants = map[string][]string{}
		index[a.ID] = len(out)
		out = append(out, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	rows, err = s.q.Query(ctx, `SELECT app_id, permission, role_id::text FROM app_grants ORDER BY app_id, permission, role_id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var appID, perm, roleID string
		if err := rows.Scan(&appID, &perm, &roleID); err != nil {
			return nil, mapErr(err)
		}
		if i, ok := index[appID]; ok {
			out[i].Grants[perm] = append(out[i].Grants[perm], roleID)
		}
	}
	return out, mapErr(rows.Err())
}

// InstallApp adds an app with its settings and initial grants. It fails
// with ErrConflict when the app is installed already.
func (s *Store) InstallApp(ctx context.Context, id string, settings json.RawMessage, grants map[string][]string, by string) error {
	return s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.q.Exec(ctx, `INSERT INTO apps (id, settings, installed_by) VALUES ($1, $2, $3)`, id, settings, by); err != nil {
			return mapErr(err)
		}
		for perm, roles := range grants {
			if err := tx.setAppGrants(ctx, id, perm, roles); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetAppEnabled switches an installed app on or off.
func (s *Store) SetAppEnabled(ctx context.Context, id string, enabled bool) error {
	tag, err := s.q.Exec(ctx, `UPDATE apps SET enabled = $2, updated_at = now() WHERE id = $1`, id, enabled)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAppSettings replaces the settings of an installed app.
func (s *Store) SetAppSettings(ctx context.Context, id string, settings json.RawMessage) error {
	tag, err := s.q.Exec(ctx, `UPDATE apps SET settings = $2, updated_at = now() WHERE id = $1`, id, settings)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAppGrants replaces the roles holding one permission of an app.
func (s *Store) SetAppGrants(ctx context.Context, id string, grants map[string][]string) error {
	return s.InTx(ctx, func(tx *Store) error {
		for perm, roles := range grants {
			if err := tx.setAppGrants(ctx, id, perm, roles); err != nil {
				return err
			}
		}
		_, err := tx.q.Exec(ctx, `UPDATE apps SET updated_at = now() WHERE id = $1`, id)
		return mapErr(err)
	})
}

func (s *Store) setAppGrants(ctx context.Context, id, perm string, roles []string) error {
	if _, err := s.q.Exec(ctx, `DELETE FROM app_grants WHERE app_id = $1 AND permission = $2`, id, perm); err != nil {
		return mapErr(err)
	}
	if len(roles) == 0 {
		return nil
	}
	_, err := s.q.Exec(ctx, `INSERT INTO app_grants (app_id, permission, role_id)
		SELECT $1, $2, r.id FROM roles r WHERE r.id = ANY($3::uuid[]) ON CONFLICT DO NOTHING`, id, perm, roles)
	return mapErr(err)
}

// UninstallApp removes an app, its grants and, through purge, the data it
// owns, in one transaction.
func (s *Store) UninstallApp(ctx context.Context, id string, purge func(tx *Store) error) error {
	return s.InTx(ctx, func(tx *Store) error {
		if purge != nil {
			if err := purge(tx); err != nil {
				return err
			}
		}
		tag, err := tx.q.Exec(ctx, `DELETE FROM apps WHERE id = $1`, id)
		if err != nil {
			return mapErr(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Raid Voices
// ---------------------------------------------------------------------------

// RaidAssignment is the raid role of a member in a voice channel.
type RaidAssignment struct {
	ChannelID string
	UserID    string
	RoleKey   string
}

// ListRaidAssignments returns all raid role assignments.
func (s *Store) ListRaidAssignments(ctx context.Context) ([]RaidAssignment, error) {
	rows, err := s.q.Query(ctx, `SELECT channel_id::text, user_id::text, role_key FROM raid_role_assignments`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []RaidAssignment
	for rows.Next() {
		var a RaidAssignment
		if err := rows.Scan(&a.ChannelID, &a.UserID, &a.RoleKey); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, a)
	}
	return out, mapErr(rows.Err())
}

// SetRaidAssignment gives a member a raid role in a channel.
func (s *Store) SetRaidAssignment(ctx context.Context, a RaidAssignment, by string) error {
	_, err := s.q.Exec(ctx, `INSERT INTO raid_role_assignments (channel_id, user_id, role_key, assigned_by)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (channel_id, user_id) DO UPDATE SET role_key = EXCLUDED.role_key,
			assigned_by = EXCLUDED.assigned_by, assigned_at = now()`, a.ChannelID, a.UserID, a.RoleKey, by)
	return mapErr(err)
}

// DeleteRaidAssignment removes the raid role of a member in a channel.
func (s *Store) DeleteRaidAssignment(ctx context.Context, channelID, userID string) error {
	_, err := s.q.Exec(ctx, `DELETE FROM raid_role_assignments WHERE channel_id = $1 AND user_id = $2`, channelID, userID)
	return mapErr(err)
}

// ClearRaidChannel removes all raid roles of a channel.
func (s *Store) ClearRaidChannel(ctx context.Context, channelID string) error {
	_, err := s.q.Exec(ctx, `DELETE FROM raid_role_assignments WHERE channel_id = $1`, channelID)
	return mapErr(err)
}

// PruneRaidRoles removes assignments of roles that no longer exist.
func (s *Store) PruneRaidRoles(ctx context.Context, keep []string) error {
	_, err := s.q.Exec(ctx, `DELETE FROM raid_role_assignments WHERE NOT (role_key = ANY($1::text[]))`, keep)
	return mapErr(err)
}

// DeleteAllRaidAssignments removes every raid role (uninstall).
func (s *Store) DeleteAllRaidAssignments(ctx context.Context) error {
	_, err := s.q.Exec(ctx, `DELETE FROM raid_role_assignments`)
	return mapErr(err)
}
