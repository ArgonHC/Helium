package store

import (
	"testing"
	"time"
)

func TestQuietAt(t *testing.T) {
	berlin := Location("Europe/Berlin")
	at := func(day, hour, minute int) time.Time {
		// 2026-12-14 is a Monday.
		return time.Date(2026, 12, 14+day, hour, minute, 0, 0, berlin)
	}
	night := QuietHours{Enabled: true, Start: 22 * 60, End: 7 * 60, Days: 0b0011111, Timezone: "Europe/Berlin"} // Monday to Friday
	day := QuietHours{Enabled: true, Start: 9 * 60, End: 17 * 60, Days: 127, Timezone: "Europe/Berlin"}
	tests := []struct {
		name string
		q    QuietHours
		now  time.Time
		want bool
	}{
		{"evening part on a chosen day", night, at(0, 23, 0), true},
		{"morning part belongs to the day before", night, at(1, 6, 59), true},
		{"window ends", night, at(1, 7, 0), false},
		{"outside the window", night, at(0, 12, 0), false},
		{"Saturday evening is not chosen", night, at(5, 23, 0), false},
		{"Saturday morning continues Friday night", night, at(5, 3, 0), true},
		{"Monday morning continues Sunday night, not chosen", night, at(7, 3, 0), false},
		{"daytime window", day, at(2, 9, 0), true},
		{"daytime window end is exclusive", day, at(2, 17, 0), false},
		{"time zone is applied", day, time.Date(2026, 12, 16, 8, 30, 0, 0, time.UTC), true},
		{"disabled", QuietHours{Start: 0, End: 1439, Days: 127, Timezone: "UTC"}, at(0, 12, 0), false},
	}
	for _, tt := range tests {
		if got := tt.q.QuietAt(tt.now); got != tt.want {
			t.Errorf("%s: QuietAt(%s) = %v, want %v", tt.name, tt.now, got, tt.want)
		}
	}
}

func TestValidTimezone(t *testing.T) {
	for name, want := range map[string]bool{"Europe/Berlin": true, "UTC": true, "Mars/Olympus": false, "": false} {
		if got := ValidTimezone(name); got != want {
			t.Errorf("ValidTimezone(%q) = %v, want %v", name, got, want)
		}
	}
}
