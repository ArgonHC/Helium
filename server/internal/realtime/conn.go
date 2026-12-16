package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
)

// incoming is a client frame.
type incoming struct {
	T  string          `json:"t"`
	ID string          `json:"id,omitempty"`
	D  json.RawMessage `json:"d,omitempty"`
}

// outgoing is a server frame. Replies carry the id of the request.
type outgoing struct {
	T   string `json:"t"`
	ID  string `json:"id,omitempty"`
	D   any    `json:"d,omitempty"`
	Seq uint64 `json:"seq,omitempty"`
}

type errorBody struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

// replyThen is returned by handlers that must act after their reply was
// queued (for example sending the first SDP offer after the join reply).
type replyThen struct {
	data any
	then func()
}

// Conn is one authenticated WebSocket connection.
type Conn struct {
	hub       *Hub
	ws        *websocket.Conn
	userID    string
	sessionID string
	ip        string
	userAgent string

	out       chan []byte
	closeOnce sync.Once
	done      chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc

	mu        sync.Mutex
	tokenExp  time.Time
	idle      bool
	closeCode websocket.StatusCode
	closeWhy  string

	seq atomic.Uint64
}

// ServeHTTP upgrades the request and runs the connection.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := r.RemoteAddr
	if h.ClientIP != nil {
		ip = h.ClientIP(r)
	}
	if ok, _, err := h.Limiter.Allow(r.Context(), "ws:"+ip, ratelimit.WSConnect); err == nil && !ok {
		http.Error(w, "too many connections", http.StatusTooManyRequests)
		return
	}
	// The HTTP server's read/write timeouts would otherwise apply to the
	// hijacked connection; liveness is checked with pings instead.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{Subprotocol},
		OriginPatterns: h.Origins,
	})
	if err != nil {
		return
	}
	if ws.Subprotocol() != Subprotocol {
		ws.Close(websocket.StatusPolicyViolation, "unsupported subprotocol")
		return
	}
	ws.SetReadLimit(maxFrameBytes)
	ctx, cancel := context.WithCancel(h.ctx)
	c := &Conn{
		hub: h, ws: ws, ip: ip, userAgent: r.UserAgent(), out: make(chan []byte, sendBuffer),
		done: make(chan struct{}), ctx: ctx, cancel: cancel,
	}
	c.run()
}

func (c *Conn) run() {
	defer c.cancel()
	p, err := c.authenticate()
	if err != nil {
		code := websocket.StatusCode(CloseAuthFailed)
		if errors.Is(err, context.DeadlineExceeded) {
			code = CloseAuthTimeout
		}
		c.ws.Close(code, "authentication failed")
		return
	}
	c.userID, c.sessionID = p.UserID, p.SessionID
	c.tokenExp = p.ExpiresAt

	u, sub, err := c.hub.loadSubject(c.ctx, p.UserID)
	if err != nil {
		c.ws.Close(CloseAuthFailed, "authentication failed")
		return
	}
	go c.writeLoop()
	c.hub.register(c, u, sub)
	defer c.hub.unregister(c)

	ready, err := c.hub.readyPayload(c.ctx, c, u, sub)
	if err != nil {
		c.hub.Log.Error("ready payload", "error", err)
		c.closeWith(websocket.StatusInternalError, "internal error")
		return
	}
	c.send("ready", ready)
	go c.heartbeat()
	c.readLoop()
}

// authenticate waits for {"t":"auth","d":{"token":"..."}}.
func (c *Conn) authenticate() (*auth.Principal, error) {
	ctx, cancel := context.WithTimeout(c.ctx, authTimeout)
	defer cancel()
	typ, data, err := c.ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageText {
		return nil, errors.New("binary frame")
	}
	var msg incoming
	var body struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(data, &msg) != nil || msg.T != "auth" || json.Unmarshal(msg.D, &body) != nil || body.Token == "" {
		return nil, errors.New("expected auth")
	}
	p, err := c.hub.Auth.Authenticate(ctx, body.Token)
	if err != nil {
		return nil, err
	}
	if p.MFAEnrollment {
		return nil, apperr.ErrMFAEnrollment
	}
	return p, nil
}

func (c *Conn) readLoop() {
	for {
		typ, data, err := c.ws.Read(c.ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			c.closeWith(CloseProtocol, "text frames only")
			return
		}
		if ok, _, err := c.hub.Limiter.Allow(c.ctx, "wsmsg:"+c.userID, ratelimit.WSMessage); err == nil && !ok {
			c.closeWith(CloseRateLimited, "rate limited")
			return
		}
		var msg incoming
		if err := json.Unmarshal(data, &msg); err != nil || msg.T == "" {
			c.closeWith(CloseProtocol, "invalid frame")
			return
		}
		if c.expired() {
			c.closeWith(CloseTokenExpired, "token expired")
			return
		}
		res, err := c.hub.dispatch(c, msg)
		if msg.ID == "" {
			if err != nil {
				c.sendError("", err)
			}
			if t, ok := res.(replyThen); ok {
				t.then()
			}
			continue
		}
		if err != nil {
			c.sendError(msg.ID, err)
			continue
		}
		if t, ok := res.(replyThen); ok {
			c.reply(msg.ID, t.data)
			t.then()
			continue
		}
		c.reply(msg.ID, res)
	}
}

func (c *Conn) expired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.tokenExp.IsZero() && time.Now().After(c.tokenExp.Add(tokenGrace))
}

// heartbeat pings the client and enforces token expiry.
func (c *Conn) heartbeat() {
	t := time.NewTicker(heartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-c.ctx.Done():
			return
		case <-t.C:
			if c.expired() {
				c.closeWith(CloseTokenExpired, "token expired")
				return
			}
			ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
			err := c.ws.Ping(ctx)
			cancel()
			if err != nil {
				c.closeWith(websocket.StatusGoingAway, "ping timeout")
				return
			}
		}
	}
}

func (c *Conn) writeLoop() {
	for {
		select {
		case <-c.done:
			c.mu.Lock()
			code, why := c.closeCode, c.closeWhy
			c.mu.Unlock()
			// Flush what is queued (for example session.revoked) first.
		flush:
			for {
				select {
				case msg := <-c.out:
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					err := c.ws.Write(ctx, websocket.MessageText, msg)
					cancel()
					if err != nil {
						break flush
					}
				default:
					break flush
				}
			}
			c.ws.Close(code, why)
			c.cancel()
			return
		case msg := <-c.out:
			ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
			err := c.ws.Write(ctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				c.closeWith(websocket.StatusGoingAway, "write failed")
			}
		case <-c.ctx.Done():
			c.closeOnce.Do(func() { close(c.done) })
			c.ws.CloseNow()
			return
		}
	}
}

// enqueue queues a frame; a client that cannot keep up is disconnected.
func (c *Conn) enqueue(msg []byte) {
	select {
	case <-c.done:
		return
	default:
	}
	select {
	case c.out <- msg:
	default:
		go c.closeWith(CloseSlowConsumer, "too slow")
	}
}

func (c *Conn) send(typ string, data any) {
	b, err := json.Marshal(outgoing{T: typ, D: data, Seq: c.seq.Add(1)})
	if err != nil {
		c.hub.Log.Error("encode frame", "type", typ, "error", err)
		return
	}
	c.enqueue(b)
}

func (c *Conn) reply(id string, data any) {
	if data == nil {
		data = struct{}{}
	}
	b, err := json.Marshal(outgoing{T: "ack", ID: id, D: data})
	if err != nil {
		c.hub.Log.Error("encode reply", "error", err)
		return
	}
	c.enqueue(b)
}

func (c *Conn) sendError(id string, err error) {
	e, ok := apperr.As(err)
	if !ok {
		c.hub.Log.Error("websocket request failed", "error", err, "user", c.userID)
		e = apperr.New(http.StatusInternalServerError, "internal_error", "An internal error occurred.")
	}
	body := errorBody{Code: e.Code, Message: e.Message}
	if e.RetryAfter > 0 {
		body.RetryAfter = int(e.RetryAfter.Seconds()) + 1
	}
	b, _ := json.Marshal(outgoing{T: "error", ID: id, D: body})
	c.enqueue(b)
}

// closeWith closes the connection after flushing queued frames.
func (c *Conn) closeWith(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closeCode, c.closeWhy = code, reason
		c.mu.Unlock()
		close(c.done)
	})
}

// actor builds a chat actor from the cached subject.
func (c *Conn) actor() (chat.Actor, bool) {
	c.hub.mu.RLock()
	defer c.hub.mu.RUnlock()
	st, ok := c.hub.users[c.userID]
	if !ok {
		return chat.Actor{}, false
	}
	return chat.Actor{Subject: st.subject, Name: st.user.Name()}, true
}

// auditCtx returns a context carrying the connection's audit actor.
func (c *Conn) auditCtx(ctx context.Context) context.Context {
	c.hub.mu.RLock()
	name := ""
	if st, ok := c.hub.users[c.userID]; ok {
		name = st.user.Username
	}
	c.hub.mu.RUnlock()
	return audit.WithActor(ctx, audit.Actor{UserID: c.userID, Username: name, UserAgent: c.userAgent})
}
