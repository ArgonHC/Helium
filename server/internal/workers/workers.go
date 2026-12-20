// Package workers runs periodic background jobs.
package workers

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/backups"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/settings"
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
	Settings       *settings.Service
	Files          *files.Service
	OnGuestExpired func(userID string)
	// OnTimeoutExpired is called after a member's timeout has passed.
	OnTimeoutExpired func(userID string)
	// OnEventReminders delivers event reminders that are due.
	OnEventReminders func(ctx context.Context, due []store.DueReminder)
	// BackupSchedule starts scheduled backups when they are due.
	BackupSchedule *backups.Scheduler
	// FederationSync exchanges status with connected Helium servers.
	FederationSync func(context.Context) error
	// SharedDelivery retries sending changes of shared channels.
	SharedDelivery func(context.Context) error
	// WoWRefresh refreshes linked WoW characters (WoW Forever app).
	WoWRefresh func(context.Context) error
	// RecordingRetention deletes recordings past their retention period
	// (Podcaster app).
	RecordingRetention func(context.Context) error
}

// Start launches all jobs; they stop when ctx is cancelled.
func (w *Workers) Start(ctx context.Context, wg *sync.WaitGroup) {
	w.every(ctx, wg, "session-cleanup", time.Hour, w.cleanSessions)
	w.every(ctx, wg, "guest-expiry", time.Minute, w.expireGuests)
	w.every(ctx, wg, "timeout-expiry", 15*time.Second, w.expireTimeouts)
	w.every(ctx, wg, "event-reminders", 30*time.Second, w.sendReminders)
	if w.BackupSchedule != nil {
		w.every(ctx, wg, "backup-schedule", time.Minute, w.BackupSchedule.Tick)
	}
	if w.FederationSync != nil {
		w.every(ctx, wg, "federation-sync", time.Minute, w.FederationSync)
	}
	if w.SharedDelivery != nil {
		w.every(ctx, wg, "shared-channel-delivery", 30*time.Second, w.SharedDelivery)
	}
	if w.WoWRefresh != nil {
		w.every(ctx, wg, "wow-refresh", 10*time.Minute, w.WoWRefresh)
	}
	if w.RecordingRetention != nil {
		w.every(ctx, wg, "recording-retention", time.Hour, w.RecordingRetention)
	}
	if w.Files != nil {
		w.every(ctx, wg, "message-retention", time.Hour, w.purgeMessages)
		w.every(ctx, wg, "file-expiry", 10*time.Minute, w.expireFiles)
		w.every(ctx, wg, "link-preview-purge", 6*time.Hour, w.purgeLinkPreviews)
	}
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
		if w.OnGuestExpired != nil {
			w.OnGuestExpired(id)
		}
	}
	return nil
}

// purgeMessages deletes messages past their retention period, in batches.
func (w *Workers) purgeMessages(ctx context.Context) error {
	days := int(w.Settings.Int(ctx, settings.RetentionMessageDays, 0))
	var total int64
	for {
		n, err := w.Store.PurgeExpiredMessages(ctx, days)
		if err != nil {
			return err
		}
		total += n
		if n < 5000 {
			break
		}
	}
	if total > 0 {
		w.Log.Info("purged messages past retention", "count", total)
	}
	return nil
}

// expireFiles soft-deletes unattached and expired uploads and removes the
// blobs of deleted files.
func (w *Workers) expireFiles(ctx context.Context) error {
	if _, err := w.Store.ExpireFiles(ctx, int(w.Settings.Int(ctx, settings.RetentionFileDays, 0))); err != nil {
		return err
	}
	n, err := w.Files.PurgeDeleted(ctx)
	if n > 0 {
		w.Log.Debug("purged deleted files", "count", n)
	}
	w.Files.CleanTemp(time.Hour)
	return err
}

func (w *Workers) purgeLinkPreviews(ctx context.Context) error {
	return w.Store.PurgeLinkPreviews(ctx)
}

// expireTimeouts clears passed timeouts so permissions are reloaded.
func (w *Workers) expireTimeouts(ctx context.Context) error {
	ids, err := w.Store.ExpireTimeouts(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if w.OnTimeoutExpired != nil {
			w.OnTimeoutExpired(id)
		}
	}
	return nil
}

// sendReminders delivers the event reminders that are due.
func (w *Workers) sendReminders(ctx context.Context) error {
	due, err := w.Store.ClaimReminders(ctx)
	if err != nil || len(due) == 0 || w.OnEventReminders == nil {
		return err
	}
	w.OnEventReminders(ctx, due)
	return nil
}
