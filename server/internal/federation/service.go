package federation

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const (
	// loginTTL bounds a browser sign-in from start to callback.
	loginTTL = 10 * time.Minute
	// codeTTL bounds the time between consent and redeeming the code.
	codeTTL = 2 * time.Minute
	// maxSyncUsers caps the user ids checked per sync request.
	maxSyncUsers = 1000
	// reachableWindow: a peer counts as reachable if it answered recently.
	reachableWindow = 3 * time.Minute
	// maxResponseBytes caps answers from other servers.
	maxResponseBytes = 1 << 20
	// syncParallel limits concurrent sync requests.
	syncParallel = 4
)

// Error codes stored in federation_peers.last_error.
const (
	StateNotAdded        = "not_added"
	StateRemoteRemoved   = "remote_removed"
	StateUnreachable     = "unreachable"
	StateInvalidResponse = "invalid_response"
	StateBadSignature    = "bad_signature"
)

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// Options configures the service.
type Options struct {
	Store         *store.Store
	Settings      *settings.Service
	Redis         *redis.Client
	Audit         *audit.Logger
	Auth          *auth.Service
	Log           *slog.Logger
	PublicURL     string
	EncryptionKey []byte
	Version       string
	// HTTPClient overrides the client for requests to other servers.
	HTTPClient *http.Client
}

// Service implements federation for one server.
type Service struct {
	store     *store.Store
	settings  *settings.Service
	rdb       *redis.Client
	audit     *audit.Logger
	auth      *auth.Service
	log       *slog.Logger
	publicURL string
	version   string
	key       ed25519.PrivateKey
	pub       ed25519.PublicKey
	client    *http.Client
	// long is used for requests that move files or many messages.
	long *http.Client
	now  func() time.Time

	mu         sync.RWMutex
	presence   func() (online int, byHome map[string]int)
	onRevoked  func(userIDs []string, reason string)
	channels   ChannelSyncer
	onPeerGone func(ctx context.Context, p *store.FederationPeer)
	onChange   func()
	// moving holds peers whose new address is being checked.
	moving sync.Map
}

// ChannelSyncer exchanges the state of shared channels as part of the
// regular sync (implemented by the shared channel service).
type ChannelSyncer interface {
	// Outgoing returns what this server tells a peer.
	Outgoing(ctx context.Context, p *store.FederationPeer) (*ChannelSync, error)
	// Incoming applies what a peer told this server.
	Incoming(ctx context.Context, p *store.FederationPeer, cs *ChannelSync) error
}

// ChannelSync is the shared channel part of a sync message.
type ChannelSync struct {
	// Offered are the channels the sender shares with the receiver.
	Offered []OfferedChannel `json:"offered"`
	// Subscribed are the receiver's channels the sender has accepted.
	Subscribed []string `json:"subscribed"`
}

// OfferedChannel is a channel one server shares with another.
type OfferedChannel struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Topic *string `json:"topic"`
}

// New creates the service. The signing key is derived from the root key.
func New(o Options) *Service {
	priv := ed25519.NewKeyFromSeed(keys.Derive(o.EncryptionKey, keys.PurposeFederation))
	client := o.HTTPClient
	if client == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = 10 * time.Second
		t.MaxIdleConnsPerHost = 4
		client = &http.Client{
			Timeout:   15 * time.Second,
			Transport: t,
			// Answers come from the configured address only.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return &Service{
		store: o.Store, settings: o.Settings, rdb: o.Redis, audit: o.Audit, auth: o.Auth, log: o.Log,
		publicURL: o.PublicURL, version: o.Version, key: priv, pub: priv.Public().(ed25519.PublicKey),
		client: client, long: longClient(client), now: time.Now,
	}
}

// longClient derives a client for slow requests: no response header
// timeout (the other side may first copy files) and a longer total limit.
func longClient(c *http.Client) *http.Client {
	tr := c.Transport
	if t, ok := tr.(*http.Transport); ok {
		t = t.Clone()
		t.ResponseHeaderTimeout = 0
		tr = t
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Minute, CheckRedirect: c.CheckRedirect}
}

// SetHTTPClient replaces the client for requests to other servers (tests).
func (s *Service) SetHTTPClient(c *http.Client) {
	s.client = c
	s.long = longClient(c)
}

// SetChannelSyncer installs the shared channel part of the sync.
func (s *Service) SetChannelSyncer(c ChannelSyncer) {
	s.mu.Lock()
	s.channels = c
	s.mu.Unlock()
}

// SetOnPeerGone installs a callback for peers that were removed here or
// that removed this server.
func (s *Service) SetOnPeerGone(fn func(ctx context.Context, p *store.FederationPeer)) {
	s.mu.Lock()
	s.onPeerGone = fn
	s.mu.Unlock()
}

// SetOnChange installs a callback for changes of a connection's state
// (activated, removed), which change the availability of shared channels.
func (s *Service) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Service) channelSyncer() ChannelSyncer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.channels
}

func (s *Service) changed() {
	s.mu.RLock()
	fn := s.onChange
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (s *Service) peerGone(ctx context.Context, p *store.FederationPeer) {
	s.mu.RLock()
	fn := s.onPeerGone
	s.mu.RUnlock()
	if fn != nil {
		fn(ctx, p)
	}
	s.changed()
}

// SetPresence installs the source of online counts (the real-time hub):
// visible online users and online users per home server id.
func (s *Service) SetPresence(fn func() (int, map[string]int)) {
	s.mu.Lock()
	s.presence = fn
	s.mu.Unlock()
}

// SetOnRevoked installs a callback for accounts whose sessions were ended
// (to close their WebSocket connections).
func (s *Service) SetOnRevoked(fn func(userIDs []string, reason string)) {
	s.mu.Lock()
	s.onRevoked = fn
	s.mu.Unlock()
}

func (s *Service) online() (int, map[string]int) {
	s.mu.RLock()
	fn := s.presence
	s.mu.RUnlock()
	if fn == nil {
		return 0, map[string]int{}
	}
	return fn()
}

// ServerID returns this server's federation id.
func (s *Service) ServerID(ctx context.Context) (string, error) {
	id := s.settings.String(ctx, settings.FederationServerID, "")
	if !isUUID(id) {
		return "", errors.New("federation: server id missing, run the database migrations")
	}
	return id, nil
}

// Info returns this server's public identity.
func (s *Service) Info(ctx context.Context) (*Info, error) {
	id, err := s.ServerID(ctx)
	if err != nil {
		return nil, err
	}
	return &Info{
		Protocol: Protocol, ServerID: id, Name: CleanName(s.settings.String(ctx, settings.ServerName, "Helium")),
		URL: s.publicURL, PublicKey: EncodeKey(s.pub),
	}, nil
}

// Fingerprint of this server's public key.
func (s *Service) Fingerprint() string { return Fingerprint(s.pub) }

// ---------------------------------------------------------------------------
// Fetching identities
// ---------------------------------------------------------------------------

func (s *Service) fetchInfoOnce(ctx context.Context, base string) (*Info, ed25519.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/federation/info", nil)
	if err != nil {
		return nil, nil, ErrInvalidURL
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		s.log.Info("federation: server not reachable", "url", base, "error", err)
		return nil, nil, ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, ErrInvalidResponse
	}
	var info Info
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&info); err != nil {
		return nil, nil, ErrInvalidResponse
	}
	key, err := ValidateInfo(&info)
	if err != nil {
		return nil, nil, err
	}
	return &info, key, nil
}

// FetchInfo loads a server's identity from the address an administrator
// entered. If the server reports another public address (for example the
// administrator typed an alias), the identity must be served unchanged
// there too, and that address is used.
func (s *Service) FetchInfo(ctx context.Context, rawURL string) (*Info, ed25519.PublicKey, error) {
	base, err := NormalizeURL(rawURL)
	if err != nil {
		return nil, nil, err
	}
	info, key, err := s.fetchInfoOnce(ctx, base)
	if err != nil {
		return nil, nil, err
	}
	canonical, _ := NormalizeURL(info.URL)
	if canonical == base {
		info.URL = base
		return info, key, nil
	}
	again, key2, err := s.fetchInfoOnce(ctx, canonical)
	if err != nil || again.ServerID != info.ServerID || !key.Equal(key2) {
		return nil, nil, ErrURLMismatch
	}
	again.URL = canonical
	return again, key2, nil
}

// ---------------------------------------------------------------------------
// Signed requests to other servers
// ---------------------------------------------------------------------------

// remoteError maps an error code answered by another server.
func remoteError(code string) error {
	switch code {
	case "federation_unknown_server":
		return ErrUnknownServer
	case "federation_untrusted":
		return ErrUntrusted
	case "federation_login_expired":
		return ErrLoginExpired
	case "federation_not_home_user":
		return ErrNotHomeUser
	case "account_disabled", "account_pending", "banned":
		return apperr.ErrAccountDisabled
	}
	return ErrInvalidResponse
}

// call sends a signed POST request to a peer and verifies the signed answer.
func (s *Service) call(ctx context.Context, p *store.FederationPeer, path string, in, out any) error {
	return s.callWith(ctx, s.client, maxResponseBytes, false, p, path, in, out)
}

// Call sends a signed POST request to a peer for shared channels. It allows
// slow answers (the other side may copy files first) and larger bodies.
func (s *Service) Call(ctx context.Context, p *store.FederationPeer, path string, in, out any) error {
	return s.callWith(ctx, s.long, maxChannelResponseBytes, true, p, path, in, out)
}

// maxChannelResponseBytes caps answers with message batches.
const maxChannelResponseBytes = 8 << 20

func (s *Service) newSignedRequest(ctx context.Context, p *store.FederationPeer, path string, in any) (*http.Request, string, error) {
	self, err := s.ServerID(ctx)
	if err != nil {
		return nil, "", err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, "", err
	}
	nonce := keys.RandomToken(18)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, "", ErrInvalidURL
	}
	req.Header = SignRequest(s.key, http.MethodPost, path, self, p.ServerID, body, nonce, s.now())
	req.Header.Set("Content-Type", "application/json")
	return req, nonce, nil
}

// callWith sends a signed request. With passThrough, error answers that are
// not federation errors are returned as they are (for messages to users,
// such as slow mode or a timeout on the other server).
func (s *Service) callWith(ctx context.Context, client *http.Client, limit int64, passThrough bool, p *store.FederationPeer, path string, in, out any) error {
	req, nonce, err := s.newSignedRequest(ctx, p, path, in)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return ErrUnreachable
	}
	if resp.Header.Get(HeaderSignature) == "" {
		// Proxies and old versions answer without a signature.
		if resp.StatusCode >= 500 {
			return ErrUnreachable
		}
		return ErrInvalidResponse
	}
	if err := VerifyResponse(p.PublicKey, resp.StatusCode, nonce, resp.Header, raw, s.now()); err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var prob struct {
			Code       string `json:"code"`
			Detail     string `json:"detail"`
			RetryAfter int    `json:"retry_after"`
		}
		_ = json.Unmarshal(raw, &prob)
		err := remoteError(prob.Code)
		if passThrough && err == ErrInvalidResponse && prob.Code != "" && len(prob.Code) <= 64 && resp.StatusCode < 500 &&
			resp.StatusCode != http.StatusUnauthorized {
			e := &apperr.Error{Status: resp.StatusCode, Code: prob.Code, Message: truncate(prob.Detail, 300)}
			if prob.RetryAfter > 0 && prob.RetryAfter < 86400 {
				e.RetryAfter = time.Duration(prob.RetryAfter) * time.Second
			}
			return e
		}
		return err
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return ErrInvalidResponse
		}
	}
	return nil
}

// ErrFileTooLarge is returned when a downloaded file exceeds the limit.
var ErrFileTooLarge = apperr.New(http.StatusRequestEntityTooLarge, "file_too_large", "The file is too large.")

// Download sends a signed request whose answer is a file and copies the
// file to dst (at most limit bytes). The signature of the answer covers the
// file's SHA-256 hash, which is checked once the file is complete; dst must
// be discarded when an error is returned.
func (s *Service) Download(ctx context.Context, p *store.FederationPeer, path string, in any, limit int64, dst io.Writer) error {
	req, nonce, err := s.newSignedRequest(ctx, p, path, in)
	if err != nil {
		return err
	}
	resp, err := s.long.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err != nil {
			return ErrUnreachable
		}
		if resp.Header.Get(HeaderSignature) == "" {
			return ErrInvalidResponse
		}
		if err := VerifyResponse(p.PublicKey, resp.StatusCode, nonce, resp.Header, raw, s.now()); err != nil {
			return err
		}
		var prob struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &prob)
		if prob.Code == "file_too_large" {
			return ErrFileTooLarge
		}
		if prob.Code == "not_found" {
			return apperr.ErrNotFound
		}
		return remoteError(prob.Code)
	}
	if resp.ContentLength > limit {
		return ErrFileTooLarge
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return ErrUnreachable
	}
	if n > limit {
		return ErrFileTooLarge
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return VerifyResponseDigest(p.PublicKey, http.StatusOK, nonce, resp.Header, sum, s.now())
}

// SignFileResponse returns the signature headers for a file answer.
func (s *Service) SignFileResponse(requestNonce string, sum [32]byte) http.Header {
	return SignResponseDigest(s.key, http.StatusOK, requestNonce, sum, s.now())
}

// ---------------------------------------------------------------------------
// Signed requests from other servers
// ---------------------------------------------------------------------------

// Authenticate verifies a signed request and returns the sending peer. The
// request nonce is returned even on failure (when the headers parse) so
// that the error answer can be signed.
func (s *Service) Authenticate(ctx context.Context, r *http.Request, body []byte) (*store.FederationPeer, string, error) {
	sr, err := ParseRequest(r.Header)
	if err != nil {
		return nil, "", err
	}
	self, err := s.ServerID(ctx)
	if err != nil {
		return nil, sr.Nonce, err
	}
	if sr.Audience != self {
		return nil, sr.Nonce, errInvalidSignature
	}
	p, err := s.store.GetFederationPeerByServerID(ctx, sr.Sender)
	if errors.Is(err, store.ErrNotFound) {
		return nil, sr.Nonce, ErrUnknownServer
	}
	if err != nil {
		return nil, sr.Nonce, err
	}
	if err := sr.Verify(p.PublicKey, r.Method, r.URL.Path, body, s.now()); err != nil {
		return nil, sr.Nonce, err
	}
	fresh, err := s.rdb.SetNX(ctx, "fed:nonce:"+sr.Sender+":"+sr.Nonce, 1, 2*MaxClockSkew+time.Minute).Result()
	if err != nil {
		return nil, sr.Nonce, err
	}
	if !fresh {
		return nil, sr.Nonce, errInvalidSignature
	}
	return p, sr.Nonce, nil
}

// SignResponse returns the signature headers for an answer to a signed
// request.
func (s *Service) SignResponse(status int, requestNonce string, body []byte) http.Header {
	return SignResponse(s.key, status, requestNonce, body, s.now())
}

// ---------------------------------------------------------------------------
// Sync: activation, trust, online counts and revocation
// ---------------------------------------------------------------------------

// SyncRequest is sent to every peer once a minute and after changes.
type SyncRequest struct {
	Name        string `json:"name"`
	TrustsYou   bool   `json:"trusts_you"`
	OnlineUsers int    `json:"online_users"`
	Version     string `json:"version"`
	// UserIDs are users of the receiving server that have sessions on the
	// sending server; the receiver answers which of them may no longer
	// sign in.
	UserIDs []string `json:"user_ids"`
	// Channels is the state of shared channels (missing from versions
	// before shared channels, which then stay as they are).
	Channels *ChannelSync `json:"channels,omitempty"`
	// URL is the sender's public address. After a domain change the
	// receiver follows it (missing from versions before 0.5.0).
	URL string `json:"url,omitempty"`
}

// SyncResponse is the answer to a SyncRequest.
type SyncResponse struct {
	Name            string   `json:"name"`
	TrustsYou       bool     `json:"trusts_you"`
	OnlineUsers     int      `json:"online_users"`
	Version         string   `json:"version"`
	InactiveUserIDs []string `json:"inactive_user_ids"`
	// Channels: see SyncRequest.
	Channels *ChannelSync `json:"channels,omitempty"`
	// URL: see SyncRequest.
	URL string `json:"url,omitempty"`
}

const syncPath = "/api/federation/v1/sync"

// HandleSync answers a sync request from a peer. A verified request from a
// pending peer activates the connection: the sender has added this server
// (it addressed this server's id), and this server's administrator added
// the sender (it is known).
func (s *Service) HandleSync(ctx context.Context, p *store.FederationPeer, req SyncRequest) (*SyncResponse, error) {
	remoteOnline := max(0, req.OnlineUsers)
	remoteVersion := truncate(req.Version, 32)
	wasPending, err := s.store.RecordFederationContact(ctx, p.ID, store.PeerContact{
		Name: CleanName(req.Name), RemoteTrustsUs: req.TrustsYou, OnlineUsers: &remoteOnline, Version: &remoteVersion,
	})
	if err != nil {
		return nil, err
	}
	if wasPending {
		s.peerConnected(ctx, p)
	}
	s.followURL(p, req.URL)
	p.Status = store.PeerActive
	cs := s.channelSyncer()
	if cs != nil && req.Channels != nil {
		if err := cs.Incoming(ctx, p, req.Channels); err != nil {
			s.log.Warn("federation: applying shared channels failed", "peer", p.URL, "error", err)
		}
	}
	var ids []string
	for _, id := range req.UserIDs {
		if len(ids) >= maxSyncUsers {
			break
		}
		if isUUID(id) {
			ids = append(ids, strings.ToLower(id))
		}
	}
	usable, err := s.store.UsableHomeUsers(ctx, ids)
	if err != nil {
		return nil, err
	}
	ok := make(map[string]bool, len(usable))
	for _, id := range usable {
		ok[id] = true
	}
	inactive := []string{}
	for _, id := range ids {
		if !ok[id] {
			inactive = append(inactive, id)
		}
	}
	online, _ := s.online()
	resp := &SyncResponse{
		Name: CleanName(s.settings.String(ctx, settings.ServerName, "Helium")), TrustsYou: p.TrustInbound,
		OnlineUsers: online, Version: s.version, InactiveUserIDs: inactive, URL: s.publicURL,
	}
	if cs != nil {
		if resp.Channels, err = cs.Outgoing(ctx, p); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (s *Service) peerConnected(ctx context.Context, p *store.FederationPeer) {
	s.audit.Log(ctx, audit.Event{Action: "federation.peer.connected", Actor: &audit.Actor{Username: "system"},
		TargetType: "federation_peer", TargetID: p.ID, Metadata: map[string]any{"url": p.URL, "server_id": p.ServerID}})
	s.log.Info("federation: connection active", "peer", p.URL)
	s.changed()
}

// SyncSoon exchanges status with a peer in the background (after a change
// of shared channels).
func (s *Service) SyncSoon(peerID string) { s.syncSoon(peerID) }

// SyncPeer exchanges status with one peer and applies the result.
func (s *Service) SyncPeer(ctx context.Context, p *store.FederationPeer) error {
	accounts, err := s.store.FederatedAccountsWithSessions(ctx, p.ServerID, maxSyncUsers)
	if err != nil {
		return err
	}
	online, _ := s.online()
	req := SyncRequest{
		Name: CleanName(s.settings.String(ctx, settings.ServerName, "Helium")), TrustsYou: p.TrustInbound,
		OnlineUsers: online, Version: s.version, UserIDs: make([]string, len(accounts)), URL: s.publicURL,
	}
	for i, a := range accounts {
		req.UserIDs[i] = a.HomeUserID
	}
	cs := s.channelSyncer()
	if cs != nil && p.Status == store.PeerActive {
		if req.Channels, err = cs.Outgoing(ctx, p); err != nil {
			return err
		}
	}
	var resp SyncResponse
	err = s.call(ctx, p, syncPath, req, &resp)
	switch {
	case errors.Is(err, ErrUnknownServer):
		if p.Status != store.PeerActive {
			return s.store.RecordFederationError(ctx, p.ID, StateNotAdded)
		}
		wasActive, err := s.store.SetFederationPeerPending(ctx, p.ID, StateRemoteRemoved)
		if err != nil || !wasActive {
			return err
		}
		s.audit.Log(ctx, audit.Event{Action: "federation.peer.disconnected", Actor: &audit.Actor{Username: "system"},
			TargetType: "federation_peer", TargetID: p.ID, Metadata: map[string]any{"url": p.URL, "reason": StateRemoteRemoved}})
		s.peerGone(ctx, p)
		return s.revokePeerUsers(ctx, p.ServerID, "federation_untrusted")
	case errors.Is(err, ErrUnreachable):
		return s.store.RecordFederationError(ctx, p.ID, StateUnreachable)
	case errors.Is(err, ErrBadSignature):
		return s.store.RecordFederationError(ctx, p.ID, StateBadSignature)
	case err != nil:
		if _, ok := apperr.As(err); ok {
			return s.store.RecordFederationError(ctx, p.ID, StateInvalidResponse)
		}
		return err
	}
	remoteOnline := max(0, resp.OnlineUsers)
	remoteVersion := truncate(resp.Version, 32)
	wasPending, err := s.store.RecordFederationContact(ctx, p.ID, store.PeerContact{
		Name: CleanName(resp.Name), RemoteTrustsUs: resp.TrustsYou, OnlineUsers: &remoteOnline, Version: &remoteVersion,
	})
	if err != nil {
		return err
	}
	if wasPending {
		s.peerConnected(ctx, p)
	}
	s.followURL(p, resp.URL)
	if cs != nil && resp.Channels != nil {
		active := *p
		active.Status = store.PeerActive
		if err := cs.Incoming(ctx, &active, resp.Channels); err != nil {
			s.log.Warn("federation: applying shared channels failed", "peer", p.URL, "error", err)
		}
	}
	if len(resp.InactiveUserIDs) > 0 {
		inactive := make(map[string]bool, len(resp.InactiveUserIDs))
		for _, id := range resp.InactiveUserIDs {
			inactive[strings.ToLower(id)] = true
		}
		var revoke []string
		for _, a := range accounts {
			if inactive[a.HomeUserID] {
				revoke = append(revoke, a.UserID)
			}
		}
		if len(revoke) > 0 {
			s.audit.Log(ctx, audit.Event{Action: "federation.users.revoked", Actor: &audit.Actor{Username: "system"},
				TargetType: "federation_peer", TargetID: p.ID, Metadata: map[string]any{"users": revoke, "reason": "home_server"}})
			s.revokeUsers(ctx, revoke, "account_disabled")
		}
	}
	return nil
}

// followURL adopts the new address of a peer that changed its domain. The
// identity served there must be the one stored for the peer.
func (s *Service) followURL(p *store.FederationPeer, raw string) {
	if raw == "" {
		return
	}
	u, err := NormalizeURL(raw)
	if err != nil || u == p.URL {
		return
	}
	if _, busy := s.moving.LoadOrStore(p.ID, true); busy {
		return
	}
	peer := *p
	go func() {
		defer s.moving.Delete(peer.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, key, err := s.FetchInfo(ctx, u)
		if err != nil || info.ServerID != peer.ServerID || !key.Equal(ed25519.PublicKey(peer.PublicKey)) {
			s.log.Warn("federation: a peer reports a new address that does not serve its identity", "peer", peer.URL, "new_url", u, "error", err)
			return
		}
		if _, err := s.store.UpdateFederationPeerIdentity(ctx, peer.ID, CleanName(info.Name), info.URL, key); err != nil {
			s.log.Warn("federation: storing the new address failed", "peer", peer.URL, "error", err)
			return
		}
		s.log.Info("federation: peer moved", "from", peer.URL, "to", info.URL)
		s.audit.Log(ctx, audit.Event{Action: "federation.peer.url_changed", Actor: &audit.Actor{Username: "system"},
			TargetType: "federation_peer", TargetID: peer.ID, Metadata: map[string]any{"from": peer.URL, "to": info.URL}})
		s.changed()
	}()
}

// SyncAll syncs with every peer (background job).
func (s *Service) SyncAll(ctx context.Context) error {
	peers, err := s.store.ListFederationPeers(ctx)
	if err != nil || len(peers) == 0 {
		return err
	}
	sem := make(chan struct{}, syncParallel)
	var wg sync.WaitGroup
	for i := range peers {
		p := &peers[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.SyncPeer(ctx, p); err != nil && ctx.Err() == nil {
				s.log.Warn("federation: sync failed", "peer", p.URL, "error", err)
			}
		}()
	}
	wg.Wait()
	return nil
}

// syncSoon syncs one peer in the background (after a local change).
func (s *Service) syncSoon(id string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p, err := s.store.GetFederationPeer(ctx, id)
		if err != nil {
			return
		}
		if err := s.SyncPeer(ctx, p); err != nil {
			s.log.Warn("federation: sync failed", "peer", p.URL, "error", err)
		}
	}()
}

// revokePeerUsers ends all sessions of the accounts of a peer's users.
func (s *Service) revokePeerUsers(ctx context.Context, serverID, reason string) error {
	ids, err := s.store.FederatedUserIDs(ctx, serverID)
	if err != nil || len(ids) == 0 {
		return err
	}
	s.revokeUsers(ctx, ids, reason)
	return nil
}

func (s *Service) revokeUsers(ctx context.Context, ids []string, reason string) {
	for _, id := range ids {
		s.auth.InvalidateUser(ctx, id)
		if _, err := s.auth.RevokeAllSessions(ctx, id, "", "federation"); err != nil {
			s.log.Warn("federation: revoking sessions failed", "user_id", id, "error", err)
		}
	}
	s.mu.RLock()
	fn := s.onRevoked
	s.mu.RUnlock()
	if fn != nil {
		fn(ids, reason)
	}
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}

// ---------------------------------------------------------------------------
// Peer management (administrators)
// ---------------------------------------------------------------------------

// Preview is what an administrator confirms before adding a peer.
type Preview struct {
	ServerID    string `json:"server_id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
}

func (s *Service) checkNew(ctx context.Context, info *Info) error {
	self, err := s.ServerID(ctx)
	if err != nil {
		return err
	}
	if info.ServerID == self || info.URL == s.publicURL {
		return ErrSelf
	}
	if _, err := s.store.GetFederationPeerByServerID(ctx, info.ServerID); err == nil {
		return ErrExists
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// PreviewPeer fetches a server's identity for confirmation.
func (s *Service) PreviewPeer(ctx context.Context, rawURL string) (*Preview, error) {
	info, key, err := s.FetchInfo(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if err := s.checkNew(ctx, info); err != nil {
		return nil, err
	}
	return &Preview{ServerID: info.ServerID, Name: info.Name, URL: info.URL, Fingerprint: Fingerprint(key)}, nil
}

// PeerSettings are the local decisions about a peer.
type PeerSettings struct {
	TrustInbound    bool    `json:"trust_inbound"`
	DefaultRoleID   *string `json:"default_role_id"`
	RequireApproval bool    `json:"require_approval"`
}

// validateRole rejects roles with the administrator permission: users of
// another server never become administrators automatically.
func (s *Service) validateRole(ctx context.Context, id *string) error {
	if id == nil {
		return nil
	}
	if !isUUID(*id) {
		return apperr.Invalid("default_role_id", "The role does not exist.")
	}
	r, err := s.store.GetRole(ctx, strings.ToLower(*id))
	if errors.Is(err, store.ErrNotFound) {
		return apperr.Invalid("default_role_id", "The role does not exist.")
	}
	if err != nil {
		return err
	}
	if rbac.Permissions(r.Permissions)&rbac.Administrator != 0 {
		return apperr.Invalid("default_role_id", "Users of other servers cannot get a role with the Administrator permission automatically.")
	}
	return nil
}

// AddPeer adds a server after the administrator confirmed its fingerprint
// and tries to activate the connection right away.
func (s *Service) AddPeer(ctx context.Context, actorID, rawURL, fingerprint string, ps PeerSettings) (*store.FederationPeer, error) {
	if err := s.validateRole(ctx, ps.DefaultRoleID); err != nil {
		return nil, err
	}
	info, key, err := s.FetchInfo(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if err := s.checkNew(ctx, info); err != nil {
		return nil, err
	}
	if Fingerprint(key) != strings.ToUpper(strings.TrimSpace(fingerprint)) {
		return nil, ErrKeyChanged
	}
	var by *string
	if actorID != "" {
		by = &actorID
	}
	p, err := s.store.CreateFederationPeer(ctx, store.NewFederationPeer{
		ServerID: info.ServerID, URL: info.URL, Name: info.Name, PublicKey: key, TrustInbound: ps.TrustInbound,
		DefaultRoleID: ps.DefaultRoleID, RequireApproval: ps.RequireApproval, CreatedBy: by,
	})
	if errors.Is(err, store.ErrConflict) {
		return nil, ErrExists
	}
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "federation.peer.added", TargetType: "federation_peer", TargetID: p.ID,
		Metadata: map[string]any{"url": p.URL, "server_id": p.ServerID, "fingerprint": Fingerprint(key), "trust_inbound": ps.TrustInbound}})
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.SyncPeer(sctx, p); err != nil {
		s.log.Warn("federation: first sync failed", "peer", p.URL, "error", err)
	}
	return s.store.GetFederationPeer(ctx, p.ID)
}

// UpdatePeer changes the local trust decision and account settings.
// Withdrawing trust ends the sessions of the peer's users immediately.
func (s *Service) UpdatePeer(ctx context.Context, id string, ps PeerSettings) (*store.FederationPeer, error) {
	if err := s.validateRole(ctx, ps.DefaultRoleID); err != nil {
		return nil, err
	}
	old, err := s.store.GetFederationPeer(ctx, id)
	if err != nil {
		return nil, err
	}
	p, err := s.store.UpdateFederationPeerSettings(ctx, id, ps.TrustInbound, ps.DefaultRoleID, ps.RequireApproval)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, audit.Event{Action: "federation.peer.updated", TargetType: "federation_peer", TargetID: id,
		Metadata: map[string]any{"url": p.URL, "trust_inbound": ps.TrustInbound, "require_approval": ps.RequireApproval, "default_role_id": ps.DefaultRoleID}})
	if old.TrustInbound && !ps.TrustInbound {
		if err := s.revokePeerUsers(ctx, p.ServerID, "federation_untrusted"); err != nil {
			return nil, err
		}
	}
	if old.TrustInbound != ps.TrustInbound {
		s.syncSoon(id)
	}
	return p, nil
}

// RefreshResult reports a key check.
type RefreshResult struct {
	Peer        *store.FederationPeer
	KeyChanged  bool
	Fingerprint string
}

// ErrDifferentServer is returned when a peer's address now serves another
// server.
var ErrDifferentServer = apperr.Conflict("federation_different_server", "The address now belongs to a different server. Remove the connection and add the server again.")

// RefreshPeer fetches a peer's identity again (after it changed its name,
// address or key). A changed key is only stored when the administrator
// confirmed the new fingerprint.
func (s *Service) RefreshPeer(ctx context.Context, id, confirmFingerprint string) (*RefreshResult, error) {
	p, err := s.store.GetFederationPeer(ctx, id)
	if err != nil {
		return nil, err
	}
	info, key, err := s.FetchInfo(ctx, p.URL)
	if err != nil {
		return nil, err
	}
	if info.ServerID != p.ServerID {
		return nil, ErrDifferentServer
	}
	fp := Fingerprint(key)
	changed := !key.Equal(ed25519.PublicKey(p.PublicKey))
	if changed && strings.ToUpper(strings.TrimSpace(confirmFingerprint)) != fp {
		return &RefreshResult{Peer: p, KeyChanged: true, Fingerprint: fp}, nil
	}
	updated, err := s.store.UpdateFederationPeerIdentity(ctx, id, info.Name, info.URL, key)
	if errors.Is(err, store.ErrConflict) {
		return nil, ErrExists
	}
	if err != nil {
		return nil, err
	}
	if changed {
		s.audit.Log(ctx, audit.Event{Action: "federation.peer.key_changed", TargetType: "federation_peer", TargetID: id,
			Metadata: map[string]any{"url": updated.URL, "old_fingerprint": Fingerprint(p.PublicKey), "fingerprint": fp}})
	}
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.SyncPeer(sctx, updated); err != nil {
		s.log.Warn("federation: sync failed", "peer", updated.URL, "error", err)
	}
	if updated, err = s.store.GetFederationPeer(ctx, id); err != nil {
		return nil, err
	}
	return &RefreshResult{Peer: updated, KeyChanged: changed, Fingerprint: fp}, nil
}

// RemovePeer deletes a connection and ends the sessions of the peer's
// users. Their accounts stay (and can sign in again if the server is added
// and trusted again).
func (s *Service) RemovePeer(ctx context.Context, id string) error {
	p, err := s.store.GetFederationPeer(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteFederationPeer(ctx, id); err != nil {
		return err
	}
	s.audit.Log(ctx, audit.Event{Action: "federation.peer.removed", TargetType: "federation_peer", TargetID: id,
		Metadata: map[string]any{"url": p.URL, "server_id": p.ServerID}})
	s.peerGone(ctx, p)
	return s.revokePeerUsers(ctx, p.ServerID, "federation_untrusted")
}

// ---------------------------------------------------------------------------
// Views for members
// ---------------------------------------------------------------------------

// Trust directions as seen from this server.
const (
	TrustBoth     = "both"     // users can sign in on either server
	TrustInbound  = "inbound"  // the peer's users can sign in here
	TrustOutbound = "outbound" // users of this server can sign in there
	TrustNone     = "none"
)

// Direction returns the trust direction of a peer.
func Direction(p *store.FederationPeer) string {
	switch {
	case p.TrustInbound && p.RemoteTrustsUs:
		return TrustBoth
	case p.TrustInbound:
		return TrustInbound
	case p.RemoteTrustsUs:
		return TrustOutbound
	}
	return TrustNone
}

// Reachable reports whether a peer answered recently.
func (s *Service) Reachable(p *store.FederationPeer) bool {
	return p.Status == store.PeerActive && p.LastError == nil && p.LastSeenAt != nil && s.now().Sub(*p.LastSeenAt) < reachableWindow
}

// ServerView is a connected server as shown on the dashboard.
type ServerView struct {
	ID          string     `json:"id"`
	ServerID    string     `json:"server_id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Trust       string     `json:"trust"`
	Reachable   bool       `json:"reachable"`
	OnlineUsers *int       `json:"online_users"`
	HereOnline  int        `json:"here_online"`
	LastSeenAt  *time.Time `json:"last_seen_at"`
}

// ConnectedServers lists the active connections for members.
func (s *Service) ConnectedServers(ctx context.Context) ([]ServerView, error) {
	peers, err := s.store.ListFederationPeers(ctx)
	if err != nil {
		return nil, err
	}
	_, here := s.online()
	out := []ServerView{}
	for i := range peers {
		p := &peers[i]
		if p.Status != store.PeerActive {
			continue
		}
		v := ServerView{ID: p.ID, ServerID: p.ServerID, Name: p.Name, URL: p.URL, Trust: Direction(p),
			Reachable: s.Reachable(p), HereOnline: here[p.ServerID], LastSeenAt: p.LastSeenAt}
		if v.Reachable {
			v.OnlineUsers = p.OnlineUsers
		}
		out = append(out, v)
	}
	return out, nil
}

// OnlineByServer returns the online users of each peer's users on this
// server, keyed by server id (for the admin page).
func (s *Service) OnlineByServer() map[string]int {
	_, here := s.online()
	return here
}

// LoginServer is a server whose users may sign in here.
type LoginServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// LoginServers lists the servers offered on the login page.
func (s *Service) LoginServers(ctx context.Context) ([]LoginServer, error) {
	peers, err := s.store.ListFederationPeers(ctx)
	if err != nil {
		return nil, err
	}
	out := []LoginServer{}
	for _, p := range peers {
		if p.Status == store.PeerActive && p.TrustInbound {
			out = append(out, LoginServer{ID: p.ID, Name: p.Name, URL: p.URL})
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Sign-in on this server with an account of a trusted server
// ---------------------------------------------------------------------------

type loginState struct {
	PeerID  string `json:"p"`
	Nonce   string `json:"n"`
	Binding string `json:"b"`
}

// StartLogin begins a sign-in with an account of a trusted peer. It
// returns the peer's consent page and a binding value for a short-lived
// cookie, which ties the callback to this browser.
func (s *Service) StartLogin(ctx context.Context, peerID string) (target, binding string, err error) {
	if !isUUID(peerID) {
		return "", "", ErrUnknownServer
	}
	p, err := s.store.GetFederationPeer(ctx, strings.ToLower(peerID))
	if errors.Is(err, store.ErrNotFound) {
		return "", "", ErrUnknownServer
	}
	if err != nil {
		return "", "", err
	}
	if p.Status != store.PeerActive || !p.TrustInbound {
		return "", "", ErrUntrusted
	}
	self, err := s.ServerID(ctx)
	if err != nil {
		return "", "", err
	}
	state := keys.RandomToken(24)
	ls := loginState{PeerID: p.ID, Nonce: keys.RandomToken(24), Binding: keys.RandomToken(24)}
	b, _ := json.Marshal(ls)
	if err := s.rdb.Set(ctx, "fed:login:"+state, b, loginTTL).Err(); err != nil {
		return "", "", err
	}
	q := url.Values{"server": {self}, "state": {state}, "nonce": {ls.Nonce}}
	return p.URL + "/federation/authorize?" + q.Encode(), ls.Binding, nil
}

// Assertion is the identity a home server vouches for.
type Assertion struct {
	Audience string       `json:"audience"`
	Nonce    string       `json:"nonce"`
	IssuedAt time.Time    `json:"issued_at"`
	MFA      bool         `json:"mfa"`
	User     AssertedUser `json:"user"`
}

// AssertedUser is the profile shared with the other server.
type AssertedUser struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName *string `json:"display_name"`
	Locale      string  `json:"locale"`
}

type tokenRequest struct {
	Code string `json:"code"`
}

const tokenPath = "/api/federation/v1/token"

// FinishLogin validates the callback and redeems the code at the peer.
func (s *Service) FinishLogin(ctx context.Context, state, binding, code string) (*store.FederationPeer, *Assertion, error) {
	if !tokenRe.MatchString(state) || binding == "" {
		return nil, nil, ErrLoginExpired
	}
	raw, err := s.rdb.GetDel(ctx, "fed:login:"+state).Bytes()
	if err != nil {
		return nil, nil, ErrLoginExpired
	}
	var ls loginState
	if err := json.Unmarshal(raw, &ls); err != nil || ls.Binding != binding {
		return nil, nil, ErrLoginExpired
	}
	if code == "" {
		return nil, nil, ErrLoginDenied
	}
	if !tokenRe.MatchString(code) {
		return nil, nil, ErrLoginExpired
	}
	p, err := s.store.GetFederationPeer(ctx, ls.PeerID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, ErrUnknownServer
	}
	if err != nil {
		return nil, nil, err
	}
	if p.Status != store.PeerActive || !p.TrustInbound {
		return nil, nil, ErrUntrusted
	}
	var a Assertion
	if err := s.call(ctx, p, tokenPath, tokenRequest{Code: code}, &a); err != nil {
		return nil, nil, err
	}
	self, err := s.ServerID(ctx)
	if err != nil {
		return nil, nil, err
	}
	if a.Audience != self || a.Nonce != ls.Nonce || !isUUID(a.User.ID) || s.now().Sub(a.IssuedAt) > codeTTL+MaxClockSkew {
		return nil, nil, ErrInvalidResponse
	}
	a.User.ID = strings.ToLower(a.User.ID)
	return p, &a, nil
}

// CancelLogin forgets a sign-in the user cancelled at the peer.
func (s *Service) CancelLogin(ctx context.Context, state, binding string) {
	if !tokenRe.MatchString(state) {
		return
	}
	raw, err := s.rdb.Get(ctx, "fed:login:"+state).Bytes()
	if err != nil {
		return
	}
	var ls loginState
	if json.Unmarshal(raw, &ls) == nil && ls.Binding == binding {
		s.rdb.Del(ctx, "fed:login:"+state)
	}
}

var usernameClean = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// Account returns the local account of an asserted user, creating it on
// the first sign-in with the peer's default role (and pending approval if
// the peer requires it).
func (s *Service) Account(ctx context.Context, p *store.FederationPeer, a *Assertion, client auth.Client) (*store.User, bool, error) {
	u, err := s.store.GetUserByHome(ctx, p.ServerID, a.User.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}
	if err == nil && u.AccountStatus != store.StatusRemote {
		return u, false, nil
	}
	roleID, err := s.defaultRole(ctx, p)
	if err != nil {
		return nil, false, err
	}
	status := store.StatusActive
	if p.RequireApproval {
		status = store.StatusPendingApproval
	}
	if u != nil {
		// Known from shared channels: the first sign-in makes it a regular
		// account of a federated user.
		activated, err := s.store.ActivateRemoteUser(ctx, u.ID, status, roleID)
		if err != nil {
			return nil, false, err
		}
		s.audit.Log(ctx, audit.Event{Action: "federation.user_created",
			Actor:      &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent},
			TargetType: "user", TargetID: u.ID,
			Metadata: map[string]any{"peer_id": p.ID, "home_server": p.URL, "home_user_id": a.User.ID, "home_username": a.User.Username,
				"status": status, "known_from_shared_channels": true}})
		return activated, true, nil
	}
	display, _ := auth.ValidateDisplayName(derefString(a.User.DisplayName))
	locale := a.User.Locale
	if locale != "de" {
		locale = "en"
	}
	base := usernameClean.ReplaceAllString(a.User.Username, "")
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 3 {
		base = "user"
	}
	homeServer, homeUser := p.ServerID, a.User.ID
	var created *store.User
	for attempt := 0; attempt < 5 && created == nil; attempt++ {
		name, err := s.freeUsername(ctx, base)
		if err != nil {
			return nil, false, err
		}
		err = s.store.InTx(ctx, func(tx *store.Store) error {
			nu, err := tx.CreateUser(ctx, store.NewUser{
				Username: name, DisplayName: display, AccountStatus: status, Locale: locale,
				HomeServerID: &homeServer, HomeUserID: &homeUser,
			})
			if err != nil {
				return err
			}
			if err := tx.AddUserRole(ctx, nu.ID, roleID, nil); err != nil {
				return err
			}
			created = nu
			return nil
		})
		if errors.Is(err, store.ErrConflict) {
			// Another sign-in of the same user, or the name was just taken.
			if u, gerr := s.store.GetUserByHome(ctx, p.ServerID, a.User.ID); gerr == nil {
				return u, false, nil
			}
			created = nil
			continue
		}
		if err != nil {
			return nil, false, err
		}
	}
	if created == nil {
		return nil, false, apperr.Conflict("username_taken", "No free user name was found.")
	}
	s.audit.Log(ctx, audit.Event{Action: "federation.user_created",
		Actor:      &audit.Actor{UserID: created.ID, Username: created.Username, IP: client.IP, UserAgent: client.UserAgent},
		TargetType: "user", TargetID: created.ID,
		Metadata: map[string]any{"peer_id": p.ID, "home_server": p.URL, "home_user_id": a.User.ID, "home_username": a.User.Username, "status": status}})
	return created, true, nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Service) defaultRole(ctx context.Context, p *store.FederationPeer) (string, error) {
	if p.DefaultRoleID != nil {
		r, err := s.store.GetRole(ctx, *p.DefaultRoleID)
		if err == nil && rbac.Permissions(r.Permissions)&rbac.Administrator == 0 {
			return r.ID, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
	}
	r, err := s.store.GetRoleBySystemKey(ctx, "user")
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

func (s *Service) freeUsername(ctx context.Context, base string) (string, error) {
	candidate := base
	for i := 2; i < 1000; i++ {
		_, err := s.store.GetUserByLogin(ctx, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s%d", base, i)
	}
	return base + strings.ToLower(keys.RandomToken(3)), nil
}

// ---------------------------------------------------------------------------
// Consent on the home server
// ---------------------------------------------------------------------------

type codeData struct {
	UserID   string `json:"u"`
	Audience string `json:"a"`
	Nonce    string `json:"n"`
	MFA      bool   `json:"m"`
}

func codeKey(code string) string { return "fed:code:" + hex.EncodeToString(keys.SHA256(code)) }

// AuthorizeTarget returns the connected server a user is asked to sign in
// to.
func (s *Service) AuthorizeTarget(ctx context.Context, serverID string) (*store.FederationPeer, error) {
	if !isUUID(serverID) {
		return nil, ErrUnknownServer
	}
	p, err := s.store.GetFederationPeerByServerID(ctx, strings.ToLower(serverID))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnknownServer
	}
	if err != nil {
		return nil, err
	}
	if p.Status != store.PeerActive {
		return nil, ErrUnknownServer
	}
	return p, nil
}

// CheckHomeUser rejects users who cannot sign in elsewhere: guests, bots
// and accounts of other servers' users (trust is not transitive).
func CheckHomeUser(u *store.User) error {
	if u.HomeServerID != nil || u.IsGuest || u.IsBot {
		return ErrNotHomeUser
	}
	return nil
}

// Authorize issues a one-time code for a signed-in user who agreed to sign
// in on a peer, and returns the peer's callback URL.
func (s *Service) Authorize(ctx context.Context, u *store.User, mfaVerified bool, serverID, state, nonce string, client auth.Client) (string, error) {
	if err := CheckHomeUser(u); err != nil {
		return "", err
	}
	if !tokenRe.MatchString(state) || !tokenRe.MatchString(nonce) {
		return "", ErrLoginExpired
	}
	p, err := s.AuthorizeTarget(ctx, serverID)
	if err != nil {
		return "", err
	}
	code := keys.RandomToken(32)
	b, _ := json.Marshal(codeData{UserID: u.ID, Audience: p.ServerID, Nonce: nonce, MFA: mfaVerified})
	if err := s.rdb.Set(ctx, codeKey(code), b, codeTTL).Err(); err != nil {
		return "", err
	}
	s.audit.Log(ctx, audit.Event{Action: "federation.login.authorized",
		Actor:      &audit.Actor{UserID: u.ID, Username: u.Username, IP: client.IP, UserAgent: client.UserAgent},
		TargetType: "federation_peer", TargetID: p.ID, Metadata: map[string]any{"url": p.URL}})
	q := url.Values{"code": {code}, "state": {state}}
	return p.URL + "/api/auth/federation/callback?" + q.Encode(), nil
}

// CancelURL sends the browser back to the peer when the user declines.
func CancelURL(p *store.FederationPeer, state string) string {
	q := url.Values{"error": {"access_denied"}, "state": {state}}
	return p.URL + "/api/auth/federation/callback?" + q.Encode()
}

// Redeem exchanges a code for the user's identity (signed request from the
// peer that received the code).
func (s *Service) Redeem(ctx context.Context, p *store.FederationPeer, code string) (*Assertion, error) {
	if p.Status != store.PeerActive {
		return nil, ErrUnknownServer
	}
	if !tokenRe.MatchString(code) {
		return nil, ErrLoginExpired
	}
	raw, err := s.rdb.GetDel(ctx, codeKey(code)).Bytes()
	if err != nil {
		return nil, ErrLoginExpired
	}
	var cd codeData
	if err := json.Unmarshal(raw, &cd); err != nil || cd.Audience != p.ServerID {
		return nil, ErrLoginExpired
	}
	usable, err := s.store.UsableHomeUsers(ctx, []string{cd.UserID})
	if err != nil {
		return nil, err
	}
	if len(usable) != 1 {
		return nil, apperr.ErrAccountDisabled
	}
	u, err := s.store.GetUser(ctx, cd.UserID)
	if err != nil {
		return nil, err
	}
	return &Assertion{
		Audience: p.ServerID, Nonce: cd.Nonce, IssuedAt: s.now().UTC(), MFA: cd.MFA,
		User: AssertedUser{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Locale: u.Locale},
	}, nil
}

// FreeUsername returns base or base with a number that no account uses.
func (s *Service) FreeUsername(ctx context.Context, base string) (string, error) {
	return s.freeUsername(ctx, base)
}

// UsernameBase turns a user name of another server into a valid local
// one (at most max characters).
func UsernameBase(name string, max int) string {
	base := usernameClean.ReplaceAllString(name, "")
	if len(base) > max {
		base = base[:max]
	}
	if len(base) < 3 {
		base = "user"
	}
	return base
}

// Peer returns the connection with a server id, if any.
func (s *Service) Peer(ctx context.Context, serverID string) (*store.FederationPeer, error) {
	if !isUUID(serverID) {
		return nil, ErrUnknownServer
	}
	p, err := s.store.GetFederationPeerByServerID(ctx, strings.ToLower(serverID))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnknownServer
	}
	return p, err
}

// IsUUID reports whether s is a UUID in text form.
func IsUUID(s string) bool { return isUUID(s) }
