package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/deploy"
)

// handleAdminListPlans returns every plan_limits row for the plan editor.
// handlePublicPlans returns the display plan tiers (everything except the admin
// row) so the pricing UI can render live from plan_limits. No auth — pricing is
// public. Only limits/flags are exposed; nothing sensitive lives on this table.
func (s *Server) handlePublicPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.db.ListPlanLimits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load plans")
		return
	}
	out := make([]interface{}, 0, len(plans))
	for _, p := range plans {
		if p.Plan == "admin" {
			continue
		}
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAdminListPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.db.ListPlanLimits(r.Context())
	if err != nil {
		s.log.Error().Err(err).Msg("admin: list plan limits")
		writeError(w, http.StatusInternalServerError, "failed to load plans")
		return
	}
	writeJSON(w, http.StatusOK, plans)
}

// handleAdminUpdatePlan edits a single plan's limits. Every numeric field
// accepts -1 for unlimited, matching the convention the limit checker already
// uses. Changes take effect on the next check — no restart, no redeploy.
func (s *Server) handleAdminUpdatePlan(w http.ResponseWriter, r *http.Request) {
	plan := chi.URLParam(r, "plan")
	if plan == "" {
		writeError(w, http.StatusBadRequest, "plan required")
		return
	}
	// The admin row is the unlimited escape hatch used by the limit checker;
	// letting it be edited to finite values would silently cap admins.
	if plan == "admin" {
		writeError(w, http.StatusForbidden, "the admin plan is unlimited by design and cannot be edited")
		return
	}

	var pl db.PlanLimit
	if err := json.NewDecoder(r.Body).Decode(&pl); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pl.Plan = plan

	if err := s.db.UpdatePlanLimits(r.Context(), &pl); err != nil {
		s.log.Error().Err(err).Str("plan", plan).Msg("admin: update plan limits")
		writeError(w, http.StatusInternalServerError, "failed to update plan: "+err.Error())
		return
	}
	s.log.Info().Str("plan", plan).Msg("plan limits updated by admin")

	// Apply sandbox changes now rather than on the next reaper sweep.
	if s.deployer != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if n := deploy.StopPlanRevokedSandboxes(ctx, s.db, s.deployer, s.log); n > 0 {
				s.log.Info().Int("count", n).Str("plan", plan).Msg("stopped sandboxes after plan change")
			}
		}()
	}

	updated, _ := s.db.GetPlanLimits(r.Context(), plan)
	writeJSON(w, http.StatusOK, updated)
}
