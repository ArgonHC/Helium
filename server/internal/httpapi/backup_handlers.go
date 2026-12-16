package httpapi

import (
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
