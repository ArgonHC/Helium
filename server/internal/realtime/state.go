package realtime

import (
	"context"
	"time"

	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Presence values sent to clients.
const (
	PresenceOnline  = "online"
	PresenceIdle    = "idle"
	PresenceDND     = "dnd"
	PresenceOffline = "offline"
)

// UserView is the public profile of a user.
type UserView struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName *string `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"`
	StatusText  *string `json:"status_text"`
	// SocialLinks maps a platform key to the account the user entered.
	SocialLinks map[string]string `json:"social_links"`
	IsGuest     bool              `json:"is_guest"`
	IsBot       bool              `json:"is_bot"`
	// HomeServerID is set for users of a trusted Helium server.
	HomeServerID *string  `json:"home_server_id"`
	RoleIDs      []string `json:"role_ids"`
	Presence     string   `json:"presence"`
	// TimeoutUntil is set while the user is timed out.
	TimeoutUntil *time.Time `json:"timeout_until"`
	// IsRemote marks users of another server who are known here only as
	// authors in shared channels (they cannot sign in here).
	IsRemote bool `json:"is_remote"`
}

// activeTimeout hides timeouts that have passed but are not cleared yet.
func activeTimeout(t *time.Time) *time.Time {
	if t == nil || !time.Now().Before(*t) {
		return nil
	}
	return t
}

// nonNilLinks keeps social_links a JSON object for clients.
func nonNilLinks(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// RoleView is the public part of a role (for colours and grouping).
type RoleView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       *int   `json:"color"`
	Position    int    `json:"position"`
	Hoist       bool   `json:"hoist"`
	Mentionable bool   `json:"mentionable"`
}

// DMView is a direct conversation as seen by one participant.
type DMView struct {
	ID            string     `json:"id"`
	UserID        string     `json:"user_id"`
	LastMessageAt *time.Time `json:"last_message_at"`
	// PeerLastReadMessageID is how far the other participant has read. It is
	// only set when both participants share read receipts.
	PeerLastReadMessageID *string `json:"peer_last_read_message_id,omitempty"`
}

// NewDMView builds the view of a DM for userID. peers maps DM ids to the
// other participant's last read message (see store.PeerReadStates).
func NewDMView(d store.DM, userID string, peers map[string]string) DMView {
	v := DMView{ID: d.ID, UserID: d.Other(userID), LastMessageAt: d.LastMessageAt}
	if id, ok := peers[d.ID]; ok {
		v.PeerLastReadMessageID = &id
	}
	return v
}

// presenceFor derives the visible presence of a connected user.
func presenceFor(st *userState) string {
	if st == nil || len(st.conns) == 0 {
		return PresenceOffline
	}
	switch st.user.PresencePreference {
	case "invisible":
		return PresenceOffline
	case "dnd":
		return PresenceDND
	case "away":
		return PresenceIdle
	}
	for c := range st.conns {
		c.mu.Lock()
		idle := c.idle
		c.mu.Unlock()
		if !idle {
			return PresenceOnline
		}
	}
	return PresenceIdle
}

func (h *Hub) presenceOf(userID string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return presenceFor(h.users[userID])
}

// updatePresence recomputes a user's presence and broadcasts changes.
func (h *Hub) updatePresence(userID string) {
	h.mu.Lock()
	st := h.users[userID]
	now := presenceFor(st)
	prev := PresenceOffline
	if p, ok := h.lastPresence[userID]; ok {
		prev = p
	}
	if now == PresenceOffline {
		delete(h.lastPresence, userID)
	} else {
		h.lastPresence[userID] = now
	}
	h.mu.Unlock()
	if now != prev {
		h.PublishAll("presence.update", map[string]string{"user_id": userID, "presence": now})
	}
}

func (h *Hub) avatarURL(fileID *string) *string {
	if fileID == nil {
		return nil
	}
	u := h.Files.URL(*fileID)
	return &u
}

func (h *Hub) directoryUser(u *store.User, presence string) UserView {
	roles, _ := h.Store.UserRoles(context.Background(), u.ID)
	ids := make([]string, len(roles))
	for i, r := range roles {
		ids[i] = r.ID
	}
	return UserView{
		ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, AvatarURL: h.avatarURL(u.AvatarFileID),
		StatusText: u.StatusText, SocialLinks: nonNilLinks(u.SocialLinks), IsGuest: u.IsGuest, IsBot: u.IsBot, HomeServerID: u.HomeServerID,
		RoleIDs: ids, Presence: presence,
		TimeoutUntil: activeTimeout(u.TimeoutUntil), IsRemote: u.AccountStatus == store.StatusRemote,
	}
}

func (h *Hub) channelViews(sub channels.Subject) []channels.View {
	return h.Channels.Views(sub)
}

// Directory returns all active users with their presence.
func (h *Hub) Directory(ctx context.Context) ([]UserView, error) {
	list, err := h.Store.Directory(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserView, len(list))
	h.mu.RLock()
	for i, u := range list {
		out[i] = UserView{
			ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, AvatarURL: h.avatarURL(u.AvatarFileID),
			StatusText: u.StatusText, SocialLinks: nonNilLinks(u.SocialLinks), IsGuest: u.IsGuest, IsBot: u.IsBot, HomeServerID: u.HomeServerID,
			RoleIDs: u.RoleIDs, Presence: presenceFor(h.users[u.ID]), TimeoutUntil: activeTimeout(u.TimeoutUntil),
			IsRemote: u.IsRemote,
		}
		if out[i].RoleIDs == nil {
			out[i].RoleIDs = []string{}
		}
	}
	h.mu.RUnlock()
	return out, nil
}

// visibleVoiceStates returns the voice states in channels a subject can see.
func (h *Hub) visibleVoiceStates(sub channels.Subject) []VoiceState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := []VoiceState{}
	for _, vs := range h.voice {
		if h.Channels.CanView(sub, vs.ChannelID) {
			out = append(out, *vs)
		}
	}
	return out
}

// readyPayload is the initial state sent after authentication.
func (h *Hub) readyPayload(ctx context.Context, c *Conn, u *store.User, sub channels.Subject) (map[string]any, error) {
	users, err := h.Directory(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := h.Store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	roleViews := make([]RoleView, len(roles))
	for i, r := range roles {
		roleViews[i] = RoleView{ID: r.ID, Name: r.Name, Color: r.Color, Position: r.Position, Hoist: r.Hoist, Mentionable: r.Mentionable}
	}
	readStates, err := h.Chat.ReadStates(ctx, chat.Actor{Subject: sub})
	if err != nil {
		return nil, err
	}
	if readStates == nil {
		readStates = []store.ReadState{}
	}
	dms, err := h.Store.ListDMs(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	peers, err := h.Store.PeerReadStates(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	dmViews := make([]DMView, len(dms))
	for i, d := range dms {
		dmViews[i] = NewDMView(d, u.ID, peers)
	}
	emojis, err := h.EmojiViews(ctx)
	if err != nil {
		return nil, err
	}
	overrides, err := h.Store.NotificationOverrides(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if overrides == nil {
		overrides = []store.NotificationOverride{}
	}
	quiet, err := h.Store.GetQuietHours(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	var appViews any = []any{}
	if h.Apps != nil {
		appViews = h.Apps.Views()
	}
	set := h.Settings
	return map[string]any{
		"user_id":               u.ID,
		"session_id":            c.sessionID,
		"heartbeat_interval_ms": heartbeatInterval.Milliseconds(),
		"permissions":           int64(sub.Base()),
		"server": map[string]any{
			"name":           set.String(ctx, settings.ServerName, "Helium"),
			"description":    set.String(ctx, settings.ServerDescription, ""),
			"default_locale": set.String(ctx, settings.ServerDefaultLocale, "en"),
			"version":        h.ServerVer,
		},
		"limits": map[string]any{
			"max_message_length": chat.MaxContentRunes,
			"max_attachments":    chat.MaxAttachments,
			"uploads_enabled":    set.Bool(ctx, settings.UploadsEnabled, true),
			"max_upload_bytes":   set.Int(ctx, settings.UploadsMaxFileBytes, 100<<20),
			"link_previews":      set.Bool(ctx, settings.LinkPreviewsEnabled, false),
			"temp_channels":      set.Bool(ctx, settings.VoiceTempChannelsEnabled, true),
		},
		"channels":     h.channelViews(sub),
		"roles":        roleViews,
		"users":        users,
		"voice_states": h.visibleVoiceStates(sub),
		"read_states":  readStates,
		"dms":          dmViews,
		"emojis":       emojis,
		"apps":         appViews,
		"notifications": map[string]any{
			"overrides":   overrides,
			"quiet_hours": quiet,
		},
	}, nil
}
