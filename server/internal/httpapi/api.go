// Package httpapi implements the REST API.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apperr"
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
	"github.com/ArgonHC/Helium/server/internal/fedchat"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/metrics"
	"github.com/ArgonHC/Helium/server/internal/oidc"
	"github.com/ArgonHC/Helium/server/internal/passkeys"
	"github.com/ArgonHC/Helium/server/internal/push"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/turn"
	"github.com/ArgonHC/Helium/server/internal/updates"
)

// API holds the dependencies of all handlers.
type API struct {
	Config   *config.Config
	Store    *store.Store
	Redis    *redis.Client
	Auth     *auth.Service
	Passkeys *passkeys.Service
	OIDC     *oidc.Service // nil when SSO is disabled
	Settings *settings.Service
	Audit    *audit.Logger
	Updates  *updates.Checker
	Limiter  *ratelimit.Limiter
	Log      *slog.Logger
	Started  time.Time

	Channels *channels.Service
	Chat     *chat.Service
	Files    *files.Service
	Hub      *realtime.Hub
	Push     *push.Service
	SFU      *sfu.SFU
	TURN     *turn.Issuer
	Backups  *backups.Manager
	Schedule *backups.Scheduler
	Apps     *apps.Manager
	Raid     *raidvoices.Service
	WoW      *wowforever.Service
	Sounds   *soundboard.Service
	// Podcaster records voice channels.
	Podcaster *podcaster.Service
	// PnP is the Pen & Paper app.
	PnP *penandpaper.Service
	// Certs manages the HTTPS certificates and the domain.
	Certs *certs.Manager
	// Restart restarts the server gracefully (after a domain change).
	Restart func()
	// SharedChannels shares text channels with connected servers.
	SharedChannels *fedchat.Service

	Federation *federation.Service

	httpStats *metrics.HTTP
}

// Router builds the HTTP handler.
func (a *API) Router() http.Handler {
	a.httpStats = metrics.NewHTTP()
	r := chi.NewRouter()
	r.Use(a.requestID, a.realIP, a.recoverer, a.baseHeaders, a.accessLog)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { writeError(w, r, a.Log, apperr.ErrNotFound) })
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, a.Log, apperr.New(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed."))
	})

	r.Get("/api/health", a.health)
	// Server identity for the server picker of the mobile and desktop apps.
	r.With(a.anonymousRateLimit).Get("/api/client", a.clientInfo)
	// Installers of the apps, also offered on the sign-in page.
	r.With(a.anonymousRateLimit).Get("/api/client/downloads", a.clientDownloads)
	// Prometheus scrapes authenticate with HELIUM_METRICS_TOKEN.
	r.Get("/metrics", a.prometheus)
	// Signed download links work without a bearer token (for <img> tags).
	r.Get("/api/files/{id}", a.downloadFile)
	// Backup dumps are downloaded the same way (links from the admin panel).
	r.Get("/api/backups/{name}/dump", a.downloadBackup)
	// WoW class icons are public game assets (for <img> tags).
	r.Get("/api/apps/wow-forever/class-icons/{class}", a.wowClassIcon)
	// The server icon is shown on the sign-in page and in the browser tab.
	r.Get("/api/branding/icon/{id}", a.serverIcon)
	// Incoming webhooks authenticate with the token in the URL.
	r.With(a.anonymousRateLimit).Post("/api/webhooks/{id}/{token}", a.executeWebhook)
	// Let's Encrypt HTTP-01 challenges (Caddy forwards them from port 80).
	r.Get("/.well-known/acme-challenge/{token}", a.acmeChallenge)
	// The WebSocket authenticates with its first message.
	r.Get("/ws", a.Hub.ServeHTTP)

	// Federation: the public identity and signed requests from other servers.
	r.With(a.anonymousRateLimit).Get("/api/federation/info", a.federationInfo)
	r.With(a.anonymousRateLimit).Post("/api/federation/v1/sync", a.federationSigned(a.federationSync))
	r.With(a.anonymousRateLimit).Post("/api/federation/v1/token", a.federationSigned(a.federationToken))
	r.Route("/api/federation/v1", func(r chi.Router) {
		r.Use(a.federationRateLimit)
		r.Post("/channels/subscribe", a.fedSubscribe())
		r.Post("/channels/unsubscribe", a.fedUnsubscribe())
		r.Post("/channels/events", a.fedEvents())
		r.Post("/channels/send", a.fedSend())
		r.Post("/channels/edit", a.fedEdit())
		r.Post("/channels/delete", a.fedDelete())
		r.Post("/channels/react", a.fedReact())
		r.Post("/files", a.federationFile)
	})

	r.Route("/api/auth", func(r chi.Router) {
		r.Use(a.anonymousRateLimit)
		r.Get("/config", a.authConfig)
		r.Post("/login", a.login)
		r.Post("/mfa/verify", a.mfaVerify)
		r.Post("/mfa/passkey/begin", a.mfaPasskeyBegin)
		r.Post("/mfa/passkey/finish", a.mfaPasskeyFinish)
		r.Post("/passkey/begin", a.passkeyLoginBegin)
		r.Post("/passkey/finish", a.passkeyLoginFinish)
		r.Post("/register", a.register)
		r.Get("/invites/{code}", a.invitePreview)
		r.With(a.cookieCSRF).Post("/refresh", a.refresh)
		r.With(a.cookieCSRF).Post("/logout", a.logout)
		r.Get("/oidc/start", a.oidcStart)
		r.Get("/oidc/callback", a.oidcCallback)
		r.Get("/federation/start", a.federationStart)
		r.Get("/federation/callback", a.federationCallback)
	})

	r.Group(func(r chi.Router) {
		r.Use(a.authenticate, a.mfaEnrollmentGate)

		r.Route("/api/users/me", func(r chi.Router) {
			r.Get("/", a.getMe)
			r.Patch("/", a.updateMe)
			r.Get("/permissions", a.myPermissions)
			r.Post("/password", a.changePassword)
			r.Get("/sessions", a.listSessions)
			r.Post("/sessions/revoke-others", a.revokeOtherSessions)
			r.Delete("/sessions/{id}", a.revokeSession)
			r.Get("/mfa", a.mfaStatus)
			r.Post("/mfa/totp/setup", a.totpSetup)
			r.Post("/mfa/totp/enable", a.totpEnable)
			r.Post("/mfa/totp/disable", a.totpDisable)
			r.Post("/mfa/recovery-codes", a.regenerateRecoveryCodes)
			r.Get("/passkeys", a.listPasskeys)
			r.Post("/passkeys/begin", a.passkeyRegisterBegin)
			r.Post("/passkeys/finish", a.passkeyRegisterFinish)
			r.Patch("/passkeys/{id}", a.renamePasskey)
			r.Delete("/passkeys/{id}", a.deletePasskey)
			r.Get("/identities", a.listIdentities)
			r.Post("/identities/link", a.linkIdentity)
			r.Delete("/identities/{id}", a.unlinkIdentity)
			r.Get("/settings", a.getUserSettings)
			r.Put("/settings", a.putUserSettings)
			r.Get("/volumes", a.listVolumes)
			r.Put("/volumes/{userId}", a.putVolume)
			r.Put("/avatar", a.setAvatar)
			r.Get("/notifications", a.getNotificationSettings)
			r.Put("/quiet-hours", a.putQuietHours)
			r.Delete("/avatar", a.deleteAvatar)
		})

		r.Get("/api/users", a.listUsers)
		r.Get("/api/users/{id}", a.getUser)

		r.Get("/api/channels", a.listChannels)
		r.Post("/api/channels", a.createChannel)
		r.Put("/api/channels/positions", a.reorderChannels)
		r.Get("/api/channels/{id}", a.getChannel)
		r.Patch("/api/channels/{id}", a.updateChannel)
		r.Delete("/api/channels/{id}", a.deleteChannel)
		r.Get("/api/channels/{id}/overwrites", a.getOverwrites)
		r.Put("/api/channels/{id}/overwrites", a.putOverwrites)
		r.Get("/api/channels/{id}/voice", a.channelVoiceStates)
		r.Get("/api/channels/{id}/messages", a.listMessages(false))
		r.Post("/api/channels/{id}/messages", a.sendMessage(false))
		r.Post("/api/channels/{id}/ack", a.ackMessages(false))
		r.Get("/api/channels/{id}/pins", a.listPins(false))
		r.Get("/api/channels/{id}/media", a.listMedia(false))
		r.Put("/api/channels/{id}/notifications", a.putConversationNotifications(false))

		r.Get("/api/dms", a.listDMs)
		r.Post("/api/dms", a.openDM)
		r.Get("/api/dms/{id}/messages", a.listMessages(true))
		r.Post("/api/dms/{id}/messages", a.sendMessage(true))
		r.Post("/api/dms/{id}/ack", a.ackMessages(true))
		r.Get("/api/dms/{id}/pins", a.listPins(true))
		r.Get("/api/dms/{id}/media", a.listMedia(true))
		r.Put("/api/dms/{id}/notifications", a.putConversationNotifications(true))

		r.Get("/api/messages/{id}", a.getMessage)
		r.Patch("/api/messages/{id}", a.editMessage)
		r.Delete("/api/messages/{id}", a.deleteMessage)
		r.Put("/api/messages/{id}/reactions/{emoji}", a.react(true))
		r.Delete("/api/messages/{id}/reactions/{emoji}", a.react(false))
		r.Put("/api/messages/{id}/pin", a.pin(true))
		r.Delete("/api/messages/{id}/pin", a.pin(false))
		r.Get("/api/messages/{id}/replies", a.listReplies)
		r.Get("/api/search", a.searchMessages)
		r.Get("/api/read-states", a.readStates)

		r.Post("/api/files", a.uploadFile)

		r.Get("/api/banners", a.listBanners)

		r.Get("/api/emojis", a.listEmojis)
		r.With(a.require(rbac.ManageServer)).Post("/api/emojis", a.createEmoji)
		r.With(a.require(rbac.ManageServer)).Patch("/api/emojis/{id}", a.renameEmoji)
		r.With(a.require(rbac.ManageServer)).Delete("/api/emojis/{id}", a.deleteEmoji)

		r.Get("/api/events", a.listEvents)
		r.Post("/api/events", a.createEvent)
		r.Get("/api/events/{id}", a.getEvent)
		r.Put("/api/events/{id}", a.updateEvent)
		r.Delete("/api/events/{id}", a.deleteEvent)
		r.Put("/api/events/{id}/rsvp", a.rsvp(true))
		r.Delete("/api/events/{id}/rsvp", a.rsvp(false))

		r.Get("/api/voice/ice-servers", a.iceServers)

		r.Get("/api/apps", a.listApps)
		r.Route("/api/apps/raid-voices", func(r chi.Router) {
			r.Get("/roles", a.raidRoles)
			r.Delete("/channels/{id}/roles", a.raidClear)
			r.Put("/channels/{id}/roles/{userId}", a.raidAssign(false))
			r.Delete("/channels/{id}/roles/{userId}", a.raidAssign(true))
		})
		r.Route("/api/apps/wow-forever", func(r chi.Router) {
			r.Get("/characters", a.wowCharacters)
			r.Post("/characters", a.wowAddCharacter)
			r.Post("/characters/{id}/refresh", a.wowRefreshCharacter)
			r.Put("/characters/{id}/main", a.wowSetMain)
			r.Delete("/characters/{id}", a.wowRemoveCharacter)
			r.Get("/mains", a.wowMains)
		})
		r.Route("/api/apps/soundboard", func(r chi.Router) {
			r.Get("/sounds", a.listSounds)
			r.Post("/sounds", a.createSound)
			r.Put("/sounds/{id}", a.updateSound)
			r.Delete("/sounds/{id}", a.deleteSound)
			r.Post("/sounds/{id}/play", a.playSound)
		})
		r.Route("/api/apps/podcaster", func(r chi.Router) {
			r.Get("/active", a.activeRecordings)
			r.Get("/recordings", a.listRecordings)
			r.Post("/recordings", a.startRecording)
			r.Post("/recordings/{id}/stop", a.stopRecording)
			r.Patch("/recordings/{id}", a.renameRecording)
			r.Delete("/recordings/{id}", a.deleteRecording)
		})
		r.Route("/api/apps/pen-and-paper", func(r chi.Router) {
			r.Post("/rolls", a.pnpRoll)
			r.Get("/characters", a.pnpCharacters)
			r.Post("/characters", a.pnpCreateCharacter)
			r.Put("/characters/{id}", a.pnpUpdateCharacter)
			r.Patch("/characters/{id}", a.pnpUpdateVitals)
			r.Delete("/characters/{id}", a.pnpDeleteCharacter)
			r.Get("/tables/{id}", a.pnpTable)
			r.Delete("/tables/{id}", a.pnpClearTable)
			r.Post("/tables/{id}/figures", a.pnpAddFigures)
			r.Patch("/tables/{id}/figures/{figureId}", a.pnpUpdateFigure)
			r.Delete("/tables/{id}/figures/{figureId}", a.pnpRemoveFigure)
			r.Post("/tables/{id}/initiative", a.pnpInitiative)
			r.Post("/tables/{id}/combat", a.pnpCombat)
			r.Put("/tables/{id}/map", a.pnpSetMap)
			r.Patch("/tables/{id}/map", a.pnpUpdateMap)
			r.Delete("/tables/{id}/map", a.pnpRemoveMap)
			r.Get("/tables/{id}/secret-rolls", a.pnpSecretRolls)
		})

		r.Get("/api/federation/servers", a.federationServers)
		r.Get("/api/federation/authorize", a.federationAuthorizeInfo)
		r.Post("/api/federation/authorize", a.federationAuthorize)

		r.Get("/api/push/key", a.pushKey)
		r.Post("/api/push/subscriptions", a.pushSubscribe)
		r.Delete("/api/push/subscriptions", a.pushUnsubscribe)
		r.Get("/api/push/native", a.pushNativeStatus)
		r.Post("/api/push/devices", a.pushRegisterDevice)
		r.Delete("/api/push/devices", a.pushUnregisterDevice)

		r.Route("/api/moderation", func(r chi.Router) {
			r.Post("/users/{id}/voice-kick", a.modVoiceKick)
			r.Post("/users/{id}/move", a.modMove)
			r.Put("/users/{id}/voice", a.modVoiceRestrictions)
			r.Post("/users/{id}/kick", a.modKick)
			r.Post("/users/{id}/ban", a.modBan)
			r.Put("/users/{id}/timeout", a.modTimeout(true))
			r.Delete("/users/{id}/timeout", a.modTimeout(false))
			r.With(a.require(rbac.BanMembers)).Post("/bans/ip", a.modBanIP)
			r.With(a.require(rbac.BanMembers)).Get("/bans", a.modListBans)
			r.With(a.require(rbac.BanMembers)).Delete("/bans/{id}", a.modRevokeBan)
		})

		r.Route("/api/admin", func(r chi.Router) {
			r.With(a.require(rbac.ManageUsers)).Get("/users", a.adminListUsers)
			r.With(a.require(rbac.ManageUsers)).Post("/users", a.adminCreateUser)
			r.With(a.require(rbac.ManageUsers)).Get("/users/{id}", a.adminGetUser)
			r.With(a.require(rbac.ManageUsers)).Patch("/users/{id}", a.adminUpdateUser)
			r.With(a.require(rbac.ManageUsers)).Post("/users/{id}/approve", a.adminSetStatus(store.StatusActive, "user.approved", store.StatusPendingApproval))
			r.With(a.require(rbac.ManageUsers)).Post("/users/{id}/enable", a.adminSetStatus(store.StatusActive, "user.enabled", store.StatusDisabled))
			r.With(a.require(rbac.ManageUsers)).Post("/users/{id}/disable", a.adminSetStatus(store.StatusDisabled, "user.disabled", ""))
			r.With(a.require(rbac.ManageUsers)).Post("/users/{id}/password", a.adminSetPassword)
			r.With(a.require(rbac.ManageUsers)).Post("/users/{id}/revoke-sessions", a.adminRevokeSessions)
			r.With(a.require(rbac.ManageUsers)).Delete("/users/{id}/mfa", a.adminResetMFA)
			r.With(a.require(rbac.ManageUsers)).Put("/users/{id}/roles", a.adminSetRoles)
			r.With(a.require(rbac.ManageUsers)).Delete("/users/{id}", a.adminDeleteUser)

			r.With(a.requireAny(rbac.ManageRoles, rbac.ManageUsers, rbac.ManageInvites)).Get("/roles", a.adminListRoles)
			r.With(a.require(rbac.ManageRoles)).Post("/roles", a.adminCreateRole)
			r.With(a.require(rbac.ManageRoles)).Patch("/roles/{id}", a.adminUpdateRole)
			r.With(a.require(rbac.ManageRoles)).Delete("/roles/{id}", a.adminDeleteRole)
			r.With(a.require(rbac.ManageRoles)).Get("/channel-access", a.adminChannelAccess)

			r.With(a.require(rbac.ManageInvites)).Get("/invites", a.adminListInvites)
			r.With(a.require(rbac.ManageInvites)).Post("/invites", a.adminCreateInvite)
			r.With(a.require(rbac.ManageInvites)).Delete("/invites/{id}", a.adminRevokeInvite)

			r.With(a.require(rbac.Administrator)).Get("/domain", a.adminGetDomain)
			r.With(a.require(rbac.Administrator)).Post("/domain/certificates", a.adminIssueCertificate)
			r.With(a.require(rbac.Administrator)).Delete("/domain/certificates/{domain}", a.adminDeleteCertificate)
			r.With(a.require(rbac.Administrator)).Post("/domain/switch", a.adminSwitchDomain)

			r.With(a.require(rbac.ManageServer)).Get("/settings", a.adminGetSettings)
			r.With(a.require(rbac.ManageServer)).Patch("/settings", a.adminUpdateSettings)

			r.With(a.require(rbac.ViewAuditLog)).Get("/audit", a.adminAudit)
			r.With(a.require(rbac.ViewAuditLog)).Get("/audit/verify", a.adminAuditVerify)

			r.With(a.require(rbac.ManageUpdates)).Get("/updates", a.adminUpdates)
			r.With(a.require(rbac.ManageUpdates)).Post("/updates/check", a.adminUpdatesCheck)

			r.With(a.requireAny(rbac.ManageServer, rbac.ManageUpdates)).Get("/system", a.adminSystem)
			r.With(a.require(rbac.ManageServer)).Get("/metrics", a.adminMetrics)
			r.With(a.require(rbac.ManageServer)).Get("/status", a.adminStatus)

			r.With(a.require(rbac.ManageBackups)).Get("/backups", a.adminListBackups)
			r.With(a.require(rbac.ManageBackups)).Post("/backups", a.adminCreateBackup)
			r.With(a.require(rbac.ManageBackups)).Post("/backups/{name}/download", a.adminBackupDownloadURL)
			r.With(a.require(rbac.ManageBackups)).Delete("/backups/{name}", a.adminDeleteBackup)
			r.With(a.require(rbac.ManageBackups)).Get("/backup-schedule", a.adminGetSchedule)
			r.With(a.require(rbac.ManageBackups)).Put("/backup-schedule", a.adminPutSchedule)
			r.With(a.require(rbac.ManageBackups)).Post("/backup-schedule/test", a.adminTestSchedule)
			r.With(a.require(rbac.ManageBackups)).Post("/backup-schedule/run", a.adminRunSchedule)

			r.With(a.require(rbac.ManageServer)).Put("/branding/icon", a.adminSetServerIcon)
			r.With(a.require(rbac.ManageServer)).Delete("/branding/icon", a.adminDeleteServerIcon)
			r.With(a.require(rbac.ManageServer)).Post("/banners", a.adminCreateBanner)
			r.With(a.require(rbac.ManageServer)).Put("/banners/order", a.adminOrderBanners)
			r.With(a.require(rbac.ManageServer)).Patch("/banners/{id}", a.adminUpdateBanner)
			r.With(a.require(rbac.ManageServer)).Put("/banners/{id}/image", a.adminReplaceBannerImage)
			r.With(a.require(rbac.ManageServer)).Delete("/banners/{id}", a.adminDeleteBanner)

			r.With(a.require(rbac.ManageServer)).Get("/apps", a.adminListApps)
			r.With(a.require(rbac.ManageServer)).Post("/apps/{app}/install", a.adminInstallApp)
			r.With(a.require(rbac.ManageServer)).Patch("/apps/{app}", a.adminUpdateApp)
			r.With(a.require(rbac.ManageServer)).Delete("/apps/{app}", a.adminUninstallApp)

			r.With(a.require(rbac.ManageServer)).Get("/webhooks", a.adminListWebhooks)
			r.With(a.require(rbac.ManageServer)).Post("/webhooks", a.adminCreateWebhook)
			r.With(a.require(rbac.ManageServer)).Patch("/webhooks/{id}", a.adminUpdateWebhook)
			r.With(a.require(rbac.ManageServer)).Post("/webhooks/{id}/token", a.adminResetWebhookToken)
			r.With(a.require(rbac.ManageServer)).Delete("/webhooks/{id}", a.adminDeleteWebhook)
			r.With(a.require(rbac.ManageServer)).Get("/push", a.adminGetPush)
			r.With(a.require(rbac.ManageServer)).Put("/push", a.adminPutPush)
			r.With(a.require(rbac.ManageServer)).Post("/push/test", a.adminTestPush)

			r.With(a.require(rbac.ManageServer)).Get("/bots", a.adminListBots)
			r.With(a.require(rbac.ManageServer)).Post("/bots", a.adminCreateBot)
			r.With(a.require(rbac.ManageServer)).Post("/bots/{id}/token", a.adminResetBotToken)
			r.With(a.require(rbac.ManageServer)).Delete("/bots/{id}/token", a.adminRevokeBotToken)

			r.With(a.require(rbac.ManageServer)).Get("/federation", a.adminFederation)
			r.With(a.require(rbac.ManageServer)).Post("/federation/preview", a.adminFederationPreview)
			r.With(a.require(rbac.ManageServer)).Post("/federation/peers", a.adminFederationAdd)
			r.With(a.require(rbac.ManageServer)).Patch("/federation/peers/{id}", a.adminFederationUpdate)
			r.With(a.require(rbac.ManageServer)).Post("/federation/peers/{id}/refresh", a.adminFederationRefresh)
			r.With(a.require(rbac.ManageServer)).Delete("/federation/peers/{id}", a.adminFederationRemove)
			r.With(a.require(rbac.ManageServer)).Post("/federation/peers/{id}/shares", a.adminShareChannel)
			r.With(a.require(rbac.ManageServer)).Delete("/federation/shares/{id}", a.adminUnshareChannel)
			r.With(a.require(rbac.ManageServer)).Post("/federation/links/{id}/accept", a.adminAcceptChannel)
			r.With(a.require(rbac.ManageServer)).Post("/federation/links/{id}/leave", a.adminLeaveChannel)
		})
	})
	return r
}

// ---------------------------------------------------------------------------
// JSON helpers
// ---------------------------------------------------------------------------

const defaultBodyLimit = 64 << 10

func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeLimit(w, r, dst, defaultBodyLimit)
}

func decodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		return apperr.New(http.StatusUnsupportedMediaType, "unsupported_media_type", "Expected application/json.")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return apperr.New(http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large.")
		}
		if errors.Is(err, io.EOF) {
			return apperr.BadRequest("invalid_json", "The request body is empty.")
		}
		return apperr.BadRequest("invalid_json", "The request body is not valid JSON for this endpoint.")
	}
	if dec.More() {
		return apperr.BadRequest("invalid_json", "The request body must contain a single JSON object.")
	}
	return nil
}

// readRaw reads a raw JSON body (used for WebAuthn responses).
func readRaw(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, apperr.New(http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large.")
	}
	return b, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(true)
		_ = enc.Encode(v)
	}
}

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// problem is an RFC 9457 problem details document.
type problem struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	Status     int    `json:"status"`
	Code       string `json:"code"`
	Detail     string `json:"detail,omitempty"`
	Field      string `json:"field,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	e, ok := apperr.As(err)
	if !ok {
		switch {
		case errors.Is(err, store.ErrNotFound):
			e = apperr.ErrNotFound
		case errors.Is(err, store.ErrConflict):
			e = apperr.Conflict("conflict", "The resource conflicts with an existing one.")
		case errors.Is(err, store.ErrConstraint):
			e = apperr.New(http.StatusUnprocessableEntity, "validation_failed", "The request contains invalid values.")
		default:
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				e = apperr.New(http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large.")
				break
			}
			log.Error("request failed", "error", err, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
			e = apperr.New(http.StatusInternalServerError, "internal_error", "An internal error occurred.")
		}
	}
	p := problem{
		Type: "about:blank", Title: http.StatusText(e.Status), Status: e.Status, Code: e.Code,
		Detail: e.Message, Field: e.Field, RequestID: requestIDFrom(r.Context()),
	}
	if e.RetryAfter > 0 {
		secs := int(math.Ceil(e.RetryAfter.Seconds()))
		p.RetryAfter = secs
		w.Header().Set("Retry-After", strconv.Itoa(secs))
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, a.Log, err)
}

func queryInt(r *http.Request, key string, def, minV, maxV int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return def
	}
	return max(minV, min(maxV, v))
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

func pathID(r *http.Request, name string) (string, error) {
	id := strings.ToLower(chi.URLParam(r, name))
	if !isUUID(id) {
		return "", apperr.ErrNotFound
	}
	return id, nil
}
