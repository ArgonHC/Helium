// Package workers runs periodic background jobs.
package workers

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/updates"
)

// Workers bundles the dependencies of the background jobs.
type Workers struct {
	Store          *store.Store
	Auth           *auth.Service
	Updates        *updates.Checker
	Log            *slog.Logger
	UpdateInterval time.Duration
	Audit          *audit.Logger
}

// Start launches all jobs; they stop when ctx is cancelled.
func (w *Workers) Start(ctx context.Context, wg *sync.WaitGroup) {
	w.every(ctx, wg, "session-cleanup", time.Hour, w.cleanSessions)
	w.every(ctx, wg, "guest-expiry", time.Minute, w.expireGuests)
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.Updates.Run(ctx, w.UpdateInterval)
	}()
}

// every runs fn immediately and then at the given interval.
func (w *Workers) every(ctx context.Context, wg *sync.WaitGroup, name string, interval time.Duration, fn func(context.Context) error) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			jctx, cancel := context.WithTimeout(ctx, interval)
			if err := fn(jctx); err != nil && ctx.Err() == nil {
				w.Log.Warn("background job failed", "job", name, "error", err)
			}
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (w *Workers) cleanSessions(ctx context.Context) error {
	n, err := w.Store.DeleteStaleSessions(ctx)
	if err == nil && n > 0 {
		w.Log.Debug("deleted stale sessions", "count", n)
	}
	return err
}

// expireGuests disables guest accounts past their expiry and revokes their
// sessions immediately.
func (w *Workers) expireGuests(ctx context.Context) error {
	ids, err := w.Store.ExpireGuests(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		w.Auth.InvalidateUser(ctx, id)
		if _, err := w.Auth.RevokeAllSessions(ctx, id, "", "guest_expired"); err != nil {
			return err
		}
		if w.Audit != nil {
			w.Audit.Log(ctx, audit.Event{Action: "user.guest_expired", TargetType: "user", TargetID: id})
		}
	}
	return nil
}
