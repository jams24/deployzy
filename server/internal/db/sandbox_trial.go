package db

import (
	"context"
	"time"
)

// MarkSandboxTrial flags a sandbox as a free-trial one and sets its stop time.
func (d *DB) MarkSandboxTrial(ctx context.Context, id string, expires time.Time) error {
	_, err := d.Pool.Exec(ctx, `UPDATE sandboxes SET trial = true, persist = false, expires_at = $2 WHERE id = $1`, id, expires)
	return err
}

// SetSandboxExpiry moves a sandbox's hard stop time (the reaper enforces it).
func (d *DB) SetSandboxExpiry(ctx context.Context, id string, expires time.Time) error {
	_, err := d.Pool.Exec(ctx, `UPDATE sandboxes SET expires_at = $2 WHERE id = $1`, id, expires)
	return err
}

// StartTrialSession opens a metered run (closed by UpdateSandboxStatus).
func (d *DB) StartTrialSession(ctx context.Context, userID, sandboxID string, endsAt time.Time) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE sandbox_trial_sessions SET ended_at = now() WHERE sandbox_id = $1 AND ended_at IS NULL;`, sandboxID)
	if err != nil {
		return err
	}
	_, err = d.Pool.Exec(ctx,
		`INSERT INTO sandbox_trial_sessions (user_id, sandbox_id, ends_at) VALUES ($1, $2, $3)`, userID, sandboxID, endsAt)
	return err
}

// TrialSecondsUsedToday sums today's (UTC) trial run time: each session counts
// until it ended, or until its hard stop / now if still open.
func (d *DB) TrialSecondsUsedToday(ctx context.Context, userID string) (int, error) {
	var secs float64
	err := d.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(0, EXTRACT(EPOCH FROM
		         LEAST(COALESCE(ended_at, now()), ends_at, now()) - GREATEST(started_at, date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')))), 0)
		  FROM sandbox_trial_sessions
		 WHERE user_id = $1 AND COALESCE(ended_at, ends_at) >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`, userID).Scan(&secs)
	return int(secs), err
}

// CountLiveTrialSandboxes counts the user's trial sandboxes that still exist.
func (d *DB) CountLiveTrialSandboxes(ctx context.Context, userID string) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM sandboxes WHERE user_id = $1 AND trial AND status <> 'deleting'`, userID).Scan(&n)
	return n, err
}
