package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/updates"
)

// ---------------------------------------------------------------------------
// Hierarchy helpers
// ---------------------------------------------------------------------------

func toRBAC(roles []store.Role) []rbac.Role {
	out := make([]rbac.Role, len(roles))
	for i, r := range roles {
		out[i] = rbac.Role{ID: r.ID, Permissions: rbac.Permissions(r.Permissions), Position: r.Position}
	}
	return out
}

func isAdminRoles(roles []store.Role, guest bool) bool {
	return rbac.Base(rbac.Subject{Roles: toRBAC(roles), IsGuest: guest}).Has(rbac.Administrator)
}

// loadTarget loads a user that the actor wants to manage and enforces the
// role hierarchy. Acting on oneself is allowed only when allowSelf is set.
func (a *API) loadTarget(r *http.Request, allowSelf bool) (*store.User, []store.Role, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, nil, err
	}
	ctx := r.Context()
	target, err := a.Store.GetUser(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	roles, err := a.Store.UserRoles(ctx, target.ID)
	if err != nil {
		return nil, nil, err
	}
	actor := userFrom(ctx)
	if target.ID == actor.ID {
		if !allowSelf {
			return nil, nil, apperr.Forbidden("self_action", "You cannot do this to your own account.")
		}
		return target, roles, nil
	}
	if !rbac.CanManage(rolesFrom(ctx), toRBAC(roles)) {
		return nil, nil, apperr.Forbidden("hierarchy", "This user has a role equal to or higher than yours.")
	}
	return target, roles, nil
}

// ensureNotLastAdmin refuses changes that would leave no active administrator.
func (a *API) ensureNotLastAdmin(ctx context.Context, target *store.User, roles []store.Role) error {
	if !isAdminRoles(roles, target.IsGuest) || target.AccountStatus != store.StatusActive {
		return nil
	}
	n, err := a.Store.CountActiveAdministrators(ctx, target.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.Conflict("last_administrator", "The server needs at least one active administrator.")
	}
	return nil
}

func (a *API) userWithRoles(ctx context.Context, u *store.User) (userView, error) {
	roles, err := a.Store.UserRoles(ctx, u.ID)
	if err != nil {
		return userView{}, err
	}
	v := viewUser(u)
	v.RoleIDs = make([]string, len(roles))
	for i, r := range roles {
		v.RoleIDs[i] = r.ID
	}
	return v, nil
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

func (a *API) adminListUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.UserFilter{
		Query: q.Get("q"), Status: q.Get("status"), RoleID: q.Get("role_id"),
		Limit: queryInt(r, "limit", 50, 1, 200), Offset: queryInt(r, "offset", 0, 0, 1_000_000),
	}
	if f.Status != "" && f.Status != store.StatusActive && f.Status != store.StatusDisabled && f.Status != store.StatusPendingApproval {
		a.fail(w, r, apperr.Invalid("status", "Unknown status."))
		return
	}
	if f.RoleID != "" && !isUUID(f.RoleID) {
		a.fail(w, r, apperr.Invalid("role_id", "Invalid role id."))
		return
	}
	list, total, err := a.Store.ListUsers(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]userView, len(list))
	for i := range list {
		out[i] = viewUser(&list[i].User)
		out[i].RoleIDs = list[i].RoleIDs
		if out[i].RoleIDs == nil {
			out[i].RoleIDs = []string{}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out, "total": total, "limit": f.Limit, "offset": f.Offset})
}

func (a *API) adminGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u, err := a.Store.GetUser(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v, err := a.userWithRoles(ctx, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sessions, err := a.Store.ListActiveSessions(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sv := make([]sessionView, len(sessions))
	for i := range sessions {
		sv[i] = viewSession(&sessions[i], "")
	}
	pk, err := a.Store.CountPasskeys(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": v, "sessions": sv, "passkeys": pk})
}

// checkAssignable verifies that the actor may grant every role.
func (a *API) checkAssignable(ctx context.Context, roleIDs []string) ([]store.Role, error) {
	seen := map[string]bool{}
	var out []store.Role
	for _, id := range roleIDs {
		id = strings.ToLower(id)
		if !isUUID(id) {
			return nil, apperr.Invalid("role_ids", "Invalid role id.")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		role, err := a.Store.GetRole(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, apperr.Invalid("role_ids", "Unknown role.")
		}
		if err != nil {
			return nil, err
		}
		if !rbac.CanAssign(rolesFrom(ctx), rbac.Role{ID: role.ID, Permissions: rbac.Permissions(role.Permissions), Position: role.Position}) {
			return nil, apperr.Forbidden("hierarchy", "You cannot assign the role "+role.Name+".")
		}
		out = append(out, *role)
	}
	return out, nil
}

func (a *API) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username       string     `json:"username"`
		Email          string     `json:"email"`
		DisplayName    string     `json:"display_name"`
		Password       string     `json:"password"`
		RoleIDs        []string   `json:"role_ids"`
		IsGuest        bool       `json:"is_guest"`
		GuestExpiresAt *time.Time `json:"guest_expires_at"`
		MFARequired    bool       `json:"mfa_required"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if req.Password == "" {
		a.fail(w, r, apperr.Invalid("password", "An initial password is required."))
		return
	}
	if len(req.RoleIDs) == 0 {
		key := "user"
		if req.IsGuest {
			key = "guest"
		}
		role, err := a.Store.GetRoleBySystemKey(ctx, key)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		req.RoleIDs = []string{role.ID}
	}
	roles, err := a.checkAssignable(ctx, req.RoleIDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.GuestExpiresAt != nil && !req.GuestExpiresAt.After(time.Now()) {
		a.fail(w, r, apperr.Invalid("guest_expires_at", "The expiry must be in the future."))
		return
	}
	ids := make([]string, len(roles))
	for i, role := range roles {
		ids[i] = role.ID
	}
	actor := userFrom(ctx)
	u, err := a.Auth.CreateUser(ctx, auth.CreateUserInput{
		Username: req.Username, Email: req.Email, DisplayName: req.DisplayName, Password: req.Password,
		RoleIDs: ids, IsGuest: req.IsGuest, GuestExpiresAt: req.GuestExpiresAt, MFARequired: req.MFARequired,
		CreatedBy: &actor.ID,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.UserChanged(ctx, u.ID)
	v, err := a.userWithRoles(ctx, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": v})
}

func (a *API) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email          *string    `json:"email"`
		DisplayName    *string    `json:"display_name"`
		MFARequired    *bool      `json:"mfa_required"`
		GuestExpiresAt *time.Time `json:"guest_expires_at"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	target, _, err := a.loadTarget(r, true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	email, displayName, mfaRequired, guestExp := target.Email, target.DisplayName, target.MFARequired, target.GuestExpiresAt
	changed := map[string]any{}
	if req.Email != nil {
		if email, err = auth.NormalizeEmail(*req.Email); err != nil {
			a.fail(w, r, err)
			return
		}
		changed["email"] = email
	}
	if req.DisplayName != nil {
		if displayName, err = auth.ValidateDisplayName(*req.DisplayName); err != nil {
			a.fail(w, r, err)
			return
		}
		changed["display_name"] = displayName
	}
	if req.MFARequired != nil {
		mfaRequired = *req.MFARequired
		changed["mfa_required"] = mfaRequired
	}
	if req.GuestExpiresAt != nil {
		if !target.IsGuest {
			a.fail(w, r, apperr.Invalid("guest_expires_at", "Only guest accounts expire."))
			return
		}
		guestExp = req.GuestExpiresAt
		changed["guest_expires_at"] = guestExp
	}
	ctx := r.Context()
	u, err := a.Store.AdminUpdateUser(ctx, target.ID, email, displayName, mfaRequired, guestExp)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			err = apperr.Conflict("email_taken", "This e-mail address is already in use.")
		}
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "user.updated", TargetType: "user", TargetID: u.ID, Metadata: changed})
	a.Hub.UserChanged(ctx, u.ID)
	v, err := a.userWithRoles(ctx, u)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": v})
}

// adminSetStatus returns a handler that moves a user to status. If from is
// set, the user must currently have that status.
func (a *API) adminSetStatus(status, action, from string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target, roles, err := a.loadTarget(r, false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if from != "" && target.AccountStatus != from {
			a.fail(w, r, apperr.Conflict("invalid_status", "The account is not in the expected state."))
			return
		}
		ctx := r.Context()
		if status == store.StatusDisabled {
			if err := a.ensureNotLastAdmin(ctx, target, roles); err != nil {
				a.fail(w, r, err)
				return
			}
		}
		actor := userFrom(ctx)
		u, err := a.Store.SetAccountStatus(ctx, target.ID, status, &actor.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		a.Auth.InvalidateUser(ctx, u.ID)
		if status == store.StatusDisabled {
			if _, err := a.Auth.RevokeAllSessions(ctx, u.ID, "", "account_disabled"); err != nil {
				a.fail(w, r, err)
				return
			}
		}
		a.Audit.Log(ctx, audit.Event{Action: action, TargetType: "user", TargetID: u.ID,
			Metadata: map[string]any{"username": u.Username, "previous_status": target.AccountStatus}})
		if status == store.StatusDisabled {
			a.Hub.UserRemoved(u.ID, "account_disabled")
		} else {
			a.Hub.UserChanged(ctx, u.ID)
		}
		v, err := a.userWithRoles(ctx, u)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": v})
	}
}

func (a *API) adminSetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	target, _, err := a.loadTarget(r, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.Auth.SetPasswordAdmin(ctx, target, req.Password); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "user.password.reset", TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"username": target.Username}})
	a.Hub.DisconnectUser(target.ID, "password_reset")
	noContent(w)
}

func (a *API) adminRevokeSessions(w http.ResponseWriter, r *http.Request) {
	target, _, err := a.loadTarget(r, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	n, err := a.Auth.RevokeAllSessions(ctx, target.ID, "", "admin")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "auth.session.revoked_all", TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"count": n, "by_admin": true}})
	a.Hub.DisconnectUser(target.ID, "sessions_revoked")
	writeJSON(w, http.StatusOK, map[string]any{"revoked": n})
}

func (a *API) adminResetMFA(w http.ResponseWriter, r *http.Request) {
	target, _, err := a.loadTarget(r, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Auth.ResetMFA(r.Context(), target); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.DisconnectUser(target.ID, "mfa_reset")
	noContent(w)
}

func (a *API) adminSetRoles(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RoleIDs []string `json:"role_ids"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.RoleIDs) == 0 {
		a.fail(w, r, apperr.Invalid("role_ids", "A user needs at least one role."))
		return
	}
	target, current, err := a.loadTarget(r, true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	wanted, err := a.checkAssignable(ctx, req.RoleIDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	want := map[string]bool{}
	for _, role := range wanted {
		want[role.ID] = true
	}
	have := map[string]bool{}
	var added, removed []string
	for _, role := range current {
		have[role.ID] = true
		if !want[role.ID] {
			if !rbac.CanAssign(rolesFrom(ctx), toRBAC([]store.Role{role})[0]) {
				a.fail(w, r, apperr.Forbidden("hierarchy", "You cannot remove the role "+role.Name+"."))
				return
			}
			removed = append(removed, role.ID)
		}
	}
	for _, role := range wanted {
		if !have[role.ID] {
			added = append(added, role.ID)
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		v, err := a.userWithRoles(ctx, target)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": v})
		return
	}
	if isAdminRoles(current, target.IsGuest) && !isAdminRoles(wanted, target.IsGuest) {
		if err := a.ensureNotLastAdmin(ctx, target, current); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	actor := userFrom(ctx)
	err = a.Store.InTx(ctx, func(tx *store.Store) error {
		for _, id := range removed {
			if err := tx.RemoveUserRole(ctx, target.ID, id); err != nil {
				return err
			}
		}
		for _, id := range added {
			if err := tx.AddUserRole(ctx, target.ID, id, &actor.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "user.roles.changed", TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"added": added, "removed": removed}})
	a.Hub.UserChanged(ctx, target.ID)
	v, err := a.userWithRoles(ctx, target)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": v})
}

func (a *API) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	target, roles, err := a.loadTarget(r, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.ensureNotLastAdmin(ctx, target, roles); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.Auth.RevokeAllSessions(ctx, target.ID, "", "admin"); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.DeleteUser(ctx, target.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Auth.InvalidateUser(ctx, target.ID)
	a.Audit.Log(ctx, audit.Event{Action: "user.deleted", TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"username": target.Username}})
	a.Hub.UserDeleted(target.ID)
	noContent(w)
}

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

func (a *API) adminListRoles(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListRoles(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]roleView, len(list))
	for i := range list {
		out[i] = viewRole(&list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": out, "permissions": permissionCatalog()})
}

func permissionCatalog() []map[string]any {
	var out []map[string]any
	for bit := 0; bit < 31; bit++ {
		p := rbac.Permissions(1) << bit
		out = append(out, map[string]any{"bit": bit, "value": int64(p), "name": p.Names()[0]})
	}
	return out
}

type roleRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Permissions *int64  `json:"permissions"`
	Position    *int    `json:"position"`
	Color       *int    `json:"color"`
	ClearColor  bool    `json:"clear_color"`
	Hoist       *bool   `json:"hoist"`
	Mentionable *bool   `json:"mentionable"`
}

// apply merges the request into in and validates the result.
func (req *roleRequest) apply(in *store.RoleInput) error {
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 64 {
			return apperr.Invalid("name", "Role names have 1-64 characters.")
		}
		in.Name = name
	}
	if req.Description != nil {
		d := strings.TrimSpace(*req.Description)
		if utf8.RuneCountInString(d) > 256 {
			return apperr.Invalid("description", "The description must be at most 256 characters.")
		}
		if d == "" {
			in.Description = nil
		} else {
			in.Description = &d
		}
	}
	if req.Permissions != nil {
		if !rbac.Valid(*req.Permissions) {
			return apperr.Invalid("permissions", "Unknown permission bits.")
		}
		in.Permissions = *req.Permissions
	}
	if req.Position != nil {
		if *req.Position < 0 || *req.Position > 10000 {
			return apperr.Invalid("position", "The position must be between 0 and 10000.")
		}
		in.Position = *req.Position
	}
	if req.ClearColor {
		in.Color = nil
	} else if req.Color != nil {
		if *req.Color < 0 || *req.Color > 0xFFFFFF {
			return apperr.Invalid("color", "The color must be an RGB value.")
		}
		in.Color = req.Color
	}
	if req.Hoist != nil {
		in.Hoist = *req.Hoist
	}
	if req.Mentionable != nil {
		in.Mentionable = *req.Mentionable
	}
	if in.Name == "" {
		return apperr.Invalid("name", "A role name is required.")
	}
	return nil
}

func roleConflict(err error) error {
	if errors.Is(err, store.ErrConflict) {
		return apperr.Conflict("role_name_taken", "A role with this name already exists.")
	}
	return err
}

func (a *API) adminCreateRole(w http.ResponseWriter, r *http.Request) {
	var req roleRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	in := store.RoleInput{}
	if err := req.apply(&in); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if !rbac.CanAssign(rolesFrom(ctx), rbac.Role{Permissions: rbac.Permissions(in.Permissions), Position: in.Position}) {
		a.fail(w, r, apperr.Forbidden("hierarchy", "Roles must be below your own and may only contain permissions you have."))
		return
	}
	role, err := a.Store.CreateRole(ctx, in)
	if err != nil {
		a.fail(w, r, roleConflict(err))
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "role.created", TargetType: "role", TargetID: role.ID,
		Metadata: map[string]any{"name": role.Name, "permissions": role.Permissions, "position": role.Position}})
	writeJSON(w, http.StatusCreated, map[string]any{"role": viewRole(role)})
}

func (a *API) adminUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req roleRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	old, err := a.Store.GetRole(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	in := store.RoleInput{Name: old.Name, Description: old.Description, Permissions: old.Permissions,
		Position: old.Position, Color: old.Color, Hoist: old.Hoist, Mentionable: old.Mentionable}
	if err := req.apply(&in); err != nil {
		a.fail(w, r, err)
		return
	}
	actorRoles := rolesFrom(ctx)
	if !rbac.CanAssign(actorRoles, rbac.Role{ID: old.ID, Permissions: rbac.Permissions(old.Permissions), Position: old.Position}) ||
		!rbac.CanAssign(actorRoles, rbac.Role{ID: old.ID, Permissions: rbac.Permissions(in.Permissions), Position: in.Position}) {
		a.fail(w, r, apperr.Forbidden("hierarchy", "Roles must be below your own and may only contain permissions you have."))
		return
	}
	if old.SystemKey != nil && *old.SystemKey == "administrator" && rbac.Permissions(in.Permissions)&rbac.Administrator == 0 {
		a.fail(w, r, apperr.Invalid("permissions", "The Administrator role must keep the ADMINISTRATOR permission."))
		return
	}
	if rbac.Permissions(old.Permissions)&rbac.Administrator != 0 && rbac.Permissions(in.Permissions)&rbac.Administrator == 0 {
		// Removing ADMINISTRATOR from a custom role must not strand the server.
		if err := a.ensureAdminsWithoutRole(ctx, old.ID); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	role, err := a.Store.UpdateRole(ctx, id, in)
	if err != nil {
		a.fail(w, r, roleConflict(err))
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "role.updated", TargetType: "role", TargetID: role.ID,
		Metadata: map[string]any{
			"name": role.Name, "permissions_before": old.Permissions, "permissions": role.Permissions,
			"position_before": old.Position, "position": role.Position,
		}})
	a.Hub.RolesChanged(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"role": viewRole(role)})
}

// ensureAdminsWithoutRole checks that some active administrator keeps the
// ADMINISTRATOR permission through a role other than roleID.
func (a *API) ensureAdminsWithoutRole(ctx context.Context, roleID string) error {
	var n int
	err := a.Store.Pool().QueryRow(ctx, `
		SELECT count(DISTINCT u.id) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles r ON r.id = ur.role_id
		WHERE (r.permissions & 1) = 1 AND r.id <> $1 AND u.account_status = 'active' AND NOT u.is_guest`, roleID).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.Conflict("last_administrator", "The server needs at least one active administrator.")
	}
	return nil
}

func (a *API) adminDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	role, err := a.Store.GetRole(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if role.SystemKey != nil {
		a.fail(w, r, apperr.Conflict("system_role", "Built-in roles cannot be deleted."))
		return
	}
	if !rbac.CanAssign(rolesFrom(ctx), rbac.Role{ID: role.ID, Permissions: rbac.Permissions(role.Permissions), Position: role.Position}) {
		a.fail(w, r, apperr.Forbidden("hierarchy", "This role is not below your own."))
		return
	}
	if rbac.Permissions(role.Permissions)&rbac.Administrator != 0 {
		if err := a.ensureAdminsWithoutRole(ctx, role.ID); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if err := a.Store.DeleteRole(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "role.deleted", TargetType: "role", TargetID: id, Metadata: map[string]any{"name": role.Name}})
	a.Hub.RolesChanged(ctx)
	noContent(w)
}

// ---------------------------------------------------------------------------
// Invites
// ---------------------------------------------------------------------------

func (a *API) adminListInvites(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1" || r.URL.Query().Get("all") == "true"
	list, err := a.Store.ListInvites(r.Context(), all)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	now := time.Now()
	out := make([]inviteView, len(list))
	for i := range list {
		out[i] = viewInvite(&list[i], now)
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": out})
}

func (a *API) adminCreateInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Label          string `json:"label"`
		RoleID         string `json:"role_id"`
		CreatesGuest   bool   `json:"creates_guest"`
		GuestTTLHours  *int   `json:"guest_ttl_hours"`
		MaxUses        *int   `json:"max_uses"`
		ExpiresInHours *int   `json:"expires_in_hours"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	n := store.NewInvite{CreatesGuest: req.CreatesGuest}
	if label := strings.TrimSpace(req.Label); label != "" {
		if utf8.RuneCountInString(label) > 128 {
			a.fail(w, r, apperr.Invalid("label", "The label must be at most 128 characters."))
			return
		}
		n.Label = &label
	}
	if req.RoleID != "" {
		roles, err := a.checkAssignable(ctx, []string{req.RoleID})
		if err != nil {
			a.fail(w, r, err)
			return
		}
		n.RoleID = &roles[0].ID
	}
	if req.GuestTTLHours != nil {
		if !req.CreatesGuest || *req.GuestTTLHours < 1 || *req.GuestTTLHours > 8760 {
			a.fail(w, r, apperr.Invalid("guest_ttl_hours", "Guest lifetime is 1-8760 hours and only valid for guest invites."))
			return
		}
		n.GuestTTLHours = req.GuestTTLHours
	}
	if req.MaxUses != nil {
		if *req.MaxUses < 1 || *req.MaxUses > 10000 {
			a.fail(w, r, apperr.Invalid("max_uses", "Maximum uses must be between 1 and 10000."))
			return
		}
		n.MaxUses = req.MaxUses
	}
	if req.ExpiresInHours != nil {
		if *req.ExpiresInHours < 1 || *req.ExpiresInHours > 24*365 {
			a.fail(w, r, apperr.Invalid("expires_in_hours", "Expiry must be between 1 hour and 1 year."))
			return
		}
		t := time.Now().Add(time.Duration(*req.ExpiresInHours) * time.Hour)
		n.ExpiresAt = &t
	}
	code := keys.RandomToken(18) // 24 URL-safe characters, 144 bits
	n.CodeHash = auth.InviteHash(code)
	n.CodeHint = code[:6]
	actor := userFrom(ctx)
	n.CreatedBy = &actor.ID
	inv, err := a.Store.CreateInvite(ctx, n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "invite.created", TargetType: "invite", TargetID: inv.ID,
		Metadata: map[string]any{"role_id": inv.RoleID, "guest": inv.CreatesGuest, "max_uses": inv.MaxUses, "expires_at": inv.ExpiresAt}})
	v := viewInvite(inv, time.Now())
	v.Code = code
	v.URL = a.Config.PublicURL + "/invite/" + code
	writeJSON(w, http.StatusCreated, map[string]any{"invite": v})
}

func (a *API) adminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.Store.RevokeInvite(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "invite.revoked", TargetType: "invite", TargetID: id})
	noContent(w)
}

// ---------------------------------------------------------------------------
// Server settings
// ---------------------------------------------------------------------------

func (a *API) adminGetSettings(w http.ResponseWriter, r *http.Request) {
	all, err := a.Settings.Editable(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": all})
}

func (a *API) adminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var changes map[string]json.RawMessage
	if err := decode(w, r, &changes); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(changes) == 0 {
		a.fail(w, r, apperr.Invalid("settings", "No changes given."))
		return
	}
	ctx := r.Context()
	before, err := a.Settings.Editable(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// Normalise JSON so that the audit log stores compact values.
	for k, v := range changes {
		var tmp any
		if err := json.Unmarshal(v, &tmp); err != nil {
			a.fail(w, r, apperr.Invalid(k, "Invalid value."))
			return
		}
		b, err := json.Marshal(tmp)
		if err != nil {
			a.fail(w, r, apperr.Invalid(k, "Invalid value."))
			return
		}
		changes[k] = b
	}
	actor := userFrom(ctx)
	if err := a.Settings.Update(ctx, changes, &actor.ID); err != nil {
		var ve *settings.ValidationError
		if errors.As(err, &ve) {
			a.fail(w, r, apperr.Invalid(ve.Key, ve.Err.Error()))
			return
		}
		a.fail(w, r, err)
		return
	}
	diff := map[string]any{}
	for k, v := range changes {
		diff[k] = map[string]json.RawMessage{"from": before[k], "to": v}
	}
	a.Audit.Log(ctx, audit.Event{Action: "settings.updated", TargetType: "settings", Metadata: map[string]any{"changes": diff}})
	serverChanged, bannersChanged := false, false
	for k := range changes {
		switch {
		case strings.HasPrefix(k, "server."):
			serverChanged = true
		case k == settings.DashboardBannerInterval:
			bannersChanged = true
		}
	}
	if serverChanged {
		a.Hub.ServerChanged(ctx)
	}
	if bannersChanged {
		a.Hub.BannersChanged(ctx)
	}
	after, err := a.Settings.Editable(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": after})
}

// ---------------------------------------------------------------------------
// Audit log
// ---------------------------------------------------------------------------

func parseTimeParam(r *http.Request, key string) (*time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, apperr.Invalid(key, "Use an RFC 3339 timestamp.")
	}
	return &t, nil
}

func (a *API) adminAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.AuditFilter{
		Action: q.Get("action"), ActorID: q.Get("actor_id"), TargetID: q.Get("target_id"),
		Outcome: q.Get("outcome"), IP: q.Get("ip"), Text: q.Get("q"), Limit: queryInt(r, "limit", 100, 1, 500),
	}
	if f.ActorID != "" && !isUUID(f.ActorID) {
		a.fail(w, r, apperr.Invalid("actor_id", "Invalid user id."))
		return
	}
	if f.Outcome != "" && f.Outcome != audit.Success && f.Outcome != audit.Failure && f.Outcome != audit.Denied {
		a.fail(w, r, apperr.Invalid("outcome", "Unknown outcome."))
		return
	}
	if f.IP != "" {
		if _, err := netip.ParsePrefix(f.IP); err != nil {
			if _, err := netip.ParseAddr(f.IP); err != nil {
				a.fail(w, r, apperr.Invalid("ip", "Use an IP address or CIDR range."))
				return
			}
		}
	}
	if len(f.Text) > 200 || len(f.Action) > 100 || len(f.TargetID) > 100 {
		a.fail(w, r, apperr.Invalid("q", "The search term is too long."))
		return
	}
	var err error
	if f.From, err = parseTimeParam(r, "from"); err != nil {
		a.fail(w, r, err)
		return
	}
	if f.To, err = parseTimeParam(r, "to"); err != nil {
		a.fail(w, r, err)
		return
	}
	if v := q.Get("before"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 1 {
			a.fail(w, r, apperr.Invalid("before", "Invalid cursor."))
			return
		}
		f.BeforeID = id
	}
	entries, err := a.Store.QueryAudit(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if entries == nil {
		entries = []store.AuditEntry{}
	}
	resp := map[string]any{"entries": entries, "next_before": nil}
	if len(entries) == f.Limit {
		resp["next_before"] = entries[len(entries)-1].ID
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) adminAuditVerify(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	broken, total, err := a.Store.VerifyAudit(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "audit.verified", Outcome: map[bool]string{true: audit.Success, false: audit.Failure}[broken == nil],
		Metadata: map[string]any{"entries": total, "first_broken_id": broken}})
	writeJSON(w, http.StatusOK, map[string]any{"valid": broken == nil, "entries": total, "first_broken_id": broken})
}

// ---------------------------------------------------------------------------
// Updates and system information
// ---------------------------------------------------------------------------

func (a *API) adminUpdates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Updates.Status(r.Context()))
}

func (a *API) adminUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ok, retry, err := a.Limiter.Allow(ctx, "update-check", ratelimit.UpdateCheck)
	if err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	st, err := a.Updates.Check(ctx)
	a.Audit.Log(ctx, audit.Event{Action: "system.update.checked", Outcome: map[bool]string{true: audit.Success, false: audit.Failure}[err == nil],
		Metadata: map[string]any{"latest": st.LatestVersion, "update_available": st.UpdateAvailable}})
	// A failed check is reported inside the status (error field), not as an
	// HTTP error, so the banner can show the last known state.
	writeJSON(w, http.StatusOK, st)
}

func (a *API) adminSystem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	users, err := a.Store.CountUsers(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var dbVersion string
	_ = a.Store.Pool().QueryRow(ctx, `SHOW server_version`).Scan(&dbVersion)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	stats := a.Store.Pool().Stat()
	writeJSON(w, http.StatusOK, map[string]any{
		"build":          versionInfo(),
		"go_version":     runtime.Version(),
		"started_at":     a.Started,
		"uptime_seconds": int64(time.Since(a.Started).Seconds()),
		"users":          users,
		"postgres":       dbVersion,
		"goroutines":     runtime.NumGoroutine(),
		"memory_bytes":   mem.Sys,
		"heap_bytes":     mem.HeapAlloc,
		"db_pool":        map[string]int32{"total": stats.TotalConns(), "idle": stats.IdleConns(), "max": stats.MaxConns()},
		"domain":         a.Config.Domain,
		"update_command": updates.UpdateCommand,
	})
}
