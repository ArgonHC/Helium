package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/settings"
)

// ErrBlockedWord is returned for messages that contain a blocked word.
var ErrBlockedWord = apperr.New(http.StatusUnprocessableEntity, "blocked_word", "The message contains a word that is not allowed on this server.")

// wordChars are the characters that make up a word for the filter.
const wordChars = `[\p{L}\p{N}_]`

// CompileWordFilter builds one case-insensitive pattern from the blocked
// words. Entries match whole words or phrases; a leading or trailing * also
// matches longer words ("*bad*" finds "notbadly"). It returns nil for an
// empty list.
func CompileWordFilter(words []string) *regexp.Regexp {
	var parts []string
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		prefix, suffix := strings.HasPrefix(w, "*"), strings.HasSuffix(w, "*")
		fields := strings.Fields(strings.Trim(w, "*"))
		if len(fields) == 0 {
			continue
		}
		for i, f := range fields {
			fields[i] = regexp.QuoteMeta(f)
		}
		p := strings.Join(fields, `\s+`)
		if prefix {
			p = wordChars + `*` + p
		}
		if suffix {
			p += wordChars + `*`
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return nil
	}
	return regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:` + strings.Join(parts, "|") + `)(?:$|[^\p{L}\p{N}_])`)
}

// wordFilter caches the compiled filter of the current setting.
type wordFilter struct {
	mu       sync.Mutex
	compiled bool
	raw      string
	re       *regexp.Regexp
}

func (f *wordFilter) get(raw string) *regexp.Regexp {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.compiled || raw != f.raw {
		var words []string
		_ = json.Unmarshal([]byte(raw), &words)
		f.compiled, f.raw, f.re = true, raw, CompileWordFilter(words)
	}
	return f.re
}

// checkWords rejects content with blocked words unless bypass is set
// (MANAGE_MESSAGES).
func (s *Service) checkWords(ctx context.Context, content string, bypass bool) error {
	if bypass || content == "" || !s.Settings.Bool(ctx, settings.WordFilterEnabled, false) {
		return nil
	}
	raw, err := s.Settings.Raw(ctx, settings.BlockedWords)
	if err != nil || raw == nil {
		return nil
	}
	if re := s.filter.get(string(raw)); re != nil && re.MatchString(content) {
		return ErrBlockedWord
	}
	return nil
}
