package db

import (
	"context"
	"encoding/json"
	"time"
)

// FeedbackAttachment is a small inline upload (image or log) kept as a base64
// data URL. Stored in the feedback row's JSONB column, reviewed in the admin
// Feedback tab. Kept small by a per-file cap enforced in the API handler.
type FeedbackAttachment struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"data"` // data URL (data:<type>;base64,…)
}

type Feedback struct {
	ID          int64                `json:"id"`
	UserID      *string              `json:"user_id,omitempty"`
	Email       string               `json:"email"`
	Name        string               `json:"name"`
	Message     string               `json:"message"`
	PageURL     string               `json:"page_url"`
	UserAgent   string               `json:"user_agent"`
	Attachments []FeedbackAttachment `json:"attachments"`
	Status      string               `json:"status"`
	CreatedAt   time.Time            `json:"created_at"`
}

// CreateFeedback stores a problem report and returns its id.
func (db *DB) CreateFeedback(ctx context.Context, userID *string, email, name, message, pageURL, userAgent string, attachments []FeedbackAttachment) (int64, error) {
	if attachments == nil {
		attachments = []FeedbackAttachment{}
	}
	att, err := json.Marshal(attachments)
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.Pool.QueryRow(ctx,
		`INSERT INTO feedback (user_id, email, name, message, page_url, user_agent, attachments)
		 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		userID, email, name, message, pageURL, userAgent, string(att)).Scan(&id)
	return id, err
}

// NotifyAdminsFeedback drops a bell notification into every admin's inbox in one
// set-based insert (no per-admin round-trips).
func (db *DB) NotifyAdminsFeedback(ctx context.Context, title, body string) error {
	_, err := db.Pool.Exec(ctx,
		`INSERT INTO notifications (user_id, type, title, body, link)
		 SELECT id, 'warning', $1, $2, '/admin?tab=feedback' FROM users WHERE is_admin = true`,
		title, body)
	return err
}

// ListFeedback returns reports, newest first. status "" or "all" = every status.
func (db *DB) ListFeedback(ctx context.Context, status string, limit int) ([]Feedback, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT id, user_id, COALESCE(email,''), COALESCE(name,''), COALESCE(message,''),
	             COALESCE(page_url,''), COALESCE(user_agent,''), COALESCE(attachments,'[]'::jsonb),
	             COALESCE(status,'open'), created_at
	      FROM feedback`
	args := []any{}
	if status != "" && status != "all" {
		q += ` WHERE status = $1`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT ` + itoa(limit)

	rows, err := db.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Feedback{}
	for rows.Next() {
		var f Feedback
		var attRaw []byte
		if err := rows.Scan(&f.ID, &f.UserID, &f.Email, &f.Name, &f.Message, &f.PageURL, &f.UserAgent, &attRaw, &f.Status, &f.CreatedAt); err != nil {
			return nil, err // never silently skip — one bad row would hide the rest
		}
		if len(attRaw) > 0 {
			_ = json.Unmarshal(attRaw, &f.Attachments)
		}
		if f.Attachments == nil {
			f.Attachments = []FeedbackAttachment{}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetFeedbackStatus marks a report open/resolved.
func (db *DB) SetFeedbackStatus(ctx context.Context, id int64, status string) error {
	_, err := db.Pool.Exec(ctx, `UPDATE feedback SET status = $2 WHERE id = $1`, id, status)
	return err
}

func (db *DB) CountOpenFeedback(ctx context.Context) (int, error) {
	var n int
	err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM feedback WHERE status = 'open'`).Scan(&n)
	return n, err
}
