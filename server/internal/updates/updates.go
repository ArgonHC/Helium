// Package updates checks GitHub Releases for new Helium versions.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/settings"
)

// UpdateCommand is shown to administrators in the update banner.
const UpdateCommand = "sudo ./scripts/update.sh"

const maxNotesBytes = 64 << 10

// Release describes the latest published release.
type Release struct {
	Tag         string    `json:"tag"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"published_at"`
	HTMLURL     string    `json:"html_url"`
	Notes       string    `json:"notes"`
}

// State is persisted in server_settings (updates.state).
type State struct {
	ETag         string     `json:"etag,omitempty"`
	CheckedAt    *time.Time `json:"checked_at,omitempty"`
	Latest       *Release   `json:"latest,omitempty"`
	Error        string     `json:"error,omitempty"`
	NotifiedTag  string     `json:"notified_tag,omitempty"`
	NoReleaseYet bool       `json:"no_release_yet,omitempty"`
}

// Status is returned by the admin API.
type Status struct {
	CurrentVersion  string     `json:"current_version"`
	LatestVersion   string     `json:"latest_version,omitempty"`
	UpdateAvailable bool       `json:"update_available"`
	Release         *Release   `json:"release,omitempty"`
	CheckedAt       *time.Time `json:"checked_at,omitempty"`
	Error           string     `json:"error,omitempty"`
	CheckEnabled    bool       `json:"check_enabled"`
	UpdateCommand   string     `json:"update_command"`
	Repository      string     `json:"repository"`
}

// Notifier is called once per newly discovered release.
type Notifier func(ctx context.Context, current string, r Release)

// Checker queries the GitHub Releases API with ETag caching.
type Checker struct {
	repo     string
	token    string
	current  string
	apiBase  string
	client   *http.Client
	settings *settings.Service
	log      *slog.Logger
	notify   Notifier
	mu       sync.Mutex
}

// Options configures a Checker.
type Options struct {
	Repository     string // owner/repo
	Token          string
	CurrentVersion string
	APIBase        string // default https://api.github.com
	HTTPClient     *http.Client
	Notify         Notifier
}

// NewChecker creates a Checker.
func NewChecker(s *settings.Service, log *slog.Logger, o Options) *Checker {
	if o.APIBase == "" {
		o.APIBase = "https://api.github.com"
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Checker{repo: o.Repository, token: o.Token, current: o.CurrentVersion, apiBase: strings.TrimRight(o.APIBase, "/"),
		client: o.HTTPClient, settings: s, log: log, notify: o.Notify}
}

func (c *Checker) loadState(ctx context.Context) State {
	var st State
	if raw, err := c.settings.Raw(ctx, settings.UpdatesState); err == nil && raw != nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

// Status returns the stored result without contacting GitHub.
func (c *Checker) Status(ctx context.Context) Status {
	st := c.loadState(ctx)
	out := Status{
		CurrentVersion: c.current,
		CheckedAt:      st.CheckedAt,
		Error:          st.Error,
		CheckEnabled:   c.settings.Bool(ctx, settings.UpdatesCheckEnabled, true),
		UpdateCommand:  UpdateCommand,
		Repository:     c.repo,
	}
	if st.Latest != nil {
		out.Release = st.Latest
		out.LatestVersion = st.Latest.Tag
		out.UpdateAvailable = Newer(st.Latest.Tag, c.current)
	}
	return out
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Size  int64  `json:"size"`
	URL   string `json:"browser_download_url"`
}

// Check queries GitHub now and stores the result.
func (c *Checker) Check(ctx context.Context) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	st := c.loadState(ctx)
	now := time.Now().UTC()
	st.CheckedAt = &now

	err := c.fetch(ctx, &st)
	if err != nil {
		st.Error = err.Error()
	} else {
		st.Error = ""
	}
	if saveErr := c.settings.SetInternal(ctx, settings.UpdatesState, st); saveErr != nil {
		return c.Status(ctx), saveErr
	}
	if err == nil && st.Latest != nil && Newer(st.Latest.Tag, c.current) && st.NotifiedTag != st.Latest.Tag {
		if c.notify != nil {
			c.notify(ctx, c.current, *st.Latest)
		}
		st.NotifiedTag = st.Latest.Tag
		_ = c.settings.SetInternal(ctx, settings.UpdatesState, st)
	}
	if err == nil {
		// The update status stays valid when only the installer list fails.
		if dlErr := c.refreshDownloads(ctx); dlErr != nil && ctx.Err() == nil {
			c.log.Warn("refreshing the app downloads failed", "error", dlErr)
		}
	}
	return c.Status(ctx), err
}

// newRequest prepares a GitHub API request for a path below the repository.
func (c *Checker) newRequest(ctx context.Context, path string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s%s", c.apiBase, c.repo, path), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Helium-Update-Checker/"+c.current)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

func (c *Checker) fetch(ctx context.Context, st *State) error {
	req, err := c.newRequest(ctx, "/releases/latest")
	if err != nil {
		return err
	}
	if st.ETag != "" && st.Latest != nil {
		req.Header.Set("If-None-Match", st.ETag)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("github request failed: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil
	case http.StatusNotFound:
		st.Latest, st.ETag, st.NoReleaseYet = nil, "", true
		return nil
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		reset := resp.Header.Get("X-RateLimit-Reset")
		if ts, err := strconv.ParseInt(reset, 10, 64); err == nil {
			return fmt.Errorf("github rate limit exceeded until %s", time.Unix(ts, 0).UTC().Format(time.RFC3339))
		}
		return fmt.Errorf("github returned %s", resp.Status)
	default:
		return fmt.Errorf("github returned %s", resp.Status)
	}

	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return fmt.Errorf("invalid release JSON: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		return nil
	}
	if _, ok := parse(rel.TagName); !ok {
		return fmt.Errorf("release tag %q is not a semantic version", rel.TagName)
	}
	if !strings.HasPrefix(rel.HTMLURL, "https://github.com/") {
		rel.HTMLURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", c.repo, rel.TagName)
	}
	st.ETag = resp.Header.Get("ETag")
	st.NoReleaseYet = false
	st.Latest = &Release{
		Tag:         rel.TagName,
		Name:        truncateUTF8(rel.Name, 200),
		PublishedAt: rel.PublishedAt,
		HTMLURL:     rel.HTMLURL,
		Notes:       truncateUTF8(rel.Body, maxNotesBytes),
	}
	return nil
}

func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Run checks periodically until ctx is cancelled. The interval comes from
// settings (updates.check_interval_hours) with ±10 % jitter.
func (c *Checker) Run(ctx context.Context, defaultInterval time.Duration) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if c.settings.Bool(ctx, settings.UpdatesCheckEnabled, true) {
			if _, err := c.Check(ctx); err != nil && ctx.Err() == nil {
				c.log.Warn("update check failed", "error", err)
			}
		}
		interval := defaultInterval
		if h := c.settings.Int(ctx, settings.UpdatesCheckIntervalHours, 0); h > 0 {
			interval = time.Duration(h) * time.Hour
		}
		jitter := time.Duration((rand.Float64()*0.2 - 0.1) * float64(interval))
		timer.Reset(interval + jitter)
	}
}

// ---------------------------------------------------------------------------
// Semantic versions
// ---------------------------------------------------------------------------

type semver struct {
	major, minor, patch int
	pre                 []string
}

func parse(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var s semver
	core := v
	if i := strings.IndexByte(v, '-'); i >= 0 {
		core = v[:i]
		s.pre = strings.Split(v[i+1:], ".")
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return s, false
	}
	nums := []*int{&s.major, &s.minor, &s.patch}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		*nums[i] = n
	}
	return s, true
}

func cmpIdent(a, b string) int {
	an, aerr := strconv.Atoi(a)
	bn, berr := strconv.Atoi(b)
	switch {
	case aerr == nil && berr == nil:
		return an - bn
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// Compare returns <0, 0 or >0 like strings.Compare, following SemVer 2.0.
func Compare(a, b string) (int, error) {
	sa, ok1 := parse(a)
	sb, ok2 := parse(b)
	if !ok1 || !ok2 {
		return 0, errors.New("invalid semantic version")
	}
	for _, d := range []int{sa.major - sb.major, sa.minor - sb.minor, sa.patch - sb.patch} {
		if d != 0 {
			return d, nil
		}
	}
	switch {
	case len(sa.pre) == 0 && len(sb.pre) == 0:
		return 0, nil
	case len(sa.pre) == 0:
		return 1, nil
	case len(sb.pre) == 0:
		return -1, nil
	}
	for i := 0; i < len(sa.pre) && i < len(sb.pre); i++ {
		if d := cmpIdent(sa.pre[i], sb.pre[i]); d != 0 {
			return d, nil
		}
	}
	return len(sa.pre) - len(sb.pre), nil
}

// Newer reports whether candidate is a newer version than current.
func Newer(candidate, current string) bool {
	c, err := Compare(candidate, current)
	return err == nil && c > 0
}
