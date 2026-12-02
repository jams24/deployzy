package api

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
)

// Admin → Reserved names: the built-in reserved subdomains, admin blocklist
// rules (exact / contains / prefix) to stop impersonation, refused-claim stats,
// and existing projects/tunnels that already break a rule.

var blockedPatternRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func (s *Server) handleAdminReservedNames(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if q := strings.TrimSpace(r.URL.Query().Get("test")); q != "" {
		rule := s.db.BlockedRuleFor(ctx, q)
		writeJSON(w, http.StatusOK, map[string]any{"name": strings.ToLower(q), "blocked": rule != "", "rule": rule,
			"normalized": db.NormalizeName(q)})
		return
	}
	custom, err := s.db.ListBlockedNames(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load rules")
		return
	}
	stats, err := s.db.BlockedNameStatsFor(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load stats")
		return
	}
	conflicts, err := s.db.BlockedNameConflicts(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to scan conflicts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"system":    db.SystemReservedNames(),
		"custom":    custom,
		"stats":     stats,
		"conflicts": conflicts,
	})
}

func (s *Server) handleAdminAddReservedName(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pattern string `json:"pattern"`
		Match   string `json:"match"`
		Reason  string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	p := strings.ToLower(strings.TrimSpace(req.Pattern))
	if !blockedPatternRe.MatchString(p) {
		writeError(w, http.StatusBadRequest, "use lowercase letters, digits and hyphens (max 63)")
		return
	}
	switch req.Match {
	case "exact", "contains", "prefix":
	default:
		writeError(w, http.StatusBadRequest, "match must be exact, contains or prefix")
		return
	}
	// A 1–2 letter contains/prefix rule would block half the namespace.
	if req.Match != "exact" && len(db.NormalizeName(p)) < 3 {
		writeError(w, http.StatusBadRequest, "contains/prefix rules need at least 3 letters")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	if err := s.db.AddBlockedName(r.Context(), db.BlockedName{Pattern: p, Match: req.Match, Reason: reason, CreatedBy: auth.GetUser(r).Email}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save rule")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteReservedName(w http.ResponseWriter, r *http.Request) {
	ok, err := s.db.DeleteBlockedName(r.Context(), strings.ToLower(chi.URLParam(r, "pattern")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete rule")
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no such rule")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
