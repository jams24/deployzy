package deploy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
	"github.com/serverme/serverme/server/internal/db"
)

// SettingEnforceProjectLimits is the app_settings switch for stopping projects
// beyond a plan's cap. Admin → Plans toggles it.
const SettingEnforceProjectLimits = "enforce_project_limits"

// ErrProjectLimit is returned by Deploy when the owner already has as many
// running projects as their plan allows.
var ErrProjectLimit = errors.New("plan project limit reached")

// ProjectLimitsEnforced reports whether the rollout switch is on.
func ProjectLimitsEnforced(ctx context.Context, database *db.DB) bool {
	v, _ := database.GetSetting(ctx, SettingEnforceProjectLimits)
	return v == "true"
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// checkProjectLimit blocks a deploy that would put the owner over their plan's
// running-project cap. Previews and admins are exempt. Returns a user-facing
// message when blocked.
func (e *Engine) checkProjectLimit(ctx context.Context, project *db.Project) (string, bool) {
	if project.ParentProjectID != nil || project.UserID == "" || !ProjectLimitsEnforced(ctx, e.db) {
		return "", true
	}
	if ok, _ := e.db.IsUserAdmin(ctx, project.UserID); ok {
		return "", true
	}
	u, err := e.db.GetUserByID(ctx, project.UserID)
	if err != nil || u == nil {
		return "", true
	}
	l, err := e.db.GetPlanLimits(ctx, u.Plan)
	if err != nil || l == nil || db.Unlimited(l.MaxProjects) {
		return "", true
	}
	others, err := e.db.CountOtherActiveProjects(ctx, project.UserID, project.ID)
	if err != nil {
		e.log.Warn().Err(err).Str("project", project.ID).Msg("project limit check failed; allowing deploy")
		return "", true
	}
	if others < l.MaxProjects {
		return "", true
	}
	return fmt.Sprintf("Your %s plan includes %s running at a time, and you already have %d running. "+
		"Stop another project or upgrade your plan to deploy this one.",
		u.Plan, plural(l.MaxProjects, "project"), others), false
}

// EnforceProjectLimits stops every running project beyond its owner's plan cap
// (keeping their most recently deployed ones) and notifies the owner. No-op
// while the switch is off. Returns how many projects were stopped.
func EnforceProjectLimits(ctx context.Context, database *db.DB, engine *Engine, log zerolog.Logger) int {
	if engine == nil || !ProjectLimitsEnforced(ctx, database) {
		return 0
	}
	over, err := database.ListOverCapProjects(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("list over-cap projects failed")
		return 0
	}
	stopped := 0
	for i := range over {
		oc := over[i]
		p, err := database.GetProject(ctx, oc.ID)
		if err != nil || p == nil {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = engine.Stop(pctx, p)
		cancel()
		if err != nil {
			log.Warn().Err(err).Str("project", p.ID).Msg("stop over-cap project failed")
			continue
		}
		stopped++
		engine.logMsg(ctx, p.ID, fmt.Sprintf("Stopped: your %s plan includes %s running at a time.",
			oc.OwnerPlan, plural(oc.Cap, "project")), "deploy")
		_ = database.CreateNotification(context.Background(), p.UserID, "warning",
			fmt.Sprintf("%s was stopped — plan limit", p.Name),
			fmt.Sprintf("Your %s plan includes %s running at a time, so %s was stopped. "+
				"Upgrade your plan, or stop another project and redeploy this one.",
				oc.OwnerPlan, plural(oc.Cap, "project"), p.Name),
			"/billing")
		log.Info().Str("project", p.ID).Str("name", p.Name).Str("user", p.UserID).
			Str("plan", oc.OwnerPlan).Int("cap", oc.Cap).Msg("stopped project over plan cap")
	}
	return stopped
}

// ProjectLimitEnforcer runs EnforceProjectLimits periodically so downgrades
// and plan edits take effect without an admin action.
type ProjectLimitEnforcer struct {
	db     *db.DB
	engine *Engine
	log    zerolog.Logger
}

func NewProjectLimitEnforcer(database *db.DB, engine *Engine, log zerolog.Logger) *ProjectLimitEnforcer {
	return &ProjectLimitEnforcer{db: database, engine: engine, log: log.With().Str("component", "project_limits").Logger()}
}

func (p *ProjectLimitEnforcer) Start(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n := EnforceProjectLimits(ctx, p.db, p.engine, p.log); n > 0 {
				p.log.Info().Int("count", n).Msg("stopped projects over plan cap")
			}
		}
	}
}
