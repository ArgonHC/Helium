package httpapi

import "net/http"

// listPins returns the pinned messages of a channel or DM.
func (a *API) listPins(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		msgs, err := a.Chat.Pins(r.Context(), a.actor(r), t)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	}
}

// pin pins (PUT) or unpins (DELETE) a message.
func (a *API) pin(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r, "id")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		v, err := a.Chat.Pin(r.Context(), a.actor(r), id, on)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// listReplies returns a message with a page of its replies, oldest first.
func (a *API) listReplies(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	after, err := optionalID(r, "after")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	th, err := a.Chat.Replies(r.Context(), a.actor(r), id, after, queryInt(r, "limit", 50, 1, 100))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

// listMedia returns the attachments of a channel or DM, newest first, for up
// to limit messages.
// kind=all includes files that are not images or videos.
func (a *API) listMedia(dm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := target(r, dm)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		before, err := optionalID(r, "before")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		mediaOnly := r.URL.Query().Get("kind") != "all"
		items, err := a.Chat.Media(r.Context(), a.actor(r), t, before, mediaOnly, queryInt(r, "limit", 30, 1, 50))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}
