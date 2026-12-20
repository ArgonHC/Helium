// Package fedchat shares text channels between connected Helium servers.
//
// The server that owns a channel (the host) shares it with connected
// servers. A server that accepts a shared channel (a subscriber) keeps a
// local copy in a channel of its own, with the host's message ids.
//
//   - Members of the host write as usual. Every change of a message in a
//     shared channel gets a change number (database trigger), and the host
//     sends the current state of changed messages to each subscriber in
//     that order; a worker retries failed deliveries.
//   - Members of a subscriber write in the local copy. The subscriber
//     checks its own permissions, forwards the change to the host, and
//     stores it once the host accepted it.
//
// Users of other servers appear as accounts with the status "remote",
// identified by their home server and their id there.
package fedchat

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Hub is the part of the real-time hub the service needs.
type Hub interface {
	ChannelsChanged(ctx context.Context)
	UserChanged(ctx context.Context, userID string)
}

// Service implements shared channels.
type Service struct {
	Store    *store.Store
	Fed      *federation.Service
	Chat     *chat.Service
	Channels *channels.Service
	Files    *files.Service
	Settings *settings.Service
	Redis    *redis.Client
	Audit    *audit.Logger
	Limiter  *ratelimit.Limiter
	Hub      Hub
	Log      *slog.Logger

	mu       sync.Mutex
	running  map[string]bool // shares being delivered
	dirty    map[string]bool // shares changed during a delivery
	inflight map[string]chan struct{}
	avatars  map[string]bool // avatar downloads in progress
	wg       sync.WaitGroup
	closing  bool
}

// Limits of the protocol.
const (
	batchSize      = 50
	historySize    = 50
	maxDeliverRuns = 20
	// liveWindow: older messages arrive without notifications.
	liveWindow = time.Hour
	// grantTTL: how long the host may download a forwarded attachment.
	grantTTL = 10 * time.Minute
	// forwardTTL: how long a forwarded message is remembered.
	forwardTTL = time.Hour
)

// Errors of shared channels.
var (
	ErrNotShared       = apperr.NotFound("shared_channel_not_shared", "This channel is not shared with your server.")
	ErrNotAccepted     = apperr.NotFound("shared_channel_not_accepted", "The channel was not accepted on this server.")
	ErrNotHomeMember   = apperr.Forbidden("shared_channel_home_only", "Members of other servers write in this channel on their own server.")
	ErrHostUnavailable = apperr.New(http.StatusBadGateway, "shared_channel_host_unreachable", "The server that owns this channel cannot be reached right now. Please try again later.")
	ErrNotTextChannel  = apperr.Invalid("channel_id", "Only text channels can be shared.")
	ErrLinkedChannel   = apperr.Invalid("channel_id", "Channels of other servers cannot be shared again.")
	ErrAlreadyShared   = apperr.Conflict("shared_channel_exists", "The channel is already shared with this server.")
	ErrPeerNotActive   = apperr.Conflict("federation_not_active", "The connection with this server is not active yet.")
	ErrOfferGone       = apperr.Conflict("shared_channel_withdrawn", "The other server no longer shares this channel.")
	ErrBadMessageID    = apperr.Invalid("id", "The message id is invalid.")
	ErrRemoteAuthor    = apperr.Forbidden("shared_channel_foreign_user", "A server can only act for its own members.")
	ErrRemoteForbidden = apperr.Forbidden("forbidden", "You do not have permission to do this.")
)

// Init prepares the service.
func (s *Service) Init() {
	s.running, s.dirty = map[string]bool{}, map[string]bool{}
	s.inflight, s.avatars = map[string]chan struct{}{}, map[string]bool{}
}

// Close waits for background work.
func (s *Service) Close() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Service) background(fn func(ctx context.Context)) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		fn(ctx)
	}()
}

// ---------------------------------------------------------------------------
// Administration
// ---------------------------------------------------------------------------

// Overview lists the shared channels of this server and the channels other
// servers offer.
func (s *Service) Overview(ctx context.Context) ([]store.ChannelShare, []store.ChannelLink, error) {
	shares, err := s.Store.ListChannelShares(ctx)
	if err != nil {
		return nil, nil, err
	}
	links, err := s.Store.ListChannelLinks(ctx)
	if err != nil {
		return nil, nil, err
	}
	return shares, links, nil
}

// Share offers a local text channel to a connected server.
func (s *Service) Share(ctx context.Context, actorID, peerID, channelID string) (*store.ChannelShare, error) {
	p, err := s.Store.GetFederationPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if p.Status != store.PeerActive {
		return nil, ErrPeerNotActive
	}
	c, ok := s.Channels.Get(channelID)
	if !ok {
		return nil, apperr.Invalid("channel_id", "The channel does not exist.")
	}
	if c.Kind != store.ChannelText || c.IsTemporary {
		return nil, ErrNotTextChannel
	}
	if _, _, linked := s.Channels.Linked(c.ID); linked {
		return nil, ErrLinkedChannel
	}
	var by *string
	if actorID != "" {
		by = &actorID
	}
	sh, err := s.Store.CreateChannelShare(ctx, c.ID, p.ID, by)
	if errors.Is(err, store.ErrConflict) {
		return nil, ErrAlreadyShared
	}
	if err != nil {
		return nil, err
	}
	s.Audit.Log(ctx, audit.Event{Action: "federation.channel.shared", TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"channel": c.Name, "server": p.URL}})
	s.Fed.SyncSoon(p.ID)
	return sh, nil
}

// Unshare stops sharing a channel with a server. Its copy there stays
// readable.
func (s *Service) Unshare(ctx context.Context, shareID string) error {
	sh, err := s.Store.DeleteChannelShare(ctx, shareID)
	if err != nil {
		return err
	}
	s.Audit.Log(ctx, audit.Event{Action: "federation.channel.unshared", TargetType: "channel", TargetID: sh.ChannelID,
		Metadata: map[string]any{"channel": sh.ChannelName, "server": sh.PeerName}})
	s.Fed.SyncSoon(sh.PeerID)
	if sh.SubscribedAt != nil {
		s.Hub.ChannelsChanged(ctx)
	}
	return nil
}

// AcceptInput chooses where a shared channel appears on this server.
type AcceptInput struct {
	Name     string
	ParentID *string
}

// Accept creates the local copy of a channel another server offers and
// loads its latest messages.
func (s *Service) Accept(ctx context.Context, actorID, linkID string, in AcceptInput) (*store.ChannelLink, error) {
	l, err := s.Store.GetChannelLink(ctx, linkID)
	if err != nil {
		return nil, err
	}
	if !l.Offered {
		return nil, ErrOfferGone
	}
	if l.ChannelID != nil {
		return l, nil
	}
	p, err := s.activePeer(ctx, l.ServerID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = l.RemoteName
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 || strings.ContainsFunc(name, badNameRune) {
		return nil, apperr.Invalid("name", "The name must have 1 to 100 characters.")
	}
	if in.ParentID != nil {
		pc, ok := s.Channels.Get(*in.ParentID)
		if !ok || pc.Kind != store.ChannelCategory {
			return nil, apperr.Invalid("parent_id", "The category does not exist.")
		}
	}
	position := 0
	for _, c := range s.Channels.All() {
		if c.Kind != store.ChannelCategory && ptrEq(c.ParentID, in.ParentID) && c.Position >= position {
			position = c.Position + 1
		}
	}
	var by *string
	if actorID != "" {
		by = &actorID
	}
	c, err := s.Store.CreateChannel(ctx, store.ChannelInput{
		ParentID: in.ParentID, Kind: store.ChannelText, Name: name, Topic: l.RemoteTopic, Position: position,
		AudioBitrate: 64000, VideoEnabled: true, CreatedBy: by,
	})
	if err != nil {
		return nil, err
	}
	if err := s.Store.AcceptChannelLink(ctx, l.ID, c.ID, by); err != nil {
		_ = s.Store.DeleteChannel(ctx, c.ID)
		return nil, err
	}
	if err := s.Channels.Reload(ctx); err != nil {
		return nil, err
	}
	var resp SubscribeResponse
	if err := s.Fed.Call(ctx, p, PathSubscribe, ChannelRequest{ChannelID: l.RemoteChannelID}, &resp); err != nil {
		_ = s.Store.ReleaseChannelLink(ctx, l.ID)
		_ = s.Store.DeleteChannel(ctx, c.ID)
		_ = s.Channels.Reload(ctx)
		return nil, hostError(err)
	}
	s.Audit.Log(ctx, audit.Event{Action: "federation.channel.accepted", TargetType: "channel", TargetID: c.ID,
		Metadata: map[string]any{"channel": c.Name, "server": p.URL, "remote_channel_id": l.RemoteChannelID}})
	s.Hub.ChannelsChanged(ctx)
	if _, err := s.applyBatch(ctx, p, c.ID, &resp.History, false); err != nil {
		s.Log.Warn("shared channels: loading history failed", "channel", c.ID, "error", err)
	}
	return s.Store.GetChannelLink(ctx, l.ID)
}

// Leave deletes the local copy of a shared channel. The offer stays and can
// be accepted again.
func (s *Service) Leave(ctx context.Context, linkID string) error {
	l, err := s.Store.GetChannelLink(ctx, linkID)
	if err != nil {
		return err
	}
	if l.ChannelID == nil {
		return nil
	}
	if p, err := s.activePeer(ctx, l.ServerID); err == nil {
		if err := s.Fed.Call(ctx, p, PathUnsubscribe, ChannelRequest{ChannelID: l.RemoteChannelID}, nil); err != nil {
			s.Log.Info("shared channels: unsubscribe failed, the next sync repeats it", "server", p.URL, "error", err)
		}
	}
	if err := s.Store.DeleteChannel(ctx, *l.ChannelID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := s.Store.ReleaseChannelLink(ctx, l.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	s.Audit.Log(ctx, audit.Event{Action: "federation.channel.left", TargetType: "channel", TargetID: *l.ChannelID,
		Metadata: map[string]any{"channel": l.RemoteName, "server": l.ServerName}})
	s.Hub.ChannelsChanged(ctx)
	return nil
}

func badNameRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

func ptrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// activePeer returns the active connection with a server.
func (s *Service) activePeer(ctx context.Context, serverID string) (*store.FederationPeer, error) {
	p, err := s.Fed.Peer(ctx, serverID)
	if err != nil {
		return nil, ErrHostUnavailable
	}
	if p.Status != store.PeerActive {
		return nil, ErrHostUnavailable
	}
	return p, nil
}

// hostError turns transport failures into a message for members.
func hostError(err error) error {
	switch {
	case errors.Is(err, federation.ErrUnreachable), errors.Is(err, federation.ErrInvalidResponse),
		errors.Is(err, federation.ErrBadSignature), errors.Is(err, federation.ErrUnknownServer):
		return ErrHostUnavailable
	}
	if e, ok := apperr.As(err); ok && e.Code == "shared_channel_not_shared" {
		return chat.ErrChannelUnavailable
	}
	return err
}

// errorState is the short code stored for a failed delivery.
func errorState(err error) string {
	switch {
	case errors.Is(err, federation.ErrUnreachable):
		return federation.StateUnreachable
	case errors.Is(err, federation.ErrBadSignature):
		return federation.StateBadSignature
	case errors.Is(err, federation.ErrUnknownServer):
		return federation.StateRemoteRemoved
	}
	if e, ok := apperr.As(err); ok && len(e.Code) <= 64 {
		return e.Code
	}
	return federation.StateInvalidResponse
}

// ---------------------------------------------------------------------------
// Sync (offers and subscriptions, every minute)
// ---------------------------------------------------------------------------

// Outgoing tells a peer which channels this server shares with it and which
// of its channels this server has accepted.
func (s *Service) Outgoing(ctx context.Context, p *store.FederationPeer) (*federation.ChannelSync, error) {
	shares, err := s.Store.SharesOfPeer(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	cs := &federation.ChannelSync{Offered: []federation.OfferedChannel{}}
	for _, sh := range shares {
		cs.Offered = append(cs.Offered, federation.OfferedChannel{ID: sh.ChannelID, Name: sh.ChannelName, Topic: sh.ChannelTopic})
	}
	if cs.Subscribed, err = s.Store.AcceptedRemoteChannels(ctx, p.ServerID); err != nil {
		return nil, err
	}
	return cs, nil
}

// Incoming applies a peer's offers and subscriptions.
func (s *Service) Incoming(ctx context.Context, p *store.FederationPeer, cs *federation.ChannelSync) error {
	offers := make([]store.ChannelOffer, 0, len(cs.Offered))
	for _, o := range cs.Offered {
		if len(offers) >= 500 {
			break
		}
		name := strings.TrimSpace(strings.Map(func(r rune) rune {
			if badNameRune(r) {
				return -1
			}
			return r
		}, o.Name))
		if !federation.IsUUID(o.ID) || name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > 100 {
			name = string([]rune(name)[:100])
		}
		topic := o.Topic
		if topic != nil && utf8.RuneCountInString(*topic) > 1024 {
			t := string([]rune(*topic)[:1024])
			topic = &t
		}
		offers = append(offers, store.ChannelOffer{RemoteChannelID: strings.ToLower(o.ID), Name: name, Topic: topic})
	}
	changed, err := s.Store.SyncChannelOffers(ctx, p.ServerID, p.Name, offers)
	if err != nil {
		return err
	}

	shares, err := s.Store.SharesOfPeer(ctx, p.ID)
	if err != nil {
		return err
	}
	for _, sh := range shares {
		wanted := slices.Contains(cs.Subscribed, sh.ChannelID)
		switch {
		case wanted && sh.SubscribedAt == nil:
			// The peer still has its copy (for example after the channel was
			// shared again): continue where the last delivery stopped.
			if err := s.Store.SubscribeChannelShare(ctx, sh.ID, sh.DeliveredSeq); err != nil {
				return err
			}
			changed = true
			s.schedule(sh.ID)
		case !wanted && sh.SubscribedAt != nil:
			if _, err := s.Store.UnsubscribeChannelShare(ctx, sh.ID); err != nil {
				return err
			}
			changed = true
		}
	}
	if changed {
		s.Hub.ChannelsChanged(ctx)
	}
	return nil
}

// PeerGone marks the channels of a removed connection as unavailable.
func (s *Service) PeerGone(ctx context.Context, p *store.FederationPeer) {
	if _, err := s.Store.WithdrawChannelOffers(ctx, p.ServerID); err != nil {
		s.Log.Warn("shared channels: withdrawing offers failed", "server", p.URL, "error", err)
	}
}

// ---------------------------------------------------------------------------
// Users of other servers
// ---------------------------------------------------------------------------

// importer maps the users of a message batch to local accounts.
type importer struct {
	s    *Service
	ctx  context.Context
	peer *store.FederationPeer
	self string
	// any: accounts may be created for users of any server (the host
	// vouches for the authors of its channel); otherwise only for users of
	// the sending server.
	any   bool
	users map[string]User
	local map[string]string
	home  map[string]bool
}

func (s *Service) newImporter(ctx context.Context, p *store.FederationPeer, users map[string]User, any bool) (*importer, error) {
	self, err := s.Fed.ServerID(ctx)
	if err != nil {
		return nil, err
	}
	return &importer{s: s, ctx: ctx, peer: p, self: self, any: any, users: users,
		local: map[string]string{}, home: map[string]bool{}}, nil
}

// resolve returns the local account of a user key ("" if it cannot be
// mapped) and whether it is a member of this server.
func (im *importer) resolve(key string) (string, bool) {
	if id, ok := im.local[key]; ok {
		return id, im.home[key]
	}
	id, home := im.lookup(key)
	im.local[key], im.home[key] = id, home
	return id, home
}

func (im *importer) lookup(key string) (string, bool) {
	u, ok := im.users[key]
	if !ok || !federation.IsUUID(u.ServerID) || !federation.IsUUID(u.UserID) {
		return "", false
	}
	sid, uid := strings.ToLower(u.ServerID), strings.ToLower(u.UserID)
	if sid == im.self {
		lu, err := im.s.Store.GetUser(im.ctx, uid)
		if err != nil || lu.HomeServerID != nil {
			return "", false
		}
		return lu.ID, true
	}
	lu, err := im.s.Store.GetUserByHome(im.ctx, sid, uid)
	if err == nil {
		if lu.AccountStatus == store.StatusRemote && (im.any || sid == im.peer.ServerID) {
			im.s.refreshRemoteUser(im.ctx, im.peer, lu, u)
		}
		return lu.ID, false
	}
	if !errors.Is(err, store.ErrNotFound) || (!im.any && sid != im.peer.ServerID) {
		return "", false
	}
	id, err := im.s.createRemoteUser(im.ctx, im.peer, sid, uid, u)
	if err != nil {
		im.s.Log.Warn("shared channels: creating a user of another server failed", "server", sid, "error", err)
		return "", false
	}
	return id, false
}

// name returns the display name of a user key (for mentions that cannot be
// mapped).
func (im *importer) name(key string) string {
	if u, ok := im.users[key]; ok {
		if u.DisplayName != nil && *u.DisplayName != "" {
			return *u.DisplayName
		}
		if u.Username != "" {
			return u.Username
		}
	}
	return "?"
}

// content maps the mentions of wire content to local accounts; mentions of
// users that cannot be mapped become plain text.
func (im *importer) content(content string) string {
	return mentionToken.ReplaceAllStringFunc(content, func(tok string) string {
		key := strings.ToLower(mentionToken.FindStringSubmatch(tok)[1])
		if id, _ := im.resolve(key); id != "" {
			return "<@" + id + ">"
		}
		return "@" + strings.NewReplacer("<", "", ">", "", "@", "").Replace(im.name(key))
	})
}

// serverLabel is the short server name used in user names of other
// servers' users ("alice.nord").
func (s *Service) serverLabel(ctx context.Context, serverID string) string {
	p, err := s.Fed.Peer(ctx, serverID)
	if err != nil {
		return "remote"
	}
	host := strings.TrimPrefix(p.URL, "https://")
	if i := strings.IndexAny(host, ".:"); i > 0 {
		host = host[:i]
	}
	label := federation.UsernameBase(strings.ToLower(host), 12)
	if label == "user" {
		return "remote"
	}
	return label
}

func (s *Service) createRemoteUser(ctx context.Context, p *store.FederationPeer, serverID, userID string, u User) (string, error) {
	label := s.serverLabel(ctx, serverID)
	base := federation.UsernameBase(u.Username, 28-len(label)) + "." + label
	display := cleanDisplayName(u.DisplayName)
	if display == nil {
		name := strings.TrimSpace(u.Username)
		display = cleanDisplayName(&name)
	}
	for attempt := 0; attempt < 5; attempt++ {
		name, err := s.Fed.FreeUsername(ctx, base)
		if err != nil {
			return "", err
		}
		created, err := s.Store.CreateUser(ctx, store.NewUser{
			Username: name, DisplayName: display, AccountStatus: store.StatusRemote, IsBot: u.IsBot, Locale: "en",
			HomeServerID: &serverID, HomeUserID: &userID,
		})
		if errors.Is(err, store.ErrConflict) {
			if existing, gerr := s.Store.GetUserByHome(ctx, serverID, userID); gerr == nil {
				return existing.ID, nil
			}
			continue
		}
		if err != nil {
			return "", err
		}
		s.Hub.UserChanged(ctx, created.ID)
		if u.Avatar != nil {
			s.fetchAvatar(p, created.ID, *u.Avatar)
		}
		return created.ID, nil
	}
	return "", errors.New("fedchat: no free user name")
}

func cleanDisplayName(name *string) *string {
	if name == nil {
		return nil
	}
	n, err := auth.ValidateDisplayName(*name)
	if err != nil || n == nil {
		clean := strings.TrimSpace(strings.Map(func(r rune) rune {
			if badNameRune(r) {
				return -1
			}
			return r
		}, *name))
		if clean == "" {
			return nil
		}
		if utf8.RuneCountInString(clean) > 64 {
			clean = string([]rune(clean)[:64])
		}
		return &clean
	}
	return n
}

// refreshRemoteUser updates the profile of a user of another server.
func (s *Service) refreshRemoteUser(ctx context.Context, p *store.FederationPeer, lu *store.User, u User) {
	display := cleanDisplayName(u.DisplayName)
	if display == nil {
		name := strings.TrimSpace(u.Username)
		display = cleanDisplayName(&name)
	}
	changed, err := s.Store.UpdateRemoteProfile(ctx, lu.ID, display, u.IsBot)
	if err != nil {
		s.Log.Warn("shared channels: updating a profile failed", "user_id", lu.ID, "error", err)
	}
	if changed {
		s.Hub.UserChanged(ctx, lu.ID)
	}
	if u.Avatar == nil {
		if lu.AvatarFileID != nil {
			if err := s.Store.SetRemoteAvatar(ctx, lu.ID, nil, nil); err == nil {
				s.Hub.UserChanged(ctx, lu.ID)
			}
		}
		return
	}
	sum, err := s.Store.RemoteAvatarSHA256(ctx, lu.ID)
	if err != nil || (sum != nil && *sum == strings.ToLower(u.Avatar.SHA256)) {
		return
	}
	s.fetchAvatar(p, lu.ID, *u.Avatar)
}

// fetchAvatar copies the avatar of a user of another server in the
// background.
func (s *Service) fetchAvatar(p *store.FederationPeer, userID string, f File) {
	s.mu.Lock()
	if s.avatars[userID] {
		s.mu.Unlock()
		return
	}
	s.avatars[userID] = true
	s.mu.Unlock()
	s.background(func(ctx context.Context) {
		defer func() {
			s.mu.Lock()
			delete(s.avatars, userID)
			s.mu.Unlock()
		}()
		local, err := s.download(ctx, p, f, files.PurposeAvatar, nil, 10<<20)
		if err != nil {
			s.Log.Info("shared channels: avatar not copied", "user_id", userID, "error", err)
			return
		}
		sum := strings.ToLower(f.SHA256)
		if err := s.Store.SetRemoteAvatar(ctx, userID, &local.ID, &sum); err != nil {
			s.Log.Warn("shared channels: storing an avatar failed", "user_id", userID, "error", err)
			return
		}
		s.Hub.UserChanged(ctx, userID)
	})
}

// ---------------------------------------------------------------------------
// Files
// ---------------------------------------------------------------------------

// download copies a file of a peer and stores it here.
func (s *Service) download(ctx context.Context, p *store.FederationPeer, f File, purpose string, uploader *string, limit int64) (*store.File, error) {
	if !federation.IsUUID(f.ID) {
		return nil, apperr.ErrNotFound
	}
	pr, pw := io.Pipe()
	go func() {
		err := s.Fed.Download(ctx, p, PathFile, FileRequest{ID: f.ID}, limit, pw)
		pw.CloseWithError(err)
	}()
	stored, err := s.Files.Upload(ctx, files.UploadInput{
		UploaderID: uploader, Purpose: purpose, Name: f.Name, Body: pr, SkipQuota: uploader == nil, MaxBytes: limit,
	})
	_ = pr.CloseWithError(errors.New("fedchat: upload finished"))
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// copyAttachment returns the local copy of a peer's attachment, downloading
// it once.
func (s *Service) copyAttachment(ctx context.Context, p *store.FederationPeer, f File, uploader *string) (*store.File, error) {
	if f.ID == "" || !federation.IsUUID(f.ID) {
		return nil, apperr.ErrNotFound
	}
	id := strings.ToLower(f.ID)
	if local, err := s.Store.FederationFile(ctx, p.ServerID, id); err == nil {
		return local, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	limit := s.Settings.Int(ctx, settings.UploadsMaxFileBytes, 100<<20)
	local, err := s.download(ctx, p, f, files.PurposeAttachment, uploader, limit)
	if err != nil {
		return nil, err
	}
	if err := s.Store.PutFederationFile(ctx, p.ServerID, id, local.ID); err != nil {
		return nil, err
	}
	return local, nil
}

// grantKey allows a peer to download one file (a forwarded attachment).
func grantKey(serverID, fileID string) string { return "fed:file:" + serverID + ":" + fileID }

// FileFor returns a file that a peer may download: an attachment of a
// message in a channel shared with it, an avatar, or a file forwarded to
// it.
func (s *Service) FileFor(ctx context.Context, p *store.FederationPeer, fileID string) (*store.File, error) {
	if !federation.IsUUID(fileID) {
		return nil, apperr.ErrNotFound
	}
	fileID = strings.ToLower(fileID)
	f, err := s.Store.GetFile(ctx, fileID)
	if err != nil {
		return nil, apperr.ErrNotFound
	}
	if n, err := s.Redis.Exists(ctx, grantKey(p.ServerID, fileID)).Result(); err == nil && n > 0 {
		return f, nil
	}
	ok, err := s.Store.FileSharedWith(ctx, fileID, p.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.ErrNotFound
	}
	return f, nil
}

// ---------------------------------------------------------------------------
// Forwarded messages in progress
// ---------------------------------------------------------------------------

// beginForward registers a message this server is forwarding to a host, so
// that the host's delivery of the same message waits for it.
func (s *Service) beginForward(id string) func() {
	ch := make(chan struct{})
	s.mu.Lock()
	s.inflight[id] = ch
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.inflight, id)
		s.mu.Unlock()
		close(ch)
	}
}

func (s *Service) waitForward(ctx context.Context, id string) {
	s.mu.Lock()
	ch := s.inflight[id]
	s.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
	}
}

func forwardKey(id string) string { return "fed:fwd:" + id }

func (s *Service) wasForwarded(ctx context.Context, id string) bool {
	n, err := s.Redis.Exists(ctx, forwardKey(id)).Result()
	return err == nil && n > 0
}
