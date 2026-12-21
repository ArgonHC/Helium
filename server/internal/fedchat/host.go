package fedchat

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// This file is the host's side: requests from subscribers and the delivery
// of changes to them.

// share returns the share of a host channel with the requesting peer.
func (s *Service) share(ctx context.Context, p *store.FederationPeer, channelID string, subscribed bool) (*store.ChannelShare, error) {
	if p.Status != store.PeerActive || !federation.IsUUID(channelID) {
		return nil, ErrNotShared
	}
	sh, err := s.Store.GetChannelShareFor(ctx, strings.ToLower(channelID), p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotShared
	}
	if err != nil {
		return nil, err
	}
	if subscribed && sh.SubscribedAt == nil {
		return nil, ErrNotShared
	}
	return sh, nil
}

// HandleSubscribe starts the delivery of a channel to a peer and returns
// its latest messages.
func (s *Service) HandleSubscribe(ctx context.Context, p *store.FederationPeer, req ChannelRequest) (*SubscribeResponse, error) {
	sh, err := s.share(ctx, p, req.ChannelID, false)
	if err != nil {
		return nil, err
	}
	// Later changes get higher numbers and are delivered afterwards.
	seq, err := s.Store.ChannelMaxShareSeq(ctx, sh.ChannelID)
	if err != nil {
		return nil, err
	}
	msgs, err := s.Store.ListMessages(ctx, store.Target{ChannelID: sh.ChannelID}, store.MessagePage{Limit: historySize})
	if err != nil {
		return nil, err
	}
	e, err := s.newExporter(ctx)
	if err != nil {
		return nil, err
	}
	resp := &SubscribeResponse{Name: sh.ChannelName, Topic: sh.ChannelTopic,
		History: Batch{ChannelID: sh.ChannelID, Messages: make([]Message, 0, len(msgs))}}
	for i := len(msgs) - 1; i >= 0; i-- {
		resp.History.Messages = append(resp.History.Messages, e.message(msgs[i], 0))
	}
	resp.History.Users = e.users
	if err := s.Store.SubscribeChannelShare(ctx, sh.ID, seq); err != nil {
		return nil, err
	}
	if sh.SubscribedAt == nil {
		s.Hub.ChannelsChanged(ctx)
	}
	s.schedule(sh.ID)
	return resp, nil
}

// HandleUnsubscribe stops the delivery of a channel to a peer.
func (s *Service) HandleUnsubscribe(ctx context.Context, p *store.FederationPeer, req ChannelRequest) (any, error) {
	sh, err := s.share(ctx, p, req.ChannelID, false)
	if err != nil {
		return nil, err
	}
	changed, err := s.Store.UnsubscribeChannelShare(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	if changed {
		s.Hub.ChannelsChanged(ctx)
	}
	return map[string]bool{"ok": true}, nil
}

// author resolves the acting member of the requesting server.
func (s *Service) author(ctx context.Context, p *store.FederationPeer, users map[string]User, key string) (*store.User, *importer, error) {
	u, ok := users[key]
	if !ok || !strings.EqualFold(u.ServerID, p.ServerID) {
		return nil, nil, ErrRemoteAuthor
	}
	im, err := s.newImporter(ctx, p, users, false)
	if err != nil {
		return nil, nil, err
	}
	id, _ := im.resolve(key)
	if id == "" {
		return nil, nil, ErrRemoteAuthor
	}
	lu, err := s.Store.GetUser(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	switch lu.AccountStatus {
	case store.StatusActive, store.StatusRemote:
	default:
		return nil, nil, apperr.ErrAccountDisabled
	}
	if lu.TimeoutUntil != nil && time.Now().Before(*lu.TimeoutUntil) {
		return nil, nil, chat.ErrTimedOut
	}
	return lu, im, nil
}

// messageIn loads a visible message of a shared channel.
func (s *Service) messageIn(ctx context.Context, channelID, id string) (*store.Message, error) {
	if !federation.IsUUID(id) {
		return nil, apperr.ErrNotFound
	}
	m, err := s.Store.GetMessage(ctx, strings.ToLower(id))
	if err != nil || m.DeletedAt != nil || m.ChannelID == nil || *m.ChannelID != channelID {
		return nil, apperr.ErrNotFound
	}
	return m, nil
}

// validNewID accepts a version 7 UUID whose time is close to now, so that
// forwarded messages keep the order of their ids.
func validNewID(id string) (string, bool) {
	u, err := uuid.Parse(id)
	if err != nil || u.Version() != 7 {
		return "", false
	}
	sec, nsec := u.Time().UnixTime()
	if d := time.Since(time.Unix(sec, nsec)); d > 10*time.Minute || d < -2*time.Minute {
		return "", false
	}
	return u.String(), true
}

// importContent maps mentions and validates the content of a forwarded
// message.
func (s *Service) importContent(ctx context.Context, im *importer, channelID, content string) (string, []string, error) {
	content, err := chat.Normalize(im.content(content))
	if err != nil {
		return "", nil, err
	}
	ids, _ := chat.ParseMentions(content)
	mentions, err := s.Chat.ValidMentions(ctx, ids, channelID)
	if err != nil {
		return "", nil, err
	}
	return content, mentions, nil
}

func (s *Service) answer(ctx context.Context, m *store.Message) (*MessageResponse, error) {
	e, err := s.newExporter(ctx)
	if err != nil {
		return nil, err
	}
	w := e.message(m, 0)
	return &MessageResponse{Users: e.users, Message: w}, nil
}

// HandleSend stores a message that a member of a subscriber wrote.
func (s *Service) HandleSend(ctx context.Context, p *store.FederationPeer, req SendRequest) (*MessageResponse, error) {
	sh, err := s.share(ctx, p, req.ChannelID, true)
	if err != nil {
		return nil, err
	}
	id, ok := validNewID(req.ID)
	if !ok {
		return nil, ErrBadMessageID
	}
	if existing, err := s.Store.GetMessage(ctx, id); err == nil {
		// A repeated request: answer with the stored message.
		if existing.ChannelID == nil || *existing.ChannelID != sh.ChannelID {
			return nil, ErrBadMessageID
		}
		return s.answer(ctx, existing)
	}
	author, im, err := s.author(ctx, p, req.Users, req.Author)
	if err != nil {
		return nil, err
	}
	if ok, retry, err := s.Limiter.Allow(ctx, "msg:"+author.ID, ratelimit.MessageSend); err == nil && !ok {
		return nil, apperr.RateLimited(retry)
	}
	content, mentions, err := s.importContent(ctx, im, sh.ChannelID, req.Content)
	if err != nil {
		return nil, err
	}
	if len(req.Attachments) > chat.MaxAttachments {
		return nil, chat.ErrTooManyFiles
	}
	if content == "" && len(req.Attachments) == 0 {
		return nil, chat.ErrEmptyMessage
	}
	if err := s.Chat.CheckWords(ctx, content); err != nil {
		return nil, err
	}
	if c, ok := s.Channels.Get(sh.ChannelID); ok && c.SlowmodeSeconds > 0 {
		last, err := s.Store.LastMessageAt(ctx, c.ID, author.ID)
		if err != nil {
			return nil, err
		}
		if last != nil {
			if wait := time.Duration(c.SlowmodeSeconds)*time.Second - time.Since(*last); wait > 0 {
				return nil, &apperr.Error{Status: http.StatusTooManyRequests, Code: "slowmode",
					Message: "Slow mode is active in this channel.", RetryAfter: wait}
			}
		}
	}
	var fileIDs []string
	for _, f := range req.Attachments {
		local, err := s.copyAttachment(ctx, p, f, &author.ID)
		if err != nil {
			return nil, err
		}
		fileIDs = append(fileIDs, local.ID)
	}
	var reply *string
	if req.ReplyToID != nil && federation.IsUUID(*req.ReplyToID) {
		r := strings.ToLower(*req.ReplyToID)
		reply = &r
	}
	m, err := s.Store.CreateMessage(ctx, store.NewMessage{
		ID: id, Target: store.Target{ChannelID: sh.ChannelID}, AuthorID: &author.ID, Kind: "default", Content: content,
		ReplyToID: reply, MentionsEveryone: req.MentionsEveryone, Mentions: mentions, AttachmentIDs: fileIDs,
	})
	if errors.Is(err, store.ErrConflict) {
		if existing, gerr := s.Store.GetMessage(ctx, id); gerr == nil && existing.ChannelID != nil && *existing.ChannelID == sh.ChannelID {
			return s.answer(ctx, existing)
		}
		return nil, ErrBadMessageID
	}
	if errors.Is(err, store.ErrAttachmentUnavailable) {
		return nil, chat.ErrBadAttachment
	}
	if err != nil {
		return nil, err
	}
	s.Chat.Published(ctx, m, store.MirrorCreated, true)
	return s.answer(ctx, m)
}

// HandleEdit applies an edit of a subscriber's member to their message.
func (s *Service) HandleEdit(ctx context.Context, p *store.FederationPeer, req EditRequest) (*MessageResponse, error) {
	sh, err := s.share(ctx, p, req.ChannelID, true)
	if err != nil {
		return nil, err
	}
	m, err := s.messageIn(ctx, sh.ChannelID, req.ID)
	if err != nil {
		return nil, err
	}
	author, im, err := s.author(ctx, p, req.Users, req.Author)
	if err != nil {
		return nil, err
	}
	if m.AuthorID == nil || *m.AuthorID != author.ID {
		return nil, chat.ErrNotAuthor
	}
	content, mentions, err := s.importContent(ctx, im, sh.ChannelID, req.Content)
	if err != nil {
		return nil, err
	}
	if content == "" && len(m.Attachments) == 0 {
		return nil, chat.ErrEmptyMessage
	}
	if err := s.Chat.CheckWords(ctx, content); err != nil {
		return nil, err
	}
	updated, err := s.Store.EditMessage(ctx, m.ID, content, req.MentionsEveryone, mentions, nil)
	if err != nil {
		return nil, err
	}
	s.Chat.Published(ctx, updated, store.MirrorUpdated, true)
	return s.answer(ctx, updated)
}

// HandleDelete deletes a message whose author is a member of the
// requesting server (their own message, or one their moderators removed).
func (s *Service) HandleDelete(ctx context.Context, p *store.FederationPeer, req DeleteRequest) (any, error) {
	sh, err := s.share(ctx, p, req.ChannelID, true)
	if err != nil {
		return nil, err
	}
	m, err := s.messageIn(ctx, sh.ChannelID, req.ID)
	if err != nil {
		return nil, err
	}
	actor, _, err := s.author(ctx, p, req.Users, req.Actor)
	if err != nil && !errors.Is(err, chat.ErrTimedOut) {
		return nil, err
	}
	if actor == nil {
		return nil, ErrRemoteAuthor
	}
	if m.AuthorID == nil {
		return nil, ErrRemoteForbidden
	}
	author, err := s.Store.GetUser(ctx, *m.AuthorID)
	if err != nil || author.HomeServerID == nil || *author.HomeServerID != p.ServerID {
		return nil, ErrRemoteForbidden
	}
	if _, err := s.Store.DeleteMessage(ctx, m.ID, &actor.ID); err != nil {
		return nil, err
	}
	m.DeletedAt = new(time.Time)
	s.Chat.Published(ctx, m, store.MirrorDeleted, true)
	return map[string]bool{"ok": true}, nil
}

// HandleReact applies a reaction change of a subscriber's member.
func (s *Service) HandleReact(ctx context.Context, p *store.FederationPeer, req ReactRequest) (any, error) {
	sh, err := s.share(ctx, p, req.ChannelID, true)
	if err != nil {
		return nil, err
	}
	m, err := s.messageIn(ctx, sh.ChannelID, req.ID)
	if err != nil {
		return nil, err
	}
	user, _, err := s.author(ctx, p, req.Users, req.User)
	if err != nil && (req.Add || !errors.Is(err, chat.ErrTimedOut)) {
		return nil, err
	}
	if user == nil {
		return nil, ErrRemoteAuthor
	}
	if _, custom := chat.CustomEmojiID(req.Emoji); custom || !s.Chat.ValidReaction(ctx, req.Emoji) {
		return nil, chat.ErrBadEmoji
	}
	var changed bool
	if req.Add {
		if ok, retry, err := s.Limiter.Allow(ctx, "react:"+user.ID, ratelimit.Reaction); err == nil && !ok {
			return nil, apperr.RateLimited(retry)
		}
		changed, err = s.Store.AddReaction(ctx, m.ID, user.ID, req.Emoji, chat.MaxReactionEmojis)
		if errors.Is(err, store.ErrReactionLimit) {
			return nil, chat.ErrReactionLimit
		}
	} else {
		changed, err = s.Store.RemoveReaction(ctx, m.ID, user.ID, req.Emoji)
	}
	if err != nil {
		return nil, err
	}
	if changed {
		s.Chat.PublishReaction(ctx, m, user.ID, req.Emoji, req.Add)
	}
	return map[string]bool{"ok": true}, nil
}

// ---------------------------------------------------------------------------
// Delivery
// ---------------------------------------------------------------------------

// Kick delivers the changes of a shared channel to its subscribers.
func (s *Service) Kick(channelID string) {
	s.background(func(ctx context.Context) {
		shares, err := s.Store.SubscribedShares(ctx, channelID)
		if err != nil {
			s.Log.Warn("shared channels: listing subscribers failed", "channel", channelID, "error", err)
			return
		}
		for _, sh := range shares {
			s.schedule(sh.ID)
		}
	})
}

// DeliverAll retries the delivery to all subscribers (background job).
func (s *Service) DeliverAll(ctx context.Context) error {
	shares, err := s.Store.SubscribedShares(ctx, "")
	if err != nil {
		return err
	}
	for _, sh := range shares {
		s.schedule(sh.ID)
	}
	return nil
}

// DeliverNow delivers all pending changes and waits (tests).
func (s *Service) DeliverNow(ctx context.Context) error {
	shares, err := s.Store.SubscribedShares(ctx, "")
	if err != nil {
		return err
	}
	for _, sh := range shares {
		if err := s.deliver(ctx, sh.ID); err != nil {
			return err
		}
	}
	return nil
}

// schedule runs one delivery per share at a time; a change during a
// delivery runs it again.
func (s *Service) schedule(shareID string) {
	s.mu.Lock()
	if s.running[shareID] {
		s.dirty[shareID] = true
		s.mu.Unlock()
		return
	}
	s.running[shareID] = true
	s.mu.Unlock()
	s.background(func(ctx context.Context) {
		for {
			if err := s.deliver(ctx, shareID); err != nil && ctx.Err() == nil {
				s.Log.Info("shared channels: delivery failed, retrying later", "share", shareID, "error", err)
			}
			s.mu.Lock()
			if !s.dirty[shareID] {
				delete(s.running, shareID)
				s.mu.Unlock()
				return
			}
			delete(s.dirty, shareID)
			s.mu.Unlock()
		}
	})
}

// deliver sends the changes after the share's delivered number.
func (s *Service) deliver(ctx context.Context, shareID string) error {
	for run := 0; run < maxDeliverRuns; run++ {
		sh, err := s.Store.GetChannelShare(ctx, shareID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if sh.SubscribedAt == nil {
			return nil
		}
		p, err := s.Store.GetFederationPeer(ctx, sh.PeerID)
		if err != nil {
			return err
		}
		if p.Status != store.PeerActive {
			return nil
		}
		msgs, err := s.Store.SharedMessagesAfter(ctx, sh.ChannelID, sh.DeliveredSeq, batchSize)
		if err != nil || len(msgs) == 0 {
			return err
		}
		e, err := s.newExporter(ctx)
		if err != nil {
			return err
		}
		b := Batch{ChannelID: sh.ChannelID, Messages: make([]Message, 0, len(msgs))}
		for _, m := range msgs {
			b.Messages = append(b.Messages, e.message(m.Message, m.Seq))
		}
		b.Users = e.users
		var resp EventsResponse
		if err := s.Fed.Call(ctx, p, PathEvents, b, &resp); err != nil {
			if e, ok := apperr.As(err); ok && e.Code == ErrNotAccepted.Code {
				// The other server deleted its copy.
				if changed, uerr := s.Store.UnsubscribeChannelShare(ctx, sh.ID); uerr == nil && changed {
					s.Hub.ChannelsChanged(ctx)
				}
				return nil
			}
			_ = s.Store.SetChannelShareError(ctx, sh.ID, errorState(err))
			return err
		}
		if err := s.Store.SetChannelShareDelivered(ctx, sh.ID, msgs[len(msgs)-1].Seq); err != nil {
			return err
		}
		if len(msgs) < batchSize {
			return nil
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Change notifications
// ---------------------------------------------------------------------------

// Publisher wraps the hub: changes of messages in shared channels start a
// delivery.
type Publisher struct {
	chat.Publisher
	S *Service
}

var deliveredEvents = []string{chat.EventMessageCreated, chat.EventMessageUpdated, chat.EventMessageDeleted,
	chat.EventReactionAdded, chat.EventReactionRemoved}

// PublishChannel sends the event and starts a delivery when needed.
func (p Publisher) PublishChannel(channelID, typ string, data any) {
	p.Publisher.PublishChannel(channelID, typ, data)
	if slices.Contains(deliveredEvents, typ) && p.S.Channels.Shared(channelID) {
		p.S.Kick(channelID)
	}
}
