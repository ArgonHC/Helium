package httpapi

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/backups"
)

// Backups (MANAGE_BACKUPS). Restoring is CLI-only (scripts/restore.sh).

func backupError(err error) error {
	switch {
	case errors.Is(err, backups.ErrInvalidName), errors.Is(err, backups.ErrNotFound):
		return apperr.ErrNotFound
	case errors.Is(err, backups.ErrRunning):
		return apperr.Conflict("backup_running", "A backup is already being created.")
	case errors.Is(err, backups.ErrUnavailable):
		return apperr.New(http.StatusServiceUnavailable, "backup_unavailable", "pg_dump is not installed in the server image.")
	}
	return err
}

func (a *API) adminListBackups(w http.ResponseWriter, r *http.Request) {
	list, err := a.Backups.List()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	resp := map[string]any{
		"backups":   list,
		"job":       a.Backups.Status(),
		"available": a.Backups.Available(),
		"disk":      nil,
	}
	if free, total, ok := a.Backups.DiskUsage(); ok {
		resp["disk"] = map[string]uint64{"free_bytes": free, "total_bytes": total}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) adminCreateBackup(w http.ResponseWriter, r *http.Request) {
	job, err := a.Backups.Start()
	if err != nil {
		a.fail(w, r, backupError(err))
		return
	}
	a.Audit.Log(r.Context(), audit.Event{Action: "backup.created", TargetType: "backup", TargetID: job.Name})
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (a *API) adminDeleteBackup(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := a.Backups.Delete(name); err != nil {
		a.fail(w, r, backupError(err))
		return
	}
	a.Audit.Log(r.Context(), audit.Event{Action: "backup.deleted", TargetType: "backup", TargetID: name})
	noContent(w)
}

// adminBackupDownloadURL issues a short-lived signed link, because a plain
// browser download cannot send the bearer token.
func (a *API) adminBackupDownloadURL(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	f, _, err := a.Backups.OpenDump(name)
	if err != nil {
		a.fail(w, r, backupError(err))
		return
	}
	_ = f.Close()
	url, exp := a.Backups.DownloadURL(name)
	a.Audit.Log(r.Context(), audit.Event{Action: "backup.downloaded", TargetType: "backup", TargetID: name})
	writeJSON(w, http.StatusOK, map[string]any{"url": url, "expires_at": exp})
}

func (a *API) downloadBackup(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	q := r.URL.Query()
	if !a.Backups.VerifyDownload(name, q.Get("exp"), q.Get("sig")) {
		a.fail(w, r, apperr.Forbidden("invalid_signature", "The link has expired."))
		return
	}
	f, st, err := a.Backups.OpenDump(name)
	if err != nil {
		a.fail(w, r, backupError(err))
		return
	}
	defer f.Close()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Hour))
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "helium-" + name + ".dump"}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ---------------------------------------------------------------------------
// Backup schedule and off-site copies
// ---------------------------------------------------------------------------

// scheduleRequest is a schedule with its secrets, which are write-only:
// null keeps the stored value.
type scheduleRequest struct {
	backups.Schedule
	S3SecretKey    *string `json:"s3_secret_key"`
	WebDAVPassword *string `json:"webdav_password"`
}

func (a *API) scheduleView(r *http.Request, sc backups.Schedule) map[string]any {
	st := a.Schedule.State(r.Context())
	return map[string]any{
		"schedule":            sc,
		"has_s3_secret_key":   sc.S3.SecretKey != "",
		"has_webdav_password": sc.WebDAV.Password != "",
		"state":               st,
		"running":             a.Schedule.Running(),
		"next_run_at":         a.Schedule.Next(sc, st),
		"time_zone":           a.Schedule.TimeZone(),
		"available":           a.Backups.Available(),
	}
}

func scheduleError(err error) error {
	var se *backups.ScheduleError
	if errors.As(err, &se) {
		return apperr.Invalid(se.Field, se.Message)
	}
	return err
}

// mergeSchedule applies a request to the stored schedule's secrets.
func (a *API) mergeSchedule(r *http.Request, w http.ResponseWriter) (backups.Schedule, error) {
	stored, err := a.Schedule.Load(r.Context())
	if err != nil {
		return backups.Schedule{}, err
	}
	var req scheduleRequest
	if err := decode(w, r, &req); err != nil {
		return backups.Schedule{}, err
	}
	sc := req.Schedule
	sc.S3.SecretKey, sc.WebDAV.Password = stored.S3.SecretKey, stored.WebDAV.Password
	if req.S3SecretKey != nil {
		sc.S3.SecretKey = *req.S3SecretKey
	}
	if req.WebDAVPassword != nil {
		sc.WebDAV.Password = *req.WebDAVPassword
	}
	return sc, nil
}

func (a *API) adminGetSchedule(w http.ResponseWriter, r *http.Request) {
	sc, err := a.Schedule.Load(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.scheduleView(r, sc))
}

func (a *API) adminPutSchedule(w http.ResponseWriter, r *http.Request) {
	sc, err := a.mergeSchedule(r, w)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	saved, err := a.Schedule.Save(r.Context(), sc)
	if err != nil {
		a.fail(w, r, scheduleError(err))
		return
	}
	a.Audit.Log(r.Context(), audit.Event{Action: "backup.schedule_updated", TargetType: "backup_schedule",
		Metadata: map[string]any{"enabled": saved.Enabled, "interval_hours": saved.IntervalHours, "target": saved.Target}})
	writeJSON(w, http.StatusOK, a.scheduleView(r, saved))
}

// adminTestSchedule checks the remote target of the submitted (unsaved)
// schedule with a small test file.
func (a *API) adminTestSchedule(w http.ResponseWriter, r *http.Request) {
	sc, err := a.mergeSchedule(r, w)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := a.Schedule.Test(ctx, sc); err != nil {
		var se *backups.ScheduleError
		if errors.As(err, &se) {
			a.fail(w, r, scheduleError(err))
			return
		}
		a.fail(w, r, apperr.New(http.StatusUnprocessableEntity, "backup_target_failed", err.Error()))
		return
	}
	noContent(w)
}

// adminRunSchedule creates a scheduled backup (and its off-site copy) now.
func (a *API) adminRunSchedule(w http.ResponseWriter, r *http.Request) {
	if !a.Backups.Available() {
		a.fail(w, r, backupError(backups.ErrUnavailable))
		return
	}
	if j := a.Backups.Status(); j != nil && j.Running || !a.Schedule.Start() {
		a.fail(w, r, backupError(backups.ErrRunning))
		return
	}
	a.Audit.Log(r.Context(), audit.Event{Action: "backup.schedule_run", TargetType: "backup_schedule"})
	w.WriteHeader(http.StatusAccepted)
}
