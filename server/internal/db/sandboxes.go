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
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Name           string     `json:"name"`
	Image          string     `json:"image"`
	Status         string     `json:"status"` // provisioning|running|stopped|error|deleting
	ContainerID    *string    `json:"container_id"`
	WorkerServerID *string    `json:"worker_server_id"`
	MemoryMB       int        `json:"memory_mb"`
	CPULimit       float64    `json:"cpu_limit"`
	Persist        bool       `json:"persist"`
	Error          string     `json:"error"`
	LastActiveAt   time.Time  `json:"last_active_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

const sandboxCols = `id, user_id, name, image, status, container_id, worker_server_id,
	memory_mb, cpu_limit, persist, COALESCE(error, ''), last_active_at, expires_at, created_at, updated_at`

func scanSandbox(row pgx.Row) (*Sandbox, error) {
	var s Sandbox
	err := row.Scan(&s.ID, &s.UserID, &s.Name, &s.Image, &s.Status, &s.ContainerID, &s.WorkerServerID,
		&s.MemoryMB, &s.CPULimit, &s.Persist, &s.Error, &s.LastActiveAt, &s.ExpiresAt, &s.CreatedAt, &s.UpdatedAt)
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
