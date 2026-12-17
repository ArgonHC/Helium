package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/store"
)

func optionalID(r *http.Request, key string) (string, error) {
	v := strings.ToLower(r.URL.Query().Get(key))
	if v != "" && !isUUID(v) {
		return "", apperr.Invalid(key, "Invalid id.")
	}
	return v, nil
}

func pageFrom(r *http.Request) (store.MessagePage, error) {
	var p store.MessagePage
	var err error
	if p.Before, err = optionalID(r, "before"); err != nil {
		return p, err
	}
	if p.After, err = optionalID(r, "after"); err != nil {
		return p, err
	}
	if p.Around, err = optionalID(r, "around"); err != nil {
		return p, err
	}
	p.Limit = queryInt(r, "limit", 50, 1, 100)
	return p, nil
}

// target reads the conversation from the route ({id} of a channel or DM).
func target(r *http.Request, dm bool) (store.Target, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return store.Target{}, err
	}
	if dm {
		return store.Target{DMID: id}, nil
	}
	return store.Target{ChannelID: id}, nil
}

func (a *API) listMessages(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		p, err := pageFrom(r)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		msgs, err := a.Chat.List(r.Context(), a.actor(r), t, p)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	}
}

type sendRequest struct {
	Content       string   `json:"content"`
	ReplyToID     *string  `json:"reply_to_id"`
	AttachmentIDs []string `json:"attachment_ids"`
	Nonce         string   `json:"nonce"`
}

func (a *API) sendMessage(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		var req sendRequest
		if err := decode(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
		if len(req.Nonce) > 64 {
			a.fail(w, r, apperr.Invalid("nonce", "The nonce must be at most 64 characters."))
			return
		}
		if req.ReplyToID != nil {
			id := strings.ToLower(*req.ReplyToID)
			if !isUUID(id) {
				a.fail(w, r, apperr.Invalid("reply_to_id", "Invalid message id."))
				return
			}
			req.ReplyToID = &id
		}
		ids := make([]string, 0, len(req.AttachmentIDs))
		for _, id := range req.AttachmentIDs {
			id = strings.ToLower(id)
			if !isUUID(id) {
				a.fail(w, r, apperr.Invalid("attachment_ids", "Invalid file id."))
				return
			}
			ids = append(ids, id)
		}
		v, err := a.Chat.Send(r.Context(), a.actor(r), chat.SendInput{
			Target: t, Content: req.Content, ReplyToID: req.ReplyToID, AttachmentIDs: ids, Nonce: req.Nonce,
		})
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, v)
	}
}

func (a *API) getMessage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v, err := a.Chat.Get(r.Context(), a.actor(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *API) editMessage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	v, err := a.Chat.Edit(r.Context(), a.actor(r), id, req.Content)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *API) deleteMessage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Chat.Delete(r.Context(), a.actor(r), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) ackMessages(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		var req struct {
			MessageID string `json:"message_id"`
		}
		if err := decode(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
		mid := strings.ToLower(req.MessageID)
		if !isUUID(mid) {
			a.fail(w, r, apperr.Invalid("message_id", "Invalid message id."))
			return
		}
		if err := a.Chat.Ack(r.Context(), a.actor(r), t, mid); err != nil {
			a.fail(w, r, err)
			return
		}
		noContent(w)
	}
}

func (a *API) readStates(w http.ResponseWriter, r *http.Request) {
	list, err := a.Chat.ReadStates(r.Context(), a.actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.ReadState{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"read_states": list})
}

func (a *API) searchMessages(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 200 {
		a.fail(w, r, apperr.Invalid("q", "The query is too long."))
		return
	}
	channelID, err := optionalID(r, "channel_id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	authorID, err := optionalID(r, "author_id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	before, err := optionalID(r, "before")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if q == "" && authorID == "" {
		a.fail(w, r, apperr.Invalid("q", "A search term or author is required."))
		return
	}
	msgs, err := a.Chat.Search(r.Context(), a.actor(r), q, channelID, authorID, before, queryInt(r, "limit", 25, 1, 50))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// ---------------------------------------------------------------------------
// Direct messages
// ---------------------------------------------------------------------------

func (a *API) listDMs(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	list, err := a.Store.ListDMs(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	peers, err := a.Store.PeerReadStates(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]realtime.DMView, len(list))
	for i, d := range list {
		out[i] = realtime.NewDMView(d, u.ID, peers)
	}
	writeJSON(w, http.StatusOK, map[string]any{"dms": out})
}

func (a *API) openDM(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID string `json:"user_id"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	other := strings.ToLower(req.UserID)
	if !isUUID(other) {
		a.fail(w, r, apperr.Invalid("user_id", "Invalid user id."))
		return
	}
	u := userFrom(r.Context())
	d, created, err := a.Chat.OpenDM(r.Context(), a.actor(r), other)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v := realtime.DMView{ID: d.ID, UserID: other, LastMessageAt: d.LastMessageAt}
	if created {
		a.Hub.PublishUsers([]string{u.ID}, chat.EventDMCreated, v)
		a.Hub.PublishUsers([]string{other}, chat.EventDMCreated, realtime.DMView{ID: d.ID, UserID: u.ID})
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, v)
}

// react adds (PUT) or removes (DELETE) the caller's reaction. The emoji is
// the last path segment, percent-encoded as UTF-8.
func (a *API) react(add bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r, "id")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		emoji := chi.URLParam(r, "emoji")
		if strings.Contains(emoji, "%") {
			if emoji, err = url.PathUnescape(emoji); err != nil {
				a.fail(w, r, chat.ErrBadEmoji)
				return
			}
		}
		if err := a.Chat.React(r.Context(), a.actor(r), id, emoji, add); err != nil {
			a.fail(w, r, err)
			return
		}
		noContent(w)
	}
}
