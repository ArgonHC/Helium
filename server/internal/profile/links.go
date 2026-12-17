// Package profile validates the self-service parts of a user profile that
// need more than a length check, such as the social links.
package profile

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

// Platform describes one service a user can link on the profile.
type Platform struct {
	// Key is the JSON key in social_links.
	Key string
	// Name is used in error messages.
	Name string
	// Example is shown in error messages.
	Example string
	// normalize returns the canonical value or false if it is not valid.
	normalize func(string) (string, bool)
}

// Platforms lists the supported platforms in display order.
var Platforms = []Platform{
	{Key: "battlenet", Name: "Battle.net", Example: "Name#1234", normalize: matchFull(battleTagRe)},
	{Key: "steam", Name: "Steam", Example: "https://steamcommunity.com/id/name", normalize: normalizeSteam},
	{Key: "epic", Name: "Epic Games", Example: "Name", normalize: matchFull(epicRe)},
	{Key: "riot", Name: "Riot Games", Example: "Name#EUW", normalize: matchFull(riotRe)},
	{Key: "ea", Name: "EA", Example: "Name", normalize: matchFull(eaRe)},
	{Key: "ubisoft", Name: "Ubisoft Connect", Example: "Name", normalize: matchFull(ubisoftRe)},
	{Key: "xbox", Name: "Xbox", Example: "Gamertag", normalize: matchFull(xboxRe)},
	{Key: "playstation", Name: "PlayStation", Example: "Online-ID", normalize: matchFull(psnRe)},
	{Key: "nintendo", Name: "Nintendo Switch", Example: "SW-1234-5678-9012", normalize: normalizeFriendCode},
	{Key: "discord", Name: "Discord", Example: "name", normalize: normalizeDiscord},
	{Key: "twitch", Name: "Twitch", Example: "https://www.twitch.tv/name", normalize: normalizeTwitch},
	{Key: "youtube", Name: "YouTube", Example: "@name", normalize: normalizeYouTube},
}

// MaxValueLength is the longest value accepted for any platform, in bytes.
const MaxValueLength = 100

var (
	battleTagRe = regexp.MustCompile(`^\p{L}[\p{L}\p{N}]{1,11}#\d{3,8}$`)
	epicRe      = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{1,30}[\p{L}\p{N}._-]$`)
	riotRe      = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._]{1,15}#[\p{L}\p{N}]{2,5}$`)
	eaRe        = regexp.MustCompile(`^[A-Za-z0-9_-]{4,16}$`)
	ubisoftRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,14}$`)
	xboxRe      = regexp.MustCompile(`^[\p{L}\p{N}](?:[\p{L}\p{N} ]{0,14}[\p{L}\p{N}])?(?:#\d{1,4})?$`)
	psnRe       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{2,15}$`)
	discordRe   = regexp.MustCompile(`^[a-z0-9_.]{2,32}$`)
	steamIDRe   = regexp.MustCompile(`^7656\d{13}$`)
	steamNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)
	twitchRe    = regexp.MustCompile(`^[A-Za-z0-9_]{3,25}$`)
	youtubeRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{3,30}$`)
	digitsRe    = regexp.MustCompile(`\d`)
)

// PlatformByKey returns the platform with the given key.
func PlatformByKey(key string) (Platform, bool) {
	for _, p := range Platforms {
		if p.Key == key {
			return p, true
		}
	}
	return Platform{}, false
}

// NormalizeLinks validates the social links of a profile update. Empty
// values are dropped; every other value is returned in canonical form.
func NormalizeLinks(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	for key, raw := range in {
		p, ok := PlatformByKey(key)
		if !ok {
			return nil, apperr.Invalid("social_links."+key, "Unknown platform "+key+".")
		}
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > MaxValueLength || !printable(v) {
			return nil, invalid(p)
		}
		norm, ok := p.normalize(v)
		if !ok {
			return nil, invalid(p)
		}
		out[key] = norm
	}
	return out, nil
}

func invalid(p Platform) error {
	return apperr.Invalid("social_links."+p.Key, "This is not a valid "+p.Name+" account, for example "+p.Example+".")
}

// printable rejects control characters, bidi overrides and invalid UTF-8.
func printable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200b || r == 0xfeff {
			return false
		}
	}
	return true
}

func matchFull(re *regexp.Regexp) func(string) (string, bool) {
	return func(s string) (string, bool) { return s, re.MatchString(s) }
}

// urlPath parses s as a link to one of hosts (without "www." or "m.") and
// returns the non-empty path segments. ok is false if s is not such a link;
// isURL tells whether s looked like a link at all.
func urlPath(s string, hosts ...string) (segments []string, isURL, ok bool) {
	lower := strings.ToLower(s)
	candidate := s
	if !strings.Contains(lower, "://") {
		looksLikeHost := false
		for _, h := range hosts {
			if strings.HasPrefix(lower, h+"/") || strings.HasPrefix(lower, "www."+h+"/") || strings.HasPrefix(lower, "m."+h+"/") {
				looksLikeHost = true
			}
		}
		if !looksLikeHost {
			return nil, false, false
		}
		candidate = "https://" + s
	}
	u, err := url.Parse(candidate)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return nil, true, false
	}
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "m.")
	for _, h := range hosts {
		if host == h {
			for _, seg := range strings.Split(u.Path, "/") {
				if seg != "" {
					segments = append(segments, seg)
				}
			}
			return segments, true, true
		}
	}
	return nil, true, false
}

// normalizeSteam accepts a profile link, a SteamID64 or a custom profile
// name and stores the SteamID64 or the custom name.
func normalizeSteam(s string) (string, bool) {
	if seg, isURL, ok := urlPath(s, "steamcommunity.com"); isURL {
		if !ok || len(seg) != 2 {
			return "", false
		}
		switch seg[0] {
		case "profiles":
			return seg[1], steamIDRe.MatchString(seg[1])
		case "id":
			return seg[1], steamNameRe.MatchString(seg[1]) && !steamIDRe.MatchString(seg[1])
		}
		return "", false
	}
	return s, steamIDRe.MatchString(s) || steamNameRe.MatchString(s)
}

// normalizeFriendCode stores a Nintendo Switch friend code as SW-1234-5678-9012.
func normalizeFriendCode(s string) (string, bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(s), "SW"))
	digits := strings.Join(digitsRe.FindAllString(rest, -1), "")
	if len(digits) != 12 || strings.Trim(rest, "0123456789- ") != "" {
		return "", false
	}
	return "SW-" + digits[0:4] + "-" + digits[4:8] + "-" + digits[8:12], true
}

// normalizeDiscord accepts the current lower-case user names.
func normalizeDiscord(s string) (string, bool) {
	s = strings.ToLower(strings.TrimPrefix(s, "@"))
	return s, discordRe.MatchString(s) && !strings.Contains(s, "..")
}

func normalizeTwitch(s string) (string, bool) {
	if seg, isURL, ok := urlPath(s, "twitch.tv"); isURL {
		if !ok || len(seg) != 1 {
			return "", false
		}
		s = seg[0]
	}
	return s, twitchRe.MatchString(s)
}

// normalizeYouTube stores a channel handle with its leading "@".
func normalizeYouTube(s string) (string, bool) {
	if seg, isURL, ok := urlPath(s, "youtube.com"); isURL {
		if !ok || len(seg) != 1 {
			return "", false
		}
		s = seg[0]
	}
	s = strings.TrimPrefix(s, "@")
	return "@" + s, youtubeRe.MatchString(s)
}
