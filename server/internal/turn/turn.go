// Package turn issues time-limited TURN credentials (TURN REST API,
// draft-uberti-behave-turn-rest) for coturn's use-auth-secret mode.
package turn

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // mandated by the TURN REST API / coturn
	"encoding/base64"
	"fmt"
	"net/netip"
	"strconv"
	"time"
)

// ICEServer is the RTCIceServer dictionary sent to browsers.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// Issuer creates credentials.
type Issuer struct {
	secret []byte
	host   string
	port   int
	ttl    time.Duration
	now    func() time.Time
}

// New creates an issuer. host is the public domain (or IP) of coturn.
func New(secret, host string, port int, ttl time.Duration) *Issuer {
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		host = "[" + host + "]"
	}
	return &Issuer{secret: []byte(secret), host: host, port: port, ttl: ttl, now: time.Now}
}

// Credentials returns STUN and TURN servers for a user. The user name is
// "<expiry>:<user id>", the password base64(HMAC-SHA1(secret, user name)).
func (i *Issuer) Credentials(userID string) ([]ICEServer, time.Time) {
	expires := i.now().Add(i.ttl).Truncate(time.Second)
	username := strconv.FormatInt(expires.Unix(), 10) + ":" + userID
	mac := hmac.New(sha1.New, i.secret)
	mac.Write([]byte(username))
	credential := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	addr := fmt.Sprintf("%s:%d", i.host, i.port)
	return []ICEServer{
		{URLs: []string{"stun:" + addr}},
		{URLs: []string{"turn:" + addr + "?transport=udp", "turn:" + addr + "?transport=tcp"},
			Username: username, Credential: credential},
	}, expires
}
