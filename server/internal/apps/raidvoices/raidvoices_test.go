package raidvoices

import (
	"strings"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

func TestDefaultsAreValid(t *testing.T) {
	if _, err := Validate(Defaults()); err != nil {
		t.Fatal(err)
	}
}

func TestValidate(t *testing.T) {
	role := func(key, name string) Role { return Role{Key: key, Name: name, Icon: "star", Color: "#AABBCC"} }
	cases := []struct {
		name  string
		edit  func(*Settings)
		field string
	}{
		{"no roles", func(s *Settings) { s.Roles = nil }, "settings.roles"},
		{"too many roles", func(s *Settings) {
			for i := 0; i < MaxRoles; i++ {
				s.Roles = append(s.Roles, role("r"+strings.Repeat("x", i), "R"))
			}
		}, "settings.roles"},
		{"duplicate key", func(s *Settings) { s.Roles = append(s.Roles, s.Roles[0]) }, "settings.roles"},
		{"bad key", func(s *Settings) { s.Roles[0].Key = "Raid Leader" }, "settings.roles"},
		{"custom role without name", func(s *Settings) { s.Roles = append(s.Roles, role("caller", " ")) }, "settings.roles"},
		{"long name", func(s *Settings) { s.Roles[0].Name = strings.Repeat("a", MaxNameRunes+1) }, "settings.roles"},
		{"unknown icon", func(s *Settings) { s.Roles[0].Icon = "skull" }, "settings.roles"},
		{"bad colour", func(s *Settings) { s.Roles[0].Color = "red" }, "settings.roles"},
		{"ducking too low", func(s *Settings) { s.DuckingDB = MinDuckingDB - 1 }, "settings.ducking_db"},
		{"ducking too high", func(s *Settings) { s.DuckingDB = MaxDuckingDB + 1 }, "settings.ducking_db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := Defaults()
			tc.edit(&s)
			_, err := Validate(s)
			e, ok := apperr.As(err)
			if !ok || e.Field != tc.field {
				t.Fatalf("got %v, want error on %s", err, tc.field)
			}
		})
	}
}

func TestValidateNormalises(t *testing.T) {
	s := Defaults()
	s.Roles = append(s.Roles, Role{Key: " Caller ", Name: "  Caller ", Icon: "flag", Color: " #AA00FF "})
	out, err := Validate(s)
	if err != nil {
		t.Fatal(err)
	}
	if r := out.Roles[len(out.Roles)-1]; r.Key != "caller" || r.Name != "Caller" || r.Color != "#aa00ff" {
		t.Fatalf("not normalised: %+v", r)
	}
}
