package httpapi

import (
	"net/http"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// getNotificationSettings returns the user's conversation settings and quiet
// hours.
func (a *API) getNotificationSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	overrides, err := a.Store.NotificationOverrides(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q, err := a.Store.GetQuietHours(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if overrides == nil {
		overrides = []store.NotificationOverride{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"overrides": overrides, "quiet_hours": q})
}

// validQuietHours checks a quiet hours window.
func validQuietHours(q store.QuietHours) error {
	switch {
	case q.Start < 0 || q.Start > 1439:
		return apperr.Invalid("start", "Use minutes after midnight (0 to 1439).")
	case q.End < 0 || q.End > 1439:
		return apperr.Invalid("end", "Use minutes after midnight (0 to 1439).")
	case q.Start == q.End:
		return apperr.Invalid("end", "The quiet hours must not start and end at the same time.")
	case q.Days < 1 || q.Days > 127:
		return apperr.Invalid("days", "Choose at least one weekday.")
	case !store.ValidTimezone(q.Timezone):
		return apperr.Invalid("timezone", "Unknown time zone.")
	}
	return nil
}

// putQuietHours replaces the user's quiet hours.
func (a *API) putQuietHours(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	var q store.QuietHours
	if err := decode(w, r, &q); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validQuietHours(q); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.SetQuietHours(ctx, u.ID, q); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.PublishUsers([]string{u.ID}, "notifications.updated", map[string]any{"quiet_hours": q})
	writeJSON(w, http.StatusOK, q)
}

type notificationRequest struct {
	Level      string     `json:"level"`
	Muted      bool       `json:"muted"`
	MutedUntil *time.Time `json:"muted_until"`
}

// putConversationNotifications stores the user's notification setting for a
// channel or DM. DMs only have a mute: every message there notifies.
func (a *API) putConversationNotifications(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u := userFrom(ctx)
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if err := a.Chat.Target(ctx, a.actor(r), t); err != nil {
			a.fail(w, r, err)
			return
		}
		var req notificationRequest
		if err := decode(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
		if req.Level == "" {
			req.Level = store.LevelDefault
		}
		switch {
		case req.Level != store.LevelDefault && req.Level != store.LevelAll && req.Level != store.LevelMentions && req.Level != store.LevelNone:
			a.fail(w, r, apperr.Invalid("level", "Use default, all, mentions or none."))
			return
		case dm && req.Level != store.LevelDefault:
			a.fail(w, r, apperr.Invalid("level", "Direct messages only support muting."))
			return
		case req.Muted && req.MutedUntil != nil && !req.MutedUntil.After(time.Now()):
			a.fail(w, r, apperr.Invalid("muted_until", "The end of the mute must be in the future."))
			return
		}
		o, err := a.Store.SetNotificationOverride(ctx, u.ID, t, store.NotificationOverride{Level: req.Level, Muted: req.Muted, MutedUntil: req.MutedUntil})
		if err != nil {
			a.fail(w, r, err)
			return
		}
		a.Hub.PublishUsers([]string{u.ID}, "notifications.updated", map[string]any{"override": o})
		writeJSON(w, http.StatusOK, o)
	}
}
