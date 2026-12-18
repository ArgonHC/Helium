package push

import (
	"testing"
	"time"

	"github.com/ArgonHC/Helium/server/internal/store"
)

func TestAllowed(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	earlier := now.Add(-time.Hour)
	level := func(l string) *store.NotificationOverride { return &store.NotificationOverride{Level: l} }
	tests := []struct {
		name string
		pref store.PushPref
		kind string
		want bool
	}{
		{"mention by default", store.PushPref{}, "mention", true},
		{"plain message needs level all", store.PushPref{}, "message", false},
		{"plain message with level all", store.PushPref{Override: level(store.LevelAll)}, "message", true},
		{"level none", store.PushPref{Override: level(store.LevelNone)}, "mention", false},
		{"do not disturb", store.PushPref{DND: true}, "dm", false},
		{"muted until turned on", store.PushPref{Override: &store.NotificationOverride{Level: store.LevelDefault, Muted: true}}, "dm", false},
		{"muted for a while", store.PushPref{Override: &store.NotificationOverride{Level: store.LevelAll, Muted: true, MutedUntil: &later}}, "message", false},
		{"mute expired", store.PushPref{Override: &store.NotificationOverride{Level: store.LevelAll, Muted: true, MutedUntil: &earlier}}, "message", true},
		{"quiet hours", store.PushPref{Quiet: store.QuietHours{Enabled: true, Start: 11 * 60, End: 13 * 60, Days: 127, Timezone: "UTC"}}, "event", false},
		{"outside quiet hours", store.PushPref{Quiet: store.QuietHours{Enabled: true, Start: 13 * 60, End: 14 * 60, Days: 127, Timezone: "UTC"}}, "event", true},
	}
	for _, tt := range tests {
		if got := Allowed(tt.pref, tt.kind, now); got != tt.want {
			t.Errorf("%s: Allowed = %v, want %v", tt.name, got, tt.want)
		}
	}
}
