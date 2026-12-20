package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/federation"
	"github.com/ArgonHC/Helium/server/internal/store"
)

const (
	federationCookie     = "helium_fed"
	federationCookiePath = "/api/auth/federation"
	federationBodyLimit  = 256 << 10
)

// ---------------------------------------------------------------------------
// Server identity and signed server-to-server requests
// ---------------------------------------------------------------------------

func (a *API) federationInfo(w http.ResponseWriter, r *http.Request) {
	info, err := a.Federation.Info(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// federationSigned verifies a signed request from another server and signs
// the answer (errors included, so the sender can trust the error code).
func (a *API) federationSigned(handle func(ctx context.Context, p *store.FederationPeer, body []byte) (any, error)) http.HandlerFunc {
	return a.federationSignedLimit(federationBodyLimit, handle)
}

func (a *API) federationSignedLimit(limit int64, handle func(ctx context.Context, p *store.FederationPeer, body []byte) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, nonce, body, err := a.readSigned(w, r, limit)
		if nonce == "" {
			a.fail(w, r, err)
			return
		}
		var out any
		if err == nil {
			out, err = handle(r.Context(), p, body)
		}
		a.writeSigned(w, r, nonce, out, err)
	}
}

// readSigned reads and verifies a signed request. The nonce is empty when
// the answer cannot be signed (the request is not a signed request).
func (a *API) readSigned(w http.ResponseWriter, r *http.Request, limit int64) (*store.FederationPeer, string, []byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, "", nil, apperr.New(http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large.")
	}
	p, nonce, err := a.Federation.Authenticate(r.Context(), r, body)
	return p, nonce, body, err
}

// writeSigned writes a signed JSON answer (or problem) to a signed request.
func (a *API) writeSigned(w http.ResponseWriter, r *http.Request, nonce string, out any, err error) {
	ctx := r.Context()
	status := http.StatusOK
	if err != nil {
		e, ok := apperr.As(err)
		switch {
		case ok:
		case errors.Is(err, store.ErrNotFound):
			e = apperr.ErrNotFound
		default:
			a.Log.Error("federation request failed", "error", err, "path", r.URL.Path)
			e = apperr.New(http.StatusInternalServerError, "internal_error", "An internal error occurred.")
		}
		status = e.Status
		prob := problem{Type: "about:blank", Title: http.StatusText(e.Status), Status: e.Status, Code: e.Code, Detail: e.Message,
			Field: e.Field, RequestID: requestIDFrom(ctx)}
		if e.RetryAfter > 0 {
			prob.RetryAfter = int(math.Ceil(e.RetryAfter.Seconds()))
		}
		out = prob
	}
	raw, merr := json.Marshal(out)
	if merr != nil {
		a.fail(w, r, merr)
		return
	}
	for k, v := range a.Federation.SignResponse(status, nonce, raw) {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func (a *API) federationSync(ctx context.Context, p *store.FederationPeer, body []byte) (any, error) {
	var req federation.SyncRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, apperr.BadRequest("invalid_json", "The request body is not valid JSON for this endpoint.")
	}
	return a.Federation.HandleSync(ctx, p, req)
}

func (a *API) federationToken(ctx context.Context, p *store.FederationPeer, body []byte) (any, error) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, apperr.BadRequest("invalid_json", "The request body is not valid JSON for this endpoint.")
	}
	return a.Federation.Redeem(ctx, p, req.Code)
}

// ---------------------------------------------------------------------------
// Sign-in with an account of a trusted server (browser redirects)
// ---------------------------------------------------------------------------

func (a *API) federationRedirectError(w http.ResponseWriter, r *http.Request, err error) {
	code := "federation_failed"
	if e, ok := apperr.As(err); ok {
		code = e.Code
	} else {
		a.Log.Error("federated sign-in failed", "error", err)
	}
	a.oidcRedirect(w, r, "/login", url.Values{"error": {code}})
}

func (a *API) federationStart(w http.ResponseWriter, r *http.Request) {
	target, binding, err := a.Federation.StartLogin(r.Context(), r.URL.Query().Get("server"))
	if err != nil {
		a.federationRedirectError(w, r, err)
		return
	}
	// SameSite=Lax: the callback is a top-level navigation from the other server.
	http.SetCookie(w, &http.Cookie{Name: federationCookie, Value: binding, Path: federationCookiePath, MaxAge: 600,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *API) federationCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clearCookie(w, federationCookie, federationCookiePath, http.SameSiteLaxMode)
	binding := ""
	if c, err := r.Cookie(federationCookie); err == nil {
		binding = c.Value
	}
	q := r.URL.Query()
	if q.Get("error") != "" {
		a.Federation.CancelLogin(ctx, q.Get("state"), binding)
		a.federationRedirectError(w, r, federation.ErrLoginDenied)
		return
	}
	p, assertion, err := a.Federation.FinishLogin(ctx, q.Get("state"), binding, q.Get("code"))
	if err != nil {
		a.federationRedirectError(w, r, err)
		return
	}
	client := clientFrom(r)
	u, created, err := a.Federation.Account(ctx, p, assertion, client)
	if err != nil {
		a.federationRedirectError(w, r, err)
		return
	}
	if created && u.AccountStatus == store.StatusActive {
		a.Hub.UserChanged(ctx, u.ID)
	}
	res, err := a.Auth.FederatedLogin(ctx, client, u, assertion.MFA)
	a.finishExternalLogin(w, r, res, err, a.federationRedirectError)
}

// finishExternalLogin completes an SSO or federated sign-in: it continues
// with the second factor or sets the refresh cookie and returns to the app.
func (a *API) finishExternalLogin(w http.ResponseWriter, r *http.Request, res *auth.LoginResult, err error, fail func(http.ResponseWriter, *http.Request, error)) {
	if err != nil {
		fail(w, r, err)
		return
	}
	if res.Challenge != nil {
		a.oidcRedirect(w, r, "/login", url.Values{
			"mfa": {res.Challenge.Token}, "methods": {strings.Join(res.Challenge.Methods, ",")},
		})
		return
	}
	// The web app exchanges the refresh cookie for an access token.
	a.setRefreshCookie(w, res.Session.RefreshToken, res.Session.RefreshExpiresAt)
	a.oidcRedirect(w, r, "/", url.Values{"sso": {"1"}})
}

// ---------------------------------------------------------------------------
// Consent on the home server (signed-in users)
// ---------------------------------------------------------------------------

func (a *API) federationAuthorizeInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	p, err := a.Federation.AuthorizeTarget(ctx, q.Get("server"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	resp := map[string]any{
		"server":       map[string]string{"server_id": p.ServerID, "name": p.Name, "url": p.URL},
		"trusts_us":    p.RemoteTrustsUs,
		"user_allowed": federation.CheckHomeUser(userFrom(ctx)) == nil,
		"cancel_url":   nil,
	}
	if state := q.Get("state"); state != "" && len(state) <= 64 {
		resp["cancel_url"] = federation.CancelURL(p, state)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) federationAuthorize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Server string `json:"server"`
		State  string `json:"state"`
		Nonce  string `json:"nonce"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	mfa := false
	if sess, err := a.Store.GetSession(ctx, principalFrom(ctx).SessionID); err == nil {
		mfa = sess.MFAVerifiedAt != nil
	}
	target, err := a.Federation.Authorize(ctx, userFrom(ctx), mfa, req.Server, req.State, req.Nonce, clientFrom(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"redirect": target})
}

// ---------------------------------------------------------------------------
// Connected servers (members) and administration
// ---------------------------------------------------------------------------

func (a *API) federationServers(w http.ResponseWriter, r *http.Request) {
	list, err := a.Federation.ConnectedServers(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type peerView struct {
	ID              string     `json:"id"`
	ServerID        string     `json:"server_id"`
	Name            string     `json:"name"`
	URL             string     `json:"url"`
	Fingerprint     string     `json:"fingerprint"`
	Status          string     `json:"status"`
	TrustInbound    bool       `json:"trust_inbound"`
	RemoteTrustsUs  bool       `json:"remote_trusts_us"`
	Trust           string     `json:"trust"`
	DefaultRoleID   *string    `json:"default_role_id"`
	RequireApproval bool       `json:"require_approval"`
	RemoteVersion   *string    `json:"remote_version"`
	Reachable       bool       `json:"reachable"`
	OnlineUsers     *int       `json:"online_users"`
	HereOnline      int        `json:"here_online"`
	Accounts        int        `json:"accounts"`
	LastSeenAt      *time.Time `json:"last_seen_at"`
	LastError       *string    `json:"last_error"`
	ActivatedAt     *time.Time `json:"activated_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

func (a *API) viewPeer(p *store.FederationPeer, here map[string]int) peerView {
	return peerView{
		ID: p.ID, ServerID: p.ServerID, Name: p.Name, URL: p.URL, Fingerprint: federation.Fingerprint(p.PublicKey),
		Status: p.Status, TrustInbound: p.TrustInbound, RemoteTrustsUs: p.RemoteTrustsUs, Trust: federation.Direction(p),
		DefaultRoleID: p.DefaultRoleID, RequireApproval: p.RequireApproval, RemoteVersion: p.RemoteVersion,
		Reachable: a.Federation.Reachable(p), OnlineUsers: p.OnlineUsers, HereOnline: here[p.ServerID], Accounts: p.Accounts,
		LastSeenAt: p.LastSeenAt, LastError: p.LastError, ActivatedAt: p.ActivatedAt, CreatedAt: p.CreatedAt,
	}
}

func (a *API) adminFederation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info, err := a.Federation.Info(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	peers, err := a.Store.ListFederationPeers(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	here := a.Federation.OnlineByServer()
	views := make([]peerView, len(peers))
	for i := range peers {
		views[i] = a.viewPeer(&peers[i], here)
	}
	shares, links, err := a.sharedChannelViews(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server": map[string]string{"server_id": info.ServerID, "name": info.Name, "url": info.URL, "fingerprint": a.Federation.Fingerprint()},
		"peers":  views,
		"shares": shares,
		"links":  links,
	})
}

func (a *API) adminFederationPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	p, err := a.Federation.PreviewPeer(r.Context(), req.URL)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) adminFederationAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint"`
		federation.PeerSettings
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	p, err := a.Federation.AddPeer(r.Context(), userFrom(r.Context()).ID, req.URL, req.Fingerprint, req.PeerSettings)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.viewPeer(p, a.Federation.OnlineByServer()))
}

func (a *API) adminFederationUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req federation.PeerSettings
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	p, err := a.Federation.UpdatePeer(r.Context(), id, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewPeer(p, a.Federation.OnlineByServer()))
}

func (a *API) adminFederationRefresh(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := a.Federation.RefreshPeer(r.Context(), id, req.Fingerprint)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"peer": a.viewPeer(res.Peer, a.Federation.OnlineByServer()), "key_changed": res.KeyChanged, "fingerprint": res.Fingerprint,
	})
}

func (a *API) adminFederationRemove(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Federation.RemovePeer(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	noContent(w)
}
