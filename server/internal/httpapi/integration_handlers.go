package httpapi

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Bot tokens carry a prefix so that secret scanners can recognise them.
const botTokenPrefix = "hlmb_"

// newSecret returns a random token and its SHA-256 hash.
func newSecret(prefix string) (string, []byte) {
	token := prefix + keys.RandomToken(32)
	return token, keys.SHA256(token)
}

// integrationName validates the name of a webhook (and the name a webhook
// request may send): 1-32 characters without control characters.
func integrationName(field, name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n == 0 || n > 32 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", apperr.Invalid(field, "Use 1 to 32 characters.")
	}
	return name, nil
}

// ---------------------------------------------------------------------------
// Incoming webhooks
// ---------------------------------------------------------------------------

type webhookView struct {
	ID         string     `json:"id"`
	ChannelID  string     `json:"channel_id"`
	Name       string     `json:"name"`
	CreatedBy  *string    `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func viewWebhook(w *store.Webhook) webhookView {
	return webhookView{ID: w.ID, ChannelID: w.ChannelID, Name: w.Name, CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt, LastUsedAt: w.LastUsedAt}
}

func (a *API) webhookURL(id, token string) string {
	return a.Config.PublicURL + "/api/webhooks/" + id + "/" + token
}

// webhookChannel checks that a webhook may post into the channel.
func (a *API) webhookChannel(id string) (string, error) {
	id = strings.ToLower(id)
	if !isUUID(id) {
		return "", apperr.Invalid("channel_id", "Choose a text channel.")
	}
	if c, ok := a.Channels.Get(id); !ok || c.Kind != "text" {
		return "", apperr.Invalid("channel_id", "Choose a text channel.")
	}
	return id, nil
}

func (a *API) adminListWebhooks(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListWebhooks(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]webhookView, len(list))
	for i := range list {
		out[i] = viewWebhook(&list[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": out})
}

type webhookRequest struct {
	ChannelID string `json:"channel_id"`
	Name      string `json:"name"`
}

func (a *API) adminCreateWebhook(w http.ResponseWriter, r *http.Request) {
	var req webhookRequest
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	name, err := integrationName("name", req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	channelID, err := a.webhookChannel(req.ChannelID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	token, hash := newSecret("")
	hook, err := a.Store.CreateWebhook(ctx, channelID, name, hash, userFrom(ctx).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "webhook.created", TargetType: "webhook", TargetID: hook.ID,
		Metadata: map[string]any{"name": hook.Name, "channel_id": hook.ChannelID}})
	writeJSON(w, http.StatusCreated, map[string]any{"webhook": viewWebhook(hook), "url": a.webhookURL(hook.ID, token)})
}

func (a *API) adminUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	hook, err := a.Store.GetWebhook(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req := webhookRequest{ChannelID: hook.ChannelID, Name: hook.Name}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	name, err := integrationName("name", req.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	channelID, err := a.webhookChannel(req.ChannelID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if hook, err = a.Store.UpdateWebhook(ctx, id, channelID, name); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "webhook.updated", TargetType: "webhook", TargetID: hook.ID,
		Metadata: map[string]any{"name": hook.Name, "channel_id": hook.ChannelID}})
	writeJSON(w, http.StatusOK, map[string]any{"webhook": viewWebhook(hook)})
}

func (a *API) adminResetWebhookToken(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	token, hash := newSecret("")
	if err := a.Store.SetWebhookToken(ctx, id, hash); err != nil {
		a.fail(w, r, err)
		return
	}
	hook, err := a.Store.GetWebhook(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "webhook.token_reset", TargetType: "webhook", TargetID: id, Metadata: map[string]any{"name": hook.Name}})
	writeJSON(w, http.StatusOK, map[string]any{"webhook": viewWebhook(hook), "url": a.webhookURL(id, token)})
}

func (a *API) adminDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	hook, err := a.Store.GetWebhook(ctx, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.DeleteWebhook(ctx, id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "webhook.deleted", TargetType: "webhook", TargetID: id, Metadata: map[string]any{"name": hook.Name}})
	noContent(w)
}

// executeWebhook posts a message: POST /api/webhooks/{id}/{token} with
// {"content": "..."} (or "text", as Slack-style senders use) and an
// optional "username" that replaces the webhook's name.
func (a *API) executeWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if ok, retry, err := a.Limiter.Allow(ctx, "hook:"+id, ratelimit.Webhook); err == nil && !ok {
		a.fail(w, r, apperr.RateLimited(retry))
		return
	}
	hook, err := a.Store.WebhookByToken(ctx, id, keys.SHA256(chi.URLParam(r, "token")))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Content  string `json:"content"`
		Text     string `json:"text"`
		Username string `json:"username"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	content := req.Content
	if content == "" {
		content = req.Text
	}
	var name string
	if strings.TrimSpace(req.Username) != "" {
		if name, err = integrationName("username", req.Username); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	v, err := a.Chat.SendWebhook(ctx, hook, name, content)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if r.URL.Query().Get("wait") == "true" {
		writeJSON(w, http.StatusOK, v)
		return
	}
	noContent(w)
}

// ---------------------------------------------------------------------------
// Bot accounts
// ---------------------------------------------------------------------------

type botView struct {
	UserID        string     `json:"user_id"`
	Username      string     `json:"username"`
	DisplayName   *string    `json:"display_name"`
	AccountStatus string     `json:"account_status"`
	HasToken      bool       `json:"has_token"`
	CreatedBy     *string    `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	LastUsedAt    *time.Time `json:"last_used_at"`
}

func viewBot(b store.Bot) botView {
	return botView{UserID: b.UserID, Username: b.Username, DisplayName: b.DisplayName, AccountStatus: b.AccountStatus,
		HasToken: b.HasToken, CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt, LastUsedAt: b.LastUsedAt}
}

func (a *API) botByID(ctx context.Context, id string) (botView, error) {
	list, err := a.Store.ListBots(ctx)
	if err != nil {
		return botView{}, err
	}
	for _, b := range list {
		if b.UserID == id {
			return viewBot(b), nil
		}
	}
	return botView{}, apperr.ErrNotFound
}

func (a *API) adminListBots(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListBots(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]botView, len(list))
	for i, b := range list {
		out[i] = viewBot(b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": out})
}

func (a *API) adminCreateBot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	}
	if err := decode(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	role, err := a.Store.GetRoleBySystemKey(ctx, "user")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	actor := userFrom(ctx)
	token, hash := newSecret(botTokenPrefix)
	u, err := a.Auth.CreateUser(ctx, auth.CreateUserInput{
		Username: req.Username, DisplayName: req.DisplayName, RoleIDs: []string{role.ID}, CreatedBy: &actor.ID, BotTokenHash: hash,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Hub.UserChanged(ctx, u.ID)
	bot, err := a.botByID(ctx, u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"bot": bot, "token": token})
}

// botTarget loads a bot account the actor may manage (role hierarchy).
func (a *API) botTarget(r *http.Request) (*store.User, error) {
	target, _, err := a.loadTarget(r, false)
	if err != nil {
		return nil, err
	}
	if !target.IsBot {
		return nil, apperr.ErrNotFound
	}
	return target, nil
}

func (a *API) adminResetBotToken(w http.ResponseWriter, r *http.Request) {
	target, err := a.botTarget(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	actor := userFrom(ctx)
	token, hash := newSecret(botTokenPrefix)
	if err := a.Store.SetBotToken(ctx, target.ID, hash, &actor.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "bot.token_reset", TargetType: "user", TargetID: target.ID, Metadata: map[string]any{"username": target.Username}})
	bot, err := a.botByID(ctx, target.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": bot, "token": token})
}

func (a *API) adminRevokeBotToken(w http.ResponseWriter, r *http.Request) {
	target, err := a.botTarget(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := a.Store.DeleteBotToken(ctx, target.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Audit.Log(ctx, audit.Event{Action: "bot.token_revoked", TargetType: "user", TargetID: target.ID, Metadata: map[string]any{"username": target.Username}})
	noContent(w)
}

// botRoutes are the requests a bot token may make: reading channels,
// users and messages, posting, editing its own messages, reactions and
// uploads. Everything else (settings, moderation, administration, the
// WebSocket) needs a person's session.
var botRoutes = []struct {
	methods string
	path    *regexp.Regexp
}{
	{"GET", regexp.MustCompile(`^/api/users/me$`)},
	{"GET", regexp.MustCompile(`^/api/users(/[0-9a-f-]{36})?$`)},
	{"GET", regexp.MustCompile(`^/api/channels(/[0-9a-f-]{36})?$`)},
	{"GET POST", regexp.MustCompile(`^/api/(channels|dms)/[0-9a-f-]{36}/messages$`)},
	{"GET", regexp.MustCompile(`^/api/(channels|dms)/[0-9a-f-]{36}/pins$`)},
	{"GET POST", regexp.MustCompile(`^/api/dms$`)},
	{"GET PATCH DELETE", regexp.MustCompile(`^/api/messages/[0-9a-f-]{36}$`)},
	{"GET", regexp.MustCompile(`^/api/messages/[0-9a-f-]{36}/replies$`)},
	{"PUT DELETE", regexp.MustCompile(`^/api/messages/[0-9a-f-]{36}/reactions/[^/]+$`)},
	{"POST", regexp.MustCompile(`^/api/files$`)},
	{"GET", regexp.MustCompile(`^/api/emojis$`)},
}

func botAllowed(method, path string) bool {
	path = strings.ToLower(strings.TrimSuffix(path, "/"))
	for _, rt := range botRoutes {
		if strings.Contains(" "+rt.methods+" ", " "+method+" ") && rt.path.MatchString(path) {
			return true
		}
	}
	return false
}

// authenticateBot resolves "Authorization: Bot <token>".
func (a *API) authenticateBot(r *http.Request, token string) (*auth.Principal, error) {
	if !botAllowed(r.Method, r.URL.Path) {
		return nil, apperr.Forbidden("bot_forbidden", "Bot accounts cannot use this endpoint.")
	}
	id, err := a.Store.BotByToken(r.Context(), keys.SHA256(token))
	if err != nil {
		return nil, apperr.ErrUnauthenticated
	}
	return &auth.Principal{UserID: id}, nil
}
