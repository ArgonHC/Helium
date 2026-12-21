// Package app wires Helium's components together.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/apps/penandpaper"
	"github.com/ArgonHC/Helium/server/internal/apps/podcaster"
	"github.com/ArgonHC/Helium/server/internal/apps/raidvoices"
	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
	"github.com/ArgonHC/Helium/server/internal/apps/wowforever"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/backups"
	"github.com/ArgonHC/Helium/server/internal/certs"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/config"
	"github.com/ArgonHC/Helium/server/internal/db"
	"github.com/ArgonHC/Helium/server/internal/fedchat"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/httpapi"
	"github.com/ArgonHC/Helium/server/internal/linkpreview"
	"github.com/ArgonHC/Helium/server/internal/oidc"
	"github.com/ArgonHC/Helium/server/internal/passkeys"
	"github.com/ArgonHC/Helium/server/internal/push"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rdb"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/turn"
	"github.com/ArgonHC/Helium/server/internal/updates"
	"github.com/ArgonHC/Helium/server/internal/version"
	"github.com/ArgonHC/Helium/server/internal/workers"
)

// App holds the long-lived services.
type App struct {
	Config   *config.Config
	Log      *slog.Logger
	Pool     *pgxpool.Pool
	Redis    *redis.Client
	Store    *store.Store
	Settings *settings.Service
	Audit    *audit.Logger
	Limiter  *ratelimit.Limiter
	Auth     *auth.Service
	Passkeys *passkeys.Service
	OIDC     *oidc.Service
	Updates  *updates.Checker
	Backups  *backups.Manager
	Schedule *backups.Scheduler
	// Federation connects this server with other Helium servers.
	Federation *federation.Service
	// Certs manages the HTTPS certificates Caddy serves.
	Certs *certs.Manager

	// Real-time services, created by InitRealtime.
	Channels *channels.Service
	Files    *files.Service
	Push     *push.Service
	Previews *linkpreview.Service
	TURN     *turn.Issuer
	Chat     *chat.Service
	Hub      *realtime.Hub
	SFU      *sfu.SFU
	Apps     *apps.Manager
	Raid     *raidvoices.Service
	WoW      *wowforever.Service
	Sounds   *soundboard.Service
	// Podcaster records voice channels.
	Podcaster *podcaster.Service
	// PnP is the Pen & Paper app.
	PnP *penandpaper.Service
	// SharedChannels shares text channels with connected servers.
	SharedChannels *fedchat.Service

	apiOnce sync.Once
	apiInst *httpapi.API
	restart chan struct{}
}

// ErrRestart is returned by Serve after a domain change: the process must
// start again to use the new domain everywhere.
var ErrRestart = errors.New("app: restart requested")

// RequestRestart makes Serve shut down gracefully and return ErrRestart.
func (a *App) RequestRestart() {
	select {
	case a.restart <- struct{}{}:
	default:
	}
}

// New connects to PostgreSQL and Redis and creates all services.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger) (*App, error) {
	maxConns := int32(max(8, min(4*runtime.NumCPU(), 32)))
	pool, err := db.Open(ctx, cfg.DatabaseURL, maxConns)
	if err != nil {
		return nil, err
	}
	rc, err := rdb.Open(ctx, cfg.RedisURL)
	if err != nil {
		pool.Close()
		return nil, err
	}
	a := &App{Config: cfg, Log: log, Pool: pool, Redis: rc, restart: make(chan struct{}, 1)}
	a.Store = store.New(pool)
	a.Settings = settings.New(a.Store, settings.Limits{MaxUploadBytes: int64(cfg.UploadMaxMB) << 20})
	a.Audit = audit.New(a.Store, log)
	a.Limiter = ratelimit.New(rc)

	if err := a.bootstrapSettings(ctx); err != nil {
		a.Close()
		return nil, err
	}

	if err := a.initDomain(ctx); err != nil {
		a.Close()
		return nil, err
	}

	serverName := a.Settings.String(ctx, settings.ServerName, "Helium")
	a.Passkeys, err = passkeys.New(a.Store, rc, cfg.Domain, cfg.PublicURL, serverName)
	if err != nil {
		a.Close()
		return nil, err
	}
	if cfg.OIDC.Enabled {
		a.OIDC = oidc.New(oidc.Config{
			ProviderName: cfg.OIDC.ProviderName, IssuerURL: cfg.OIDC.IssuerURL, ClientID: cfg.OIDC.ClientID,
			ClientSecret: cfg.OIDC.ClientSecret, RedirectURL: cfg.OIDCRedirectURL(),
			AutoCreateUsers: cfg.OIDC.AutoCreateUsers, AdminGroup: cfg.OIDC.AdminGroup,
		}, rc, a.Store)
	}
	tokens, err := auth.NewTokenIssuer(cfg.JWTSecret, cfg.PublicURL)
	if err != nil {
		a.Close()
		return nil, err
	}
	a.Auth, err = auth.NewService(auth.Deps{
		Store: a.Store, Redis: rc, Hasher: auth.NewHasher(auth.DefaultArgon2Params, max(2, runtime.NumCPU())),
		Tokens: tokens, Settings: a.Settings, Audit: a.Audit, Limiter: a.Limiter, Passkeys: a.Passkeys,
		EncryptionKey: cfg.EncryptionKey, Issuer: cfg.PublicURL, Log: log,
	})
	if err != nil {
		a.Close()
		return nil, err
	}
	a.Federation = federation.New(federation.Options{
		Store: a.Store, Settings: a.Settings, Redis: rc, Audit: a.Audit, Auth: a.Auth, Log: log,
		PublicURL: cfg.PublicURL, EncryptionKey: cfg.EncryptionKey, Version: version.Version,
	})
	a.Backups = backups.New(backups.Options{
		Dir: cfg.BackupDir, DatabaseURL: cfg.DatabaseURL, RootKey: cfg.EncryptionKey,
		Version: version.Version, Commit: version.Commit, Log: log,
	})
	if a.Schedule, err = backups.NewScheduler(a.Backups, a.Settings, cfg.EncryptionKey, log); err != nil {
		a.Close()
		return nil, err
	}
	a.Updates = updates.NewChecker(a.Settings, log, updates.Options{
		Repository: cfg.UpdateRepository, Token: cfg.GitHubToken, CurrentVersion: version.Version,
		Notify: func(ctx context.Context, current string, r updates.Release) {
			a.Audit.Log(ctx, audit.Event{Action: "system.update.available", TargetType: "release", TargetID: r.Tag,
				Metadata: map[string]any{"current": current, "latest": r.Tag, "published_at": r.PublishedAt, "url": r.HTMLURL}})
			log.Info("update available", "current", current, "latest", r.Tag)
			if a.Hub != nil {
				a.Hub.UpdateAvailable(map[string]any{"current": current, "latest": r.Tag, "url": r.HTMLURL, "published_at": r.PublishedAt})
			}
		},
	})
	return a, nil
}

// initDomain applies a domain change made in the admin panel and creates
// the certificate manager. It runs before every service that uses the
// public URL.
func (a *App) initDomain(ctx context.Context) error {
	cfg := a.Config
	if cfg.EnvDomain == "" {
		cfg.EnvDomain = cfg.Domain
	}
	domain, previous, err := certs.EffectiveDomain(ctx, a.Store, cfg.EnvDomain)
	if err != nil {
		return fmt.Errorf("load domain: %w", err)
	}
	if domain != cfg.Domain {
		cfg.SetDomain(domain)
		a.Log.Info("using the domain set in the admin panel", "domain", domain, "helium_domain", cfg.EnvDomain)
	}
	a.Certs, err = certs.New(certs.Options{
		Store: a.Store, Audit: a.Audit, Log: a.Log, RootKey: cfg.EncryptionKey,
		Domain: cfg.Domain, PreviousDomain: previous, PublicURL: cfg.PublicURL, PublicIP: cfg.PublicIP,
		EnvMode: cfg.TLS.Mode, ACMEDirectory: cfg.TLS.ACMEDirectory, ACMEEmail: cfg.TLS.ACMEEmail,
		ProxyHTTPAddr: cfg.TLS.ProxyHTTPAddr, UserAgent: "Helium/" + version.Version,
	})
	return err
}

// bootstrapSettings copies installer choices from the environment into the
// database on the very first start. Afterwards the admin UI is the source
// of truth.
func (a *App) bootstrapSettings(ctx context.Context) error {
	applied, err := a.Settings.Bootstrap(ctx, map[string]any{
		settings.RegistrationMode:          a.Config.RegistrationMode,
		settings.UploadsMaxFileBytes:       int64(a.Config.UploadMaxMB) << 20,
		settings.UploadsEncryptAtRest:      a.Config.EncryptUploads,
		settings.UploadsVirusScan:          a.Config.ClamAVAddr != "",
		settings.LinkPreviewsEnabled:       a.Config.LinkPreviews,
		settings.UpdatesCheckEnabled:       a.Config.UpdateCheckEnabled,
		settings.UpdatesCheckIntervalHours: max(1, int64(a.Config.UpdateCheckInterval/time.Hour)),
	})
	if err != nil {
		return fmt.Errorf("bootstrap settings: %w", err)
	}
	if applied {
		a.Log.Info("applied initial settings from environment")
	}
	return nil
}

// Close releases connections.
func (a *App) Close() {
	a.closeRealtime()
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	if a.Pool != nil {
		a.Pool.Close()
	}
}

// recordStart writes system.started and, after an upgrade,
// system.update.completed to the audit log.
func (a *App) recordStart(ctx context.Context) {
	previous := a.Settings.String(ctx, settings.SystemVersion, "")
	a.Audit.Log(ctx, audit.Event{Action: "system.started", Metadata: map[string]any{
		"version": version.Version, "commit": version.Commit, "build_date": version.BuildDate,
	}})
	if previous != version.Version {
		if previous != "" {
			a.Audit.Log(ctx, audit.Event{Action: "system.update.completed",
				Metadata: map[string]any{"from": previous, "to": version.Version}})
		}
		if err := a.Settings.SetInternal(ctx, settings.SystemVersion, version.Version); err != nil {
			a.Log.Warn("failed to store version", "error", err)
		}
	}
}

// api returns the (single) API instance.
func (a *App) api() *httpapi.API {
	a.apiOnce.Do(func() {
		a.apiInst = &httpapi.API{
			Config: a.Config, Store: a.Store, Redis: a.Redis, Auth: a.Auth, Passkeys: a.Passkeys, OIDC: a.OIDC,
			Settings: a.Settings, Audit: a.Audit, Updates: a.Updates, Limiter: a.Limiter, Log: a.Log, Started: time.Now(),
			Channels: a.Channels, Chat: a.Chat, Files: a.Files, Hub: a.Hub, Push: a.Push, SFU: a.SFU, TURN: a.TURN,
			Backups: a.Backups, Schedule: a.Schedule, Apps: a.Apps, Raid: a.Raid, Federation: a.Federation, WoW: a.WoW, Sounds: a.Sounds,
			Podcaster: a.Podcaster, SharedChannels: a.SharedChannels, PnP: a.PnP, Certs: a.Certs, Restart: a.RequestRestart,
		}
	})
	return a.apiInst
}

// Handler returns the HTTP API handler. InitRealtime must have been called.
func (a *App) Handler(started time.Time) http.Handler {
	api := a.api()
	api.Started = started
	return api.Router()
}

// Serve runs the HTTP server and background workers until ctx is done.
func (a *App) Serve(ctx context.Context) error {
	started := time.Now()
	if err := a.InitRealtime(ctx); err != nil {
		return err
	}
	a.recordStart(ctx)

	srv := &http.Server{
		Addr:              a.Config.HTTPAddr,
		Handler:           a.Handler(started),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn),
	}

	wctx, stopWorkers := context.WithCancel(ctx)
	var wg sync.WaitGroup
	w := &workers.Workers{Store: a.Store, Auth: a.Auth, Updates: a.Updates, Log: a.Log, Audit: a.Audit,
		UpdateInterval: a.Config.UpdateCheckInterval, Settings: a.Settings, Files: a.Files,
		OnGuestExpired:     func(id string) { a.Hub.UserRemoved(id, "guest_expired") },
		OnTimeoutExpired:   func(id string) { a.Hub.UserChanged(context.Background(), id) },
		OnEventReminders:   a.Hub.SendEventReminders,
		BackupSchedule:     a.Schedule,
		FederationSync:     a.Federation.SyncAll,
		SharedDelivery:     a.SharedChannels.DeliverAll,
		WoWRefresh:         a.WoW.RefreshStale,
		RecordingRetention: a.Podcaster.PurgeExpired,
	}
	w.Start(wctx, &wg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Certs.Run(wctx)
	}()

	errCh := make(chan error, 1)
	go func() {
		a.Log.Info("http server listening", "addr", srv.Addr, "version", version.Version, "public_url", a.Config.PublicURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	// The internal listener serves the certificates to Caddy; it is not
	// published and Caddy never proxies to it.
	var internal *http.Server
	if a.Config.InternalAddr != "" {
		internal = &http.Server{
			Addr: a.Config.InternalAddr, Handler: a.Certs.InternalHandler(),
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
			IdleTimeout: 120 * time.Second, MaxHeaderBytes: 16 << 10,
			ErrorLog: slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn),
		}
		go func() {
			a.Log.Info("internal listener for the reverse proxy", "addr", internal.Addr)
			if err := internal.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				a.Log.Error("internal listener failed", "error", err)
			}
		}()
	}

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errCh:
	case <-a.restart:
		a.Log.Info("restarting for the new domain")
		serveErr = ErrRestart
	}
	a.Log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		a.Log.Warn("graceful shutdown incomplete", "error", err)
	}
	if internal != nil {
		_ = internal.Shutdown(shutdownCtx)
	}
	a.Hub.Shutdown()
	stopWorkers()
	wg.Wait()
	return serveErr
}
