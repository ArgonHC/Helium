package realtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const ringTimeout = 45 * time.Second

// call is a ringing or active peer-to-peer call. Media flows directly
// between the browsers (or through TURN); the server only relays signaling.
type call struct {
	id       string
	dmID     string
	callerID string
	calleeID string
	video    bool
	started  time.Time
	answered time.Time

	callerConn *Conn
	calleeConn *Conn // set when accepted
	timer      *time.Timer
	ended      bool
}

func (c *call) peer(conn *Conn) *Conn {
	switch conn {
	case c.callerConn:
		return c.calleeConn
	case c.calleeConn:
		return c.callerConn
	}
	return nil
}

var (
	ErrCallNotFound = apperr.NotFound("call_not_found", "The call does not exist or has ended.")
	ErrBusy         = apperr.Conflict("busy", "The user is busy.")
	ErrUnavailable  = apperr.Forbidden("call_unavailable", "This user cannot be called.")
)

func (h *Hub) inCallLocked(userID string) bool {
	for _, c := range h.calls {
		if !c.ended && (c.callerID == userID || c.calleeID == userID) {
			return true
		}
	}
	return false
}

type inviteRequest struct {
	UserID string `json:"user_id"`
	Video  bool   `json:"video"`
}

func (h *Hub) callInvite(c *Conn, req inviteRequest) (any, error) {
	ctx := c.ctx
	if ok, retry, err := h.Limiter.Allow(ctx, "call:"+c.userID, ratelimit.CallInvite); err == nil && !ok {
		return nil, apperr.RateLimited(retry)
	}
	sub, ok := h.subject(c.userID)
	if !ok || !sub.Base().Has(rbac.P2PCalls) || req.UserID == c.userID {
		return nil, ErrUnavailable
	}
	calleeSub, online := h.subject(req.UserID)
	if !online {
		// Record a missed call so the callee sees it.
		if _, err := h.Store.GetUser(ctx, req.UserID); err != nil {
			return nil, apperr.ErrNotFound
		}
		dm, _, err := h.Store.GetOrCreateDM(ctx, c.userID, req.UserID)
		if err != nil {
			return nil, err
		}
		id, err := h.Store.CreateCall(ctx, dm.ID, c.userID, req.UserID, req.Video)
		if err != nil {
			return nil, err
		}
		_ = h.Store.EndCall(ctx, id, "missed", "offline", nil)
		h.callMessage(dm.ID, c.userID, id, "missed", req.Video, 0)
		h.notifyMissed(c.userID, req.UserID, dm.ID)
		return nil, apperr.New(410, "user_offline", "The user is offline.")
	}
	if !calleeSub.Base().Has(rbac.P2PCalls) {
		return nil, ErrUnavailable
	}
	dm, _, err := h.Store.GetOrCreateDM(ctx, c.userID, req.UserID)
	if err != nil {
		return nil, err
	}

	h.mu.Lock()
	if h.inCallLocked(c.userID) || h.inCallLocked(req.UserID) {
		h.mu.Unlock()
		return nil, ErrBusy
	}
	cl := &call{dmID: dm.ID, callerID: c.userID, calleeID: req.UserID, video: req.Video, started: time.Now(), callerConn: c}
	cl.id = "pending"
	h.calls[cl.id+c.userID] = cl // reserve the slot while the row is written
	h.mu.Unlock()

	id, err := h.Store.CreateCall(ctx, dm.ID, c.userID, req.UserID, req.Video)
	h.mu.Lock()
	delete(h.calls, "pending"+c.userID)
	if err != nil {
		h.mu.Unlock()
		return nil, err
	}
	cl.id = id
	h.calls[id] = cl
	cl.timer = time.AfterFunc(ringTimeout, func() { h.endCall(id, nil, "missed", "timeout") })
	h.mu.Unlock()

	callerICE, _ := h.TURN.Credentials(c.userID)
	calleeICE, _ := h.TURN.Credentials(req.UserID)
	h.PublishUsers([]string{req.UserID}, "call.incoming", map[string]any{
		"call_id": id, "from": c.userID, "dm_id": dm.ID, "video": req.Video, "ice_servers": calleeICE,
		"expires_in_ms": ringTimeout.Milliseconds(),
	})
	return map[string]any{"call_id": id, "dm_id": dm.ID, "ice_servers": callerICE}, nil
}

func (h *Hub) callAccept(c *Conn, id string) (any, error) {
	h.mu.Lock()
	cl := h.calls[id]
	if cl == nil || cl.ended || cl.calleeID != c.userID || cl.calleeConn != nil {
		h.mu.Unlock()
		return nil, ErrCallNotFound
	}
	cl.calleeConn = c
	cl.answered = time.Now()
	if cl.timer != nil {
		cl.timer.Stop()
	}
	caller := cl.callerConn
	var others []*Conn
	if st := h.users[c.userID]; st != nil {
		for o := range st.conns {
			if o != c {
				others = append(others, o)
			}
		}
	}
	h.mu.Unlock()
	_ = h.Store.AnswerCall(c.ctx, id)
	caller.send("call.accepted", map[string]string{"call_id": id})
	for _, o := range others {
		o.send("call.ended", map[string]string{"call_id": id, "reason": "answered_elsewhere"})
	}
	return map[string]string{"call_id": id}, nil
}

func (h *Hub) callDecline(c *Conn, id string) error {
	h.mu.RLock()
	cl := h.calls[id]
	ok := cl != nil && !cl.ended && cl.calleeID == c.userID && cl.calleeConn == nil
	h.mu.RUnlock()
	if !ok {
		return ErrCallNotFound
	}
	h.endCall(id, c, "declined", "declined")
	return nil
}

func (h *Hub) callHangup(c *Conn, id, transport string) error {
	h.mu.RLock()
	cl := h.calls[id]
	ok := cl != nil && !cl.ended && (cl.callerConn == c || cl.calleeConn == c)
	h.mu.RUnlock()
	if !ok {
		return ErrCallNotFound
	}
	h.mu.Lock()
	ringing := cl.calleeConn == nil
	h.mu.Unlock()
	var t *string
	if transport == "p2p" || transport == "relay" {
		t = &transport
	}
	if ringing {
		h.endCallWith(id, c, "missed", "cancelled", t)
	} else {
		h.endCallWith(id, c, "ended", "hangup", t)
	}
	return nil
}

// callSignal relays an SDP or ICE message to the other party.
func (h *Hub) callSignal(c *Conn, id string, data json.RawMessage) error {
	if len(data) > 64<<10 {
		return apperr.Invalid("data", "The message is too large.")
	}
	h.mu.RLock()
	cl := h.calls[id]
	var to *Conn
	if cl != nil && !cl.ended {
		to = cl.peer(c)
	}
	h.mu.RUnlock()
	if to == nil {
		return ErrCallNotFound
	}
	to.send("call.signal", map[string]any{"call_id": id, "from": c.userID, "data": rawJSON(data)})
	return nil
}

func (h *Hub) endCall(id string, by *Conn, status, reason string) {
	h.endCallWith(id, by, status, reason, nil)
}

// endCallWith finishes a call, notifies both sides and posts a call notice
// into the DM.
func (h *Hub) endCallWith(id string, by *Conn, status, reason string, transport *string) {
	h.mu.Lock()
	cl := h.calls[id]
	if cl == nil || cl.ended {
		h.mu.Unlock()
		return
	}
	cl.ended = true
	if cl.timer != nil {
		cl.timer.Stop()
	}
	delete(h.calls, id)
	h.mu.Unlock()

	ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
	defer cancel()
	_ = h.Store.EndCall(ctx, id, status, reason, transport)
	ev := map[string]string{"call_id": id, "reason": reason, "status": status}
	h.PublishUsers([]string{cl.callerID, cl.calleeID}, "call.ended", ev)
	duration := 0
	if !cl.answered.IsZero() {
		duration = int(time.Since(cl.answered).Seconds())
	}
	h.callMessage(cl.dmID, cl.callerID, id, status, cl.video, duration)
	if status == "missed" && reason == "timeout" {
		h.notifyMissed(cl.callerID, cl.calleeID, cl.dmID)
	}
}

// endCallsOf ends the calls a closing connection takes part in.
func (h *Hub) endCallsOf(c *Conn) {
	h.mu.RLock()
	var ids []string
	var ringing []bool
	for id, cl := range h.calls {
		if cl.callerConn == c || cl.calleeConn == c {
			ids = append(ids, id)
			ringing = append(ringing, cl.calleeConn == nil)
		}
	}
	h.mu.RUnlock()
	for i, id := range ids {
		if ringing[i] {
			h.endCall(id, c, "missed", "cancelled")
		} else {
			h.endCall(id, c, "ended", "disconnected")
		}
	}
}

func (h *Hub) callMessage(dmID, callerID, callID, status string, video bool, duration int) {
	body, _ := json.Marshal(map[string]any{"call_id": callID, "status": status, "video": video, "duration_s": duration})
	ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
	defer cancel()
	author := callerID
	if _, err := h.Chat.SystemMessage(ctx, store.Target{DMID: dmID}, "call", string(body), &author); err != nil {
		h.Log.Error("call message", "error", err)
	}
}

func (h *Hub) notifyMissed(callerID, calleeID, dmID string) {
	if h.Notifier == nil {
		return
	}
	name := "Someone"
	if u, err := h.Store.GetUser(h.ctx, callerID); err == nil {
		name = u.Name()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		h.Notifier.Notify(ctx, []string{calleeID}, chat.Notification{
			Title: name, Body: "Missed call", URL: "/dms/" + dmID, Tag: "call:" + dmID, Kind: "missed_call",
			Target: store.Target{DMID: dmID},
		})
	}()
}
