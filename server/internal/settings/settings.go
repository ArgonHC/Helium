// Package settings provides typed, validated access to the server_settings
// table with a short in-memory cache.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/store"
)

// Keys used by the backend.
const (
	ServerName                 = "server.name"
	ServerDescription          = "server.description"
	ServerDefaultLocale        = "server.default_locale"
	RegistrationMode           = "registration.mode"
	RegistrationRequireApprove = "registration.require_approval"
	RegistrationDefaultRole    = "registration.default_role"
	MFARequiredForAdmins       = "security.mfa_required_for_admins"
	MFARequiredForAll          = "security.mfa_required_for_all"
	PasskeysEnabled            = "security.passkeys_enabled"
	PasswordMinLength          = "security.password_min_length"
	SessionTTLHours            = "security.session_ttl_hours"
	SessionIdleHours           = "security.session_idle_timeout_hours"
	BanIPOnBan                 = "security.ban_ip_on_ban"
	GuestDefaultTTLHours       = "guests.default_ttl_hours"
	UploadsEnabled             = "uploads.enabled"
	UploadsMaxFileBytes        = "uploads.max_file_bytes"
	UploadsUserQuotaBytes      = "uploads.user_quota_bytes"
	UploadsServerQuotaBytes    = "uploads.server_quota_bytes"
	UploadsEncryptAtRest       = "uploads.encrypt_at_rest"
	UploadsVirusScan           = "uploads.virus_scan"
	UploadsBlockedMimeTypes    = "uploads.blocked_mime_types"
	RetentionMessageDays       = "retention.message_days"
	RetentionFileDays          = "retention.file_days"
	LinkPreviewsEnabled        = "link_previews.enabled"
	VoiceDefaultBitrate        = "voice.default_bitrate"
	VoiceMaxBitrate            = "voice.max_bitrate"
	VoiceActiveSpeakers        = "voice.active_speakers"
	VoiceAFKChannelID          = "voice.afk_channel_id"
	VoiceAFKTimeoutMinutes     = "voice.afk_timeout_minutes"
	VoiceTempChannelsEnabled   = "voice.temp_channels_enabled"
	VoiceMaxTempChannelsUser   = "voice.max_temp_channels_per_user"
	VideoMaxBitrate            = "video.max_bitrate"
	VideoScreenShareMaxFPS     = "video.screen_share_max_fps"
	UpdatesCheckEnabled        = "updates.check_enabled"
	UpdatesCheckIntervalHours  = "updates.check_interval_hours"
	WordFilterEnabled          = "moderation.word_filter_enabled"
	BlockedWords               = "moderation.blocked_words"
	// DashboardBannerInterval: seconds between slides of the dashboard
	// banners (0 = no automatic change).
	DashboardBannerInterval = "dashboard.banner_interval_seconds"

	// Internal keys, not editable through the admin API.
	UpdatesState = "updates.state"
	// UpdatesDownloads is the list of app installers on GitHub.
	UpdatesDownloads = "updates.downloads"
	SystemVersion    = "system.last_version"
	EnvBootstrapped  = "bootstrap.env_applied"
	// FederationServerID is this server's federation id (migration 000011).
	FederationServerID = "federation.server_id"
	// ServerIconFileID is the file id of the server icon (migration 000018,
	// changed through /api/admin/branding/icon).
	ServerIconFileID = store.ServerIconSetting
)

type validator func(raw json.RawMessage, limits Limits) error

// Limits are deployment limits that settings must not exceed.
type Limits struct {
	MaxUploadBytes int64
}

func boolean(raw json.RawMessage, _ Limits) error {
	var b bool
	return json.Unmarshal(raw, &b)
}

func intRange(minV, maxV int64) validator {
	return func(raw json.RawMessage, _ Limits) error {
		var n int64
		if err := json.Unmarshal(raw, &n); err != nil {
			return errors.New("must be an integer")
		}
		if n < minV || n > maxV {
			return fmt.Errorf("must be between %d and %d", minV, maxV)
		}
		return nil
	}
}

func stringLen(minV, maxV int) validator {
	return func(raw json.RawMessage, _ Limits) error {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return errors.New("must be a string")
		}
		if n := len([]rune(s)); n < minV || n > maxV {
			return fmt.Errorf("length must be between %d and %d", minV, maxV)
		}
		return nil
	}
}

func oneOf(values ...string) validator {
	return func(raw json.RawMessage, _ Limits) error {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return errors.New("must be a string")
		}
		for _, v := range values {
			if s == v {
				return nil
			}
		}
		return fmt.Errorf("must be one of %v", values)
	}
}

var (
	mimeRe = regexp.MustCompile(`^[a-z0-9.+-]+/[a-z0-9.+*-]+$`)
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

var definitions = map[string]validator{
	ServerName:                 stringLen(1, 64),
	ServerDescription:          stringLen(0, 512),
	ServerDefaultLocale:        oneOf("en", "de"),
	RegistrationMode:           oneOf("closed", "invite", "open"),
	RegistrationRequireApprove: boolean,
	RegistrationDefaultRole:    oneOf("user", "guest"),
	MFARequiredForAdmins:       boolean,
	MFARequiredForAll:          boolean,
	PasskeysEnabled:            boolean,
	PasswordMinLength:          intRange(12, 128),
	SessionTTLHours:            intRange(1, 8760),
	SessionIdleHours:           intRange(1, 8760),
	BanIPOnBan:                 boolean,
	GuestDefaultTTLHours:       intRange(1, 8760),
	UploadsEnabled:             boolean,
	UploadsMaxFileBytes: func(raw json.RawMessage, l Limits) error {
		max := l.MaxUploadBytes
		if max <= 0 {
			max = 10 << 30
		}
		if err := intRange(1024, max)(raw, l); err != nil {
			return fmt.Errorf("%w (raise HELIUM_UPLOAD_MAX_MB for larger files)", err)
		}
		return nil
	},
	UploadsUserQuotaBytes:   intRange(0, 1<<50),
	UploadsServerQuotaBytes: intRange(0, 1<<50),
	UploadsEncryptAtRest:    boolean,
	UploadsVirusScan:        boolean,
	UploadsBlockedMimeTypes: func(raw json.RawMessage, _ Limits) error {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return errors.New("must be a list of MIME types")
		}
		if len(list) > 200 {
			return errors.New("too many entries")
		}
		for _, m := range list {
			if !mimeRe.MatchString(m) {
				return fmt.Errorf("invalid MIME type %q", m)
			}
		}
		return nil
	},
	RetentionMessageDays: intRange(0, 36500),
	RetentionFileDays:    intRange(0, 36500),
	LinkPreviewsEnabled:  boolean,
	VoiceDefaultBitrate:  intRange(16000, 320000),
	VoiceMaxBitrate:      intRange(16000, 320000),
	VoiceActiveSpeakers:  intRange(3, 5),
	VoiceAFKChannelID: func(raw json.RawMessage, _ Limits) error {
		if string(raw) == "null" {
			return nil
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || !uuidRe.MatchString(s) {
			return errors.New("must be null or a channel id")
		}
		return nil
	},
	VoiceAFKTimeoutMinutes:    intRange(1, 1440),
	VoiceTempChannelsEnabled:  boolean,
	VoiceMaxTempChannelsUser:  intRange(0, 10),
	VideoMaxBitrate:           intRange(100000, 10000000),
	VideoScreenShareMaxFPS:    intRange(5, 60),
	UpdatesCheckEnabled:       boolean,
	UpdatesCheckIntervalHours: intRange(1, 168),
	WordFilterEnabled:         boolean,
	DashboardBannerInterval: func(raw json.RawMessage, _ Limits) error {
		var n int64
		if err := json.Unmarshal(raw, &n); err != nil || (n != 0 && (n < 3 || n > 120)) {
			return errors.New("must be 0 (off) or between 3 and 120")
		}
		return nil
	},
	BlockedWords: func(raw json.RawMessage, _ Limits) error {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return errors.New("must be a list of words")
		}
		if len(list) > 500 {
			return errors.New("too many entries (at most 500)")
		}
		for _, w := range list {
			if n := utf8.RuneCountInString(strings.TrimSpace(w)); n < 1 || n > 64 {
				return fmt.Errorf("entry %q must have 1 to 64 characters", w)
			}
		}
		return nil
	},
}

// EditableKeys returns all keys administrators may change, sorted.
func EditableKeys() []string {
	keys := make([]string, 0, len(definitions))
	for k := range definitions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ErrUnknownKey is returned for keys that are not editable.
var ErrUnknownKey = errors.New("unknown or read-only setting")

// ValidationError describes an invalid value.
type ValidationError struct {
	Key string
	Err error
}

func (e *ValidationError) Error() string { return fmt.Sprintf("%s: %v", e.Key, e.Err) }

// Service caches and validates settings.
type Service struct {
	store  *store.Store
	limits Limits

	mu      sync.RWMutex
	cache   map[string]json.RawMessage
	fetched time.Time
	ttl     time.Duration
}

// New creates a Service.
func New(s *store.Store, limits Limits) *Service {
	return &Service{store: s, limits: limits, ttl: 10 * time.Second}
}

func (s *Service) load(ctx context.Context) (map[string]json.RawMessage, error) {
	s.mu.RLock()
	if s.cache != nil && time.Since(s.fetched) < s.ttl {
		c := s.cache
		s.mu.RUnlock()
		return c, nil
	}
	s.mu.RUnlock()
	all, err := s.store.AllSettings(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache, s.fetched = all, time.Now()
	s.mu.Unlock()
	return all, nil
}

// Invalidate drops the cache.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

// Raw returns the raw JSON value of a key (nil if missing).
func (s *Service) Raw(ctx context.Context, key string) (json.RawMessage, error) {
	all, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return all[key], nil
}

// Bool returns a boolean setting, or def if missing or invalid.
func (s *Service) Bool(ctx context.Context, key string, def bool) bool {
	raw, err := s.Raw(ctx, key)
	var v bool
	if err != nil || raw == nil || json.Unmarshal(raw, &v) != nil {
		return def
	}
	return v
}

// Int returns an integer setting, or def if missing or invalid.
func (s *Service) Int(ctx context.Context, key string, def int64) int64 {
	raw, err := s.Raw(ctx, key)
	var v int64
	if err != nil || raw == nil || json.Unmarshal(raw, &v) != nil {
		return def
	}
	return v
}

// String returns a string setting, or def if missing or invalid.
func (s *Service) String(ctx context.Context, key, def string) string {
	raw, err := s.Raw(ctx, key)
	var v string
	if err != nil || raw == nil || json.Unmarshal(raw, &v) != nil {
		return def
	}
	return v
}

// Editable returns all editable settings.
func (s *Service) Editable(ctx context.Context) (map[string]json.RawMessage, error) {
	all, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(definitions))
	for k := range definitions {
		if v, ok := all[k]; ok {
			out[k] = v
		} else {
			out[k] = json.RawMessage("null")
		}
	}
	return out, nil
}

// Validate checks a set of changes without saving them.
func (s *Service) Validate(changes map[string]json.RawMessage) error {
	for k, v := range changes {
		def, ok := definitions[k]
		if !ok {
			return &ValidationError{Key: k, Err: ErrUnknownKey}
		}
		if err := def(v, s.limits); err != nil {
			return &ValidationError{Key: k, Err: err}
		}
	}
	return nil
}

// Update validates and stores changes atomically.
func (s *Service) Update(ctx context.Context, changes map[string]json.RawMessage, by *string) error {
	if err := s.Validate(changes); err != nil {
		return err
	}
	err := s.store.InTx(ctx, func(tx *store.Store) error {
		for k, v := range changes {
			if err := tx.SetSetting(ctx, k, v, by); err != nil {
				return err
			}
		}
		return nil
	})
	s.Invalidate()
	return err
}

// SetInternal stores an internal (non-editable) value.
func (s *Service) SetInternal(ctx context.Context, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	err = s.store.SetSetting(ctx, key, b, nil)
	s.Invalidate()
	return err
}

// Bootstrap applies values from the environment once, on the first start.
func (s *Service) Bootstrap(ctx context.Context, values map[string]any) (bool, error) {
	all, err := s.store.AllSettings(ctx)
	if err != nil {
		return false, err
	}
	if _, done := all[EnvBootstrapped]; done {
		return false, nil
	}
	changes := map[string]json.RawMessage{}
	for k, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			return false, err
		}
		changes[k] = b
	}
	if err := s.Validate(changes); err != nil {
		return false, err
	}
	err = s.store.InTx(ctx, func(tx *store.Store) error {
		for k, v := range changes {
			if err := tx.SetSetting(ctx, k, v, nil); err != nil {
				return err
			}
		}
		_, err := tx.SetSettingIfAbsent(ctx, EnvBootstrapped, json.RawMessage(`true`))
		return err
	})
	s.Invalidate()
	return err == nil, err
}
