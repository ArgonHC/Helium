// Package federation connects Helium servers with each other.
//
// Administrators of two servers each enter the other server's URL. Every
// server has an Ed25519 key pair (derived from ENCRYPTION_KEY) and a random
// server id; both are published at GET /api/federation/info and fetched
// over HTTPS when a peer is added. From then on the servers talk to each
// other with signed requests (and signed responses), so a request is only
// accepted from the key the administrator saw when adding the peer.
//
// Trust is decided by each server for itself: "users of the peer may sign
// in here" (trust_inbound). A user of server B signs in on server A like
// with OpenID Connect: A sends the browser to B, B authenticates the user,
// asks for consent and sends the browser back with a one-time code, which A
// redeems at B with a signed request for the user's identity. A creates (or
// reuses) a local account linked to (B's server id, the user's id on B).
package federation

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

// Protocol is the federation protocol version this server speaks.
const Protocol = 1

// Header names of signed requests and responses.
const (
	HeaderServer    = "Helium-Server"
	HeaderAudience  = "Helium-Audience"
	HeaderTimestamp = "Helium-Timestamp"
	HeaderNonce     = "Helium-Nonce"
	HeaderSignature = "Helium-Signature"
)

// MaxClockSkew is how far the timestamp of a signed message may differ from
// the local clock.
const MaxClockSkew = 5 * time.Minute

// Info is the public identity of a server (GET /api/federation/info).
type Info struct {
	Protocol  int    `json:"protocol"`
	ServerID  string `json:"server_id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	PublicKey string `json:"public_key"`
}

// Errors of the federation protocol. Each has a stable code that the admin
// page and the login page translate.
var (
	ErrInvalidURL       = apperr.Invalid("url", "Enter the address of a Helium server, for example https://chat.example.com.")
	ErrUnreachable      = apperr.New(http.StatusBadGateway, "federation_unreachable", "The other server could not be reached.")
	ErrInvalidResponse  = apperr.New(http.StatusBadGateway, "federation_invalid_response", "The other server sent an invalid answer. Is it a Helium server with the same version?")
	ErrBadSignature     = apperr.New(http.StatusBadGateway, "federation_bad_signature", "The other server's signature does not match its stored key.")
	ErrUnknownServer    = apperr.NotFound("federation_unknown_server", "This server is not connected to the other server.")
	ErrUntrusted        = apperr.Forbidden("federation_untrusted", "Users of this server may not sign in there.")
	ErrSelf             = apperr.BadRequest("federation_self", "This is the address of this server.")
	ErrExists           = apperr.Conflict("federation_exists", "This server is already connected.")
	ErrURLMismatch      = apperr.BadRequest("federation_url_mismatch", "The server reports a different address. Enter its public address.")
	ErrKeyChanged       = apperr.Conflict("federation_key_changed", "The other server's key changed. Compare the new fingerprint with its administrator and confirm it.")
	ErrLoginExpired     = apperr.BadRequest("federation_login_expired", "The sign-in took too long or was already used. Please try again.")
	ErrLoginDenied      = apperr.BadRequest("federation_denied", "The sign-in was cancelled.")
	ErrNotHomeUser      = apperr.Forbidden("federation_not_home_user", "Only this server's own members can sign in on other servers.")
	errInvalidSignature = apperr.Unauthorized("federation_invalid_signature", "The request signature is invalid.")
)

// NormalizeURL turns what an administrator typed into the canonical form
// https://host[:port] (no path, query, fragment or credentials).
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 255 {
		return "", ErrInvalidURL
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", ErrInvalidURL
	}
	if u.Path != "" && u.Path != "/" {
		return "", ErrInvalidURL
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.ContainsAny(host, " %") {
		return "", ErrInvalidURL
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", ErrInvalidURL
		}
		if n == 443 {
			port = ""
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	out := "https://" + host
	if port != "" {
		out += ":" + port
	}
	return out, nil
}

// Fingerprint formats a short, comparable digest of a public key: the first
// 16 bytes of its SHA-256 hash as eight groups of four hex digits.
func Fingerprint(pub []byte) string {
	sum := sha256.Sum256(pub)
	h := strings.ToUpper(hex.EncodeToString(sum[:16]))
	parts := make([]string, 0, 8)
	for i := 0; i < len(h); i += 4 {
		parts = append(parts, h[i:i+4])
	}
	return strings.Join(parts, " ")
}

// EncodeKey and DecodeKey convert public keys for JSON.
func EncodeKey(pub []byte) string { return base64.RawURLEncoding.EncodeToString(pub) }

// DecodeKey parses a base64url Ed25519 public key.
func DecodeKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("federation: invalid public key")
	}
	return ed25519.PublicKey(b), nil
}

// CleanName makes a server name safe to store and show (1-64 characters,
// no control characters).
func CleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if utf8.RuneCountInString(name) > 64 {
		name = string([]rune(name)[:64])
	}
	if name == "" {
		name = "Helium"
	}
	return name
}

// ValidateInfo checks a fetched identity document.
func ValidateInfo(info *Info) (ed25519.PublicKey, error) {
	if info.Protocol != Protocol || !isUUID(info.ServerID) {
		return nil, ErrInvalidResponse
	}
	key, err := DecodeKey(info.PublicKey)
	if err != nil {
		return nil, ErrInvalidResponse
	}
	if _, err := NormalizeURL(info.URL); err != nil {
		return nil, ErrInvalidResponse
	}
	info.Name = CleanName(info.Name)
	info.ServerID = strings.ToLower(info.ServerID)
	return key, nil
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Signatures
// ---------------------------------------------------------------------------

// requestMessage is what the sender of a request signs. The audience (the
// receiving server's id) keeps a request from being replayed to another
// server; the nonce keeps it from being replayed to the same one.
func requestMessage(method, path, sender, audience string, ts int64, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	var b bytes.Buffer
	fmt.Fprintf(&b, "helium-federation-v1 request\n%s\n%s\n%s\n%s\n%d\n%s\n%x", method, path, sender, audience, ts, nonce, sum)
	return b.Bytes()
}

// responseMessage binds a response to the request it answers (by nonce).
func responseMessage(status int, requestNonce string, ts int64, body []byte) []byte {
	return responseMessageDigest(status, requestNonce, ts, sha256.Sum256(body))
}

// responseMessageDigest is responseMessage for a body known by its SHA-256
// hash (file downloads, which are signed before they are streamed).
func responseMessageDigest(status int, requestNonce string, ts int64, sum [32]byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "helium-federation-v1 response\n%d\n%s\n%d\n%x", status, requestNonce, ts, sum)
	return b.Bytes()
}

// SignedRequest are the parsed signature headers of a request.
type SignedRequest struct {
	Sender    string
	Audience  string
	Timestamp int64
	Nonce     string
	Signature []byte
}

// ParseRequest reads the signature headers.
func ParseRequest(h http.Header) (*SignedRequest, error) {
	sr := &SignedRequest{
		Sender: strings.ToLower(h.Get(HeaderServer)), Audience: strings.ToLower(h.Get(HeaderAudience)),
		Nonce: h.Get(HeaderNonce),
	}
	ts, err := strconv.ParseInt(h.Get(HeaderTimestamp), 10, 64)
	if err != nil || !isUUID(sr.Sender) || !isUUID(sr.Audience) || len(sr.Nonce) < 16 || len(sr.Nonce) > 64 {
		return nil, errInvalidSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, errInvalidSignature
	}
	sr.Timestamp, sr.Signature = ts, sig
	return sr, nil
}

// Verify checks the signature of a request with the sender's key.
func (sr *SignedRequest) Verify(key ed25519.PublicKey, method, path string, body []byte, now time.Time) error {
	if d := now.Sub(time.Unix(sr.Timestamp, 0)); d > MaxClockSkew || d < -MaxClockSkew {
		return errInvalidSignature
	}
	if !ed25519.Verify(key, requestMessage(method, path, sr.Sender, sr.Audience, sr.Timestamp, sr.Nonce, body), sr.Signature) {
		return errInvalidSignature
	}
	return nil
}

// SignRequest returns the signature headers of a request from sender to
// audience (both server ids) with a fresh nonce.
func SignRequest(key ed25519.PrivateKey, method, path, sender, audience string, body []byte, nonce string, now time.Time) http.Header {
	ts := now.Unix()
	h := http.Header{}
	h.Set(HeaderServer, sender)
	h.Set(HeaderAudience, audience)
	h.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	h.Set(HeaderNonce, nonce)
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, requestMessage(method, path, sender, audience, ts, nonce, body))))
	return h
}

// SignResponse returns the headers of a signed response.
func SignResponse(key ed25519.PrivateKey, status int, requestNonce string, body []byte, now time.Time) http.Header {
	ts := now.Unix()
	h := http.Header{}
	h.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, responseMessage(status, requestNonce, ts, body))))
	return h
}

// SignResponseDigest returns the headers of a signed response whose body
// has the given SHA-256 hash.
func SignResponseDigest(key ed25519.PrivateKey, status int, requestNonce string, sum [32]byte, now time.Time) http.Header {
	ts := now.Unix()
	h := http.Header{}
	h.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	h.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, responseMessageDigest(status, requestNonce, ts, sum))))
	return h
}

// VerifyResponse checks the signature of a response from a peer.
func VerifyResponse(key ed25519.PublicKey, status int, requestNonce string, h http.Header, body []byte, now time.Time) error {
	return VerifyResponseDigest(key, status, requestNonce, h, sha256.Sum256(body), now)
}

// VerifyResponseDigest checks the signature of a response from a peer
// whose body has the given SHA-256 hash.
func VerifyResponseDigest(key ed25519.PublicKey, status int, requestNonce string, h http.Header, sum [32]byte, now time.Time) error {
	ts, err := strconv.ParseInt(h.Get(HeaderTimestamp), 10, 64)
	if err != nil {
		return ErrBadSignature
	}
	if d := now.Sub(time.Unix(ts, 0)); d > MaxClockSkew || d < -MaxClockSkew {
		return ErrBadSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, responseMessageDigest(status, requestNonce, ts, sum), sig) {
		return ErrBadSignature
	}
	return nil
}
