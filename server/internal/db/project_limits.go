package db

import (
	"context"
	"fmt"
	"time"
)

// Project-limit enforcement for existing projects. A plan's max_projects caps
// how many top-level projects a user may have RUNNING; when a user is over the
// cap (plan lowered, or downgraded), their most recently deployed projects keep
// running and the rest are stopped. Previews and admin-owned projects are
// never counted or stopped.

// OverCapProject is a running project beyond its owner's plan cap.
type OverCapProject struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Subdomain    string     `json:"subdomain"`
	Status       string     `json:"status"`
	UserID       string     `json:"user_id"`
	OwnerEmail   string     `json:"owner_email"`
	OwnerPlan    string     `json:"owner_plan"`
	Cap          int        `json:"cap"`
	LastDeployAt *time.Time `json:"last_deploy_at"`
}

// activeProjectStatuses are the statuses that occupy a running slot. A slept
// free-tier project keeps status 'running', so it counts too.
const activeProjectStatuses = `('running', 'building')`

// ListOverCapProjects returns every running project beyond its owner's plan
// cap, i.e. exactly the projects enforcement would stop.
func (d *DB) ListOverCapProjects(ctx context.Context) ([]OverCapProject, error) {
	rows, err := d.Pool.Query(ctx, `
		WITH ranked AS (
			SELECT p.id, p.name, COALESCE(p.subdomain, '') AS subdomain, p.status, p.user_id::text AS user_id,
			       COALESCE(u.email, '') AS email, COALESCE(u.plan, 'free') AS plan,
			       COALESCE(pl.max_projects, 0) AS cap, p.last_deploy_at,
			       ROW_NUMBER() OVER (
			           PARTITION BY p.user_id
			           ORDER BY COALESCE(p.last_deploy_at, p.created_at) DESC, p.created_at DESC
			       ) AS rn
			  FROM projects p
			  JOIN users u             ON u.id = p.user_id
			  LEFT JOIN plan_limits pl ON pl.plan = COALESCE(u.plan, 'free')
			 WHERE p.parent_project_id IS NULL
			   AND p.status IN `+activeProjectStatuses+`
			   AND COALESCE(u.is_admin, false) = false
		)
		SELECT id, name, subdomain, status, user_id, email, plan, cap, last_deploy_at
		  FROM ranked
		 WHERE cap >= 0 AND rn > cap
		 ORDER BY email, rn`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OverCapProject{}
	for rows.Next() {
		var p OverCapProject
		if err := rows.Scan(&p.ID, &p.Name, &p.Subdomain, &p.Status, &p.UserID, &p.OwnerEmail,
			&p.OwnerPlan, &p.Cap, &p.LastDeployAt); err != nil {
			return nil, fmt.Errorf("scan over-cap project: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountOtherActiveProjects counts the user's running/building top-level
// projects other than exceptID.
func (d *DB) CountOtherActiveProjects(ctx context.Context, userID, exceptID string) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM projects
		 WHERE user_id = $1 AND id <> $2 AND parent_project_id IS NULL
		   AND status IN `+activeProjectStatuses, userID, exceptID).Scan(&n)
	return n, err
}
