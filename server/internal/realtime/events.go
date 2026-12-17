package realtime

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// RSVPView is one member's answer to an event.
type RSVPView struct {
	UserID string `json:"user_id"`
	Status string `json:"status"`
}

// EventView is a scheduled server event.
type EventView struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Location      *string    `json:"location"`
	ChannelID     *string    `json:"channel_id"`
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        *time.Time `json:"ends_at"`
	RemindMinutes int        `json:"remind_minutes"`
	CreatedBy     *string    `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	RSVPs         []RSVPView `json:"rsvps"`
}

// NewEventView converts a stored event.
func NewEventView(e *store.Event) EventView {
	v := EventView{
		ID: e.ID, Title: e.Title, Description: e.Description, Location: e.Location, ChannelID: e.ChannelID,
		StartsAt: e.StartsAt, EndsAt: e.EndsAt, RemindMinutes: e.RemindMinutes, CreatedBy: e.CreatedBy,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, RSVPs: make([]RSVPView, 0, len(e.RSVPs)),
	}
	for uid, status := range e.RSVPs {
		v.RSVPs = append(v.RSVPs, RSVPView{UserID: uid, Status: status})
	}
	return v
}

// PublishEvent sends an event change to everyone who can see the event
// (everyone, or the viewers of its channel).
func (h *Hub) PublishEvent(typ string, channelID *string, data any) {
	if channelID != nil {
		h.PublishChannel(*channelID, typ, data)
		return
	}
	h.PublishAll(typ, data)
}

// SendEventReminders notifies the members that answered going or maybe:
// connected members get "event.reminder", the others a push notification.
func (h *Hub) SendEventReminders(ctx context.Context, due []store.DueReminder) {
	for _, d := range due {
		ev := d.Event
		var users, offline []string
		for _, uid := range d.UserIDs {
			if ev.ChannelID != nil {
				sub, ok := h.subject(uid)
				if !ok {
					var err error
					if _, sub, err = h.loadSubject(ctx, uid); err != nil {
						continue
					}
				}
				if !h.Channels.CanView(sub, *ev.ChannelID) {
					continue
				}
			}
			users = append(users, uid)
			if !h.Online(uid) {
				offline = append(offline, uid)
			}
		}
		if len(users) == 0 {
			continue
		}
		h.PublishUsers(users, "event.reminder", NewEventView(&ev))
		if h.Notifier == nil || len(offline) == 0 {
			continue
		}
		body := ev.Description
		if ev.Location != nil && *ev.Location != "" {
			body = *ev.Location
		}
		if utf8.RuneCountInString(body) > 140 {
			body = string([]rune(body)[:139]) + "…"
		}
		h.Notifier.Notify(ctx, offline, chat.Notification{
			Title: ev.Title, Body: body, URL: "/events?event=" + ev.ID, Tag: "event:" + ev.ID, Kind: "event",
		})
	}
}
