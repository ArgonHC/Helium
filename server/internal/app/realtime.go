package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/apps/penandpaper"
	"github.com/ArgonHC/Helium/server/internal/apps/podcaster"
	"github.com/ArgonHC/Helium/server/internal/apps/raidvoices"
	"github.com/ArgonHC/Helium/server/internal/apps/soundboard"
	"github.com/ArgonHC/Helium/server/internal/apps/wowforever"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/fedchat"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/linkpreview"
	"github.com/ArgonHC/Helium/server/internal/push"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/turn"
	"github.com/ArgonHC/Helium/server/internal/version"
)

// InitRealtime creates the messaging, file and media services and opens the
// SFU's UDP port. It is not needed by the administrative CLI commands.
func (a *App) InitRealtime(ctx context.Context) error {
	if a.Hub != nil {
		return nil
	}
	cfg := a.Config
	a.Channels = channels.New(a.Store)
	if err := a.Channels.Reload(ctx); err != nil {
		return fmt.Errorf("load channels: %w", err)
	}
	var err error
	a.Files, err = files.New(a.Store, a.Settings, files.Options{
		DataDir: cfg.DataDir, RootKey: cfg.EncryptionKey, ClamAVAddr: cfg.ClamAVAddr, Log: a.Log,
	})
	if err != nil {
		return err
	}
	a.Push, err = push.New(ctx, a.Store, a.Settings, cfg.EncryptionKey, cfg.PublicURL, a.Log)
	if err != nil {
		return err
	}
	a.Previews = linkpreview.New(a.Store, a.Files, a.Settings, a.Limiter, a.Log)
	a.TURN = turn.New(cfg.TURNSecret, cfg.Domain, cfg.TURNPort, cfg.TURNTTL)
	a.Chat = &chat.Service{
		Store: a.Store, Channels: a.Channels, Files: a.Files, Settings: a.Settings, Limiter: a.Limiter,
		Audit: a.Audit, Notifier: a.Push, Previewer: a.Previews, Roles: a.Auth, Log: a.Log,
	}
	if err := a.initApps(ctx); err != nil {
		return err
	}
	origin := cfg.PublicURL
	if u, err := url.Parse(cfg.PublicURL); err == nil {
		origin = u.Host
	}
	a.Hub = realtime.New(realtime.Deps{
		Store: a.Store, Auth: a.Auth, Channels: a.Channels, Chat: a.Chat, Files: a.Files, TURN: a.TURN,
		Settings: a.Settings, Limiter: a.Limiter, Audit: a.Audit, Notifier: a.Push, Origins: []string{origin},
		ServerVer: version.Version, Log: a.Log, ClientIP: a.clientIP, Apps: appHooks{a},
	})
	a.SharedChannels = &fedchat.Service{
		Store: a.Store, Fed: a.Federation, Chat: a.Chat, Channels: a.Channels, Files: a.Files, Settings: a.Settings,
		Redis: a.Redis, Audit: a.Audit, Limiter: a.Limiter, Hub: a.Hub, Log: a.Log,
	}
	a.SharedChannels.Init()
	a.Chat.Publisher = fedchat.Publisher{Publisher: a.Hub, S: a.SharedChannels}
	a.Chat.Remote = a.SharedChannels
	a.Raid.Voice = a.Hub
	a.WoW.Publisher = a.Hub
	a.Sounds.Voice = a.Hub
	a.Podcaster.Voice = a.Hub
	a.PnP.Publisher = a.Hub
	a.Apps.OnChange(a.Hub.AppsChanged)
	a.SFU, err = sfu.New(sfu.Config{UDPPort: cfg.SFUUDPPort, PublicIP: cfg.PublicIP, Log: a.Log}, a.Hub)
	if err != nil {
		a.Files.Close()
		a.Hub = nil
		return err
	}
	a.Hub.SetSFU(a.SFU)
	a.Podcaster.Media = a.SFU
	if err := a.Store.FailDanglingCalls(ctx); err != nil {
		a.Log.Warn("close dangling calls", "error", err)
	}
	a.Hub.Start()
	if err := a.Podcaster.Recover(ctx); err != nil {
		a.Log.Warn("recover recordings", "error", err)
	}
	a.Federation.SetPresence(a.Hub.OnlineCounts)
	a.Federation.SetChannelSyncer(a.SharedChannels)
	a.Federation.SetOnPeerGone(a.SharedChannels.PeerGone)
	a.Federation.SetOnChange(func() { a.Hub.ChannelsChanged(context.Background()) })
	a.Federation.SetOnRevoked(func(ids []string, reason string) {
		for _, id := range ids {
			a.Hub.DisconnectUser(id, reason)
		}
	})
	return nil
}

// initApps registers the bundled apps and loads their state.
func (a *App) initApps(ctx context.Context) error {
	a.Apps = apps.NewManager(a.Store, a.Log)
	a.Raid = &raidvoices.Service{Store: a.Store, Apps: a.Apps, Channels: a.Channels}
	a.Apps.Register(a.Raid)
	wow, err := wowforever.New(a.Store, a.Apps, a.Files, a.Config.EncryptionKey, a.Log)
	if err != nil {
		return err
	}
	a.WoW = wow
	a.Apps.Register(a.WoW)
	a.Sounds = soundboard.New(a.Store, a.Apps, a.Files)
	a.Apps.Register(a.Sounds)
	a.Podcaster, err = podcaster.New(a.Store, a.Apps, a.Files, a.Channels, a.Audit, a.Config.DataDir, a.Log)
	if err != nil {
		return err
	}
	a.Podcaster.Limiter = a.Limiter
	a.Apps.Register(a.Podcaster)
	a.PnP = &penandpaper.Service{Store: a.Store, Apps: a.Apps, Channels: a.Channels, Chat: a.Chat, Files: a.Files,
		Limiter: a.Limiter, Log: a.Log}
	a.Apps.Register(a.PnP)
	if err := a.Apps.Load(ctx); err != nil {
		return fmt.Errorf("load apps: %w", err)
	}
	if err := a.Raid.Load(ctx); err != nil {
		return fmt.Errorf("load raid roles: %w", err)
	}
	if err := a.PnP.Load(ctx); err != nil {
		return fmt.Errorf("load pen & paper tables: %w", err)
	}
	return nil
}

// appHooks connects the apps to the realtime hub.
type appHooks struct{ a *App }

func (h appHooks) VoicePriority(channelID, userID string) bool {
	return h.a.Raid.VoicePriority(channelID, userID)
}

func (h appHooks) Views() any { return h.a.Apps.Views() }

// closeRealtime stops the hub and releases the media port.
func (a *App) closeRealtime() {
	if a.Hub != nil {
		a.Hub.Shutdown()
	}
	if a.SharedChannels != nil {
		a.SharedChannels.Close()
	}
	if a.Podcaster != nil {
		a.Podcaster.Shutdown()
	}
	if a.SFU != nil {
		a.SFU.Close()
	}
	if a.Files != nil {
		_ = a.Files.Close()
	}
}

// clientIP returns the address of the client as determined by the API's
// trusted proxy handling.
func (a *App) clientIP(r *http.Request) string {
	return a.api().ClientIP(r)
}
