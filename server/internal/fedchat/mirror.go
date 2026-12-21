package fedchat

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// This file is the subscriber's side: changes delivered by hosts, and the
// forwarding of local members' changes (chat.Remote).

// HandleEvents applies a batch of message states from a host.
func (s *Service) HandleEvents(ctx context.Context, p *store.FederationPeer, b Batch) (*EventsResponse, error) {
	if !federation.IsUUID(b.ChannelID) {
		return nil, ErrNotAccepted
	}
	l, err := s.Store.GetChannelLinkByRemote(ctx, p.ServerID, strings.ToLower(b.ChannelID))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotAccepted
	}
	if err != nil {
		return nil, err
	}
	if l.ChannelID == nil {
		return nil, ErrNotAccepted
	}
	n, err := s.applyBatch(ctx, p, *l.ChannelID, &b, true)
	if err != nil {
		return nil, err
	}
	return &EventsResponse{Applied: n}, nil
}

// applyBatch stores message states in a local copy.
func (s *Service) applyBatch(ctx context.Context, p *store.FederationPeer, channelID string, b *Batch, live bool) (int, error) {
	if len(b.Messages) > 200 {
		return 0, apperr.BadRequest("batch_too_large", "Too many messages in one batch.")
	}
	im, err := s.newImporter(ctx, p, b.Users, true)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range b.Messages {
		applied, err := s.applyMessage(ctx, im, channelID, &b.Messages[i], live)
		if err != nil {
			return n, err
		}
		if applied {
			n++
		}
	}
	return n, nil
}

// applyMessage stores the state of one host message. It reports whether
// the message was accepted (changed or not).
func (s *Service) applyMessage(ctx context.Context, im *importer, channelID string, w *Message, live bool) (bool, error) {
	if !federation.IsUUID(w.ID) {
		return false, nil
	}
	id := strings.ToLower(w.ID)
	in := store.MirroredMessage{
		ID: id, ChannelID: channelID, CreatedAt: w.CreatedAt, EditedAt: w.EditedAt, DeletedAt: w.DeletedAt,
		MentionsEveryone: w.MentionsEveryone,
	}
	if now := time.Now(); in.CreatedAt.IsZero() || in.CreatedAt.After(now.Add(5*time.Minute)) {
		in.CreatedAt = now
	}
	existing, err := s.Store.GetMessage(ctx, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	if existing != nil && (existing.ChannelID == nil || *existing.ChannelID != channelID) {
		return false, nil
	}

	own := false
	if w.Author != nil {
		authorID, home := im.resolve(*w.Author)
		if authorID == "" {
			return false, nil
		}
		in.AuthorID, own = &authorID, home
	} else {
		name := "?"
		if w.AuthorName != nil {
			name = cleanAuthorName(*w.AuthorName)
		}
		in.AuthorName = &name
	}

	if own && existing == nil {
		// A message of one of this server's members that is not stored yet:
		// it may still be on its way back from the host.
		s.waitForward(ctx, id)
		if existing, err = s.Store.GetMessage(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		// Otherwise accept it only if this server forwarded it (the answer
		// got lost), or if the host lets this server's members sign in
		// there (they may have written there directly).
		if existing == nil && !s.wasForwarded(ctx, id) && !im.peer.RemoteTrustsUs {
			return false, nil
		}
	}
	if own && existing != nil {
		// Members' own messages change only through this server.
		in.Content, in.EditedAt, in.MentionsEveryone = existing.Content, existing.EditedAt, existing.MentionsEveryone
		in.Mentions = existing.Mentions
	} else if w.DeletedAt == nil {
		content := im.content(w.Content)
		if content, err = chat.Normalize(content); err != nil {
			content = string([]rune(content)[:chat.MaxContentRunes])
		}
		in.Content = content
		ids, _ := chat.ParseMentions(content)
		if in.Mentions, err = s.Chat.ValidMentions(ctx, ids, channelID); err != nil {
			return false, err
		}
	}
	if w.ReplyToID != nil && federation.IsUUID(*w.ReplyToID) {
		r := strings.ToLower(*w.ReplyToID)
		in.ReplyToID = &r
	}
	for _, r := range w.Reactions {
		if _, custom := chat.CustomEmojiID(r.Emoji); custom || !s.Chat.ValidReaction(ctx, r.Emoji) {
			continue
		}
		lr := store.Reaction{Emoji: r.Emoji}
		for _, key := range r.Users {
			if uid, _ := im.resolve(key); uid != "" && !contains(lr.UserIDs, uid) {
				lr.UserIDs = append(lr.UserIDs, uid)
			}
		}
		if len(lr.UserIDs) > 0 && len(in.Reactions) < chat.MaxReactionEmojis {
			in.Reactions = append(in.Reactions, lr)
		}
	}
	if existing == nil && w.DeletedAt == nil {
		for i, f := range w.Attachments {
			if i >= chat.MaxAttachments {
				break
			}
			local, err := s.copyAttachment(ctx, im.peer, f, nil)
			if err != nil {
				if errors.Is(err, federation.ErrUnreachable) || errors.Is(err, federation.ErrBadSignature) {
					return false, err
				}
				s.Log.Info("shared channels: attachment not copied", "message", id, "file", f.ID, "error", err)
				continue
			}
			in.AttachmentIDs = append(in.AttachmentIDs, local.ID)
		}
		in.CountMentions = live && time.Since(in.CreatedAt) < liveWindow
	}
	outcome, err := s.Store.UpsertMirroredMessage(ctx, in)
	if errors.Is(err, store.ErrForeignMessage) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if outcome != store.MirrorUnchanged {
		m, err := s.Store.GetMessage(ctx, id)
		if err != nil {
			return false, err
		}
		s.Chat.Published(ctx, m, outcome, live && time.Since(in.CreatedAt) < liveWindow)
	}
	return true, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func cleanAuthorName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if badNameRune(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > 32 {
		name = string(r[:32])
	}
	if name == "" {
		name = "?"
	}
	return name
}

// ---------------------------------------------------------------------------
// Forwarding (chat.Remote)
// ---------------------------------------------------------------------------

// link returns the host connection of a local copy.
func (s *Service) link(ctx context.Context, channelID string) (*store.ChannelLink, *store.FederationPeer, error) {
	l, err := s.Store.GetChannelLinkByChannel(ctx, channelID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, chat.ErrChannelUnavailable
	}
	if err != nil {
		return nil, nil, err
	}
	if !l.Offered {
		return nil, nil, chat.ErrChannelUnavailable
	}
	p, err := s.activePeer(ctx, l.ServerID)
	if err != nil {
		return nil, nil, err
	}
	return l, p, nil
}

// member returns the acting user; only this server's own members can write
// in copies (others write on their home server).
func (s *Service) member(ctx context.Context, a chat.Actor) (*store.User, error) {
	u, err := s.Store.GetUser(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	if u.HomeServerID != nil {
		return nil, ErrNotHomeMember
	}
	return u, nil
}

// Send implements chat.Remote.
func (s *Service) Send(ctx context.Context, a chat.Actor, n store.NewMessage) (*store.Message, error) {
	l, p, err := s.link(ctx, n.Target.ChannelID)
	if err != nil {
		return nil, err
	}
	u, err := s.member(ctx, a)
	if err != nil {
		return nil, err
	}
	e, err := s.newExporter(ctx)
	if err != nil {
		return nil, err
	}
	key, _ := e.user(u.ID)
	req := SendRequest{
		ChannelID: l.RemoteChannelID, Author: key, Content: e.content(n.Content), ReplyToID: n.ReplyToID,
		MentionsEveryone: n.MentionsEveryone, Attachments: []File{},
	}
	for _, fid := range n.AttachmentIDs {
		f, err := s.Store.GetFile(ctx, fid)
		if err != nil || f.Purpose != files.PurposeAttachment || f.UploaderID == nil || *f.UploaderID != u.ID || f.ExpiresAt == nil {
			return nil, store.ErrAttachmentUnavailable
		}
		if err := s.Redis.Set(ctx, grantKey(p.ServerID, f.ID), 1, grantTTL).Err(); err != nil {
			return nil, err
		}
		req.Attachments = append(req.Attachments, wireFile(f))
	}
	req.Users = e.users
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	req.ID = id.String()
	done := s.beginForward(req.ID)
	defer done()
	if err := s.Redis.Set(ctx, forwardKey(req.ID), 1, forwardTTL).Err(); err != nil {
		return nil, err
	}
	var resp MessageResponse
	if err := s.Fed.Call(ctx, p, PathSend, req, &resp); err != nil {
		return nil, hostError(err)
	}
	created := resp.Message.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	n.ID, n.CreatedAt = req.ID, &created
	m, err := s.Store.CreateMessage(ctx, n)
	if errors.Is(err, store.ErrConflict) {
		return s.Store.GetMessage(ctx, req.ID)
	}
	return m, err
}

// Edit implements chat.Remote.
func (s *Service) Edit(ctx context.Context, a chat.Actor, m *store.Message, content string, everyone bool, mentions []string) (*store.Message, error) {
	l, p, err := s.link(ctx, *m.ChannelID)
	if err != nil {
		return nil, err
	}
	u, err := s.member(ctx, a)
	if err != nil {
		return nil, err
	}
	e, err := s.newExporter(ctx)
	if err != nil {
		return nil, err
	}
	key, _ := e.user(u.ID)
	req := EditRequest{ChannelID: l.RemoteChannelID, ID: m.ID, Author: key, Content: e.content(content), MentionsEveryone: everyone}
	req.Users = e.users
	if err := s.Fed.Call(ctx, p, PathEdit, req, nil); err != nil {
		return nil, hostError(err)
	}
	return s.Store.EditMessage(ctx, m.ID, content, everyone, mentions, nil)
}

// Delete implements chat.Remote.
func (s *Service) Delete(ctx context.Context, a chat.Actor, m *store.Message) (bool, error) {
	if m.AuthorID == nil {
		return false, nil
	}
	author, err := s.Store.GetUser(ctx, *m.AuthorID)
	if err != nil || author.HomeServerID != nil {
		// Messages of other servers' users are only removed here.
		return false, nil
	}
	l, p, err := s.link(ctx, *m.ChannelID)
	if errors.Is(err, chat.ErrChannelUnavailable) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	actor, err := s.Store.GetUser(ctx, a.UserID)
	if err != nil {
		return false, err
	}
	e, err := s.newExporter(ctx)
	if err != nil {
		return false, err
	}
	key, _ := e.user(actor.ID)
	e.user(author.ID)
	if actor.HomeServerID != nil {
		// Moderators from other servers act for this server: the request
		// names the author, whose server this is.
		key = author.ID
	}
	req := DeleteRequest{ChannelID: l.RemoteChannelID, ID: m.ID, Actor: key, Users: e.users}
	if err := s.Fed.Call(ctx, p, PathDelete, req, nil); err != nil {
		if ae, ok := apperr.As(err); ok && ae.Status == 404 && ae.Code == apperr.ErrNotFound.Code {
			// Already gone on the host.
			return true, nil
		}
		return false, hostError(err)
	}
	return true, nil
}

// React implements chat.Remote.
func (s *Service) React(ctx context.Context, a chat.Actor, m *store.Message, emoji string, add bool) error {
	l, p, err := s.link(ctx, *m.ChannelID)
	if err != nil {
		if !add && errors.Is(err, chat.ErrChannelUnavailable) {
			return nil
		}
		return err
	}
	u, err := s.member(ctx, a)
	if err != nil {
		return err
	}
	e, err := s.newExporter(ctx)
	if err != nil {
		return err
	}
	key, _ := e.user(u.ID)
	req := ReactRequest{ChannelID: l.RemoteChannelID, ID: m.ID, User: key, Users: e.users, Emoji: emoji, Add: add}
	if err := s.Fed.Call(ctx, p, PathReact, req, nil); err != nil {
		return hostError(err)
	}
	return nil
}
