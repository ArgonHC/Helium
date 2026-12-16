package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// AuditEntry is a row of the audit log.
type AuditEntry struct {
	ID            int64           `json:"id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	ActorID       *string         `json:"actor_id"`
	ActorUsername *string         `json:"actor_username"`
	ActorIP       *netip.Addr     `json:"actor_ip"`
	UserAgent     *string         `json:"user_agent"`
	Action        string          `json:"action"`
	Outcome       string          `json:"outcome"`
	TargetType    *string         `json:"target_type"`
	TargetID      *string         `json:"target_id"`
	Metadata      json.RawMessage `json:"metadata"`
}

// NewAuditEntry holds the data of a new audit event. The database assigns
// the id, timestamp and hash chain.
type NewAuditEntry struct {
	ActorID       *string
	ActorUsername *string
	ActorIP       *netip.Addr
	UserAgent     *string
	Action        string
	Outcome       string
	TargetType    *string
	TargetID      *string
	Metadata      map[string]any
}

// InsertAudit appends an entry to the audit log.
func (s *Store) InsertAudit(ctx context.Context, e NewAuditEntry) error {
	if e.Outcome == "" {
		e.Outcome = "success"
	}
	meta := []byte("{}")
	if len(e.Metadata) > 0 {
		b, err := json.Marshal(e.Metadata)
		if err != nil {
			return fmt.Errorf("store: audit metadata: %w", err)
		}
		meta = b
	}
	if e.UserAgent != nil {
		ua := truncate(*e.UserAgent, 512)
		e.UserAgent = &ua
	}
	_, err := s.exec(ctx, `
		INSERT INTO audit_log (actor_id, actor_username, actor_ip, user_agent, action, outcome, target_type, target_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.ActorID, e.ActorUsername, e.ActorIP, e.UserAgent, e.Action, e.Outcome, e.TargetType, e.TargetID, meta)
	return err
}

// AuditFilter filters QueryAudit. All fields are optional.
type AuditFilter struct {
	Action   string // exact action or prefix ending with "." (e.g. "auth.")
	ActorID  string
	TargetID string
	Outcome  string
	IP       string // address or CIDR
	Text     string // searched in actor name, target and metadata
	From     *time.Time
	To       *time.Time
	BeforeID int64 // keyset pagination: entries with id < BeforeID
	Limit    int
}

// QueryAudit returns matching entries, newest first.
func (s *Store) QueryAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			add("action LIKE ? || '%'", escapeLike(f.Action))
		} else {
			add("action = ?", f.Action)
		}
	}
	if f.ActorID != "" {
		add("actor_id::text = ?", f.ActorID)
	}
	if f.TargetID != "" {
		add("target_id = ?", f.TargetID)
	}
	if f.Outcome != "" {
		add("outcome = ?", f.Outcome)
	}
	if f.IP != "" {
		if p, err := netip.ParsePrefix(f.IP); err == nil {
			add("actor_ip <<= ?::inet", p.String())
		} else if a, err := netip.ParseAddr(f.IP); err == nil {
			add("actor_ip = ?::inet", a.String())
		} else {
			return nil, fmt.Errorf("%w: invalid ip filter", ErrConstraint)
		}
	}
	if f.Text != "" {
		args = append(args, escapeLike(f.Text))
		n := len(args)
		conds = append(conds, fmt.Sprintf("(actor_username ILIKE '%%' || $%d || '%%' OR target_id ILIKE '%%' || $%d || '%%' OR metadata::text ILIKE '%%' || $%d || '%%')", n, n, n))
	}
	if f.From != nil {
		add("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		add("occurred_at < ?", *f.To)
	}
	if f.BeforeID > 0 {
		add("id < ?", f.BeforeID)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, f.Limit)
	rows, err := s.q.Query(ctx, fmt.Sprintf(`
		SELECT id, occurred_at, actor_id::text, actor_username, actor_ip, user_agent, action, outcome,
			target_type, target_id, metadata
		FROM audit_log %s ORDER BY id DESC LIMIT $%d`, where, len(args)), args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var meta []byte
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.ActorID, &e.ActorUsername, &e.ActorIP, &e.UserAgent,
			&e.Action, &e.Outcome, &e.TargetType, &e.TargetID, &meta); err != nil {
			return nil, mapErr(err)
		}
		e.Metadata = meta
		out = append(out, e)
	}
	return out, mapErr(rows.Err())
}

// VerifyAudit checks the hash chain. It returns the id of the first broken
// entry, or nil if the chain is intact, plus the number of entries.
func (s *Store) VerifyAudit(ctx context.Context) (*int64, int64, error) {
	var broken *int64
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT helium_audit_verify(), (SELECT count(*) FROM audit_log)`).Scan(&broken, &total); err != nil {
		return nil, 0, mapErr(err)
	}
	return broken, total, nil
}
