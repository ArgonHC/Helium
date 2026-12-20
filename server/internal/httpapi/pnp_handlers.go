package httpapi

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps/penandpaper"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ---------------------------------------------------------------------------
// Pen & Paper
// ---------------------------------------------------------------------------

type pnpRollRequest struct {
	ChannelID   string  `json:"channel_id"`
	DMID        string  `json:"dm_id"`
	Input       string  `json:"input"`
	Check       string  `json:"check"`
	CharacterID string  `json:"character_id"`
	Mode        string  `json:"mode"`
	Extra       string  `json:"extra"`
	Label       string  `json:"label"`
	Secret      bool    `json:"secret"`
	ReplyToID   *string `json:"reply_to_id"`
}

func (a *API) pnpRoll(w http.ResponseWriter, r *http.Request) {
	var req pnpRollRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.ChannelID, req.DMID = strings.ToLower(req.ChannelID), strings.ToLower(req.DMID)
	var t store.Target
	switch {
	case req.ChannelID != "" && req.DMID == "" && isUUID(req.ChannelID):
		t.ChannelID = req.ChannelID
	case req.DMID != "" && req.ChannelID == "" && isUUID(req.DMID):
		t.DMID = req.DMID
	default:
		a.fail(w, r, apperr.Invalid("channel_id", "Give a channel or a direct message."))
		return
	}
	if (req.Input == "") == (req.Check == "") {
		a.fail(w, r, apperr.Invalid("input", "Give dice notation or a check."))
		return
	}
	if req.Check != "" && !isUUID(strings.ToLower(req.CharacterID)) {
		a.fail(w, r, apperr.Invalid("character_id", "Choose a character."))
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
	msg, secret, err := a.PnP.Roll(r.Context(), a.actor(r), penandpaper.RollInput{
		Target: t, Input: req.Input, Check: req.Check, CharacterID: strings.ToLower(req.CharacterID), Mode: req.Mode,
		Extra: req.Extra, Label: req.Label, Secret: req.Secret, ReplyToID: req.ReplyToID,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if secret != nil {
		writeJSON(w, http.StatusCreated, map[string]any{"secret_roll": secret})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message": msg})
}

func (a *API) pnpCharacters(w http.ResponseWriter, r *http.Request) {
	list, err := a.PnP.Characters(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"characters": list})
}

func (a *API) pnpCreateCharacter(w http.ResponseWriter, r *http.Request) {
	var in penandpaper.CharacterInput
	in.Sheet = penandpaper.DefaultSheet()
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.PnP.CreateCharacter(r.Context(), a.subject(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"character": c})
}

func (a *API) pnpUpdateCharacter(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in penandpaper.CharacterInput
	in.Sheet = penandpaper.DefaultSheet()
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.PnP.UpdateCharacter(r.Context(), a.subject(r), id, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"character": c})
}

func (a *API) pnpUpdateVitals(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in penandpaper.VitalsInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	c, err := a.PnP.UpdateVitals(r.Context(), a.subject(r), id, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"character": c})
}

func (a *API) pnpDeleteCharacter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	gone, err := a.PnP.DeleteCharacter(ctx, a.subject(r), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if gone.OwnerID != userFrom(ctx).ID {
		a.Audit.Log(ctx, audit.Event{Action: "app.pen_and_paper.character_deleted", TargetType: "user", TargetID: gone.OwnerID,
			Metadata: map[string]any{"character": gone.Name}})
	}
	noContent(w)
}

func (a *API) pnpTable(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	t, err := a.PnP.Table(a.subject(r), channelID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"table": t})
}

func (a *API) pnpClearTable(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.ClearTable(ctx, a.subject(r), channelID); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpAddFigures(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in penandpaper.FigureInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.CharacterID = strings.ToLower(in.CharacterID)
	if in.CharacterID != "" && !isUUID(in.CharacterID) {
		a.fail(w, r, apperr.Invalid("character_id", "Choose a character."))
		return
	}
	ids, err := a.PnP.AddFigures(r.Context(), a.subject(r), channelID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"figure_ids": ids})
}

func figureID(r *http.Request) (string, error) {
	id := strings.ToLower(chi.URLParam(r, "figureId"))
	if len(id) != 8 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", penandpaper.ErrUnknownFigure
	}
	return id, nil
}

func (a *API) pnpUpdateFigure(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	fid, err := figureID(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in penandpaper.FigureUpdate
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.UpdateFigure(r.Context(), a.subject(r), channelID, fid, in); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpRemoveFigure(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	fid, err := figureID(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.RemoveFigure(r.Context(), a.subject(r), channelID, fid); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpInitiative(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		FigureIDs []string `json:"figure_ids"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.FigureIDs) > penandpaper.MaxFigures {
		a.fail(w, r, apperr.Invalid("figure_ids", "Too many figures."))
		return
	}
	for i, id := range req.FigureIDs {
		req.FigureIDs[i] = strings.ToLower(id)
	}
	if err := a.PnP.RollInitiative(r.Context(), a.subject(r), channelID, req.FigureIDs); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpCombat(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.Combat(r.Context(), a.subject(r), channelID, req.Action); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

// pnpSetMap uploads a battle map image (multipart field "file").
func (a *API) pnpSetMap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sub := a.subject(r)
	// Check the permission before reading the upload.
	if !a.Apps.Allowed(penandpaper.ID, penandpaper.PermGM, sub) {
		if _, err := a.Apps.Settings(penandpaper.ID); err != nil {
			a.fail(w, r, err)
			return
		}
		a.fail(w, r, apperr.ErrForbidden)
		return
	}
	if ok, retry, err := a.Limiter.Allow(ctx, "upload:"+sub.UserID, ratelimit.Upload); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	body, _, err := a.filePart(w, r, penandpaper.MaxMapBytes)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.SetMap(ctx, sub, channelID, body); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpUpdateMap(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var in penandpaper.MapUpdate
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.UpdateMap(r.Context(), a.subject(r), channelID, in); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpRemoveMap(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.PnP.RemoveMap(r.Context(), a.subject(r), channelID); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) pnpSecretRolls(w http.ResponseWriter, r *http.Request) {
	channelID, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := a.PnP.SecretRolls(r.Context(), a.subject(r), channelID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rolls": list})
}
