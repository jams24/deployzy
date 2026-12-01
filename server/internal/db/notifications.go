package db

import (
	"context"
	"time"
)

type Notification struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Link      string    `json:"link"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateNotification inserts an in-app notification for a user. Best-effort:
// callers generally fire-and-forget, so a failure here never blocks the event
// that triggered it. type is one of info|success|warning|error.
func (db *DB) CreateNotification(ctx context.Context, userID, typ, title, body, link string) error {
	if typ == "" {
		typ = "info"
	}
	_, err := db.Pool.Exec(ctx,
		`INSERT INTO notifications (user_id, type, title, body, link) VALUES ($1, $2, $3, $4, $5)`,
		userID, typ, title, body, link)
	return err
}

// BroadcastNotification drops the same in-app notification into many users'
// inboxes in a single set-based INSERT…SELECT (no per-user round-trips).
// audience filters by plan: "" or "all" = everyone, else users on that plan.
// Returns how many inboxes received it. type is one of info|success|warning|error.
func (db *DB) BroadcastNotification(ctx context.Context, typ, title, body, link, audience string) (int64, error) {
	if typ == "" {
		typ = "info"
	}
	q := `INSERT INTO notifications (user_id, type, title, body, link) SELECT id, $1, $2, $3, $4 FROM users`
	args := []any{typ, title, body, link}
	if audience != "" && audience != "all" {
		q += ` WHERE plan = $5`
		args = append(args, audience)
	}
	tag, err := db.Pool.Exec(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ListNotifications returns a user's most recent notifications (newest first).
func (db *DB) ListNotifications(ctx context.Context, userID string, limit int) ([]Notification, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := db.Pool.Query(ctx,
		`SELECT id, type, title, body, link, read, created_at
		   FROM notifications WHERE user_id = $1
		  ORDER BY created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notification{}
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Type, &n.Title, &n.Body, &n.Link, &n.Read, &n.CreatedAt); err != nil {
			// Never silently skip — one bad row must not hide the rest.
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// CountUnreadNotifications returns how many unread notifications a user has.
func (db *DB) CountUnreadNotifications(ctx context.Context, userID string) (int, error) {
	var n int
	err := db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM notifications WHERE user_id = $1 AND read = false`, userID).Scan(&n)
	return n, err
}

// MarkNotificationRead marks one notification read (scoped to the owner).
func (db *DB) MarkNotificationRead(ctx context.Context, userID string, id int64) error {
	_, err := db.Pool.Exec(ctx,
		`UPDATE notifications SET read = true WHERE id = $1 AND user_id = $2`, id, userID)
	return err
}

// MarkAllNotificationsRead marks every unread notification for a user read.
func (db *DB) MarkAllNotificationsRead(ctx context.Context, userID string) error {
	_, err := db.Pool.Exec(ctx,
		`UPDATE notifications SET read = true WHERE user_id = $1 AND read = false`, userID)
	return err
}
