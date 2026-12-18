package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/backups"
	"github.com/ArgonHC/Helium/server/internal/metrics"
	"github.com/ArgonHC/Helium/server/internal/version"
)

// Thresholds of the status checks.
const (
	diskWarnRatio  = 0.15 // free share of the data disk
	diskErrorRatio = 0.05
	// Without a schedule, a backup older than this is reported.
	unscheduledBackupAge = 48 * time.Hour
)

// backupHealth summarises backups for the status page and /metrics.
type backupHealth struct {
	LastBackupAt    *time.Time // newest complete backup of any kind
	ScheduleEnabled bool
	IntervalHours   int
	State           backups.State
}

func (a *API) backupHealth(ctx context.Context) backupHealth {
	var h backupHealth
	if list, err := a.Backups.List(); err == nil {
		for _, b := range list {
			if b.Complete && (h.LastBackupAt == nil || b.CreatedAt.After(*h.LastBackupAt)) {
				t := b.CreatedAt
				h.LastBackupAt = &t
			}
		}
	}
	if a.Schedule != nil {
		if sc, err := a.Schedule.Load(ctx); err == nil {
			h.ScheduleEnabled, h.IntervalHours = sc.Enabled, sc.IntervalHours
		}
		h.State = a.Schedule.State(ctx)
	}
	return h
}

// diskSpace returns the size and free space of the data directory's disk.
func (a *API) diskSpace() (total, free uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(a.Config.DataDir, &st); err != nil {
		return 0, 0, false
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), true
}

// statusCheck is one row of the admin status overview.
type statusCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warning, error or off
	// Details, depending on the check.
	LatencyMS  *float64   `json:"latency_ms,omitempty"`
	TotalBytes uint64     `json:"total_bytes,omitempty"`
	FreeBytes  uint64     `json:"free_bytes,omitempty"`
	At         *time.Time `json:"at,omitempty"`
	Scheduled  bool       `json:"scheduled,omitempty"`
	Version    string     `json:"version,omitempty"`
	Error      string     `json:"error,omitempty"`
}

func ping(ctx context.Context, name string, fn func(context.Context) error) statusCheck {
	start := time.Now()
	if err := fn(ctx); err != nil {
		return statusCheck{Name: name, Status: "error", Error: "unreachable"}
	}
	ms := float64(time.Since(start).Microseconds()) / 1000
	return statusCheck{Name: name, Status: "ok", LatencyMS: &ms}
}

// adminStatus checks the services Helium depends on and the things an
// administrator should act on (disk space, backups, updates).
func (a *API) adminStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	checks := []statusCheck{
		ping(ctx, "database", a.Store.Pool().Ping),
		ping(ctx, "redis", func(ctx context.Context) error { return a.Redis.Ping(ctx).Err() }),
	}

	if total, free, ok := a.diskSpace(); ok && total > 0 {
		c := statusCheck{Name: "disk", Status: "ok", TotalBytes: total, FreeBytes: free}
		switch ratio := float64(free) / float64(total); {
		case ratio < diskErrorRatio:
			c.Status = "error"
		case ratio < diskWarnRatio:
			c.Status = "warning"
		}
		checks = append(checks, c)
	}

	bh := a.backupHealth(ctx)
	bc := statusCheck{Name: "backups", Status: "ok", At: bh.LastBackupAt, Scheduled: bh.ScheduleEnabled}
	maxAge := unscheduledBackupAge
	if bh.ScheduleEnabled {
		maxAge = 2*time.Duration(bh.IntervalHours)*time.Hour + time.Hour
	}
	switch {
	case bh.ScheduleEnabled && bh.State.LastError != "":
		bc.Status, bc.Error = "error", bh.State.LastError
	case bh.ScheduleEnabled && bh.State.LastUploadError != "":
		bc.Status, bc.Error = "warning", bh.State.LastUploadError
	case bh.LastBackupAt == nil || time.Since(*bh.LastBackupAt) > maxAge:
		bc.Status = "warning"
	}
	checks = append(checks, bc)

	if a.Updates != nil {
		st := a.Updates.Status(ctx)
		uc := statusCheck{Name: "updates", Status: "ok", Version: st.LatestVersion, At: st.CheckedAt}
		switch {
		case !st.CheckEnabled:
			uc.Status = "off"
		case st.UpdateAvailable:
			uc.Status = "warning"
		case st.Error != "":
			uc.Status, uc.Error = "warning", st.Error
		}
		checks = append(checks, uc)
	}

	mc := statusCheck{Name: "metrics", Status: "off"}
	if a.Config.MetricsToken != "" {
		mc.Status = "ok"
	}
	checks = append(checks, mc)

	overall := "ok"
	for _, c := range checks {
		switch {
		case c.Status == "error":
			overall = "error"
		case c.Status == "warning" && overall == "ok":
			overall = "warning"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": overall, "checks": checks, "checked_at": time.Now().UTC()})
}

// prometheus serves GET /metrics in the Prometheus text format. The
// endpoint exists only when HELIUM_METRICS_TOKEN is set and requires that
// token as bearer token.
func (a *API) prometheus(w http.ResponseWriter, r *http.Request) {
	if a.Config.MetricsToken == "" {
		writeError(w, r, a.Log, apperr.ErrNotFound)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(a.Config.MetricsToken)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="helium-metrics"`)
		writeError(w, r, a.Log, apperr.New(http.StatusUnauthorized, "unauthorized", "A valid metrics token is required."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	w.Header().Set("Content-Type", metrics.ContentType)
	m := metrics.NewWriter(w)
	m.Family("helium_build_info", "gauge", "Version of the running server.")
	m.Sample("helium_build_info", 1, "version", version.Version, "commit", version.Commit, "go_version", runtime.Version())
	m.Gauge("process_start_time_seconds", "Start time of the server since the Unix epoch.", float64(a.Started.UnixMilli())/1000)

	conns, online := a.Hub.ConnectionCount()
	m.Gauge("helium_websocket_connections", "Open WebSocket connections.", float64(conns))
	m.Gauge("helium_online_users", "Users with at least one open connection.", float64(online))
	if users, err := a.Store.CountUsers(ctx); err == nil {
		m.Gauge("helium_users", "Registered accounts.", float64(users))
	}
	m.Counter("helium_messages_sent_total", "Messages sent since the server started.", float64(a.Chat.MessagesSent()))

	media := a.SFU.Stats()
	m.Gauge("helium_voice_rooms", "Voice channels with participants.", float64(media.Rooms))
	m.Gauge("helium_voice_participants", "Users in voice channels.", float64(media.Participants))
	m.Gauge("helium_video_tracks", "Published camera and screen share tracks.", float64(media.VideoTracks))
	m.Counter("helium_media_received_bytes_total", "RTP bytes received by the SFU.", float64(media.BytesIn))
	m.Counter("helium_media_sent_bytes_total", "RTP bytes sent by the SFU.", float64(media.BytesOut))

	a.httpStats.Write(m)

	ps := a.Store.Pool().Stat()
	m.Family("helium_db_pool_connections", "gauge", "Database pool connections by state.")
	m.Sample("helium_db_pool_connections", float64(ps.IdleConns()), "state", "idle")
	m.Sample("helium_db_pool_connections", float64(ps.AcquiredConns()), "state", "acquired")
	m.Gauge("helium_db_pool_max_connections", "Maximum size of the database pool.", float64(ps.MaxConns()))
	m.Counter("helium_db_pool_acquires_total", "Connections acquired from the database pool.", float64(ps.AcquireCount()))

	if used, err := a.Files.DiskUsage(ctx); err == nil {
		m.Gauge("helium_uploads_bytes", "Size of all uploaded files.", float64(used))
	}
	if total, free, ok := a.diskSpace(); ok {
		m.Gauge("helium_disk_size_bytes", "Size of the disk holding the data directory.", float64(total))
		m.Gauge("helium_disk_free_bytes", "Free space on the disk holding the data directory.", float64(free))
	}

	bh := a.backupHealth(ctx)
	m.Gauge("helium_backup_last_success_timestamp_seconds", "Creation time of the newest complete backup (0 if none).", metrics.Timestamp(bh.LastBackupAt))
	m.Gauge("helium_backup_schedule_enabled", "Whether automatic backups are enabled.", metrics.Bool(bh.ScheduleEnabled))
	m.Gauge("helium_backup_schedule_failing", "Whether the last automatic backup or its upload failed.",
		metrics.Bool(bh.ScheduleEnabled && (bh.State.LastError != "" || bh.State.LastUploadError != "")))
	m.Gauge("helium_backup_last_upload_timestamp_seconds", "Time of the last successful off-site upload (0 if none).", metrics.Timestamp(bh.State.LastUploadAt))
	if a.Updates != nil {
		m.Gauge("helium_update_available", "Whether a newer release is available.", metrics.Bool(a.Updates.Status(ctx).UpdateAvailable))
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	m.Gauge("go_goroutines", "Number of goroutines.", float64(runtime.NumGoroutine()))
	m.Gauge("go_memstats_heap_alloc_bytes", "Bytes of allocated heap objects.", float64(mem.HeapAlloc))
	m.Gauge("go_memstats_sys_bytes", "Bytes of memory obtained from the operating system.", float64(mem.Sys))
	m.Counter("go_gc_cycles_total", "Completed garbage collection cycles.", float64(mem.NumGC))
	if err := m.Flush(); err != nil {
		a.Log.Debug("metrics write", "err", err)
	}
}
