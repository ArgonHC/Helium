package chat

import (
	"encoding/json"
	"time"

	"github.com/ArgonHC/Helium/server/internal/store"
)

// View is the client representation of a message.
type View struct {
	ID        string  `json:"id"`
	ChannelID *string `json:"channel_id,omitempty"`
	DMID      *string `json:"dm_id,omitempty"`
	AuthorID  *string `json:"author_id"`
	// WebhookID and AuthorName are set on webhook messages, which have no
	// author account.
	WebhookID        *string  `json:"webhook_id,omitempty"`
	AuthorName       *string  `json:"author_name,omitempty"`
	Kind             string   `json:"kind"`
	Content          string   `json:"content"`
	ReplyToID        *string  `json:"reply_to_id"`
	MentionsEveryone bool     `json:"mentions_everyone"`
	Mentions         []string `json:"mentions"`
	// MentionRoles are the mentioned roles; clients highlight the message
	// for their members.
	MentionRoles []string         `json:"mention_roles"`
	Attachments  []AttachmentView `json:"attachments"`
	Embeds       []EmbedView      `json:"embeds"`
	Reactions    []ReactionView   `json:"reactions"`
	ReplyCount   int              `json:"reply_count"`
	PinnedAt     *time.Time       `json:"pinned_at"`
	PinnedBy     *string          `json:"pinned_by"`
	CreatedAt    time.Time        `json:"created_at"`
	EditedAt     *time.Time       `json:"edited_at"`
	Nonce        string           `json:"nonce,omitempty"`
	// App is set on messages an app created (dice rolls).
	App *AppView `json:"app,omitempty"`
}

// AppView is the data an app attached to a message.
type AppView struct {
	ID   string          `json:"id"`
	Data json.RawMessage `json:"data"`
}

// AttachmentView is a file attached to a message.
type AttachmentView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
	Width    *int   `json:"width,omitempty"`
	Height   *int   `json:"height,omitempty"`
	URL      string `json:"url"`
}

// ReactionView lists the users that reacted with one emoji, oldest first.
type ReactionView struct {
	Emoji   string   `json:"emoji"`
	UserIDs []string `json:"user_ids"`
}

// EmbedView is a link preview.
type EmbedView struct {
	URL         string  `json:"url"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	SiteName    *string `json:"site_name"`
	ImageURL    *string `json:"image_url"`
}

// View converts a stored message.
func (s *Service) View(m *store.Message) View {
	v := View{
		ID: m.ID, ChannelID: m.ChannelID, DMID: m.DMID, AuthorID: m.AuthorID, WebhookID: m.WebhookID, AuthorName: m.AuthorName, Kind: m.Kind,
		Content: m.Content, ReplyToID: m.ReplyToID, MentionsEveryone: m.MentionsEveryone,
		Mentions: m.Mentions, MentionRoles: m.MentionRoles, CreatedAt: m.CreatedAt, EditedAt: m.EditedAt,
		ReplyCount: m.ReplyCount, PinnedAt: m.PinnedAt, PinnedBy: m.PinnedBy,
		Attachments: make([]AttachmentView, 0, len(m.Attachments)),
		Embeds:      make([]EmbedView, 0, len(m.LinkPreviews)),
		Reactions:   make([]ReactionView, 0, len(m.Reactions)),
	}
	if m.AppID != nil && len(m.AppData) > 0 {
		v.App = &AppView{ID: *m.AppID, Data: m.AppData}
	}
	for _, r := range m.Reactions {
		v.Reactions = append(v.Reactions, ReactionView{Emoji: r.Emoji, UserIDs: r.UserIDs})
	}
	if v.Mentions == nil {
		v.Mentions = []string{}
	}
	if v.MentionRoles == nil {
		v.MentionRoles = []string{}
	}
	for _, f := range m.Attachments {
		v.Attachments = append(v.Attachments, AttachmentView{
			ID: f.ID, Name: f.OriginalName, MimeType: f.MimeType, Size: f.SizeBytes,
			Width: f.Width, Height: f.Height, URL: s.Files.URL(f.ID),
		})
	}
	for _, p := range m.LinkPreviews {
		e := EmbedView{URL: p.URL, Title: p.Title, Description: p.Description, SiteName: p.SiteName}
		if p.ImageFileID != nil {
			u := s.Files.URL(*p.ImageFileID)
			e.ImageURL = &u
		}
		v.Embeds = append(v.Embeds, e)
	}
	return v
}

// Views converts a list of messages.
func (s *Service) Views(msgs []*store.Message) []View {
	out := make([]View, len(msgs))
	for i, m := range msgs {
		out[i] = s.View(m)
	}
	return out
}
