package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Raw year-in-review data for one user. Timestamps come back raw so the API
// can bucket them in the viewer's own timezone.

type WrappedDeploy struct {
	At        time.Time
	ProjectID string
}

type WrappedRaw struct {
	Name          string
	MemberSince   time.Time
	Deploys       []WrappedDeploy
	ProjectNames  map[string]string // id → name (incl. ones created this year)
	BuildFailures int
	AIFixes       int
	BuildSeconds  int64
	Builds        int64

	ProjectsCreated  int
	FirstProject     string
	FirstProjectAt   *time.Time
	Frameworks       map[string]int
	DatabasesCreated int
	DomainsAdded     int

	Pageviews       int64
	Visitors        int64
	TopVisitedID    string
	TopVisitedCount int64
	BandwidthBytes  int64

	TunnelSessions int
	TunnelRequests int64
	TunnelBytes    int64
	TunnelHours    float64

	AICalls  int
	AITokens int64
}

func (db *DB) WrappedData(ctx context.Context, userID string, from, to time.Time) (*WrappedRaw, error) {
	w := &WrappedRaw{ProjectNames: map[string]string{}, Frameworks: map[string]int{}}
	q := db.Pool
	if err := q.QueryRow(ctx, `SELECT COALESCE(name,''), created_at FROM users WHERE id=$1`, userID).Scan(&w.Name, &w.MemberSince); err != nil {
		return nil, err
	}

	rows, err := q.Query(ctx, `
		SELECT dl.created_at, dl.project_id::text
		FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id
		WHERE p.user_id=$1 AND dl.level='deploy' AND dl.message LIKE 'Deployed at %'
		  AND dl.created_at >= $2 AND dl.created_at < $3
		ORDER BY dl.created_at`, userID, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d WrappedDeploy
		if err := rows.Scan(&d.At, &d.ProjectID); err != nil {
			rows.Close()
			return nil, err
		}
		w.Deploys = append(w.Deploys, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.Query(ctx, `SELECT id::text, COALESCE(name,''), COALESCE(framework,''), created_at FROM projects WHERE user_id=$1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, name, fw string
		var created time.Time
		if err := rows.Scan(&id, &name, &fw, &created); err != nil {
			rows.Close()
			return nil, err
		}
		w.ProjectNames[id] = name
		if !created.Before(from) && created.Before(to) {
			w.ProjectsCreated++
			if w.FirstProjectAt == nil {
				c := created
				w.FirstProjectAt, w.FirstProject = &c, name
			}
			if fw != "" {
				w.Frameworks[fw]++
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE dl.level='error' AND dl.message LIKE 'Build failed%'),
		       COUNT(*) FILTER (WHERE dl.message LIKE '🤖 Applied a fix%')
		FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id
		WHERE p.user_id=$1 AND dl.created_at >= $2 AND dl.created_at < $3`, userID, from, to).Scan(&w.BuildFailures, &w.AIFixes))
	db.wrappedWarn(q.QueryRow(ctx, `SELECT COALESCE(SUM(seconds),0), COALESCE(SUM(builds),0) FROM build_usage WHERE user_id=$1 AND month >= $2::date AND month < $3::date`,
		userID, from, to).Scan(&w.BuildSeconds, &w.Builds))
	db.wrappedWarn(q.QueryRow(ctx, `SELECT COUNT(*) FROM project_databases pd JOIN projects p ON p.id=pd.project_id WHERE p.user_id=$1 AND pd.created_at >= $2 AND pd.created_at < $3`,
		userID, from, to).Scan(&w.DatabasesCreated))
	db.wrappedWarn(q.QueryRow(ctx, `SELECT COUNT(*) FROM domains WHERE user_id=$1 AND created_at >= $2 AND created_at < $3`, userID, from, to).Scan(&w.DomainsAdded))

	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT COALESCE(SUM(s.pageviews),0), COALESCE(SUM(s.visitors),0)
		FROM site_events_daily s JOIN projects p ON p.id = s.project_id
		WHERE p.user_id=$1 AND s.day >= $2::date AND s.day < $3::date`, userID, from, to).Scan(&w.Pageviews, &w.Visitors))
	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT s.project_id::text, SUM(s.visitors) v
		FROM site_events_daily s JOIN projects p ON p.id = s.project_id
		WHERE p.user_id=$1 AND s.day >= $2::date AND s.day < $3::date
		GROUP BY 1 ORDER BY v DESC LIMIT 1`, userID, from, to).Scan(&w.TopVisitedID, &w.TopVisitedCount))
	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT COALESCE(SUM(bu.bytes),0) FROM bandwidth_usage bu JOIN projects p ON p.id::text = bu.project_id
		WHERE p.user_id=$1 AND bu.month >= $2::date AND bu.month < $3::date`, userID, from, to).Scan(&w.BandwidthBytes))

	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(requests),0), COALESCE(SUM(bytes_in+bytes_out),0),
		       COALESCE(SUM(EXTRACT(EPOCH FROM (COALESCE(disconnected_at, LEAST(now(), connected_at + interval '1 day')) - connected_at))),0)/3600.0
		FROM tunnel_sessions WHERE user_id=$1 AND connected_at >= $2 AND connected_at < $3`, userID, from, to).
		Scan(&w.TunnelSessions, &w.TunnelRequests, &w.TunnelBytes, &w.TunnelHours))
	db.wrappedWarn(q.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE delta < 0), COALESCE(SUM(COALESCE(tokens_in,0)+COALESCE(tokens_out,0)),0)
		FROM ai_credit_ledger WHERE user_id=$1 AND created_at >= $2 AND created_at < $3`, userID, from, to).Scan(&w.AICalls, &w.AITokens))
	return w, nil
}

// WrappedDeployCounts: deploys per user for the year, for the "top X%" rank.
func (db *DB) WrappedDeployCounts(ctx context.Context, from, to time.Time) (map[string]int, error) {
	rows, err := db.Pool.Query(ctx, `
		SELECT p.user_id::text, COUNT(*)
		FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id
		WHERE dl.level='deploy' AND dl.message LIKE 'Deployed at %' AND dl.created_at >= $1 AND dl.created_at < $2
		GROUP BY 1`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var u string
		var n int
		if err := rows.Scan(&u, &n); err != nil {
			return nil, err
		}
		out[u] = n
	}
	return out, rows.Err()
}

// wrappedWarn logs a failed aggregate (it then reads as zero) instead of
// silently swallowing it.
func (db *DB) wrappedWarn(err error) {
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		db.log.Warn().Err(err).Msg("wrapped: aggregate query failed")
	}
}
