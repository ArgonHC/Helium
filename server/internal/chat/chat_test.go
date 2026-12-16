package chat

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseMentions(t *testing.T) {
	a := "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	b := "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c"
	ids, all := parseMentions("hi <@" + a + "> and <@" + strings.ToUpper(b) + "> and again <@" + a + ">")
	if !reflect.DeepEqual(ids, []string{a, b}) || all {
		t.Fatalf("ids=%v everyone=%v", ids, all)
	}
	if ids, _ := parseMentions("`<@" + a + ">` and ```\n<@" + b + ">\n```"); len(ids) != 0 {
		t.Fatalf("mentions inside code were parsed: %v", ids)
	}
	for in, want := range map[string]bool{
		"@everyone look":      true,
		"hey @everyone!":      true,
		"mail@everyone.com":   false,
		"`@everyone`":         false,
		"@everyones business": false,
	} {
		if _, got := parseMentions(in); got != want {
			t.Errorf("parseMentions(%q) everyone=%v, want %v", in, got, want)
		}
	}
}

func TestExtractURLs(t *testing.T) {
	got := extractURLs("see https://a.example/x, (http://b.example/y) <https://c.example> `https://d.example` https://a.example/x https://e.example https://f.example")
	want := []string{"https://a.example/x", "http://b.example/y", "https://e.example"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNormalize(t *testing.T) {
	s, err := normalize("  hi\r\nthere\x00\x07  ")
	if err != nil || s != "hi\nthere" {
		t.Fatalf("normalize = %q, %v", s, err)
	}
	if _, err := normalize(strings.Repeat("ä", MaxContentRunes)); err != nil {
		t.Fatalf("4000 runes rejected: %v", err)
	}
	if _, err := normalize(strings.Repeat("a", MaxContentRunes+1)); err == nil {
		t.Fatal("4001 runes accepted")
	}
}
