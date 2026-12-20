package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// subject returns the permission subject of the authenticated user.
func (a *API) subject(r *http.Request) channels.Subject {
	u := userFrom(r.Context())
	return channels.Subject{UserID: u.ID, Roles: rolesFrom(r.Context()), IsGuest: u.IsGuest,
		ServerMuted: u.ServerMuted, ServerDeafened: u.ServerDeafened, TimeoutUntil: u.TimeoutUntil}
}

func (a *API) actor(r *http.Request) chat.Actor {
	return chat.Actor{Subject: a.subject(r), Name: userFrom(r.Context()).Name()}
}

// visibleChannel loads a channel the user can see.
func (a *API) visibleChannel(r *http.Request) (store.Channel, rbac.Permissions, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return store.Channel{}, 0, err
	}
	c, ok := a.Channels.Get(id)
	sub := a.subject(r)
	if !ok || !a.Channels.CanView(sub, id) {
		return store.Channel{}, 0, apperr.ErrNotFound
	}
	return c, a.Channels.Permissions(sub, id), nil
}

func (a *API) listChannels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"channels": a.Channels.Views(a.subject(r))})
}

func (a *API) getChannel(w http.ResponseWriter, r *http.Request) {
	c, perms, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.Channels.ViewOf(c, int64(perms)))
}

// channelRequest is the body of create and update requests. Pointer fields
// are optional on update.
type channelRequest struct {
	ParentID        *string `json:"parent_id"`
	Kind            string  `json:"kind"`
	Name            *string `json:"name"`
	Topic           *string `json:"topic"`
	Position        *int    `json:"position"`
	Temporary       bool    `json:"temporary"`
	IsAFK           *bool   `json:"is_afk"`
	MaxParticipants *int    `json:"max_participants"`
	Password        *string `json:"password"` // "" removes the password
	AudioBitrate    *int    `json:"audio_bitrate"`
	AudioStereo     *bool   `json:"audio_stereo"`
	AudioMusicMode  *bool   `json:"audio_music_mode"`
	VideoEnabled    *bool   `json:"video_enabled"`
	E2EEEnabled     *bool   `json:"e2ee_enabled"`
	ForcePushToTalk *bool   `json:"force_push_to_talk"`
	SlowmodeSeconds *int    `json:"slowmode_seconds"`
	RetentionDays   *int    `json:"retention_days"`

	// Set to true to clear the optional numeric fields.
	ClearMaxParticipants bool `json:"clear_max_participants"`
	ClearRetention       bool `json:"clear_retention_days"`
	ClearParent          bool `json:"clear_parent"`
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 100 {
		return "", apperr.Invalid("name", "The name must have 1 to 100 characters.")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return "", apperr.Invalid("name", "The name contains invalid characters.")
		}
	}
	return s, nil
}

// apply copies request fields onto a channel input and validates them.
func (a *API) applyChannel(ctx context.Context, in *store.ChannelInput, req channelRequest) error {
	if req.Name != nil {
		name, err := cleanName(*req.Name)
		if err != nil {
			return err
		}
		in.Name = name
	}
	if req.ClearParent {
		in.ParentID = nil
	} else if req.ParentID != nil {
		pid := strings.ToLower(*req.ParentID)
		if !isUUID(pid) {
			return apperr.Invalid("parent_id", "Invalid parent channel.")
		}
		parent, ok := a.Channels.Get(pid)
		if !ok {
			return apperr.Invalid("parent_id", "The parent channel does not exist.")
		}
		if parent.Kind == store.ChannelText {
			return apperr.Invalid("parent_id", "Text channels cannot contain channels.")
		}
		in.ParentID = &pid
	}
	if req.Topic != nil {
		t := strings.TrimSpace(*req.Topic)
		if utf8.RuneCountInString(t) > 1024 {
			return apperr.Invalid("topic", "The topic must be at most 1024 characters.")
		}
		if t == "" {
			in.Topic = nil
		} else {
			in.Topic = &t
		}
	}
	if req.Position != nil {
		in.Position = *req.Position
	}
	if req.IsAFK != nil {
		in.IsAFK = *req.IsAFK
	}
	if req.ClearMaxParticipants {
		in.MaxParticipants = nil
	} else if req.MaxParticipants != nil {
		if *req.MaxParticipants < 1 || *req.MaxParticipants > 1000 {
			return apperr.Invalid("max_participants", "The limit must be between 1 and 1000.")
		}
		in.MaxParticipants = req.MaxParticipants
	}
	if req.Password != nil {
		if *req.Password == "" {
			in.PasswordHash = nil
		} else {
			if utf8.RuneCountInString(*req.Password) > 128 {
				return apperr.Invalid("password", "The password must be at most 128 characters.")
			}
			h, err := a.Auth.Hasher().Hash(ctx, *req.Password)
			if err != nil {
				return err
			}
			in.PasswordHash = &h
		}
	}
	if req.AudioBitrate != nil {
		maxRate := int(a.Settings.Int(ctx, settings.VoiceMaxBitrate, 320000))
		if *req.AudioBitrate < 16000 || *req.AudioBitrate > maxRate {
			return apperr.Invalid("audio_bitrate", "The bitrate is outside the allowed range.")
		}
		in.AudioBitrate = *req.AudioBitrate
	}
	if req.AudioStereo != nil {
		in.AudioStereo = *req.AudioStereo
	}
	if req.AudioMusicMode != nil {
		in.AudioMusicMode = *req.AudioMusicMode
	}
	if req.VideoEnabled != nil {
		in.VideoEnabled = *req.VideoEnabled
	}
	if req.E2EEEnabled != nil {
		in.E2EEEnabled = *req.E2EEEnabled
	}
	if req.ForcePushToTalk != nil {
		in.ForcePushToTalk = *req.ForcePushToTalk
	}
	if req.SlowmodeSeconds != nil {
		if *req.SlowmodeSeconds < 0 || *req.SlowmodeSeconds > 21600 {
			return apperr.Invalid("slowmode_seconds", "Slow mode must be between 0 and 21600 seconds.")
		}
		in.SlowmodeSeconds = *req.SlowmodeSeconds
	}
	if req.ClearRetention {
		in.RetentionDays = nil
	} else if req.RetentionDays != nil {
		if *req.RetentionDays < 1 || *req.RetentionDays > 36500 {
			return apperr.Invalid("retention_days", "Retention must be between 1 and 36500 days.")
		}
		in.RetentionDays = req.RetentionDays
	}
	if in.Kind != store.ChannelVoice {
		if in.MaxParticipants != nil || in.AudioStereo || in.AudioMusicMode || in.E2EEEnabled || in.ForcePushToTalk || in.IsAFK {
			return apperr.Invalid("kind", "Voice options are only allowed for voice channels.")
		}
	}
	if in.Kind == store.ChannelCategory && in.ParentID != nil {
		return apperr.Invalid("parent_id", "Categories cannot be nested.")
	}
	return nil
}

func (a *API) createChannel(w http.ResponseWriter, r *http.Request) {
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	sub := a.subject(r)
	u := userFrom(ctx)
	switch req.Kind {
	case store.ChannelCategory, store.ChannelText, store.ChannelVoice:
	default:
		a.fail(w, r, apperr.Invalid("kind", "Kind must be category, text or voice."))
		return
	}
	if req.Name == nil {
		a.fail(w, r, apperr.Invalid("name", "A name is required."))
		return
	}
	in := store.ChannelInput{
		Kind: req.Kind, AudioBitrate: int(a.Settings.Int(ctx, settings.VoiceDefaultBitrate, 64000)),
		VideoEnabled: true, CreatedBy: &u.ID,
	}

	if req.Temporary {
		// Temporary voice channels can be created by members with
		// CREATE_TEMP_CHANNELS below a channel they can see.
		if req.Kind != store.ChannelVoice {
			a.fail(w, r, apperr.Invalid("temporary", "Only voice channels can be temporary."))
			return
		}
		if !a.Settings.Bool(ctx, settings.VoiceTempChannelsEnabled, true) {
			a.fail(w, r, apperr.Forbidden("temp_channels_disabled", "Temporary channels are disabled."))
			return
		}
		if req.ParentID != nil {
			if !a.Channels.CanView(sub, strings.ToLower(*req.ParentID)) ||
				!a.Channels.Can(sub, strings.ToLower(*req.ParentID), rbac.CreateTempChannels) {
				a.fail(w, r, apperr.ErrForbidden)
				return
			}
		} else if !sub.Base().Has(rbac.CreateTempChannels) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		limit := int(a.Settings.Int(ctx, settings.VoiceMaxTempChannelsUser, 1))
		n, err := a.Store.CountTemporaryChannels(ctx, u.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if n >= limit {
			a.fail(w, r, apperr.Forbidden("temp_channel_limit", "You cannot create more temporary channels."))
			return
		}
		// Owners may not set server-level options on temporary channels.
		req.IsAFK, req.RetentionDays, req.SlowmodeSeconds = nil, nil, nil
		in.IsTemporary, in.OwnerID = true, &u.ID
	} else {
		allowed := sub.Base().Has(rbac.ManageChannels)
		if req.ParentID != nil {
			parent := strings.ToLower(*req.ParentID)
			allowed = a.Channels.CanView(sub, parent) && a.Channels.Can(sub, parent, rbac.ManageChannels)
		}
		if !allowed {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		// The AFK channel is a server-wide setting.
		if req.IsAFK != nil && *req.IsAFK && !sub.Base().Has(rbac.ManageChannels) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
	}
	if err := a.applyChannel(ctx, &in, req); err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.Store.CreateChannel(ctx, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "channel.created", Outcome: audit.Success, TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"name": c.Name, "kind": c.Kind, "temporary": c.IsTemporary}})
	a.Hub.ChannelsChanged(ctx)
	writeJSON(w, http.StatusCreated, a.Channels.ViewOf(*c, int64(a.Channels.Permissions(sub, c.ID))))
}

// canEditChannel allows managers and the owner of a temporary channel.
func canEditChannel(c store.Channel, perms rbac.Permissions, userID string) (manager, owner bool) {
	manager = perms.Has(rbac.ManageChannels)
	owner = c.IsTemporary && c.OwnerID != nil && *c.OwnerID == userID
	return
}

func inputFrom(c store.Channel) store.ChannelInput {
	return store.ChannelInput{
		ParentID: c.ParentID, Kind: c.Kind, Name: c.Name, Topic: c.Topic, Position: c.Position,
		IsTemporary: c.IsTemporary, OwnerID: c.OwnerID, IsAFK: c.IsAFK, MaxParticipants: c.MaxParticipants,
		PasswordHash: c.PasswordHash, AudioBitrate: c.AudioBitrate, AudioStereo: c.AudioStereo,
		AudioMusicMode: c.AudioMusicMode, VideoEnabled: c.VideoEnabled, E2EEEnabled: c.E2EEEnabled,
		ForcePushToTalk: c.ForcePushToTalk, SlowmodeSeconds: c.SlowmodeSeconds, RetentionDays: c.RetentionDays,
		CreatedBy: c.CreatedBy,
	}
}

func (a *API) updateChannel(w http.ResponseWriter, r *http.Request) {
	c, perms, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	manager, owner := canEditChannel(c, perms, u.ID)
	if !manager && !owner {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	if !manager {
		// Owners of temporary channels may only change these fields.
		req.ParentID, req.ClearParent, req.Position, req.IsAFK = nil, false, nil, nil
		req.SlowmodeSeconds, req.RetentionDays, req.ClearRetention = nil, nil, false
	}
	sub := a.subject(r)
	if (req.ParentID != nil || req.ClearParent) && manager {
		target := ""
		if req.ParentID != nil {
			target = strings.ToLower(*req.ParentID)
		}
		if target != "" && (!a.Channels.CanView(sub, target) || !a.Channels.Can(sub, target, rbac.ManageChannels)) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		if target == "" && !sub.Base().Has(rbac.ManageChannels) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
	}
	// The AFK channel is a server-wide setting.
	if req.IsAFK != nil && *req.IsAFK != c.IsAFK && !sub.Base().Has(rbac.ManageChannels) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	in := inputFrom(c)
	if err := a.applyChannel(ctx, &in, req); err != nil {
		a.fail(w, r, err)
		return
	}
	updated, err := a.Store.UpdateChannel(ctx, c.ID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "channel.updated", Outcome: audit.Success, TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"name": updated.Name}})
	a.Hub.ChannelsChanged(ctx)
	writeJSON(w, http.StatusOK, a.Channels.ViewOf(*updated, int64(a.Channels.Permissions(sub, c.ID))))
}

func (a *API) deleteChannel(w http.ResponseWriter, r *http.Request) {
	c, perms, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	manager, owner := canEditChannel(c, perms, userFrom(r.Context()).ID)
	if !manager && !owner {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	if manager {
		// Deleting a category or channel deletes everything below it, so
		// the member must be allowed to manage all of it.
		sub := a.subject(r)
		for _, id := range a.Channels.Descendants(c.ID) {
			if !a.Channels.Can(sub, id, rbac.ManageChannels) {
				a.fail(w, r, apperr.Forbidden("channel_subtree", "You cannot manage every channel below this one."))
				return
			}
		}
	}
	ctx := r.Context()
	if err := a.Store.DeleteChannel(ctx, c.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "channel.deleted", Outcome: audit.Success, TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"name": c.Name, "kind": c.Kind}})
	a.Hub.ChannelsChanged(ctx)
	noContent(w)
}

func (a *API) reorderChannels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parent_id"`
			Position int     `json:"position"`
		} `json:"items"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		a.fail(w, r, apperr.Invalid("items", "Between 1 and 500 items are required."))
		return
	}
	sub := a.subject(r)
	manages := func(id string) bool {
		return a.Channels.CanView(sub, id) && a.Channels.Can(sub, id, rbac.ManageChannels)
	}
	items := make([]store.ChannelPosition, 0, len(req.Items))
	seen := make(map[string]bool, len(req.Items))
	for _, it := range req.Items {
		id := strings.ToLower(it.ID)
		c, ok := a.Channels.Get(id)
		if !ok || seen[id] {
			a.fail(w, r, apperr.Invalid("items", "Unknown channel."))
			return
		}
		seen[id] = true
		// Every moved channel must be manageable, and a channel that
		// changes its parent needs MANAGE_CHANNELS in the new parent (or
		// server-wide for the top level), because it inherits the new
		// parent's permissions from then on.
		if !manages(id) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		var parent *string
		if it.ParentID != nil {
			p := strings.ToLower(*it.ParentID)
			if _, ok := a.Channels.Get(p); !ok {
				a.fail(w, r, apperr.Invalid("items", "Unknown parent channel."))
				return
			}
			parent = &p
		}
		if c.Kind == store.ChannelCategory && parent != nil {
			a.fail(w, r, apperr.Invalid("items", "Categories cannot be nested."))
			return
		}
		if parent != nil {
			if p, ok := a.Channels.Get(*parent); ok && p.Kind == store.ChannelText {
				a.fail(w, r, apperr.Invalid("items", "Text channels cannot contain channels."))
				return
			}
		}
		if !samePtr(parent, c.ParentID) {
			if parent != nil && !manages(*parent) {
				a.fail(w, r, apperr.ErrForbidden)
				return
			}
			if parent == nil && !sub.Base().Has(rbac.ManageChannels) {
				a.fail(w, r, apperr.ErrForbidden)
				return
			}
		}
		items = append(items, store.ChannelPosition{ID: id, ParentID: parent, Position: it.Position})
	}
	ctx := r.Context()
	if err := a.Store.SetChannelPositions(ctx, items); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "channel.reordered", Outcome: audit.Success, TargetType: "channel",
		Metadata: map[string]any{"count": len(items)}})
	a.Hub.ChannelsChanged(ctx)
	noContent(w)
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// overwriteView is one overwrite in the API: for a role, a user or, with
// everyone set, every member.
type overwriteView struct {
	RoleID   *string `json:"role_id,omitempty"`
	UserID   *string `json:"user_id,omitempty"`
	Everyone bool    `json:"everyone,omitempty"`
	Allow    int64   `json:"allow"`
	Deny     int64   `json:"deny"`
}

func overwriteViews(list []store.ChannelOverwrite) []overwriteView {
	out := make([]overwriteView, len(list))
	for i, o := range list {
		out[i] = overwriteView{RoleID: o.RoleID, UserID: o.UserID, Everyone: o.RoleID == nil && o.UserID == nil,
			Allow: o.Allow, Deny: o.Deny}
	}
	return out
}

// inheritedLevel holds the overwrites of a parent channel, which apply to
// the channel before its own.
type inheritedLevel struct {
	ChannelID  string          `json:"channel_id"`
	Name       string          `json:"name"`
	Kind       string          `json:"kind"`
	Overwrites []overwriteView `json:"overwrites"`
}

func (a *API) getOverwrites(w http.ResponseWriter, r *http.Request) {
	c, perms, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !perms.Has(rbac.ManageChannels) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	inherited := []inheritedLevel{}
	for _, p := range a.Channels.Ancestors(c.ID) {
		inherited = append(inherited, inheritedLevel{ChannelID: p.ID, Name: p.Name, Kind: p.Kind,
			Overwrites: overwriteViews(a.Channels.Overwrites(p.ID))})
	}
	writeJSON(w, http.StatusOK, map[string]any{"overwrites": overwriteViews(a.Channels.Overwrites(c.ID)), "inherited": inherited})
}

func overwriteKey(roleID, userID *string) string {
	switch {
	case roleID != nil:
		return "r:" + *roleID
	case userID != nil:
		return "u:" + *userID
	}
	return "everyone"
}

func (a *API) putOverwrites(w http.ResponseWriter, r *http.Request) {
	c, perms, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sub := a.subject(r)
	if !perms.Has(rbac.ManageChannels) || !sub.Base().Has(rbac.ManageRoles) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	var req struct {
		Overwrites []overwriteView `json:"overwrites"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Overwrites) > 100 {
		a.fail(w, r, apperr.Invalid("overwrites", "At most 100 overwrites are allowed."))
		return
	}
	ctx := r.Context()
	admin := sub.Base().Has(rbac.Administrator)
	old := map[string]store.ChannelOverwrite{}
	for _, o := range a.Channels.Overwrites(c.ID) {
		old[overwriteKey(o.RoleID, o.UserID)] = o
	}
	// changed collects every bit whose setting changes for any target:
	// members can only change settings of permissions they hold here.
	var changed rbac.Permissions
	list := make([]store.ChannelOverwrite, 0, len(req.Overwrites))
	seen := map[string]bool{}
	for _, o := range req.Overwrites {
		targets := 0
		for _, set := range []bool{o.RoleID != nil, o.UserID != nil, o.Everyone} {
			if set {
				targets++
			}
		}
		if targets != 1 {
			a.fail(w, r, apperr.Invalid("overwrites", "Each overwrite needs exactly one of role_id, user_id or everyone."))
			return
		}
		if !rbac.Valid(o.Allow) || !rbac.Valid(o.Deny) || o.Allow&o.Deny != 0 {
			a.fail(w, r, apperr.Invalid("overwrites", "Invalid permission bits."))
			return
		}
		if rbac.Permissions(o.Allow|o.Deny)&^rbac.ChannelScoped != 0 {
			a.fail(w, r, apperr.Invalid("overwrites", "Server permissions cannot be set per channel."))
			return
		}
		ow := store.ChannelOverwrite{Allow: o.Allow, Deny: o.Deny}
		switch {
		case o.RoleID != nil:
			id := strings.ToLower(*o.RoleID)
			if _, err := a.Store.GetRole(ctx, id); err != nil {
				a.fail(w, r, apperr.Invalid("overwrites", "Unknown role."))
				return
			}
			ow.RoleID = &id
		case o.UserID != nil:
			id := strings.ToLower(*o.UserID)
			if _, err := a.Store.GetUser(ctx, id); err != nil {
				a.fail(w, r, apperr.Invalid("overwrites", "Unknown user."))
				return
			}
			ow.UserID = &id
		}
		key := overwriteKey(ow.RoleID, ow.UserID)
		if seen[key] {
			a.fail(w, r, apperr.Invalid("overwrites", "Each role and member may appear only once."))
			return
		}
		seen[key] = true
		prev := old[key]
		changed |= rbac.Permissions((prev.Allow ^ ow.Allow) | (prev.Deny ^ ow.Deny))
		if ow.Allow == 0 && ow.Deny == 0 {
			continue // an empty overwrite changes nothing; do not store it
		}
		list = append(list, ow)
	}
	for key, prev := range old {
		if !seen[key] {
			changed |= rbac.Permissions(prev.Allow | prev.Deny)
		}
	}
	if !admin {
		if changed&^perms != 0 {
			a.fail(w, r, apperr.Forbidden("permission_escalation", "You can only change permissions you have in this channel."))
			return
		}
		// Nobody can lock themselves out of a channel they manage.
		if after := a.Channels.PermissionsWith(sub, c.ID, list); !after.Has(rbac.ViewChannel | rbac.ManageChannels) {
			a.fail(w, r, apperr.BadRequest("self_lockout", "This change would take away your own access to the channel."))
			return
		}
	}
	if err := a.Store.ReplaceOverwrites(ctx, c.ID, list); err != nil {
		a.fail(w, r, err)
		return
	}
	meta, _ := json.Marshal(overwriteViews(list))
	a.Audit.Log(ctx, audit.Event{Action: "channel.permissions_updated", Outcome: audit.Success, TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"overwrites": json.RawMessage(meta)}})
	a.Hub.ChannelsChanged(ctx)
	noContent(w)
}

// adminChannelAccess returns the overwrites of every channel the member can
// see, for the access overview (who can see and do what where).
func (a *API) adminChannelAccess(w http.ResponseWriter, r *http.Request) {
	out := map[string][]overwriteView{}
	for _, v := range a.Channels.Visible(a.subject(r)) {
		out[v.Channel.ID] = overwriteViews(a.Channels.Overwrites(v.Channel.ID))
	}
	writeJSON(w, http.StatusOK, map[string]any{"overwrites": out})
}

func (a *API) channelVoiceStates(w http.ResponseWriter, r *http.Request) {
	c, _, err := a.visibleChannel(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"voice_states": a.Hub.VoiceStates(c.ID)})
}
