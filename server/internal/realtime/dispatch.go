package realtime

import (
	"encoding/json"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// rawJSON embeds already encoded JSON in an outgoing frame.
type rawJSON []byte

func (r rawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	if !json.Valid(r) {
		return []byte("null"), nil
	}
	return r, nil
}

var errBadPayload = apperr.BadRequest("invalid_payload", "The message payload is invalid.")

func bind(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return errBadPayload
	}
	return nil
}

// dispatch handles one client request and returns the reply payload.
func (h *Hub) dispatch(c *Conn, msg incoming) (any, error) {
	switch msg.T {
	case "ping":
		return map[string]int64{"ts": time.Now().UnixMilli()}, nil

	case "auth.refresh":
		var req struct {
			Token string `json:"token"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		p, err := h.Auth.Authenticate(c.ctx, req.Token)
		if err != nil || p.UserID != c.userID || p.SessionID != c.sessionID {
			c.closeWith(CloseAuthFailed, "authentication failed")
			return nil, apperr.ErrSessionInvalid
		}
		c.mu.Lock()
		c.tokenExp = p.ExpiresAt
		c.mu.Unlock()
		return map[string]any{"expires_at": p.ExpiresAt}, nil

	case "presence.idle":
		var req struct {
			Idle bool `json:"idle"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.idle = req.Idle
		c.mu.Unlock()
		h.updatePresence(c.userID)
		return nil, nil

	case "typing":
		var req struct {
			ChannelID string `json:"channel_id"`
			DMID      string `json:"dm_id"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.typingStart(c, store.Target{ChannelID: req.ChannelID, DMID: req.DMID})

	case "voice.join":
		var req joinRequest
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return h.joinVoice(c, req)

	case "voice.leave":
		if _, _, err := h.voiceOf(c); err != nil {
			return nil, err
		}
		h.leaveVoice(c.userID, "left")
		return nil, nil

	case "voice.state":
		var req struct {
			SelfMute bool `json:"self_mute"`
			SelfDeaf bool `json:"self_deaf"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.setSelfState(c, req.SelfMute, req.SelfDeaf)

	case "voice.activity":
		if _, p, err := h.voiceOf(c); err == nil {
			p.MarkActive()
		}
		return nil, nil

	case "rtc.publish":
		var req publishRequest
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return h.publish(c, req)

	case "rtc.answer":
		var req struct {
			SDP string `json:"sdp"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.subscribeAnswer(c, req.SDP)

	case "rtc.candidate":
		var req struct {
			Target    string                  `json:"target"`
			Candidate webrtc.ICECandidateInit `json:"candidate"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.addCandidate(c, req.Target, req.Candidate)

	case "video.subscribe":
		var req struct {
			UserID  string `json:"user_id"`
			Kind    string `json:"kind"`
			Quality string `json:"quality"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.videoSubscribe(c, req.UserID, req.Kind, req.Quality)

	case "video.unsubscribe":
		var req struct {
			UserID string `json:"user_id"`
			Kind   string `json:"kind"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.videoUnsubscribe(c, req.UserID, req.Kind)

	case "e2ee.relay":
		var req struct {
			To   string          `json:"to"`
			Data json.RawMessage `json:"data"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.e2eeRelay(c, req.To, req.Data)

	case "call.invite":
		var req inviteRequest
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return h.callInvite(c, req)

	case "call.accept", "call.decline", "call.hangup":
		var req struct {
			CallID    string `json:"call_id"`
			Transport string `json:"transport"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		switch msg.T {
		case "call.accept":
			return h.callAccept(c, req.CallID)
		case "call.decline":
			return nil, h.callDecline(c, req.CallID)
		default:
			return nil, h.callHangup(c, req.CallID, req.Transport)
		}

	case "call.signal":
		var req struct {
			CallID string          `json:"call_id"`
			Data   json.RawMessage `json:"data"`
		}
		if err := bind(msg.D, &req); err != nil {
			return nil, err
		}
		return nil, h.callSignal(c, req.CallID, req.Data)
	}
	return nil, apperr.BadRequest("unknown_type", "Unknown message type.")
}

// typingStart broadcasts a typing indicator, at most every 3 seconds per
// user and conversation.
func (h *Hub) typingStart(c *Conn, t store.Target) error {
	if (t.ChannelID == "") == (t.DMID == "") {
		return errBadPayload
	}
	var recipients []string
	if t.ChannelID != "" {
		sub, ok := h.subject(c.userID)
		if !ok || !h.Channels.CanView(sub, t.ChannelID) || !h.Channels.Can(sub, t.ChannelID, rbac.SendMessages) {
			return apperr.ErrNotFound
		}
	} else {
		d, err := h.Store.GetDM(c.ctx, t.DMID)
		if err != nil || !d.Has(c.userID) {
			return apperr.ErrNotFound
		}
		recipients = []string{d.Other(c.userID)}
	}
	key := c.userID + "|" + t.ChannelID + t.DMID
	now := time.Now()
	h.mu.Lock()
	if last, ok := h.typing[key]; ok && now.Sub(last) < typingThrottle {
		h.mu.Unlock()
		return nil
	}
	h.typing[key] = now
	h.mu.Unlock()
	ev := map[string]any{"user_id": c.userID}
	if t.ChannelID != "" {
		ev["channel_id"] = t.ChannelID
		h.publishChannelExcept(t.ChannelID, c.userID, "typing.start", ev)
	} else {
		ev["dm_id"] = t.DMID
		h.PublishUsers(recipients, "typing.start", ev)
	}
	return nil
}

func (h *Hub) publishChannelExcept(channelID, except, typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for uid, st := range h.users {
		if uid == except || !h.Channels.CanView(st.subject, channelID) {
			continue
		}
		for c := range st.conns {
			c.enqueue(msg)
		}
	}
}
