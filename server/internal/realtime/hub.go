// Package realtime implements the WebSocket gateway: authentication,
// presence, typing, chat events, voice signaling for the SFU and
// peer-to-peer call signaling.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/turn"
)

// Protocol constants.
const (
	Subprotocol       = "helium.v1"
	authTimeout       = 10 * time.Second
	heartbeatInterval = 25 * time.Second
	tokenGrace        = 60 * time.Second
	sendBuffer        = 512
	maxFrameBytes     = 256 << 10
	typingThrottle    = 3 * time.Second
	moveGrace         = 30 * time.Second
	tempChannelGrace  = 60 * time.Second
)

// Close codes sent to clients (4000-4999 are application defined).
const (
	CloseAuthFailed     = 4001
	CloseAuthTimeout    = 4002
	CloseSessionRevoked = 4003
	CloseTokenExpired   = 4004
	CloseSlowConsumer   = 4005
	CloseRateLimited    = 4008
	CloseProtocol       = 4009
	CloseShutdown       = 4010
)

// Deps are the services used by the hub.
type Deps struct {
	Store     *store.Store
	Auth      *auth.Service
	Channels  *channels.Service
	Chat      *chat.Service
	Files     *files.Service
	TURN      *turn.Issuer
	Settings  *settings.Service
	Limiter   *ratelimit.Limiter
	Audit     *audit.Logger
	Notifier  chat.Notifier // optional
	Apps      AppHooks      // optional
	Origins   []string      // allowed Origin host patterns
	ClientIP  func(*http.Request) string
	ServerVer string
	Log       *slog.Logger
}

// AppHooks lets the optional apps extend voice and the initial state.
type AppHooks interface {
	// VoicePriority reports whether an app makes a member a priority
	// speaker in a voice channel.
	VoicePriority(channelID, userID string) bool
	// Views returns the enabled apps as members see them.
	Views() any
}

// Hub tracks all connections and the voice state of the server. It is the
// single source of truth for presence and voice on this node.
type Hub struct {
	Deps
	sfu *sfu.SFU

	mu      sync.RWMutex
	users   map[string]*userState
	voice   map[string]*VoiceState         // by user id
	rooms   map[string]map[string]struct{} // channel id -> user ids
	calls   map[string]*call
	moves   map[string]pendingMove // by user id
	typing  map[string]time.Time   // user|target -> last broadcast
	empties map[string]time.Time   // temporary channel id -> empty since

	lastPresence map[string]string // last broadcast presence per user

	// voiceOps serializes voice joins, leaves and moves. It is never held
	// while hub.mu is held, and SFU callbacks never take it.
	voiceOps sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type userState struct {
	conns    map[*Conn]struct{}
	subject  channels.Subject
	user     store.User
	presence string
}

type pendingMove struct {
	channelID string
	until     time.Time
}

// New creates a hub. Call SetSFU before serving connections.
func New(d Deps) *Hub {
	ctx, cancel := context.WithCancel(context.Background())
	return &Hub{
		Deps: d, users: map[string]*userState{}, voice: map[string]*VoiceState{},
		rooms: map[string]map[string]struct{}{}, calls: map[string]*call{},
		moves: map[string]pendingMove{}, typing: map[string]time.Time{}, empties: map[string]time.Time{},
		lastPresence: map[string]string{},
		ctx:          ctx, cancel: cancel,
	}
}

// SetSFU attaches the media server (which needs the hub as listener).
func (h *Hub) SetSFU(s *sfu.SFU) { h.sfu = s }

// Start runs the background maintenance loops.
func (h *Hub) Start() {
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		h.maintenance()
	}()
}

// Shutdown closes all connections.
func (h *Hub) Shutdown() {
	h.cancel()
	h.mu.RLock()
	var conns []*Conn
	for _, u := range h.users {
		for c := range u.conns {
			conns = append(conns, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range conns {
		c.closeWith(CloseShutdown, "server shutting down")
	}
	h.wg.Wait()
}

// ---------------------------------------------------------------------------
// Connection registry
// ---------------------------------------------------------------------------

func (h *Hub) register(c *Conn, u *store.User, sub channels.Subject) {
	h.mu.Lock()
	st, ok := h.users[u.ID]
	if !ok {
		st = &userState{conns: map[*Conn]struct{}{}}
		h.users[u.ID] = st
	}
	st.conns[c] = struct{}{}
	st.user = *u
	st.subject = sub
	h.mu.Unlock()
	h.updatePresence(u.ID)
}

func (h *Hub) unregister(c *Conn) {
	h.mu.Lock()
	st, ok := h.users[c.userID]
	last := false
	if ok {
		delete(st.conns, c)
		if len(st.conns) == 0 {
			delete(h.users, c.userID)
			last = true
		}
	}
	vs := h.voice[c.userID]
	ownsVoice := vs != nil && vs.conn == c
	h.mu.Unlock()
	if !ok {
		return
	}
	if ownsVoice {
		h.leaveVoice(c.userID, "disconnected")
	}
	h.endCallsOf(c)
	if last {
		_ = h.Store.TouchUser(context.Background(), c.userID)
	}
	h.updatePresence(c.userID)
}

// subject returns the cached permission subject of a connected user.
func (h *Hub) subject(userID string) (channels.Subject, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	st, ok := h.users[userID]
	if !ok {
		return channels.Subject{}, false
	}
	return st.subject, true
}

// loadSubject reads the user and roles from the database.
func (h *Hub) loadSubject(ctx context.Context, userID string) (*store.User, channels.Subject, error) {
	u, err := h.Store.GetUser(ctx, userID)
	if err != nil {
		return nil, channels.Subject{}, err
	}
	roles, err := h.Auth.Roles(ctx, userID)
	if err != nil {
		return nil, channels.Subject{}, err
	}
	return u, channels.Subject{UserID: u.ID, Roles: roles, IsGuest: u.IsGuest,
		ServerMuted: u.ServerMuted, ServerDeafened: u.ServerDeafened, TimeoutUntil: u.TimeoutUntil}, nil
}

// ---------------------------------------------------------------------------
// Publishing (implements chat.Publisher)
// ---------------------------------------------------------------------------

func encode(typ string, data any) ([]byte, error) {
	return json.Marshal(outgoing{T: typ, D: data})
}

// PublishUsers sends an event to all connections of the given users.
func (h *Hub) PublishUsers(userIDs []string, typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		h.Log.Error("encode event", "type", typ, "error", err)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := map[string]bool{}
	for _, id := range userIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if st, ok := h.users[id]; ok {
			for c := range st.conns {
				c.enqueue(msg)
			}
		}
	}
}

// PublishChannel sends an event to every connected user who can view the
// channel.
func (h *Hub) PublishChannel(channelID, typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		h.Log.Error("encode event", "type", typ, "error", err)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, st := range h.users {
		if !h.Channels.CanView(st.subject, channelID) {
			continue
		}
		for c := range st.conns {
			c.enqueue(msg)
		}
	}
}

// PublishChannelVariants sends one of several payloads to every connected
// user who can view the channel: pick returns the index of the payload for
// a user, or -1 to leave them out. pick runs under the hub lock and must not
// call the hub.
func (h *Hub) PublishChannelVariants(channelID, typ string, pick func(channels.Subject) int, variants ...any) {
	msgs := make([][]byte, len(variants))
	for i, v := range variants {
		msg, err := encode(typ, v)
		if err != nil {
			h.Log.Error("encode event", "type", typ, "error", err)
			return
		}
		msgs[i] = msg
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, st := range h.users {
		if !h.Channels.CanView(st.subject, channelID) {
			continue
		}
		i := pick(st.subject)
		if i < 0 || i >= len(msgs) {
			continue
		}
		for c := range st.conns {
			c.enqueue(msgs[i])
		}
	}
}

// PublishAll sends an event to every connection.
func (h *Hub) PublishAll(typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, st := range h.users {
		for c := range st.conns {
			c.enqueue(msg)
		}
	}
}

// PublishPermission sends an event to users with a server permission.
func (h *Hub) PublishPermission(perm rbac.Permissions, typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, st := range h.users {
		if !st.subject.Base().Has(perm) {
			continue
		}
		for c := range st.conns {
			c.enqueue(msg)
		}
	}
}

// Online reports whether a user is connected.
func (h *Hub) Online(userID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.users[userID]
	return ok
}

// ConnectionCount returns the number of open connections and users.
func (h *Hub) ConnectionCount() (conns, users int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, st := range h.users {
		conns += len(st.conns)
	}
	return conns, len(h.users)
}

// OnlineCounts returns the number of users that others see online (invisible
// users are left out) and, among them, the users of each trusted Helium
// server by its server id.
func (h *Hub) OnlineCounts() (int, map[string]int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	total := 0
	byHome := map[string]int{}
	for _, st := range h.users {
		if presenceFor(st) == PresenceOffline {
			continue
		}
		total++
		if st.user.HomeServerID != nil {
			byHome[*st.user.HomeServerID]++
		}
	}
	return total, byHome
}

// ---------------------------------------------------------------------------
// Hooks for the REST API
// ---------------------------------------------------------------------------

// ChannelsChanged reloads the channel cache and sends every user their
// visible channel tree. Voice participants who lost access are removed.
func (h *Hub) ChannelsChanged(ctx context.Context) {
	if err := h.Channels.Reload(ctx); err != nil {
		h.Log.Error("reload channels", "error", err)
		return
	}
	h.mu.RLock()
	type target struct {
		conns []*Conn
		sub   channels.Subject
	}
	var targets []target
	for _, st := range h.users {
		t := target{sub: st.subject}
		for c := range st.conns {
			t.conns = append(t.conns, c)
		}
		targets = append(targets, t)
	}
	var lost []string
	for uid, vs := range h.voice {
		st, ok := h.users[uid]
		if _, exists := h.Channels.Get(vs.ChannelID); !exists || !ok ||
			!h.Channels.CanView(st.subject, vs.ChannelID) || !h.Channels.Can(st.subject, vs.ChannelID, rbac.Connect) {
			lost = append(lost, uid)
		}
	}
	h.mu.RUnlock()
	for _, t := range targets {
		data := map[string]any{"channels": h.channelViews(t.sub), "permissions": int64(t.sub.Base())}
		for _, c := range t.conns {
			c.send("channels.update", data)
		}
	}
	for _, uid := range lost {
		h.kickFromVoice(uid, "channel_unavailable")
	}
	h.refreshVoicePermissions()
}

// UserChanged reloads a user (roles, profile, restrictions) and tells
// everyone about the public profile.
func (h *Hub) UserChanged(ctx context.Context, userID string) {
	u, sub, err := h.loadSubject(ctx, userID)
	if err != nil {
		h.DisconnectUser(userID, "account_unavailable")
		return
	}
	if u.AccountStatus == store.StatusRemote {
		// Authors from shared channels have no connections here.
		h.PublishAll("user.updated", h.directoryUser(u, PresenceOffline))
		return
	}
	if u.AccountStatus != store.StatusActive {
		h.DisconnectUser(userID, "account_disabled")
		return
	}
	h.mu.Lock()
	var conns []*Conn
	if st, ok := h.users[userID]; ok {
		st.user = *u
		st.subject = sub
		for c := range st.conns {
			conns = append(conns, c)
		}
	}
	h.mu.Unlock()
	h.PublishAll("user.updated", h.directoryUser(u, h.presenceOf(userID)))
	data := map[string]any{"channels": h.channelViews(sub), "permissions": int64(sub.Base())}
	for _, c := range conns {
		c.send("channels.update", data)
	}
	h.updatePresence(userID)
	h.refreshVoicePermissions()
	h.ChannelsChangedForUser(userID)
}

// ChannelsChangedForUser removes a user from a voice channel they can no
// longer access.
func (h *Hub) ChannelsChangedForUser(userID string) {
	h.mu.RLock()
	vs := h.voice[userID]
	st := h.users[userID]
	h.mu.RUnlock()
	if vs == nil || st == nil {
		return
	}
	if !h.Channels.CanView(st.subject, vs.ChannelID) || !h.Channels.Can(st.subject, vs.ChannelID, rbac.Connect) {
		h.kickFromVoice(userID, "channel_unavailable")
	}
}

// DisconnectUser closes all connections of a user.
func (h *Hub) DisconnectUser(userID, reason string) {
	h.mu.RLock()
	var conns []*Conn
	if st, ok := h.users[userID]; ok {
		for c := range st.conns {
			conns = append(conns, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range conns {
		c.send("session.revoked", map[string]string{"reason": reason})
		c.closeWith(CloseSessionRevoked, reason)
	}
}

// DisconnectSession closes the connections of one session.
func (h *Hub) DisconnectSession(userID, sessionID, reason string) {
	h.mu.RLock()
	var conns []*Conn
	if st, ok := h.users[userID]; ok {
		for c := range st.conns {
			if c.sessionID == sessionID {
				conns = append(conns, c)
			}
		}
	}
	h.mu.RUnlock()
	for _, c := range conns {
		c.send("session.revoked", map[string]string{"reason": reason})
		c.closeWith(CloseSessionRevoked, reason)
	}
}

// DisconnectOtherSessions closes all connections of a user except those of
// one session.
func (h *Hub) DisconnectOtherSessions(userID, keepSessionID, reason string) {
	h.mu.RLock()
	var conns []*Conn
	if st, ok := h.users[userID]; ok {
		for c := range st.conns {
			if c.sessionID != keepSessionID {
				conns = append(conns, c)
			}
		}
	}
	h.mu.RUnlock()
	for _, c := range conns {
		c.send("session.revoked", map[string]string{"reason": reason})
		c.closeWith(CloseSessionRevoked, reason)
	}
}

// RolesChanged reloads the roles of all connected users (after a role was
// edited or deleted) and resends their channel trees.
func (h *Hub) RolesChanged(ctx context.Context) {
	h.mu.RLock()
	ids := make([]string, 0, len(h.users))
	for id := range h.users {
		ids = append(ids, id)
	}
	h.mu.RUnlock()
	for _, id := range ids {
		u, sub, err := h.loadSubject(ctx, id)
		if err != nil {
			continue
		}
		h.mu.Lock()
		if st, ok := h.users[id]; ok {
			st.user, st.subject = *u, sub
		}
		h.mu.Unlock()
	}
	roles, err := h.Store.ListRoles(ctx)
	if err == nil {
		views := make([]RoleView, len(roles))
		for i, r := range roles {
			views[i] = RoleView{ID: r.ID, Name: r.Name, Color: r.Color, Position: r.Position, Hoist: r.Hoist, Mentionable: r.Mentionable}
		}
		h.PublishAll("roles.update", map[string]any{"roles": views})
	}
	h.ChannelsChanged(ctx)
}

// UserDeleted tells everyone that a user is gone.
func (h *Hub) UserDeleted(userID string) {
	h.UserRemoved(userID, "account_deleted")
}

// UserRemoved disconnects a user whose account left the directory (deleted,
// disabled or expired) and removes it from everyone's member list.
func (h *Hub) UserRemoved(userID, reason string) {
	h.DisconnectUser(userID, reason)
	h.PublishAll("user.deleted", map[string]string{"id": userID})
}

// AppsChanged sends everyone the enabled apps after an app was installed,
// enabled, disabled, reconfigured or uninstalled.
func (h *Hub) AppsChanged() {
	if h.Apps == nil {
		return
	}
	h.PublishAll("apps.update", map[string]any{"apps": h.Apps.Views()})
}

// UpdateAvailable notifies administrators about a new release.
func (h *Hub) UpdateAvailable(data any) {
	h.PublishPermission(rbac.ManageUpdates, "admin.update_available", data)
}
