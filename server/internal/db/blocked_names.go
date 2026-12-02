package db

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Subdomain impersonation guard: the built-in reservedSystemSubdomains plus
// admin-managed rules in blocked_names (exact / contains / prefix). Rules are
// cached in memory and reloaded every minute or right after an admin change.

type BlockedName struct {
	Pattern   string    `json:"pattern"`
	Match     string    `json:"match"` // exact | contains | prefix | glob
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	blockedMu     sync.RWMutex
	blockedRules  []BlockedName
	blockedLoaded time.Time
)

// lookalikes maps digits commonly swapped for letters in phishing names.
var lookalikes = strings.NewReplacer("0", "o", "1", "l", "3", "e", "4", "a", "5", "s", "7", "t", "-", "", "_", "", ".", "")

// NormalizeName is the form contains/prefix rules compare against.
func NormalizeName(s string) string {
	return lookalikes.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// SystemReservedNames lists the built-in reserved names, sorted.
func SystemReservedNames() []string {
	out := make([]string, 0, len(reservedSystemSubdomains))
	for k := range reservedSystemSubdomains {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (d *DB) loadBlockedRules(ctx context.Context, force bool) []BlockedName {
	blockedMu.RLock()
	fresh := time.Since(blockedLoaded) < time.Minute
	rules := blockedRules
	blockedMu.RUnlock()
	if fresh && !force {
		return rules
	}
	list, err := d.ListBlockedNames(ctx)
	if err != nil {
		return rules // keep the last good copy
	}
	blockedMu.Lock()
	blockedRules, blockedLoaded = list, time.Now()
	blockedMu.Unlock()
	return list
}

// MatchBlockedRule returns the rule a subdomain hits ("" = allowed): the
// built-in reserved list first, then admin rules.
func MatchBlockedRule(sub string, rules []BlockedName) string {
	sub = strings.ToLower(strings.TrimSpace(sub))
	if reservedSystemSubdomains[sub] {
		return sub
	}
	norm := NormalizeName(sub)
	for _, r := range rules {
		switch r.Match {
		case "exact":
			if sub == r.Pattern {
				return r.Pattern
			}
		case "prefix":
			if p := NormalizeName(r.Pattern); p != "" && strings.HasPrefix(norm, p) {
				return r.Pattern
			}
		case "contains":
			if p := NormalizeName(r.Pattern); p != "" && strings.Contains(norm, p) {
				return r.Pattern
			}
		case "glob":
			if GlobMatch(r.Pattern, sub) {
				return r.Pattern
			}
		}
	}
	return ""
}

// BlockedRuleFor is MatchBlockedRule with the cached admin rules.
func (d *DB) BlockedRuleFor(ctx context.Context, sub string) string {
	return MatchBlockedRule(sub, d.loadBlockedRules(ctx, false))
}

func (d *DB) ListBlockedNames(ctx context.Context) ([]BlockedName, error) {
	rows, err := d.Pool.Query(ctx, `SELECT pattern, match, reason, created_by, created_at FROM blocked_names ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlockedName{}
	for rows.Next() {
		var b BlockedName
		if err := rows.Scan(&b.Pattern, &b.Match, &b.Reason, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (d *DB) AddBlockedName(ctx context.Context, b BlockedName) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO blocked_names (pattern, match, reason, created_by) VALUES ($1,$2,$3,$4)
		ON CONFLICT (pattern) DO UPDATE SET match = EXCLUDED.match, reason = EXCLUDED.reason`,
		b.Pattern, b.Match, b.Reason, b.CreatedBy)
	d.loadBlockedRules(ctx, true)
	return err
}

func (d *DB) DeleteBlockedName(ctx context.Context, pattern string) (bool, error) {
	tag, err := d.Pool.Exec(ctx, `DELETE FROM blocked_names WHERE pattern = $1`, pattern)
	d.loadBlockedRules(ctx, true)
	return tag.RowsAffected() > 0, err
}

// RecordBlockedAttempt logs a refused claim (best effort, never blocks).
func (d *DB) RecordBlockedAttempt(rule, attempt, userID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = d.Pool.Exec(ctx, `INSERT INTO blocked_name_events (rule, attempt, user_id) VALUES ($1,$2,$3)`, rule, attempt, userID)
	}()
}

type BlockedNameStats struct {
	Total     int64            `json:"total"`
	Last24h   int64            `json:"last_24h"`
	Last7d    int64            `json:"last_7d"`
	ByRule    map[string]int64 `json:"by_rule"`
	TopRules  []RuleCount      `json:"top_rules"`
	Recent    []BlockedAttempt `json:"recent"`
}

type RuleCount struct {
	Rule  string `json:"rule"`
	Count int64  `json:"count"`
}

type BlockedAttempt struct {
	Rule      string    `json:"rule"`
	Attempt   string    `json:"attempt"`
	UserEmail string    `json:"user_email"`
	CreatedAt time.Time `json:"created_at"`
}

func (d *DB) BlockedNameStatsFor(ctx context.Context) (*BlockedNameStats, error) {
	st := &BlockedNameStats{ByRule: map[string]int64{}, TopRules: []RuleCount{}, Recent: []BlockedAttempt{}}
	if err := d.Pool.QueryRow(ctx, `SELECT COUNT(*),
		COUNT(*) FILTER (WHERE created_at > now() - interval '24 hours'),
		COUNT(*) FILTER (WHERE created_at > now() - interval '7 days')
		FROM blocked_name_events`).Scan(&st.Total, &st.Last24h, &st.Last7d); err != nil {
		return nil, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT rule, COUNT(*) FROM blocked_name_events GROUP BY rule ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rc RuleCount
		if err := rows.Scan(&rc.Rule, &rc.Count); err != nil {
			rows.Close()
			return nil, err
		}
		st.ByRule[rc.Rule] = rc.Count
		if len(st.TopRules) < 8 {
			st.TopRules = append(st.TopRules, rc)
		}
	}
	rows.Close()
	rows, err = d.Pool.Query(ctx, `SELECT e.rule, e.attempt, COALESCE(u.email, ''), e.created_at
		FROM blocked_name_events e LEFT JOIN users u ON u.id::text = e.user_id
		ORDER BY e.created_at DESC LIMIT 25`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a BlockedAttempt
		if err := rows.Scan(&a.Rule, &a.Attempt, &a.UserEmail, &a.CreatedAt); err != nil {
			return nil, err
		}
		st.Recent = append(st.Recent, a)
	}
	return st, rows.Err()
}

// NameConflict is an existing project or tunnel reservation (owned by a
// non-admin) whose subdomain breaks a rule — usually it predates the rule.
type NameConflict struct {
	Subdomain string `json:"subdomain"`
	Kind      string `json:"kind"` // project | tunnel
	Rule      string `json:"rule"`
	UserEmail string `json:"user_email"`
	Status    string `json:"status"`
}

func (d *DB) BlockedNameConflicts(ctx context.Context) ([]NameConflict, error) {
	rules := d.loadBlockedRules(ctx, false)
	out := []NameConflict{}
	rows, err := d.Pool.Query(ctx, `
		SELECT p.subdomain, 'project', COALESCE(u.email,''), COALESCE(p.status,'')
		  FROM projects p JOIN users u ON u.id = p.user_id
		 WHERE NOT COALESCE(u.is_admin, false) AND COALESCE(p.subdomain,'') <> ''
		UNION ALL
		SELECT r.subdomain, 'tunnel', COALESCE(u.email,''), ''
		  FROM reserved_subdomains r JOIN users u ON u.id = r.user_id
		 WHERE NOT COALESCE(u.is_admin, false)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c NameConflict
		if err := rows.Scan(&c.Subdomain, &c.Kind, &c.UserEmail, &c.Status); err != nil {
			return nil, err
		}
		if c.Rule = MatchBlockedRule(c.Subdomain, rules); c.Rule != "" {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

// GlobMatch matches a wildcard pattern ("paypa*", "*paypal*", "*-login",
// "deployzy*") against a subdomain. Both sides are normalised segment by
// segment, so look-alikes and hyphens don't slip through. A pattern without
// '*' is an exact match.
func GlobMatch(pattern, sub string) bool {
	re := globRegexp(pattern)
	return re != nil && re.MatchString(NormalizeName(sub))
}

var (
	globMu    sync.Mutex
	globCache = map[string]*regexp.Regexp{}
)

func globRegexp(pattern string) *regexp.Regexp {
	globMu.Lock()
	defer globMu.Unlock()
	if re, ok := globCache[pattern]; ok {
		return re
	}
	parts := strings.Split(strings.ToLower(pattern), "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(NormalizeName(p))
	}
	re, err := regexp.Compile("^" + strings.Join(parts, ".*") + "$")
	if err != nil {
		return nil
	}
	if len(globCache) > 500 {
		globCache = map[string]*regexp.Regexp{}
	}
	globCache[pattern] = re
	return re
}

// NameHolder is an existing project or tunnel reservation using a subdomain.
type NameHolder struct {
	Subdomain   string `json:"subdomain"`
	Kind        string `json:"kind"` // project | tunnel
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	UserID      string `json:"user_id"`
	UserEmail   string `json:"user_email"`
	IsAdmin     bool   `json:"is_admin"`
	Status      string `json:"status"`
	Rule        string `json:"rule,omitempty"`
}

// allNameHolders lists every project subdomain plus tunnel reservations that
// aren't just the shadow row of the owner's own project.
func (d *DB) allNameHolders(ctx context.Context) ([]NameHolder, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT p.subdomain, 'project', p.id::text, COALESCE(p.name,''), u.id::text, COALESCE(u.email,''), COALESCE(u.is_admin,false), COALESCE(p.status,'')
		  FROM projects p JOIN users u ON u.id = p.user_id
		 WHERE COALESCE(p.subdomain,'') <> ''
		UNION ALL
		SELECT r.subdomain, 'tunnel', '', '', u.id::text, COALESCE(u.email,''), COALESCE(u.is_admin,false), ''
		  FROM reserved_subdomains r JOIN users u ON u.id = r.user_id
		 WHERE NOT EXISTS (SELECT 1 FROM projects p WHERE p.subdomain = r.subdomain AND p.user_id = r.user_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NameHolder{}
	for rows.Next() {
		var h NameHolder
		if err := rows.Scan(&h.Subdomain, &h.Kind, &h.ProjectID, &h.ProjectName, &h.UserID, &h.UserEmail, &h.IsAdmin, &h.Status); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// FindNameHolders searches existing subdomains: a wildcard pattern
// ("paypa*") or, without '*', a look-alike-insensitive substring.
func (d *DB) FindNameHolders(ctx context.Context, pattern string, limit int) ([]NameHolder, int, error) {
	all, err := d.allNameHolders(ctx)
	if err != nil {
		return nil, 0, err
	}
	rules := d.loadBlockedRules(ctx, false)
	q := strings.ToLower(strings.TrimSpace(pattern))
	nq := NormalizeName(q)
	out := []NameHolder{}
	total := 0
	for _, h := range all {
		ok := false
		if strings.Contains(q, "*") {
			ok = GlobMatch(q, h.Subdomain)
		} else {
			ok = nq != "" && strings.Contains(NormalizeName(h.Subdomain), nq)
		}
		if !ok {
			continue
		}
		total++
		if len(out) < limit {
			h.Rule = MatchBlockedRule(h.Subdomain, rules)
			out = append(out, h)
		}
	}
	return out, total, nil
}

// SubdomainTaken reports whether any project, tunnel reservation or
// multi-service route already uses sub.
func (d *DB) SubdomainTaken(ctx context.Context, sub string) bool {
	var n int
	_ = d.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM projects WHERE subdomain = $1) +
		(SELECT count(*) FROM reserved_subdomains WHERE subdomain = $1) +
		(SELECT count(*) FROM service_routes WHERE subdomain = $1)`, sub).Scan(&n)
	return n > 0
}

type ReclaimResult struct {
	Kind        string `json:"kind"`
	OldName     string `json:"old"`
	NewName     string `json:"new,omitempty"`
	UserID      string `json:"user_id"`
	UserEmail   string `json:"user_email"`
	UserName    string `json:"-"`
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
}

// ReclaimSubdomain takes `old` away from whoever holds it. A project moves to
// newSub (its service routes and tunnel reservation follow) and keeps
// running; a bare tunnel reservation is released. One transaction.
func (d *DB) ReclaimSubdomain(ctx context.Context, old, newSub string) (*ReclaimResult, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	res := &ReclaimResult{OldName: old}
	err = tx.QueryRow(ctx, `SELECT p.id::text, COALESCE(p.name,''), u.id::text, COALESCE(u.email,''), COALESCE(u.name,'')
		FROM projects p JOIN users u ON u.id = p.user_id WHERE p.subdomain = $1 FOR UPDATE OF p`, old).
		Scan(&res.ProjectID, &res.ProjectName, &res.UserID, &res.UserEmail, &res.UserName)
	if err == nil {
		if newSub == "" {
			return nil, errString("a project needs a new subdomain")
		}
		res.Kind, res.NewName = "project", newSub
		if _, err := tx.Exec(ctx, `UPDATE projects SET subdomain = $1, updated_at = now() WHERE id = $2`, newSub, res.ProjectID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE service_routes SET subdomain = $1 || substr(subdomain, $2)
			WHERE project_id::text = $3 AND subdomain LIKE $4`, newSub, len(old)+1, res.ProjectID, old+"-%"); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE reserved_subdomains SET subdomain = $1 WHERE subdomain = $2 AND user_id::text = $3`, newSub, old, res.UserID); err != nil {
			return nil, err
		}
	} else {
		err = tx.QueryRow(ctx, `SELECT u.id::text, COALESCE(u.email,''), COALESCE(u.name,'')
			FROM reserved_subdomains r JOIN users u ON u.id = r.user_id WHERE r.subdomain = $1`, old).
			Scan(&res.UserID, &res.UserEmail, &res.UserName)
		if err != nil {
			return nil, errString("nothing uses that subdomain")
		}
		res.Kind = "tunnel"
	}
	// Any other reservation of the old name (another user's tunnel) goes too.
	if _, err := tx.Exec(ctx, `DELETE FROM reserved_subdomains WHERE subdomain = $1`, old); err != nil {
		return nil, err
	}
	return res, tx.Commit(ctx)
}

type errString string

func (e errString) Error() string { return string(e) }
