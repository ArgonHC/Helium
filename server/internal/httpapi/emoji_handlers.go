package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/realtime"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// MaxEmojis is the number of custom emojis a server can have.
const MaxEmojis = 200

var emojiNameRe = regexp.MustCompile(`^[a-z0-9_]{2,32}$`)

func emojiName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if !emojiNameRe.MatchString(name) {
		return "", apperr.Invalid("name", "Use 2 to 32 lowercase letters, digits or underscores.")
	}
	return name, nil
}

var errEmojiTaken = apperr.Conflict("emoji_name_taken", "An emoji with this name already exists.")

func (a *API) listEmojis(w http.ResponseWriter, r *http.Request) {
	list, err := a.Hub.EmojiViews(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []realtime.EmojiView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"emojis": list})
}

// createEmoji uploads an image (multipart field "file", at most 2 MiB) as
// emoji ?name=. The image is scaled to fit 128x128 and stored as WebP.
func (a *API) createEmoji(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	name, err := emojiName(r.URL.Query().Get("name"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+u.ID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, 2<<20)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f, err := a.Files.Upload(ctx, files.UploadInput{UploaderID: &u.ID, Purpose: files.PurposeEmoji, Name: name, Body: body, SkipQuota: true})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	e, err := a.Store.CreateEmoji(ctx, name, f.ID, u.ID, MaxEmojis)
	if err != nil {
		_ = a.Store.MarkFileDeleted(ctx, f.ID)
		switch {
		case errors.Is(err, store.ErrEmojiLimit):
			a.fail(w, r, apperr.BadRequest("emoji_limit", "The server already has the maximum number of custom emojis."))
		case errors.Is(err, store.ErrConflict):
			a.fail(w, r, errEmojiTaken)
		default:
			a.fail(w, r, err)
		}
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "emoji.created", Outcome: audit.Success, TargetType: "emoji", TargetID: e.ID,
		Metadata: map[string]any{"name": e.Name}})
	a.Hub.EmojisChanged(ctx)
	writeJSON(w, http.StatusCreated, realtime.EmojiView{ID: e.ID, Name: e.Name, URL: a.Files.URL(e.FileID)})
}

func (a *API) renameEmoji(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	name, err := emojiName(req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	e, err := a.Store.RenameEmoji(ctx, id, name)
	if errors.Is(err, store.ErrConflict) {
		err = errEmojiTaken
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "emoji.renamed", Outcome: audit.Success, TargetType: "emoji", TargetID: e.ID,
		Metadata: map[string]any{"name": e.Name}})
	a.Hub.EmojisChanged(ctx)
	writeJSON(w, http.StatusOK, realtime.EmojiView{ID: e.ID, Name: e.Name, URL: a.Files.URL(e.FileID)})
}

// deleteEmoji removes an emoji and all reactions with it.
func (a *API) deleteEmoji(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	e, err := a.Store.DeleteEmoji(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "emoji.deleted", Outcome: audit.Success, TargetType: "emoji", TargetID: e.ID,
		Metadata: map[string]any{"name": e.Name}})
	a.Hub.EmojisChanged(ctx)
	noContent(w)
}
