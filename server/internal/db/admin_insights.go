package db

import (
	"context"
	"fmt"
	"time"
)

// AdminInsights is the business half of the admin Overview: revenue, the
// signup→paid funnel, plan mix, warm upgrade leads and the attention queue.
// The ops half (series, app health, servers) stays in AdminOverview.
type AdminInsights struct {
	MRR            float64            `json:"mrr"`
	Revenue30d     float64            `json:"revenue_30d"`
	RevenuePrev30d float64            `json:"revenue_prev_30d"`
	PayingUsers    int64              `json:"paying_users"`
	PlanMix        map[string]int64   `json:"plan_mix"`
	MRRByPlan      map[string]float64 `json:"mrr_by_plan"`

	Abandoned30d      int64   `json:"abandoned_30d"`       // checkouts started, never paid
	AbandonedValue30d float64 `json:"abandoned_value_30d"` // what they would have been worth / mo
	AbandonedUsers30d int64   `json:"abandoned_users_30d"`

	Signups7d     int64 `json:"signups_7d"`
	SignupsPrev7d int64 `json:"signups_prev_7d"`
	Active7d      int64 `json:"active_7d"` // deployed, tunnelled, used AI or was seen in 7d

	Funnel Funnel `json:"funnel"`

	Leads []UpgradeLead `json:"leads"`

	Attention Attention `json:"attention"`

	Countries []CountryCount `json:"countries"`

	AICredits30d float64 `json:"ai_credits_30d"` // credits spent (1 cr = $0.01)
	AIUsers30d   int64   `json:"ai_users_30d"`
}

// Funnel follows the users who signed up in the last 30 days.
type Funnel struct {
	Signups  int64 `json:"signups"`
	Verified int64 `json:"verified"`
	Deployed int64 `json:"deployed"`
	Checkout int64 `json:"checkout"`
	Paid     int64 `json:"paid"`
}

type Attention struct {
	OpenAbuse         int64 `json:"open_abuse"`
	OpenFeedback      int64 `json:"open_feedback"`
	CrashedApps       int64 `json:"crashed_apps"`
	DeploysFailed24h  int64 `json:"deploys_failed_24h"`
	Deploys24h        int64 `json:"deploys_24h"`
	ServersOffline    int64 `json:"servers_offline"`
	SandboxesRunning  int64 `json:"sandboxes_running"`
	LimitHits7d       int64 `json:"limit_hits_7d"` // projects stopped / deploys blocked by plan caps
	UnhelpfulDocs30d  int64 `json:"unhelpful_docs_30d"`
	SuspendedUsers    int64 `json:"suspended_users"`
	UnverifiedRecent7 int64 `json:"unverified_recent_7d"`
}

// UpgradeLead is a free user showing intent to pay: they started a checkout,
// hit a plan limit, are using most of their bandwidth, or deploy a lot.
type UpgradeLead struct {
	UserID       string     `json:"user_id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Country      string     `json:"country"`
	Projects     int64      `json:"projects"`
	Deploys14d   int64      `json:"deploys_14d"`
	BandwidthPct float64    `json:"bandwidth_pct"`
	LimitHits    int64      `json:"limit_hits"`
	CheckoutPlan string     `json:"checkout_plan"` // plan of an unpaid checkout, if any
	Score        int64      `json:"score"`
	LastActive   *time.Time `json:"last_active"`
	CreatedAt    time.Time  `json:"created_at"`
}

type CountryCount struct {
	Country string `json:"country"`
	Users   int64  `json:"users"`
}

func (d *DB) AdminInsights(ctx context.Context) (*AdminInsights, error) {
	in := &AdminInsights{PlanMix: map[string]int64{}, MRRByPlan: map[string]float64{}, Leads: []UpgradeLead{}, Countries: []CountryCount{}}

	// ── Revenue ──
	// MRR: each user's latest live subscription (paid, not expired).
	rows, err := d.Pool.Query(ctx, `
		SELECT plan, amount FROM (
		  SELECT DISTINCT ON (user_id) COALESCE(plan, '') AS plan, COALESCE(amount, 0)::float8 AS amount, status, period_end
		    FROM subscriptions
		   WHERE status = 'active'
		   ORDER BY user_id, period_start DESC
		) s WHERE period_end IS NULL OR period_end > now()`)
	if err != nil {
		return nil, fmt.Errorf("insights mrr: %w", err)
	}
	for rows.Next() {
		var plan string
		var amt float64
		if err := rows.Scan(&plan, &amt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("insights mrr scan: %w", err)
		}
		in.MRR += amt
		in.MRRByPlan[plan] += amt
		in.PayingUsers++
	}
	rows.Close()

	if err := d.Pool.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT SUM(amount) FROM subscriptions WHERE status <> 'pending' AND period_start >= now() - interval '30 days'), 0)::float8
		+ COALESCE((SELECT SUM(usd) FROM ai_credit_purchases WHERE status = 'paid' AND COALESCE(paid_at, created_at) >= now() - interval '30 days'), 0)::float8,
		  COALESCE((SELECT SUM(amount) FROM subscriptions WHERE status <> 'pending' AND period_start >= now() - interval '60 days' AND period_start < now() - interval '30 days'), 0)::float8
		+ COALESCE((SELECT SUM(usd) FROM ai_credit_purchases WHERE status = 'paid' AND COALESCE(paid_at, created_at) >= now() - interval '60 days' AND COALESCE(paid_at, created_at) < now() - interval '30 days'), 0)::float8`,
	).Scan(&in.Revenue30d, &in.RevenuePrev30d); err != nil {
		return nil, fmt.Errorf("insights revenue: %w", err)
	}

	// Abandoned checkouts: pending subscriptions from users who never paid since.
	if err := d.Pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(amount), 0)::float8, COUNT(DISTINCT user_id)
		  FROM subscriptions s
		 WHERE s.status = 'pending' AND s.created_at >= now() - interval '30 days'
		   AND NOT EXISTS (SELECT 1 FROM subscriptions p WHERE p.user_id = s.user_id
		                     AND p.status <> 'pending' AND p.created_at >= s.created_at)`,
	).Scan(&in.Abandoned30d, &in.AbandonedValue30d, &in.AbandonedUsers30d); err != nil {
		return nil, fmt.Errorf("insights abandoned: %w", err)
	}

	// ── Users ──
	rows, err = d.Pool.Query(ctx, `
		SELECT COALESCE(plan, 'free'), COUNT(*) FROM users
		 WHERE NOT COALESCE(is_admin, false) GROUP BY 1`)
	if err != nil {
		return nil, fmt.Errorf("insights plan mix: %w", err)
	}
	for rows.Next() {
		var plan string
		var n int64
		if err := rows.Scan(&plan, &n); err != nil {
			rows.Close()
			return nil, fmt.Errorf("insights plan mix scan: %w", err)
		}
		in.PlanMix[plan] = n
	}
	rows.Close()

	if err := d.Pool.QueryRow(ctx, `
		SELECT
		  (SELECT COUNT(*) FROM users WHERE created_at >= now() - interval '7 days'),
		  (SELECT COUNT(*) FROM users WHERE created_at >= now() - interval '14 days' AND created_at < now() - interval '7 days'),
		  (SELECT COUNT(DISTINCT uid) FROM (
		      SELECT id AS uid FROM users WHERE last_seen_at >= now() - interval '7 days'
		      UNION SELECT p.user_id FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id
		             WHERE dl.created_at >= now() - interval '7 days' AND dl.message LIKE 'Starting deployment%'
		      UNION SELECT user_id FROM tunnel_sessions WHERE connected_at >= now() - interval '7 days' AND user_id IS NOT NULL
		      UNION SELECT user_id FROM ai_credit_ledger WHERE created_at >= now() - interval '7 days'
		  ) a)`,
	).Scan(&in.Signups7d, &in.SignupsPrev7d, &in.Active7d); err != nil {
		return nil, fmt.Errorf("insights users: %w", err)
	}

	// ── Funnel (30-day signup cohort) ──
	if err := d.Pool.QueryRow(ctx, `
		WITH c AS (SELECT id, COALESCE(email_verified, false) AS verified FROM users
		            WHERE created_at >= now() - interval '30 days' AND NOT COALESCE(is_admin, false))
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE verified),
		       COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM projects p WHERE p.user_id = c.id AND p.last_deploy_at IS NOT NULL)),
		       COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = c.id)),
		       COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = c.id AND s.status <> 'pending'))
		  FROM c`,
	).Scan(&in.Funnel.Signups, &in.Funnel.Verified, &in.Funnel.Deployed, &in.Funnel.Checkout, &in.Funnel.Paid); err != nil {
		return nil, fmt.Errorf("insights funnel: %w", err)
	}

	// ── Attention queue ──
	a := &in.Attention
	if err := d.Pool.QueryRow(ctx, `
		SELECT
		  (SELECT COUNT(*) FROM abuse_reports WHERE status = 'open'),
		  (SELECT COUNT(*) FROM feedback WHERE status = 'open'),
		  (SELECT COUNT(*) FROM projects WHERE status IN ('crashed', 'failed') AND parent_project_id IS NULL),
		  (SELECT COUNT(*) FROM deploy_logs WHERE created_at >= now() - interval '24 hours' AND message LIKE 'Starting deployment%'),
		  (SELECT COUNT(*) FROM deploy_logs WHERE created_at >= now() - interval '24 hours' AND message LIKE 'Deployed at%'),
		  (SELECT COUNT(*) FROM worker_servers WHERE user_id IS NULL AND status NOT IN ('active', 'draining')),
		  (SELECT COUNT(*) FROM sandboxes WHERE status = 'running'),
		  (SELECT COUNT(*) FROM notifications WHERE created_at >= now() - interval '7 days'
		      AND (title LIKE '%— plan limit' OR title LIKE 'Deploy blocked —%')),
		  (SELECT COUNT(*) FROM docs_feedback WHERE NOT helpful AND created_at >= now() - interval '30 days'),
		  (SELECT COUNT(*) FROM users WHERE COALESCE(blocked, false)),
		  (SELECT COUNT(*) FROM users WHERE NOT COALESCE(email_verified, false) AND created_at >= now() - interval '7 days')`,
	).Scan(&a.OpenAbuse, &a.OpenFeedback, &a.CrashedApps, &a.Deploys24h, &a.DeploysFailed24h,
		&a.ServersOffline, &a.SandboxesRunning, &a.LimitHits7d, &a.UnhelpfulDocs30d,
		&a.SuspendedUsers, &a.UnverifiedRecent7); err != nil {
		return nil, fmt.Errorf("insights attention: %w", err)
	}
	// Second scan slot held successes; turn it into failures.
	ok := a.DeploysFailed24h
	a.DeploysFailed24h = a.Deploys24h - ok
	if a.DeploysFailed24h < 0 {
		a.DeploysFailed24h = 0
	}

	// ── Upgrade leads ──
	rows, err = d.Pool.Query(ctx, `
		WITH free AS (
		  SELECT u.id, COALESCE(u.email, '') AS email, COALESCE(u.name, '') AS name,
		         COALESCE(NULLIF(u.last_country, ''), NULLIF(u.signup_country, ''), '') AS country,
		         u.created_at, u.last_seen_at,
		         COALESCE(pl.max_bandwidth_gb, 0) AS bw_cap
		    FROM users u LEFT JOIN plan_limits pl ON pl.plan = COALESCE(u.plan, 'free')
		   WHERE COALESCE(u.plan, 'free') = 'free' AND NOT COALESCE(u.is_admin, false)
		     AND NOT COALESCE(u.blocked, false)
		), sig AS (
		  SELECT f.*,
		    (SELECT COUNT(*) FROM projects p WHERE p.user_id = f.id AND p.parent_project_id IS NULL) AS projects,
		    (SELECT COUNT(*) FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id
		      WHERE p.user_id = f.id AND dl.created_at >= now() - interval '14 days'
		        AND dl.message LIKE 'Starting deployment%') AS deploys14,
		    (SELECT COALESCE(SUM(bu.bytes), 0) FROM bandwidth_usage bu JOIN projects p ON p.id::text = bu.project_id
		      WHERE p.user_id = f.id AND bu.month = date_trunc('month', now())::date) AS bw_bytes,
		    (SELECT COUNT(*) FROM notifications n WHERE n.user_id = f.id AND n.created_at >= now() - interval '30 days'
		      AND (n.title LIKE '%— plan limit' OR n.title LIKE 'Deploy blocked —%')) AS limit_hits,
		    (SELECT COALESCE(s.plan, '') FROM subscriptions s WHERE s.user_id = f.id AND s.status = 'pending'
		      AND s.created_at >= now() - interval '30 days' ORDER BY s.created_at DESC LIMIT 1) AS checkout_plan,
		    (SELECT MAX(dl.created_at) FROM deploy_logs dl JOIN projects p ON p.id = dl.project_id WHERE p.user_id = f.id
		      AND dl.message LIKE 'Starting deployment%') AS last_deploy
		  FROM free f
		)
		SELECT id::text, email, name, country, projects, deploys14,
		       CASE WHEN bw_cap > 0 THEN (bw_bytes::float8 / (bw_cap::float8 * 1073741824)) * 100 ELSE 0 END AS bw_pct,
		       limit_hits, COALESCE(checkout_plan, ''),
		       GREATEST(last_seen_at, last_deploy) AS last_active, created_at
		  FROM sig
		 WHERE COALESCE(checkout_plan, '') <> '' OR limit_hits > 0 OR deploys14 >= 5
		    OR (bw_cap > 0 AND bw_bytes >= bw_cap::float8 * 1073741824 * 0.5) OR projects >= 2`)
	if err != nil {
		return nil, fmt.Errorf("insights leads: %w", err)
	}
	for rows.Next() {
		var l UpgradeLead
		if err := rows.Scan(&l.UserID, &l.Email, &l.Name, &l.Country, &l.Projects, &l.Deploys14d,
			&l.BandwidthPct, &l.LimitHits, &l.CheckoutPlan, &l.LastActive, &l.CreatedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("insights leads scan: %w", err)
		}
		l.Score = leadScore(&l)
		in.Leads = append(in.Leads, l)
	}
	rows.Close()
	sortLeads(in.Leads)
	if len(in.Leads) > 25 {
		in.Leads = in.Leads[:25]
	}

	// ── Countries & AI ──
	rows, err = d.Pool.Query(ctx, `
		SELECT COALESCE(NULLIF(signup_country, ''), '??'), COUNT(*) FROM users
		 GROUP BY 1 ORDER BY 2 DESC LIMIT 8`)
	if err != nil {
		return nil, fmt.Errorf("insights countries: %w", err)
	}
	for rows.Next() {
		var c CountryCount
		if err := rows.Scan(&c.Country, &c.Users); err != nil {
			rows.Close()
			return nil, fmt.Errorf("insights countries scan: %w", err)
		}
		in.Countries = append(in.Countries, c)
	}
	rows.Close()

	if err := d.Pool.QueryRow(ctx, `
		SELECT COALESCE(-SUM(delta) FILTER (WHERE delta < 0), 0)::float8, COUNT(DISTINCT user_id) FILTER (WHERE delta < 0)
		  FROM ai_credit_ledger WHERE created_at >= now() - interval '30 days'`,
	).Scan(&in.AICredits30d, &in.AIUsers30d); err != nil {
		return nil, fmt.Errorf("insights ai: %w", err)
	}

	return in, nil
}

// leadScore weighs how close a free user is to paying. A started checkout is
// the strongest signal; hitting a plan cap next; then heavy use.
func leadScore(l *UpgradeLead) int64 {
	var s int64
	if l.CheckoutPlan != "" {
		s += 50
	}
	s += min64(l.LimitHits, 3) * 15
	switch {
	case l.BandwidthPct >= 90:
		s += 25
	case l.BandwidthPct >= 50:
		s += 12
	}
	s += min64(l.Deploys14d, 20)
	if l.Projects >= 2 {
		s += 10
	}
	if l.LastActive != nil && time.Since(*l.LastActive) < 7*24*time.Hour {
		s += 10
	}
	return s
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func sortLeads(ls []UpgradeLead) {
	for i := 1; i < len(ls); i++ {
		for j := i; j > 0 && ls[j].Score > ls[j-1].Score; j-- {
			ls[j], ls[j-1] = ls[j-1], ls[j]
		}
	}
}
