// Package soundboard implements the Soundboard app: short sounds stored once
// for the whole server that members with the play permission play to
// everyone in their voice channel.
//
// The server never mixes audio into the voice channel. Playing a sound
// sends a soundboard.play event with a signed download URL to everyone
// connected to the channel, and each client plays the sound itself (with
// its own soundboard volume, silent while deafened).
package soundboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ID is the app id.
const ID = "soundboard"

// App permissions.
const (
	// PermPlay lets members play sounds in their voice channel.
	PermPlay = "play"
	// PermManage lets members upload, edit and delete sounds.
	PermManage = "manage"
)

// Limits.
const (
	MaxSounds     = 100
	MaxSoundBytes = 4 << 20
	MaxNameRunes  = 32
	MaxEmojiBytes = 32
	MinCooldown   = 1
	MaxCooldown   = 60
	MinDuration   = 1
	MaxDuration   = 30
	DefaultVolume = 100

	defaultCooldown = 3
	defaultDuration = 10
)

// Settings of the app.
type Settings struct {
	// CooldownSeconds is how long a member waits between two sounds.
	CooldownSeconds int `json:"cooldown_seconds"`
	// MaxDurationSeconds is the longest sound that can be uploaded.
	MaxDurationSeconds int `json:"max_duration_seconds"`
}

// Defaults are the settings of a fresh installation.
func Defaults() Settings {
	return Settings{CooldownSeconds: defaultCooldown, MaxDurationSeconds: defaultDuration}
}

// Validate checks settings.
func Validate(s Settings) (Settings, error) {
	if s.CooldownSeconds < MinCooldown || s.CooldownSeconds > MaxCooldown {
		return s, apperr.Invalid("settings.cooldown_seconds", "Choose a value between 1 and 60 seconds.")
	}
	if s.MaxDurationSeconds < MinDuration || s.MaxDurationSeconds > MaxDuration {
		return s, apperr.Invalid("settings.max_duration_seconds", "Choose a value between 1 and 30 seconds.")
	}
	return s, nil
}

// Errors returned to clients.
var (
	ErrInvalidSound = apperr.New(http.StatusUnprocessableEntity, "sound_invalid",
		"This is not an MP3, Ogg (Vorbis or Opus) or WAV file, or it is damaged.")
	ErrTooLong    = apperr.New(http.StatusUnprocessableEntity, "sound_too_long", "The sound is longer than this server allows.")
	ErrLimit      = apperr.Conflict("sound_limit", "The server already has the maximum number of sounds.")
	ErrNameTaken  = apperr.Conflict("sound_name_taken", "A sound with this name already exists.")
	ErrNotInVoice = apperr.BadRequest("soundboard_not_in_voice", "Join a voice channel to play sounds.")
	ErrMuted      = apperr.Forbidden("soundboard_muted", "You cannot play sounds while you may not speak in the channel.")
)

// Voice is the part of the realtime hub the app needs.
type Voice interface {
	// VoiceSpeaker returns the voice channel of a user ("" if none) and
	// whether others can hear them there.
	VoiceSpeaker(userID string) (channelID string, audible bool)
	// PublishVoice sends an event to everyone connected to a voice channel.
	PublishVoice(channelID, typ string, data any)
	// PublishAll sends an event to every connected member.
	PublishAll(typ string, data any)
}

// Service is the Soundboard app.
type Service struct {
	Store *store.Store
	Apps  *apps.Manager
	Files *files.Service
	// Voice is set once the realtime hub exists.
	Voice Voice

	now func() time.Time

	mu   sync.Mutex
	last map[string]time.Time // user id -> last sound played
}

var _ apps.App = (*Service)(nil)

// New creates the app.
func New(st *store.Store, mgr *apps.Manager, f *files.Service) *Service {
	return &Service{Store: st, Apps: mgr, Files: f, now: time.Now, last: map[string]time.Time{}}
}

// Definition implements apps.App.
func (s *Service) Definition() apps.Definition {
	return apps.Definition{ID: ID, Version: "1.0.0", Permissions: []apps.Permission{
		{Key: PermPlay, Seed: rbac.MuteMembers},
		{Key: PermManage, Seed: rbac.ManageServer},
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
	return tx.PurgeSounds(ctx)
}

// Changed implements apps.App: cooldowns start over.
func (s *Service) Changed(context.Context) {
	s.mu.Lock()
	clear(s.last)
	s.mu.Unlock()
}

func parse(raw json.RawMessage) Settings {
	set := Defaults()
	_ = json.Unmarshal(raw, &set)
	return set
}

// settings returns the settings while the app is enabled.
func (s *Service) settings() (Settings, error) {
	raw, err := s.Apps.Settings(ID)
	if err != nil {
		return Settings{}, err
	}
	return parse(raw), nil
}

// allowed checks that the app is enabled and the member holds a permission.
func (s *Service) allowed(actor channels.Subject, perm string) (Settings, error) {
	set, err := s.settings()
	if err != nil {
		return set, err
	}
	if !s.Apps.Allowed(ID, perm, actor) {
		return set, apperr.ErrForbidden
	}
	return set, nil
}

// ---------------------------------------------------------------------------
// Sounds
// ---------------------------------------------------------------------------

// SoundView is a sound as clients see it.
type SoundView struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Emoji      *string   `json:"emoji"`
	Volume     int       `json:"volume"`
	DurationMS int       `json:"duration_ms"`
	URL        string    `json:"url"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (s *Service) view(snd store.Sound) SoundView {
	return SoundView{ID: snd.ID, Name: snd.Name, Emoji: snd.Emoji, Volume: snd.Volume, DurationMS: snd.DurationMS,
		URL: s.Files.URL(snd.FileID), CreatedAt: snd.CreatedAt, UpdatedAt: snd.UpdatedAt}
}

// Sounds lists all sounds (play or manage permission).
func (s *Service) Sounds(ctx context.Context, actor channels.Subject) ([]SoundView, error) {
	if _, err := s.allowed(actor, PermPlay); err != nil {
		if _, err2 := s.allowed(actor, PermManage); err2 != nil {
			return nil, err
		}
	}
	list, err := s.Store.ListSounds(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SoundView, 0, len(list))
	for _, snd := range list {
		out = append(out, s.view(snd))
	}
	return out, nil
}

// SoundInput holds the editable fields of a sound.
type SoundInput struct {
	Name  string  `json:"name"`
	Emoji *string `json:"emoji"`
	// Volume in percent (1-100).
	Volume int `json:"volume"`
}

// Normalize checks and cleans the fields of a sound.
func Normalize(in SoundInput) (SoundInput, error) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	n := utf8.RuneCountInString(in.Name)
	if n == 0 || n > MaxNameRunes || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		return in, apperr.Invalid("name", "Give the sound a name with at most 32 characters.")
	}
	if in.Emoji != nil {
		e := strings.TrimSpace(*in.Emoji)
		switch {
		case e == "":
			in.Emoji = nil
		case !isEmoji(e):
			return in, apperr.Invalid("emoji", "Choose an emoji.")
		default:
			in.Emoji = &e
		}
	}
	if in.Volume < 1 || in.Volume > 100 {
		return in, apperr.Invalid("volume", "Choose a volume between 1 and 100 %.")
	}
	return in, nil
}

// isEmoji accepts short strings made of symbols (an emoji with its
// modifiers and joiners), not words.
func isEmoji(s string) bool {
	if len(s) > MaxEmojiBytes || !utf8.ValidString(s) {
		return false
	}
	symbol := false
	for _, r := range s {
		switch {
		case r == 0x20e3:
			// Combining keycap (1️⃣, #️⃣).
			symbol = true
		case r == 0x200d || r == 0xfe0f || (r >= 0x1f3fb && r <= 0x1f3ff) || (r >= 0xe0020 && r <= 0xe007f):
			// Joiner, variation selector, skin tones, tag characters.
		case unicode.IsControl(r) || unicode.IsSpace(r) || unicode.IsLetter(r) && r < 0x2000:
			return false
		case r >= 0x2000:
			symbol = true
		case r >= '0' && r <= '9' || r == '#' || r == '*':
			// Keycap bases.
		default:
			return false
		}
	}
	return symbol
}

func (s *Service) changed() {
	if s.Voice != nil {
		s.Voice.PublishAll("soundboard.sounds", map[string]any{})
	}
}

// Create stores an uploaded sound (manage permission).
func (s *Service) Create(ctx context.Context, actor channels.Subject, in SoundInput, body io.Reader) (*SoundView, error) {
	set, err := s.allowed(actor, PermManage)
	if err != nil {
		return nil, err
	}
	in, err = Normalize(in)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxSoundBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, files.ErrEmpty
	}
	if len(data) > MaxSoundBytes {
		return nil, files.ErrTooLarge
	}
	audio, err := Probe(data)
	if err != nil {
		return nil, ErrInvalidSound
	}
	if audio.Duration > time.Duration(set.MaxDurationSeconds)*time.Second+50*time.Millisecond {
		return nil, ErrTooLong
	}
	f, err := s.Files.Upload(ctx, files.UploadInput{UploaderID: &actor.UserID, Purpose: files.PurposeSound,
		Name: "sound." + audio.Format, Body: bytes.NewReader(data), SkipQuota: true, MaxBytes: MaxSoundBytes})
	if err != nil {
		return nil, err
	}
	ms := max(int(audio.Duration/time.Millisecond), 1)
	snd, err := s.Store.CreateSound(ctx, store.Sound{Name: in.Name, Emoji: in.Emoji, Volume: in.Volume, FileID: f.ID,
		DurationMS: ms, CreatedBy: &actor.UserID}, MaxSounds)
	if err != nil {
		_ = s.Store.MarkFileDeleted(ctx, f.ID)
		switch {
		case errors.Is(err, store.ErrSoundLimit):
			return nil, ErrLimit
		case errors.Is(err, store.ErrConflict):
			return nil, ErrNameTaken
		}
		return nil, err
	}
	s.changed()
	v := s.view(*snd)
	return &v, nil
}

// Update changes the name, emoji and volume of a sound (manage permission).
func (s *Service) Update(ctx context.Context, actor channels.Subject, id string, in SoundInput) (*SoundView, error) {
	if _, err := s.allowed(actor, PermManage); err != nil {
		return nil, err
	}
	in, err := Normalize(in)
	if err != nil {
		return nil, err
	}
	snd, err := s.Store.UpdateSound(ctx, id, in.Name, in.Emoji, in.Volume)
	if errors.Is(err, store.ErrConflict) {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	s.changed()
	v := s.view(*snd)
	return &v, nil
}

// Delete removes a sound (manage permission).
func (s *Service) Delete(ctx context.Context, actor channels.Subject, id string) (*store.Sound, error) {
	if _, err := s.allowed(actor, PermManage); err != nil {
		return nil, err
	}
	snd, err := s.Store.DeleteSound(ctx, id)
	if err != nil {
		return nil, err
	}
	s.changed()
	return snd, nil
}

// PlayEvent is sent to everyone in the voice channel.
type PlayEvent struct {
	ChannelID string    `json:"channel_id"`
	UserID    string    `json:"user_id"`
	Sound     SoundView `json:"sound"`
}

// Play plays a sound in the voice channel the member is connected to (play
// permission). Members wait the cooldown between two sounds and must be
// audible in the channel.
func (s *Service) Play(ctx context.Context, actor channels.Subject, id string) error {
	set, err := s.allowed(actor, PermPlay)
	if err != nil {
		return err
	}
	if s.Voice == nil {
		return ErrNotInVoice
	}
	channelID, audible := s.Voice.VoiceSpeaker(actor.UserID)
	if channelID == "" {
		return ErrNotInVoice
	}
	if !audible {
		return ErrMuted
	}
	snd, err := s.Store.GetSound(ctx, id)
	if err != nil {
		return err
	}
	if err := s.cooldown(actor.UserID, time.Duration(set.CooldownSeconds)*time.Second); err != nil {
		return err
	}
	s.Voice.PublishVoice(channelID, "soundboard.play", PlayEvent{ChannelID: channelID, UserID: actor.UserID, Sound: s.view(*snd)})
	return nil
}

// cooldown records a sound of a member, or returns how long to wait.
func (s *Service) cooldown(userID string, wait time.Duration) error {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.last[userID]; ok && now.Before(last.Add(wait)) {
		return &apperr.Error{Status: http.StatusTooManyRequests, Code: "soundboard_cooldown",
			Message: "Wait a moment before you play the next sound.", RetryAfter: last.Add(wait).Sub(now)}
	}
	for u, t := range s.last {
		if now.Sub(t) > MaxCooldown*time.Second {
			delete(s.last, u)
		}
	}
	s.last[userID] = now
	return nil
}
