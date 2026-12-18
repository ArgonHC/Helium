package backups

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/keys"
)

// Remote targets.
const (
	TargetNone   = "none"
	TargetS3     = "s3"
	TargetWebDAV = "webdav"
)

// Settings keys (internal, not editable through the settings API).
const (
	scheduleKey = "backups.schedule"
	stateKey    = "backups.schedule_state"
)

// Schedule configures automatic backups and their off-site copies.
type Schedule struct {
	Enabled bool `json:"enabled"`
	// IntervalHours between two backups (1-168); runs are aligned to Hour
	// (0-23, server time zone), for example every 6 hours from 03:00.
	IntervalHours int `json:"interval_hours"`
	Hour          int `json:"hour"`
	// Keep is the number of scheduled backups kept on the server (1-100).
	Keep   int    `json:"keep"`
	Target string `json:"target"`
	// RemoteKeep is the number of copies kept remotely (0 keeps all).
	RemoteKeep int          `json:"remote_keep"`
	S3         S3Config     `json:"s3"`
	WebDAV     WebDAVConfig `json:"webdav"`
	// UpdatedAt is when the schedule was saved; the first run follows it.
	UpdatedAt time.Time `json:"updated_at"`
}

// S3Config holds the S3 target; the secret key is stored encrypted.
type S3Config struct {
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"-"`
	PathStyle bool   `json:"path_style"`
}

// WebDAVConfig holds the WebDAV target; the password is stored encrypted.
type WebDAVConfig struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"-"`
}

// DefaultSchedule is used until a schedule is saved.
var DefaultSchedule = Schedule{IntervalHours: 24, Hour: 3, Keep: 7, Target: TargetNone, RemoteKeep: 30, S3: S3Config{Region: "us-east-1"}}

// State is the outcome of the last scheduled run.
type State struct {
	LastRunAt       *time.Time `json:"last_run_at"`
	LastBackup      string     `json:"last_backup,omitempty"`
	LastSuccessAt   *time.Time `json:"last_success_at"`
	LastError       string     `json:"last_error,omitempty"`
	LastUploadAt    *time.Time `json:"last_upload_at"`
	LastUploadError string     `json:"last_upload_error,omitempty"`
}

// ScheduleError is an invalid schedule field.
type ScheduleError struct {
	Field   string
	Message string
}

func (e *ScheduleError) Error() string { return e.Field + ": " + e.Message }

var bucketRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func httpURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

// Normalize checks the schedule and cleans up its fields.
func (sc *Schedule) Normalize() error {
	switch {
	case sc.IntervalHours < 1 || sc.IntervalHours > 168:
		return &ScheduleError{"interval_hours", "Use 1 to 168 hours."}
	case sc.Hour < 0 || sc.Hour > 23:
		return &ScheduleError{"hour", "Use an hour from 0 to 23."}
	case sc.Keep < 1 || sc.Keep > 100:
		return &ScheduleError{"keep", "Keep 1 to 100 backups."}
	case sc.RemoteKeep < 0 || sc.RemoteKeep > 1000:
		return &ScheduleError{"remote_keep", "Keep 0 (all) to 1000 copies."}
	}
	switch sc.Target {
	case TargetNone:
	case TargetS3:
		s := &sc.S3
		s.Endpoint = strings.TrimRight(strings.TrimSpace(s.Endpoint), "/")
		s.Region = strings.TrimSpace(s.Region)
		s.Bucket = strings.TrimSpace(s.Bucket)
		s.AccessKey = strings.TrimSpace(s.AccessKey)
		s.Prefix = strings.Trim(strings.TrimSpace(s.Prefix), "/")
		if s.Prefix != "" {
			s.Prefix += "/"
		}
		if s.Region == "" {
			s.Region = "us-east-1"
		}
		switch {
		case s.Endpoint == "":
			return &ScheduleError{"s3.endpoint", "Enter the endpoint URL."}
		case !validURL(s.Endpoint):
			return &ScheduleError{"s3.endpoint", "Use an http:// or https:// URL without query."}
		case !bucketRE.MatchString(s.Bucket):
			return &ScheduleError{"s3.bucket", "Use a valid bucket name (3 to 63 lowercase letters, digits, dots or hyphens)."}
		case s.AccessKey == "":
			return &ScheduleError{"s3.access_key", "Enter the access key."}
		case s.SecretKey == "":
			return &ScheduleError{"s3.secret_key", "Enter the secret key."}
		case len(s.Prefix) > 200:
			return &ScheduleError{"s3.prefix", "The prefix is too long."}
		}
	case TargetWebDAV:
		d := &sc.WebDAV
		d.URL = strings.TrimSpace(d.URL)
		if !strings.HasSuffix(d.URL, "/") {
			d.URL += "/"
		}
		if !validURL(d.URL) {
			return &ScheduleError{"webdav.url", "Use an http:// or https:// folder URL without query."}
		}
	default:
		return &ScheduleError{"target", "Use none, s3 or webdav."}
	}
	return nil
}

func validURL(raw string) bool {
	_, ok := httpURL(raw)
	return ok
}

// Remote builds the storage client for the configured target (nil for none).
func (sc Schedule) Remote(client *http.Client) (Remote, error) {
	switch sc.Target {
	case TargetS3:
		u, ok := httpURL(sc.S3.Endpoint)
		if !ok {
			return nil, errors.New("backups: invalid S3 endpoint")
		}
		return &S3{Endpoint: u, Region: sc.S3.Region, Bucket: sc.S3.Bucket, Prefix: sc.S3.Prefix, AccessKey: sc.S3.AccessKey,
			SecretKey: sc.S3.SecretKey, PathStyle: sc.S3.PathStyle, Client: client}, nil
	case TargetWebDAV:
		u, ok := httpURL(sc.WebDAV.URL)
		if !ok {
			return nil, errors.New("backups: invalid WebDAV URL")
		}
		return &WebDAV{URL: u, Username: sc.WebDAV.Username, Password: sc.WebDAV.Password, Client: client}, nil
	}
	return nil, nil
}

// TimeZone names the zone that runs are aligned to: the TZ variable (as
// set by docker-compose.yml) or the current abbreviation, such as "CET".
func (s *Scheduler) TimeZone() string {
	if s.loc == time.Local {
		if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" {
			return tz
		}
	}
	if name := s.loc.String(); name != "Local" {
		return name
	}
	name, _ := s.now().In(s.loc).Zone()
	return name
}

// NextRun returns the first scheduled time after the given time.
func (sc Schedule) NextRun(after time.Time, loc *time.Location) time.Time {
	interval := time.Duration(sc.IntervalHours) * time.Hour
	a := after.In(loc)
	anchor := time.Date(a.Year(), a.Month(), a.Day(), sc.Hour, 0, 0, 0, loc)
	if !anchor.After(after) {
		return anchor.Add((after.Sub(anchor)/interval + 1) * interval)
	}
	return anchor.Add(-((anchor.Sub(after) - 1) / interval) * interval)
}

// SettingsStore persists the schedule (settings.Service).
type SettingsStore interface {
	Raw(ctx context.Context, key string) (json.RawMessage, error)
	SetInternal(ctx context.Context, key string, value any) error
}

// Scheduler runs scheduled backups and uploads them.
type Scheduler struct {
	m        *Manager
	settings SettingsStore
	box      *keys.Box
	log      *slog.Logger
	client   *http.Client
	loc      *time.Location
	now      func() time.Time

	mu      sync.Mutex
	running bool
}

// NewScheduler creates a Scheduler; secrets are encrypted with a key
// derived from the root key.
func NewScheduler(m *Manager, st SettingsStore, rootKey []byte, log *slog.Logger) (*Scheduler, error) {
	box, err := keys.NewBox(keys.Derive(rootKey, keys.PurposeBackupSecrets))
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 5 * time.Minute,
		ForceAttemptHTTP2:     true,
	}}
	return &Scheduler{m: m, settings: st, box: box, log: log, client: client, loc: time.Local, now: time.Now}, nil
}

type storedSchedule struct {
	Schedule
	S3Secret       string `json:"s3_secret,omitempty"`
	WebDAVPassword string `json:"webdav_password,omitempty"`
}

func (s *Scheduler) seal(v, aad string) (string, error) {
	if v == "" {
		return "", nil
	}
	ct, err := s.box.Seal([]byte(v), []byte(aad))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (s *Scheduler) open(v, aad string) (string, error) {
	if v == "" {
		return "", nil
	}
	ct, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", keys.ErrDecrypt
	}
	pt, err := s.box.Open(ct, []byte(aad))
	return string(pt), err
}

// Load returns the schedule with decrypted secrets.
func (s *Scheduler) Load(ctx context.Context) (Schedule, error) {
	raw, err := s.settings.Raw(ctx, scheduleKey)
	if err != nil {
		return Schedule{}, err
	}
	if raw == nil {
		return DefaultSchedule, nil
	}
	var st storedSchedule
	if err := json.Unmarshal(raw, &st); err != nil {
		return Schedule{}, fmt.Errorf("backups: schedule: %w", err)
	}
	sc := st.Schedule
	if sc.S3.SecretKey, err = s.open(st.S3Secret, scheduleKey+".s3"); err != nil {
		return Schedule{}, fmt.Errorf("backups: S3 secret: %w", err)
	}
	if sc.WebDAV.Password, err = s.open(st.WebDAVPassword, scheduleKey+".webdav"); err != nil {
		return Schedule{}, fmt.Errorf("backups: WebDAV password: %w", err)
	}
	return sc, nil
}

// Save validates and stores the schedule.
func (s *Scheduler) Save(ctx context.Context, sc Schedule) (Schedule, error) {
	if err := sc.Normalize(); err != nil {
		return sc, err
	}
	sc.UpdatedAt = s.now().UTC().Truncate(time.Second)
	st := storedSchedule{Schedule: sc}
	var err error
	if st.S3Secret, err = s.seal(sc.S3.SecretKey, scheduleKey+".s3"); err != nil {
		return sc, err
	}
	if st.WebDAVPassword, err = s.seal(sc.WebDAV.Password, scheduleKey+".webdav"); err != nil {
		return sc, err
	}
	return sc, s.settings.SetInternal(ctx, scheduleKey, st)
}

// State returns the outcome of the last run.
func (s *Scheduler) State(ctx context.Context) State {
	var st State
	if raw, err := s.settings.Raw(ctx, stateKey); err == nil && raw != nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

// Running reports whether a scheduled run is in progress.
func (s *Scheduler) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Next returns the next run of an enabled schedule.
func (s *Scheduler) Next(sc Schedule, st State) *time.Time {
	if !sc.Enabled {
		return nil
	}
	after := sc.UpdatedAt
	if st.LastRunAt != nil && st.LastRunAt.After(after) {
		after = *st.LastRunAt
	}
	next := sc.NextRun(after, s.loc).UTC()
	return &next
}

// Tick starts a run when one is due (called every minute).
func (s *Scheduler) Tick(ctx context.Context) error {
	sc, err := s.Load(ctx)
	if err != nil {
		return err
	}
	next := s.Next(sc, s.State(ctx))
	if next == nil || s.now().Before(*next) {
		return nil
	}
	s.Start()
	return nil
}

// Start runs the schedule now in the background (false if a run is active).
func (s *Scheduler) Start() bool {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return false
	}
	s.running = true
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			s.running = false
			s.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		s.Run(ctx)
	}()
	return true
}

// Run creates a scheduled backup, prunes old ones and uploads the new one.
func (s *Scheduler) Run(ctx context.Context) State {
	st := s.State(ctx)
	sc, err := s.Load(ctx)
	if err != nil {
		st.LastError = err.Error()
		s.saveState(ctx, st)
		return st
	}
	now := s.now().UTC()
	st.LastRunAt = &now
	st.LastError, st.LastBackup = "", ""
	// Record the start first, so a crash does not retry in a loop.
	s.saveState(ctx, st)

	name, err := s.m.CreateScheduled(ctx)
	if err != nil {
		st.LastError = err.Error()
		s.saveState(ctx, st)
		return st
	}
	done := s.now().UTC()
	st.LastBackup, st.LastSuccessAt = name, &done
	if deleted, err := s.m.Prune(ScheduledKind, ScheduleSource, sc.Keep); err != nil {
		s.log.Warn("pruning scheduled backups failed", "error", err)
	} else if len(deleted) > 0 {
		s.log.Info("pruned scheduled backups", "deleted", deleted)
	}

	remote, err := sc.Remote(s.client)
	switch {
	case err != nil:
		st.LastUploadError = err.Error()
	case remote != nil:
		if err := s.m.Upload(ctx, remote, name); err != nil {
			st.LastUploadError = err.Error()
			s.log.Error("backup upload failed", "backup", name, "target", sc.Target, "error", err)
			break
		}
		uploaded := s.now().UTC()
		st.LastUploadAt, st.LastUploadError = &uploaded, ""
		s.log.Info("backup uploaded", "backup", name, "target", sc.Target)
		if deleted, err := PruneRemote(ctx, remote, ScheduledKind, sc.RemoteKeep); err != nil {
			s.log.Warn("pruning remote backups failed", "error", err)
		} else if len(deleted) > 0 {
			s.log.Info("pruned remote backups", "deleted", deleted)
		}
	}
	s.saveState(ctx, st)
	return st
}

func (s *Scheduler) saveState(ctx context.Context, st State) {
	// Save even if the run's context ran out.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.settings.SetInternal(ctx, stateKey, st); err != nil {
		s.log.Error("saving backup schedule state failed", "error", err)
	}
}

// Test checks the remote target of a schedule.
func (s *Scheduler) Test(ctx context.Context, sc Schedule) error {
	if err := sc.Normalize(); err != nil {
		return err
	}
	remote, err := sc.Remote(s.client)
	if err != nil {
		return err
	}
	if remote == nil {
		return &ScheduleError{"target", "Choose S3 or WebDAV first."}
	}
	return TestRemote(ctx, remote)
}
