package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/notify"
)

// Admin → Reserved names: the built-in reserved subdomains, admin blocklist
// rules (exact / contains / prefix) to stop impersonation, refused-claim stats,
// and existing projects/tunnels that already break a rule.

var blockedPatternRe = regexp.MustCompile(`^[a-z0-9*][a-z0-9*-]{0,62}$`)
var subdomainRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func (s *Server) handleAdminReservedNames(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if q := strings.TrimSpace(r.URL.Query().Get("search")); q != "" {
		holders, total, err := s.db.FindNameHolders(ctx, q, 200)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "search failed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": holders, "total": total})
		return
	}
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
		writeError(w, http.StatusBadRequest, "use lowercase letters, digits, hyphens and * (max 63)")
		return
	}
	// A '*' makes it a wildcard rule: paypa*, *paypal*, *-login.
	if strings.Contains(p, "*") {
		req.Match = "glob"
	}
	switch req.Match {
	case "exact", "contains", "prefix", "glob":
	default:
		writeError(w, http.StatusBadRequest, "match must be exact, contains, prefix or a * wildcard")
		return
	}
	// A 1–2 letter pattern rule would block half the namespace.
	if req.Match != "exact" && len(db.NormalizeName(strings.ReplaceAll(p, "*", ""))) < 3 {
		writeError(w, http.StatusBadRequest, "pattern rules need at least 3 letters besides *")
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

// handleAdminReclaimName takes a subdomain back from whoever holds it. A
// project is moved to a new subdomain (given, or generated from its name) and
// keeps running; a tunnel reservation is released and its live tunnel cut.
// Optionally the old name is added as an exact block rule, and the owner is
// told in-app and by email.
func (s *Server) handleAdminReclaimName(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Subdomain    string `json:"subdomain"`
		NewSubdomain string `json:"new_subdomain"`
		BlockOld     bool   `json:"block_old"`
		Reason       string `json:"reason"`
		Notify       bool   `json:"notify"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	ctx := r.Context()
	old := strings.ToLower(strings.TrimSpace(req.Subdomain))
	newSub := strings.ToLower(strings.TrimSpace(req.NewSubdomain))
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	if old == "" {
		writeError(w, http.StatusBadRequest, "subdomain required")
		return
	}

	// Does a project hold it? Then it needs somewhere to go.
	var projectName string
	isProject := s.db.Pool.QueryRow(ctx, `SELECT COALESCE(name,'') FROM projects WHERE subdomain = $1`, old).Scan(&projectName) == nil
	if isProject {
		if newSub == "" {
			newSub = s.freshSubdomainFor(ctx, projectName, old)
		}
		if !subdomainRe.MatchString(newSub) {
			writeError(w, http.StatusBadRequest, "new subdomain: lowercase letters, digits and hyphens, 1–63 chars")
			return
		}
		if newSub == old {
			writeError(w, http.StatusBadRequest, "new subdomain must differ from the old one")
			return
		}
		if rule := s.db.BlockedRuleFor(ctx, newSub); rule != "" {
			writeError(w, http.StatusConflict, fmt.Sprintf("the new name is itself blocked by %q", rule))
			return
		}
		if s.db.SubdomainTaken(ctx, newSub) {
			writeError(w, http.StatusConflict, "the new subdomain is already in use")
			return
		}
	} else {
		newSub = ""
	}

	res, err := s.db.ReclaimSubdomain(ctx, old, newSub)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	// Cut any live tunnel still serving the old name.
	for _, t := range s.registry.List() {
		if strings.EqualFold(t.Subdomain, old) {
			s.registry.RemoveByURL(t.URL)
		}
	}

	blocked := false
	if req.BlockOld && s.db.BlockedRuleFor(ctx, old) == "" {
		rr := "Reclaimed from " + res.UserEmail
		if reason != "" {
			rr = reason + " (reclaimed from " + res.UserEmail + ")"
		}
		if err := s.db.AddBlockedName(ctx, db.BlockedName{Pattern: old, Match: "exact", Reason: rr, CreatedBy: auth.GetUser(r).Email}); err == nil {
			blocked = true
		}
	}

	if req.Notify {
		s.notifyNameReclaimed(res, reason)
	}
	s.log.Info().Str("old", old).Str("new", res.NewName).Str("kind", res.Kind).Str("owner", res.UserID).
		Str("admin", auth.GetUser(r).Email).Msg("admin reclaimed subdomain")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res, "blocked_old": blocked,
		"new_url": map[bool]string{true: fmt.Sprintf("https://%s.%s", res.NewName, s.deployer.AppDomain), false: ""}[res.NewName != ""]})
}

// freshSubdomainFor proposes a clean replacement: the project name with any
// blocked fragment removed, else "app", plus a short random id.
func (s *Server) freshSubdomainFor(ctx context.Context, projectName, old string) string {
	base := slugifySubdomain(projectName)
	if base == "" || base == old || s.db.BlockedRuleFor(ctx, base) != "" {
		base = "app"
	}
	for i := 0; i < 12; i++ {
		cand := base + "-" + randSuffix(6)
		if s.db.BlockedRuleFor(ctx, cand) == "" && !s.db.SubdomainTaken(ctx, cand) {
			return cand
		}
	}
	return "app-" + randSuffix(12)
}

func (s *Server) notifyNameReclaimed(res *db.ReclaimResult, reason string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		oldHost := res.OldName + "." + s.deployer.AppDomain
		newHost := ""
		if res.NewName != "" {
			newHost = res.NewName + "." + s.deployer.AppDomain
		}
		link := "/subdomains"
		title := "Tunnel subdomain " + res.OldName + " was released"
		body := "An admin released your reserved subdomain " + oldHost + "."
		if res.Kind == "project" {
			link = "/projects/" + res.ProjectID
			title = "Project address changed"
			body = fmt.Sprintf("%s moved from %s to %s. It keeps running; update links that use the old address.", res.ProjectName, oldHost, newHost)
		}
		if reason != "" {
			body += " Reason: " + reason
		}
		_ = s.db.CreateNotification(ctx, res.UserID, "warning", title, body, link)
		if s.emailSvc != nil && res.UserEmail != "" {
			subject := "Your Deployzy project has a new address"
			if res.Kind == "tunnel" {
				subject = "Your reserved Deployzy subdomain was released"
			}
			if err := s.emailSvc.SendOne(res.UserEmail, subject,
				notify.SubdomainChangedEmail(res.UserName, res.Kind, oldHost, newHost, reason, notify.AppURL+link)); err != nil {
				s.log.Warn().Err(err).Str("user", res.UserID).Msg("reclaim email failed")
			}
		}
	}()
}
