package httpapi

import (
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

func cleanReason(s *string) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(v) > 512 {
		return nil, apperr.Invalid("reason", "The reason must be at most 512 characters.")
	}
	return &v, nil
}

// voiceTarget loads a moderation target in voice and checks that the actor
// has perm in the target's current channel.
func (a *API) voiceTarget(r *http.Request, perm rbac.Permissions) (*store.User, string, error) {
	target, _, err := a.loadTarget(r, false)
	if err != nil {
		return nil, "", err
	}
	ch := a.Hub.VoiceChannelOf(target.ID)
	if ch == "" {
		return target, "", apperr.BadRequest("not_in_voice", "The user is not in a voice channel.")
	}
	sub := a.subject(r)
	if !a.Channels.CanView(sub, ch) || !a.Channels.Can(sub, ch, perm) {
		return nil, "", apperr.ErrForbidden
	}
	return target, ch, nil
}

func (a *API) modVoiceKick(w http.ResponseWriter, r *http.Request) {
	target, ch, err := a.voiceTarget(r, rbac.KickMembers)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.KickVoice(target.ID)
	a.Audit.Log(r.Context(), audit.Event{Action: "moderation.voice_kick", Outcome: audit.Success, TargetType: "user",
		TargetID: target.ID, Metadata: map[string]any{"channel_id": ch}})
	noContent(w)
}

func (a *API) modMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChannelID string `json:"channel_id"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	dest := strings.ToLower(req.ChannelID)
	c, ok := a.Channels.Get(dest)
	sub := a.subject(r)
	if !ok || !a.Channels.CanView(sub, dest) || c.Kind != store.ChannelVoice {
		a.fail(w, r, apperr.Invalid("channel_id", "Unknown voice channel."))
		return
	}
	if !a.Channels.Can(sub, dest, rbac.MoveMembers) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	// Moving yourself is allowed with MOVE_MEMBERS.
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var target *store.User
	var from string
	if id == userFrom(r.Context()).ID {
		target = userFrom(r.Context())
		from = a.Hub.VoiceChannelOf(id)
	} else {
		target, from, err = a.voiceTarget(r, rbac.MoveMembers)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if !a.Hub.Move(target.ID, dest) {
		a.fail(w, r, apperr.BadRequest("not_moved", "The user is not in voice or already in that channel."))
		return
	}
	a.Audit.Log(r.Context(), audit.Event{Action: "moderation.move", Outcome: audit.Success, TargetType: "user",
		TargetID: target.ID, Metadata: map[string]any{"from": from, "to": dest}})
	noContent(w)
}

func (a *API) modVoiceRestrictions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerMute *bool `json:"server_mute"`
		ServerDeaf *bool `json:"server_deaf"`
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
	// Server-wide flags need the permission server-wide or in the
	// channel the target is currently in.
	sub := a.subject(r)
	ch := a.Hub.VoiceChannelOf(target.ID)
	has := func(p rbac.Permissions) bool {
		return sub.Base().Has(p) || (ch != "" && a.Channels.Can(sub, ch, p))
	}
	mute, deaf := target.ServerMuted, target.ServerDeafened
	if req.ServerMute != nil {
		if !has(rbac.MuteMembers) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		mute = *req.ServerMute
	}
	if req.ServerDeaf != nil {
		if !has(rbac.DeafenMembers) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		deaf = *req.ServerDeaf
	}
	ctx := r.Context()
	if err := a.Store.SetVoiceRestrictions(ctx, target.ID, mute, deaf); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.SetServerVoice(target.ID, mute, deaf)
	a.Audit.Log(ctx, audit.Event{Action: "moderation.voice_restrictions", Outcome: audit.Success, TargetType: "user",
		TargetID: target.ID, Metadata: map[string]any{"server_mute": mute, "server_deaf": deaf}})
	writeJSON(w, http.StatusOK, map[string]bool{"server_mute": mute, "server_deaf": deaf})
}

// modKick disconnects a user from the server (all sessions).
func (a *API) modKick(w http.ResponseWriter, r *http.Request) {
	if !a.subject(r).Base().Has(rbac.KickMembers) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	var req struct {
		Reason *string `json:"reason"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	reason, err := cleanReason(req.Reason)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	target, roles, err := a.loadTarget(r, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if isAdminRoles(roles, target.IsGuest) && !a.permissions(r).Has(rbac.Administrator) {
		a.fail(w, r, apperr.Forbidden("hierarchy", "Only administrators can kick administrators."))
		return
	}
	ctx := r.Context()
	if _, err := a.Auth.RevokeAllSessions(ctx, target.ID, "", "admin"); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.DisconnectUser(target.ID, "kicked")
	a.Audit.Log(ctx, audit.Event{Action: "moderation.kick", Outcome: audit.Success, TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"reason": reason}})
	noContent(w)
}

type banRequest struct {
	Reason        *string `json:"reason"`
	DurationHours *int    `json:"duration_hours"` // nil = permanent
	BanIP         *bool   `json:"ban_ip"`         // default: server setting
}

func (a *API) modBan(w http.ResponseWriter, r *http.Request) {
	if !a.subject(r).Base().Has(rbac.BanMembers) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	var req banRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	reason, err := cleanReason(req.Reason)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var expires *time.Time
	if req.DurationHours != nil {
		if *req.DurationHours < 1 || *req.DurationHours > 87600 {
			a.fail(w, r, apperr.Invalid("duration_hours", "The duration must be between 1 and 87600 hours."))
			return
		}
		t := time.Now().Add(time.Duration(*req.DurationHours) * time.Hour)
		expires = &t
	}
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
	actor := userFrom(ctx)
	banIP := a.Settings.Bool(ctx, settings.BanIPOnBan, false)
	if req.BanIP != nil {
		banIP = *req.BanIP
	}
	ban, err := a.Store.CreateBan(ctx, &target.ID, nil, reason, actor.ID, expires)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var ipBans []string
	if banIP {
		sessions, err := a.Store.ListActiveSessions(ctx, target.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		seen := map[netip.Addr]bool{}
		for _, s := range sessions {
			if s.IPAddress == nil || seen[*s.IPAddress] {
				continue
			}
			ip := *s.IPAddress
			seen[ip] = true
			prefix := netip.PrefixFrom(ip, ip.BitLen())
			if ip.Is6() {
				prefix, _ = ip.Prefix(64) // IPv6 clients usually own a /64
			}
			if _, err := a.Store.CreateBan(ctx, nil, &prefix, reason, actor.ID, expires); err != nil {
				a.fail(w, r, err)
				return
			}
			ipBans = append(ipBans, prefix.String())
		}
	}
	if _, err := a.Auth.RevokeAllSessions(ctx, target.ID, "", "admin"); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.DisconnectUser(target.ID, "banned")
	a.Audit.Log(ctx, audit.Event{Action: "moderation.ban", Outcome: audit.Success, TargetType: "user", TargetID: target.ID,
		Metadata: map[string]any{"reason": reason, "expires_at": expires, "ip_ranges": ipBans}})
	writeJSON(w, http.StatusCreated, ban)
}

func (a *API) modBanIP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IPRange       string  `json:"ip_range"`
		Reason        *string `json:"reason"`
		DurationHours *int    `json:"duration_hours"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	prefix, err := netip.ParsePrefix(strings.TrimSpace(req.IPRange))
	if err != nil {
		ip, ipErr := netip.ParseAddr(strings.TrimSpace(req.IPRange))
		if ipErr != nil {
			a.fail(w, r, apperr.Invalid("ip_range", "Expected an IP address or CIDR range."))
			return
		}
		prefix = netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen())
	}
	prefix = prefix.Masked()
	if (prefix.Addr().Is4() && prefix.Bits() < 16) || (prefix.Addr().Is6() && prefix.Bits() < 32) {
		a.fail(w, r, apperr.Invalid("ip_range", "The range is too large."))
		return
	}
	if ip := clientIPFrom(r.Context()); ip != nil && prefix.Contains(*ip) {
		a.fail(w, r, apperr.Invalid("ip_range", "The range contains your own address."))
		return
	}
	reason, err := cleanReason(req.Reason)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var expires *time.Time
	if req.DurationHours != nil {
		if *req.DurationHours < 1 || *req.DurationHours > 87600 {
			a.fail(w, r, apperr.Invalid("duration_hours", "The duration must be between 1 and 87600 hours."))
			return
		}
		t := time.Now().Add(time.Duration(*req.DurationHours) * time.Hour)
		expires = &t
	}
	ctx := r.Context()
	ban, err := a.Store.CreateBan(ctx, nil, &prefix, reason, userFrom(ctx).ID, expires)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "moderation.ip_ban", Outcome: audit.Success, TargetType: "ban", TargetID: ban.ID,
		Metadata: map[string]any{"ip_range": prefix.String(), "reason": reason, "expires_at": expires}})
	writeJSON(w, http.StatusCreated, ban)
}

func (a *API) modListBans(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListBans(r.Context(), r.URL.Query().Get("all") == "true")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.BanRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bans": list})
}

func (a *API) modRevokeBan(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.Store.RevokeBan(ctx, id, userFrom(ctx).ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "moderation.unban", Outcome: audit.Success, TargetType: "ban", TargetID: id})
	noContent(w)
}

// MaxTimeout is the longest timeout a moderator can give (28 days).
const MaxTimeout = 28 * 24 * time.Hour

// modTimeout times a member out (PUT {duration_seconds, reason?}) or lifts
// the timeout (DELETE). Needs MUTE_MEMBERS server-wide and a higher role;
// administrators cannot be timed out.
func (a *API) modTimeout(set bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.subject(r).Base().Has(rbac.MuteMembers) {
			a.fail(w, r, apperr.ErrForbidden)
			return
		}
		var req struct {
			DurationSeconds int64   `json:"duration_seconds"`
			Reason          *string `json:"reason"`
		}
		if set {
			if err := decode(w, r, &req); err != nil {
				a.fail(w, r, err)
				return
			}
			if req.DurationSeconds < 60 || req.DurationSeconds > int64(MaxTimeout/time.Second) {
				a.fail(w, r, apperr.Invalid("duration_seconds", "The duration must be between 1 minute and 28 days."))
				return
			}
		}
		reason, err := cleanReason(req.Reason)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		target, roles, err := a.loadTarget(r, false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if isAdminRoles(roles, target.IsGuest) {
			a.fail(w, r, apperr.Forbidden("hierarchy", "Administrators cannot be timed out."))
			return
		}
		ctx := r.Context()
		var until *time.Time
		action := "moderation.timeout_lifted"
		meta := map[string]any{}
		if set {
			t := time.Now().Add(time.Duration(req.DurationSeconds) * time.Second).UTC().Truncate(time.Second)
			until = &t
			action = "moderation.timeout"
			meta["until"] = t
			meta["reason"] = reason
		}
		if err := a.Store.SetTimeout(ctx, target.ID, until); err != nil {
			a.fail(w, r, err)
			return
		}
		// Reloads permissions: the member leaves voice and loses write access.
		a.Hub.UserChanged(ctx, target.ID)
		a.Audit.Log(ctx, audit.Event{Action: action, Outcome: audit.Success, TargetType: "user", TargetID: target.ID, Metadata: meta})
		writeJSON(w, http.StatusOK, map[string]any{"timeout_until": until})
	}
}
