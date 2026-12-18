// Package backups lists, creates, downloads and deletes the backups in the
// shared backup directory for the admin panel, creates scheduled backups and
// copies them to S3-compatible storage or WebDAV.
//
// The layout matches scripts/backup.sh: one directory per backup named
// "<kind>-<YYYYmmdd-HHMMSS>" with database.dump (pg_dump custom format),
// manifest.json, SHA256SUMS and, for script backups, the root-only env file,
// config/ and an optional uploads.tar.gz. Backups made here contain the
// database only; restoring stays a CLI task (scripts/restore.sh).
package backups

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/keys"
)

// Kinds of backups made by the server: from the admin panel (same as
// scripts/backup.sh without options, so pruning with --keep treats them
// alike) and by the schedule (same as backup.sh --kind scheduled). The
// manifest's source tells them apart from script backups; the schedule and
// the script each prune only their own scheduled backups.
const (
	panelKind     = "manual"
	ScheduledKind = "scheduled"

	PanelSource    = "admin-panel"
	ScheduleSource = "schedule"
)

// DumpFile is the database archive inside a backup directory.
const DumpFile = "database.dump"

const (
	manifestFile = "manifest.json"
	sumsFile     = "SHA256SUMS"
	createLimit  = time.Hour
	urlLifetime  = 5 * time.Minute
)

var nameRE = regexp.MustCompile(`^(manual|scheduled|pre-update)-([0-9]{8}-[0-9]{6})$`)

// Errors returned by the manager.
var (
	ErrInvalidName = errors.New("backups: invalid backup name")
	ErrNotFound    = errors.New("backups: backup not found")
	ErrRunning     = errors.New("backups: a backup is already running")
	ErrUnavailable = errors.New("backups: pg_dump is not available")
)

// Manifest is manifest.json (format 1).
type Manifest struct {
	Format          int       `json:"format"`
	Kind            string    `json:"kind"`
	CreatedAt       time.Time `json:"created_at"`
	Version         string    `json:"version"`
	Commit          string    `json:"commit"`
	Database        string    `json:"database"`
	IncludesUploads bool      `json:"includes_uploads"`
	// Source is "admin-panel" or "schedule" for backups made by the
	// server; scripts leave it empty.
	Source string `json:"source,omitempty"`
}

// Info describes one backup.
type Info struct {
	Name            string    `json:"name"`
	Kind            string    `json:"kind"`
	CreatedAt       time.Time `json:"created_at"`
	Version         string    `json:"version,omitempty"`
	Commit          string    `json:"commit,omitempty"`
	Source          string    `json:"source"`
	IncludesUploads bool      `json:"includes_uploads"`
	IncludesConfig  bool      `json:"includes_config"`
	DatabaseBytes   int64     `json:"database_bytes"`
	TotalBytes      int64     `json:"total_bytes"`
	// Complete is false while a backup is written or when it is damaged
	// (no dump or no manifest).
	Complete bool `json:"complete"`
}

// Job is the state of the most recent backup started by the panel.
type Job struct {
	Name       string     `json:"name"`
	Running    bool       `json:"running"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// Options configures a Manager.
type Options struct {
	Dir         string
	DatabaseURL string
	RootKey     []byte
	Version     string
	Commit      string
	Log         *slog.Logger
	// PgDump and PgRestore override the binaries (default: from PATH).
	PgDump    string
	PgRestore string
}

// Manager implements the backup operations.
type Manager struct {
	dir       string
	dbURL     string
	signKey   []byte
	version   string
	commit    string
	log       *slog.Logger
	pgDump    string
	pgRestore string
	now       func() time.Time

	mu  sync.Mutex
	job *Job
}

// New creates a Manager. Missing binaries make Create fail with
// ErrUnavailable; listing and deleting still work.
func New(opt Options) *Manager {
	m := &Manager{
		dir:     opt.Dir,
		dbURL:   opt.DatabaseURL,
		signKey: keys.Derive(opt.RootKey, keys.PurposeTokenHMAC),
		version: opt.Version,
		commit:  opt.Commit,
		log:     opt.Log,
		now:     time.Now,
	}
	if m.log == nil {
		m.log = slog.New(slog.DiscardHandler)
	}
	m.pgDump = lookPath(opt.PgDump, "pg_dump")
	m.pgRestore = lookPath(opt.PgRestore, "pg_restore")
	return m
}

func lookPath(explicit, name string) string {
	if explicit != "" {
		return explicit
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// Available reports whether new backups can be created.
func (m *Manager) Available() bool { return m.pgDump != "" && m.pgRestore != "" }

// Dir returns the backup directory.
func (m *Manager) Dir() string { return m.dir }

// ValidName reports whether name is a backup directory name.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// List returns all backups, newest first.
func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backups: read %s: %w", m.dir, err)
	}
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		out = append(out, m.inspect(e.Name()))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

func (m *Manager) inspect(name string) Info {
	match := nameRE.FindStringSubmatch(name)
	info := Info{Name: name, Kind: match[1], Source: "script"}
	if t, err := time.Parse("20060102-150405", match[2]); err == nil {
		info.CreatedAt = t.UTC()
	}
	dir := filepath.Join(m.dir, name)
	var manifestOK, dumpOK bool
	if raw, err := os.ReadFile(filepath.Join(dir, manifestFile)); err == nil {
		var man Manifest
		if json.Unmarshal(raw, &man) == nil {
			manifestOK = true
			if !man.CreatedAt.IsZero() {
				info.CreatedAt = man.CreatedAt.UTC()
			}
			info.Version, info.Commit = man.Version, man.Commit
			info.IncludesUploads = man.IncludesUploads
			if man.Source != "" {
				info.Source = man.Source
			}
		}
	}
	if st, err := os.Stat(filepath.Join(dir, DumpFile)); err == nil && st.Mode().IsRegular() {
		dumpOK = true
		info.DatabaseBytes = st.Size()
	}
	if st, err := os.Stat(filepath.Join(dir, "config")); err == nil && st.IsDir() {
		info.IncludesConfig = true
	}
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			// Unreadable entries (the root-only env file) are skipped.
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				info.TotalBytes += fi.Size()
			}
		}
		return nil
	})
	info.Complete = manifestOK && dumpOK
	return info
}

// Status returns the state of the last backup job (nil if none ran).
func (m *Manager) Status() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil {
		return nil
	}
	j := *m.job
	return &j
}

// Start begins a database backup in the background and returns its job.
func (m *Manager) Start() (*Job, error) {
	name, started, err := m.begin(panelKind)
	if err != nil {
		return nil, err
	}
	job := m.Status()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), createLimit)
		defer cancel()
		m.finish(name, started, m.create(ctx, name, panelKind, PanelSource, started))
	}()
	return job, nil
}

// CreateScheduled makes a scheduled backup and waits for it.
func (m *Manager) CreateScheduled(ctx context.Context) (string, error) {
	name, started, err := m.begin(ScheduledKind)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, createLimit)
	defer cancel()
	err = m.create(ctx, name, ScheduledKind, ScheduleSource, started)
	m.finish(name, started, err)
	return name, err
}

// begin reserves the backup directory and marks the job as running.
func (m *Manager) begin(kind string) (string, time.Time, error) {
	if !m.Available() {
		return "", time.Time{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.Running {
		return "", time.Time{}, ErrRunning
	}
	now := m.now().UTC()
	name := kind + "-" + now.Format("20060102-150405")
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return "", time.Time{}, fmt.Errorf("backups: create %s: %w", m.dir, err)
	}
	if err := os.Mkdir(filepath.Join(m.dir, name), 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", time.Time{}, ErrRunning
		}
		return "", time.Time{}, fmt.Errorf("backups: create %s: %w", name, err)
	}
	m.job = &Job{Name: name, Running: true, StartedAt: now}
	return name, now, nil
}

// finish records the result; a failed backup is removed.
func (m *Manager) finish(name string, started time.Time, err error) {
	finished := m.now().UTC()
	m.mu.Lock()
	m.job.Running = false
	m.job.FinishedAt = &finished
	if err != nil {
		m.job.Error = err.Error()
	}
	m.mu.Unlock()
	if err != nil {
		m.log.Error("backup failed", "backup", name, "error", err)
		_ = os.RemoveAll(filepath.Join(m.dir, name))
		return
	}
	m.log.Info("backup created", "backup", name, "duration", finished.Sub(started).Round(time.Millisecond))
}

// Prune deletes the oldest backups of a kind made by source so that keep
// remain; backups made elsewhere (scripts) follow their own retention. It
// returns the deleted names.
func (m *Manager) Prune(kind, source string, keep int) ([]string, error) {
	list, err := m.List()
	if err != nil {
		return nil, err
	}
	var deleted []string
	n := 0
	for _, b := range list {
		if b.Kind != kind || b.Source != source {
			continue
		}
		if n++; n <= keep {
			continue
		}
		if err := m.Delete(b.Name); err != nil {
			if errors.Is(err, ErrRunning) {
				continue
			}
			return deleted, err
		}
		deleted = append(deleted, b.Name)
	}
	return deleted, nil
}

// create writes the dump, verifies it, and adds manifest and checksums.
func (m *Manager) create(ctx context.Context, name, kind, source string, started time.Time) error {
	dir := filepath.Join(m.dir, name)
	dsn, password, database, err := libpqURL(m.dbURL)
	if err != nil {
		return err
	}
	env := append(os.Environ(), "PGPASSWORD="+password, "PGCONNECT_TIMEOUT=15")
	dump := filepath.Join(dir, DumpFile)
	cmd := exec.CommandContext(ctx, m.pgDump, "--dbname="+dsn, "--format=custom", "--compress=6",
		"--no-password", "--file="+dump)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pg_dump: %w: %s", err, strings.TrimSpace(lastLine(out)))
	}
	if err := os.Chmod(dump, 0o600); err != nil {
		return fmt.Errorf("backups: chmod dump: %w", err)
	}
	verify := exec.CommandContext(ctx, m.pgRestore, "--list", dump)
	var stderr bytes.Buffer
	verify.Stdout = io.Discard
	verify.Stderr = &stderr
	if err := verify.Run(); err != nil {
		return fmt.Errorf("pg_restore --list: %w: %s", err, strings.TrimSpace(lastLine(stderr.Bytes())))
	}
	man := Manifest{
		Format: 1, Kind: kind, CreatedAt: started.Truncate(time.Second), Version: m.version,
		Commit: m.commit, Database: database, IncludesUploads: false, Source: source,
	}
	raw, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, manifestFile), append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("backups: write manifest: %w", err)
	}
	return writeSums(dir, []string{DumpFile, manifestFile})
}

// writeSums writes SHA256SUMS in the format of `sha256sum ./file`.
func writeSums(dir string, names []string) error {
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			return fmt.Errorf("backups: checksum %s: %w", n, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("backups: checksum %s: %w", n, err)
		}
		fmt.Fprintf(&b, "%s  ./%s\n", hex.EncodeToString(h.Sum(nil)), n)
	}
	return os.WriteFile(filepath.Join(dir, sumsFile), []byte(b.String()), 0o600)
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return lines[len(lines)-1]
}

// libpqURL converts the pgx connection URL into one that libpq tools accept:
// the password moves to PGPASSWORD (not visible in the process list) and
// pgx-only parameters are dropped.
func libpqURL(raw string) (dsn, password, database string, err error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", "", "", errors.New("backups: unsupported database URL")
	}
	if u.User != nil {
		password, _ = u.User.Password()
		u.User = url.User(u.User.Username())
	}
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(k, "pool_") || k == "default_query_exec_mode" || k == "statement_cache_capacity" ||
			k == "description_cache_capacity" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), password, strings.TrimPrefix(u.Path, "/"), nil
}

// Delete removes a backup directory.
func (m *Manager) Delete(name string) error {
	if !ValidName(name) {
		return ErrInvalidName
	}
	m.mu.Lock()
	running := m.job != nil && m.job.Running && m.job.Name == name
	m.mu.Unlock()
	if running {
		return ErrRunning
	}
	dir := filepath.Join(m.dir, name)
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return ErrNotFound
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("backups: delete %s: %w", name, err)
	}
	return nil
}

// OpenDump opens the database dump of a complete backup.
func (m *Manager) OpenDump(name string) (*os.File, os.FileInfo, error) {
	if !ValidName(name) {
		return nil, nil, ErrInvalidName
	}
	if info := m.inspect(name); !info.Complete {
		return nil, nil, ErrNotFound
	}
	f, err := os.Open(filepath.Join(m.dir, name, DumpFile))
	if err != nil {
		return nil, nil, ErrNotFound
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, ErrNotFound
	}
	return f, st, nil
}

// DownloadURL returns a signed, short-lived download path for a dump.
func (m *Manager) DownloadURL(name string) (string, time.Time) {
	exp := m.now().Add(urlLifetime).Truncate(time.Second)
	sec := strconv.FormatInt(exp.Unix(), 10)
	return "/api/backups/" + name + "/dump?exp=" + sec + "&sig=" + m.sign(name, sec), exp.UTC()
}

func (m *Manager) sign(name, exp string) string {
	mac := keys.HMAC(m.signKey, "backup:"+name+":"+exp)
	return base64.RawURLEncoding.EncodeToString(mac[:18])
}

// VerifyDownload checks a download signature.
func (m *Manager) VerifyDownload(name, expRaw, sig string) bool {
	if !ValidName(name) {
		return false
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	now := m.now().Unix()
	if err != nil || now > exp || exp > now+int64(urlLifetime/time.Second)+1 {
		return false
	}
	return hmac.Equal([]byte(m.sign(name, expRaw)), []byte(sig))
}
