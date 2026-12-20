package fedchat

import (
	"context"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Paths of the shared channel protocol (signed POST requests, see
// docs/api.md "Federation").
const (
	PathSubscribe   = "/api/federation/v1/channels/subscribe"
	PathUnsubscribe = "/api/federation/v1/channels/unsubscribe"
	PathEvents      = "/api/federation/v1/channels/events"
	PathSend        = "/api/federation/v1/channels/send"
	PathEdit        = "/api/federation/v1/channels/edit"
	PathDelete      = "/api/federation/v1/channels/delete"
	PathReact       = "/api/federation/v1/channels/react"
	PathFile        = "/api/federation/v1/files"
)

// User identifies a user across servers: their home server and their id
// there, plus the profile shown to others.
type User struct {
	ServerID    string  `json:"server_id"`
	UserID      string  `json:"user_id"`
	Username    string  `json:"username"`
	DisplayName *string `json:"display_name"`
	IsBot       bool    `json:"is_bot"`
	// Avatar can be downloaded from the sending server.
	Avatar *File `json:"avatar"`
}

// File is a file the receiver can download from the sending server.
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
	Width    *int   `json:"width,omitempty"`
	Height   *int   `json:"height,omitempty"`
	SHA256   string `json:"sha256"`
}

// Reaction lists the users (keys of the users map) that reacted with one
// Unicode emoji.
type Reaction struct {
	Emoji string   `json:"emoji"`
	Users []string `json:"users"`
}

// Message is the current state of a message in a shared channel. Mentions
// in the content (<@key>) and all user references are keys of the users
// map of the enclosing batch.
type Message struct {
	ID               string     `json:"id"`
	Seq              int64      `json:"seq"`
	Author           *string    `json:"author"`
	AuthorName       *string    `json:"author_name"`
	Content          string     `json:"content"`
	ReplyToID        *string    `json:"reply_to_id"`
	MentionsEveryone bool       `json:"mentions_everyone"`
	Attachments      []File     `json:"attachments"`
	Reactions        []Reaction `json:"reactions"`
	CreatedAt        time.Time  `json:"created_at"`
	EditedAt         *time.Time `json:"edited_at"`
	DeletedAt        *time.Time `json:"deleted_at"`
}

// Batch is a list of message states of one channel (host to subscriber).
type Batch struct {
	ChannelID string          `json:"channel_id"`
	Users     map[string]User `json:"users"`
	Messages  []Message       `json:"messages"`
}

// ChannelRequest names a host channel.
type ChannelRequest struct {
	ChannelID string `json:"channel_id"`
}

// SubscribeResponse is the answer to a subscription: the channel and its
// latest messages.
type SubscribeResponse struct {
	Name    string  `json:"name"`
	Topic   *string `json:"topic"`
	History Batch   `json:"history"`
}

// EventsResponse is the subscriber's answer to a batch.
type EventsResponse struct {
	Applied int `json:"applied"`
}

// SendRequest forwards a new message of a subscriber's member.
type SendRequest struct {
	ChannelID        string          `json:"channel_id"`
	ID               string          `json:"id"`
	Author           string          `json:"author"`
	Users            map[string]User `json:"users"`
	Content          string          `json:"content"`
	ReplyToID        *string         `json:"reply_to_id"`
	MentionsEveryone bool            `json:"mentions_everyone"`
	Attachments      []File          `json:"attachments"`
}

// EditRequest forwards an edit of a member's own message.
type EditRequest struct {
	ChannelID        string          `json:"channel_id"`
	ID               string          `json:"id"`
	Author           string          `json:"author"`
	Users            map[string]User `json:"users"`
	Content          string          `json:"content"`
	MentionsEveryone bool            `json:"mentions_everyone"`
}

// DeleteRequest forwards the deletion of a message whose author is a
// member of the sending server.
type DeleteRequest struct {
	ChannelID string          `json:"channel_id"`
	ID        string          `json:"id"`
	Actor     string          `json:"actor"`
	Users     map[string]User `json:"users"`
}

// ReactRequest forwards a reaction change of a member.
type ReactRequest struct {
	ChannelID string          `json:"channel_id"`
	ID        string          `json:"id"`
	User      string          `json:"user"`
	Users     map[string]User `json:"users"`
	Emoji     string          `json:"emoji"`
	Add       bool            `json:"add"`
}

// MessageResponse answers a forwarded change with the message's state.
type MessageResponse struct {
	Users   map[string]User `json:"users"`
	Message Message         `json:"message"`
}

// FileRequest asks for a file.
type FileRequest struct {
	ID string `json:"id"`
}

var (
	mentionToken = regexp.MustCompile(`<@([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>`)
	emojiToken   = regexp.MustCompile(`<:([a-z0-9_]{2,32}):[0-9a-fA-F-]{36}>`)
)

// plainEmojis turns custom emojis (which exist only on their own server)
// into their ":name:" text.
func plainEmojis(content string) string {
	return emojiToken.ReplaceAllString(content, ":$1:")
}

// ---------------------------------------------------------------------------
// Export: local messages and users to the wire format
// ---------------------------------------------------------------------------

// exporter collects the users that a set of wire messages refers to. Keys
// are local user ids.
type exporter struct {
	s     *Service
	ctx   context.Context
	self  string
	users map[string]User
	known map[string]bool
}

func (s *Service) newExporter(ctx context.Context) (*exporter, error) {
	self, err := s.Fed.ServerID(ctx)
	if err != nil {
		return nil, err
	}
	return &exporter{s: s, ctx: ctx, self: self, users: map[string]User{}, known: map[string]bool{}}, nil
}

// user adds a local user and returns its key, or false if it does not
// exist.
func (e *exporter) user(id string) (string, bool) {
	if ok, seen := e.known[id]; seen {
		return id, ok
	}
	u, err := e.s.Store.GetUser(e.ctx, id)
	if err != nil {
		e.known[id] = false
		return "", false
	}
	e.known[id] = true
	e.users[id] = e.s.wireUser(e.ctx, u, e.self)
	return id, true
}

// wireUser describes a local account. Accounts of users of other servers
// keep their home identity, so every server maps them to the same person.
func (s *Service) wireUser(ctx context.Context, u *store.User, self string) User {
	w := User{ServerID: self, UserID: u.ID, Username: u.Username, DisplayName: u.DisplayName, IsBot: u.IsBot}
	if u.HomeServerID != nil && u.HomeUserID != nil {
		w.ServerID, w.UserID = *u.HomeServerID, *u.HomeUserID
	}
	if u.AvatarFileID != nil {
		if f, err := s.Store.GetFile(ctx, *u.AvatarFileID); err == nil {
			wf := wireFile(f)
			w.Avatar = &wf
		}
	}
	return w
}

func wireFile(f *store.File) File {
	return File{ID: f.ID, Name: f.OriginalName, MimeType: f.MimeType, Size: f.SizeBytes, Width: f.Width, Height: f.Height,
		SHA256: hex.EncodeToString(f.SHA256)}
}

// content prepares message content for other servers: mentioned users are
// added to the users map and custom emojis become text.
func (e *exporter) content(content string) string {
	for _, m := range mentionToken.FindAllStringSubmatch(content, -1) {
		e.user(strings.ToLower(m[1]))
	}
	return plainEmojis(content)
}

// message converts a stored message.
func (e *exporter) message(m *store.Message, seq int64) Message {
	w := Message{
		ID: m.ID, Seq: seq, AuthorName: m.AuthorName, ReplyToID: m.ReplyToID, MentionsEveryone: m.MentionsEveryone,
		CreatedAt: m.CreatedAt.UTC(), EditedAt: m.EditedAt, DeletedAt: m.DeletedAt,
		Attachments: []File{}, Reactions: []Reaction{},
	}
	if m.AuthorID != nil {
		if key, ok := e.user(*m.AuthorID); ok {
			w.Author = &key
		}
	}
	if m.AuthorID != nil && w.Author == nil && w.AuthorName == nil {
		name := "?"
		w.AuthorName = &name
	}
	if m.DeletedAt != nil {
		return w
	}
	w.Content = e.content(m.Content)
	for i := range m.Attachments {
		w.Attachments = append(w.Attachments, wireFile(&m.Attachments[i]))
	}
	for _, r := range m.Reactions {
		if _, custom := chat.CustomEmojiID(r.Emoji); custom {
			continue
		}
		wr := Reaction{Emoji: r.Emoji, Users: make([]string, 0, len(r.UserIDs))}
		for _, uid := range r.UserIDs {
			if key, ok := e.user(uid); ok {
				wr.Users = append(wr.Users, key)
			}
		}
		if len(wr.Users) > 0 {
			w.Reactions = append(w.Reactions, wr)
		}
	}
	return w
}
