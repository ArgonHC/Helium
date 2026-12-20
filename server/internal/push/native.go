package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// Push to the mobile apps: Android devices receive notifications through
// Firebase Cloud Messaging (HTTP v1 API, service account), iOS devices
// through the Apple Push Notification service (token-based authentication
// with a .p8 key). Both are optional; the credentials belong to whoever
// builds the apps and are stored encrypted in the internal settings.

const nativeKey = "push.native"

// SettingsStore persists the native push configuration (settings.Service).
type SettingsStore interface {
	Raw(ctx context.Context, key string) (json.RawMessage, error)
	SetInternal(ctx context.Context, key string, value any) error
}

// FCMConfig is the Firebase service account; the private key is stored
// encrypted.
type FCMConfig struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"-"`
}

// APNsConfig is the APNs authentication key; the key is stored encrypted.
type APNsConfig struct {
	KeyID    string `json:"key_id"`
	TeamID   string `json:"team_id"`
	BundleID string `json:"bundle_id"`
	Key      string `json:"-"`
}

// NativeConfig holds both providers; nil means not configured.
type NativeConfig struct {
	FCM  *FCMConfig  `json:"fcm,omitempty"`
	APNs *APNsConfig `json:"apns,omitempty"`
}

type storedNative struct {
	FCM        *FCMConfig  `json:"fcm,omitempty"`
	FCMKey     string      `json:"fcm_key,omitempty"`
	APNs       *APNsConfig `json:"apns,omitempty"`
	APNsSecret string      `json:"apns_key,omitempty"`
}

// NativeInput changes the configuration (admin API). A nil field keeps the
// current value; an empty service account or RemoveAPNs removes a provider.
type NativeInput struct {
	FCMServiceAccount *string    `json:"fcm_service_account"`
	APNs              *APNsInput `json:"apns"`
	RemoveAPNs        bool       `json:"remove_apns"`
}

// APNsInput configures APNs; an empty private key keeps the stored key.
type APNsInput struct {
	KeyID      string `json:"key_id"`
	TeamID     string `json:"team_id"`
	BundleID   string `json:"bundle_id"`
	PrivateKey string `json:"private_key"`
}

// NativeStatus tells the apps which platforms the server can reach.
type NativeStatus struct {
	Android bool `json:"android"`
	IOS     bool `json:"ios"`
}

var (
	appleIDPattern  = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	bundleIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	fcmTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_:-]+$`)
	apnsTokenRegexp = regexp.MustCompile(`^[0-9a-fA-F]{64,200}$`)
)

const fcmTokenURL = "https://oauth2.googleapis.com/token"

// parseServiceAccount validates a Firebase service account JSON file.
func parseServiceAccount(raw string) (*FCMConfig, error) {
	var sa struct {
		Type        string `json:"type"`
		ProjectID   string `json:"project_id"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(raw), &sa); err != nil {
		return nil, apperr.Invalid("fcm_service_account", "The service account must be the JSON file from the Firebase console.")
	}
	if sa.Type != "service_account" || sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, apperr.Invalid("fcm_service_account", "The JSON file is not a service account key.")
	}
	if sa.TokenURI != "" && sa.TokenURI != fcmTokenURL {
		return nil, apperr.Invalid("fcm_service_account", "The service account uses an unknown token endpoint.")
	}
	if _, err := parseRSAKey(sa.PrivateKey); err != nil {
		return nil, apperr.Invalid("fcm_service_account", "The private key of the service account is invalid.")
	}
	return &FCMConfig{ProjectID: sa.ProjectID, ClientEmail: sa.ClientEmail, PrivateKey: sa.PrivateKey}, nil
}

func parseRSAKey(p string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(p))
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		if rk, err2 := x509.ParsePKCS1PrivateKey(block.Bytes); err2 == nil {
			return rk, nil
		}
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return rk, nil
}

func parseECKey(p string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(p)))
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok || ek.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return ek, nil
}

// apply merges an admin change into the current configuration.
func (in NativeInput) apply(cur NativeConfig) (NativeConfig, error) {
	next := cur
	if in.FCMServiceAccount != nil {
		if strings.TrimSpace(*in.FCMServiceAccount) == "" {
			next.FCM = nil
		} else {
			fcm, err := parseServiceAccount(*in.FCMServiceAccount)
			if err != nil {
				return cur, err
			}
			next.FCM = fcm
		}
	}
	if in.RemoveAPNs {
		next.APNs = nil
	} else if a := in.APNs; a != nil {
		c := &APNsConfig{
			KeyID: strings.TrimSpace(a.KeyID), TeamID: strings.TrimSpace(a.TeamID), BundleID: strings.TrimSpace(a.BundleID),
		}
		switch {
		case !appleIDPattern.MatchString(c.KeyID):
			return cur, apperr.Invalid("apns.key_id", "The key ID has 10 letters and digits.")
		case !appleIDPattern.MatchString(c.TeamID):
			return cur, apperr.Invalid("apns.team_id", "The team ID has 10 letters and digits.")
		case !bundleIDPattern.MatchString(c.BundleID) || len(c.BundleID) > 155:
			return cur, apperr.Invalid("apns.bundle_id", "Enter the bundle ID of the iOS app, e.g. io.github.example.helium.")
		}
		switch {
		case strings.TrimSpace(a.PrivateKey) != "":
			if _, err := parseECKey(a.PrivateKey); err != nil {
				return cur, apperr.Invalid("apns.private_key", "The key must be the .p8 file from your Apple developer account.")
			}
			c.Key = strings.TrimSpace(a.PrivateKey)
		case cur.APNs != nil:
			c.Key = cur.APNs.Key
		default:
			return cur, apperr.Invalid("apns.private_key", "The .p8 key is required.")
		}
		next.APNs = c
	}
	return next, nil
}

// nativeSenders are the clients built from a configuration.
type nativeSenders struct {
	cfg  NativeConfig
	fcm  *fcmClient
	apns *apnsClient
}

func newNativeSenders(cfg NativeConfig, client *http.Client) (*nativeSenders, error) {
	s := &nativeSenders{cfg: cfg}
	var err error
	if cfg.FCM != nil {
		if s.fcm, err = newFCMClient(*cfg.FCM, client); err != nil {
			return nil, err
		}
	}
	if cfg.APNs != nil {
		if s.apns, err = newAPNsClient(*cfg.APNs, client); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *nativeSenders) status() NativeStatus {
	if s == nil {
		return NativeStatus{}
	}
	return NativeStatus{Android: s.fcm != nil, IOS: s.apns != nil}
}

// nativeMessage is what the apps receive.
type nativeMessage struct {
	Title, Body, URL, Tag, Kind string
}

func messageFrom(n chat.Notification) nativeMessage {
	return nativeMessage{Title: n.Title, Body: n.Body, URL: n.URL, Tag: n.Tag, Kind: n.Kind}
}

// collapseID shortens a notification tag to an opaque identifier that fits
// the provider limits (APNs: 64 bytes).
func collapseID(tag string) string {
	if tag == "" {
		return ""
	}
	h := sha256.Sum256([]byte(tag))
	return base64.RawURLEncoding.EncodeToString(h[:24])
}

// deliveryResult is the outcome of one push; Gone means the token is no
// longer valid and is deleted.
type deliveryResult struct {
	OK   bool
	Gone bool
	Err  error
}

func (s *nativeSenders) send(ctx context.Context, d store.PushDevice, m nativeMessage) deliveryResult {
	switch {
	case d.Platform == store.PlatformAndroid && s.fcm != nil:
		return s.fcm.send(ctx, d.Token, m)
	case d.Platform == store.PlatformIOS && s.apns != nil:
		return s.apns.send(ctx, d.Token, d.Sandbox, m)
	}
	return deliveryResult{Err: errNotConfigured}
}

var errNotConfigured = errors.New("push: provider not configured")

func newProviderClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			IdleConnTimeout:       5 * time.Minute,
			// APNs only speaks HTTP/2.
			ForceAttemptHTTP2: true,
		},
	}
}

// ---------------------------------------------------------------------------
// Service integration
// ---------------------------------------------------------------------------

func (s *Service) loadNative(ctx context.Context) (NativeConfig, error) {
	if s.settings == nil {
		return NativeConfig{}, nil
	}
	raw, err := s.settings.Raw(ctx, nativeKey)
	if err != nil || raw == nil {
		return NativeConfig{}, err
	}
	var st storedNative
	if err := json.Unmarshal(raw, &st); err != nil {
		return NativeConfig{}, fmt.Errorf("push: native settings: %w", err)
	}
	cfg := NativeConfig{FCM: st.FCM, APNs: st.APNs}
	if cfg.FCM != nil {
		if cfg.FCM.PrivateKey, err = s.open(st.FCMKey, nativeKey+".fcm"); err != nil {
			return NativeConfig{}, fmt.Errorf("push: FCM key: %w", err)
		}
	}
	if cfg.APNs != nil {
		if cfg.APNs.Key, err = s.open(st.APNsSecret, nativeKey+".apns"); err != nil {
			return NativeConfig{}, fmt.Errorf("push: APNs key: %w", err)
		}
	}
	return cfg, nil
}

func (s *Service) open(v, aad string) (string, error) {
	ct, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", keys.ErrDecrypt
	}
	pt, err := s.box.Open(ct, []byte(aad))
	return string(pt), err
}

func (s *Service) seal(v, aad string) (string, error) {
	ct, err := s.box.Seal([]byte(v), []byte(aad))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

// reloadNative builds the provider clients from the stored configuration.
func (s *Service) reloadNative(ctx context.Context) error {
	cfg, err := s.loadNative(ctx)
	if err != nil {
		s.native.Store(nil)
		return err
	}
	senders, err := newNativeSenders(cfg, s.providerClient)
	if err != nil {
		s.native.Store(nil)
		return err
	}
	s.native.Store(senders)
	return nil
}

// NativeAdminView is the configuration without secrets.
type NativeAdminView struct {
	FCM     *FCMConfig     `json:"fcm"`
	APNs    *APNsConfig    `json:"apns"`
	Devices map[string]int `json:"devices"`
}

// NativeAdmin returns the configuration for the admin page.
func (s *Service) NativeAdmin(ctx context.Context) (NativeAdminView, error) {
	cfg, err := s.loadNative(ctx)
	if err != nil {
		return NativeAdminView{}, err
	}
	counts, err := s.store.CountPushDevices(ctx)
	if err != nil {
		return NativeAdminView{}, err
	}
	return NativeAdminView{FCM: cfg.FCM, APNs: cfg.APNs, Devices: counts}, nil
}

// ConfigureNative validates and stores a change of the configuration.
func (s *Service) ConfigureNative(ctx context.Context, in NativeInput) error {
	if s.settings == nil {
		return errors.New("push: no settings store")
	}
	cur, err := s.loadNative(ctx)
	if err != nil {
		// Unreadable secrets (a new encryption key) can be replaced.
		s.log.Warn("native push settings unreadable, starting over", "error", err)
		cur = NativeConfig{}
	}
	next, err := in.apply(cur)
	if err != nil {
		return err
	}
	st := storedNative{FCM: next.FCM, APNs: next.APNs}
	if next.FCM != nil {
		if st.FCMKey, err = s.seal(next.FCM.PrivateKey, nativeKey+".fcm"); err != nil {
			return err
		}
	}
	if next.APNs != nil {
		if st.APNsSecret, err = s.seal(next.APNs.Key, nativeKey+".apns"); err != nil {
			return err
		}
	}
	if err := s.settings.SetInternal(ctx, nativeKey, st); err != nil {
		return err
	}
	return s.reloadNative(ctx)
}

// NativeStatus reports which platforms receive push notifications.
func (s *Service) NativeStatus() NativeStatus {
	return s.native.Load().status()
}

// DeviceInput registers an app installation.
type DeviceInput struct {
	Platform string `json:"platform"`
	Token    string `json:"token"`
	Sandbox  bool   `json:"sandbox"`
}

// RegisterDevice validates and stores a device token.
func (s *Service) RegisterDevice(ctx context.Context, userID string, sessionID *string, in DeviceInput) error {
	switch in.Platform {
	case store.PlatformAndroid:
		if len(in.Token) < 16 || len(in.Token) > 4096 || !fcmTokenPattern.MatchString(in.Token) {
			return apperr.Invalid("token", "Invalid device token.")
		}
		in.Sandbox = false
	case store.PlatformIOS:
		if !apnsTokenRegexp.MatchString(in.Token) {
			return apperr.Invalid("token", "Invalid device token.")
		}
		in.Token = strings.ToLower(in.Token)
	default:
		return apperr.Invalid("platform", "The platform must be android or ios.")
	}
	return s.store.UpsertPushDevice(ctx, store.PushDevice{
		UserID: userID, SessionID: sessionID, Platform: in.Platform, Token: in.Token, Sandbox: in.Sandbox,
	})
}

// UnregisterDevice removes a device token of a user.
func (s *Service) UnregisterDevice(ctx context.Context, userID, token string) error {
	// APNs tokens are stored in lower case; FCM tokens are case-sensitive.
	if apnsTokenRegexp.MatchString(token) {
		token = strings.ToLower(token)
	}
	return s.store.DeletePushDevice(ctx, userID, token)
}

// TestResult is the outcome of a test notification.
type TestResult struct {
	Devices int      `json:"devices"`
	Sent    int      `json:"sent"`
	Errors  []string `json:"errors"`
}

// SendTest sends a notification to the app installations of one user and
// reports the provider answers (admin page).
func (s *Service) SendTest(ctx context.Context, userID string, n chat.Notification) (TestResult, error) {
	devices, err := s.store.PushDevices(ctx, userID)
	if err != nil {
		return TestResult{}, err
	}
	res := TestResult{Devices: len(devices), Errors: []string{}}
	senders := s.native.Load()
	for _, d := range devices {
		r := deliveryResult{Err: errNotConfigured}
		if senders != nil {
			r = senders.send(ctx, d, messageFrom(n))
		}
		if r.Err != errNotConfigured {
			if err := s.store.RecordPushDeviceResult(ctx, d.ID, r.OK, r.Gone); err != nil {
				s.log.Error("record push result", "error", err)
			}
		}
		if r.OK {
			res.Sent++
		} else if r.Err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", d.Platform, r.Err))
		}
	}
	return res, nil
}

func (s *Service) notifyDevices(ctx context.Context, userID string, m nativeMessage) {
	senders := s.native.Load()
	if senders == nil || (senders.fcm == nil && senders.apns == nil) {
		return
	}
	devices, err := s.store.PushDevices(ctx, userID)
	if err != nil {
		s.log.Error("load push devices", "error", err)
		return
	}
	for _, d := range devices {
		r := senders.send(ctx, d, m)
		if r.Err == errNotConfigured {
			continue
		}
		if r.Err != nil {
			s.log.Debug("native push failed", "platform", d.Platform, "error", r.Err)
		}
		if err := s.store.RecordPushDeviceResult(ctx, d.ID, r.OK, r.Gone); err != nil {
			s.log.Error("record push result", "error", err)
		}
	}
}
