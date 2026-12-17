package chat

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxEmojiBytes limits the length of a reaction emoji (the database allows 64).
const MaxEmojiBytes = 64

// ValidEmoji reports whether s is exactly one Unicode emoji: a single
// pictograph with optional skin tone and presentation selector, a keycap,
// a flag (regional indicator pair or tag sequence) or a ZWJ sequence of
// such pictographs. It does not check against a list of named emojis, so new
// Unicode versions keep working without a server update.
func ValidEmoji(s string) bool {
	if s == "" || len(s) > MaxEmojiBytes || !utf8.ValidString(s) {
		return false
	}
	runes := []rune(s)
	if len(runes) > 16 {
		return false
	}
	first := runes[0]
	switch {
	case isRegionalIndicator(first):
		return len(runes) == 2 && isRegionalIndicator(runes[1])
	case first == '#' || first == '*' || (first >= '0' && first <= '9'):
		rest := runes[1:]
		if len(rest) > 0 && rest[0] == 0xFE0F {
			rest = rest[1:]
		}
		return len(rest) == 1 && rest[0] == 0x20E3
	case first == 0x1F3F4 && len(runes) > 2 && isTagSpec(runes[1]):
		for _, r := range runes[1 : len(runes)-1] {
			if !isTagSpec(r) {
				return false
			}
		}
		return runes[len(runes)-1] == 0xE007F
	}

	// A ZWJ sequence: element (ZWJ element)*, where an element is a
	// pictograph followed by an optional skin tone and an optional
	// presentation selector.
	const (
		wantBase = iota
		afterBase
		afterTone
		afterSelector
	)
	state := wantBase
	for _, r := range runes {
		switch {
		case state == wantBase:
			if !isPictograph(r) {
				return false
			}
			state = afterBase
		case isSkinTone(r) && state == afterBase:
			state = afterTone
		case (r == 0xFE0F || r == 0xFE0E) && (state == afterBase || state == afterTone):
			state = afterSelector
		case r == 0x200D:
			state = wantBase
		default:
			return false
		}
	}
	return state != wantBase
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }
func isSkinTone(r rune) bool          { return r >= 0x1F3FB && r <= 0x1F3FF }
func isTagSpec(r rune) bool           { return r >= 0xE0020 && r <= 0xE007E }

// pictographs are the code point ranges that hold emoji (Unicode
// Extended_Pictographic plus the emoji presentation of a few symbols).
var pictographs = [][2]rune{
	{0x00A9, 0x00A9}, {0x00AE, 0x00AE}, {0x203C, 0x203C}, {0x2049, 0x2049}, {0x2122, 0x2122},
	{0x2139, 0x2139}, {0x2194, 0x2199}, {0x21A9, 0x21AA}, {0x231A, 0x231B}, {0x2328, 0x2328},
	{0x23CF, 0x23CF}, {0x23E9, 0x23F3}, {0x23F8, 0x23FA}, {0x24C2, 0x24C2}, {0x25AA, 0x25AB},
	{0x25B6, 0x25B6}, {0x25C0, 0x25C0}, {0x25FB, 0x25FE}, {0x2600, 0x27BF}, {0x2934, 0x2935},
	{0x2B05, 0x2B07}, {0x2B1B, 0x2B1C}, {0x2B50, 0x2B50}, {0x2B55, 0x2B55}, {0x3030, 0x3030},
	{0x303D, 0x303D}, {0x3297, 0x3297}, {0x3299, 0x3299}, {0x1F000, 0x1F1E5}, {0x1F200, 0x1F3FA},
	{0x1F400, 0x1FAFF},
}

func isPictograph(r rune) bool {
	for _, rg := range pictographs {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}
	return false
}

// CustomEmojiPrefix marks reactions with a custom server emoji ("c:<id>").
const CustomEmojiPrefix = "c:"

// CustomEmojiID returns the emoji id of a custom emoji reaction.
func CustomEmojiID(s string) (string, bool) {
	id, ok := strings.CutPrefix(s, CustomEmojiPrefix)
	if !ok || !uuidRe.MatchString(id) {
		return "", false
	}
	return id, true
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// validReaction accepts Unicode emojis and existing custom emojis.
func (s *Service) validReaction(ctx context.Context, emoji string) bool {
	if id, ok := CustomEmojiID(emoji); ok {
		exists, err := s.Store.EmojiExists(ctx, id)
		return err == nil && exists
	}
	return ValidEmoji(emoji)
}
