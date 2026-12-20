// Package push sends notifications to offline users: Web Push (RFC
// 8030/8291/8292) to browsers, and FCM or APNs to the mobile apps
// (native.go).
package push

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/netguard"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Service sends notifications.
type Service struct {
	store      *store.Store
	client     *http.Client
	privateKey string // base64url scalar
	publicKey  string // base64url uncompressed point
	subscriber string
	log        *slog.Logger

	settings       SettingsStore
	box            *keys.Box
	providerClient *http.Client
	native         atomic.Pointer[nativeSenders]
}

// New derives the VAPID key pair from the server encryption key, so that
// subscriptions stay valid across restarts without storing another secret,
// and loads the native push configuration from settings (may be nil).
func New(ctx context.Context, st *store.Store, settings SettingsStore, rootKey []byte, publicURL string, log *slog.Logger) (*Service, error) {
	seed := keys.Derive(rootKey, keys.PurposeVAPID)
	var priv *ecdh.PrivateKey
	var err error
	for i := 0; i < 8; i++ {
		if priv, err = ecdh.P256().NewPrivateKey(seed); err == nil {
			break
		}
		h := sha256.Sum256(seed)
		seed = h[:]
	}
	if err != nil {
		return nil, err
	}
	box, err := keys.NewBox(keys.Derive(rootKey, keys.PurposePushSecrets))
	if err != nil {
		return nil, err
	}
	svc := &Service{
		store: st,
		client: netguard.NewClient(netguard.Options{
			Timeout: 10 * time.Second, MaxRedirects: 0, Ports: []int{443},
		}),
		privateKey: base64.RawURLEncoding.EncodeToString(priv.Bytes()),
		publicKey:  base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		subscriber: publicURL,
		log:        log,

		settings:       settings,
		box:            box,
		providerClient: newProviderClient(),
	}
	if err := svc.reloadNative(ctx); err != nil {
		log.Error("native push disabled: invalid configuration", "error", err)
	}
	return svc, nil
}

// PublicKey returns the VAPID application server key for the browser.
func (s *Service) PublicKey() string { return s.publicKey }

// SubscriptionInput is the JSON of a browser PushSubscription.
type SubscriptionInput struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func decodeB64(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(s)
	}
	return b, err
}

// Subscribe validates and stores a subscription.
func (s *Service) Subscribe(ctx context.Context, userID string, sessionID *string, in SubscriptionInput) error {
	u, err := url.Parse(in.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(in.Endpoint) > 2048 ||
		(u.Port() != "" && u.Port() != "443") {
		return apperr.Invalid("endpoint", "The push endpoint must be an https URL.")
	}
	if err := netguard.CheckHost(ctx, u.Hostname()); err != nil {
		return apperr.Invalid("endpoint", "The push endpoint is not reachable.")
	}
	p256, err := decodeB64(in.Keys.P256DH)
	if err != nil || len(p256) != 65 {
		return apperr.Invalid("keys.p256dh", "Invalid key.")
	}
	if _, err := ecdh.P256().NewPublicKey(p256); err != nil {
		return apperr.Invalid("keys.p256dh", "Invalid key.")
	}
	auth, err := decodeB64(in.Keys.Auth)
	if err != nil || len(auth) != 16 {
		return apperr.Invalid("keys.auth", "Invalid key.")
	}
	return s.store.UpsertPushSubscription(ctx, store.PushSubscription{
		UserID: userID, SessionID: sessionID, Endpoint: in.Endpoint, P256DH: p256, AuthSecret: auth,
	})
}

// Unsubscribe removes a subscription.
func (s *Service) Unsubscribe(ctx context.Context, userID, endpoint string) error {
	return s.store.DeletePushSubscription(ctx, userID, endpoint)
}

// Allowed decides whether a notification of the given kind reaches a user:
// never in do not disturb or during quiet hours, never for a muted
// conversation or the level "none", and plain channel messages only with
// the level "all".
func Allowed(p store.PushPref, kind string, now time.Time) bool {
	if p.DND || p.Quiet.QuietAt(now) {
		return false
	}
	o := p.Override
	if o.MutedAt(now) {
		return false
	}
	level := store.LevelDefault
	if o != nil {
		level = o.Level
	}
	switch {
	case level == store.LevelNone:
		return false
	case kind == "message":
		return level == store.LevelAll
	}
	return true
}

// Notify implements chat.Notifier. Users whose preferences exclude the
// notification (see Allowed) are skipped.
func (s *Service) Notify(ctx context.Context, userIDs []string, n chat.Notification) {
	payload, err := json.Marshal(n)
	if err != nil {
		return
	}
	prefs, err := s.store.PushPrefs(ctx, userIDs, n.Target)
	if err != nil {
		s.log.Error("load notification preferences", "error", err)
		return
	}
	now := time.Now()
	for _, uid := range userIDs {
		if p, ok := prefs[uid]; !ok || !Allowed(p, n.Kind, now) {
			continue
		}
		subs, err := s.store.PushSubscriptions(ctx, uid)
		if err != nil {
			s.log.Error("load push subscriptions", "error", err)
			continue
		}
		for _, sub := range subs {
			s.send(ctx, sub, payload, n.Tag)
		}
		s.notifyDevices(ctx, uid, messageFrom(n))
	}
}

func (s *Service) send(ctx context.Context, sub store.PushSubscription, payload []byte, tag string) {
	topic := ""
	if tag != "" {
		h := sha256.Sum256([]byte(tag))
		topic = base64.RawURLEncoding.EncodeToString(h[:24]) // max 32 URL-safe characters
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys: webpush.Keys{
			P256dh: base64.RawURLEncoding.EncodeToString(sub.P256DH),
			Auth:   base64.RawURLEncoding.EncodeToString(sub.AuthSecret),
		},
	}, &webpush.Options{
		HTTPClient: s.client, Subscriber: s.subscriber, TTL: 3600, Urgency: webpush.UrgencyHigh, Topic: topic,
		VAPIDPublicKey: s.publicKey, VAPIDPrivateKey: s.privateKey,
	})
	ok, gone := false, false
	switch {
	case err != nil:
		if errors.Is(err, netguard.ErrForbiddenAddress) {
			gone = true
		}
	default:
		resp.Body.Close()
		ok = resp.StatusCode >= 200 && resp.StatusCode < 300
		gone = resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone
	}
	if err := s.store.RecordPushResult(ctx, sub.ID, ok, gone); err != nil {
		s.log.Error("record push result", "error", err)
	}
}
