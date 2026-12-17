package chat

import "testing"

func TestValidEmoji(t *testing.T) {
	valid := []string{
		"👍", "👍🏽", "❤️", "❤", "❤️‍🔥", "👨‍👩‍👧‍👦", "🧑🏽‍🤝‍🧑🏻", "🏳️‍🌈", "🏳️‍⚧️", "🏴‍☠️",
		"🇩🇪", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "1️⃣", "#⃣", "©️", "🫠", "👁️‍🗨️",
	}
	for _, s := range valid {
		if !ValidEmoji(s) {
			t.Errorf("%q (% x) rejected", s, []rune(s))
		}
	}
	invalid := []string{
		"", "a", "1", "lol", "👍👍", "👍 ", "🇩", "🇩🇪🇩", "\u200d👍", "👍\u200d", "🏽", "👍🏽🏽",
		"<script>", "1️", "👍\u202e", "🏴󠁧󠁢", "x️⃣",
	}
	for _, s := range invalid {
		if ValidEmoji(s) {
			t.Errorf("%q (% x) accepted", s, []rune(s))
		}
	}
}
