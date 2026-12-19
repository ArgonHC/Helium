// Package wowforever implements the WoW Forever app: members link their
// World of Warcraft: Forever characters, the server reads class, race,
// faction, level and professions from the Blizzard API and keeps them
// current, and the main character is shown next to the member's name in
// voice channels.
//
// The server authenticates with an API client of the administrator's
// Blizzard developer account (client credentials flow); its secret is
// stored encrypted in the app settings. Avatars and class icons are copied
// to Helium's file storage, so browsers never contact Blizzard.
package wowforever

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ID is the app id.
const ID = "wow-forever"

// PermManage allows removing other members' characters.
const PermManage = "manage"

// Limits and defaults.
const (
	MinCharacters        = 1
	MaxCharacters        = 20
	defaultMaxCharacters = 10
	defaultRegion        = "eu"
	maxClientIDLen       = 128
	maxClientSecretLen   = 256

	// RefreshInterval is how often characters are read again.
	RefreshInterval = 6 * time.Hour
	// manualRefreshGap is the minimum time between two manual refreshes.
	manualRefreshGap = 2 * time.Minute
	// iconRetry is how long to wait before fetching a missing class icon again.
	iconRetry = time.Hour
	// refreshBatch is the number of characters one background run reads.
	refreshBatch = 30
	secretAAD    = "helium/apps/wow-forever/client_secret"
)

// Regions are the Battle.net regions WoW Forever runs in.
var Regions = []string{"eu", "us", "kr", "tw"}

// Errors returned to clients.
var (
	ErrNotConfigured     = apperr.New(http.StatusServiceUnavailable, "wow_not_configured", "The Blizzard API is not set up on this server yet.")
	ErrAPIFailed         = apperr.New(http.StatusBadGateway, "wow_api_failed", "The Blizzard API could not be reached. Please try again later.")
	ErrCharacterNotFound = apperr.NotFound("wow_character_not_found", "Blizzard does not know this character (yet).")
	ErrCharacterTaken    = apperr.Conflict("wow_character_taken", "This character is already linked to an account.")
	ErrCharacterLimit    = apperr.Conflict("wow_character_limit", "You cannot add more characters.")
	ErrCredentials       = apperr.New(http.StatusUnprocessableEntity, "wow_credentials_invalid", "Battle.net rejected the client ID or secret.")
	ErrUnreachable       = apperr.New(http.StatusBadGateway, "wow_api_unreachable", "Battle.net could not be reached to check the API client.")
)

// Settings are the stored app settings.
type Settings struct {
	// Region is preselected when members add a character.
	Region   string `json:"region"`
	ClientID string `json:"client_id"`
	// ClientSecret is sealed with a key derived from ENCRYPTION_KEY
	// (base64); it never leaves the server.
	ClientSecret  string `json:"client_secret,omitempty"`
	MaxCharacters int    `json:"max_characters"`
	// ShowInVoice shows the main character next to names in voice channels.
	ShowInVoice bool `json:"show_in_voice"`
}

// Defaults returns the settings of a fresh installation.
func Defaults() Settings {
	return Settings{Region: defaultRegion, MaxCharacters: defaultMaxCharacters, ShowInVoice: true}
}

// AdminSettings is what the admin panel shows (no secret).
type AdminSettings struct {
	Region          string `json:"region"`
	ClientID        string `json:"client_id"`
	HasClientSecret bool   `json:"has_client_secret"`
	MaxCharacters   int    `json:"max_characters"`
	ShowInVoice     bool   `json:"show_in_voice"`
}

// PublicSettings is what members see.
type PublicSettings struct {
	Region        string `json:"region"`
	MaxCharacters int    `json:"max_characters"`
	ShowInVoice   bool   `json:"show_in_voice"`
	// Configured reports whether the API client is set up.
	Configured bool `json:"configured"`
}

// settingsInput is the body an administrator sends. A missing or null
// client_secret keeps the stored one; an empty client ID removes both.
type settingsInput struct {
	Region        string  `json:"region"`
	ClientID      string  `json:"client_id"`
	ClientSecret  *string `json:"client_secret"`
	MaxCharacters int     `json:"max_characters"`
	ShowInVoice   bool    `json:"show_in_voice"`
}

// Publisher sends realtime events.
type Publisher interface {
	PublishAll(typ string, data any)
}

// Service is the WoW Forever app.
type Service struct {
	Store     *store.Store
	Apps      *apps.Manager
	Files     *files.Service
	Client    *Client
	Publisher Publisher
	Log       *slog.Logger

	box *keys.Box

	mu        sync.Mutex
	iconTried map[int]time.Time
}

var _ apps.App = (*Service)(nil)

// New creates the app; secrets are sealed with a key derived from rootKey.
func New(st *store.Store, mgr *apps.Manager, f *files.Service, rootKey []byte, log *slog.Logger) (*Service, error) {
	box, err := keys.NewBox(keys.Derive(rootKey, keys.PurposeAppSecrets))
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{Store: st, Apps: mgr, Files: f, Client: NewClient(), Log: log, box: box, iconTried: map[int]time.Time{}}, nil
}

// Definition implements apps.App.
func (s *Service) Definition() apps.Definition {
	return apps.Definition{ID: ID, Version: "1.0.0", Permissions: []apps.Permission{
		{Key: PermManage, Seed: rbac.ManageUsers},
	}}
}

// DefaultSettings implements apps.App.
func (s *Service) DefaultSettings() json.RawMessage {
	b, _ := json.Marshal(Defaults())
	return b
}

func parse(raw json.RawMessage) Settings {
	set := Defaults()
	_ = json.Unmarshal(raw, &set)
	return set
}

var clientIDRe = regexp.MustCompile(`^[A-Za-z0-9._~-]*$`)

// ValidateSettings implements apps.App. New credentials are checked with
// Battle.net before they are stored.
func (s *Service) ValidateSettings(ctx context.Context, current, next json.RawMessage) (json.RawMessage, error) {
	var in settingsInput
	if err := apps.Decode(next, &in); err != nil {
		return nil, err
	}
	old := parse(current)
	out := Settings{
		Region:        strings.ToLower(strings.TrimSpace(in.Region)),
		ClientID:      strings.TrimSpace(in.ClientID),
		MaxCharacters: in.MaxCharacters,
		ShowInVoice:   in.ShowInVoice,
	}
	if !slices.Contains(Regions, out.Region) {
		return nil, apperr.Invalid("settings.region", "Choose a region.")
	}
	if out.MaxCharacters < MinCharacters || out.MaxCharacters > MaxCharacters {
		return nil, apperr.Invalid("settings.max_characters", "Members may add 1-20 characters.")
	}
	if len(out.ClientID) > maxClientIDLen || !clientIDRe.MatchString(out.ClientID) {
		return nil, apperr.Invalid("settings.client_id", "The client ID is invalid.")
	}
	secret := ""
	switch {
	case out.ClientID == "":
		// No client: forget the secret too.
	case in.ClientSecret != nil && strings.TrimSpace(*in.ClientSecret) != "":
		secret = strings.TrimSpace(*in.ClientSecret)
		if len(secret) > maxClientSecretLen || strings.ContainsFunc(secret, unicode.IsSpace) {
			return nil, apperr.Invalid("settings.client_secret", "The client secret is invalid.")
		}
	default:
		var err error
		if secret, err = s.open(old.ClientSecret); err != nil {
			return nil, err
		}
		if secret == "" {
			return nil, apperr.Invalid("settings.client_secret", "Enter the client secret.")
		}
	}
	if out.ClientID != "" {
		oldSecret, _ := s.open(old.ClientSecret)
		if out.ClientID != old.ClientID || secret != oldSecret {
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := s.Client.Check(cctx, Credentials{ID: out.ClientID, Secret: secret})
			cancel()
			switch {
			case errors.Is(err, errCredentials):
				return nil, ErrCredentials
			case err != nil:
				s.Log.Warn("checking the Blizzard API client failed", "error", err)
				return nil, ErrUnreachable
			}
		}
		sealed, err := s.seal(secret)
		if err != nil {
			return nil, err
		}
		out.ClientSecret = sealed
	}
	return json.Marshal(out)
}

func (s *Service) seal(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	ct, err := s.box.Seal([]byte(v), []byte(secretAAD))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (s *Service) open(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	ct, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", keys.ErrDecrypt
	}
	pt, err := s.box.Open(ct, []byte(secretAAD))
	return string(pt), err
}

// AdminSettings implements apps.App.
func (s *Service) AdminSettings(raw json.RawMessage) any {
	set := parse(raw)
	return AdminSettings{Region: set.Region, ClientID: set.ClientID, HasClientSecret: set.ClientSecret != "",
		MaxCharacters: set.MaxCharacters, ShowInVoice: set.ShowInVoice}
}

// PublicSettings implements apps.App.
func (s *Service) PublicSettings(raw json.RawMessage) any {
	set := parse(raw)
	return PublicSettings{Region: set.Region, MaxCharacters: set.MaxCharacters, ShowInVoice: set.ShowInVoice,
		Configured: set.ClientID != "" && set.ClientSecret != ""}
}

// Purge implements apps.App.
func (s *Service) Purge(ctx context.Context, tx *store.Store) error {
	return tx.PurgeWoW(ctx)
}

// Changed implements apps.App.
func (s *Service) Changed(context.Context) {
	s.mu.Lock()
	s.iconTried = map[int]time.Time{}
	s.mu.Unlock()
}

// settings returns the settings while the app is enabled.
func (s *Service) settings() (Settings, bool) {
	raw, err := s.Apps.Settings(ID)
	if err != nil {
		return Settings{}, false
	}
	return parse(raw), true
}

// credentials returns the API client while the app is enabled and set up.
func (s *Service) credentials() (Settings, Credentials, error) {
	set, ok := s.settings()
	if !ok {
		return set, Credentials{}, apps.ErrDisabled
	}
	secret, err := s.open(set.ClientSecret)
	if err != nil {
		s.Log.Error("cannot decrypt the Blizzard client secret", "error", err)
		return set, Credentials{}, ErrNotConfigured
	}
	if set.ClientID == "" || secret == "" {
		return set, Credentials{}, ErrNotConfigured
	}
	return set, Credentials{ID: set.ClientID, Secret: secret}, nil
}

// ---------------------------------------------------------------------------
// Characters
// ---------------------------------------------------------------------------

var armoryRe = regexp.MustCompile(`(?i)/forever/(eu|us|kr|tw)/(?:armory/)?character/([^/?#]+)`)

// ParseCharacter reads a character from an armory link or "Name Surname"
// (also "name-surname"). It returns the region and the API slug.
func ParseCharacter(input, region string) (string, string, error) {
	input = strings.TrimSpace(input)
	if strings.Contains(input, "armory") || strings.Contains(input, "://") || strings.HasPrefix(input, "worldofwarcraft.") {
		raw := input
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		host := ""
		if err == nil {
			host = strings.ToLower(u.Hostname())
		}
		if host != "worldofwarcraft.blizzard.com" && !strings.HasSuffix(host, ".worldofwarcraft.com") && host != "worldofwarcraft.com" {
			return "", "", apperr.Invalid("character", "Paste a link to the WoW Forever armory.")
		}
		m := armoryRe.FindStringSubmatch(u.EscapedPath())
		if m == nil {
			return "", "", apperr.Invalid("character", "Paste a link to the WoW Forever armory.")
		}
		slug, err := url.PathUnescape(m[2])
		if err != nil {
			return "", "", apperr.Invalid("character", "Paste a link to the WoW Forever armory.")
		}
		region, input = strings.ToLower(m[1]), slug
	}
	if !slices.Contains(Regions, region) {
		return "", "", apperr.Invalid("region", "Choose a region.")
	}
	parts := strings.FieldsFunc(input, func(r rune) bool { return r == '-' || unicode.IsSpace(r) })
	if len(parts) != 2 || !validNamePart(parts[0], 2, 12) || !validNamePart(parts[1], 2, 24) {
		return "", "", apperr.Invalid("character", "Enter the character's name and surname.")
	}
	return region, strings.ToLower(parts[0] + "-" + parts[1]), nil
}

func validNamePart(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
}

// Named is a game data entry with its localised name.
type Named struct {
	ID   int       `json:"id"`
	Name Localized `json:"name"`
}

// Typed is an enum value (faction, gender) with its localised name.
type Typed struct {
	Type string    `json:"type"`
	Name Localized `json:"name"`
}

// Profession is a primary or secondary profession with its skill.
type Profession struct {
	ID             int       `json:"id"`
	Name           Localized `json:"name"`
	Skill          int       `json:"skill"`
	Max            int       `json:"max"`
	Secondary      bool      `json:"secondary"`
	Specialization Localized `json:"specialization,omitempty"`
}

// Profile is the stored character data.
type Profile struct {
	CharacterID       int64        `json:"character_id"`
	Name              string       `json:"name"`
	Surname           string       `json:"surname"`
	Level             int          `json:"level"`
	Class             Named        `json:"class"`
	Race              Named        `json:"race"`
	Faction           Typed        `json:"faction"`
	Gender            Typed        `json:"gender"`
	Ruleset           *Named       `json:"ruleset,omitempty"`
	Guild             string       `json:"guild,omitempty"`
	AchievementPoints int          `json:"achievement_points"`
	LastLogin         *time.Time   `json:"last_login,omitempty"`
	Professions       []Profession `json:"professions"`
}

func buildProfile(p *apiProfile, prof *apiProfessions) Profile {
	out := Profile{
		CharacterID: p.ID, Name: p.Name.Any(), Surname: p.Surname.Any(), Level: p.Level,
		Class:             Named{ID: p.CharacterClass.ID, Name: p.CharacterClass.Name},
		Race:              Named{ID: p.Race.ID, Name: p.Race.Name},
		Faction:           Typed{Type: p.Faction.Type, Name: p.Faction.Name},
		Gender:            Typed{Type: p.Gender.Type, Name: p.Gender.Name},
		AchievementPoints: p.AchievementPoints,
		Professions:       []Profession{},
	}
	if p.Ruleset != nil {
		out.Ruleset = &Named{ID: p.Ruleset.ID, Name: p.Ruleset.Name}
	}
	if p.Guild != nil {
		out.Guild = p.Guild.Name.Any()
	}
	if p.LastLoginTimestamp > 0 {
		t := time.UnixMilli(p.LastLoginTimestamp).UTC()
		out.LastLogin = &t
	}
	if prof != nil {
		add := func(list []apiProfession, secondary bool) {
			for _, ap := range list {
				pr := Profession{ID: ap.Profession.ID, Name: ap.Profession.Name, Secondary: secondary}
				if ap.SkillPoints != nil {
					pr.Skill = *ap.SkillPoints
				}
				if ap.MaxSkillPoints != nil {
					pr.Max = *ap.MaxSkillPoints
				}
				// Expansion tiers (Retail style): show the highest one.
				for _, t := range ap.Tiers {
					if t.MaxSkillPoints > pr.Max || (t.MaxSkillPoints == pr.Max && t.SkillPoints > pr.Skill) {
						pr.Skill, pr.Max = t.SkillPoints, t.MaxSkillPoints
					}
				}
				if ap.Specialization != nil {
					pr.Specialization = ap.Specialization.Name
				}
				out.Professions = append(out.Professions, pr)
			}
		}
		add(prof.Primaries, false)
		add(prof.Secondaries, true)
	}
	return out
}

// CharacterView is a character as members see it.
type CharacterView struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Region string `json:"region"`
	Slug   string `json:"slug"`
	IsMain bool   `json:"is_main"`
	Profile
	AvatarURL *string   `json:"avatar_url"`
	FetchedAt time.Time `json:"fetched_at"`
	CheckedAt time.Time `json:"checked_at"`
	// Error is "not_found" or "failed" when the last refresh failed.
	Error *string `json:"error"`
}

// MainView is the main character shown next to a member's name.
type MainView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Surname string `json:"surname"`
	Level   int    `json:"level"`
	Class   Named  `json:"class"`
	Faction string `json:"faction"`
}

func (s *Service) view(c store.WoWCharacter) CharacterView {
	v := CharacterView{ID: c.ID, UserID: c.UserID, Region: c.Region, Slug: c.Slug, IsMain: c.IsMain,
		FetchedAt: c.FetchedAt, CheckedAt: c.CheckedAt, Error: c.LastError}
	_ = json.Unmarshal(c.Profile, &v.Profile)
	if v.Professions == nil {
		v.Professions = []Profession{}
	}
	if c.AvatarFileID != nil && s.Files != nil {
		u := s.Files.URL(*c.AvatarFileID)
		v.AvatarURL = &u
	}
	return v
}

func mainView(c store.WoWCharacter) MainView {
	var p Profile
	_ = json.Unmarshal(c.Profile, &p)
	return MainView{ID: c.ID, Name: p.Name, Surname: p.Surname, Level: p.Level, Class: p.Class, Faction: p.Faction.Type}
}

// Characters returns the characters of a member.
func (s *Service) Characters(ctx context.Context, userID string) ([]CharacterView, error) {
	if !s.Apps.Enabled(ID) {
		return nil, apps.ErrDisabled
	}
	list, err := s.Store.ListWoWCharacters(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]CharacterView, 0, len(list))
	for _, c := range list {
		out = append(out, s.view(c))
	}
	return out, nil
}

// Mains returns the main character of every member who has one.
func (s *Service) Mains(ctx context.Context) (map[string]MainView, error) {
	if !s.Apps.Enabled(ID) {
		return nil, apps.ErrDisabled
	}
	list, err := s.Store.ListWoWMains(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]MainView, len(list))
	for _, c := range list {
		out[c.UserID] = mainView(c)
	}
	return out, nil
}

// publish tells everyone that a member's characters changed.
func (s *Service) publish(ctx context.Context, userID string) {
	if s.Publisher == nil {
		return
	}
	list, err := s.Store.ListWoWCharacters(ctx, userID)
	if err != nil {
		s.Log.Warn("loading characters failed", "user", userID, "error", err)
		return
	}
	var main *MainView
	for _, c := range list {
		if c.IsMain {
			m := mainView(c)
			main = &m
		}
	}
	s.Publisher.PublishAll("wow.characters", map[string]any{"user_id": userID, "main": main})
}

func apiError(err error) error {
	switch {
	case errors.Is(err, errNotFound):
		return ErrCharacterNotFound
	case errors.Is(err, errNotConfigured), errors.Is(err, errCredentials):
		return ErrNotConfigured
	case err != nil:
		return ErrAPIFailed
	}
	return nil
}

// fetch reads a character's profile and professions.
func (s *Service) fetch(ctx context.Context, cred Credentials, region, slug string) (Profile, error) {
	p, err := s.Client.profile(ctx, cred, region, slug)
	if err != nil {
		return Profile{}, err
	}
	prof, err := s.Client.professions(ctx, cred, region, slug)
	if err != nil && !errors.Is(err, errNotFound) {
		return Profile{}, err
	}
	return buildProfile(p, prof), nil
}

// avatar copies the character's avatar to the file storage. It returns
// nil when Blizzard has no avatar yet (media lags the profile) or when the
// image equals the current one.
func (s *Service) avatar(ctx context.Context, cred Credentials, region, slug string, current *string) (*string, error) {
	if s.Files == nil {
		return nil, nil
	}
	m, err := s.Client.characterMedia(ctx, cred, region, slug)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	src := m.asset("avatar")
	if src == "" {
		return nil, nil
	}
	data, err := s.Client.image(ctx, src)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if current != nil {
		if f, err := s.Store.GetFile(ctx, *current); err == nil && f.DeletedAt == nil {
			sum := sha256.Sum256(data)
			if bytes.Equal(sum[:], f.SHA256) {
				return nil, nil
			}
		}
	}
	return s.upload(ctx, "avatar", data)
}

func (s *Service) upload(ctx context.Context, name string, data []byte) (*string, error) {
	f, err := s.Files.Upload(ctx, files.UploadInput{Purpose: files.PurposeWoWMedia, Name: name, Body: bytes.NewReader(data),
		SkipQuota: true, MaxBytes: maxImageBytes})
	if err != nil {
		return nil, err
	}
	return &f.ID, nil
}

// classIcon stores the icon of a class unless it is stored already.
func (s *Service) classIcon(ctx context.Context, cred Credentials, region string, classID int) {
	if classID <= 0 || s.Files == nil {
		return
	}
	icons, err := s.Store.WoWClassIcons(ctx)
	if err != nil || icons[classID] != "" {
		return
	}
	s.mu.Lock()
	if t, ok := s.iconTried[classID]; ok && time.Since(t) < iconRetry {
		s.mu.Unlock()
		return
	}
	s.iconTried[classID] = time.Now()
	s.mu.Unlock()
	err = func() error {
		m, err := s.Client.classMedia(ctx, cred, region, classID)
		if err != nil {
			return err
		}
		src := m.asset("icon")
		if src == "" {
			return errNotFound
		}
		data, err := s.Client.image(ctx, src)
		if err != nil {
			return err
		}
		id, err := s.upload(ctx, "class-icon", data)
		if err != nil {
			return err
		}
		return s.Store.SetWoWClassIcon(ctx, classID, *id)
	}()
	if err != nil {
		s.Log.Warn("loading a class icon failed", "class", classID, "error", err)
	}
}

// ClassIcon returns the stored icon of a class.
func (s *Service) ClassIcon(ctx context.Context, classID int) (*store.File, error) {
	if !s.Apps.Enabled(ID) {
		return nil, apps.ErrDisabled
	}
	icons, err := s.Store.WoWClassIcons(ctx)
	if err != nil {
		return nil, err
	}
	id, ok := icons[classID]
	if !ok {
		return nil, apperr.ErrNotFound
	}
	f, err := s.Store.GetFile(ctx, id)
	if err != nil || f.DeletedAt != nil {
		return nil, apperr.ErrNotFound
	}
	return f, nil
}

// Add links a character to a member after reading it from Blizzard.
func (s *Service) Add(ctx context.Context, sub channels.Subject, input, region string) (*CharacterView, error) {
	set, cred, err := s.credentials()
	if err != nil {
		return nil, err
	}
	if region == "" {
		region = set.Region
	}
	region, slug, err := ParseCharacter(input, region)
	if err != nil {
		return nil, err
	}
	existing, err := s.Store.ListWoWCharacters(ctx, sub.UserID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= set.MaxCharacters {
		return nil, ErrCharacterLimit
	}
	profile, err := s.fetch(ctx, cred, region, slug)
	if err != nil {
		if !errors.Is(err, errNotFound) {
			s.Log.Warn("reading a character failed", "region", region, "character", slug, "error", err)
		}
		return nil, apiError(err)
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	avatar, err := s.avatar(ctx, cred, region, slug, nil)
	if err != nil {
		s.Log.Warn("loading a character avatar failed", "character", slug, "error", err)
	}
	c, err := s.Store.CreateWoWCharacter(ctx, store.WoWCharacter{UserID: sub.UserID, Region: region, Slug: slug,
		Profile: raw, AvatarFileID: avatar}, set.MaxCharacters)
	if err != nil {
		if avatar != nil {
			_ = s.Store.MarkFileDeleted(ctx, *avatar)
		}
		switch {
		case errors.Is(err, store.ErrConflict):
			return nil, ErrCharacterTaken
		case errors.Is(err, store.ErrWoWCharacterLimit):
			return nil, ErrCharacterLimit
		}
		return nil, err
	}
	s.classIcon(ctx, cred, region, profile.Class.ID)
	s.publish(ctx, sub.UserID)
	v := s.view(*c)
	return &v, nil
}

// owned loads a character of the caller (or any character with manage).
func (s *Service) owned(ctx context.Context, sub channels.Subject, id string, manage bool) (*store.WoWCharacter, error) {
	if !s.Apps.Enabled(ID) {
		return nil, apps.ErrDisabled
	}
	c, err := s.Store.GetWoWCharacter(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if c.UserID != sub.UserID && !(manage && s.Apps.Allowed(ID, PermManage, sub)) {
		return nil, apperr.ErrForbidden
	}
	return c, nil
}

// Refresh reads one of the caller's characters again now.
func (s *Service) Refresh(ctx context.Context, sub channels.Subject, id string) (*CharacterView, error) {
	c, err := s.owned(ctx, sub, id, false)
	if err != nil {
		return nil, err
	}
	if time.Since(c.CheckedAt) >= manualRefreshGap {
		_, cred, err := s.credentials()
		if err != nil {
			return nil, err
		}
		if err := s.refresh(ctx, cred, *c); err != nil && !errors.Is(err, errNotFound) {
			return nil, apiError(err)
		}
		if c, err = s.Store.GetWoWCharacter(ctx, id); err != nil {
			return nil, err
		}
	}
	v := s.view(*c)
	return &v, nil
}

// refresh reads a character again and stores the result. A character
// Blizzard no longer serves keeps its data and is marked not_found.
func (s *Service) refresh(ctx context.Context, cred Credentials, c store.WoWCharacter) error {
	profile, err := s.fetch(ctx, cred, c.Region, c.Slug)
	if err != nil {
		reason := "failed"
		if errors.Is(err, errNotFound) {
			reason = "not_found"
		}
		if merr := s.Store.MarkWoWCharacterFailed(ctx, c.ID, reason); merr != nil {
			return merr
		}
		return err
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	avatar, err := s.avatar(ctx, cred, c.Region, c.Slug, c.AvatarFileID)
	if err != nil {
		s.Log.Warn("loading a character avatar failed", "character", c.Slug, "error", err)
	}
	if err := s.Store.UpdateWoWCharacter(ctx, c.ID, raw, avatar); err != nil {
		if avatar != nil {
			_ = s.Store.MarkFileDeleted(ctx, *avatar)
		}
		return err
	}
	s.classIcon(ctx, cred, c.Region, profile.Class.ID)
	var old Profile
	_ = json.Unmarshal(c.Profile, &old)
	if c.IsMain && (old.Name != profile.Name || old.Surname != profile.Surname || old.Level != profile.Level ||
		old.Class.ID != profile.Class.ID || old.Faction.Type != profile.Faction.Type) {
		s.publish(ctx, c.UserID)
	}
	return nil
}

// SetMain makes one of the caller's characters the main.
func (s *Service) SetMain(ctx context.Context, sub channels.Subject, id string) error {
	c, err := s.owned(ctx, sub, id, false)
	if err != nil {
		return err
	}
	if !c.IsMain {
		if err := s.Store.SetWoWMain(ctx, c.UserID, c.ID); err != nil {
			return err
		}
		s.publish(ctx, c.UserID)
	}
	return nil
}

// Remove unlinks a character: the caller's own, or any with manage. It
// returns the removed character.
func (s *Service) Remove(ctx context.Context, sub channels.Subject, id string) (*CharacterView, error) {
	c, err := s.owned(ctx, sub, id, true)
	if err != nil {
		return nil, err
	}
	gone, err := s.Store.DeleteWoWCharacter(ctx, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.publish(ctx, c.UserID)
	v := s.view(*gone)
	v.AvatarURL = nil
	return &v, nil
}

// RefreshStale reads characters that were not checked for RefreshInterval
// and removes unused images (background job).
func (s *Service) RefreshStale(ctx context.Context) error {
	if !s.Apps.Enabled(ID) {
		return nil
	}
	if _, err := s.Store.CleanWoWMedia(ctx); err != nil {
		return err
	}
	_, cred, err := s.credentials()
	if err != nil {
		return nil
	}
	list, err := s.Store.StaleWoWCharacters(ctx, time.Now().Add(-RefreshInterval), refreshBatch)
	if err != nil {
		return err
	}
	failed := 0
	for _, c := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.refresh(ctx, cred, c); err != nil && !errors.Is(err, errNotFound) {
			failed++
			if errors.Is(err, errCredentials) || errors.Is(err, errNotConfigured) {
				return err
			}
		}
	}
	if failed > 0 {
		s.Log.Warn("refreshing characters failed", "failed", failed, "of", len(list))
	}
	return nil
}
