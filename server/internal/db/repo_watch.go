package db

import (
	"context"
	"fmt"
	"time"
)

// ── Email opt-outs ───────────────────────────────────────────────────────────

// Email categories a user can mute. Anything else (security, billing,
// verification, invites) is transactional and always sent.
const (
	EmailKindRepoAlerts     = "repo_alerts"
	EmailKindProductUpdates = "product_updates"
	EmailKindDeployFailed   = "deploy_failed"
)

// EmailKinds lists the mutable categories in display order.
var EmailKinds = []string{EmailKindRepoAlerts, EmailKindDeployFailed, EmailKindProductUpdates}

func ValidEmailKind(k string) bool {
	for _, x := range EmailKinds {
		if x == k {
			return true
		}
	}
	return false
}

// EmailOptedOut reports whether the user muted this category. Errors read as
// "not opted out" only for the lookup itself failing; callers send anyway,
// which matches how every email behaved before opt-outs existed.
func (d *DB) EmailOptedOut(ctx context.Context, userID, kind string) bool {
	var n int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM email_optouts WHERE user_id = $1 AND kind = $2`, userID, kind).Scan(&n)
	return n > 0
}

// SetEmailOptOut mutes (out=true) or re-subscribes a user to one category.
func (d *DB) SetEmailOptOut(ctx context.Context, userID, kind string, out bool) error {
	if !ValidEmailKind(kind) {
		return fmt.Errorf("unknown email kind %q", kind)
	}
	if out {
		_, err := d.Pool.Exec(ctx, `INSERT INTO email_optouts (user_id, kind) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, kind)
		return err
	}
	_, err := d.Pool.Exec(ctx, `DELETE FROM email_optouts WHERE user_id = $1 AND kind = $2`, userID, kind)
	return err
}

// EmailPrefs returns kind → subscribed for every mutable category.
func (d *DB) EmailPrefs(ctx context.Context, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range EmailKinds {
		out[k] = true
	}
	rows, err := d.Pool.Query(ctx, `SELECT kind FROM email_optouts WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = false
	}
	return out, rows.Err()
}

// ── New-repo watcher ─────────────────────────────────────────────────────────

// RepoWatchConn is one GitHub-connected user due for a scan.
type RepoWatchConn struct {
	UserID         string
	GitHubUsername string
	Email          string
	Name           string
	BaselineAt     *time.Time
}

// ListRepoWatchDue returns connected, unblocked users whose last scan is older
// than minAge (never-scanned first), capped at limit per sweep.
func (d *DB) ListRepoWatchDue(ctx context.Context, minAge time.Duration, limit int) ([]RepoWatchConn, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT gc.user_id::text, COALESCE(gc.github_username, ''), COALESCE(u.email, ''), COALESCE(u.name, ''),
		       gc.repo_watch_baseline_at
		  FROM github_connections gc
		  JOIN users u ON u.id = gc.user_id
		 WHERE COALESCE(u.blocked, false) = false
		   AND (gc.repo_watch_checked_at IS NULL OR gc.repo_watch_checked_at < now() - make_interval(secs => $1))
		 ORDER BY gc.repo_watch_checked_at NULLS FIRST
		 LIMIT $2`, minAge.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RepoWatchConn
	for rows.Next() {
		var c RepoWatchConn
		if err := rows.Scan(&c.UserID, &c.GitHubUsername, &c.Email, &c.Name, &c.BaselineAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MarkRepoWatchChecked stamps the scan time; baseline=true also records that
// the user's existing repos have been captured.
func (d *DB) MarkRepoWatchChecked(ctx context.Context, userID string, baseline bool) error {
	q := `UPDATE github_connections SET repo_watch_checked_at = now() WHERE user_id = $1`
	if baseline {
		q = `UPDATE github_connections SET repo_watch_checked_at = now(), repo_watch_baseline_at = COALESCE(repo_watch_baseline_at, now()) WHERE user_id = $1`
	}
	_, err := d.Pool.Exec(ctx, q, userID)
	return err
}

// RepoWatchStates returns repo_id → state for everything already seen.
func (d *DB) RepoWatchStates(ctx context.Context, userID string) (map[int64]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT repo_id, state FROM github_repo_watch WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var st string
		if err := rows.Scan(&id, &st); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// AddRepoWatch records a repo the first time it is seen.
func (d *DB) AddRepoWatch(ctx context.Context, userID string, repoID int64, fullName, state string, createdAt time.Time) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO github_repo_watch (user_id, repo_id, full_name, state, repo_created_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (user_id, repo_id) DO NOTHING`,
		userID, repoID, fullName, state, createdAt)
	return err
}

// SetRepoWatchState moves one repo to a new state ('notified' also stamps the time).
func (d *DB) SetRepoWatchState(ctx context.Context, userID string, repoID int64, state string) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE github_repo_watch
		   SET state = $3, notified_at = CASE WHEN $3 = 'notified' THEN now() ELSE notified_at END
		 WHERE user_id = $1 AND repo_id = $2`, userID, repoID, state)
	return err
}

// LastRepoEmailAt is when this user was last emailed about a new repo.
func (d *DB) LastRepoEmailAt(ctx context.Context, userID string) (*time.Time, error) {
	var t *time.Time
	err := d.Pool.QueryRow(ctx, `SELECT max(notified_at) FROM github_repo_watch WHERE user_id = $1`, userID).Scan(&t)
	return t, err
}

// UserHasRepoProject reports whether the user already deploys this repo.
func (d *DB) UserHasRepoProject(ctx context.Context, userID, fullName string) bool {
	var n int
	_ = d.Pool.QueryRow(ctx, `
		SELECT count(*) FROM projects
		 WHERE user_id = $1 AND (lower(github_repo) = lower($2) OR lower(repo_url) LIKE '%github.com/' || lower($2) || '%')`,
		userID, fullName).Scan(&n)
	return n > 0
}
