// Package podcaster implements the Podcaster app: members with the record
// permission record the conversation in their voice channel on the server,
// and members with the recordings permission download the recordings.
//
// While a channel is recorded, the SFU hands every microphone packet of the
// channel to a recorder (sfu.AudioTap), which writes the Opus packets of
// each speaker unchanged into an Ogg Opus file of their own, aligned with
// silence frames. When the recording stops, the tracks are packed into a
// ZIP file and mixed into one MP3 file (opusdec and lame from the server
// image), and both are stored as Helium files.
//
// Everyone who can see the channel is told about a running recording
// (podcaster.recording), so that clients show it at the channel and play a
// tone in it. Channels with end-to-end encryption cannot be recorded: the
// server only sees encrypted audio there.
package podcaster

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ID is the app id.
const ID = "podcaster"

// App permissions.
const (
	// PermRecord lets members start and stop recordings of the voice
	// channel they are in.
	PermRecord = "record"
	// PermRecordings lets members list, download, rename and delete
	// recordings and stop any running recording.
	PermRecordings = "recordings"
)

// Limits.
const (
	MinDurationMinutes = 10
	MaxDurationMinutes = 720
	MaxRetentionDays   = 365
	MaxTitleRunes      = 100
	// MaxActive is the number of channels that can be recorded at once.
	MaxActive = 10

	defaultDurationMinutes = 240
	defaultRetentionDays   = 30
	// emptyGrace: a recording stops once its channel was empty this long.
	emptyGrace    = 30 * time.Second
	superviseTick = time.Second
)

// Stop reasons.
const (
	ReasonStopped        = "stopped"
	ReasonEmpty          = "empty"
	ReasonMaxDuration    = "max_duration"
	ReasonChannelDeleted = "channel_deleted"
	ReasonE2EE           = "e2ee"
	ReasonAppDisabled    = "app_disabled"
	ReasonError          = "error"
	ReasonRestart        = "restart"
)

// Settings of the app.
type Settings struct {
	// MaxDurationMinutes stops recordings after this time.
	MaxDurationMinutes int `json:"max_duration_minutes"`
	// RetentionDays deletes finished recordings after this many days
	// (0 = keep until deleted by hand).
	RetentionDays int `json:"retention_days"`
}

// Defaults are the settings of a fresh installation.
func Defaults() Settings {
	return Settings{MaxDurationMinutes: defaultDurationMinutes, RetentionDays: defaultRetentionDays}
}

// Validate checks settings.
func Validate(s Settings) (Settings, error) {
	if s.MaxDurationMinutes < MinDurationMinutes || s.MaxDurationMinutes > MaxDurationMinutes {
		return s, apperr.Invalid("settings.max_duration_minutes", "Choose a value between 10 and 720 minutes.")
	}
	if s.RetentionDays < 0 || s.RetentionDays > MaxRetentionDays {
		return s, apperr.Invalid("settings.retention_days", "Choose a value between 0 and 365 days.")
	}
	return s, nil
}

// Errors returned to clients.
var (
	ErrNotInVoice  = apperr.BadRequest("podcaster_not_in_voice", "Join the voice channel to record it.")
	ErrE2EE        = apperr.BadRequest("podcaster_e2ee", "Channels with end-to-end encryption cannot be recorded.")
	ErrRecording   = apperr.Conflict("podcaster_already_recording", "This channel is being recorded already.")
	ErrBusy        = apperr.Conflict("podcaster_busy", "Too many channels are being recorded on this server right now.")
	ErrNotRunning  = apperr.Conflict("podcaster_not_recording", "This recording has ended already.")
	ErrUnfinished  = apperr.Conflict("podcaster_processing", "The recording is still running or being processed.")
	ErrUnavailable = apperr.New(http.StatusServiceUnavailable, "podcaster_unavailable", "Recording is not available right now.")
)

// Voice is the part of the realtime hub the app needs.
type Voice interface {
	// VoiceChannelOf returns the voice channel of a user ("" if none).
	VoiceChannelOf(userID string) string
	// VoiceUserCount returns the number of users in a voice channel.
	VoiceUserCount(channelID string) int
	// PublishChannel sends an event to everyone who can see a channel.
	PublishChannel(channelID, typ string, data any)
	// PublishAll sends an event to every connected member.
	PublishAll(typ string, data any)
}

// Media is the part of the SFU the app needs.
type Media interface {
	SetAudioTap(roomID string, tap sfu.AudioTap)
}

// Service is the Podcaster app.
type Service struct {
	Store    *store.Store
	Apps     *apps.Manager
	Files    *files.Service
	Channels *channels.Service
	Audit    *audit.Logger
	Log      *slog.Logger
	// Limiter limits how often a member starts recordings (nil: no limit).
	Limiter *ratelimit.Limiter
	// Voice and Media are set once the realtime hub and the SFU exist.
	Voice Voice
	Media Media

	dir string // <data dir>/recordings: tracks of unfinished recordings
	now func() time.Time

	ctx    context.Context // ends with Shutdown
	cancel context.CancelFunc
	wg     sync.WaitGroup
	proc   chan struct{} // one recording is processed at a time

	mu        sync.Mutex
	active    map[string]*session // recording id -> session
	byChannel map[string]*session
}

// session is a running recording.
type session struct {
	rec        store.Recording
	recorder   *recorder
	stop       chan struct{}
	stopped    bool
	emptySince time.Time
}

var _ apps.App = (*Service)(nil)

// New creates the app. Unfinished recordings are kept in dataDir/recordings.
func New(st *store.Store, mgr *apps.Manager, f *files.Service, ch *channels.Service, a *audit.Logger, dataDir string, log *slog.Logger) (*Service, error) {
	dir := filepath.Join(dataDir, "recordings")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("podcaster: create %s: %w", dir, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		Store: st, Apps: mgr, Files: f, Channels: ch, Audit: a, Log: log, dir: dir, now: time.Now,
		ctx: ctx, cancel: cancel, proc: make(chan struct{}, 1),
		active: map[string]*session{}, byChannel: map[string]*session{},
	}, nil
}

// Definition implements apps.App.
func (s *Service) Definition() apps.Definition {
	return apps.Definition{ID: ID, Version: "1.0.0", Permissions: []apps.Permission{
		{Key: PermRecord, Seed: rbac.MuteMembers},
		{Key: PermRecordings, Seed: rbac.MuteMembers},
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

// Purge implements apps.App. Running recordings notice the uninstall
// within a second and discard their tracks.
func (s *Service) Purge(ctx context.Context, tx *store.Store) error {
	return tx.PurgeRecordings(ctx)
}

// Changed implements apps.App: running recordings stop within a second
// when the app was disabled or removed (see supervise).
func (s *Service) Changed(context.Context) {}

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

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

// NormalizeTitle trims a title and collapses white space; an empty title
// is nil.
func NormalizeTitle(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	if !utf8.ValidString(*raw) {
		return nil, apperr.Invalid("title", "The title is invalid.")
	}
	for _, r := range *raw {
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) && r != '\u200d' {
			return nil, apperr.Invalid("title", "The title contains invalid characters.")
		}
	}
	t := strings.Join(strings.Fields(*raw), " ")
	if t == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(t) > MaxTitleRunes {
		return nil, apperr.Invalid("title", "The title can have at most 100 characters.")
	}
	return &t, nil
}

// ---------------------------------------------------------------------------
// Views
// ---------------------------------------------------------------------------

// ActiveView is a running recording, as everyone who can see the channel
// sees it.
type ActiveView struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Title     *string   `json:"title"`
	StartedBy *string   `json:"started_by"`
	StartedAt time.Time `json:"started_at"`
	// EndsAt is when the recording stops at the latest.
	EndsAt time.Time `json:"ends_at"`
}

// RecordingEvent is the payload of podcaster.recording.
type RecordingEvent struct {
	ChannelID string      `json:"channel_id"`
	Recording *ActiveView `json:"recording"`
	// Reason and StoppedBy are set when a recording ended.
	Reason    string  `json:"reason,omitempty"`
	StoppedBy *string `json:"stopped_by,omitempty"`
}

// FileView is a downloadable file of a recording.
type FileView struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// TrackView is one speaker of a recording.
type TrackView struct {
	Position   int     `json:"position"`
	UserID     *string `json:"user_id"`
	Name       string  `json:"name"`
	DurationMS int64   `json:"duration_ms"`
	Size       int64   `json:"size"`
}

// RecordingView is a recording in the recordings list.
type RecordingView struct {
	ID            string      `json:"id"`
	ChannelID     *string     `json:"channel_id"`
	ChannelName   string      `json:"channel_name"`
	Title         *string     `json:"title"`
	Status        string      `json:"status"`
	StartedBy     *string     `json:"started_by"`
	StoppedBy     *string     `json:"stopped_by"`
	StopReason    *string     `json:"stop_reason"`
	StartedAt     time.Time   `json:"started_at"`
	EndedAt       *time.Time  `json:"ended_at"`
	DurationMS    int64       `json:"duration_ms"`
	AudioChannels int         `json:"audio_channels"`
	Tracks        []TrackView `json:"tracks"`
	Archive       *FileView   `json:"archive"`
	Mix           *FileView   `json:"mix"`
	MixError      *string     `json:"mix_error"`
}

func (s *Service) activeView(rec store.Recording, set Settings) ActiveView {
	return ActiveView{
		ID: rec.ID, ChannelID: deref(rec.ChannelID), Title: rec.Title, StartedBy: rec.StartedBy, StartedAt: rec.StartedAt,
		EndsAt: rec.StartedAt.Add(time.Duration(set.MaxDurationMinutes) * time.Minute),
	}
}

func (s *Service) view(rec store.Recording) RecordingView {
	v := RecordingView{
		ID: rec.ID, ChannelID: rec.ChannelID, ChannelName: rec.ChannelName, Title: rec.Title, Status: rec.Status,
		StartedBy: rec.StartedBy, StoppedBy: rec.StoppedBy, StopReason: rec.StopReason, StartedAt: rec.StartedAt,
		EndedAt: rec.EndedAt, DurationMS: rec.DurationMS, AudioChannels: rec.AudioChannels, MixError: rec.MixError,
		Tracks: make([]TrackView, 0, len(rec.Tracks)),
	}
	if rec.Status == store.RecordingActive {
		v.DurationMS = max(0, s.now().Sub(rec.StartedAt).Milliseconds())
	}
	for _, t := range rec.Tracks {
		v.Tracks = append(v.Tracks, TrackView{Position: t.Position, UserID: t.UserID, Name: t.UserName, DurationMS: t.DurationMS, Size: t.SizeBytes})
	}
	if rec.ArchiveFileID != nil && rec.ArchiveBytes != nil {
		v.Archive = &FileView{URL: s.Files.URL(*rec.ArchiveFileID), Size: *rec.ArchiveBytes}
	}
	if rec.MixFileID != nil && rec.MixBytes != nil {
		v.Mix = &FileView{URL: s.Files.URL(*rec.MixFileID), Size: *rec.MixBytes}
	}
	return v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ---------------------------------------------------------------------------
// Member API
// ---------------------------------------------------------------------------

// Active returns the running recordings of the channels a member can see.
func (s *Service) Active(actor channels.Subject) ([]ActiveView, error) {
	set, err := s.settings()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ActiveView{}
	for _, sess := range s.active {
		if s.Channels.CanView(actor, deref(sess.rec.ChannelID)) {
			out = append(out, s.activeView(sess.rec, set))
		}
	}
	return out, nil
}

// Start records the voice channel the member is in.
func (s *Service) Start(ctx context.Context, actor channels.Subject, channelID string, title *string) (ActiveView, error) {
	set, err := s.allowed(actor, PermRecord)
	if err != nil {
		return ActiveView{}, err
	}
	if s.Voice == nil || s.Media == nil {
		return ActiveView{}, ErrUnavailable
	}
	title, err = NormalizeTitle(title)
	if err != nil {
		return ActiveView{}, err
	}
	ch, ok := s.Channels.Get(channelID)
	if !ok || !s.Channels.CanView(actor, channelID) {
		return ActiveView{}, apperr.ErrNotFound
	}
	if ch.Kind != store.ChannelVoice || s.Voice.VoiceChannelOf(actor.UserID) != ch.ID {
		return ActiveView{}, ErrNotInVoice
	}
	if ch.E2EEEnabled {
		return ActiveView{}, ErrE2EE
	}
	audioChannels := 1
	if ch.AudioStereo || ch.AudioMusicMode {
		audioChannels = 2
	}
	if s.Limiter != nil {
		// Only starts that would succeed count: each one plays a tone to
		// the whole channel.
		s.mu.Lock()
		running := s.byChannel[ch.ID] != nil
		s.mu.Unlock()
		if !running {
			if ok, retry, err := s.Limiter.Allow(ctx, "recording:"+actor.UserID, ratelimit.RecordingStart); err == nil && !ok {
				return ActiveView{}, apperr.RateLimited(retry)
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byChannel[ch.ID] != nil {
		return ActiveView{}, ErrRecording
	}
	if len(s.active) >= MaxActive {
		return ActiveView{}, ErrBusy
	}
	starter := actor.UserID
	rec, err := s.Store.CreateRecording(ctx, store.Recording{
		ChannelID: &ch.ID, ChannelName: ch.Name, Title: title, StartedBy: &starter,
		StartedAt: s.now().UTC().Truncate(time.Millisecond), AudioChannels: audioChannels,
	})
	if errors.Is(err, store.ErrConflict) {
		return ActiveView{}, ErrRecording
	}
	if err != nil {
		return ActiveView{}, err
	}
	r, err := newRecorder(filepath.Join(s.dir, rec.ID), rec.StartedAt, audioChannels, deref(title), s.Log)
	if err != nil {
		_ = s.Store.FailRecording(context.WithoutCancel(ctx), rec.ID)
		return ActiveView{}, err
	}
	sess := &session{rec: *rec, recorder: r, stop: make(chan struct{})}
	s.active[rec.ID] = sess
	s.byChannel[ch.ID] = sess
	s.Media.SetAudioTap(ch.ID, r)
	s.wg.Add(1)
	go s.supervise(sess)

	view := s.activeView(*rec, set)
	s.Voice.PublishChannel(ch.ID, "podcaster.recording", RecordingEvent{ChannelID: ch.ID, Recording: &view})
	s.Voice.PublishAll("podcaster.recordings", struct{}{})
	s.Audit.Log(ctx, audit.Event{Action: "app.podcaster.recording_started", Outcome: audit.Success, TargetType: "recording", TargetID: rec.ID,
		Metadata: map[string]any{"channel_id": ch.ID, "channel": ch.Name}})
	return view, nil
}

// Stop ends a recording. Members with the record permission stop
// recordings of their own voice channel and those they started; members
// with the recordings permission stop any.
func (s *Service) Stop(ctx context.Context, actor channels.Subject, id string) error {
	if _, err := s.settings(); err != nil {
		return err
	}
	s.mu.Lock()
	sess := s.active[id]
	s.mu.Unlock()
	if sess == nil {
		if !validID(id) {
			return apperr.ErrNotFound
		}
		if _, err := s.Store.GetRecording(ctx, id); err != nil {
			return err
		}
		return ErrNotRunning
	}
	channelID := deref(sess.rec.ChannelID)
	if !s.Channels.CanView(actor, channelID) && !s.Apps.Allowed(ID, PermRecordings, actor) {
		return apperr.ErrNotFound
	}
	own := deref(sess.rec.StartedBy) == actor.UserID || s.Voice.VoiceChannelOf(actor.UserID) == channelID
	if !(s.Apps.Allowed(ID, PermRecord, actor) && own) && !s.Apps.Allowed(ID, PermRecordings, actor) {
		return apperr.ErrForbidden
	}
	by := actor.UserID
	s.finish(ctx, sess, &by, ReasonStopped)
	return nil
}

// List returns recordings, newest first.
func (s *Service) List(ctx context.Context, actor channels.Subject, before string, limit int) ([]RecordingView, error) {
	if _, err := s.allowed(actor, PermRecordings); err != nil {
		return nil, err
	}
	if before != "" && !validID(before) {
		return nil, apperr.Invalid("before", "Invalid cursor.")
	}
	recs, err := s.Store.ListRecordings(ctx, before, limit)
	if err != nil {
		return nil, err
	}
	out := make([]RecordingView, 0, len(recs))
	for _, r := range recs {
		out = append(out, s.view(r))
	}
	return out, nil
}

// Rename changes the title of a recording.
func (s *Service) Rename(ctx context.Context, actor channels.Subject, id string, title *string) (RecordingView, error) {
	if _, err := s.allowed(actor, PermRecordings); err != nil {
		return RecordingView{}, err
	}
	if !validID(id) {
		return RecordingView{}, apperr.ErrNotFound
	}
	title, err := NormalizeTitle(title)
	if err != nil {
		return RecordingView{}, err
	}
	if err := s.Store.RenameRecording(ctx, id, title); err != nil {
		return RecordingView{}, err
	}
	rec, err := s.Store.GetRecording(ctx, id)
	if err != nil {
		return RecordingView{}, err
	}
	s.mu.Lock()
	sess := s.active[id]
	var active *ActiveView
	if sess != nil {
		sess.rec.Title = title
		if set, err := s.settings(); err == nil {
			v := s.activeView(sess.rec, set)
			active = &v
		}
	}
	s.mu.Unlock()
	if active != nil {
		s.Voice.PublishChannel(active.ChannelID, "podcaster.recording", RecordingEvent{ChannelID: active.ChannelID, Recording: active})
	}
	s.Voice.PublishAll("podcaster.recordings", struct{}{})
	return s.view(*rec), nil
}

// Delete removes a finished recording and its files.
func (s *Service) Delete(ctx context.Context, actor channels.Subject, id string) (store.Recording, error) {
	if _, err := s.allowed(actor, PermRecordings); err != nil {
		return store.Recording{}, err
	}
	if !validID(id) {
		return store.Recording{}, apperr.ErrNotFound
	}
	rec, err := s.Store.GetRecording(ctx, id)
	if err != nil {
		return store.Recording{}, err
	}
	if rec.Status == store.RecordingActive || rec.Status == store.RecordingProcessing {
		return store.Recording{}, ErrUnfinished
	}
	if err := s.Store.DeleteRecording(ctx, id); errors.Is(err, store.ErrNotFound) {
		return store.Recording{}, ErrUnfinished
	} else if err != nil {
		return store.Recording{}, err
	}
	s.Voice.PublishAll("podcaster.recordings", struct{}{})
	return *rec, nil
}

// ---------------------------------------------------------------------------
// Running recordings
// ---------------------------------------------------------------------------

// supervise stops a recording when its channel is empty, deleted or gets
// end-to-end encryption, when the maximum duration is reached, when the
// app is disabled or when writing fails.
func (s *Service) supervise(sess *session) {
	defer s.wg.Done()
	t := time.NewTicker(superviseTick)
	defer t.Stop()
	channelID := deref(sess.rec.ChannelID)
	for {
		select {
		case <-sess.stop:
			return
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		now := s.now()
		reason := ""
		set, err := s.settings()
		ch, ok := s.Channels.Get(channelID)
		switch {
		case err != nil:
			reason = ReasonAppDisabled
		case !ok:
			reason = ReasonChannelDeleted
		case ch.E2EEEnabled:
			reason = ReasonE2EE
		case !now.Before(sess.rec.StartedAt.Add(time.Duration(set.MaxDurationMinutes) * time.Minute)):
			reason = ReasonMaxDuration
		case sess.recorder.failed():
			reason = ReasonError
		case s.Voice.VoiceUserCount(channelID) == 0:
			if sess.emptySince.IsZero() {
				sess.emptySince = now
			} else if now.Sub(sess.emptySince) >= emptyGrace {
				reason = ReasonEmpty
			}
		default:
			sess.emptySince = time.Time{}
		}
		if reason != "" {
			s.finish(s.ctx, sess, nil, reason)
			return
		}
	}
}

// finish ends a running recording and starts processing it.
func (s *Service) finish(ctx context.Context, sess *session, by *string, reason string) {
	s.mu.Lock()
	if sess.stopped {
		s.mu.Unlock()
		return
	}
	sess.stopped = true
	delete(s.active, sess.rec.ID)
	channelID := deref(sess.rec.ChannelID)
	if s.byChannel[channelID] == sess {
		delete(s.byChannel, channelID)
	}
	s.mu.Unlock()
	close(sess.stop)
	s.Media.SetAudioTap(channelID, nil)
	if _, err := sess.recorder.Close(); err != nil {
		s.Log.Error("recording: closing tracks failed", "recording", sess.rec.ID, "error", err)
	}

	ended := s.now().UTC().Truncate(time.Millisecond)
	duration := max(0, ended.Sub(sess.rec.StartedAt).Milliseconds())
	dctx := context.WithoutCancel(ctx)
	s.Voice.PublishChannel(channelID, "podcaster.recording", RecordingEvent{ChannelID: channelID, Reason: reason, StoppedBy: by})
	err := s.Store.StopRecording(dctx, sess.rec.ID, by, reason, ended, duration)
	if errors.Is(err, store.ErrNotFound) {
		// The app was removed together with its recordings.
		_ = os.RemoveAll(filepath.Join(s.dir, sess.rec.ID))
		return
	}
	if err != nil {
		s.Log.Error("recording: stop failed", "recording", sess.rec.ID, "error", err)
	}
	meta := map[string]any{"reason": reason, "duration_ms": duration}
	if by == nil {
		dctx = context.Background()
	}
	s.Audit.Log(dctx, audit.Event{Action: "app.podcaster.recording_stopped", Outcome: audit.Success, TargetType: "recording", TargetID: sess.rec.ID, Metadata: meta})
	s.Voice.PublishAll("podcaster.recordings", struct{}{})
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.process(sess.rec.ID)
	}()
}

// Recover finishes the recordings a previous run left behind: running
// recordings end with the reason "restart" and are processed with what
// reached the disk. Call it once at startup.
func (s *Service) Recover(ctx context.Context) error {
	recs, err := s.Store.UnfinishedRecordings(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, rec := range recs {
		known[rec.ID] = true
		dir := filepath.Join(s.dir, rec.ID)
		if rec.Status == store.RecordingActive {
			var samples int64
			for _, id := range recoverSpeakers(dir) {
				if n, err := trackDuration(trackPath(dir, id)); err == nil {
					samples = max(samples, n)
				}
			}
			ms := samples * 1000 / sampleRate
			ended := rec.StartedAt.Add(time.Duration(ms) * time.Millisecond)
			if err := s.Store.StopRecording(ctx, rec.ID, nil, ReasonRestart, ended, ms); err != nil {
				return err
			}
		}
		s.Log.Info("recording: processing recording left by the previous run", "recording", rec.ID)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.process(rec.ID)
		}()
	}
	// Directories without an unfinished recording are leftovers.
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !known[e.Name()] {
			_ = os.RemoveAll(filepath.Join(s.dir, e.Name()))
		}
	}
	return nil
}

// Shutdown ends the running recordings without processing them (the next
// start does, see Recover) and waits for processing to stop.
func (s *Service) Shutdown() {
	s.mu.Lock()
	sessions := make([]*session, 0, len(s.active))
	for _, sess := range s.active {
		sess.stopped = true
		sessions = append(sessions, sess)
	}
	s.active, s.byChannel = map[string]*session{}, map[string]*session{}
	s.mu.Unlock()
	s.cancel()
	for _, sess := range sessions {
		close(sess.stop)
		if s.Media != nil {
			s.Media.SetAudioTap(deref(sess.rec.ChannelID), nil)
		}
		if _, err := sess.recorder.Close(); err != nil {
			s.Log.Error("recording: closing tracks failed", "recording", sess.rec.ID, "error", err)
		}
	}
	s.wg.Wait()
}

// ---------------------------------------------------------------------------
// Processing
// ---------------------------------------------------------------------------

// process packs the tracks of a stopped recording into a ZIP file, mixes
// them into an MP3 file and stores both. If the server stops meanwhile,
// the recording stays in processing and Recover starts over.
func (s *Service) process(id string) {
	select {
	case s.proc <- struct{}{}:
	case <-s.ctx.Done():
		return
	}
	defer func() { <-s.proc }()
	ctx := s.ctx
	rec, err := s.Store.GetRecording(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			s.Log.Error("recording: load failed", "recording", id, "error", err)
		}
		return
	}
	if rec.Status != store.RecordingProcessing {
		return
	}
	dir := filepath.Join(s.dir, id)
	err = s.save(ctx, rec, dir)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		s.Log.Error("recording: processing failed", "recording", id, "error", err)
		if err := s.Store.FailRecording(context.WithoutCancel(ctx), id); err != nil {
			s.Log.Error("recording: marking failed", "recording", id, "error", err)
		}
	}
	_ = os.RemoveAll(dir)
	s.Voice.PublishAll("podcaster.recordings", struct{}{})
}

func (s *Service) save(ctx context.Context, rec *store.Recording, dir string) error {
	speakers := recoverSpeakers(dir)
	if len(speakers) == 0 {
		// Nobody spoke (or the tracks are gone).
		if _, err := os.Stat(dir); err != nil && rec.StopReason != nil && *rec.StopReason == ReasonRestart {
			return fmt.Errorf("tracks missing: %w", err)
		}
		return s.Store.FinishRecording(ctx, rec.ID, nil, nil, nil, rec.DurationMS, nil)
	}

	base := fileBase(rec)
	tracks := make([]store.RecordingTrack, 0, len(speakers))
	paths := make([]string, 0, len(speakers))
	var longest int64
	for i, uid := range speakers {
		path := trackPath(dir, uid)
		samples, err := trackDuration(path)
		if err != nil {
			return err
		}
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		longest = max(longest, samples)
		name := "Unknown"
		u, err := s.Store.GetUser(ctx, uid)
		if err == nil {
			name = u.Name()
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		userID := uid
		tracks = append(tracks, store.RecordingTrack{Position: i + 1, UserID: &userID, UserName: name, DurationMS: samples * 1000 / sampleRate, SizeBytes: st.Size()})
		paths = append(paths, path)
	}

	var uploaded []string
	keep := false
	defer func() {
		if !keep {
			for _, id := range uploaded {
				_ = s.Store.MarkFileDeleted(context.WithoutCancel(ctx), id)
			}
		}
	}()

	zipPath := filepath.Join(dir, "tracks.zip")
	if err := writeZip(zipPath, rec.StartedAt, tracks, paths); err != nil {
		return fmt.Errorf("zip: %w", err)
	}
	archive, err := s.upload(ctx, zipPath, base+".zip")
	if err != nil {
		return fmt.Errorf("store zip: %w", err)
	}
	uploaded = append(uploaded, archive.ID)

	var mixID, mixErr *string
	mixPath := filepath.Join(dir, "mix.mp3")
	switch err := mix(ctx, paths, rec.AudioChannels, mixPath); {
	case errors.Is(err, ErrMixUnavailable):
		v := "unavailable"
		mixErr = &v
		s.Log.Warn("recording: opusdec or lame missing, no mixed file", "recording", rec.ID)
	case err != nil:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		v := "failed"
		mixErr = &v
		s.Log.Error("recording: mixing failed", "recording", rec.ID, "error", err)
	default:
		f, err := s.upload(ctx, mixPath, base+".mp3")
		if err != nil {
			return fmt.Errorf("store mix: %w", err)
		}
		uploaded = append(uploaded, f.ID)
		mixID = &f.ID
	}

	duration := max(rec.DurationMS, longest*1000/sampleRate)
	err = s.Store.FinishRecording(ctx, rec.ID, &archive.ID, mixID, mixErr, duration, tracks)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted meanwhile; the deferred cleanup drops the files
	}
	if err != nil {
		return err
	}
	keep = true
	return nil
}

func (s *Service) upload(ctx context.Context, path, name string) (*store.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return s.Files.Upload(ctx, files.UploadInput{Purpose: files.PurposeRecording, Name: name, Body: f, Generated: true, SkipQuota: true})
}

// fileBase is the download name of a recording without extension, such as
// "Episode 12 2026-12-19 2030".
func fileBase(rec *store.Recording) string {
	name := rec.ChannelName
	if rec.Title != nil {
		name = *rec.Title
	}
	return safeName(name + " " + rec.StartedAt.In(time.Local).Format("2006-01-02 1504"))
}

// safeName removes characters that are not allowed in file names on
// common systems.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, r), unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(strings.TrimSpace(s), ".")
	if s == "" {
		return "Recording"
	}
	return s
}

// writeZip packs the tracks (stored, Opus does not compress further) as
// "01 Name.opus", "02 Name.opus", ...
func writeZip(path string, modified time.Time, tracks []store.RecordingTrack, paths []string) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	used := map[string]bool{}
	for i, t := range tracks {
		name := fmt.Sprintf("%02d %s.opus", t.Position, safeName(t.UserName))
		if used[strings.ToLower(name)] {
			name = fmt.Sprintf("%02d %s (%d).opus", t.Position, safeName(t.UserName), i+1)
		}
		used[strings.ToLower(name)] = true
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: modified})
		if err != nil {
			out.Close()
			return err
		}
		in, err := os.Open(paths[i])
		if err != nil {
			out.Close()
			return err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if err != nil {
			out.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// PurgeExpired deletes recordings past the retention period (worker).
func (s *Service) PurgeExpired(ctx context.Context) error {
	set, err := s.settings()
	if err != nil {
		return nil // not installed or disabled: nothing is deleted
	}
	n, err := s.Store.PurgeExpiredRecordings(ctx, set.RetentionDays)
	if err != nil {
		return err
	}
	if n > 0 {
		s.Log.Info("deleted recordings past retention", "count", n)
		if s.Voice != nil {
			s.Voice.PublishAll("podcaster.recordings", struct{}{})
		}
	}
	return nil
}
