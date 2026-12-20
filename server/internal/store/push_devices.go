package store

import "context"

// Push device platforms.
const (
	PlatformAndroid = "android"
	PlatformIOS     = "ios"
)

// PushDevice is a mobile app registration for native push (FCM or APNs).
type PushDevice struct {
	ID        string
	UserID    string
	SessionID *string
	Platform  string
	Token     string
	Sandbox   bool
}

// UpsertPushDevice stores or refreshes a device token. A token moves to the
// latest user and session that registered it.
func (s *Store) UpsertPushDevice(ctx context.Context, d PushDevice) error {
	_, err := s.exec(ctx, `
		INSERT INTO push_devices (user_id, session_id, platform, token, sandbox) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, session_id = EXCLUDED.session_id,
			platform = EXCLUDED.platform, sandbox = EXCLUDED.sandbox, failure_count = 0`,
		d.UserID, d.SessionID, d.Platform, d.Token, d.Sandbox)
	return err
}

// DeletePushDevice removes a device token of a user.
func (s *Store) DeletePushDevice(ctx context.Context, userID, token string) error {
	_, err := s.exec(ctx, `DELETE FROM push_devices WHERE user_id = $1 AND token = $2`, userID, token)
	return err
}

// PushDevices returns the device tokens of a user.
func (s *Store) PushDevices(ctx context.Context, userID string) ([]PushDevice, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id::text, user_id::text, session_id::text, platform, token, sandbox
		FROM push_devices WHERE user_id = $1`, userID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []PushDevice
	for rows.Next() {
		var d PushDevice
		if err := rows.Scan(&d.ID, &d.UserID, &d.SessionID, &d.Platform, &d.Token, &d.Sandbox); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// RecordPushDeviceResult updates the delivery state like RecordPushResult:
// tokens the push service rejected, or that failed too often, are deleted.
func (s *Store) RecordPushDeviceResult(ctx context.Context, id string, ok, gone bool) error {
	switch {
	case gone:
		_, err := s.exec(ctx, `DELETE FROM push_devices WHERE id = $1`, id)
		return err
	case ok:
		_, err := s.exec(ctx, `UPDATE push_devices SET last_success_at = now(), failure_count = 0 WHERE id = $1`, id)
		return err
	default:
		_, err := s.exec(ctx, `
			WITH u AS (UPDATE push_devices SET failure_count = failure_count + 1 WHERE id = $1 RETURNING id, failure_count)
			DELETE FROM push_devices p USING u WHERE p.id = u.id AND u.failure_count >= 10`, id)
		return err
	}
}

// CountPushDevices returns the number of registered devices per platform.
func (s *Store) CountPushDevices(ctx context.Context) (map[string]int, error) {
	rows, err := s.q.Query(ctx, `SELECT platform, count(*) FROM push_devices GROUP BY platform`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[string]int{PlatformAndroid: 0, PlatformIOS: 0}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, mapErr(err)
		}
		out[p] = n
	}
	return out, mapErr(rows.Err())
}
