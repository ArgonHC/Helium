package store

import (
	"context"
	"crypto/subtle"
	"time"
)

// Webhook is an incoming webhook that posts into one channel.
type Webhook struct {
	ID         string
	ChannelID  string
	Name       string
	CreatedBy  *string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

const webhookColumns = `w.id::text, w.channel_id::text, w.name, w.created_by::text, w.created_at, w.last_used_at`

func (w *Webhook) scanTargets() []any {
	return []any{&w.ID, &w.ChannelID, &w.Name, &w.CreatedBy, &w.CreatedAt, &w.LastUsedAt}
}

// touchInterval limits last_used_at writes for busy webhooks and bots.
const touchInterval = time.Minute

// ListWebhooks returns all webhooks, newest first.
func (s *Store) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.q.Query(ctx, `SELECT `+webhookColumns+` FROM webhooks w ORDER BY w.id DESC`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []Webhook{}
	for rows.Next() {
		var w Webhook
		if err := rows.Scan(w.scanTargets()...); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, w)
	}
	return out, mapErr(rows.Err())
}

// GetWebhook returns one webhook.
func (s *Store) GetWebhook(ctx context.Context, id string) (*Webhook, error) {
	var w Webhook
	if err := s.q.QueryRow(ctx, `SELECT `+webhookColumns+` FROM webhooks w WHERE w.id = $1`, id).Scan(w.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return &w, nil
}

// CreateWebhook adds a webhook; tokenHash is the SHA-256 of its token.
func (s *Store) CreateWebhook(ctx context.Context, channelID, name string, tokenHash []byte, by string) (*Webhook, error) {
	var w Webhook
	err := s.q.QueryRow(ctx, `
		INSERT INTO webhooks AS w (channel_id, name, token_hash, created_by) VALUES ($1, $2, $3, $4)
		RETURNING `+webhookColumns, channelID, name, tokenHash, by).Scan(w.scanTargets()...)
	if err != nil {
		return nil, mapErr(err)
	}
	return &w, nil
}

// UpdateWebhook renames a webhook or moves it to another channel.
func (s *Store) UpdateWebhook(ctx context.Context, id, channelID, name string) (*Webhook, error) {
	var w Webhook
	err := s.q.QueryRow(ctx, `UPDATE webhooks w SET channel_id = $2, name = $3 WHERE w.id = $1 RETURNING `+webhookColumns,
		id, channelID, name).Scan(w.scanTargets()...)
	if err != nil {
		return nil, mapErr(err)
	}
	return &w, nil
}

// SetWebhookToken replaces the token of a webhook.
func (s *Store) SetWebhookToken(ctx context.Context, id string, tokenHash []byte) error {
	return s.execOne(ctx, `UPDATE webhooks SET token_hash = $2 WHERE id = $1`, id, tokenHash)
}

// DeleteWebhook removes a webhook; its messages stay.
func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM webhooks WHERE id = $1`, id)
}

// WebhookByToken returns the webhook if tokenHash matches and records the
// use. A wrong token returns ErrNotFound, like an unknown id.
func (s *Store) WebhookByToken(ctx context.Context, id string, tokenHash []byte) (*Webhook, error) {
	var w Webhook
	var stored []byte
	err := s.q.QueryRow(ctx, `SELECT `+webhookColumns+`, w.token_hash FROM webhooks w WHERE w.id = $1`, id).
		Scan(append(w.scanTargets(), &stored)...)
	if err != nil {
		return nil, mapErr(err)
	}
	if subtle.ConstantTimeCompare(stored, tokenHash) != 1 {
		return nil, ErrNotFound
	}
	if w.LastUsedAt == nil || time.Since(*w.LastUsedAt) > touchInterval {
		_, _ = s.exec(ctx, `UPDATE webhooks SET last_used_at = now() WHERE id = $1`, id)
	}
	return &w, nil
}

// Bot is a bot account with its token state.
type Bot struct {
	UserID        string
	Username      string
	DisplayName   *string
	AccountStatus string
	HasToken      bool
	CreatedBy     *string
	CreatedAt     time.Time
	LastUsedAt    *time.Time
}

// ListBots returns all bot accounts by name.
func (s *Store) ListBots(ctx context.Context) ([]Bot, error) {
	rows, err := s.q.Query(ctx, `
		SELECT u.id::text, u.username::text, u.display_name, u.account_status, b.user_id IS NOT NULL,
			u.created_by::text, u.created_at, b.last_used_at
		FROM users u LEFT JOIN bot_tokens b ON b.user_id = u.id
		WHERE u.is_bot ORDER BY u.username`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []Bot{}
	for rows.Next() {
		var b Bot
		if err := rows.Scan(&b.UserID, &b.Username, &b.DisplayName, &b.AccountStatus, &b.HasToken, &b.CreatedBy, &b.CreatedAt, &b.LastUsedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, b)
	}
	return out, mapErr(rows.Err())
}

// SetBotToken creates or replaces the token of a bot account.
func (s *Store) SetBotToken(ctx context.Context, userID string, tokenHash []byte, by *string) error {
	return s.execOne(ctx, `
		INSERT INTO bot_tokens (user_id, token_hash, created_by) SELECT id, $2, $3 FROM users WHERE id = $1 AND is_bot
		ON CONFLICT (user_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, created_by = EXCLUDED.created_by,
			created_at = now(), last_used_at = NULL`, userID, tokenHash, by)
}

// DeleteBotToken revokes the token of a bot account.
func (s *Store) DeleteBotToken(ctx context.Context, userID string) error {
	return s.execOne(ctx, `DELETE FROM bot_tokens WHERE user_id = $1`, userID)
}

// BotByToken returns the id of the active bot account with this token and
// records the use.
func (s *Store) BotByToken(ctx context.Context, tokenHash []byte) (string, error) {
	var id string
	var used *time.Time
	err := s.q.QueryRow(ctx, `
		SELECT b.user_id::text, b.last_used_at FROM bot_tokens b JOIN users u ON u.id = b.user_id
		WHERE b.token_hash = $1 AND u.is_bot AND u.account_status = 'active'`, tokenHash).Scan(&id, &used)
	if err != nil {
		return "", mapErr(err)
	}
	if used == nil || time.Since(*used) > touchInterval {
		_, _ = s.exec(ctx, `UPDATE bot_tokens SET last_used_at = now() WHERE user_id = $1`, id)
	}
	return id, nil
}
