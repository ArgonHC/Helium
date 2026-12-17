package store

import (
	"context"
	"time"
)

// TimedOut reports whether the user is timed out right now.
func (u *User) TimedOut() bool {
	return u.TimeoutUntil != nil && time.Now().Before(*u.TimeoutUntil)
}

// SetTimeout times a user out until the given time (nil lifts the timeout).
func (s *Store) SetTimeout(ctx context.Context, userID string, until *time.Time) error {
	return s.execOne(ctx, `UPDATE users SET timeout_until = $2 WHERE id = $1`, userID, until)
}

// ExpireTimeouts clears timeouts that have passed and returns the users.
func (s *Store) ExpireTimeouts(ctx context.Context) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		UPDATE users SET timeout_until = NULL
		WHERE timeout_until IS NOT NULL AND timeout_until <= now()
		RETURNING id::text`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, mapErr(err)
		}
		ids = append(ids, id)
	}
	return ids, mapErr(rows.Err())
}
