package store

import (
	"context"
	"time"
)

// RSVP answers to an event.
const (
	RSVPGoing    = "going"
	RSVPMaybe    = "maybe"
	RSVPDeclined = "declined"
)

// Event is a scheduled server event.
type Event struct {
	ID            string
	Title         string
	Description   string
	Location      *string
	ChannelID     *string
	StartsAt      time.Time
	EndsAt        *time.Time
	RemindMinutes int
	CreatedBy     *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// RSVPs maps user ids to their answer (filled by the list functions).
	RSVPs map[string]string
}

// EventInput holds the editable fields of an event.
type EventInput struct {
	Title         string
	Description   string
	Location      *string
	ChannelID     *string
	StartsAt      time.Time
	EndsAt        *time.Time
	RemindMinutes int
}

const eventColumns = `e.id::text, e.title, e.description, e.location, e.channel_id::text, e.starts_at, e.ends_at,
	e.remind_minutes, e.created_by::text, e.created_at, e.updated_at`

func (e *Event) scanTargets() []any {
	return []any{&e.ID, &e.Title, &e.Description, &e.Location, &e.ChannelID, &e.StartsAt, &e.EndsAt,
		&e.RemindMinutes, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt}
}

func (s *Store) collectEvents(ctx context.Context, sql string, args ...any) ([]Event, error) {
	rows, err := s.q.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(e.scanTargets()...); err != nil {
			return nil, mapErr(err)
		}
		e.RSVPs = map[string]string{}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	return out, s.loadRSVPs(ctx, out)
}

func (s *Store) loadRSVPs(ctx context.Context, events []Event) error {
	if len(events) == 0 {
		return nil
	}
	ids := make([]string, len(events))
	idx := make(map[string]int, len(events))
	for i, e := range events {
		ids[i] = e.ID
		idx[e.ID] = i
	}
	rows, err := s.q.Query(ctx, `
		SELECT r.event_id::text, r.user_id::text, r.status FROM event_rsvps r
		JOIN users u ON u.id = r.user_id AND u.account_status = 'active'
		WHERE r.event_id = ANY($1::uuid[]) ORDER BY r.updated_at`, ids)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ev, user, status string
		if err := rows.Scan(&ev, &user, &status); err != nil {
			return mapErr(err)
		}
		events[idx[ev]].RSVPs[user] = status
	}
	return mapErr(rows.Err())
}

// ListEvents returns events that overlap [from, to), by start time.
func (s *Store) ListEvents(ctx context.Context, from, to time.Time) ([]Event, error) {
	return s.collectEvents(ctx, `
		SELECT `+eventColumns+` FROM events e
		WHERE e.starts_at < $2 AND COALESCE(e.ends_at, e.starts_at) >= $1
		ORDER BY e.starts_at, e.id LIMIT 500`, from, to)
}

// GetEvent returns one event with its answers.
func (s *Store) GetEvent(ctx context.Context, id string) (*Event, error) {
	list, err := s.collectEvents(ctx, `SELECT `+eventColumns+` FROM events e WHERE e.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// CreateEvent stores a new event.
func (s *Store) CreateEvent(ctx context.Context, in EventInput, by string) (*Event, error) {
	var id string
	err := s.q.QueryRow(ctx, `
		INSERT INTO events (title, description, location, channel_id, starts_at, ends_at, remind_minutes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id::text`,
		in.Title, in.Description, in.Location, in.ChannelID, in.StartsAt, in.EndsAt, in.RemindMinutes, by).Scan(&id)
	if err != nil {
		return nil, mapErr(err)
	}
	return s.GetEvent(ctx, id)
}

// UpdateEvent changes an event. A new start time schedules the reminder again.
func (s *Store) UpdateEvent(ctx context.Context, id string, in EventInput) (*Event, error) {
	err := s.execOne(ctx, `
		UPDATE events SET title = $2, description = $3, location = $4, channel_id = $5, ends_at = $7, remind_minutes = $8,
			reminded_at = CASE WHEN starts_at = $6 AND remind_minutes = $8 THEN reminded_at END,
			starts_at = $6
		WHERE id = $1`,
		id, in.Title, in.Description, in.Location, in.ChannelID, in.StartsAt, in.EndsAt, in.RemindMinutes)
	if err != nil {
		return nil, err
	}
	return s.GetEvent(ctx, id)
}

// DeleteEvent removes an event and its answers.
func (s *Store) DeleteEvent(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM events WHERE id = $1`, id)
}

// SetRSVP stores a user's answer; an empty status removes it.
func (s *Store) SetRSVP(ctx context.Context, eventID, userID, status string) error {
	if status == "" {
		_, err := s.exec(ctx, `DELETE FROM event_rsvps WHERE event_id = $1 AND user_id = $2`, eventID, userID)
		return err
	}
	_, err := s.exec(ctx, `
		INSERT INTO event_rsvps (event_id, user_id, status) VALUES ($1, $2, $3)
		ON CONFLICT (event_id, user_id) DO UPDATE SET status = EXCLUDED.status, updated_at = now()`, eventID, userID, status)
	return err
}

// DueReminder is an event whose reminder is due, with the users to remind.
type DueReminder struct {
	Event   Event
	UserIDs []string
}

// ClaimReminders marks the reminders that are due now as sent and returns
// them with the users that answered going or maybe. Events that started
// more than five minutes ago are skipped.
func (s *Store) ClaimReminders(ctx context.Context) ([]DueReminder, error) {
	events, err := s.collectEvents(ctx, `
		UPDATE events e SET reminded_at = now()
		WHERE e.reminded_at IS NULL AND e.remind_minutes > 0
		  AND e.starts_at - make_interval(mins => e.remind_minutes) <= now()
		  AND e.starts_at > now() - interval '5 minutes'
		RETURNING `+eventColumns)
	if err != nil {
		return nil, err
	}
	out := make([]DueReminder, 0, len(events))
	for _, e := range events {
		d := DueReminder{Event: e}
		for uid, status := range e.RSVPs {
			if status == RSVPGoing || status == RSVPMaybe {
				d.UserIDs = append(d.UserIDs, uid)
			}
		}
		out = append(out, d)
	}
	return out, nil
}
