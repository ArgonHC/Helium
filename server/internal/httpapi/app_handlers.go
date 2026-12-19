package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
)

// ---------------------------------------------------------------------------
// Apps: catalog and administration (MANAGE_SERVER)
// ---------------------------------------------------------------------------

func appID(r *http.Request) string {
	return strings.ToLower(chi.URLParam(r, "app"))
}

func (a *API) listApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": a.Apps.Views()})
}

func (a *API) adminListApps(w http.ResponseWriter, r *http.Request) {
	// Grants of deleted roles disappear by cascade; reload to show that.
	if err := a.Apps.Load(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	roles, err := a.Store.ListRoles(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// The roles permissions can be granted to (MANAGE_SERVER may not list
	// roles otherwise). Administrators hold every app permission anyway.
	type grantable struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Color    *int   `json:"color"`
		Position int    `json:"position"`
	}
	list := []grantable{}
	for _, role := range roles {
		if rbac.Permissions(role.Permissions)&rbac.Administrator == 0 {
			list = append(list, grantable{ID: role.ID, Name: role.Name, Color: role.Color, Position: role.Position})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": a.Apps.AdminViews(), "roles": list})
}

func (a *API) writeAdminApp(w http.ResponseWriter, r *http.Request, status int, id string) {
	v, err := a.Apps.AdminView(id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{"app": v})
}

func (a *API) adminInstallApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := appID(r)
	if err := a.Apps.Install(ctx, id, userFrom(ctx).ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.installed", TargetType: "app", TargetID: id})
	a.writeAdminApp(w, r, http.StatusCreated, id)
}

type appUpdateRequest struct {
	Enabled  *bool               `json:"enabled"`
	Settings json.RawMessage     `json:"settings"`
	Grants   map[string][]string `json:"grants"`
}

func (a *API) adminUpdateApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := appID(r)
	var req appUpdateRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Settings) > 0 && string(req.Settings) == "null" {
		req.Settings = nil
	}
	for perm, roles := range req.Grants {
		if roles == nil {
			req.Grants[perm] = []string{}
		}
		for _, role := range roles {
			if !isUUID(role) {
				a.fail(w, r, apperr.Invalid("grants."+perm, "Unknown role."))
				return
			}
		}
	}
	if req.Settings != nil || req.Grants != nil {
		if err := a.Apps.Configure(ctx, id, req.Settings, req.Grants); err != nil {
			a.fail(w, r, err)
			return
		}
		meta := map[string]any{}
		if req.Settings != nil {
			meta["settings"] = true
		}
		if req.Grants != nil {
			meta["grants"] = req.Grants
		}
		a.Audit.Log(ctx, audit.Event{Action: "app.configured", TargetType: "app", TargetID: id, Metadata: meta})
	}
	if req.Enabled != nil {
		if st, ok := a.Apps.State(id); !ok || st.Enabled != *req.Enabled {
			if err := a.Apps.SetEnabled(ctx, id, *req.Enabled); err != nil {
				a.fail(w, r, err)
				return
			}
			action := "app.disabled"
			if *req.Enabled {
				action = "app.enabled"
			}
			a.Audit.Log(ctx, audit.Event{Action: action, TargetType: "app", TargetID: id})
		}
	}
	a.writeAdminApp(w, r, http.StatusOK, id)
}

func (a *API) adminUninstallApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := appID(r)
	if err := a.Apps.Uninstall(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.uninstalled", TargetType: "app", TargetID: id})
	noContent(w)
}

// ---------------------------------------------------------------------------
// Raid Voices
// ---------------------------------------------------------------------------

func (a *API) raidRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := a.Raid.Assignments(a.subject(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": roles})
}

func (a *API) raidAssign(remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		channelID, err := pathID(r, "id")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		userID, err := pathID(r, "userId")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		var req struct {
			Role string `json:"role"`
		}
		if !remove {
			if err := decode(w, r, &req); err != nil {
				a.fail(w, r, err)
				return
			}
			if req.Role == "" {
				a.fail(w, r, apperr.Invalid("role", "Choose a raid role."))
				return
			}
		}
		if err := a.Raid.Assign(r.Context(), a.subject(r), channelID, userID, req.Role); err != nil {
			a.fail(w, r, err)
			return
		}
		noContent(w)
	}
}

func (a *API) raidClear(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Raid.Clear(r.Context(), a.subject(r), channelID); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}
