package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/keys"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

type ctxKey int

const (
	ctxRequestID ctxKey = iota
	ctxClientIP
	ctxPrincipal
	ctxUser
	ctxRoles
)

func requestIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxRequestID).(string)
	return v
}

func clientIPFrom(ctx context.Context) *netip.Addr {
	v, _ := ctx.Value(ctxClientIP).(netip.Addr)
	if !v.IsValid() {
		return nil
	}
	return &v
}

func clientFrom(r *http.Request) auth.Client {
	return auth.Client{IP: clientIPFrom(r.Context()), UserAgent: r.UserAgent()}
}

func principalFrom(ctx context.Context) *auth.Principal {
	p, _ := ctx.Value(ctxPrincipal).(*auth.Principal)
	return p
}

func userFrom(ctx context.Context) *store.User {
	u, _ := ctx.Value(ctxUser).(*store.User)
	return u
}

func rolesFrom(ctx context.Context) []rbac.Role {
	r, _ := ctx.Value(ctxRoles).([]rbac.Role)
	return r
}

func (a *API) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := keys.RandomToken(9)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxRequestID, id)))
	})
}

// realIP determines the client address. X-Forwarded-For is only honoured
// when the direct peer is a trusted proxy (Caddy), and the right-most
// untrusted address is used.
func (a *API) realIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := peerAddr(r.RemoteAddr)
		if ip.IsValid() && a.trusted(ip) {
			if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
				parts := strings.Split(strings.Join(xff, ","), ",")
				for i := len(parts) - 1; i >= 0; i-- {
					cand, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
					if err != nil {
						break
					}
					ip = cand.Unmap()
					if !a.trusted(ip) {
						break
					}
				}
			}
		}
		ctx := r.Context()
		if ip.IsValid() {
			ctx = context.WithValue(ctx, ctxClientIP, ip)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func peerAddr(remote string) netip.Addr {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return ip.Unmap()
}

func (a *API) trusted(ip netip.Addr) bool {
	for _, p := range a.Config.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (a *API) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				a.Log.Error("panic", "value", fmt.Sprint(v), "path", r.URL.Path, "stack", string(debug.Stack()))
				writeError(w, r, a.Log, fmt.Errorf("panic: %v", v))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// baseHeaders adds headers to every API response. Caddy sets the security
// headers for all responses; these are defence in depth for direct access.
func (a *API) baseHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (a *API) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path != "/ws" {
			a.httpStats.Observe(rec.status, time.Since(start))
		}
		if r.URL.Path == "/api/health" && rec.status == http.StatusOK {
			return
		}
		a.Log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(), "request_id", requestIDFrom(r.Context()))
	})
}

func (a *API) anonymousRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := "anon:"
		if ip := clientIPFrom(r.Context()); ip != nil {
			key += ip.String()
		}
		ok, retry, err := a.Limiter.Allow(r.Context(), key, ratelimit.APIAnonymousIP)
		if err == nil && !ok {
			a.fail(w, r, apperr.RateLimited(retry))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// cookieCSRF protects endpoints authenticated by the refresh cookie: the
// custom header cannot be set by cross-site forms and forces a CORS
// preflight for cross-origin scripts; the Origin, if sent, must match.
func (a *API) cookieCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Helium-Request") != "1" {
			a.fail(w, r, apperr.Forbidden("csrf", "Missing X-Helium-Request header."))
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !strings.EqualFold(origin, a.Config.PublicURL) {
			a.fail(w, r, apperr.Forbidden("csrf", "Cross-origin request rejected."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate validates the bearer token and loads the user and roles.
func (a *API) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		ctx := r.Context()
		var p *auth.Principal
		var err error
		if token, ok := strings.CutPrefix(h, "Bearer "); ok && token != "" {
			p, err = a.Auth.Authenticate(ctx, token)
		} else if token, ok := strings.CutPrefix(h, "Bot "); ok && token != "" {
			p, err = a.authenticateBot(r, token)
		} else {
			err = apperr.ErrUnauthenticated
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
		allowed, retry, err := a.Limiter.Allow(ctx, "user:"+p.UserID, ratelimit.APIUser)
		if err == nil && !allowed {
			a.fail(w, r, apperr.RateLimited(retry))
			return
		}
		u, err := a.Store.GetUser(ctx, p.UserID)
		if err != nil {
			a.fail(w, r, apperr.ErrSessionInvalid)
			return
		}
		roles, err := a.Auth.Roles(ctx, u.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		ctx = context.WithValue(ctx, ctxPrincipal, p)
		ctx = context.WithValue(ctx, ctxUser, u)
		ctx = context.WithValue(ctx, ctxRoles, roles)
		ctx = audit.WithActor(ctx, audit.Actor{UserID: u.ID, Username: u.Username, IP: clientIPFrom(ctx), UserAgent: r.UserAgent()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mfaEnrollmentGate restricts sessions that must enrol a second factor to
// the enrolment endpoints.
func (a *API) mfaEnrollmentGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r.Context())
		if p != nil && p.MFAEnrollment {
			path := strings.TrimSuffix(r.URL.Path, "/")
			allowed := path == "/api/users/me" && r.Method == http.MethodGet ||
				strings.HasPrefix(path, "/api/users/me/mfa") ||
				strings.HasPrefix(path, "/api/users/me/passkeys")
			if !allowed {
				a.fail(w, r, apperr.ErrMFAEnrollment)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) permissions(r *http.Request) rbac.Permissions {
	u := userFrom(r.Context())
	if u == nil {
		return 0
	}
	return rbac.Base(rbac.Subject{Roles: rolesFrom(r.Context()), IsGuest: u.IsGuest})
}

// require allows the request only if the user has all given permissions.
func (a *API) require(perm rbac.Permissions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !a.permissions(r).Has(perm) {
				a.fail(w, r, apperr.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireAny allows the request if the user has at least one permission.
func (a *API) requireAny(perms ...rbac.Permissions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			have := a.permissions(r)
			for _, p := range perms {
				if have.Has(p) {
					next.ServeHTTP(w, r)
					return
				}
			}
			a.fail(w, r, apperr.ErrForbidden)
		})
	}
}

// ClientIP returns the client address determined by the realIP middleware.
func (a *API) ClientIP(r *http.Request) string {
	if ip := clientIPFrom(r.Context()); ip != nil {
		return ip.String()
	}
	return peerAddr(r.RemoteAddr).String()
}
