package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/config"
)

func testAPI(proxies ...string) *API {
	cfg := &config.Config{PublicURL: "https://chat.example.org"}
	for _, p := range proxies {
		cfg.TrustedProxies = append(cfg.TrustedProxies, netip.MustParsePrefix(p))
	}
	return &API{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestRealIP(t *testing.T) {
	cases := []struct {
		name    string
		proxies []string
		remote  string
		xff     string
		want    string
	}{
		{"no proxy trusted", nil, "203.0.113.9:1234", "198.51.100.1", "203.0.113.9"},
		{"trusted proxy", []string{"172.16.0.0/12"}, "172.20.0.5:443", "198.51.100.1", "198.51.100.1"},
		{"spoofed left-most entry ignored", []string{"172.16.0.0/12"}, "172.20.0.5:443", "1.2.3.4, 198.51.100.1", "198.51.100.1"},
		{"untrusted peer cannot spoof", []string{"172.16.0.0/12"}, "203.0.113.9:1234", "198.51.100.1", "203.0.113.9"},
		{"chained trusted proxies", []string{"172.16.0.0/12"}, "172.20.0.5:443", "198.51.100.1, 172.20.0.9", "198.51.100.1"},
		{"ipv4-mapped peer", nil, "[::ffff:203.0.113.9]:1234", "", "203.0.113.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := testAPI(tc.proxies...)
			var got string
			h := a.realIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if ip := clientIPFrom(r.Context()); ip != nil {
					got = ip.String()
				}
			}))
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCookieCSRF(t *testing.T) {
	a := testAPI()
	h := a.requestID(a.cookieCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	cases := []struct {
		name   string
		header bool
		origin string
		want   int
	}{
		{"missing header", false, "", http.StatusForbidden},
		{"header, no origin", true, "", http.StatusNoContent},
		{"same origin", true, "https://chat.example.org", http.StatusNoContent},
		{"cross origin", true, "https://evil.example", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/auth/refresh", nil)
			if tc.header {
				req.Header.Set("X-Helium-Request", "1")
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestIsUUID(t *testing.T) {
	if !isUUID("0192f0c4-6f1e-7a3b-8c2d-1234567890ab") {
		t.Fatal("valid uuid rejected")
	}
	for _, s := range []string{"", "../../etc/passwd", "0192f0c4-6f1e-7a3b-8c2d-1234567890az", "0192f0c46f1e7a3b8c2d1234567890ab"} {
		if isUUID(s) {
			t.Fatalf("%q accepted", s)
		}
	}
}

func TestBotAllowed(t *testing.T) {
	const id = "01a283fd-eb75-78e1-94f3-4570a365593b"
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/api/users/me", true},
		{"PATCH", "/api/users/me", false},
		{"GET", "/api/users/me/sessions", false},
		{"POST", "/api/channels/" + id + "/messages", true},
		{"DELETE", "/api/channels/" + id, false},
		{"PUT", "/api/messages/" + id + "/reactions/👍", true},
		{"PUT", "/api/messages/" + id + "/pin", false},
		{"GET", "/api/admin/users", false},
		{"GET", "/ws", false},
	} {
		if got := botAllowed(c.method, c.path); got != c.want {
			t.Errorf("%s %s = %v, want %v", c.method, c.path, got, c.want)
		}
	}
}
