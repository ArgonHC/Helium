// Package apps manages the optional apps bundled with Helium: the catalog,
// installation, enabling and disabling, settings and the app permissions
// that administrators grant to roles.
//
// Apps are compiled into the server binary; installing one does not load
// code. An app owns database tables that exist in every installation and
// are emptied when the app is uninstalled.
package apps

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Errors returned to clients.
var (
	ErrUnknownApp       = apperr.NotFound("app_unknown", "This app does not exist.")
	ErrNotInstalled     = apperr.NotFound("app_not_installed", "This app is not installed.")
	ErrDisabled         = apperr.NotFound("app_disabled", "This app is not enabled on this server.")
	ErrAlreadyInstalled = apperr.Conflict("app_installed", "This app is installed already.")
)

// Permission is a permission defined by an app. Administrators grant it to
// roles; the ADMINISTRATOR permission always includes it.
type Permission struct {
	Key string `json:"key"`
	// Seed grants the permission at installation to every role that holds
	// all of these server permissions (0: no role).
	Seed rbac.Permissions `json:"-"`
}

// Definition describes an app.
type Definition struct {
	ID          string       `json:"id"`
	Version     string       `json:"version"`
	Permissions []Permission `json:"permissions"`
}

// App is implemented by every bundled app.
type App interface {
	Definition() Definition
	// DefaultSettings returns the settings of a fresh installation.
	DefaultSettings() json.RawMessage
	// ValidateSettings checks and normalises settings sent by an
	// administrator. current holds the stored settings (for write-only
	// values such as secrets).
	ValidateSettings(ctx context.Context, current, next json.RawMessage) (json.RawMessage, error)
	// AdminSettings returns the settings shown in the admin panel.
	AdminSettings(settings json.RawMessage) any
	// PublicSettings returns the settings every member may read (nil: none).
	PublicSettings(settings json.RawMessage) any
	// Purge deletes the data the app owns (uninstall).
	Purge(ctx context.Context, tx *store.Store) error
	// Changed is called after the app was installed, enabled, disabled,
	// reconfigured or uninstalled.
	Changed(ctx context.Context)
}

// State is the installation of an app.
type State struct {
	Enabled     bool
	Settings    json.RawMessage
	Grants      map[string][]string
	InstalledBy *string
	InstalledAt time.Time
	UpdatedAt   time.Time
}

// View is what members see of an enabled app.
type View struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Settings any    `json:"settings"`
	// Grants maps each app permission to the roles holding it; clients
	// combine it with their own roles.
	Grants map[string][]string `json:"grants"`
}

// AdminView is an app in the admin catalog.
type AdminView struct {
	Definition
	Installed   bool                `json:"installed"`
	Enabled     bool                `json:"enabled"`
	Settings    any                 `json:"settings"`
	Grants      map[string][]string `json:"grants"`
	InstalledBy *string             `json:"installed_by"`
	InstalledAt *time.Time          `json:"installed_at"`
	UpdatedAt   *time.Time          `json:"updated_at"`
}

// Manager holds the catalog and the installed apps (cached in memory).
type Manager struct {
	store *store.Store
	log   *slog.Logger

	catalog []App
	byID    map[string]App

	mu        sync.RWMutex
	installed map[string]State
	listeners []func()
}

// NewManager creates a manager without apps; call Register and Load.
func NewManager(s *store.Store, log *slog.Logger) *Manager {
	return &Manager{store: s, log: log, byID: map[string]App{}, installed: map[string]State{}}
}

// Register adds a bundled app to the catalog.
func (m *Manager) Register(a App) {
	id := a.Definition().ID
	if _, dup := m.byID[id]; dup {
		panic("apps: duplicate app " + id)
	}
	m.catalog = append(m.catalog, a)
	m.byID[id] = a
}

// OnChange registers a function that runs after any app changed.
func (m *Manager) OnChange(fn func()) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

// Load reads the installed apps from the database. Rows of apps that are
// no longer bundled are ignored.
func (m *Manager) Load(ctx context.Context) error {
	list, err := m.store.ListApps(ctx)
	if err != nil {
		return err
	}
	installed := map[string]State{}
	for _, a := range list {
		if _, ok := m.byID[a.ID]; !ok {
			m.log.Warn("ignoring unknown installed app", "app", a.ID)
			continue
		}
		installed[a.ID] = State{Enabled: a.Enabled, Settings: a.Settings, Grants: a.Grants,
			InstalledBy: a.InstalledBy, InstalledAt: a.InstalledAt, UpdatedAt: a.UpdatedAt}
	}
	m.mu.Lock()
	m.installed = installed
	m.mu.Unlock()
	return nil
}

// State returns the installation of an app.
func (m *Manager) State(id string) (State, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.installed[id]
	return st, ok
}

// Enabled reports whether an app is installed and enabled.
func (m *Manager) Enabled(id string) bool {
	st, ok := m.State(id)
	return ok && st.Enabled
}

// Settings returns the stored settings of an enabled app.
func (m *Manager) Settings(id string) (json.RawMessage, error) {
	st, ok := m.State(id)
	if !ok || !st.Enabled {
		return nil, ErrDisabled
	}
	return st.Settings, nil
}

// Allowed reports whether a member holds an app permission: the app must
// be enabled, and the member must be an administrator or have one of the
// granted roles. Timed out members hold no app permissions.
func (m *Manager) Allowed(id, perm string, sub channels.Subject) bool {
	st, ok := m.State(id)
	if !ok || !st.Enabled {
		return false
	}
	base := sub.Base()
	if base&rbac.Administrator != 0 {
		return true
	}
	if sub.TimedOut() {
		return false
	}
	granted := st.Grants[perm]
	for _, r := range sub.Roles {
		if slices.Contains(granted, r.ID) {
			return true
		}
	}
	return false
}

// Views returns the enabled apps as members see them.
func (m *Manager) Views() []View {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []View{}
	for _, a := range m.catalog {
		def := a.Definition()
		st, ok := m.installed[def.ID]
		if !ok || !st.Enabled {
			continue
		}
		out = append(out, View{ID: def.ID, Version: def.Version, Settings: a.PublicSettings(st.Settings), Grants: grantsFor(def, st.Grants)})
	}
	return out
}

// AdminViews returns the whole catalog with the installation state.
func (m *Manager) AdminViews() []AdminView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]AdminView, 0, len(m.catalog))
	for _, a := range m.catalog {
		def := a.Definition()
		v := AdminView{Definition: def, Grants: grantsFor(def, nil)}
		if st, ok := m.installed[def.ID]; ok {
			installedAt, updatedAt := st.InstalledAt, st.UpdatedAt
			v.Installed, v.Enabled = true, st.Enabled
			v.Settings = a.AdminSettings(st.Settings)
			v.Grants = grantsFor(def, st.Grants)
			v.InstalledBy, v.InstalledAt, v.UpdatedAt = st.InstalledBy, &installedAt, &updatedAt
		}
		out = append(out, v)
	}
	return out
}

// AdminView returns one app of the catalog.
func (m *Manager) AdminView(id string) (AdminView, error) {
	for _, v := range m.AdminViews() {
		if v.ID == id {
			return v, nil
		}
	}
	return AdminView{}, ErrUnknownApp
}

// grantsFor lists every permission of an app, also those without roles.
func grantsFor(def Definition, grants map[string][]string) map[string][]string {
	out := make(map[string][]string, len(def.Permissions))
	for _, p := range def.Permissions {
		roles := grants[p.Key]
		if roles == nil {
			roles = []string{}
		}
		out[p.Key] = roles
	}
	return out
}

func (m *Manager) app(id string) (App, error) {
	a, ok := m.byID[id]
	if !ok {
		return nil, ErrUnknownApp
	}
	return a, nil
}

// changed reloads the cache and runs the hooks.
func (m *Manager) changed(ctx context.Context, a App) error {
	if err := m.Load(ctx); err != nil {
		return err
	}
	a.Changed(ctx)
	m.mu.RLock()
	listeners := slices.Clone(m.listeners)
	m.mu.RUnlock()
	for _, fn := range listeners {
		fn()
	}
	return nil
}

// Install installs and enables an app with its default settings. Its
// permissions are granted to the roles that hold their seed permissions.
func (m *Manager) Install(ctx context.Context, id, by string) error {
	a, err := m.app(id)
	if err != nil {
		return err
	}
	roles, err := m.store.ListRoles(ctx)
	if err != nil {
		return err
	}
	grants := map[string][]string{}
	for _, p := range a.Definition().Permissions {
		if p.Seed == 0 {
			continue
		}
		for _, r := range roles {
			if rbac.Permissions(r.Permissions)&rbac.Administrator == 0 && rbac.Permissions(r.Permissions).Has(p.Seed) {
				grants[p.Key] = append(grants[p.Key], r.ID)
			}
		}
	}
	err = m.store.InstallApp(ctx, id, a.DefaultSettings(), grants, by)
	if errors.Is(err, store.ErrConflict) {
		return ErrAlreadyInstalled
	}
	if err != nil {
		return err
	}
	return m.changed(ctx, a)
}

// SetEnabled enables or disables an installed app. Disabled apps keep
// their settings and data.
func (m *Manager) SetEnabled(ctx context.Context, id string, enabled bool) error {
	a, err := m.app(id)
	if err != nil {
		return err
	}
	if err := m.store.SetAppEnabled(ctx, id, enabled); errors.Is(err, store.ErrNotFound) {
		return ErrNotInstalled
	} else if err != nil {
		return err
	}
	return m.changed(ctx, a)
}

// Configure validates and stores new settings and/or grants. A nil value
// keeps the current one; grants may name a subset of the permissions.
func (m *Manager) Configure(ctx context.Context, id string, settings json.RawMessage, grants map[string][]string) error {
	a, err := m.app(id)
	if err != nil {
		return err
	}
	st, ok := m.State(id)
	if !ok {
		return ErrNotInstalled
	}
	def := a.Definition()
	for perm := range grants {
		if !slices.ContainsFunc(def.Permissions, func(p Permission) bool { return p.Key == perm }) {
			return apperr.Invalid("grants."+perm, "This app has no such permission.")
		}
	}
	err = m.store.InTx(ctx, func(tx *store.Store) error {
		if settings != nil {
			clean, err := a.ValidateSettings(ctx, st.Settings, settings)
			if err != nil {
				return err
			}
			if err := tx.SetAppSettings(ctx, id, clean); err != nil {
				return err
			}
		}
		if grants != nil {
			if err := tx.SetAppGrants(ctx, id, grants); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotInstalled
	}
	if err != nil {
		return err
	}
	return m.changed(ctx, a)
}

// Uninstall removes an app and deletes its settings and data.
func (m *Manager) Uninstall(ctx context.Context, id string) error {
	a, err := m.app(id)
	if err != nil {
		return err
	}
	err = m.store.UninstallApp(ctx, id, func(tx *store.Store) error { return a.Purge(ctx, tx) })
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotInstalled
	}
	if err != nil {
		return err
	}
	return m.changed(ctx, a)
}

// Decode parses settings JSON into dst, reporting invalid JSON as a
// validation error of the settings field.
func Decode(raw json.RawMessage, dst any) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		return apperr.Invalid("settings", "The settings are invalid.")
	}
	return nil
}
