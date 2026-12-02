package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sandbox is an on-demand isolated container a user spins up to run code / get a
// shell, without deploying a project. Plan-gated, hard-capped and auto-reaped.
type Sandbox struct {
	ID                string            `json:"id"`
	UserID            string            `json:"user_id"`
	Name              string            `json:"name"`
	Image             string            `json:"image"`
	Status            string            `json:"status"` // provisioning|running|stopped|error|deleting
	ContainerID       *string           `json:"container_id"`
	WorkerServerID    *string           `json:"worker_server_id"`
	MemoryMB          int               `json:"memory_mb"`
	CPULimit          float64           `json:"cpu_limit"`
	Persist           bool              `json:"persist"`
	Error             string            `json:"error"`
	LastActiveAt      time.Time         `json:"last_active_at"`
	ExpiresAt         *time.Time        `json:"expires_at"`
	PreviewToken      string            `json:"-"`
	DeployedProjectID string            `json:"deployed_project_id"`
	Trial             bool              `json:"trial"`
	PreviewURL        string            `json:"preview_url,omitempty"` // template with {port}; filled by the API
	Env               map[string]string `json:"-"`                     // create-time only (AI provider keys); never stored
	AIUsage           *SandboxAIUsage   `json:"ai_usage,omitempty"`    // gateway usage, filled by the API
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

const sandboxCols = `id, user_id, name, image, status, container_id, worker_server_id,
	memory_mb, cpu_limit, persist, COALESCE(error, ''), last_active_at, expires_at, created_at, updated_at,
	COALESCE(preview_token, ''), COALESCE(deployed_project_id::text, ''), COALESCE(trial, false)`

func scanSandbox(row pgx.Row) (*Sandbox, error) {
	var s Sandbox
	err := row.Scan(&s.ID, &s.UserID, &s.Name, &s.Image, &s.Status, &s.ContainerID, &s.WorkerServerID,
		&s.MemoryMB, &s.CPULimit, &s.Persist, &s.Error, &s.LastActiveAt, &s.ExpiresAt, &s.CreatedAt, &s.UpdatedAt,
		&s.PreviewToken, &s.DeployedProjectID, &s.Trial)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// CreateSandbox inserts a sandbox row in 'provisioning'. The container is
// started asynchronously by the caller, which then flips the status.
func (d *DB) CreateSandbox(ctx context.Context, userID, name, image string, memMB int, cpu float64, persist bool, expiresAt time.Time) (*Sandbox, error) {
	row := d.Pool.QueryRow(ctx,
		`INSERT INTO sandboxes (user_id, name, image, memory_mb, cpu_limit, persist, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING `+sandboxCols,
		userID, name, image, memMB, cpu, persist, expiresAt)
	return scanSandbox(row)
}

// ListSandboxesForUser returns the caller's sandboxes, newest first.
func (d *DB) ListSandboxesForUser(ctx context.Context, userID string) ([]*Sandbox, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT `+sandboxCols+` FROM sandboxes WHERE user_id = $1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sandbox{}
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			// Never silently continue on a scan error — one bad row would hide
			// every row after it. Log-and-skip so the list still renders.
			d.log.Warn().Err(err).Msg("scan sandbox row")
			continue
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetSandbox returns one sandbox by id (ownership is checked by the caller).
func (d *DB) GetSandbox(ctx context.Context, id string) (*Sandbox, error) {
	s, err := scanSandbox(d.Pool.QueryRow(ctx, `SELECT `+sandboxCols+` FROM sandboxes WHERE id = $1`, id))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return s, err
}

// UpdateSandboxStatus flips status (and optionally records an error).
func (d *DB) UpdateSandboxStatus(ctx context.Context, id, status, errMsg string) error {
	_, err := d.Pool.Exec(ctx,
		`UPDATE sandboxes SET status = $2, error = $3, updated_at = now() WHERE id = $1`, id, status, errMsg)
	if err == nil && status != "running" && status != "provisioning" {
		// Close any open free-trial session so only real run time counts.
		if _, e := d.Pool.Exec(ctx,
			`UPDATE sandbox_trial_sessions SET ended_at = now() WHERE sandbox_id = $1 AND ended_at IS NULL`, id); e != nil {
			d.log.Warn().Err(e).Str("sandbox", id).Msg("close trial session failed")
		}
	}
	return err
}

// SetSandboxContainer records the container id and flips to 'running'.
func (d *DB) SetSandboxContainer(ctx context.Context, id, containerID string) error {
	_, err := d.Pool.Exec(ctx,
		`UPDATE sandboxes SET container_id = $2, status = 'running', error = '',
		        last_active_at = now(), updated_at = now() WHERE id = $1`, id, containerID)
	return err
}

// TouchSandbox bumps last_active_at so the reaper's idle clock resets whenever
// someone opens a shell.
func (d *DB) TouchSandbox(ctx context.Context, id string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE sandboxes SET last_active_at = now() WHERE id = $1`, id)
	return err
}

// CountSandboxesForUser counts live rows for plan-cap enforcement (a stopped
// box still holds a slot; 'deleting' rows are on their way out).
func (d *DB) CountSandboxesForUser(ctx context.Context, userID string) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM sandboxes WHERE user_id = $1 AND status <> 'deleting'`, userID).Scan(&n)
	return n, err
}

// DeleteSandbox removes the row (the container is torn down separately).
func (d *DB) DeleteSandbox(ctx context.Context, id string) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM sandboxes WHERE id = $1`, id)
	return err
}

// ListReapableSandboxes returns running sandboxes that are past their hard
// lifetime OR idle past idleCutoff — the reaper stops these.
func (d *DB) ListReapableSandboxes(ctx context.Context, idleCutoff time.Time) ([]*Sandbox, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT `+sandboxCols+` FROM sandboxes
		  WHERE status = 'running'
		    AND ((expires_at IS NOT NULL AND expires_at < now()) OR last_active_at < $1)`, idleCutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sandbox{}
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			d.log.Warn().Err(err).Msg("scan reapable sandbox")
			continue
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListStaleStoppedSandboxes returns stopped sandboxes untouched since cutoff —
// the reaper deletes these (and their containers/volumes) to free disk.
func (d *DB) ListStaleStoppedSandboxes(ctx context.Context, cutoff time.Time) ([]*Sandbox, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT `+sandboxCols+` FROM sandboxes WHERE status = 'stopped' AND updated_at < $1`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sandbox{}
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			d.log.Warn().Err(err).Msg("scan stale sandbox")
			continue
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// FailStaleProvisioningSandboxes rescues rows stuck 'provisioning' past a cutoff
// (their background docker-run goroutine died on a restart).
func (d *DB) FailStaleProvisioningSandboxes(ctx context.Context, olderThan time.Duration) (int64, error) {
	ct, err := d.Pool.Exec(ctx,
		`UPDATE sandboxes SET status = 'error', error = 'provisioning timed out', updated_at = now()
		  WHERE status = 'provisioning' AND created_at < now() - $1::interval`,
		fmt.Sprintf("%d seconds", int(olderThan.Seconds())))
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// AdminSandbox is a sandbox plus its owner, for the admin console.
type AdminSandbox struct {
	Sandbox
	OwnerEmail   string `json:"owner_email"`
	OwnerName    string `json:"owner_name"`
	OwnerPlan    string `json:"owner_plan"`
	OwnerIsAdmin bool   `json:"owner_is_admin"`
	// PlanAllows is false when the owner's current plan no longer includes
	// sandboxes (the reaper stops these on its next sweep).
	PlanAllows bool `json:"plan_allows"`
}

// ListAllSandboxesAdmin returns every sandbox on the platform with its owner,
// running ones first, then newest.
func (d *DB) ListAllSandboxesAdmin(ctx context.Context) ([]*AdminSandbox, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT s.id, s.user_id, s.name, s.image, s.status, s.container_id, s.worker_server_id,
		       s.memory_mb, s.cpu_limit, s.persist, COALESCE(s.error, ''), s.last_active_at,
		       s.expires_at, s.created_at, s.updated_at,
		       COALESCE(u.email, ''), COALESCE(u.name, ''), COALESCE(u.plan, 'free'),
		       COALESCE(u.is_admin, false),
		       COALESCE(u.is_admin, false) OR COALESCE(pl.allow_sandboxes, false),
		       COALESCE(s.trial, false)
		  FROM sandboxes s
		  LEFT JOIN users u        ON u.id = s.user_id
		  LEFT JOIN plan_limits pl ON pl.plan = COALESCE(u.plan, 'free')
		 ORDER BY (s.status = 'running') DESC, s.created_at DESC
		 LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*AdminSandbox{}
	for rows.Next() {
		var a AdminSandbox
		s := &a.Sandbox
		if err := rows.Scan(&s.ID, &s.UserID, &s.Name, &s.Image, &s.Status, &s.ContainerID, &s.WorkerServerID,
			&s.MemoryMB, &s.CPULimit, &s.Persist, &s.Error, &s.LastActiveAt, &s.ExpiresAt, &s.CreatedAt, &s.UpdatedAt,
			&a.OwnerEmail, &a.OwnerName, &a.OwnerPlan, &a.OwnerIsAdmin, &a.PlanAllows, &s.Trial); err != nil {
			return nil, fmt.Errorf("scan admin sandbox: %w", err)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// ListPlanRevokedSandboxes returns running sandboxes whose owner's plan no
// longer allows them: either the plan has sandboxes switched off, or the owner
// has more running than the plan's cap (the newest ones over the cap are
// returned; the oldest within the cap keep running). Admins are exempt.
func (d *DB) ListPlanRevokedSandboxes(ctx context.Context) ([]*Sandbox, error) {
	rows, err := d.Pool.Query(ctx, `
		WITH ranked AS (
			SELECT s.id,
			       COALESCE(pl.allow_sandboxes, false) AS allowed,
			       COALESCE(pl.max_sandboxes, 0)       AS cap,
			       ROW_NUMBER() OVER (PARTITION BY s.user_id ORDER BY s.created_at ASC) AS rn
			  FROM sandboxes s
			  JOIN users u             ON u.id = s.user_id
			  LEFT JOIN plan_limits pl ON pl.plan = COALESCE(u.plan, 'free')
			 WHERE s.status IN ('running', 'provisioning')
			   AND COALESCE(u.is_admin, false) = false
			   AND NOT COALESCE(s.trial, false) -- trials are metered separately
		)
		SELECT `+sandboxCols+` FROM sandboxes
		 WHERE id IN (SELECT id FROM ranked WHERE NOT allowed OR (cap >= 0 AND rn > cap))
		   AND status = 'running'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sandbox{}
	for rows.Next() {
		s, err := scanSandbox(rows)
		if err != nil {
			return nil, fmt.Errorf("scan revoked sandbox: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// EnsureSandboxPreviewToken returns the sandbox's preview token, minting a
// random one on first use (sandboxes created before previews existed).
func (d *DB) EnsureSandboxPreviewToken(ctx context.Context, id, token string) (string, error) {
	var out string
	err := d.Pool.QueryRow(ctx,
		`UPDATE sandboxes SET preview_token = COALESCE(preview_token, $2) WHERE id = $1 RETURNING preview_token`,
		id, token).Scan(&out)
	return out, err
}

// GetSandboxByPreviewToken resolves a preview hostname's token.
func (d *DB) GetSandboxByPreviewToken(ctx context.Context, token string) (*Sandbox, error) {
	return scanSandbox(d.Pool.QueryRow(ctx, `SELECT `+sandboxCols+` FROM sandboxes WHERE preview_token = $1`, token))
}

// SetSandboxDeployedProject links a sandbox to the project it was deployed as.
func (d *DB) SetSandboxDeployedProject(ctx context.Context, id, projectID string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE sandboxes SET deployed_project_id = $2::uuid, updated_at = now() WHERE id = $1`, id, projectID)
	return err
}
