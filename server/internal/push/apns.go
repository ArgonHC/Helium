package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// APNs refuses provider tokens older than an hour and rate-limits new ones
// (at most one every 20 minutes), so a token is reused for 40 minutes.
const apnsTokenLifetime = 40 * time.Minute

// apnsClient sends alerts through the Apple Push Notification service with
// token-based authentication (HTTP/2).
type apnsClient struct {
	keyID, teamID, topic string
	key                  *ecdsa.PrivateKey
	client               *http.Client
	production, sandbox  string
	now                  func() time.Time

	mu       sync.Mutex
	token    string
	issuedAt time.Time
}

func newAPNsClient(cfg APNsConfig, client *http.Client) (*apnsClient, error) {
	key, err := parseECKey(cfg.Key)
	if err != nil {
		return nil, fmt.Errorf("push: APNs key: %w", err)
	}
	return &apnsClient{
		keyID: cfg.KeyID, teamID: cfg.TeamID, topic: cfg.BundleID, key: key, client: client,
		production: "https://api.push.apple.com", sandbox: "https://api.sandbox.push.apple.com",
		now: time.Now,
	}, nil
}

func (c *apnsClient) providerToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.token != "" && now.Sub(c.issuedAt) < apnsTokenLifetime {
		return c.token, nil
	}
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": c.teamID, "iat": now.Unix()})
	t.Header["kid"] = c.keyID
	signed, err := t.SignedString(c.key)
	if err != nil {
		return "", err
	}
	c.token, c.issuedAt = signed, now
	return signed, nil
}

func (c *apnsClient) resetToken() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

type apnsAlert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type apnsPayload struct {
	APS struct {
		Alert    apnsAlert `json:"alert"`
		Sound    string    `json:"sound"`
		ThreadID string    `json:"thread-id,omitempty"`
	} `json:"aps"`
	URL  string `json:"url,omitempty"`
	Kind string `json:"kind,omitempty"`
	Tag  string `json:"tag,omitempty"`
}

func apnsBody(m nativeMessage) apnsPayload {
	var p apnsPayload
	p.APS.Alert = apnsAlert{Title: m.Title, Body: m.Body}
	p.APS.Sound = "default"
	p.APS.ThreadID = collapseID(m.Tag)
	p.URL, p.Kind, p.Tag = m.URL, m.Kind, m.Tag
	return p
}

func (c *apnsClient) send(ctx context.Context, token string, sandbox bool, m nativeMessage) deliveryResult {
	jwtToken, err := c.providerToken()
	if err != nil {
		return deliveryResult{Err: err}
	}
	body, err := json.Marshal(apnsBody(m))
	if err != nil {
		return deliveryResult{Err: err}
	}
	base := c.production
	if sandbox {
		base = c.sandbox
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+token, bytes.NewReader(body))
	if err != nil {
		return deliveryResult{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "bearer "+jwtToken)
	req.Header.Set("apns-topic", c.topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-expiration", strconv.FormatInt(c.now().Add(time.Hour).Unix(), 10))
	if id := collapseID(m.Tag); id != "" {
		req.Header.Set("apns-collapse-id", id)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return deliveryResult{Err: err}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode == http.StatusOK {
		return deliveryResult{OK: true}
	}
	var e struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &e)
	reason := e.Reason
	if reason == "" {
		reason = resp.Status
	}
	switch reason {
	case "ExpiredProviderToken", "InvalidProviderToken":
		c.resetToken()
	}
	// Unregistered (410): the app was removed. BadDeviceToken: a token of
	// the other environment or another app. DeviceTokenNotForTopic: a token
	// of another bundle ID.
	gone := resp.StatusCode == http.StatusGone || reason == "Unregistered" || reason == "BadDeviceToken" ||
		reason == "DeviceTokenNotForTopic"
	return deliveryResult{Gone: gone, Err: fmt.Errorf("APNs: %s", reason)}
}
