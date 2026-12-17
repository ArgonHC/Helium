package httpapi

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/store"
)

type eventRequest struct {
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Location      *string    `json:"location"`
	ChannelID     *string    `json:"channel_id"`
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        *time.Time `json:"ends_at"`
	RemindMinutes *int       `json:"remind_minutes"`
}

// eventInput validates an event; the channel must be visible to the actor.
func (a *API) eventInput(r *http.Request, req eventRequest) (store.EventInput, error) {
	in := store.EventInput{
		Title:         strings.TrimSpace(req.Title),
		Description:   strings.TrimSpace(req.Description),
		StartsAt:      req.StartsAt.UTC().Truncate(time.Minute),
		RemindMinutes: 15,
	}
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > 100 {
		return in, apperr.Invalid("title", "The title must have 1 to 100 characters.")
	}
	if utf8.RuneCountInString(in.Description) > 2000 {
		return in, apperr.Invalid("description", "The description can have at most 2000 characters.")
	}
	if req.Location != nil {
		if loc := strings.TrimSpace(*req.Location); loc != "" {
			if utf8.RuneCountInString(loc) > 200 {
				return in, apperr.Invalid("location", "The place can have at most 200 characters.")
			}
			in.Location = &loc
		}
	}
	if req.ChannelID != nil && *req.ChannelID != "" {
		id := strings.ToLower(*req.ChannelID)
		if !isUUID(id) || !a.Channels.CanView(a.subject(r), id) {
			return in, apperr.Invalid("channel_id", "Unknown channel.")
		}
		in.ChannelID = &id
	}
	if req.StartsAt.IsZero() {
		return in, apperr.Invalid("starts_at", "A start time is required.")
	}
	if req.EndsAt != nil {
		end := req.EndsAt.UTC().Truncate(time.Minute)
		if !end.After(in.StartsAt) || end.Sub(in.StartsAt) > 14*24*time.Hour {
			return in, apperr.Invalid("ends_at", "The end must be after the start and at most 14 days later.")
		}
		in.EndsAt = &end
	}
	if req.RemindMinutes != nil {
		if *req.RemindMinutes < 0 || *req.RemindMinutes > 10080 {
			return in, apperr.Invalid("remind_minutes", "The reminder must be between 0 minutes and 7 days before the start.")
		}
		in.RemindMinutes = *req.RemindMinutes
	}
	return in, nil
}

// visibleEvent loads an event the actor can see.
func (a *API) visibleEvent(r *http.Request) (*store.Event, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	e, err := a.Store.GetEvent(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if e.ChannelID != nil && !a.Channels.CanView(a.subject(r), *e.ChannelID) {
		return nil, apperr.ErrNotFound
	}
	return e, nil
}

// canEditEvent: the creator, or MANAGE_CHANNELS server-wide.
func (a *API) canEditEvent(r *http.Request, e *store.Event) bool {
	u := userFrom(r.Context())
	return (e.CreatedBy != nil && *e.CreatedBy == u.ID && !a.subject(r).TimedOut()) || a.subject(r).Base().Has(rbac.ManageChannels)
}

// listEvents returns the visible events in [from, to) (RFC 3339; default:
// yesterday to 90 days ahead, at most 400 days).
func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	from, to := now.Add(-24*time.Hour), now.Add(90*24*time.Hour)
	for key, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if raw := r.URL.Query().Get(key); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				a.fail(w, r, apperr.Invalid(key, "Use an RFC 3339 time."))
				return
			}
			*dst = t
		}
	}
	if !to.After(from) || to.Sub(from) > 400*24*time.Hour {
		a.fail(w, r, apperr.Invalid("to", "The range must be positive and at most 400 days."))
		return
	}
	list, err := a.Store.ListEvents(r.Context(), from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sub := a.subject(r)
	out := make([]realtime.EventView, 0, len(list))
	for i := range list {
		if c := list[i].ChannelID; c != nil && !a.Channels.CanView(sub, *c) {
			continue
		}
		out = append(out, realtime.NewEventView(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

func (a *API) getEvent(w http.ResponseWriter, r *http.Request) {
	e, err := a.visibleEvent(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, realtime.NewEventView(e))
}

// createEvent: members (not guests) that can write messages create events.
func (a *API) createEvent(w http.ResponseWriter, r *http.Request) {
	sub := a.subject(r)
	if sub.IsGuest || !sub.Base().Has(rbac.SendMessages) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	var req eventRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	in, err := a.eventInput(r, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if in.StartsAt.Before(time.Now().Add(-time.Hour)) {
		a.fail(w, r, apperr.Invalid("starts_at", "The start cannot be in the past."))
		return
	}
	ctx := r.Context()
	u := userFrom(ctx)
	e, err := a.Store.CreateEvent(ctx, in, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// The creator takes part by default.
	if err := a.Store.SetRSVP(ctx, e.ID, u.ID, store.RSVPGoing); err != nil {
		a.fail(w, r, err)
		return
	}
	e.RSVPs[u.ID] = store.RSVPGoing
	a.Audit.Log(ctx, audit.Event{Action: "event.created", Outcome: audit.Success, TargetType: "event", TargetID: e.ID,
		Metadata: map[string]any{"title": e.Title, "starts_at": e.StartsAt}})
	v := realtime.NewEventView(e)
	a.Hub.PublishEvent("event.updated", e.ChannelID, v)
	writeJSON(w, http.StatusCreated, v)
}

func (a *API) updateEvent(w http.ResponseWriter, r *http.Request) {
	old, err := a.visibleEvent(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.canEditEvent(r, old) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	var req eventRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	in, err := a.eventInput(r, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	e, err := a.Store.UpdateEvent(ctx, old.ID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "event.updated", Outcome: audit.Success, TargetType: "event", TargetID: e.ID,
		Metadata: map[string]any{"title": e.Title, "starts_at": e.StartsAt}})
	if old.ChannelID != nil && (e.ChannelID == nil || *e.ChannelID != *old.ChannelID) {
		// Viewers of the old place only may lose sight of the event.
		a.Hub.PublishEvent("event.deleted", old.ChannelID, map[string]string{"id": e.ID})
	}
	v := realtime.NewEventView(e)
	a.Hub.PublishEvent("event.updated", e.ChannelID, v)
	writeJSON(w, http.StatusOK, v)
}

func (a *API) deleteEvent(w http.ResponseWriter, r *http.Request) {
	e, err := a.visibleEvent(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.canEditEvent(r, e) {
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	ctx := r.Context()
	if err := a.Store.DeleteEvent(ctx, e.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "event.deleted", Outcome: audit.Success, TargetType: "event", TargetID: e.ID,
		Metadata: map[string]any{"title": e.Title}})
	a.Hub.PublishEvent("event.deleted", e.ChannelID, map[string]string{"id": e.ID})
	noContent(w)
}

// rsvp stores (PUT {status}) or removes (DELETE) the caller's answer.
func (a *API) rsvp(set bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, err := a.visibleEvent(r)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		status := ""
		if set {
			var req struct {
				Status string `json:"status"`
			}
			if err := decode(w, r, &req); err != nil {
				a.fail(w, r, err)
				return
			}
			switch req.Status {
			case store.RSVPGoing, store.RSVPMaybe, store.RSVPDeclined:
				status = req.Status
			default:
				a.fail(w, r, apperr.Invalid("status", "Use going, maybe or declined."))
				return
			}
		}
		ctx := r.Context()
		u := userFrom(ctx)
		if err := a.Store.SetRSVP(ctx, e.ID, u.ID, status); err != nil {
			a.fail(w, r, err)
			return
		}
		if status == "" {
			delete(e.RSVPs, u.ID)
		} else {
			e.RSVPs[u.ID] = status
		}
		v := realtime.NewEventView(e)
		a.Hub.PublishEvent("event.updated", e.ChannelID, v)
		writeJSON(w, http.StatusOK, v)
	}
}
