package realtime

import (
	"context"
	"errors"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/sfu"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// VoiceState is the voice presence of one user.
type VoiceState struct {
	UserID        string    `json:"user_id"`
	ChannelID     string    `json:"channel_id"`
	SelfMute      bool      `json:"self_mute"`
	SelfDeaf      bool      `json:"self_deaf"`
	ServerMute    bool      `json:"server_mute"`
	ServerDeaf    bool      `json:"server_deaf"`
	Suppressed    bool      `json:"suppressed"` // no SPEAK permission
	Video         bool      `json:"video"`
	Screen        bool      `json:"screen"`
	PrioritySpeak bool      `json:"priority_speaker"`
	JoinedAt      time.Time `json:"joined_at"`

	conn *Conn
}

// Voice errors.
var (
	ErrNotVoiceChannel = apperr.BadRequest("not_voice_channel", "This is not a voice channel.")
	ErrChannelFull     = apperr.Forbidden("channel_full", "The channel is full.")
	ErrWrongPassword   = apperr.Forbidden("wrong_password", "The channel password is wrong.")
	ErrNotInVoice      = apperr.BadRequest("not_in_voice", "You are not connected to a voice channel.")
)

// audioConfig derives the Opus settings of a channel, capped by the server
// maximum.
func (h *Hub) audioConfig(ctx context.Context, c store.Channel) sfu.AudioConfig {
	maxRate := int(h.Settings.Int(ctx, settings.VoiceMaxBitrate, 320000))
	rate := c.AudioBitrate
	if rate <= 0 {
		rate = int(h.Settings.Int(ctx, settings.VoiceDefaultBitrate, 64000))
	}
	return sfu.AudioConfig{Bitrate: min(rate, maxRate), Stereo: c.AudioStereo || c.AudioMusicMode, MusicMode: c.AudioMusicMode}
}

type joinRequest struct {
	ChannelID string `json:"channel_id"`
	Password  string `json:"password"`
	SelfMute  bool   `json:"self_mute"`
	SelfDeaf  bool   `json:"self_deaf"`
}

// joinVoice connects the connection's user to a voice channel.
func (h *Hub) joinVoice(c *Conn, req joinRequest) (any, error) {
	ctx := c.ctx
	ch, ok := h.Channels.Get(req.ChannelID)
	if !ok {
		return nil, apperr.ErrNotFound
	}
	sub, ok := h.subject(c.userID)
	if !ok {
		return nil, apperr.ErrUnauthenticated
	}
	if !h.Channels.CanView(sub, ch.ID) {
		return nil, apperr.ErrNotFound
	}
	if ch.Kind != store.ChannelVoice {
		return nil, ErrNotVoiceChannel
	}
	perms := h.Channels.Permissions(sub, ch.ID)
	if !perms.Has(rbac.Connect) {
		return nil, apperr.ErrForbidden
	}

	h.voiceOps.Lock()
	defer h.voiceOps.Unlock()

	h.mu.Lock()
	mv, moved := h.moves[c.userID]
	if moved && (mv.channelID != ch.ID || time.Now().After(mv.until)) {
		moved = false
	}
	delete(h.moves, c.userID)
	count := 0
	for uid := range h.rooms[ch.ID] {
		if uid != c.userID {
			count++
		}
	}
	h.mu.Unlock()

	bypass := perms.Has(rbac.BypassChannelLimits) || moved
	if !bypass {
		if ch.MaxParticipants != nil && *ch.MaxParticipants > 0 && count >= *ch.MaxParticipants {
			return nil, ErrChannelFull
		}
		if ch.PasswordHash != nil {
			if ok, retry, err := h.Limiter.Allow(ctx, "chanpw:"+c.userID, ratelimit.LoginIP); err == nil && !ok {
				return nil, apperr.RateLimited(retry)
			}
			ok, _, err := h.Auth.Hasher().Verify(ctx, req.Password, *ch.PasswordHash)
			if err != nil || !ok {
				return nil, ErrWrongPassword
			}
		}
	}

	// Leave the previous channel (possibly from another device).
	h.mu.RLock()
	prev := h.voice[c.userID]
	h.mu.RUnlock()
	if prev != nil {
		if prev.conn != c {
			prev.conn.send("voice.kicked", map[string]string{"reason": "joined_elsewhere"})
		}
		h.leaveVoiceLocked(c.userID, "switched")
	}

	h.mu.RLock()
	st := h.users[c.userID]
	var u store.User
	if st != nil {
		u = st.user
	}
	h.mu.RUnlock()

	suppressed := !perms.Has(rbac.Speak)
	priority := h.prioritySpeaker(perms, ch.ID, c.userID)
	slots := int(h.Settings.Int(ctx, settings.VoiceActiveSpeakers, 3))
	p, err := h.sfu.Join(ch.ID, sfu.JoinOptions{
		UserID:          c.userID,
		Audio:           h.audioConfig(ctx, ch),
		Slots:           slots,
		PrioritySpeaker: priority,
		ServerMuted:     u.ServerMuted || suppressed,
		ServerDeafened:  u.ServerDeafened,
		CanVideo:        ch.VideoEnabled && perms.Has(rbac.Video),
		CanScreen:       ch.VideoEnabled && perms.Has(rbac.ScreenShare),
	})
	if errors.Is(err, sfu.ErrRoomFull) {
		return nil, ErrChannelFull
	}
	if err != nil {
		return nil, err
	}
	p.SetSelfState(req.SelfMute, req.SelfDeaf)

	vs := &VoiceState{
		UserID: c.userID, ChannelID: ch.ID, SelfMute: req.SelfMute, SelfDeaf: req.SelfDeaf,
		ServerMute: u.ServerMuted, ServerDeaf: u.ServerDeafened, Suppressed: suppressed,
		PrioritySpeak: priority, JoinedAt: time.Now().UTC(), conn: c,
	}
	h.mu.Lock()
	h.voice[c.userID] = vs
	if h.rooms[ch.ID] == nil {
		h.rooms[ch.ID] = map[string]struct{}{}
	}
	h.rooms[ch.ID][c.userID] = struct{}{}
	delete(h.empties, ch.ID)
	participants := h.roomStatesLocked(ch.ID)
	h.mu.Unlock()

	h.PublishChannel(ch.ID, "voice.state", *vs)

	ice, expires := h.TURN.Credentials(c.userID)
	audio := h.audioConfig(ctx, ch)
	return replyThen{then: p.Negotiate, data: map[string]any{
		"channel_id":           ch.ID,
		"ice_servers":          ice,
		"ice_expires_at":       expires,
		"slots":                slots,
		"audio":                map[string]any{"bitrate": audio.Bitrate, "stereo": audio.Stereo, "music_mode": audio.MusicMode},
		"video_enabled":        ch.VideoEnabled,
		"e2ee":                 ch.E2EEEnabled,
		"force_push_to_talk":   ch.ForcePushToTalk || !perms.Has(rbac.UseVoiceActivity),
		"can_speak":            !suppressed,
		"can_video":            ch.VideoEnabled && perms.Has(rbac.Video),
		"can_screen":           ch.VideoEnabled && perms.Has(rbac.ScreenShare),
		"participants":         participants,
		"slot_map":             p.SlotMap(),
		"video_quality_levels": []string{"low", "medium", "high"},
	}}, nil
}

func (h *Hub) roomStatesLocked(channelID string) []VoiceState {
	out := []VoiceState{}
	for uid := range h.rooms[channelID] {
		if vs := h.voice[uid]; vs != nil {
			out = append(out, *vs)
		}
	}
	return out
}

// leaveVoice disconnects a user from voice.
func (h *Hub) leaveVoice(userID, reason string) {
	h.voiceOps.Lock()
	defer h.voiceOps.Unlock()
	h.leaveVoiceLocked(userID, reason)
}

// leaveVoiceLocked requires voiceOps to be held.
func (h *Hub) leaveVoiceLocked(userID, reason string) {
	h.mu.Lock()
	vs := h.voice[userID]
	if vs == nil {
		h.mu.Unlock()
		return
	}
	delete(h.voice, userID)
	if room := h.rooms[vs.ChannelID]; room != nil {
		delete(room, userID)
		if len(room) == 0 {
			delete(h.rooms, vs.ChannelID)
			if ch, ok := h.Channels.Get(vs.ChannelID); ok && ch.IsTemporary {
				h.empties[vs.ChannelID] = time.Now()
			}
		}
	}
	h.mu.Unlock()
	h.sfu.Leave(vs.ChannelID, userID)
	h.PublishChannel(vs.ChannelID, "voice.left", map[string]string{"user_id": userID, "channel_id": vs.ChannelID, "reason": reason})
}

// kickFromVoice removes a user from voice and tells their client.
func (h *Hub) kickFromVoice(userID, reason string) {
	h.mu.RLock()
	vs := h.voice[userID]
	h.mu.RUnlock()
	if vs == nil {
		return
	}
	vs.conn.send("voice.kicked", map[string]string{"reason": reason, "channel_id": vs.ChannelID})
	h.leaveVoice(userID, reason)
}

// prioritySpeaker reports whether a member speaks with priority in a
// channel: with the PRIORITY_SPEAKER permission, or through an app (Raid
// Voices) while allowed to speak.
func (h *Hub) prioritySpeaker(perms rbac.Permissions, channelID, userID string) bool {
	if perms.Has(rbac.PrioritySpeaker) {
		return true
	}
	return h.Apps != nil && perms.Has(rbac.Speak) && h.Apps.VoicePriority(channelID, userID)
}

// RefreshVoice re-applies permissions to all voice participants (after an
// app changed who speaks with priority).
func (h *Hub) RefreshVoice() { h.refreshVoicePermissions() }

// refreshVoicePermissions re-applies permissions and server restrictions
// to all voice participants (after role, channel or moderation changes).
func (h *Hub) refreshVoicePermissions() {
	type update struct {
		userID, channelID string
		muted, deafened   bool
		pri, vid, scr     bool
		changed           bool
		snap              VoiceState
	}
	h.mu.Lock()
	var list []update
	for uid, vs := range h.voice {
		st := h.users[uid]
		ch, ok := h.Channels.Get(vs.ChannelID)
		if st == nil || !ok {
			continue
		}
		perms := h.Channels.Permissions(st.subject, vs.ChannelID)
		sup := !perms.Has(rbac.Speak)
		pri := h.prioritySpeaker(perms, vs.ChannelID, uid)
		u := update{
			userID: uid, channelID: vs.ChannelID,
			muted: st.user.ServerMuted || sup, deafened: st.user.ServerDeafened,
			pri: pri, vid: ch.VideoEnabled && perms.Has(rbac.Video), scr: ch.VideoEnabled && perms.Has(rbac.ScreenShare),
			changed: vs.ServerMute != st.user.ServerMuted || vs.ServerDeaf != st.user.ServerDeafened ||
				vs.Suppressed != sup || vs.PrioritySpeak != pri,
		}
		vs.ServerMute, vs.ServerDeaf, vs.Suppressed, vs.PrioritySpeak = st.user.ServerMuted, st.user.ServerDeafened, sup, pri
		u.snap = *vs
		list = append(list, u)
	}
	h.mu.Unlock()
	for _, u := range list {
		p := h.sfu.Participant(u.channelID, u.userID)
		if p == nil {
			continue
		}
		p.SetPermissions(u.pri, u.vid, u.scr)
		p.SetServerState(u.muted, u.deafened)
		if u.changed {
			h.PublishChannel(u.channelID, "voice.state", u.snap)
		}
	}
}

// ---------------------------------------------------------------------------
// Client requests
// ---------------------------------------------------------------------------

func (h *Hub) voiceOf(c *Conn) (*VoiceState, *sfu.Participant, error) {
	h.mu.RLock()
	vs := h.voice[c.userID]
	h.mu.RUnlock()
	if vs == nil || vs.conn != c {
		return nil, nil, ErrNotInVoice
	}
	p := h.sfu.Participant(vs.ChannelID, c.userID)
	if p == nil {
		return nil, nil, ErrNotInVoice
	}
	return vs, p, nil
}

func (h *Hub) setSelfState(c *Conn, mute, deaf bool) error {
	vs, p, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	p.SetSelfState(mute, deaf)
	h.mu.Lock()
	vs.SelfMute, vs.SelfDeaf = mute, deaf
	snap := *vs
	h.mu.Unlock()
	h.PublishChannel(snap.ChannelID, "voice.state", snap)
	return nil
}

type publishRequest struct {
	SDP  string            `json:"sdp"`
	Mids map[string]string `json:"mids"`
}

func (h *Hub) publish(c *Conn, req publishRequest) (any, error) {
	_, p, err := h.voiceOf(c)
	if err != nil {
		return nil, err
	}
	if len(req.SDP) == 0 || len(req.SDP) > 64<<10 || len(req.Mids) > 8 {
		return nil, apperr.Invalid("sdp", "Invalid offer.")
	}
	for _, k := range req.Mids {
		if !sfu.ValidKind(k) {
			return nil, apperr.Invalid("mids", "Unknown track kind.")
		}
	}
	answer, err := p.HandlePublishOffer(req.SDP, req.Mids)
	if err != nil {
		return nil, apperr.BadRequest("negotiation_failed", "The offer could not be processed.")
	}
	return map[string]string{"sdp": answer}, nil
}

func (h *Hub) subscribeAnswer(c *Conn, sdp string) error {
	_, p, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	if err := p.HandleSubscribeAnswer(sdp); err != nil {
		return apperr.BadRequest("negotiation_failed", "The answer could not be processed.")
	}
	return nil
}

func (h *Hub) addCandidate(c *Conn, target string, cand webrtc.ICECandidateInit) error {
	_, p, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	if target != "pub" && target != "sub" {
		return apperr.Invalid("target", "Target must be pub or sub.")
	}
	if err := p.AddCandidate(target, cand); err != nil {
		return apperr.BadRequest("invalid_candidate", "The ICE candidate was rejected.")
	}
	return nil
}

func (h *Hub) videoSubscribe(c *Conn, userID, kind, quality string) error {
	vs, p, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	h.mu.RLock()
	other := h.voice[userID]
	h.mu.RUnlock()
	if other == nil || other.ChannelID != vs.ChannelID {
		return apperr.ErrNotFound
	}
	if kind != sfu.KindCamera && kind != sfu.KindScreen {
		return apperr.Invalid("kind", "Kind must be camera or screen.")
	}
	switch quality {
	case "":
		quality = sfu.QualityHigh
	case sfu.QualityLow, sfu.QualityMedium, sfu.QualityHigh:
	default:
		return apperr.Invalid("quality", "Quality must be low, medium or high.")
	}
	if err := p.Subscribe(userID, kind, quality); err != nil {
		return apperr.BadRequest("subscribe_failed", "The stream is not available.")
	}
	return nil
}

func (h *Hub) videoUnsubscribe(c *Conn, userID, kind string) error {
	_, p, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	p.Unsubscribe(userID, kind)
	return nil
}

// e2eeRelay forwards an opaque key-exchange message to other participants
// of the sender's channel. The server never interprets it.
func (h *Hub) e2eeRelay(c *Conn, to string, data []byte) error {
	vs, _, err := h.voiceOf(c)
	if err != nil {
		return err
	}
	if len(data) > 8<<10 {
		return apperr.Invalid("data", "The message is too large.")
	}
	h.mu.RLock()
	var targets []*Conn
	for uid := range h.rooms[vs.ChannelID] {
		if uid == c.userID || (to != "" && uid != to) {
			continue
		}
		if o := h.voice[uid]; o != nil {
			targets = append(targets, o.conn)
		}
	}
	h.mu.RUnlock()
	msg := map[string]any{"from": c.userID, "channel_id": vs.ChannelID, "data": rawJSON(data)}
	for _, t := range targets {
		t.send("e2ee.relay", msg)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Moderation (called by the REST API)
// ---------------------------------------------------------------------------

// VoiceChannelOf returns the voice channel of a user ("" if none).
func (h *Hub) VoiceChannelOf(userID string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if vs := h.voice[userID]; vs != nil {
		return vs.ChannelID
	}
	return ""
}

// VoiceSpeaker returns the voice channel of a user ("" if none) and whether
// others can hear them there (not server-muted, allowed to speak).
func (h *Hub) VoiceSpeaker(userID string) (string, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	vs := h.voice[userID]
	if vs == nil {
		return "", false
	}
	return vs.ChannelID, !vs.ServerMute && !vs.Suppressed
}

// PublishVoice sends an event to everyone connected to a voice channel.
func (h *Hub) PublishVoice(channelID, typ string, data any) {
	for _, c := range h.roomConns(channelID) {
		c.send(typ, data)
	}
}

// VoiceStates returns the participants of a channel.
func (h *Hub) VoiceStates(channelID string) []VoiceState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.roomStatesLocked(channelID)
}

// VoiceUserCount returns the number of users connected to a voice channel.
func (h *Hub) VoiceUserCount(channelID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.rooms[channelID])
}

// KickVoice disconnects a user from voice.
func (h *Hub) KickVoice(userID string) bool {
	if h.VoiceChannelOf(userID) == "" {
		return false
	}
	h.kickFromVoice(userID, "kicked")
	return true
}

// Move asks a user's client to switch to another voice channel. The join
// bypasses the password and the participant limit.
func (h *Hub) Move(userID, channelID string) bool {
	h.mu.Lock()
	vs := h.voice[userID]
	if vs == nil || vs.ChannelID == channelID {
		h.mu.Unlock()
		return false
	}
	h.moves[userID] = pendingMove{channelID: channelID, until: time.Now().Add(moveGrace)}
	conn := vs.conn
	from := vs.ChannelID
	h.mu.Unlock()
	h.leaveVoice(userID, "moved")
	conn.send("voice.move", map[string]string{"channel_id": channelID, "from_channel_id": from})
	return true
}

// SetServerVoice applies a server mute/deafen to a connected user.
func (h *Hub) SetServerVoice(userID string, muted, deafened bool) {
	h.mu.Lock()
	if st := h.users[userID]; st != nil {
		st.user.ServerMuted, st.user.ServerDeafened = muted, deafened
		st.subject.ServerMuted, st.subject.ServerDeafened = muted, deafened
	}
	h.mu.Unlock()
	h.refreshVoicePermissions()
}

// ---------------------------------------------------------------------------
// sfu.Listener
// ---------------------------------------------------------------------------

// Signal delivers an SFU signaling message to the participant's connection.
func (h *Hub) Signal(roomID, userID, typ string, data any) {
	h.mu.RLock()
	vs := h.voice[userID]
	h.mu.RUnlock()
	if vs != nil && vs.ChannelID == roomID {
		vs.conn.send(typ, data)
	}
}

func (h *Hub) roomConns(roomID string) []*Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []*Conn
	for uid := range h.rooms[roomID] {
		if vs := h.voice[uid]; vs != nil {
			out = append(out, vs.conn)
		}
	}
	return out
}

// Levels forwards speaking levels to the participants of a room.
func (h *Hub) Levels(roomID string, levels []sfu.Level) {
	msg := map[string]any{"channel_id": roomID, "levels": levels}
	for _, c := range h.roomConns(roomID) {
		c.send("voice.levels", msg)
	}
}

// Priority tells clients to duck other speakers while a priority speaker talks.
func (h *Hub) Priority(roomID, userID string, active bool) {
	msg := map[string]any{"channel_id": roomID, "user_id": userID, "active": active}
	for _, c := range h.roomConns(roomID) {
		c.send("voice.priority", msg)
	}
}

// TracksChanged updates the video flags of a participant.
func (h *Hub) TracksChanged(roomID, userID string, kinds []string) {
	h.mu.Lock()
	vs := h.voice[userID]
	if vs == nil || vs.ChannelID != roomID {
		h.mu.Unlock()
		return
	}
	vs.Video, vs.Screen = false, false
	for _, k := range kinds {
		switch k {
		case sfu.KindCamera:
			vs.Video = true
		case sfu.KindScreen:
			vs.Screen = true
		}
	}
	snap := *vs
	h.mu.Unlock()
	if kinds == nil {
		kinds = []string{}
	}
	msg := map[string]any{"channel_id": roomID, "user_id": userID, "kinds": kinds}
	for _, c := range h.roomConns(roomID) {
		c.send("voice.tracks", msg)
	}
	h.PublishChannel(roomID, "voice.state", snap)
}

// ConnectionFailed tells the client to reconnect its media.
func (h *Hub) ConnectionFailed(roomID, userID string) {
	h.Signal(roomID, userID, "rtc.failed", map[string]string{"channel_id": roomID})
}

// ---------------------------------------------------------------------------
// Maintenance: temporary channels and AFK
// ---------------------------------------------------------------------------

func (h *Hub) maintenance() {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	afkTick := 0
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.cleanupTemporaryChannels()
			h.expireTyping()
			afkTick++
			if afkTick%2 == 0 {
				h.moveIdleUsers()
			}
		}
	}
}

func (h *Hub) expireTyping() {
	cutoff := time.Now().Add(-time.Minute)
	h.mu.Lock()
	for k, t := range h.typing {
		if t.Before(cutoff) {
			delete(h.typing, k)
		}
	}
	for k, m := range h.moves {
		if time.Now().After(m.until) {
			delete(h.moves, k)
		}
	}
	h.mu.Unlock()
}

// cleanupTemporaryChannels deletes temporary channels that have been empty
// for a minute (including channels nobody ever joined).
func (h *Hub) cleanupTemporaryChannels() {
	now := time.Now()
	var remove []string
	h.mu.Lock()
	for _, c := range h.Channels.All() {
		if !c.IsTemporary || len(h.rooms[c.ID]) > 0 {
			continue
		}
		since, ok := h.empties[c.ID]
		if !ok {
			since = c.CreatedAt
			h.empties[c.ID] = since
		}
		if now.Sub(since) >= tempChannelGrace {
			remove = append(remove, c.ID)
			delete(h.empties, c.ID)
		}
	}
	h.mu.Unlock()
	if len(remove) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
	defer cancel()
	for _, id := range remove {
		if err := h.Store.DeleteChannel(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			h.Log.Error("delete temporary channel", "channel", id, "error", err)
		}
	}
	h.ChannelsChanged(ctx)
}

// moveIdleUsers moves users who were silent and inactive for the AFK
// timeout into the AFK channel.
func (h *Hub) moveIdleUsers() {
	ctx := h.ctx
	afk, ok := h.afkChannel(ctx)
	if !ok {
		return
	}
	minutes := int(h.Settings.Int(ctx, settings.VoiceAFKTimeoutMinutes, 15))
	h.mu.RLock()
	var rooms []string
	for id := range h.rooms {
		if id != afk.ID {
			rooms = append(rooms, id)
		}
	}
	h.mu.RUnlock()
	for _, room := range rooms {
		for _, uid := range h.sfu.IdleUsers(room, minutes*60) {
			sub, ok := h.subject(uid)
			if !ok || !h.Channels.CanView(sub, afk.ID) || !h.Channels.Can(sub, afk.ID, rbac.Connect) {
				continue
			}
			h.Move(uid, afk.ID)
		}
	}
}

func (h *Hub) afkChannel(ctx context.Context) (store.Channel, bool) {
	if id := h.Settings.String(ctx, settings.VoiceAFKChannelID, ""); id != "" {
		if c, ok := h.Channels.Get(id); ok && c.Kind == store.ChannelVoice {
			return c, true
		}
	}
	return h.Channels.AFKChannel()
}

// AuditVoice records a moderation action.
func (h *Hub) AuditVoice(ctx context.Context, action, targetID string, meta map[string]any) {
	h.Audit.Log(ctx, audit.Event{Action: action, Outcome: audit.Success, TargetType: "user", TargetID: targetID, Metadata: meta})
}
