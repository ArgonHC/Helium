package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	// Time zones for quiet hours work without zoneinfo files on the host.
	_ "time/tzdata"
)

// Notification levels of a channel or direct message.
const (
	LevelDefault  = "default"
	LevelAll      = "all"
	LevelMentions = "mentions"
	LevelNone     = "none"
)

// NotificationOverride is a user's choice for one conversation.
type NotificationOverride struct {
	ChannelID  *string    `json:"channel_id,omitempty"`
	DMID       *string    `json:"dm_id,omitempty"`
	Level      string     `json:"level"`
	Muted      bool       `json:"muted"`
	MutedUntil *time.Time `json:"muted_until"`
}

// MutedAt reports whether the conversation is muted at the given time.
func (o *NotificationOverride) MutedAt(now time.Time) bool {
	return o != nil && o.Muted && (o.MutedUntil == nil || o.MutedUntil.After(now))
}

// QuietHours is a daily window without notifications. Start and End are
// minutes after midnight in Timezone; the window may pass midnight. Days is
// a bit set of the weekdays the window starts on (bit 0 = Monday).
type QuietHours struct {
	Enabled  bool   `json:"enabled"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Days     int    `json:"days"`
	Timezone string `json:"timezone"`
}

// DefaultQuietHours are used until a user saves their own (22:00-07:00, off).
var DefaultQuietHours = QuietHours{Start: 22 * 60, End: 7 * 60, Days: 127, Timezone: "UTC"}

var locations sync.Map // time zone name → *time.Location

// Location loads a time zone (cached); unknown names fall back to UTC.
func Location(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	locations.Store(name, loc)
	return loc
}

// ValidTimezone reports whether name is a known IANA time zone.
func ValidTimezone(name string) bool {
	if name == "" || name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// QuietAt reports whether the quiet hours cover the given time.
func (q QuietHours) QuietAt(now time.Time) bool {
	if !q.Enabled || q.Start == q.End {
		return false
	}
	t := now.In(Location(q.Timezone))
	minute := t.Hour()*60 + t.Minute()
	day := (int(t.Weekday()) + 6) % 7 // Monday = 0
	on := func(d int) bool { return q.Days&(1<<d) != 0 }
	if q.Start < q.End {
		return minute >= q.Start && minute < q.End && on(day)
	}
	// The window passes midnight: the evening part belongs to today, the
	// morning part to the day before.
	if minute >= q.Start {
		return on(day)
	}
	if minute < q.End {
		return on((day + 6) % 7)
	}
	return false
}

const overrideColumns = `channel_id::text, dm_id::text, level, muted, muted_until`

func scanOverride(row pgx.Row) (NotificationOverride, error) {
	var o NotificationOverride
	err := row.Scan(&o.ChannelID, &o.DMID, &o.Level, &o.Muted, &o.MutedUntil)
	return o, err
}

// NotificationOverrides returns all conversation settings of a user.
func (s *Store) NotificationOverrides(ctx context.Context, userID string) ([]NotificationOverride, error) {
	rows, err := s.q.Query(ctx, `SELECT `+overrideColumns+` FROM notification_overrides WHERE user_id = $1 ORDER BY updated_at`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NotificationOverride, error) { return scanOverride(r) })
	return out, mapErr(err)
}

// SetNotificationOverride stores the setting for a conversation; the default
// setting (default level, not muted) removes the row.
func (s *Store) SetNotificationOverride(ctx context.Context, userID string, t Target, o NotificationOverride) (NotificationOverride, error) {
	c, d := t.args()
	o.ChannelID, o.DMID = nil, nil
	if t.ChannelID != "" {
		o.ChannelID = &t.ChannelID
	} else {
		o.DMID = &t.DMID
	}
	if !o.Muted {
		o.MutedUntil = nil
	}
	if o.Level == LevelDefault && !o.Muted {
		_, err := s.q.Exec(ctx, `DELETE FROM notification_overrides WHERE user_id = $1 AND (channel_id = $2 OR dm_id = $3)`, userID, c, d)
		return o, mapErr(err)
	}
	conflict := `(user_id, channel_id) WHERE channel_id IS NOT NULL`
	if t.DMID != "" {
		conflict = `(user_id, dm_id) WHERE dm_id IS NOT NULL`
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO notification_overrides (user_id, channel_id, dm_id, level, muted, muted_until)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT `+conflict+` DO UPDATE
		SET level = EXCLUDED.level, muted = EXCLUDED.muted, muted_until = EXCLUDED.muted_until, updated_at = now()`,
		userID, c, d, o.Level, o.Muted, o.MutedUntil)
	return o, mapErr(err)
}

// GetQuietHours returns the quiet hours of a user (defaults if never saved).
func (s *Store) GetQuietHours(ctx context.Context, userID string) (QuietHours, error) {
	q := DefaultQuietHours
	err := s.q.QueryRow(ctx, `SELECT quiet_enabled, quiet_start, quiet_end, quiet_days, timezone FROM notification_prefs WHERE user_id = $1`, userID).
		Scan(&q.Enabled, &q.Start, &q.End, &q.Days, &q.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultQuietHours, nil
	}
	return q, mapErr(err)
}

// SetQuietHours stores the quiet hours of a user.
func (s *Store) SetQuietHours(ctx context.Context, userID string, q QuietHours) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO notification_prefs (user_id, quiet_enabled, quiet_start, quiet_end, quiet_days, timezone)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id) DO UPDATE
		SET quiet_enabled = EXCLUDED.quiet_enabled, quiet_start = EXCLUDED.quiet_start, quiet_end = EXCLUDED.quiet_end,
		    quiet_days = EXCLUDED.quiet_days, timezone = EXCLUDED.timezone, updated_at = now()`,
		userID, q.Enabled, q.Start, q.End, q.Days, q.Timezone)
	return mapErr(err)
}

// PushPref is what decides whether a user gets a push notification.
type PushPref struct {
	DND   bool
	Quiet QuietHours
	// Override is the setting for the notification's conversation, if any.
	Override *NotificationOverride
}

// PushPrefs loads the notification preferences of users for a conversation
// (an empty target loads no overrides).
func (s *Store) PushPrefs(ctx context.Context, userIDs []string, t Target) (map[string]PushPref, error) {
	if len(userIDs) == 0 {
		return map[string]PushPref{}, nil
	}
	c, d := t.args()
	rows, err := s.q.Query(ctx, `
		SELECT u.id::text, u.presence_preference = 'dnd',
		       np.user_id IS NOT NULL, COALESCE(np.quiet_enabled, false), COALESCE(np.quiet_start, 0), COALESCE(np.quiet_end, 0),
		       COALESCE(np.quiet_days, 0), COALESCE(np.timezone, ''),
		       o.user_id IS NOT NULL, COALESCE(o.level, 'default'), COALESCE(o.muted, false), o.muted_until
		FROM users u
		LEFT JOIN notification_prefs np ON np.user_id = u.id
		LEFT JOIN notification_overrides o ON o.user_id = u.id AND (o.channel_id = $2 OR o.dm_id = $3)
		WHERE u.id = ANY($1::uuid[])`, userIDs, c, d)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := make(map[string]PushPref, len(userIDs))
	for rows.Next() {
		var (
			id                string
			p                 PushPref
			hasPrefs, hasOver bool
			o                 NotificationOverride
		)
		if err := rows.Scan(&id, &p.DND, &hasPrefs, &p.Quiet.Enabled, &p.Quiet.Start, &p.Quiet.End, &p.Quiet.Days, &p.Quiet.Timezone,
			&hasOver, &o.Level, &o.Muted, &o.MutedUntil); err != nil {
			return nil, mapErr(err)
		}
		if !hasPrefs {
			p.Quiet = DefaultQuietHours
		}
		if hasOver {
			p.Override = &o
		}
		out[id] = p
	}
	return out, mapErr(rows.Err())
}

// ChannelFollowers returns the active users that want every message of a
// channel and have not muted it.
func (s *Store) ChannelFollowers(ctx context.Context, channelID string) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		SELECT o.user_id::text FROM notification_overrides o JOIN users u ON u.id = o.user_id
		WHERE o.channel_id = $1 AND o.level = 'all' AND u.account_status = 'active'
		  AND NOT (o.muted AND (o.muted_until IS NULL OR o.muted_until > now()))`, channelID)
	if err != nil {
		return nil, mapErr(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return out, mapErr(err)
}
