package realtime

import "context"

// EmojiView is a custom server emoji.
type EmojiView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// EmojiViews returns all custom emojis by name.
func (h *Hub) EmojiViews(ctx context.Context) ([]EmojiView, error) {
	list, err := h.Store.ListEmojis(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EmojiView, len(list))
	for i, e := range list {
		out[i] = EmojiView{ID: e.ID, Name: e.Name, URL: h.Files.URL(e.FileID)}
	}
	return out, nil
}

// EmojisChanged sends the complete emoji list to everyone.
func (h *Hub) EmojisChanged(ctx context.Context) {
	list, err := h.EmojiViews(ctx)
	if err != nil {
		h.Log.Warn("load emojis", "error", err)
		return
	}
	h.PublishAll("emojis.update", map[string]any{"emojis": list})
}
