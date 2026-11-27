package db

import (
	"context"
	"time"
)

// Status page storage. The prober writes one status_checks row per component per
// probe; the public page reads the latest per component plus a 90-day daily
// uptime rollup.

type StatusComponent struct {
	Component string
	Up        bool
	LatencyMs int
	Detail    string
	CheckedAt time.Time
}

func (db *DB) RecordStatusCheck(ctx context.Context, component string, up bool, latencyMs int, detail string) error {
	_, err := db.Pool.Exec(ctx,
		`INSERT INTO status_checks (component, up, latency_ms, detail) VALUES ($1, $2, $3, $4)`,
		component, up, latencyMs, detail)
	return err
}

// LatestStatus returns the most recent check per component.
func (db *DB) LatestStatus(ctx context.Context) (map[string]StatusComponent, error) {
	rows, err := db.Pool.Query(ctx,
		`SELECT DISTINCT ON (component) component, up, latency_ms, detail, checked_at
		   FROM status_checks ORDER BY component, checked_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]StatusComponent{}
	for rows.Next() {
		var c StatusComponent
		if err := rows.Scan(&c.Component, &c.Up, &c.LatencyMs, &c.Detail, &c.CheckedAt); err != nil {
			return nil, err
		}
		out[c.Component] = c
	}
	return out, rows.Err()
}

type DayUptime struct {
	Day     time.Time
	Uptime  float64 // 0..1
	Samples int
}

// DailyUptimeMatrix returns per-component daily uptime for the last `days` days.
func (db *DB) DailyUptimeMatrix(ctx context.Context, days int) (map[string][]DayUptime, error) {
	rows, err := db.Pool.Query(ctx,
		`SELECT component, date_trunc('day', checked_at AT TIME ZONE 'UTC') AS d,
		        avg(CASE WHEN up THEN 1.0 ELSE 0.0 END) AS uptime,
		        count(*) AS samples
		   FROM status_checks
		  WHERE checked_at >= now() - make_interval(days => $1)
		  GROUP BY component, d ORDER BY component, d`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]DayUptime{}
	for rows.Next() {
		var comp string
		var d DayUptime
		if err := rows.Scan(&comp, &d.Day, &d.Uptime, &d.Samples); err != nil {
			return nil, err
		}
		out[comp] = append(out[comp], d)
	}
	return out, rows.Err()
}

// PruneStatusChecks drops raw checks older than `days` so the table stays bounded.
func (db *DB) PruneStatusChecks(ctx context.Context, days int) error {
	_, err := db.Pool.Exec(ctx, `DELETE FROM status_checks WHERE checked_at < now() - make_interval(days => $1)`, days)
	return err
}
