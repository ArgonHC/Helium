// Package raidvoices implements the Raid Voices app: members of a voice
// channel get raid roles (raid leader, tank, healer, ...). Roles marked as
// priority roles make their holders priority speakers in that channel, so
// everyone else is ducked while they talk.
package raidvoices

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ID is the app id.
const ID = "raid-voices"

// PermAssign lets members give raid roles to others.
const PermAssign = "assign"

// Limits of the settings.
const (
	MaxRoles       = 12
	MaxNameRunes   = 24
	MinDuckingDB   = 6
	MaxDuckingDB   = 40
	defaultDucking = 12
)

// Icons a raid role can use (drawn by the web app).
var Icons = []string{"crown", "shield", "cross", "sword", "star", "flag", "target", "bolt"}

// Role is a raid role. Built-in roles (leader, tank, healer, damage,
// support) may leave Name empty; clients then show a translated name.
type Role struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Color    string `json:"color"`
	Priority bool   `json:"priority"`
}

// Settings of the app.
type Settings struct {
	Roles []Role `json:"roles"`
	// DuckingDB is how much other speakers are lowered while a member with
	// a priority role talks.
	DuckingDB int `json:"ducking_db"`
	// SelfAssign lets members pick a role without priority themselves.
	SelfAssign bool `json:"self_assign"`
}

// BuiltinRoles are the keys whose name may be empty.
var BuiltinRoles = []string{"leader", "tank", "healer", "damage", "support"}

// Defaults are the settings of a fresh installation.
func Defaults() Settings {
	return Settings{
		Roles: []Role{
			{Key: "leader", Icon: "crown", Color: "#e2a03f", Priority: true},
			{Key: "tank", Icon: "shield", Color: "#6c8ebf"},
			{Key: "healer", Icon: "cross", Color: "#4caf7a"},
			{Key: "damage", Icon: "sword", Color: "#d9534f"},
			{Key: "support", Icon: "star", Color: "#a77bd6", Priority: true},
		},
		DuckingDB:  defaultDucking,
		SelfAssign: true,
	}
}

var (
	keyPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)
	colorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// Validate checks and normalises settings.
func Validate(s Settings) (Settings, error) {
	if len(s.Roles) == 0 || len(s.Roles) > MaxRoles {
		return s, apperr.Invalid("settings.roles", "Define 1 to 12 raid roles.")
	}
	seen := map[string]bool{}
	for i := range s.Roles {
		r := &s.Roles[i]
		r.Key = strings.TrimSpace(strings.ToLower(r.Key))
		r.Name = strings.TrimSpace(r.Name)
		r.Color = strings.ToLower(strings.TrimSpace(r.Color))
		if !keyPattern.MatchString(r.Key) {
			return s, apperr.Invalid("settings.roles", "Role keys use 1 to 24 lowercase letters, digits and hyphens.")
		}
		if seen[r.Key] {
			return s, apperr.Invalid("settings.roles", "Role keys must be unique.")
		}
		seen[r.Key] = true
		n := utf8.RuneCountInString(r.Name)
		if n > MaxNameRunes || strings.IndexFunc(r.Name, unicode.IsControl) >= 0 {
			return s, apperr.Invalid("settings.roles", "Role names have at most 24 characters.")
		}
		if n == 0 && !isBuiltin(r.Key) {
			return s, apperr.Invalid("settings.roles", "Give every custom role a name.")
		}
		if !isIcon(r.Icon) {
			return s, apperr.Invalid("settings.roles", "Choose one of the offered icons.")
		}
		if !colorPattern.MatchString(r.Color) {
			return s, apperr.Invalid("settings.roles", "Colours are written as #rrggbb.")
		}
	}
	if s.DuckingDB < MinDuckingDB || s.DuckingDB > MaxDuckingDB {
		return s, apperr.Invalid("settings.ducking_db", "Choose a value between 6 and 40 dB.")
	}
	return s, nil
}

func isBuiltin(key string) bool {
	for _, k := range BuiltinRoles {
		if k == key {
			return true
		}
	}
	return false
}

func isIcon(name string) bool {
	for _, i := range Icons {
		if i == name {
			return true
		}
	}
	return false
}

// Voice is the part of the realtime hub the app needs.
type Voice interface {
	// VoiceChannelOf returns the voice channel a user is connected to
	// ("" if none).
	VoiceChannelOf(userID string) string
	// RefreshVoice re-applies voice permissions (priority speakers).
	RefreshVoice()
	// PublishChannel sends an event to everyone who can see a channel.
	PublishChannel(channelID, typ string, data any)
}

// Service is the Raid Voices app.
type Service struct {
	Store    *store.Store
	Apps     *apps.Manager
	Channels *channels.Service
	// Voice is set once the realtime hub exists.
	Voice Voice

	mu     sync.RWMutex
	assign map[string]map[string]string // channel id -> user id -> role key
}

var _ apps.App = (*Service)(nil)

// Definition implements apps.App.
func (s *Service) Definition() apps.Definition {
	return apps.Definition{ID: ID, Version: "1.0.0", Permissions: []apps.Permission{
		{Key: PermAssign, Seed: rbac.MoveMembers},
	}}
}

// DefaultSettings implements apps.App.
func (s *Service) DefaultSettings() json.RawMessage {
	b, _ := json.Marshal(Defaults())
	return b
}

// ValidateSettings implements apps.App.
func (s *Service) ValidateSettings(_ context.Context, _, next json.RawMessage) (json.RawMessage, error) {
	var set Settings
	if err := apps.Decode(next, &set); err != nil {
		return nil, err
	}
	set, err := Validate(set)
	if err != nil {
		return nil, err
	}
	return json.Marshal(set)
}

// AdminSettings implements apps.App.
func (s *Service) AdminSettings(raw json.RawMessage) any { return parse(raw) }

// PublicSettings implements apps.App.
func (s *Service) PublicSettings(raw json.RawMessage) any { return parse(raw) }

// Purge implements apps.App.
func (s *Service) Purge(ctx context.Context, tx *store.Store) error {
	return tx.DeleteAllRaidAssignments(ctx)
}

// Changed implements apps.App: roles that were removed lose their
// assignments, and priority speakers are recomputed.
func (s *Service) Changed(ctx context.Context) {
	if set, ok := s.settings(); ok {
		keep := make([]string, 0, len(set.Roles))
		for _, r := range set.Roles {
			keep = append(keep, r.Key)
		}
		_ = s.Store.PruneRaidRoles(ctx, keep)
	}
	_ = s.Load(ctx)
	if s.Voice != nil {
		s.Voice.RefreshVoice()
	}
}

func parse(raw json.RawMessage) Settings {
	set := Defaults()
	_ = json.Unmarshal(raw, &set)
	return set
}

// settings returns the settings while the app is enabled.
func (s *Service) settings() (Settings, bool) {
	raw, err := s.Apps.Settings(ID)
	if err != nil {
		return Settings{}, false
	}
	return parse(raw), true
}

// Load reads all assignments into memory.
func (s *Service) Load(ctx context.Context) error {
	list, err := s.Store.ListRaidAssignments(ctx)
	if err != nil {
		return err
	}
	m := map[string]map[string]string{}
	for _, a := range list {
		if m[a.ChannelID] == nil {
			m[a.ChannelID] = map[string]string{}
		}
		m[a.ChannelID][a.UserID] = a.RoleKey
	}
	s.mu.Lock()
	s.assign = m
	s.mu.Unlock()
	return nil
}

// VoicePriority reports whether a member holds a priority role in a channel.
func (s *Service) VoicePriority(channelID, userID string) bool {
	set, ok := s.settings()
	if !ok {
		return false
	}
	s.mu.RLock()
	key := s.assign[channelID][userID]
	s.mu.RUnlock()
	if key == "" {
		return false
	}
	for _, r := range set.Roles {
		if r.Key == key {
			return r.Priority
		}
	}
	return false
}

// Assignments returns the raid roles in the channels a member can see.
func (s *Service) Assignments(sub channels.Subject) (map[string]map[string]string, error) {
	if !s.Apps.Enabled(ID) {
		return nil, apps.ErrDisabled
	}
	out := map[string]map[string]string{}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for ch, users := range s.assign {
		if !s.Channels.CanView(sub, ch) {
			continue
		}
		cp := make(map[string]string, len(users))
		for u, k := range users {
			cp[u] = k
		}
		out[ch] = cp
	}
	return out, nil
}

// Errors of the assignment API.
var (
	ErrNotVoice     = apperr.BadRequest("not_voice_channel", "This is not a voice channel.")
	ErrNotConnected = apperr.BadRequest("raid_not_connected", "This member is not connected to the voice channel.")
	ErrUnknownRole  = apperr.Invalid("role", "This raid role does not exist.")
)

// voiceChannel checks that a member may see a voice channel.
func (s *Service) voiceChannel(sub channels.Subject, channelID string) error {
	c, ok := s.Channels.Get(channelID)
	if !ok || !s.Channels.CanView(sub, channelID) {
		return apperr.ErrNotFound
	}
	if c.Kind != store.ChannelVoice {
		return ErrNotVoice
	}
	return nil
}

// Assign gives a member of a voice channel a raid role; an empty role
// removes it. Members with the assign permission may change everyone's
// role; others may remove their own role and, if self assignment is on,
// pick a role without priority.
func (s *Service) Assign(ctx context.Context, actor channels.Subject, channelID, userID, roleKey string) error {
	set, ok := s.settings()
	if !ok {
		return apps.ErrDisabled
	}
	if err := s.voiceChannel(actor, channelID); err != nil {
		return err
	}
	var role *Role
	if roleKey != "" {
		for i := range set.Roles {
			if set.Roles[i].Key == roleKey {
				role = &set.Roles[i]
			}
		}
		if role == nil {
			return ErrUnknownRole
		}
	}
	if !s.Apps.Allowed(ID, PermAssign, actor) {
		self := userID == actor.UserID
		if !self || (role != nil && (!set.SelfAssign || role.Priority)) {
			return apperr.ErrForbidden
		}
	}
	if role != nil {
		if s.Voice == nil {
			return ErrNotConnected
		}
		if s.Voice.VoiceChannelOf(userID) != channelID {
			return ErrNotConnected
		}
		if err := s.Store.SetRaidAssignment(ctx, store.RaidAssignment{ChannelID: channelID, UserID: userID, RoleKey: role.Key}, actor.UserID); err != nil {
			return err
		}
	} else if err := s.Store.DeleteRaidAssignment(ctx, channelID, userID); err != nil {
		return err
	}
	s.mu.Lock()
	if s.assign == nil {
		s.assign = map[string]map[string]string{}
	}
	if role != nil {
		if s.assign[channelID] == nil {
			s.assign[channelID] = map[string]string{}
		}
		s.assign[channelID][userID] = role.Key
	} else if users := s.assign[channelID]; users != nil {
		delete(users, userID)
		if len(users) == 0 {
			delete(s.assign, channelID)
		}
	}
	s.mu.Unlock()
	s.publish(channelID)
	return nil
}

// Clear removes all raid roles of a channel (assign permission).
func (s *Service) Clear(ctx context.Context, actor channels.Subject, channelID string) error {
	if !s.Apps.Enabled(ID) {
		return apps.ErrDisabled
	}
	if err := s.voiceChannel(actor, channelID); err != nil {
		return err
	}
	if !s.Apps.Allowed(ID, PermAssign, actor) {
		return apperr.ErrForbidden
	}
	if err := s.Store.ClearRaidChannel(ctx, channelID); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.assign, channelID)
	s.mu.Unlock()
	s.publish(channelID)
	return nil
}

// publish sends the roles of a channel and re-applies priorities.
func (s *Service) publish(channelID string) {
	if s.Voice == nil {
		return
	}
	s.mu.RLock()
	users := make(map[string]string, len(s.assign[channelID]))
	for u, k := range s.assign[channelID] {
		users[u] = k
	}
	s.mu.RUnlock()
	s.Voice.PublishChannel(channelID, "raid.roles", map[string]any{"channel_id": channelID, "roles": users})
	s.Voice.RefreshVoice()
}
