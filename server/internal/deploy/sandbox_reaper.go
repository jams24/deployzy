package deploy

import (
	"context"
	"time"

	"github.com/rs/zerolog"
	"github.com/serverme/serverme/server/internal/db"
)

// SandboxReaper keeps sandboxes from becoming free compute for abuse. Every few
// minutes it:
//   - fails rows stuck 'provisioning' (a restart killed their run goroutine),
//   - STOPS running sandboxes that are idle (no shell activity) or past their
//     hard max lifetime,
//   - DELETES sandboxes that have sat 'stopped' long enough (frees disk).
type SandboxReaper struct {
	db     *db.DB
	engine *Engine
	log    zerolog.Logger
}

const (
	sandboxIdleAfter   = 45 * time.Minute // stop a running box after this with no shell activity
	sandboxDeleteAfter = 48 * time.Hour   // delete a stopped box untouched this long
	sandboxReapEvery   = 1 * time.Minute  // also enforces free-trial stop times
)

func NewSandboxReaper(database *db.DB, engine *Engine, log zerolog.Logger) *SandboxReaper {
	return &SandboxReaper{
		db:     database,
		engine: engine,
		log:    log.With().Str("component", "sandbox_reaper").Logger(),
	}
}

func (s *SandboxReaper) Start(ctx context.Context) {
	s.log.Info().Msg("sandbox reaper started")
	ticker := time.NewTicker(sandboxReapEvery)
	defer ticker.Stop()
	s.sweep(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweep(ctx)
		}
	}
}

func (s *SandboxReaper) sweep(ctx context.Context) {
	if s.engine == nil {
		return
	}

	// Rescue rows orphaned mid-provision by a restart (15 min is well past any
	// real image pull).
	if n, err := s.db.FailStaleProvisioningSandboxes(ctx, 15*time.Minute); err != nil {
		s.log.Warn().Err(err).Msg("fail-stale-provisioning sweep failed")
	} else if n > 0 {
		s.log.Info().Int64("count", n).Msg("failed stale provisioning sandboxes")
	}

	// Stop sandboxes the owner's plan no longer covers (sandboxes switched off
	// for the plan, the cap lowered, or the user downgraded).
	StopPlanRevokedSandboxes(ctx, s.db, s.engine, s.log)

	// Stop idle / expired running sandboxes.
	idleCutoff := time.Now().Add(-sandboxIdleAfter)
	reapable, err := s.db.ListReapableSandboxes(ctx, idleCutoff)
	if err != nil {
		s.log.Warn().Err(err).Msg("list reapable sandboxes failed")
	}
	for _, sb := range reapable {
		if err := s.engine.StopSandbox(ctx, sb); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("stop idle sandbox failed")
		}
		msg := ""
		if sb.Trial && sb.ExpiresAt != nil && sb.ExpiresAt.Before(time.Now()) {
			msg = "Stopped: today's free trial minutes are used up. They reset at midnight UTC — or upgrade for unlimited sandboxes."
		}
		if err := s.db.UpdateSandboxStatus(ctx, sb.ID, "stopped", msg); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("mark sandbox stopped failed")
		} else {
			s.log.Info().Str("sandbox", sb.ID).Str("user", sb.UserID).Msg("reaped idle/expired sandbox")
		}
	}

	// Delete long-stopped sandboxes (container + volume + row).
	stale, err := s.db.ListStaleStoppedSandboxes(ctx, time.Now().Add(-sandboxDeleteAfter))
	if err != nil {
		s.log.Warn().Err(err).Msg("list stale stopped sandboxes failed")
	}
	for _, sb := range stale {
		if err := s.engine.DeleteSandbox(ctx, sb); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("delete stale sandbox container failed")
		}
		if err := s.db.DeleteSandbox(ctx, sb.ID); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("delete stale sandbox row failed")
		} else {
			s.log.Info().Str("sandbox", sb.ID).Msg("deleted long-stopped sandbox")
		}
	}
}

// StopPlanRevokedSandboxes stops every running sandbox whose owner's plan no
// longer allows it. Called by the reaper each sweep and right after an admin
// edits a plan, so switching sandboxes off takes effect immediately.
func StopPlanRevokedSandboxes(ctx context.Context, database *db.DB, engine *Engine, log zerolog.Logger) int {
	if engine == nil {
		return 0
	}
	revoked, err := database.ListPlanRevokedSandboxes(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("list plan-revoked sandboxes failed")
		return 0
	}
	stopped := 0
	for _, sb := range revoked {
		if err := engine.StopSandbox(ctx, sb); err != nil {
			log.Warn().Err(err).Str("sandbox", sb.ID).Msg("stop plan-revoked sandbox failed")
		}
		if err := database.UpdateSandboxStatus(ctx, sb.ID, "stopped", "Stopped: sandboxes are not included in your current plan."); err != nil {
			log.Warn().Err(err).Str("sandbox", sb.ID).Msg("mark plan-revoked sandbox stopped failed")
			continue
		}
		stopped++
		log.Info().Str("sandbox", sb.ID).Str("user", sb.UserID).Msg("stopped sandbox: no longer on owner's plan")
	}
	return stopped
}
