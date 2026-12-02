package db

import (
	"context"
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
	Match     string    `json:"match"` // exact | contains | prefix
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
