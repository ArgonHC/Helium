package profile

import "testing"

func TestNormalizeLinks(t *testing.T) {
	ok := map[string][2]string{
		"battlenet":   {"Gandalf#21234", "Gandalf#21234"},
		"steam":       {"https://steamcommunity.com/id/gaben/", "gaben"},
		"epic":        {"Night Owl", "Night Owl"},
		"riot":        {"Faker#KR1", "Faker#KR1"},
		"ea":          {"Player_01", "Player_01"},
		"ubisoft":     {"Ubi.Name", "Ubi.Name"},
		"xbox":        {"Major Nelson", "Major Nelson"},
		"playstation": {"Kratos_1", "Kratos_1"},
		"nintendo":    {"sw 1234 5678 9012", "SW-1234-5678-9012"},
		"discord":     {"@Some.User", "some.user"},
		"twitch":      {"twitch.tv/shroud", "shroud"},
		"youtube":     {"https://www.youtube.com/@Helium", "@Helium"},
	}
	for key, c := range ok {
		got, err := NormalizeLinks(map[string]string{key: " " + c[0] + " "})
		if err != nil {
			t.Errorf("%s %q: %v", key, c[0], err)
			continue
		}
		if got[key] != c[1] {
			t.Errorf("%s %q = %q, want %q", key, c[0], got[key], c[1])
		}
	}
	steam := map[string]string{
		"https://steamcommunity.com/profiles/76561197960287930": "76561197960287930",
		"76561197960287930": "76561197960287930",
		"gaben":             "gaben",
	}
	for in, want := range steam {
		if got, err := NormalizeLinks(map[string]string{"steam": in}); err != nil || got["steam"] != want {
			t.Errorf("steam %q = %q, %v", in, got["steam"], err)
		}
	}

	bad := map[string]string{
		"battlenet": "Gandalf",
		"steam":     "https://evil.example/id/gaben",
		"riot":      "Faker",
		"nintendo":  "SW-1234-5678",
		"discord":   "a..b",
		"twitch":    "https://www.twitch.tv/a/b",
		"youtube":   "https://youtube.com.evil.example/@x",
		"xbox":      "bad\u202ename",
		"myspace":   "tom",
	}
	for key, v := range bad {
		if _, err := NormalizeLinks(map[string]string{key: v}); err == nil {
			t.Errorf("%s %q accepted", key, v)
		}
	}

	got, err := NormalizeLinks(map[string]string{"steam": "  ", "twitch": "shroud"})
	if err != nil || len(got) != 1 {
		t.Fatalf("empty values must be dropped: %v %v", got, err)
	}
}
