package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// ServerIconSetting is the internal setting that holds the file id of the
// server icon (migration 000018).
const ServerIconSetting = "server.icon_file_id"

// ErrBannerLimit means the dashboard already has the maximum number of
// banners.
var ErrBannerLimit = errors.New("store: banner limit reached")

// ServerIconFileID returns the file id of the server icon ("" = none).
func (s *Store) ServerIconFileID(ctx context.Context) (string, error) {
	raw, err := s.GetSetting(ctx, ServerIconSetting)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var id *string
	if err := json.Unmarshal(raw, &id); err != nil || id == nil {
		return "", nil
	}
	return *id, nil
}

// SetServerIcon replaces the server icon (nil removes it) and marks the
// previous icon file deleted. It returns the previous file id ("" = none).
func (s *Store) SetServerIcon(ctx context.Context, fileID *string, by *string) (string, error) {
	var prev string
	err := s.InTx(ctx, func(tx *Store) error {
		if _, err := tx.exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('helium.server_icon'))`); err != nil {
			return err
		}
		var err error
		if prev, err = tx.ServerIconFileID(ctx); err != nil {
			return err
		}
		value, err := json.Marshal(fileID)
		if err != nil {
			return err
		}
		if err := tx.SetSetting(ctx, ServerIconSetting, value, by); err != nil {
			return err
		}
		if prev != "" && (fileID == nil || *fileID != prev) {
			if err := tx.MarkFileDeleted(ctx, prev); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		return nil
	})
	return prev, err
}

// Banner is an image shown on the dashboard.
type Banner struct {
	ID        string
	FileID    string
	Title     *string
	Body      *string
	LinkURL   *string
	Position  int
	CreatedBy *string
	CreatedAt time.Time
	UpdatedAt time.Time
	// Of the image file.
	Width  *int
	Height *int
}

const bannerColumns = `b.id::text, b.file_id::text, b.title, b.body, b.link_url, b.position, b.created_by::text,
	b.created_at, b.updated_at, f.width, f.height`

const bannerFrom = ` FROM dashboard_banners b JOIN files f ON f.id = b.file_id`

func (b *Banner) scanTargets() []any {
	return []any{&b.ID, &b.FileID, &b.Title, &b.Body, &b.LinkURL, &b.Position, &b.CreatedBy,
		&b.CreatedAt, &b.UpdatedAt, &b.Width, &b.Height}
}

// BannerText is the editable text of a banner (nil = none).
type BannerText struct {
	Title   *string
	Body    *string
	LinkURL *string
}

// ListBanners returns all banners in display order.
func (s *Store) ListBanners(ctx context.Context) ([]Banner, error) {
	rows, err := s.q.Query(ctx, `SELECT `+bannerColumns+bannerFrom+` ORDER BY b.position, b.id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Banner
	for rows.Next() {
		var b Banner
		if err := rows.Scan(b.scanTargets()...); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, b)
	}
	return out, mapErr(rows.Err())
}

// GetBanner returns one banner.
func (s *Store) GetBanner(ctx context.Context, id string) (*Banner, error) {
	var b Banner
	if err := s.q.QueryRow(ctx, `SELECT `+bannerColumns+bannerFrom+` WHERE b.id = $1`, id).Scan(b.scanTargets()...); err != nil {
		return nil, mapErr(err)
	}
	return &b, nil
}

// CreateBanner adds a banner at the end unless the dashboard already has
// max banners.
func (s *Store) CreateBanner(ctx context.Context, fileID string, text BannerText, by string, max int) (*Banner, error) {
	var id string
	err := s.InTx(ctx, func(tx *Store) error {
		// Serialises concurrent creations so the limit holds.
		if _, err := tx.exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('helium.dashboard_banners'))`); err != nil {
			return err
		}
		err := tx.q.QueryRow(ctx, `
			INSERT INTO dashboard_banners (file_id, title, body, link_url, position, created_by)
			SELECT $1, $2, $3, $4, COALESCE((SELECT max(position) + 1 FROM dashboard_banners), 0), $5
			WHERE (SELECT count(*) FROM dashboard_banners) < $6
			RETURNING id::text`, fileID, text.Title, text.Body, text.LinkURL, by, max).Scan(&id)
		if errors.Is(mapErr(err), ErrNotFound) {
			return ErrBannerLimit
		}
		return mapErr(err)
	})
	if err != nil {
		return nil, err
	}
	return s.GetBanner(ctx, id)
}

// UpdateBanner replaces the text of a banner.
func (s *Store) UpdateBanner(ctx context.Context, id string, text BannerText) (*Banner, error) {
	if err := s.execOne(ctx, `UPDATE dashboard_banners SET title = $2, body = $3, link_url = $4, updated_at = now() WHERE id = $1`,
		id, text.Title, text.Body, text.LinkURL); err != nil {
		return nil, err
	}
	return s.GetBanner(ctx, id)
}

// ReplaceBannerImage swaps the image of a banner and marks the old image
// file deleted.
func (s *Store) ReplaceBannerImage(ctx context.Context, id, fileID string) (*Banner, error) {
	err := s.InTx(ctx, func(tx *Store) error {
		var old string
		if err := tx.q.QueryRow(ctx, `SELECT file_id::text FROM dashboard_banners WHERE id = $1 FOR UPDATE`, id).Scan(&old); err != nil {
			return mapErr(err)
		}
		if err := tx.execOne(ctx, `UPDATE dashboard_banners SET file_id = $2, updated_at = now() WHERE id = $1`, id, fileID); err != nil {
			return err
		}
		return tx.MarkFileDeleted(ctx, old)
	})
	if err != nil {
		return nil, err
	}
	return s.GetBanner(ctx, id)
}

// SetBannerOrder stores the display order. ids must name every banner
// exactly once (ErrNotFound otherwise).
func (s *Store) SetBannerOrder(ctx context.Context, ids []string) error {
	return s.InTx(ctx, func(tx *Store) error {
		var n int
		if err := tx.q.QueryRow(ctx, `SELECT count(*) FROM dashboard_banners`).Scan(&n); err != nil {
			return mapErr(err)
		}
		if n != len(ids) {
			return ErrNotFound
		}
		for i, id := range ids {
			if err := tx.execOne(ctx, `UPDATE dashboard_banners SET position = $2 WHERE id = $1`, id, i); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteBanner removes a banner and marks its image deleted.
func (s *Store) DeleteBanner(ctx context.Context, id string) error {
	return s.InTx(ctx, func(tx *Store) error {
		var fileID string
		if err := tx.q.QueryRow(ctx, `DELETE FROM dashboard_banners WHERE id = $1 RETURNING file_id::text`, id).Scan(&fileID); err != nil {
			return mapErr(err)
		}
		return tx.MarkFileDeleted(ctx, fileID)
	})
}
