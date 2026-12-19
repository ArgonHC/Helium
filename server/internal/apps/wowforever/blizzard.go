package wowforever

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Errors of the Blizzard API client.
var (
	// errNotFound: the character does not exist, is below level 10, has
	// never logged out, or its player hid it from community sites.
	errNotFound = errors.New("wowforever: not found")
	// errCredentials: Battle.net rejected the client ID or secret.
	errCredentials = errors.New("wowforever: invalid client credentials")
	// errNotConfigured: no API client is set up in the app settings.
	errNotConfigured = errors.New("wowforever: no API credentials")
)

const (
	maxJSONBytes  = 2 << 20
	maxImageBytes = 2 << 20
)

// Client talks to the Blizzard API with the client credentials flow.
type Client struct {
	HTTP *http.Client
	// TokenURL is the OAuth token endpoint.
	TokenURL string
	// APIURL returns the API base URL of a region.
	APIURL func(region string) string
	// MediaHost reports whether images may be downloaded from a host.
	MediaHost func(host string) bool

	mu     sync.Mutex
	key    string // client id + secret of the cached token
	token  string
	expiry time.Time
}

// NewClient returns a client for the public Blizzard endpoints.
func NewClient() *Client {
	return &Client{
		HTTP: &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 15 * time.Second,
				ForceAttemptHTTP2:     true,
				MaxIdleConnsPerHost:   4,
			},
			// API responses never redirect; images are fetched from the
			// render host only.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		TokenURL: "https://oauth.battle.net/token",
		APIURL:   func(region string) string { return "https://" + region + ".api.blizzard.com" },
		MediaHost: func(host string) bool {
			return host == "render.worldofwarcraft.com" || strings.HasSuffix(host, ".worldofwarcraft.com") ||
				strings.HasSuffix(host, ".blizzard.com")
		},
	}
}

// Credentials are the API client of the server's Blizzard developer account.
type Credentials struct {
	ID     string
	Secret string
}

// Check requests a token to verify credentials.
func (c *Client) Check(ctx context.Context, cred Credentials) error {
	_, err := c.fetchToken(ctx, cred)
	return err
}

// Token returns a cached access token, requesting a new one when needed.
func (c *Client) Token(ctx context.Context, cred Credentials) (string, error) {
	if cred.ID == "" || cred.Secret == "" {
		return "", errNotConfigured
	}
	key := cred.ID + "\x00" + cred.Secret
	c.mu.Lock()
	if c.key == key && c.token != "" && time.Now().Before(c.expiry) {
		t := c.token
		c.mu.Unlock()
		return t, nil
	}
	c.mu.Unlock()
	tok, err := c.fetchToken(ctx, cred)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.key, c.token, c.expiry = key, tok.AccessToken, time.Now().Add(time.Duration(tok.ExpiresIn)*time.Second-5*time.Minute)
	c.mu.Unlock()
	return tok.AccessToken, nil
}

// forget drops the cached token (after the API rejected it).
func (c *Client) forget() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
}

func (c *Client) fetchToken(ctx context.Context, cred Credentials) (*tokenResponse, error) {
	if cred.ID == "" || cred.Secret == "" {
		return nil, errNotConfigured
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(url.QueryEscape(cred.ID), url.QueryEscape(cred.Secret))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wowforever: token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden {
		return nil, errCredentials
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wowforever: token request: status %d", resp.StatusCode)
	}
	var tok tokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(&tok); err != nil || tok.AccessToken == "" {
		return nil, fmt.Errorf("wowforever: token response: %w", errors.Join(err, errors.New("no access token")))
	}
	if tok.ExpiresIn <= 600 {
		tok.ExpiresIn = 600
	}
	return &tok, nil
}

// get requests an API path and decodes the JSON response. No locale is
// sent, so localised fields arrive with every locale.
func (c *Client) get(ctx context.Context, cred Credentials, region, path, namespace string, dst any) error {
	for attempt := 0; ; attempt++ {
		token, err := c.Token(ctx, cred)
		if err != nil {
			return err
		}
		u := c.APIURL(region) + path + "?namespace=" + url.QueryEscape(namespace)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return fmt.Errorf("wowforever: %s: %w", path, err)
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(dst)
			resp.Body.Close()
			if err != nil {
				return fmt.Errorf("wowforever: %s: %w", path, err)
			}
			return nil
		case resp.StatusCode == http.StatusNotFound:
			resp.Body.Close()
			return errNotFound
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			// The token was revoked or expired early: get a new one.
			resp.Body.Close()
			c.forget()
			continue
		default:
			resp.Body.Close()
			return fmt.Errorf("wowforever: %s: status %d", path, resp.StatusCode)
		}
	}
}

// image downloads a render image (JPEG or PNG).
func (c *Client) image(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !c.MediaHost(u.Hostname()) {
		return nil, fmt.Errorf("wowforever: refusing image URL %q", raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wowforever: image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wowforever: image: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, errors.New("wowforever: image too large")
	}
	return data, nil
}

// ---------------------------------------------------------------------------
// API responses
// ---------------------------------------------------------------------------

// Localized is a name in every locale the API sent ("de_DE": "Krieger").
// A plain string (when a locale was requested) is stored under "".
type Localized map[string]string

// UnmarshalJSON accepts a string or an object of locale strings.
func (l *Localized) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*l = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*l = Localized{"": s}
		return nil
	}
	var m map[string]*string
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	out := Localized{}
	for k, v := range m {
		if v != nil && *v != "" {
			out[k] = *v
		}
	}
	*l = out
	return nil
}

// Any returns one value: English first, else any.
func (l Localized) Any() string {
	for _, k := range []string{"", "en_GB", "en_US"} {
		if v := l[k]; v != "" {
			return v
		}
	}
	keys := slices.Sorted(maps.Keys(l))
	if len(keys) == 0 {
		return ""
	}
	return l[keys[0]]
}

type apiRef struct {
	ID   int       `json:"id"`
	Name Localized `json:"name"`
}

type apiTypeName struct {
	Type string    `json:"type"`
	Name Localized `json:"name"`
}

type apiProfile struct {
	ID                 int64        `json:"id"`
	Name               Localized    `json:"name"`
	Surname            Localized    `json:"surname"`
	Gender             apiTypeName  `json:"gender"`
	Faction            apiTypeName  `json:"faction"`
	Race               apiRef       `json:"race"`
	CharacterClass     apiRef       `json:"character_class"`
	Ruleset            *apiRef      `json:"ruleset"`
	Level              int          `json:"level"`
	AchievementPoints  int          `json:"achievement_points"`
	LastLoginTimestamp int64        `json:"last_login_timestamp"`
	Guild              *apiGuildRef `json:"guild"`
}

type apiGuildRef struct {
	Name Localized `json:"name"`
}

type apiProfession struct {
	Profession     apiRef `json:"profession"`
	SkillPoints    *int   `json:"skill_points"`
	MaxSkillPoints *int   `json:"max_skill_points"`
	Tiers          []struct {
		SkillPoints    int `json:"skill_points"`
		MaxSkillPoints int `json:"max_skill_points"`
	} `json:"tiers"`
	Specialization *struct {
		Name Localized `json:"name"`
	} `json:"specialization"`
}

type apiProfessions struct {
	Primaries   []apiProfession `json:"primaries"`
	Secondaries []apiProfession `json:"secondaries"`
}

type apiMedia struct {
	Assets []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"assets"`
}

func (m apiMedia) asset(key string) string {
	for _, a := range m.Assets {
		if a.Key == key {
			return a.Value
		}
	}
	return ""
}

func characterPath(slug, sub string) string {
	return "/profile/wow/character/" + url.PathEscape(slug) + sub
}

func namespace(kind, region string) string { return kind + "-forever-" + region }

func (c *Client) profile(ctx context.Context, cred Credentials, region, slug string) (*apiProfile, error) {
	var p apiProfile
	if err := c.get(ctx, cred, region, characterPath(slug, ""), namespace("profile", region), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) professions(ctx context.Context, cred Credentials, region, slug string) (*apiProfessions, error) {
	var p apiProfessions
	if err := c.get(ctx, cred, region, characterPath(slug, "/professions"), namespace("profile", region), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) characterMedia(ctx context.Context, cred Credentials, region, slug string) (*apiMedia, error) {
	var m apiMedia
	if err := c.get(ctx, cred, region, characterPath(slug, "/character-media"), namespace("profile", region), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *Client) classMedia(ctx context.Context, cred Credentials, region string, classID int) (*apiMedia, error) {
	var m apiMedia
	path := "/data/wow/media/playable-class/" + strconv.Itoa(classID)
	if err := c.get(ctx, cred, region, path, namespace("static", region), &m); err != nil {
		return nil, err
	}
	return &m, nil
}
