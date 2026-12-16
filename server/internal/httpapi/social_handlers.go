package httpapi

import (
	"context"
	"net/http"
	"runtime"
	"syscall"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/push"
)

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := a.Hub.Directory(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := a.Hub.Directory(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, u := range list {
		if u.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"user": u, "voice_channel_id": a.voiceChannelVisible(r, id)})
			return
		}
	}
	a.fail(w, r, apperr.ErrNotFound)
}

// voiceChannelVisible returns the voice channel of a user if the viewer can
// see that channel.
func (a *API) voiceChannelVisible(r *http.Request, userID string) *string {
	ch := a.Hub.VoiceChannelOf(userID)
	if ch == "" || !a.Channels.CanView(a.subject(r), ch) {
		return nil
	}
	return &ch
}

func (a *API) iceServers(w http.ResponseWriter, r *http.Request) {
	servers, expires := a.TURN.Credentials(userFrom(r.Context()).ID)
	writeJSON(w, http.StatusOK, map[string]any{"ice_servers": servers, "expires_at": expires})
}

func (a *API) pushKey(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"public_key": a.Push.PublicKey()})
}

func (a *API) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	var req push.SubscriptionInput
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	p := principalFrom(r.Context())
	sid := p.SessionID
	if err := a.Push.Subscribe(r.Context(), p.UserID, &sid, req); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Push.Unsubscribe(r.Context(), userFrom(r.Context()).ID, req.Endpoint); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

// adminMetrics returns live figures for the dashboard.
func (a *API) adminMetrics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	conns, online := a.Hub.ConnectionCount()
	used, err := a.Files.DiskUsage(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	disk := map[string]any{}
	var st syscall.Statfs_t
	if err := syscall.Statfs(a.Config.DataDir, &st); err == nil {
		disk["total_bytes"] = st.Blocks * uint64(st.Bsize)
		disk["free_bytes"] = st.Bavail * uint64(st.Bsize)
	}
	ps := a.Store.Pool().Stat()
	pool := map[string]any{
		"total_conns": ps.TotalConns(), "idle_conns": ps.IdleConns(), "acquired_conns": ps.AcquiredConns(),
		"max_conns": ps.MaxConns(), "acquire_count": ps.AcquireCount(),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uptime_seconds": int64(time.Since(a.Started).Seconds()),
		"connections":    conns,
		"online_users":   online,
		"media":          a.SFU.Stats(),
		"storage": map[string]any{
			"files_bytes": used,
			"disk":        disk,
		},
		"runtime": map[string]any{
			"goroutines":     runtime.NumGoroutine(),
			"heap_bytes":     mem.HeapAlloc,
			"sys_bytes":      mem.Sys,
			"gc_pause_ns":    mem.PauseNs[(mem.NumGC+255)%256],
			"num_gc":         mem.NumGC,
			"cpus":           runtime.NumCPU(),
			"go_version":     runtime.Version(),
			"virus_scanning": a.Files.ScannerConfigured(),
		},
		"database": pool,
	})
}
