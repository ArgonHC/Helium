package wowforever

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

func TestParseCharacter(t *testing.T) {
	cases := []struct {
		input, region    string
		wantRegion, slug string
		wantErrField     string
	}{
		{"https://worldofwarcraft.blizzard.com/de-de/forever/eu/armory/character/gernhart-reinholzend", "us", "eu", "gernhart-reinholzend", ""},
		{"worldofwarcraft.blizzard.com/en-us/forever/us/armory/character/Anduin-Wrynn/", "eu", "us", "anduin-wrynn", ""},
		{"https://worldofwarcraft.blizzard.com/de-de/forever/eu/armory/character/pr%C3%B6udmoore-sturmwind?x=1", "eu", "eu", "pröudmoore-sturmwind", ""},
		{"Gernhart Reinholzend", "eu", "eu", "gernhart-reinholzend", ""},
		{"  thrall-DUROTAN ", "kr", "kr", "thrall-durotan", ""},
		{"Sédexus Shimizu", "tw", "tw", "sédexus-shimizu", ""},
		{"https://example.com/forever/eu/armory/character/a-b", "eu", "", "", "character"},
		{"https://worldofwarcraft.blizzard.com/de-de/character/eu/realm/name", "eu", "", "", "character"},
		{"Thrall", "eu", "", "", "character"},
		{"Thrall of Durotan", "eu", "", "", "character"},
		{"Thr4ll Durotan", "eu", "", "", "character"},
		{"Thrall Durotan", "cn", "", "", "region"},
		{"A Durotan", "eu", "", "", "character"},
	}
	for _, c := range cases {
		region, slug, err := ParseCharacter(c.input, c.region)
		if c.wantErrField != "" {
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Field != c.wantErrField {
				t.Errorf("%q: want error on %s, got %v", c.input, c.wantErrField, err)
			}
			continue
		}
		if err != nil || region != c.wantRegion || slug != c.slug {
			t.Errorf("%q: got %q %q %v, want %q %q", c.input, region, slug, err, c.wantRegion, c.slug)
		}
	}
}

func TestLocalized(t *testing.T) {
	var v struct {
		A Localized `json:"a"`
		B Localized `json:"b"`
		C Localized `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":"Warrior","b":{"en_US":"Warrior","de_DE":"Krieger","fr_FR":null},"c":null}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A[""] != "Warrior" || v.A.Any() != "Warrior" {
		t.Errorf("plain string: %v", v.A)
	}
	if v.B["de_DE"] != "Krieger" || v.B.Any() != "Warrior" || len(v.B) != 2 {
		t.Errorf("locale object: %v", v.B)
	}
	if v.C != nil || v.C.Any() != "" {
		t.Errorf("null: %v", v.C)
	}
	if got := (Localized{"fr_FR": "Guerrier", "de_DE": "Krieger"}).Any(); got != "Krieger" {
		t.Errorf("fallback picks the first locale: %q", got)
	}
}

func TestBuildProfile(t *testing.T) {
	var p apiProfile
	var prof apiProfessions
	if err := json.Unmarshal([]byte(profileJSON), &p); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(professionsJSON), &prof); err != nil {
		t.Fatal(err)
	}
	got := buildProfile(&p, &prof)
	if got.Name != "Gernhart" || got.Surname != "Reinholzend" || got.Level != 42 || got.Class.ID != 1 ||
		got.Class.Name["de_DE"] != "Krieger" || got.Faction.Type != "ALLIANCE" || got.Guild != "Eisenwacht" ||
		got.Ruleset == nil || got.Ruleset.ID != 2 || got.LastLogin == nil {
		t.Fatalf("unexpected profile: %+v", got)
	}
	if len(got.Professions) != 3 {
		t.Fatalf("professions: %+v", got.Professions)
	}
	bs, mining, cooking := got.Professions[0], got.Professions[1], got.Professions[2]
	if bs.ID != 164 || bs.Skill != 210 || bs.Max != 225 || bs.Secondary || bs.Specialization["en_US"] != "Armorsmith" {
		t.Errorf("blacksmithing: %+v", bs)
	}
	if mining.Skill != 150 || mining.Max != 150 {
		t.Errorf("tiers should pick the highest one: %+v", mining)
	}
	if !cooking.Secondary || cooking.Skill != 1 {
		t.Errorf("cooking: %+v", cooking)
	}
	if none := buildProfile(&p, nil); none.Professions == nil || len(none.Professions) != 0 {
		t.Errorf("no professions should be an empty list: %+v", none.Professions)
	}
}

func TestClient(t *testing.T) {
	var tokens, apiCalls atomic.Int32
	var revoke atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			id, secret, _ := r.BasicAuth()
			if id != "client" || secret != "secret" || r.FormValue("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			n := tokens.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok" + string(rune('0'+n)), "expires_in": 86399})
		case r.URL.Path == "/profile/wow/character/gernhart-reinholzend":
			apiCalls.Add(1)
			if r.URL.Query().Get("namespace") != "profile-forever-eu" || r.URL.Query().Has("locale") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if revoke.Swap(false) || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(profileJSON))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewClient()
	c.HTTP = srv.Client()
	c.TokenURL = srv.URL + "/token"
	c.APIURL = func(string) string { return srv.URL }
	ctx := context.Background()
	good := Credentials{ID: "client", Secret: "secret"}

	if err := c.Check(ctx, Credentials{ID: "client", Secret: "wrong"}); !errors.Is(err, errCredentials) {
		t.Fatalf("wrong secret: %v", err)
	}
	if err := c.Check(ctx, Credentials{}); !errors.Is(err, errNotConfigured) {
		t.Fatalf("no credentials: %v", err)
	}
	tokens.Store(0)
	for range 3 {
		p, err := c.profile(ctx, good, "eu", "gernhart-reinholzend")
		if err != nil || p.Level != 42 {
			t.Fatalf("profile: %v %v", p, err)
		}
	}
	if tokens.Load() != 1 {
		t.Fatalf("token should be cached, requested %d times", tokens.Load())
	}
	revoke.Store(true)
	if _, err := c.profile(ctx, good, "eu", "gernhart-reinholzend"); err != nil {
		t.Fatalf("a rejected token should be renewed once: %v", err)
	}
	if tokens.Load() != 2 {
		t.Fatalf("expected a new token, requested %d times", tokens.Load())
	}
	if _, err := c.profile(ctx, good, "eu", "nobody-here"); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown character: %v", err)
	}
	if _, err := c.image(ctx, srv.URL+"/x.jpg"); err == nil {
		t.Fatal("images must come from the render host over HTTPS")
	}
}

func TestValidateSettings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, secret, _ := r.BasicAuth(); id != "client" || secret != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":86399}`))
	}))
	defer srv.Close()
	s, err := New(nil, nil, nil, make([]byte, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Client.HTTP = srv.Client()
	s.Client.TokenURL = srv.URL
	ctx := context.Background()
	defaults := s.DefaultSettings()

	field := func(err error) string {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			if ae.Field != "" {
				return ae.Field
			}
			return ae.Code
		}
		return ""
	}
	bad := map[string]string{
		`{"region":"cn","max_characters":10}`:                                             "settings.region",
		`{"region":"eu","max_characters":0}`:                                              "settings.max_characters",
		`{"region":"eu","max_characters":21}`:                                             "settings.max_characters",
		`{"region":"eu","max_characters":10,"client_id":"a b"}`:                           "settings.client_id",
		`{"region":"eu","max_characters":10,"client_id":"client"}`:                        "settings.client_secret",
		`{"region":"eu","max_characters":10,"client_id":"client","client_secret":"nope"}`: "wow_credentials_invalid",
	}
	for body, want := range bad {
		if _, err := s.ValidateSettings(ctx, defaults, json.RawMessage(body)); field(err) != want {
			t.Errorf("%s: want %s, got %v", body, want, err)
		}
	}

	stored, err := s.ValidateSettings(ctx, defaults, json.RawMessage(`{"region":"EU","max_characters":5,"client_id":"client","client_secret":"secret","show_in_voice":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), `"secret"`) {
		t.Fatalf("secret stored in plain text: %s", stored)
	}
	set := parse(stored)
	if set.Region != "eu" || set.MaxCharacters != 5 || set.ClientSecret == "" {
		t.Fatalf("unexpected settings: %+v", set)
	}
	if plain, err := s.open(set.ClientSecret); err != nil || plain != "secret" {
		t.Fatalf("secret does not open: %q %v", plain, err)
	}
	admin := s.AdminSettings(stored).(AdminSettings)
	if !admin.HasClientSecret || admin.ClientID != "client" {
		t.Fatalf("admin view: %+v", admin)
	}
	if pub := s.PublicSettings(stored).(PublicSettings); !pub.Configured || pub.MaxCharacters != 5 {
		t.Fatalf("public view: %+v", pub)
	}

	// Without a new secret the stored one is kept (no new check needed).
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	kept, err := s.ValidateSettings(ctx, stored, json.RawMessage(`{"region":"us","max_characters":5,"client_id":"client","client_secret":null,"show_in_voice":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if plain, _ := s.open(parse(kept).ClientSecret); plain != "secret" || parse(kept).Region != "us" {
		t.Fatalf("secret not kept: %s", kept)
	}
	// A changed client is checked; Battle.net being down is reported.
	if _, err := s.ValidateSettings(ctx, stored, json.RawMessage(`{"region":"eu","max_characters":5,"client_id":"other","show_in_voice":true}`)); field(err) != "wow_api_unreachable" {
		t.Fatalf("unreachable: %v", err)
	}
	// Removing the client ID removes the secret.
	cleared, err := s.ValidateSettings(ctx, stored, json.RawMessage(`{"region":"eu","max_characters":5,"client_id":"","show_in_voice":true}`))
	if err != nil || parse(cleared).ClientSecret != "" {
		t.Fatalf("clearing: %s %v", cleared, err)
	}
}

const profileJSON = `{
  "id": 123456,
  "name": "Gernhart",
  "surname": "Reinholzend",
  "gender": {"type": "MALE", "name": {"en_US": "Male", "de_DE": "Männlich"}},
  "faction": {"type": "ALLIANCE", "name": {"en_US": "Alliance", "de_DE": "Allianz"}},
  "race": {"key": {"href": "x"}, "name": {"en_US": "Human", "de_DE": "Mensch"}, "id": 1},
  "character_class": {"key": {"href": "x"}, "name": {"en_US": "Warrior", "de_DE": "Krieger"}, "id": 1},
  "ruleset": {"key": {"href": "x"}, "name": {"en_US": "Normal", "de_DE": "Normal"}, "id": 2},
  "guild": {"key": {"href": "x"}, "name": "Eisenwacht", "id": 77, "faction": {"type": "ALLIANCE", "name": "Alliance"}, "slug": "eisenwacht"},
  "level": 42,
  "experience": 1000,
  "achievement_points": 150,
  "last_login_timestamp": 1765000000000
}`

const professionsJSON = `{
  "character": {"name": "Gernhart", "surname": "Reinholzend", "id": 123456, "slug": "gernhart-reinholzend"},
  "primaries": [
    {"profession": {"key": {"href": "x"}, "name": {"en_US": "Blacksmithing", "de_DE": "Schmiedekunst"}, "id": 164},
     "skill_points": 210, "max_skill_points": 225, "specialization": {"name": {"en_US": "Armorsmith"}}},
    {"profession": {"key": {"href": "x"}, "name": {"en_US": "Mining"}, "id": 186},
     "tiers": [{"skill_points": 150, "max_skill_points": 150, "tier": {"name": "Old", "id": 1}},
               {"skill_points": 75, "max_skill_points": 150, "tier": {"name": "Older", "id": 2}}]}
  ],
  "secondaries": [
    {"profession": {"key": {"href": "x"}, "name": {"en_US": "Cooking"}, "id": 185}, "skill_points": 1, "max_skill_points": 75}
  ]
}`
