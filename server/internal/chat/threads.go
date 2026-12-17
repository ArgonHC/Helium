package chat

import (
	"context"
	"errors"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// MaxPins is the number of messages that can be pinned per conversation.
const MaxPins = 50

// EventDMRead tells a DM participant how far the other participant has read.
// It is only sent when both participants share read receipts.
const EventDMRead = "dm.read"

// ErrPinLimit is returned when a conversation already has MaxPins pins.
var ErrPinLimit = apperr.BadRequest("pin_limit", "This conversation already has the maximum number of pinned messages.")

// Pin pins or unpins a message. Channel messages need MANAGE_MESSAGES; both
// participants of a direct conversation can pin. Repeating a call that
// changes nothing returns the message without an event.
func (s *Service) Pin(ctx context.Context, a Actor, id string, pin bool) (*View, error) {
	m, perms, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	t := targetOf(m)
	if t.ChannelID != "" && !perms.Has(rbac.ManageMessages) {
		return nil, apperr.ErrForbidden
	}
	if t.DMID != "" && a.TimedOut() {
		return nil, ErrTimedOut
	}
	if (m.PinnedAt != nil) == pin {
		v := s.View(m)
		return &v, nil
	}
	var by *string
	if pin {
		by = &a.UserID
	}
	if err := s.Store.SetPinned(ctx, id, by, MaxPins); errors.Is(err, store.ErrPinLimit) {
		return nil, ErrPinLimit
	} else if err != nil {
		return nil, err
	}
	if t.ChannelID != "" {
		action := "message.unpinned"
		if pin {
			action = "message.pinned"
		}
		s.Audit.Log(ctx, audit.Event{Action: action, Outcome: audit.Success, TargetType: "message", TargetID: id,
			Metadata: map[string]any{"channel_id": t.ChannelID}})
	}
	updated, err := s.Store.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	v := s.View(updated)
	s.publishUpdate(ctx, EventMessageUpdated, v, t)
	return &v, nil
}

// Pins returns the pinned messages of a conversation, latest pin first.
func (s *Service) Pins(ctx context.Context, a Actor, t store.Target) ([]View, error) {
	if err := s.Target(ctx, a, t); err != nil {
		return nil, err
	}
	msgs, err := s.Store.ListPins(ctx, t)
	if err != nil {
		return nil, err
	}
	return s.Views(msgs), nil
}

// Thread is a message with its replies.
type Thread struct {
	Message View   `json:"message"`
	Replies []View `json:"replies"`
}

// Replies returns a message and a page of its replies, oldest first.
func (s *Service) Replies(ctx context.Context, a Actor, id, after string, limit int) (*Thread, error) {
	m, _, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	msgs, err := s.Store.ListReplies(ctx, id, after, limit)
	if err != nil {
		return nil, err
	}
	return &Thread{Message: s.View(m), Replies: s.Views(msgs)}, nil
}

// publishRoot sends the current state of a replied-to message, so clients
// see its new reply count.
func (s *Service) publishRoot(ctx context.Context, rootID string, t store.Target) {
	root, err := s.Store.GetMessage(ctx, rootID)
	if err != nil || root.DeletedAt != nil {
		return
	}
	s.publishUpdate(ctx, EventMessageUpdated, s.View(root), t)
}

// MediaView is an attachment of a conversation with the message it belongs to.
type MediaView struct {
	MessageID  string         `json:"message_id"`
	AuthorID   *string        `json:"author_id"`
	CreatedAt  time.Time      `json:"created_at"`
	Attachment AttachmentView `json:"attachment"`
}

// Media lists the attachments of a conversation, newest first. With
// mediaOnly only images and videos are returned.
func (s *Service) Media(ctx context.Context, a Actor, t store.Target, before string, mediaOnly bool, limit int) ([]MediaView, error) {
	if err := s.Target(ctx, a, t); err != nil {
		return nil, err
	}
	items, err := s.Store.ListMedia(ctx, t, before, mediaOnly, limit)
	if err != nil {
		return nil, err
	}
	out := make([]MediaView, len(items))
	for i, it := range items {
		f := it.File
		out[i] = MediaView{MessageID: it.MessageID, AuthorID: it.AuthorID, CreatedAt: it.CreatedAt, Attachment: AttachmentView{
			ID: f.ID, Name: f.OriginalName, MimeType: f.MimeType, Size: f.SizeBytes, Width: f.Width, Height: f.Height, URL: s.Files.URL(f.ID),
		}}
	}
	return out, nil
}

// publishDMRead tells the other participant of a DM how far userID has read,
// if both share read receipts.
func (s *Service) publishDMRead(ctx context.Context, dmID, userID, messageID string) {
	d, err := s.Store.GetDM(ctx, dmID)
	if err != nil {
		return
	}
	other := d.Other(userID)
	if ok, err := s.Store.ReadReceiptsEnabled(ctx, userID, other); err != nil || !ok {
		return
	}
	s.Publisher.PublishUsers([]string{other}, EventDMRead, map[string]any{
		"dm_id": dmID, "user_id": userID, "last_read_message_id": messageID,
	})
}
