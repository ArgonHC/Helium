package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

// fcmClient sends messages with the FCM HTTP v1 API. Access tokens come
// from the service account (OAuth 2.0 JWT bearer grant) and are reused
// until shortly before they expire.
type fcmClient struct {
	project  string
	endpoint string
	client   *http.Client
	tokens   oauth2.TokenSource
}

func newFCMClient(cfg FCMConfig, client *http.Client) (*fcmClient, error) {
	if _, err := parseRSAKey(cfg.PrivateKey); err != nil {
		return nil, fmt.Errorf("push: FCM key: %w", err)
	}
	jc := &jwt.Config{
		Email:      cfg.ClientEmail,
		PrivateKey: []byte(cfg.PrivateKey),
		Scopes:     []string{fcmScope},
		TokenURL:   fcmTokenURL,
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	return &fcmClient{
		project:  cfg.ProjectID,
		endpoint: "https://fcm.googleapis.com",
		client:   client,
		tokens:   oauth2.ReuseTokenSource(nil, jc.TokenSource(ctx)),
	}, nil
}

type fcmAndroidNotification struct {
	Tag          string `json:"tag,omitempty"`
	ChannelID    string `json:"channel_id"`
	DefaultSound bool   `json:"default_sound"`
}

type fcmRequest struct {
	Message struct {
		Token        string            `json:"token"`
		Notification map[string]string `json:"notification"`
		Data         map[string]string `json:"data"`
		Android      struct {
			Priority     string                 `json:"priority"`
			TTL          string                 `json:"ttl"`
			CollapseKey  string                 `json:"collapse_key,omitempty"`
			Notification fcmAndroidNotification `json:"notification"`
		} `json:"android"`
	} `json:"message"`
}

func fcmPayload(token string, m nativeMessage) fcmRequest {
	var req fcmRequest
	req.Message.Token = token
	req.Message.Notification = map[string]string{"title": m.Title, "body": m.Body}
	req.Message.Data = map[string]string{"url": m.URL, "kind": m.Kind, "tag": m.Tag}
	req.Message.Android.Priority = "HIGH"
	req.Message.Android.TTL = "3600s"
	req.Message.Android.CollapseKey = collapseID(m.Tag)
	// The channel is created by the Android app (MainActivity).
	req.Message.Android.Notification = fcmAndroidNotification{Tag: collapseID(m.Tag), ChannelID: "messages", DefaultSound: true}
	return req
}

func (c *fcmClient) send(ctx context.Context, token string, m nativeMessage) deliveryResult {
	tok, err := c.tokens.Token()
	if err != nil {
		return deliveryResult{Err: fmt.Errorf("access token: %w", err)}
	}
	body, err := json.Marshal(fcmPayload(token, m))
	if err != nil {
		return deliveryResult{Err: err}
	}
	u := c.endpoint + "/v1/projects/" + url.PathEscape(c.project) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return deliveryResult{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return deliveryResult{Err: err}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusOK {
		return deliveryResult{OK: true}
	}
	code := fcmErrorCode(raw)
	// UNREGISTERED: the app was uninstalled or the token expired.
	// SENDER_ID_MISMATCH: the token belongs to another Firebase project
	// (an app build that is not configured for this server).
	gone := code == "UNREGISTERED" || code == "SENDER_ID_MISMATCH"
	if code == "" {
		code = resp.Status
	}
	return deliveryResult{Gone: gone, Err: fmt.Errorf("FCM: %s", code)}
}

// fcmErrorCode extracts the FCM error code from an error response, e.g.
// {"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}.
func fcmErrorCode(raw []byte) string {
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	for _, d := range e.Error.Details {
		if d.ErrorCode != "" {
			return d.ErrorCode
		}
	}
	if e.Error.Status != "" {
		return strings.TrimSpace(e.Error.Status + " " + e.Error.Message)
	}
	return ""
}
