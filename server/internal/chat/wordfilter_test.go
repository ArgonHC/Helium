package chat

import "testing"

func TestCompileWordFilter(t *testing.T) {
	if CompileWordFilter([]string{"", " * "}) != nil {
		t.Fatal("empty entries must not build a filter")
	}
	re := CompileWordFilter([]string{"darn", "*heck*", "bad word", "sch*", "a.b"})
	cases := map[string]bool{
		"darn":               true,
		"Oh DARN it!":        true,
		"darning socks":      false,
		"undarn":             false,
		"what the hecking":   true,
		"Checkpoint":         true,
		"a bad   word here":  true,
		"badword":            false,
		"Schmutz":            true,
		"Tisch":              false,
		"axb":                false,
		"a.b":                true,
		"Ärger mit darn":     true,
		"mitdarnüber":        false,
		"`darn` in code too": true,
	}
	for text, want := range cases {
		if got := re.MatchString(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}
