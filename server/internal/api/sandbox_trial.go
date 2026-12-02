package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
)

// Free sandbox trial for plans without sandboxes. Deliberately tight because
// free tiers get farmed: N minutes a day (default 30), one sandbox, verified
// email, no persistent volume, no public preview links. Admin knobs:
// app_settings sandbox_trial=off, sandbox_trial_minutes=<n>.

type sandboxTrialInfo struct {
	Enabled          bool   `json:"enabled"`
	Eligible         bool   `json:"eligible"`
	Reason           string `json:"reason,omitempty"`
	MinutesPerDay    int    `json:"minutes_per_day"`
	UsedSeconds      int    `json:"used_seconds"`
	RemainingSeconds int    `json:"remaining_seconds"`
}

const trialMinSeconds = 60 // don't start a run with less than a minute left

const (
	settingSandboxTrial        = "sandbox_trial"
	settingSandboxTrialMinutes = "sandbox_trial_minutes"
	defaultTrialMinutes        = 30
	maxTrialMinutes            = 240
)

// trialConfig reads the admin knobs (on unless set to "off"; default 30 min).
func (s *Server) trialConfig(ctx context.Context) (enabled bool, minutes int) {
	set, _ := s.db.GetSettings(ctx, settingSandboxTrial, settingSandboxTrialMinutes)
	enabled, minutes = strings.ToLower(strings.TrimSpace(set[settingSandboxTrial])) != "off", defaultTrialMinutes
	if n, err := strconv.Atoi(strings.TrimSpace(set[settingSandboxTrialMinutes])); err == nil && n >= 0 && n <= maxTrialMinutes {
		minutes = n
	}
	return enabled, minutes
}

func (s *Server) sandboxTrial(ctx context.Context, u *auth.AuthenticatedUser) sandboxTrialInfo {
	enabled, minutes := s.trialConfig(ctx)
	t := sandboxTrialInfo{Enabled: enabled, MinutesPerDay: minutes}
	if !t.Enabled || t.MinutesPerDay == 0 {
		t.Enabled = false
		return t
	}
	if ok, err := s.db.IsEmailVerified(ctx, u.ID); err == nil && !ok {
		t.Reason = "Verify your email to start the free sandbox trial."
		return t
	}
	if s.db.IsUserBlocked(ctx, u.ID) {
		t.Reason = "This account is suspended."
		return t
	}
	used, err := s.db.TrialSecondsUsedToday(ctx, u.ID)
	if err != nil {
		t.Reason = "Couldn't check your trial time, try again in a moment."
		return t
	}
	t.UsedSeconds = used
	t.RemainingSeconds = t.MinutesPerDay*60 - used
	if t.RemainingSeconds < 0 {
		t.RemainingSeconds = 0
	}
	if t.RemainingSeconds < trialMinSeconds {
		t.Reason = "You've used today's " + strconv.Itoa(t.MinutesPerDay) + " free sandbox minutes. They reset at midnight UTC, or upgrade for unlimited sandboxes."
		return t
	}
	t.Eligible = true
	return t
}

// GET /api/v1/admin/sandbox-trial — the trial knobs plus usage.
func (s *Server) handleAdminGetSandboxTrial(w http.ResponseWriter, r *http.Request) {
	enabled, minutes := s.trialConfig(r.Context())
	stats, err := s.db.SandboxTrialStatsFor(r.Context(), minutes*60)
	if err != nil {
		s.log.Warn().Err(err).Msg("admin: sandbox trial stats")
		stats = &db.SandboxTrialStats{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": enabled, "minutes_per_day": minutes, "default_minutes": defaultTrialMinutes,
		"max_minutes": maxTrialMinutes, "stats": stats,
	})
}

// PUT /api/v1/admin/sandbox-trial {enabled, minutes_per_day}. Turning the
// trial off stops running trial sandboxes (reversible: they can be started
// again if it's turned back on). A lower allowance applies from the next start.
func (s *Server) handleAdminSetSandboxTrial(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled       *bool `json:"enabled"`
		MinutesPerDay *int  `json:"minutes_per_day"`
	}
	if err := decodeJSON(r, &body); err != nil || (body.Enabled == nil && body.MinutesPerDay == nil) {
		writeError(w, http.StatusBadRequest, "send enabled and/or minutes_per_day")
		return
	}
	if body.MinutesPerDay != nil {
		n := *body.MinutesPerDay
		if n < 1 || n > maxTrialMinutes {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("minutes_per_day must be 1–%d", maxTrialMinutes))
			return
		}
		if err := s.db.SetSetting(r.Context(), settingSandboxTrialMinutes, strconv.Itoa(n)); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save")
			return
		}
	}
	stopped := 0
	if body.Enabled != nil {
		val := "on"
		if !*body.Enabled {
			val = "off"
		}
		if err := s.db.SetSetting(r.Context(), settingSandboxTrial, val); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save")
			return
		}
		if !*body.Enabled {
			stopped = s.stopRunningTrialSandboxes(r.Context())
		}
	}
	enabled, minutes := s.trialConfig(r.Context())
	if u := auth.GetUser(r); u != nil {
		s.log.Info().Str("admin", u.ID).Bool("enabled", enabled).Int("minutes", minutes).Int("stopped", stopped).Msg("admin: sandbox trial updated")
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "minutes_per_day": minutes, "stopped": stopped})
}

func (s *Server) stopRunningTrialSandboxes(ctx context.Context) int {
	list, err := s.db.ListRunningTrialSandboxes(ctx)
	if err != nil {
		s.log.Warn().Err(err).Msg("list running trial sandboxes")
		return 0
	}
	n := 0
	for _, sb := range list {
		if s.deployer != nil {
			s.deployer.ForgetSandboxIP(sb.ID)
			if err := s.deployer.StopSandbox(ctx, sb); err != nil {
				s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("stop trial sandbox failed")
			}
		}
		if err := s.db.UpdateSandboxStatus(ctx, sb.ID, "stopped", "Stopped: the free sandbox trial has been paused."); err == nil {
			n++
		}
	}
	return n
}
