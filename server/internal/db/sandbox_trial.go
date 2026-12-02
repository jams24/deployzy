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

// SandboxTrialStats is the admin view of free-trial usage.
type SandboxTrialStats struct {
	UsersToday      int     `json:"users_today"`
	MinutesToday    float64 `json:"minutes_today"`
	CappedToday     int     `json:"capped_today"` // users who used their full allowance
	Running         int     `json:"running"`
	Users7d         int     `json:"users_7d"`
	Minutes7d       float64 `json:"minutes_7d"`
	UpgradedTrialed int     `json:"upgraded"` // trial users now on a plan with sandboxes
}

// SandboxTrialStatsFor aggregates trial sessions; capSeconds is today's allowance.
func (d *DB) SandboxTrialStatsFor(ctx context.Context, capSeconds int) (*SandboxTrialStats, error) {
	var st SandboxTrialStats
	err := d.Pool.QueryRow(ctx, `
		WITH s AS (
			SELECT user_id, started_at,
			       GREATEST(0, EXTRACT(EPOCH FROM LEAST(COALESCE(ended_at, now()), ends_at, now()) - started_at)) AS secs
			  FROM sandbox_trial_sessions
			 WHERE started_at >= now() - interval '7 days'
		), today AS (
			SELECT user_id, SUM(secs) AS secs FROM s
			 WHERE started_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'
			 GROUP BY user_id
		)
		SELECT (SELECT COUNT(*) FROM today),
		       COALESCE((SELECT SUM(secs) FROM today), 0) / 60.0,
		       (SELECT COUNT(*) FROM today WHERE secs >= $1 - 60),
		       (SELECT COUNT(*) FROM sandboxes WHERE trial AND status = 'running'),
		       (SELECT COUNT(DISTINCT user_id) FROM s),
		       COALESCE((SELECT SUM(secs) FROM s), 0) / 60.0,
		       (SELECT COUNT(DISTINCT t.user_id) FROM sandbox_trial_sessions t
		          JOIN users u ON u.id = t.user_id
		          JOIN plan_limits pl ON pl.plan = COALESCE(u.plan, 'free')
		         WHERE COALESCE(pl.allow_sandboxes, false))`, capSeconds).
		Scan(&st.UsersToday, &st.MinutesToday, &st.CappedToday, &st.Running, &st.Users7d, &st.Minutes7d, &st.UpgradedTrialed)
	return &st, err
}

// ListRunningTrialSandboxes returns running free-trial sandboxes.
func (d *DB) ListRunningTrialSandboxes(ctx context.Context) ([]*Sandbox, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+sandboxCols+` FROM sandboxes WHERE trial AND status = 'running'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sandbox{}
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
