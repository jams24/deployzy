package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// PlanLimit holds every per-plan cap and feature flag. -1 in any int field
// means "unlimited" — caller logic should check Unlimited(n) before comparing.
type PlanLimit struct {
	Plan                   string  `json:"plan"`
	MaxSubdomains          int     `json:"max_subdomains"`
	MaxTunnels             int     `json:"max_tunnels"`
	MaxRate                int     `json:"max_rate"`
	MaxProjects            int     `json:"max_projects"`
	MaxCustomDomains       int     `json:"max_custom_domains"`
	MaxDatabases           int     `json:"max_databases"`
	MaxServices            int     `json:"max_services"`
	MaxCrons               int     `json:"max_crons"`
	MaxBYOCServers         int     `json:"max_byoc_servers"`
	MaxPreviewDeploys      int     `json:"max_preview_deploys"`
	MaxMemoryMB            int     `json:"max_memory_mb"`
	MaxCPUs                float64 `json:"max_cpus"`
	MaxBandwidthGB         int     `json:"max_bandwidth_gb"`
	MaxBuildMinutesMonthly int     `json:"max_build_minutes_monthly"`
	MonthlyAICredits       int     `json:"monthly_ai_credits"` // free AI-builder credits per month; -1 = unlimited
	MaxBuildMemoryMB       int     `json:"max_build_memory_mb"`
	MaxDBSizeMB            int     `json:"max_db_size_mb"`
	AnalyticsRetentionDays int     `json:"analytics_retention_days"`
	MetricsRetentionDays   int     `json:"metrics_retention_days"`
	DeployLogRetentionDays int     `json:"deploy_log_retention_days"`
	BackupRetentionDays    int     `json:"backup_retention_days"`
	AllowPreviews          bool    `json:"allow_previews"`
	AllowReleaseCmd        bool    `json:"allow_release_cmd"`
	AllowHealthChecks      bool    `json:"allow_health_checks"`
	AllowPrivateRepos      bool    `json:"allow_private_repos"`
	AllowTCPTunnels        bool    `json:"allow_tcp_tunnels"`
	AllowCustomEvents      bool    `json:"allow_custom_events"`
	AllowLiveLogs          bool    `json:"allow_live_logs"`
	AllowTelegram          bool    `json:"allow_telegram"`
	AllowAdvancedDatabases bool    `json:"allow_advanced_databases"`
	AllowDBMigration       bool    `json:"allow_db_migration"`
	AllowSandboxes         bool    `json:"allow_sandboxes"`
	MaxSandboxes           int     `json:"max_sandboxes"`
	AllowTerminal          bool    `json:"allow_terminal"`
}

// Unlimited reports whether a numeric limit field is set to "unlimited" (-1).
// Centralised so admin-bypass logic only lives in one place.
func Unlimited(v int) bool { return v < 0 }

// CheckTunnelAllowed implements the control.SubdomainChecker side that
// enforces per-plan tunnel caps + the TCP/TLS feature flag. Called from
// the tunnel handshake before registering anything. Returns "" if allowed,
// or a human-readable reason if not. Admin users always pass.
func (d *DB) CheckTunnelAllowed(ctx context.Context, userID, protocol string, activeCount int) string {
	if userID == "" {
		// Dev-token / no-auth path — don't gate.
		return ""
	}
	if isAdmin, _ := d.IsUserAdmin(ctx, userID); isAdmin {
		return ""
	}
	user, err := d.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return ""
	}
	limits, err := d.GetPlanLimits(ctx, user.Plan)
	if err != nil || limits == nil {
		return ""
	}
	// TCP/TLS require a paid flag. Free tier is HTTP-only.
	if (protocol == "tcp" || protocol == "tls") && !limits.AllowTCPTunnels {
		return fmt.Sprintf("%s tunnels require a paid plan — upgrade to Pro to continue", protocol)
	}
	// Concurrent tunnel count cap. -1 = unlimited.
	if !Unlimited(limits.MaxTunnels) && activeCount >= limits.MaxTunnels {
		return fmt.Sprintf("tunnel limit reached (%d/%d on %s plan) — upgrade to add more",
			activeCount, limits.MaxTunnels, user.Plan)
	}
	return ""
}

// GetPlanLimits returns the limits for a given plan, or the conservative
// 'free' fallback if the plan name is unknown.
func (d *DB) GetPlanLimits(ctx context.Context, plan string) (*PlanLimit, error) {
	var pl PlanLimit
	err := d.Pool.QueryRow(ctx,
		`SELECT plan, max_subdomains, max_tunnels, max_rate,
		        max_projects, max_custom_domains, max_databases, max_services, max_crons,
		        max_byoc_servers, max_preview_deploys, max_memory_mb, max_cpus,
		        max_bandwidth_gb, max_build_minutes_monthly, COALESCE(monthly_ai_credits, 20), COALESCE(max_build_memory_mb, 2048),
		        COALESCE(max_db_size_mb, 1024),
		        analytics_retention_days, metrics_retention_days, deploy_log_retention_days, backup_retention_days,
		        allow_previews, allow_release_cmd, allow_health_checks, allow_private_repos,
		        allow_tcp_tunnels, allow_custom_events, allow_live_logs, allow_telegram,
		        COALESCE(allow_advanced_databases, true), COALESCE(allow_db_migration, false),
		        COALESCE(allow_sandboxes, false), COALESCE(max_sandboxes, 0),
		        COALESCE(allow_terminal, false)
		 FROM plan_limits WHERE plan = $1`,
		plan,
	).Scan(
		&pl.Plan, &pl.MaxSubdomains, &pl.MaxTunnels, &pl.MaxRate,
		&pl.MaxProjects, &pl.MaxCustomDomains, &pl.MaxDatabases, &pl.MaxServices, &pl.MaxCrons,
		&pl.MaxBYOCServers, &pl.MaxPreviewDeploys, &pl.MaxMemoryMB, &pl.MaxCPUs,
		&pl.MaxBandwidthGB, &pl.MaxBuildMinutesMonthly, &pl.MonthlyAICredits, &pl.MaxBuildMemoryMB,
		&pl.MaxDBSizeMB,
		&pl.AnalyticsRetentionDays, &pl.MetricsRetentionDays, &pl.DeployLogRetentionDays, &pl.BackupRetentionDays,
		&pl.AllowPreviews, &pl.AllowReleaseCmd, &pl.AllowHealthChecks, &pl.AllowPrivateRepos,
		&pl.AllowTCPTunnels, &pl.AllowCustomEvents, &pl.AllowLiveLogs, &pl.AllowTelegram,
		&pl.AllowAdvancedDatabases, &pl.AllowDBMigration,
		&pl.AllowSandboxes, &pl.MaxSandboxes,
		&pl.AllowTerminal,
	)
	if err == pgx.ErrNoRows {
		// Unknown plan → conservative free defaults so the user still
		// gets *some* access (and we never panic on a missing row).
		return &PlanLimit{
			Plan: "free", MaxSubdomains: 5, MaxTunnels: 5, MaxRate: 100,
			MaxProjects: 3, MaxCustomDomains: 1, MaxDatabases: 2, MaxBYOCServers: 0,
			MaxMemoryMB: 256, MaxCPUs: 0.25, MaxBandwidthGB: 50, MaxBuildMinutesMonthly: 60,
			MonthlyAICredits: 20,
			MaxBuildMemoryMB: 2048, MaxDBSizeMB: 1024,
			AnalyticsRetentionDays: 7, MetricsRetentionDays: 1, DeployLogRetentionDays: 3,
		}, nil
	}
	return &pl, err
}

// CheckSubdomainAvailable checks if a subdomain is available for a user.
// Returns: available (bool), reason (string)
// reservedSystemSubdomains are platform/brand/infra hostnames that regular
// users must never claim — doing so would let them impersonate Deployzy (e.g.
// login.deployzy.com) or shadow a platform host. Admins bypass this so the
// platform itself can use them (e.g. app.deployzy.com for the dashboard).
var reservedSystemSubdomains = map[string]bool{
	"app": true, "apps": true, "admin": true, "administrator": true, "dashboard": true,
	"dash": true, "console": true, "panel": true, "cpanel": true, "portal": true,
	"login": true, "signin": true, "sign-in": true, "signup": true, "sign-up": true,
	"auth": true, "oauth": true, "sso": true, "account": true, "accounts": true,
	"secure": true, "security": true, "billing": true, "pay": true, "payment": true,
	"payments": true, "checkout": true, "invoice": true, "verify": true, "verification": true,
	"api": true, "api2": true, "ws": true, "status": true, "health": true, "texis": true,
	"registry": true, "cdn": true, "assets": true, "static": true, "img": true, "images": true,
	"media": true, "files": true, "download": true, "downloads": true, "mail": true, "email": true,
	"webmail": true, "smtp": true, "imap": true, "pop": true, "pop3": true, "mx": true,
	"ns": true, "ns1": true, "ns2": true, "dns": true, "ftp": true, "sftp": true, "ssh": true,
	"vpn": true, "proxy": true, "gateway": true, "www": true, "www2": true, "web": true,
	"root": true, "support": true, "help": true, "helpdesk": true, "docs": true, "doc": true,
	"documentation": true, "blog": true, "news": true, "store": true, "shop": true,
	"go": true, "my": true, "me": true, "team": true, "teams": true, "internal": true,
	"staging": true, "stage": true, "dev": true, "test": true, "demo": true, "beta": true,
	"alpha": true, "cname": true, "database": true, "db": true, "metrics": true, "grafana": true,
	"prometheus": true, "kibana": true, "deployzy": true, "official": true, "no-reply": true,
	"noreply": true,
}

func (d *DB) CheckSubdomainAvailable(ctx context.Context, subdomain, userID string) (bool, string) {
	sub := strings.ToLower(strings.TrimSpace(subdomain))
	// Platform/brand names (built-in list + admin rules in blocked_names) are
	// reserved — only admins may claim them.
	if rule := d.BlockedRuleFor(ctx, sub); rule != "" {
		var isAdmin bool
		d.Pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE id = $1`, userID).Scan(&isAdmin)
		if !isAdmin {
			d.RecordBlockedAttempt(rule, sub, userID)
			return false, "this subdomain is reserved"
		}
	}
	// Check if subdomain is reserved by someone else
	var ownerID string
	err := d.Pool.QueryRow(ctx,
		`SELECT user_id FROM reserved_subdomains WHERE subdomain = $1`,
		subdomain,
	).Scan(&ownerID)

	if err == nil {
		// Subdomain reserved — check if same user owns it
		if ownerID == userID {
			return true, "" // User owns it
		}
		return false, "subdomain already taken"
	}

	// Check if an existing project already uses this subdomain
	var projectOwnerID string
	err = d.Pool.QueryRow(ctx,
		`SELECT user_id FROM projects WHERE subdomain = $1`,
		subdomain,
	).Scan(&projectOwnerID)

	if err == nil {
		if projectOwnerID == userID {
			return true, "" // User's own project
		}
		return false, "subdomain already taken"
	}

	// Admin bypass — single source of truth is is_admin. Matches the billing
	// package's behaviour so admins never hit plan caps on any dimension.
	var isAdmin bool
	d.Pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE id = $1`, userID).Scan(&isAdmin)
	if isAdmin {
		return true, ""
	}

	// Subdomain is free — check if user has reached their limit
	var count int
	d.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM reserved_subdomains WHERE user_id = $1`,
		userID,
	).Scan(&count)

	// Get user plan
	var plan string
	d.Pool.QueryRow(ctx, `SELECT plan FROM users WHERE id = $1`, userID).Scan(&plan)

	limits, _ := d.GetPlanLimits(ctx, plan)

	// -1 in any plan_limits column means "unlimited" — bail out before the
	// count comparison so admin/enterprise tiers don't get blocked.
	if limits == nil || limits.MaxSubdomains < 0 {
		return true, ""
	}

	if count >= limits.MaxSubdomains {
		return false, fmt.Sprintf("subdomain limit reached (%d/%d for %s plan)", count, limits.MaxSubdomains, plan)
	}

	return true, ""
}

// ReserveSubdomainAuto automatically reserves a subdomain when a user creates a tunnel with it.
func (d *DB) ReserveSubdomainAuto(ctx context.Context, userID, subdomain string) error {
	_, err := d.Pool.Exec(ctx,
		`INSERT INTO reserved_subdomains (user_id, subdomain, auto_reserved)
		 VALUES ($1, $2, true)
		 ON CONFLICT (subdomain) DO NOTHING`,
		userID, subdomain,
	)
	return err
}

// ListUserSubdomains returns all subdomains reserved by a user.
func (d *DB) ListUserSubdomains(ctx context.Context, userID string) ([]ReservedSubdomain, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT id, user_id, subdomain, created_at FROM reserved_subdomains WHERE user_id = $1 ORDER BY created_at`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []ReservedSubdomain
	for rows.Next() {
		var s ReservedSubdomain
		if err := rows.Scan(&s.ID, &s.UserID, &s.Subdomain, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan reserved subdomain: %w", err)
		}
		subs = append(subs, s)
	}
	return subs, rows.Err()
}

// SubdomainProjectUse maps a user's project subdomains to the project using
// each (for the "used by app" badge on the Subdomains page).
type SubdomainProjectUse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (d *DB) ProjectsBySubdomain(ctx context.Context, userID string) (map[string]SubdomainProjectUse, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT subdomain, id::text, name, COALESCE(status, '') FROM projects
		  WHERE user_id = $1 AND parent_project_id IS NULL AND subdomain <> ''`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SubdomainProjectUse{}
	for rows.Next() {
		var sub string
		var p SubdomainProjectUse
		if err := rows.Scan(&sub, &p.ID, &p.Name, &p.Status); err != nil {
			return nil, fmt.Errorf("scan project subdomain: %w", err)
		}
		out[sub] = p
	}
	return out, rows.Err()
}

// ReleaseSubdomain releases a reserved subdomain.
func (d *DB) ReleaseSubdomain(ctx context.Context, userID, subdomain string) error {
	tag, err := d.Pool.Exec(ctx,
		`DELETE FROM reserved_subdomains WHERE user_id = $1 AND subdomain = $2`,
		userID, subdomain,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("subdomain not found or not owned by you")
	}
	return nil
}

// CountUserSubdomains returns how many subdomains a user has reserved.
func (d *DB) CountUserSubdomains(ctx context.Context, userID string) (int, error) {
	var count int
	err := d.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM reserved_subdomains WHERE user_id = $1`,
		userID,
	).Scan(&count)
	return count, err
}

// ListPlanLimits returns every plan row, cheapest tier first, for the admin
// plan editor.
func (d *DB) ListPlanLimits(ctx context.Context) ([]PlanLimit, error) {
	rows, err := d.Pool.Query(ctx, `SELECT plan FROM plan_limits ORDER BY max_memory_mb`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()

	out := make([]PlanLimit, 0, len(names))
	for _, n := range names {
		pl, err := d.GetPlanLimits(ctx, n)
		if err != nil || pl == nil {
			continue
		}
		out = append(out, *pl)
	}
	return out, nil
}

// UpdatePlanLimits writes an edited plan row. -1 means unlimited on any
// numeric field, matching what the limit checker already understands.
func (d *DB) UpdatePlanLimits(ctx context.Context, pl *PlanLimit) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE plan_limits SET
		  max_subdomains = $2, max_tunnels = $3, max_rate = $4,
		  max_projects = $5, max_custom_domains = $6, max_databases = $7,
		  max_services = $8, max_crons = $9, max_byoc_servers = $10,
		  max_preview_deploys = $11, max_memory_mb = $12, max_cpus = $13,
		  max_bandwidth_gb = $14, max_build_minutes_monthly = $15,
		  max_build_memory_mb = $16,
		  analytics_retention_days = $17, metrics_retention_days = $18,
		  deploy_log_retention_days = $19, backup_retention_days = $20,
		  allow_previews = $21, allow_release_cmd = $22, allow_health_checks = $23,
		  allow_private_repos = $24, allow_tcp_tunnels = $25, allow_custom_events = $26,
		  allow_live_logs = $27, allow_telegram = $28, allow_advanced_databases = $29,
		  allow_db_migration = $30, max_db_size_mb = $31, monthly_ai_credits = $32,
		  allow_sandboxes = $33, max_sandboxes = $34, allow_terminal = $35
		WHERE plan = $1`,
		pl.Plan,
		pl.MaxSubdomains, pl.MaxTunnels, pl.MaxRate,
		pl.MaxProjects, pl.MaxCustomDomains, pl.MaxDatabases,
		pl.MaxServices, pl.MaxCrons, pl.MaxBYOCServers,
		pl.MaxPreviewDeploys, pl.MaxMemoryMB, pl.MaxCPUs,
		pl.MaxBandwidthGB, pl.MaxBuildMinutesMonthly,
		pl.MaxBuildMemoryMB,
		pl.AnalyticsRetentionDays, pl.MetricsRetentionDays,
		pl.DeployLogRetentionDays, pl.BackupRetentionDays,
		pl.AllowPreviews, pl.AllowReleaseCmd, pl.AllowHealthChecks,
		pl.AllowPrivateRepos, pl.AllowTCPTunnels, pl.AllowCustomEvents,
		pl.AllowLiveLogs, pl.AllowTelegram, pl.AllowAdvancedDatabases,
		pl.AllowDBMigration, pl.MaxDBSizeMB, pl.MonthlyAICredits,
		pl.AllowSandboxes, pl.MaxSandboxes, pl.AllowTerminal,
	)
	return err
}
