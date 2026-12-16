// Package audit writes security events to the append-only audit log.
package audit

import (
	"context"
	"log/slog"
	"net/netip"

	"github.com/ArgonHC/Helium/server/internal/store"
)

// Outcomes.
const (
	Success = "success"
	Failure = "failure"
	Denied  = "denied"
)

// Actor describes who triggered an event. It travels in the request context.
type Actor struct {
	UserID    string
	Username  string
	IP        *netip.Addr
	UserAgent string
}

type ctxKey struct{}

// WithActor stores the actor in ctx.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}

// ActorFrom returns the actor stored in ctx.
func ActorFrom(ctx context.Context) Actor {
	a, _ := ctx.Value(ctxKey{}).(Actor)
	return a
}

// Event is a single audit event.
type Event struct {
	Action     string
	Outcome    string
	TargetType string
	TargetID   string
	Metadata   map[string]any
	// Actor overrides the actor from the context (for example for login
	// events, where the user is known before the request is authenticated).
	Actor *Actor
}

// Logger writes events. It never blocks a request on failure but logs the
// error, because a missing audit entry must be visible to operators.
type Logger struct {
	store *store.Store
	log   *slog.Logger
}

// New creates a Logger.
func New(s *store.Store, log *slog.Logger) *Logger {
	return &Logger{store: s, log: log}
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Log writes an event.
func (l *Logger) Log(ctx context.Context, e Event) {
	a := ActorFrom(ctx)
	if e.Actor != nil {
		if e.Actor.UserID != "" {
			a.UserID = e.Actor.UserID
		}
		if e.Actor.Username != "" {
			a.Username = e.Actor.Username
		}
		if e.Actor.IP != nil {
			a.IP = e.Actor.IP
		}
		if e.Actor.UserAgent != "" {
			a.UserAgent = e.Actor.UserAgent
		}
	}
	if e.Outcome == "" {
		e.Outcome = Success
	}
	err := l.store.InsertAudit(context.WithoutCancel(ctx), store.NewAuditEntry{
		ActorID:       ptr(a.UserID),
		ActorUsername: ptr(a.Username),
		ActorIP:       a.IP,
		UserAgent:     ptr(a.UserAgent),
		Action:        e.Action,
		Outcome:       e.Outcome,
		TargetType:    ptr(e.TargetType),
		TargetID:      ptr(e.TargetID),
		Metadata:      e.Metadata,
	})
	if err != nil {
		l.log.Error("audit log write failed", "action", e.Action, "error", err)
	}
}
