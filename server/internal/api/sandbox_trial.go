package api

import (
	"context"
	"strconv"
	"strings"

	"github.com/serverme/serverme/server/internal/auth"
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

func (s *Server) sandboxTrial(ctx context.Context, u *auth.AuthenticatedUser) sandboxTrialInfo {
	set, _ := s.db.GetSettings(ctx, "sandbox_trial", "sandbox_trial_minutes")
	t := sandboxTrialInfo{Enabled: strings.ToLower(strings.TrimSpace(set["sandbox_trial"])) != "off", MinutesPerDay: 30}
	if n, err := strconv.Atoi(strings.TrimSpace(set["sandbox_trial_minutes"])); err == nil && n >= 0 && n <= 24*60 {
		t.MinutesPerDay = n
	}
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
