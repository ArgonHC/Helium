package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/fedchat"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Shared channels between federated servers (see package fedchat).

// federationChannelBodyLimit caps requests with message batches.
const federationChannelBodyLimit = 8 << 20

func (a *API) federationRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := "fedip:"
		if ip := clientIPFrom(r.Context()); ip != nil {
			key += ip.String()
		}
		ok, retry, err := a.Limiter.Allow(r.Context(), key, ratelimit.FederationIP)
		if err == nil && !ok {
			a.fail(w, r, apperr.RateLimited(retry))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// federationChannel decodes a signed shared channel request into T.
func federationChannel[T any](a *API, handle func(ctx context.Context, p *store.FederationPeer, req T) (any, error)) http.HandlerFunc {
	return a.federationSignedLimit(federationChannelBodyLimit, func(ctx context.Context, p *store.FederationPeer, body []byte) (any, error) {
		var req T
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, apperr.BadRequest("invalid_json", "The request body is not valid JSON for this endpoint.")
		}
		return handle(ctx, p, req)
	})
}

func (a *API) fedSubscribe() http.HandlerFunc {
	return federationChannel(a, func(ctx context.Context, p *store.FederationPeer, req fedchat.ChannelRequest) (any, error) {
		return a.SharedChannels.HandleSubscribe(ctx, p, req)
	})
}

func (a *API) fedUnsubscribe() http.HandlerFunc {
	return federationChannel(a, a.SharedChannels.HandleUnsubscribe)
}

func (a *API) fedEvents() http.HandlerFunc {
	return federationChannel(a, func(ctx context.Context, p *store.FederationPeer, req fedchat.Batch) (any, error) {
		return a.SharedChannels.HandleEvents(ctx, p, req)
	})
}

func (a *API) fedSend() http.HandlerFunc {
	return federationChannel(a, func(ctx context.Context, p *store.FederationPeer, req fedchat.SendRequest) (any, error) {
		return a.SharedChannels.HandleSend(ctx, p, req)
	})
}

func (a *API) fedEdit() http.HandlerFunc {
	return federationChannel(a, func(ctx context.Context, p *store.FederationPeer, req fedchat.EditRequest) (any, error) {
		return a.SharedChannels.HandleEdit(ctx, p, req)
	})
}

func (a *API) fedDelete() http.HandlerFunc {
	return federationChannel(a, a.SharedChannels.HandleDelete)
}

func (a *API) fedReact() http.HandlerFunc {
	return federationChannel(a, a.SharedChannels.HandleReact)
}

// federationFile sends a file to another server: an attachment of a shared
// channel, an avatar or a forwarded attachment. The answer is signed over
// the file's SHA-256 hash; errors are signed JSON answers.
func (a *API) federationFile(w http.ResponseWriter, r *http.Request) {
	p, nonce, body, err := a.readSigned(w, r, federationBodyLimit)
	if nonce == "" {
		a.fail(w, r, err)
		return
	}
	if err != nil {
		a.writeSigned(w, r, nonce, nil, err)
		return
	}
	var req fedchat.FileRequest
	if err := json.Unmarshal(body, &req); err != nil {
		a.writeSigned(w, r, nonce, nil, apperr.BadRequest("invalid_json", "The request body is not valid JSON for this endpoint."))
		return
	}
	f, err := a.SharedChannels.FileFor(r.Context(), p, req.ID)
	if err != nil {
		a.writeSigned(w, r, nonce, nil, err)
		return
	}
	blob, err := a.Files.Open(f)
	if err != nil {
		a.writeSigned(w, r, nonce, nil, err)
		return
	}
	defer blob.Close()
	var sum [32]byte
	copy(sum[:], f.SHA256)
	for k, v := range a.Federation.SignFileResponse(nonce, sum) {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(f.SizeBytes, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, blob)
}

// ---------------------------------------------------------------------------
// Administration
// ---------------------------------------------------------------------------

type shareView struct {
	ID              string     `json:"id"`
	ChannelID       string     `json:"channel_id"`
	ChannelName     string     `json:"channel_name"`
	PeerID          string     `json:"peer_id"`
	Subscribed      bool       `json:"subscribed"`
	LastDeliveredAt *time.Time `json:"last_delivered_at"`
	LastError       *string    `json:"last_error"`
	CreatedAt       time.Time  `json:"created_at"`
}

func viewShare(s *store.ChannelShare) shareView {
	return shareView{ID: s.ID, ChannelID: s.ChannelID, ChannelName: s.ChannelName, PeerID: s.PeerID, Subscribed: s.SubscribedAt != nil,
		LastDeliveredAt: s.LastDeliveredAt, LastError: s.LastError, CreatedAt: s.CreatedAt}
}

type linkView struct {
	ID              string     `json:"id"`
	ServerID        string     `json:"server_id"`
	ServerName      string     `json:"server_name"`
	RemoteChannelID string     `json:"remote_channel_id"`
	RemoteName      string     `json:"remote_name"`
	RemoteTopic     *string    `json:"remote_topic"`
	Offered         bool       `json:"offered"`
	ChannelID       *string    `json:"channel_id"`
	AcceptedAt      *time.Time `json:"accepted_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

func viewLink(l *store.ChannelLink) linkView {
	return linkView{ID: l.ID, ServerID: l.ServerID, ServerName: l.ServerName, RemoteChannelID: l.RemoteChannelID,
		RemoteName: l.RemoteName, RemoteTopic: l.RemoteTopic, Offered: l.Offered, ChannelID: l.ChannelID,
		AcceptedAt: l.AcceptedAt, CreatedAt: l.CreatedAt}
}

// sharedChannelViews lists shares and links for the federation page.
func (a *API) sharedChannelViews(ctx context.Context) ([]shareView, []linkView, error) {
	shares, links, err := a.SharedChannels.Overview(ctx)
	if err != nil {
		return nil, nil, err
	}
	sv := make([]shareView, len(shares))
	for i := range shares {
		sv[i] = viewShare(&shares[i])
	}
	lv := make([]linkView, len(links))
	for i := range links {
		lv[i] = viewLink(&links[i])
	}
	return sv, lv, nil
}

func (a *API) adminShareChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		ChannelID string `json:"channel_id"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !isUUID(strings.ToLower(req.ChannelID)) {
		a.fail(w, r, apperr.Invalid("channel_id", "The channel does not exist."))
		return
	}
	sh, err := a.SharedChannels.Share(r.Context(), userFrom(r.Context()).ID, id, strings.ToLower(req.ChannelID))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, viewShare(sh))
}

func (a *API) adminUnshareChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.SharedChannels.Unshare(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}

func (a *API) adminAcceptChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Name     string  `json:"name"`
		ParentID *string `json:"parent_id"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	in := fedchat.AcceptInput{Name: req.Name}
	if req.ParentID != nil {
		pid := strings.ToLower(*req.ParentID)
		if !isUUID(pid) {
			a.fail(w, r, apperr.Invalid("parent_id", "The category does not exist."))
			return
		}
		in.ParentID = &pid
	}
	l, err := a.SharedChannels.Accept(r.Context(), userFrom(r.Context()).ID, id, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, viewLink(l))
}

func (a *API) adminLeaveChannel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.SharedChannels.Leave(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}
