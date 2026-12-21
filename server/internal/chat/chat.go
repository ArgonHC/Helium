// Package chat implements text messaging in channels and direct
// conversations: validation, permissions, mentions, slow mode, read states
// and the events that are published to connected clients.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/settings"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Limits of a message.
const (
	MaxContentRunes = 4000
	MaxAttachments  = 10
	MaxMentions     = 50
	// MaxReactionEmojis is the number of different emojis one message can carry.
	MaxReactionEmojis = 20
	maxPreviewURLs    = 3
)

// Event types published by the service.
const (
	EventMessageCreated   = "message.created"
	EventMessageUpdated   = "message.updated"
	EventMessageDeleted   = "message.deleted"
	EventReadStateUpdated = "read_state.updated"
	EventDMCreated        = "dm.created"
	EventReactionAdded    = "reaction.added"
	EventReactionRemoved  = "reaction.removed"
)

// Publisher delivers events to connected clients.
type Publisher interface {
	// PublishChannel sends an event to all connected users that can view
	// the channel.
	PublishChannel(channelID, typ string, data any)
	// PublishUsers sends an event to all connections of the given users.
	PublishUsers(userIDs []string, typ string, data any)
	// Online reports whether a user has at least one connection.
	Online(userID string) bool
}

// Notification is a push notification for an offline user.
type Notification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
	// Kind is dm, mention, message (a channel the user follows completely),
	// event or missed_call.
	Kind string `json:"kind"`
	// Target is the conversation, whose mute and level settings apply.
	Target store.Target `json:"-"`
}

// Notifier sends push notifications.
type Notifier interface {
	Notify(ctx context.Context, userIDs []string, n Notification)
}

// Previewer resolves link previews and attaches them to a message. It
// returns true if at least one preview was attached.
type Previewer interface {
	Attach(ctx context.Context, messageID string, urls []string) bool
}

// Roles resolves the roles of a user (for permission checks of mentioned
// users who are not connected).
type Roles interface {
	Roles(ctx context.Context, userID string) ([]rbac.Role, error)
}

// Remote carries out changes in local copies of channels that another
// server owns (shared channels): the owning server applies them first.
// Each method stores the result locally once the owner accepted it.
type Remote interface {
	// Send forwards a new message and stores the accepted message.
	Send(ctx context.Context, a Actor, n store.NewMessage) (*store.Message, error)
	// Edit forwards an edit of the actor's message and stores it.
	Edit(ctx context.Context, a Actor, m *store.Message, content string, everyone bool, mentions []string) (*store.Message, error)
	// Delete forwards a deletion when the owner must apply it (the author
	// is a member of this server) and reports whether it did; other
	// messages are only removed here.
	Delete(ctx context.Context, a Actor, m *store.Message) (bool, error)
	// React forwards a reaction change.
	React(ctx context.Context, a Actor, m *store.Message, emoji string, add bool) error
}

// Service implements messaging.
type Service struct {
	Store     *store.Store
	Channels  *channels.Service
	Files     *files.Service
	Settings  *settings.Service
	Limiter   *ratelimit.Limiter
	Audit     *audit.Logger
	Publisher Publisher
	Notifier  Notifier  // optional
	Previewer Previewer // optional
	Roles     Roles
	Remote    Remote // optional: shared channels of other servers
	Log       *slog.Logger

	filter wordFilter
	sent   atomic.Uint64
}

// MessagesSent counts messages created since the server started.
func (s *Service) MessagesSent() uint64 { return s.sent.Load() }

// Actor is the user performing an action.
type Actor struct {
	channels.Subject
	Name string
}

// Errors returned to clients.
var (
	ErrEmptyMessage   = apperr.Invalid("content", "A message needs text or an attachment.")
	ErrTooLong        = apperr.Invalid("content", "A message can have at most 4000 characters.")
	ErrTooManyFiles   = apperr.Invalid("attachment_ids", "A message can have at most 10 attachments.")
	ErrBadAttachment  = apperr.Invalid("attachment_ids", "An attachment is not available. Upload it again.")
	ErrNotTextChannel = apperr.BadRequest("not_text_channel", "Messages cannot be sent to this channel.")
	ErrDMUnavailable  = apperr.Forbidden("dm_unavailable", "You cannot send direct messages to this user.")
	ErrNotAuthor      = apperr.Forbidden("not_author", "Only the author can edit this message.")
	ErrBadEmoji       = apperr.Invalid("emoji", "This is not a supported emoji.")
	ErrReactionLimit  = apperr.BadRequest("reaction_limit", "This message already has the maximum number of different reactions.")
	ErrTimedOut       = apperr.Forbidden("timed_out", "You are timed out and cannot do this right now.")
	// ErrChannelUnavailable: the server that owns a shared channel stopped
	// sharing it (or is no longer connected); its history stays readable.
	ErrChannelUnavailable = apperr.Forbidden("shared_channel_unavailable", "This channel is no longer shared with this server. You can still read it.")
	// ErrRemoteCustomEmoji: custom emojis exist only on their own server.
	ErrRemoteCustomEmoji = apperr.Invalid("emoji", "Custom emojis of this server cannot be used in channels of other servers.")
	// ErrNotEditable: messages created by an app (dice rolls) keep their
	// content.
	ErrNotEditable = apperr.Forbidden("message_not_editable", "This message cannot be edited.")
	// ErrAppRemote: app messages cannot be sent to copies of another
	// server's channel.
	ErrAppRemote = apperr.BadRequest("app_shared_channel", "This is not available in channels shared by another server.")
)

// linked returns whether a channel is a copy of another server's channel
// and fails when that server no longer shares it.
func (s *Service) linked(channelID string) (bool, error) {
	if s.Remote == nil {
		return false, nil
	}
	_, available, ok := s.Channels.Linked(channelID)
	if !ok {
		return false, nil
	}
	if !available {
		return true, ErrChannelUnavailable
	}
	return true, nil
}

var (
	mentionRe = regexp.MustCompile(`<@([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>`)
	// roleMentionRe matches role mentions (<@&role-id>).
	roleMentionRe = regexp.MustCompile(`<@&([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>`)
	everyone      = regexp.MustCompile(`(^|[^\w<])@everyone\b`)
	urlRe         = regexp.MustCompile(`(?i)(^|[\s(])(https?://[^\s<>"'` + "`" + `]+)`)
	codeRe        = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")
)

// ---------------------------------------------------------------------------
// Targets and permissions
// ---------------------------------------------------------------------------

// channelPerms returns the actor's permissions in a channel that can hold
// messages, or an error if it does not exist or is not visible.
func (s *Service) channelPerms(a Actor, channelID string) (store.Channel, rbac.Permissions, error) {
	c, ok := s.Channels.Get(channelID)
	if !ok {
		return c, 0, apperr.ErrNotFound
	}
	p := s.Channels.Permissions(a.Subject, channelID)
	if !s.Channels.CanView(a.Subject, channelID) {
		return c, 0, apperr.ErrNotFound
	}
	if c.Kind == store.ChannelCategory {
		return c, 0, ErrNotTextChannel
	}
	return c, p, nil
}

// dm loads a DM conversation of the actor.
func (s *Service) dm(ctx context.Context, a Actor, dmID string) (*store.DM, error) {
	d, err := s.Store.GetDM(ctx, dmID)
	if err != nil || !d.Has(a.UserID) {
		return nil, apperr.ErrNotFound
	}
	return d, nil
}

// Target resolves and authorizes a conversation for reading.
func (s *Service) Target(ctx context.Context, a Actor, t store.Target) error {
	if t.ChannelID != "" {
		_, _, err := s.channelPerms(a, t.ChannelID)
		return err
	}
	_, err := s.dm(ctx, a, t.DMID)
	return err
}

// ---------------------------------------------------------------------------
// Content parsing
// ---------------------------------------------------------------------------

func normalize(content string) (string, error) {
	content = strings.ToValidUTF8(content, "�")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, content)
	content = strings.TrimSpace(content)
	if utf8.RuneCountInString(content) > MaxContentRunes {
		return "", ErrTooLong
	}
	return content, nil
}

// parseMentions extracts user mentions (outside code) and @everyone.
func parseMentions(content string) (ids []string, everyoneMention bool) {
	text := codeRe.ReplaceAllString(content, " ")
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		id := strings.ToLower(m[1])
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		if len(ids) >= MaxMentions {
			break
		}
	}
	return ids, everyone.MatchString(text)
}

// parseRoleMentions extracts role mentions (outside code).
func parseRoleMentions(content string) []string {
	var ids []string
	text := codeRe.ReplaceAllString(content, " ")
	for _, m := range roleMentionRe.FindAllStringSubmatch(text, -1) {
		id := strings.ToLower(m[1])
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		if len(ids) >= MaxMentions {
			break
		}
	}
	return ids
}

// extractURLs returns up to three http(s) URLs outside code blocks. URLs in
// angle brackets (<https://...>) are not previewed.
func extractURLs(content string) []string {
	text := codeRe.ReplaceAllString(content, " ")
	var out []string
	for _, m := range urlRe.FindAllStringSubmatch(text, -1) {
		u := strings.TrimRight(m[2], ".,;:!?)]}*_~")
		if len(u) > 2048 || slices.Contains(out, u) {
			continue
		}
		out = append(out, u)
		if len(out) == maxPreviewURLs {
			break
		}
	}
	return out
}

// ParseMentions extracts user mentions (outside code) and @everyone.
func ParseMentions(content string) (ids []string, everyoneMention bool) {
	return parseMentions(content)
}

// validMentions keeps mentions of active users; in channels only users that
// can view the channel are kept. In shared channels, users of the other
// servers can be mentioned too.
func (s *Service) validMentions(ctx context.Context, ids []string, channelID string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	active, err := s.Store.ActiveUserIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	if channelID == "" {
		return active, nil
	}
	var out []string
	for _, id := range active {
		if s.userCanView(ctx, id, channelID) {
			out = append(out, id)
		}
	}
	if s.Channels.Federated(channelID) {
		remote, err := s.Store.RemoteUserIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		out = append(out, remote...)
	}
	return out, nil
}

// mentionableRoles keeps the mentioned roles that an author may mention:
// roles that allow mentions, and with all (MENTION_EVERYONE) every role.
// Unknown roles are dropped.
func (s *Service) mentionableRoles(ctx context.Context, ids []string, all bool) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	roles, err := s.Store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		i := slices.IndexFunc(roles, func(r store.Role) bool { return r.ID == id })
		if i >= 0 && (all || roles[i].Mentionable) {
			out = append(out, id)
		}
	}
	return out, nil
}

// roleMembers returns the members of roles who can view a channel.
func (s *Service) roleMembers(ctx context.Context, roleIDs []string, channelID string) ([]string, error) {
	members, err := s.Store.RoleMembers(ctx, roleIDs)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range members {
		sub := channels.Subject{UserID: m.ID, IsGuest: m.IsGuest}
		for _, r := range m.Roles {
			sub.Roles = append(sub.Roles, rbac.Role{ID: r.ID, Permissions: rbac.Permissions(r.Permissions), Position: r.Position})
		}
		if s.Channels.CanView(sub, channelID) {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// copyOf reports whether a channel is a local copy of another server's
// channel. Roles exist per server, so role mentions do not work there.
func (s *Service) copyOf(channelID string) bool {
	if s.Remote == nil {
		return false
	}
	_, _, ok := s.Channels.Linked(channelID)
	return ok
}

// withMembers adds the members of mentioned roles to the mentioned users
// (without duplicates and without the author).
func withMembers(mentions, members []string, authorID string) []string {
	out := slices.Clone(mentions)
	for _, id := range members {
		if id != authorID && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ValidMentions is validMentions for the shared channel service.
func (s *Service) ValidMentions(ctx context.Context, ids []string, channelID string) ([]string, error) {
	return s.validMentions(ctx, ids, channelID)
}

func (s *Service) userCanView(ctx context.Context, userID, channelID string) bool {
	u, err := s.Store.GetUser(ctx, userID)
	if err != nil {
		return false
	}
	roles, err := s.Roles.Roles(ctx, userID)
	if err != nil {
		return false
	}
	return s.Channels.CanView(channels.Subject{UserID: userID, Roles: roles, IsGuest: u.IsGuest}, channelID)
}

// ---------------------------------------------------------------------------
// Sending
// ---------------------------------------------------------------------------

// SendInput is a new message.
type SendInput struct {
	Target        store.Target
	Content       string
	ReplyToID     *string
	AttachmentIDs []string
	Nonce         string // echoed to the sender for optimistic UI
	// App marks a message created by an app for the actor (a dice roll);
	// Content is its plain text form.
	App *AppData
}

// AppData is the data an app attaches to a message.
type AppData struct {
	ID   string
	Data json.RawMessage
}

// Send validates and stores a message and publishes it.
func (s *Service) Send(ctx context.Context, a Actor, in SendInput) (*View, error) {
	if a.TimedOut() {
		return nil, ErrTimedOut
	}
	if ok, retry, err := s.Limiter.Allow(ctx, "msg:"+a.UserID, ratelimit.MessageSend); err == nil && !ok {
		return nil, apperr.RateLimited(retry)
	}
	content, err := normalize(in.Content)
	if err != nil {
		return nil, err
	}
	if len(in.AttachmentIDs) > MaxAttachments {
		return nil, ErrTooManyFiles
	}
	if content == "" && len(in.AttachmentIDs) == 0 {
		return nil, ErrEmptyMessage
	}
	mentions, everyoneMention := parseMentions(content)
	roleIDs := parseRoleMentions(content)
	var mentionRoles, members []string
	embed := true
	var recipients []string // users to notify by push
	bypassFilter := a.Base().Has(rbac.ManageMessages)

	if in.Target.ChannelID != "" {
		c, perms, err := s.channelPerms(a, in.Target.ChannelID)
		if err != nil {
			return nil, err
		}
		if !perms.Has(rbac.SendMessages) {
			return nil, apperr.ErrForbidden
		}
		if len(in.AttachmentIDs) > 0 && !perms.Has(rbac.AttachFiles) {
			return nil, apperr.Forbidden("attach_forbidden", "You cannot attach files in this channel.")
		}
		if !perms.Has(rbac.MentionEveryone) {
			everyoneMention = false
		}
		embed = perms.Has(rbac.EmbedLinks)
		bypassFilter = perms.Has(rbac.ManageMessages)
		if c.SlowmodeSeconds > 0 && !perms.Has(rbac.BypassChannelLimits) {
			last, err := s.Store.LastMessageAt(ctx, c.ID, a.UserID)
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
		if mentions, err = s.validMentions(ctx, mentions, c.ID); err != nil {
			return nil, err
		}
		if !s.copyOf(c.ID) {
			if mentionRoles, err = s.mentionableRoles(ctx, roleIDs, perms.Has(rbac.MentionEveryone)); err != nil {
				return nil, err
			}
			if members, err = s.roleMembers(ctx, mentionRoles, c.ID); err != nil {
				return nil, err
			}
		}
		recipients = withMembers(mentions, members, a.UserID)
	} else {
		d, err := s.dm(ctx, a, in.Target.DMID)
		if err != nil {
			return nil, err
		}
		if !a.Base().Has(rbac.DirectMessages) {
			return nil, ErrDMUnavailable
		}
		other := d.Other(a.UserID)
		if active, err := s.Store.ActiveUserIDs(ctx, []string{other}); err != nil {
			return nil, err
		} else if len(active) == 0 {
			return nil, ErrDMUnavailable
		}
		everyoneMention = false
		if mentions, err = s.validMentions(ctx, mentions, ""); err != nil {
			return nil, err
		}
		// Only the participants can be mentioned in a DM.
		mentions = slices.DeleteFunc(mentions, func(id string) bool { return id != other && id != a.UserID })
		recipients = []string{other}
	}
	if err := s.checkWords(ctx, content, bypassFilter); err != nil {
		return nil, err
	}

	authorID := a.UserID
	nm := store.NewMessage{
		Target: in.Target, AuthorID: &authorID, Kind: "default", Content: content,
		ReplyToID: in.ReplyToID, MentionsEveryone: everyoneMention, Mentions: mentions,
		MentionRoles: mentionRoles, RoleMembers: members,
		AttachmentIDs: in.AttachmentIDs,
	}
	if in.App != nil {
		nm.AppID, nm.AppData = &in.App.ID, in.App.Data
	}
	var m *store.Message
	if remote, rerr := s.linked(in.Target.ChannelID); rerr != nil {
		return nil, rerr
	} else if remote {
		if in.App != nil {
			return nil, ErrAppRemote
		}
		m, err = s.Remote.Send(ctx, a, nm)
	} else {
		m, err = s.Store.CreateMessage(ctx, nm)
	}
	if errors.Is(err, store.ErrAttachmentUnavailable) {
		return nil, ErrBadAttachment
	}
	if err != nil {
		return nil, err
	}
	s.sent.Add(1)
	v := s.View(m)
	v.Nonce = in.Nonce
	s.publishCreated(ctx, v, in.Target)
	if m.ReplyToID != nil {
		s.publishRoot(ctx, *m.ReplyToID, in.Target)
	}
	if err := s.Store.MarkRead(ctx, a.UserID, in.Target, m.ID); err == nil && in.Target.DMID != "" {
		s.publishDMRead(ctx, in.Target.DMID, a.UserID, m.ID)
	}

	s.notify(a, v, in.Target, recipients)
	if embed && s.Previewer != nil {
		if urls := extractURLs(content); len(urls) > 0 {
			go s.attachPreviews(m.ID, in.Target, urls)
		}
	}
	return &v, nil
}

// SendWebhook posts a message from an incoming webhook into its channel.
// name overrides the webhook's name for this message. Webhook messages may
// mention users and roles that allow mentions but not everyone; the word
// filter does not apply because administrators set webhooks up.
func (s *Service) SendWebhook(ctx context.Context, hook *store.Webhook, name, content string) (*View, error) {
	content, err := normalize(content)
	if err != nil {
		return nil, err
	}
	if content == "" {
		return nil, ErrEmptyMessage
	}
	if c, ok := s.Channels.Get(hook.ChannelID); !ok || c.Kind != "text" {
		return nil, apperr.ErrNotFound
	}
	if name == "" {
		name = hook.Name
	}
	mentions, _ := parseMentions(content)
	if mentions, err = s.validMentions(ctx, mentions, hook.ChannelID); err != nil {
		return nil, err
	}
	var mentionRoles, members []string
	if !s.copyOf(hook.ChannelID) {
		if mentionRoles, err = s.mentionableRoles(ctx, parseRoleMentions(content), false); err != nil {
			return nil, err
		}
		if members, err = s.roleMembers(ctx, mentionRoles, hook.ChannelID); err != nil {
			return nil, err
		}
	}
	target := store.Target{ChannelID: hook.ChannelID}
	m, err := s.Store.CreateMessage(ctx, store.NewMessage{
		Target: target, Kind: "default", Content: content, Mentions: mentions,
		MentionRoles: mentionRoles, RoleMembers: members,
		WebhookID: &hook.ID, AuthorName: &name,
	})
	if err != nil {
		return nil, err
	}
	s.sent.Add(1)
	v := s.View(m)
	s.publishCreated(ctx, v, target)
	s.notify(Actor{Name: name}, v, target, withMembers(mentions, members, ""))
	if s.Previewer != nil {
		if urls := extractURLs(content); len(urls) > 0 {
			go s.attachPreviews(m.ID, target, urls)
		}
	}
	return &v, nil
}

func (s *Service) publishCreated(ctx context.Context, v View, t store.Target) {
	if t.ChannelID != "" {
		s.Publisher.PublishChannel(t.ChannelID, EventMessageCreated, v)
		return
	}
	if d, err := s.Store.GetDM(ctx, t.DMID); err == nil {
		s.Publisher.PublishUsers([]string{d.UserLowID, d.UserHighID}, EventMessageCreated, v)
	}
}

func (s *Service) publishUpdate(ctx context.Context, typ string, data any, t store.Target) {
	if t.ChannelID != "" {
		s.Publisher.PublishChannel(t.ChannelID, typ, data)
		return
	}
	if d, err := s.Store.GetDM(ctx, t.DMID); err == nil {
		s.Publisher.PublishUsers([]string{d.UserLowID, d.UserHighID}, typ, data)
	}
}

func (s *Service) attachPreviews(messageID string, t store.Target, urls []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !s.Previewer.Attach(ctx, messageID, urls) {
		return
	}
	m, err := s.Store.GetMessage(ctx, messageID)
	if err != nil || m.DeletedAt != nil {
		return
	}
	s.publishUpdate(ctx, EventMessageUpdated, s.View(m), t)
}

// notify sends push notifications to recipients that are not connected:
// mentioned users and DM partners, and in channels the members that follow
// every message (level "all"). The push service applies mutes, quiet hours
// and do not disturb.
func (s *Service) notify(a Actor, v View, t store.Target, recipients []string) {
	if s.Notifier == nil {
		return
	}
	var offline []string
	for _, id := range recipients {
		if id != a.UserID && !s.Publisher.Online(id) {
			offline = append(offline, id)
		}
	}
	if len(offline) == 0 && t.ChannelID == "" {
		return
	}
	body := v.Content
	if body == "" && len(v.Attachments) > 0 {
		body = v.Attachments[0].Name
	}
	if utf8.RuneCountInString(body) > 140 {
		body = string([]rune(body)[:139]) + "…"
	}
	n := Notification{Title: a.Name, Body: body, Target: t}
	if t.ChannelID != "" {
		c, _ := s.Channels.Get(t.ChannelID)
		n.Title = a.Name + " · #" + c.Name
		n.URL = "/channels/" + t.ChannelID + "?message=" + v.ID
		n.Tag = "channel:" + t.ChannelID
		n.Kind = "mention"
	} else {
		n.URL = "/dms/" + t.DMID + "?message=" + v.ID
		n.Tag = "dm:" + t.DMID
		n.Kind = "dm"
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if len(offline) > 0 {
			s.Notifier.Notify(ctx, offline, n)
		}
		if t.ChannelID == "" {
			return
		}
		ids, err := s.Store.ChannelFollowers(ctx, t.ChannelID)
		if err != nil {
			return
		}
		var followers []string
		for _, id := range ids {
			if id != a.UserID && !slices.Contains(recipients, id) && !s.Publisher.Online(id) && s.userCanView(ctx, id, t.ChannelID) {
				followers = append(followers, id)
			}
		}
		if len(followers) > 0 {
			n.Kind = "message"
			s.Notifier.Notify(ctx, followers, n)
		}
	}()
}

// ---------------------------------------------------------------------------
// Editing and deleting
// ---------------------------------------------------------------------------

func targetOf(m *store.Message) store.Target {
	if m.ChannelID != nil {
		return store.Target{ChannelID: *m.ChannelID}
	}
	return store.Target{DMID: *m.DMID}
}

// load returns a message the actor can see.
func (s *Service) load(ctx context.Context, a Actor, id string) (*store.Message, rbac.Permissions, error) {
	m, err := s.Store.GetMessage(ctx, id)
	if err != nil || m.DeletedAt != nil {
		return nil, 0, apperr.ErrNotFound
	}
	if m.ChannelID != nil {
		_, p, err := s.channelPerms(a, *m.ChannelID)
		return m, p, err
	}
	if _, err := s.dm(ctx, a, *m.DMID); err != nil {
		return nil, 0, err
	}
	return m, 0, nil
}

// Edit changes the content of the actor's own message.
func (s *Service) Edit(ctx context.Context, a Actor, id, content string) (*View, error) {
	m, perms, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if m.AuthorID == nil || *m.AuthorID != a.UserID || m.Kind != "default" {
		return nil, ErrNotAuthor
	}
	if m.AppID != nil {
		return nil, ErrNotEditable
	}
	if a.TimedOut() {
		return nil, ErrTimedOut
	}
	if ok, retry, err := s.Limiter.Allow(ctx, "msg:"+a.UserID, ratelimit.MessageSend); err == nil && !ok {
		return nil, apperr.RateLimited(retry)
	}
	content, err = normalize(content)
	if err != nil {
		return nil, err
	}
	if content == "" && len(m.Attachments) == 0 {
		return nil, ErrEmptyMessage
	}
	mentions, everyoneMention := parseMentions(content)
	var mentionRoles []string
	t := targetOf(m)
	embed := true
	if t.ChannelID != "" {
		if !perms.Has(rbac.MentionEveryone) {
			everyoneMention = false
		}
		embed = perms.Has(rbac.EmbedLinks)
		if mentions, err = s.validMentions(ctx, mentions, t.ChannelID); err != nil {
			return nil, err
		}
		if !s.copyOf(t.ChannelID) {
			if mentionRoles, err = s.mentionableRoles(ctx, parseRoleMentions(content), perms.Has(rbac.MentionEveryone)); err != nil {
				return nil, err
			}
		}
	} else {
		everyoneMention = false
		d, _ := s.Store.GetDM(ctx, t.DMID)
		mentions = slices.DeleteFunc(mentions, func(id string) bool { return d == nil || !d.Has(id) })
	}
	bypass := a.Base().Has(rbac.ManageMessages) || (t.ChannelID != "" && perms.Has(rbac.ManageMessages))
	if err := s.checkWords(ctx, content, bypass); err != nil {
		return nil, err
	}
	var updated *store.Message
	if remote, rerr := s.linked(t.ChannelID); rerr != nil {
		return nil, rerr
	} else if remote {
		updated, err = s.Remote.Edit(ctx, a, m, content, everyoneMention, mentions)
	} else {
		updated, err = s.Store.EditMessage(ctx, id, content, everyoneMention, mentions, mentionRoles)
	}
	if err != nil {
		return nil, err
	}
	v := s.View(updated)
	s.publishUpdate(ctx, EventMessageUpdated, v, t)
	if embed && s.Previewer != nil {
		if urls := extractURLs(content); len(urls) > 0 {
			go s.attachPreviews(id, t, urls)
		}
	}
	return &v, nil
}

// Delete removes a message. Authors can delete their own messages;
// moderators with MANAGE_MESSAGES can delete any channel message.
func (s *Service) Delete(ctx context.Context, a Actor, id string) error {
	m, perms, err := s.load(ctx, a, id)
	if err != nil {
		return err
	}
	own := m.AuthorID != nil && *m.AuthorID == a.UserID
	if !own && (m.ChannelID == nil || !perms.Has(rbac.ManageMessages)) {
		return apperr.ErrForbidden
	}
	linked := false
	if m.ChannelID != nil && s.Remote != nil {
		if _, _, linked = s.Channels.Linked(*m.ChannelID); linked {
			// Messages of this server's members are deleted on the owning
			// server too; other messages only disappear here.
			if _, err := s.Remote.Delete(ctx, a, m); err != nil {
				return err
			}
		}
	}
	by := a.UserID
	if _, err := s.Store.DeleteMessage(ctx, id, &by); err != nil {
		if linked && errors.Is(err, store.ErrNotFound) {
			// The owning server's update arrived first.
			return nil
		}
		return err
	}
	t := targetOf(m)
	if !own {
		s.Audit.Log(ctx, audit.Event{Action: "message.deleted", Outcome: audit.Success, TargetType: "message", TargetID: id,
			Metadata: map[string]any{"channel_id": t.ChannelID, "author_id": m.AuthorID}})
	}
	ev := map[string]any{"id": id}
	if t.ChannelID != "" {
		ev["channel_id"] = t.ChannelID
	} else {
		ev["dm_id"] = t.DMID
	}
	s.publishUpdate(ctx, EventMessageDeleted, ev, t)
	if m.ReplyToID != nil {
		s.publishRoot(ctx, *m.ReplyToID, t)
	}
	return nil
}

// React adds or removes the actor's reaction with one emoji. Adding needs
// SEND_MESSAGES in channels (or DIRECT_MESSAGES for conversations);
// removing one's own reaction is always possible while the message is
// visible. Repeating a call that changes nothing succeeds without an event.
func (s *Service) React(ctx context.Context, a Actor, id, emoji string, add bool) error {
	if !s.validReaction(ctx, emoji) {
		return ErrBadEmoji
	}
	m, perms, err := s.load(ctx, a, id)
	if err != nil {
		return err
	}
	t := targetOf(m)
	if add {
		if a.TimedOut() {
			return ErrTimedOut
		}
		if t.ChannelID != "" && !perms.Has(rbac.SendMessages) {
			return apperr.ErrForbidden
		}
		if t.DMID != "" && !a.Base().Has(rbac.DirectMessages) {
			return ErrDMUnavailable
		}
	}
	if ok, retry, err := s.Limiter.Allow(ctx, "react:"+a.UserID, ratelimit.Reaction); err == nil && !ok {
		return apperr.RateLimited(retry)
	}
	if remote, err := s.linked(t.ChannelID); err != nil {
		if add {
			return err
		}
	} else if remote {
		if _, custom := CustomEmojiID(emoji); custom && add {
			return ErrRemoteCustomEmoji
		}
		if err := s.Remote.React(ctx, a, m, emoji, add); err != nil {
			return err
		}
	}
	var changed bool
	typ := EventReactionAdded
	if add {
		changed, err = s.Store.AddReaction(ctx, id, a.UserID, emoji, MaxReactionEmojis)
		if errors.Is(err, store.ErrReactionLimit) {
			return ErrReactionLimit
		}
	} else {
		typ = EventReactionRemoved
		changed, err = s.Store.RemoveReaction(ctx, id, a.UserID, emoji)
	}
	if err != nil || !changed {
		return err
	}
	ev := map[string]any{"message_id": id, "user_id": a.UserID, "emoji": emoji}
	if t.ChannelID != "" {
		ev["channel_id"] = t.ChannelID
	} else {
		ev["dm_id"] = t.DMID
	}
	s.publishUpdate(ctx, typ, ev, t)
	return nil
}

// ---------------------------------------------------------------------------
// Reading
// ---------------------------------------------------------------------------

// List returns a page of messages.
func (s *Service) List(ctx context.Context, a Actor, t store.Target, p store.MessagePage) ([]View, error) {
	if err := s.Target(ctx, a, t); err != nil {
		return nil, err
	}
	msgs, err := s.Store.ListMessages(ctx, t, p)
	if err != nil {
		return nil, err
	}
	return s.Views(msgs), nil
}

// Get returns a single message.
func (s *Service) Get(ctx context.Context, a Actor, id string) (*View, error) {
	m, _, err := s.load(ctx, a, id)
	if err != nil {
		return nil, err
	}
	v := s.View(m)
	return &v, nil
}

// Search runs a full-text search over the actor's channels and DMs.
func (s *Service) Search(ctx context.Context, a Actor, query, channelID, authorID, before string, limit int) ([]View, error) {
	var chans, dms []string
	if channelID != "" {
		if _, _, err := s.channelPerms(a, channelID); err != nil {
			return nil, err
		}
		chans = []string{channelID}
	} else {
		chans = s.Channels.VisibleIDs(a.Subject)
		ids, err := s.Store.DMIDs(ctx, a.UserID)
		if err != nil {
			return nil, err
		}
		dms = ids
	}
	msgs, err := s.Store.SearchMessages(ctx, chans, dms, strings.TrimSpace(query), authorID, before, limit)
	if err != nil {
		return nil, err
	}
	return s.Views(msgs), nil
}

// Ack marks a conversation as read up to a message.
func (s *Service) Ack(ctx context.Context, a Actor, t store.Target, messageID string) error {
	if err := s.Target(ctx, a, t); err != nil {
		return err
	}
	m, err := s.Store.GetMessage(ctx, messageID)
	if err != nil || targetOf(m) != t {
		return apperr.ErrNotFound
	}
	if err := s.Store.MarkRead(ctx, a.UserID, t, messageID); err != nil {
		return err
	}
	ev := map[string]any{"last_read_message_id": messageID, "mention_count": 0}
	if t.ChannelID != "" {
		ev["channel_id"] = t.ChannelID
	} else {
		ev["dm_id"] = t.DMID
	}
	s.Publisher.PublishUsers([]string{a.UserID}, EventReadStateUpdated, ev)
	if t.DMID != "" {
		s.publishDMRead(ctx, t.DMID, a.UserID, messageID)
	}
	return nil
}

// ReadStates returns read states of all visible channels and DMs.
func (s *Service) ReadStates(ctx context.Context, a Actor) ([]store.ReadState, error) {
	return s.Store.ReadStates(ctx, a.UserID, s.Channels.VisibleIDs(a.Subject))
}

// ---------------------------------------------------------------------------
// Direct messages
// ---------------------------------------------------------------------------

// OpenDM returns (and creates) the conversation with another user.
func (s *Service) OpenDM(ctx context.Context, a Actor, otherID string) (*store.DM, bool, error) {
	if otherID == a.UserID {
		return nil, false, apperr.BadRequest("dm_self", "You cannot message yourself.")
	}
	if a.TimedOut() {
		return nil, false, ErrTimedOut
	}
	if !a.Base().Has(rbac.DirectMessages) {
		return nil, false, ErrDMUnavailable
	}
	active, err := s.Store.ActiveUserIDs(ctx, []string{otherID})
	if err != nil {
		return nil, false, err
	}
	if len(active) == 0 {
		return nil, false, apperr.ErrNotFound
	}
	return s.Store.GetOrCreateDM(ctx, a.UserID, otherID)
}

// SystemMessage posts a message without author (call notices).
func (s *Service) SystemMessage(ctx context.Context, t store.Target, kind, content string, authorID *string) (*View, error) {
	m, err := s.Store.CreateMessage(ctx, store.NewMessage{Target: t, AuthorID: authorID, Kind: kind, Content: content})
	if err != nil {
		return nil, err
	}
	v := s.View(m)
	s.publishCreated(ctx, v, t)
	return &v, nil
}

// ---------------------------------------------------------------------------
// Shared channels
// ---------------------------------------------------------------------------

// CheckWords applies the word filter (for messages from other servers).
func (s *Service) CheckWords(ctx context.Context, content string) error {
	return s.checkWords(ctx, content, false)
}

// Normalize cleans message content like Send does.
func Normalize(content string) (string, error) { return normalize(content) }

// Published tells clients about a message that the shared channel service
// stored: a copy of another server's message, or a message that a member
// of another server wrote in a channel of this server. live is false for
// history (no notifications or link previews).
func (s *Service) Published(ctx context.Context, m *store.Message, outcome int, live bool) {
	t := targetOf(m)
	switch outcome {
	case store.MirrorCreated:
		s.sent.Add(1)
		v := s.View(m)
		s.publishCreated(ctx, v, t)
		if m.ReplyToID != nil {
			s.publishRoot(ctx, *m.ReplyToID, t)
		}
		if live {
			name := "Helium"
			if m.AuthorName != nil {
				name = *m.AuthorName
			}
			a := Actor{Name: name}
			if m.AuthorID != nil {
				a.UserID = *m.AuthorID
				if u, err := s.Store.GetUser(ctx, *m.AuthorID); err == nil {
					a.Name = u.Name()
				}
			}
			s.notify(a, v, t, m.Mentions)
			if s.Previewer != nil {
				if urls := extractURLs(m.Content); len(urls) > 0 {
					go s.attachPreviews(m.ID, t, urls)
				}
			}
		}
	case store.MirrorUpdated, store.MirrorReactions:
		s.publishUpdate(ctx, EventMessageUpdated, s.View(m), t)
		if outcome == store.MirrorUpdated && live && s.Previewer != nil {
			if urls := extractURLs(m.Content); len(urls) > 0 {
				go s.attachPreviews(m.ID, t, urls)
			}
		}
	case store.MirrorDeleted:
		ev := map[string]any{"id": m.ID}
		if t.ChannelID != "" {
			ev["channel_id"] = t.ChannelID
		} else {
			ev["dm_id"] = t.DMID
		}
		s.publishUpdate(ctx, EventMessageDeleted, ev, t)
		if m.ReplyToID != nil {
			s.publishRoot(ctx, *m.ReplyToID, t)
		}
	}
}

// PublishReaction tells clients about a reaction that a member of another
// server added or removed.
func (s *Service) PublishReaction(ctx context.Context, m *store.Message, userID, emoji string, add bool) {
	typ := EventReactionRemoved
	if add {
		typ = EventReactionAdded
	}
	t := targetOf(m)
	ev := map[string]any{"message_id": m.ID, "user_id": userID, "emoji": emoji}
	if t.ChannelID != "" {
		ev["channel_id"] = t.ChannelID
	} else {
		ev["dm_id"] = t.DMID
	}
	s.publishUpdate(ctx, typ, ev, t)
}

// ValidReaction reports whether an emoji can be used as a reaction here.
func (s *Service) ValidReaction(ctx context.Context, emoji string) bool {
	return s.validReaction(ctx, emoji)
}
