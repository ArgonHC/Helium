package httpapi

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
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

// ---------------------------------------------------------------------------
// WoW Forever
// ---------------------------------------------------------------------------

func (a *API) wowCharacters(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		userID = userFrom(r.Context()).ID
	} else if !isUUID(userID) {
		a.fail(w, r, apperr.Invalid("user_id", "Unknown user."))
		return
	}
	list, err := a.WoW.Characters(r.Context(), userID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"characters": list})
}

func (a *API) wowMains(w http.ResponseWriter, r *http.Request) {
	mains, err := a.WoW.Mains(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mains": mains})
}

func (a *API) wowAddCharacter(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Character string `json:"character"`
		Region    string `json:"region"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.WoW.Add(r.Context(), a.subject(r), req.Character, strings.ToLower(strings.TrimSpace(req.Region)))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"character": c})
}

func (a *API) wowRefreshCharacter(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.WoW.Refresh(r.Context(), a.subject(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"character": c})
}

func (a *API) wowSetMain(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.WoW.SetMain(r.Context(), a.subject(r), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) wowRemoveCharacter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	gone, err := a.WoW.Remove(ctx, a.subject(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if gone.UserID != userFrom(ctx).ID {
		a.Audit.Log(ctx, audit.Event{Action: "app.wow_forever.character_removed", TargetType: "user", TargetID: gone.UserID,
			Metadata: map[string]any{"character": gone.Name + " " + gone.Surname, "region": gone.Region}})
	}
	noContent(w)
}

// wowClassIcon serves a class icon without a bearer token (for <img> tags);
// the icons are public game assets.
func (a *API) wowClassIcon(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "class"))
	if err != nil || id <= 0 || id > 1000 {
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	f, err := a.WoW.ClassIcon(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	blob, err := a.Files.Open(f)
	if err != nil {
		a.Log.Error("open class icon", "file", f.ID, "error", err)
		a.fail(w, r, apperr.ErrNotFound)
		return
	}
	defer blob.Close()
	h := w.Header()
	h.Set("Content-Type", f.MimeType)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "public, max-age=86400")
	h.Set("ETag", `"`+hex.EncodeToString(f.SHA256[:16])+`"`)
	http.ServeContent(w, r, "", blob.ModTime, blob)
}

// ---------------------------------------------------------------------------
// Soundboard
// ---------------------------------------------------------------------------

func (a *API) listSounds(w http.ResponseWriter, r *http.Request) {
	list, err := a.Sounds.Sounds(r.Context(), a.subject(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sounds": list})
}

// createSound uploads a sound (multipart field "file") with ?name=, ?emoji=
// and ?volume= (percent, default 100).
func (a *API) createSound(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	q := r.URL.Query()
	in := soundboard.SoundInput{Name: q.Get("name"), Volume: soundboard.DefaultVolume}
	if q.Has("emoji") {
		e := q.Get("emoji")
		in.Emoji = &e
	}
	if v := q.Get("volume"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			a.fail(w, r, apperr.Invalid("volume", "Choose a volume between 1 and 100 %."))
			return
		}
		in.Volume = n
	}
	// Check permission and fields before reading the upload.
	if _, err := soundboard.Normalize(in); err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.Apps.Allowed(soundboard.ID, soundboard.PermManage, a.subject(r)) {
		if _, err := a.Apps.Settings(soundboard.ID); err != nil {
			a.fail(w, r, err)
			return
		}
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, soundboard.MaxSoundBytes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	snd, err := a.Sounds.Create(ctx, a.subject(r), in, body)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.soundboard.sound_created", Outcome: audit.Success, TargetType: "sound", TargetID: snd.ID,
		Metadata: map[string]any{"name": snd.Name}})
	writeJSON(w, http.StatusCreated, map[string]any{"sound": snd})
}

func (a *API) updateSound(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in soundboard.SoundInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	snd, err := a.Sounds.Update(ctx, a.subject(r), id, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.soundboard.sound_updated", Outcome: audit.Success, TargetType: "sound", TargetID: snd.ID,
		Metadata: map[string]any{"name": snd.Name}})
	writeJSON(w, http.StatusOK, map[string]any{"sound": snd})
}

func (a *API) deleteSound(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	snd, err := a.Sounds.Delete(ctx, a.subject(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.soundboard.sound_deleted", Outcome: audit.Success, TargetType: "sound", TargetID: snd.ID,
		Metadata: map[string]any{"name": snd.Name}})
	noContent(w)
}

func (a *API) playSound(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Sounds.Play(r.Context(), a.subject(r), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

// ---------------------------------------------------------------------------
// Podcaster
// ---------------------------------------------------------------------------

func (a *API) activeRecordings(w http.ResponseWriter, r *http.Request) {
	list, err := a.Podcaster.Active(a.subject(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recordings": list})
}

// listRecordings pages through recordings, newest first (?before=<id>,
// ?limit=1-100).
func (a *API) listRecordings(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 1, 100)
	list, err := a.Podcaster.List(r.Context(), a.subject(r), r.URL.Query().Get("before"), limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recordings": list, "has_more": len(list) == limit})
}

type startRecordingRequest struct {
	ChannelID string  `json:"channel_id"`
	Title     *string `json:"title"`
}

func (a *API) startRecording(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in startRecordingRequest
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if !isUUID(in.ChannelID) {
		a.fail(w, r, apperr.Invalid("channel_id", "Choose a voice channel."))
		return
	}
	rec, err := a.Podcaster.Start(ctx, a.subject(r), in.ChannelID, in.Title)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"recording": rec})
}

func (a *API) stopRecording(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Podcaster.Stop(r.Context(), a.subject(r), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

type renameRecordingRequest struct {
	Title *string `json:"title"`
}

func (a *API) renameRecording(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in renameRecordingRequest
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	rec, err := a.Podcaster.Rename(r.Context(), a.subject(r), id, in.Title)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recording": rec})
}

func (a *API) deleteRecording(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	rec, err := a.Podcaster.Delete(ctx, a.subject(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "app.podcaster.recording_deleted", Outcome: audit.Success, TargetType: "recording", TargetID: rec.ID,
		Metadata: map[string]any{"channel": rec.ChannelName}})
	noContent(w)
}
