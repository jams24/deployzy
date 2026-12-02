package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/deploy"
)

// Sandboxes — on-demand isolated containers with a web shell. Plan-gated,
// hard-capped, auto-reaped. MVP: curated base images, local host only.

const (
	sandboxDefaultMemMB = 512
	sandboxDefaultCPU   = 1.0
)

// handleListSandboxes returns the caller's sandboxes plus the base-image catalog.
func (s *Server) handleListSandboxes(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	list, err := s.db.ListSandboxesForUser(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list sandboxes")
		return
	}
	usage, _ := s.db.SandboxAIUsageTotals(r.Context(), u.ID)
	for _, sb := range list {
		s.withPreview(r.Context(), sb)
		if us, ok := usage[sb.ID]; ok {
			sb.AIUsage = &us
		}
	}
	var trial *sandboxTrialInfo // only for plans without sandboxes
	if !billing.IsFeatureAllowed(r.Context(), s.db, u, "sandboxes") {
		t := s.sandboxTrial(r.Context(), u)
		trial = &t
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trial":     trial,
		"sandboxes": list,
		"images":    deploy.SandboxImages,
	})
}

// handleCreateSandbox provisions a sandbox asynchronously (like standalone DBs):
// insert a 'provisioning' row, return immediately, start the container in a
// goroutine, then flip to 'running' or 'error'.
func (s *Server) handleCreateSandbox(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)

	var req struct {
		Name    string            `json:"name"`
		Image   string            `json:"image"`
		Persist bool              `json:"persist"`
		Env     map[string]string `json:"env"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	image := strings.TrimSpace(req.Image)
	if _, ok := deploy.ResolveSandboxImage(image); !ok {
		writeError(w, http.StatusBadRequest, "unknown base image")
		return
	}
	env := map[string]string{}
	for k, v := range req.Env {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if !deploy.SandboxAgentEnv[k] || len(v) > 400 || strings.ContainsAny(v, "\r\n\x00") {
			writeError(w, http.StatusBadRequest, "unsupported or invalid key: "+k)
			return
		}
		env[k] = v
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = image
	}
	if len(name) > 60 {
		name = name[:60]
	}

	// Plan gate: sandboxes are a paid feature. Free plans get a metered trial.
	var trial *sandboxTrialInfo
	if !billing.IsFeatureAllowed(r.Context(), s.db, u, "sandboxes") {
		t := s.sandboxTrial(r.Context(), u)
		if !t.Enabled {
			writeError(w, http.StatusPaymentRequired,
				"Sandboxes aren't on your plan — upgrade to spin up isolated environments.")
			return
		}
		if !t.Eligible {
			writeError(w, http.StatusPaymentRequired, t.Reason)
			return
		}
		if n, err := s.db.CountLiveTrialSandboxes(r.Context(), u.ID); err != nil || n > 0 {
			writeError(w, http.StatusPaymentRequired,
				"The free trial includes one sandbox at a time — delete your current one first, or upgrade for more.")
			return
		}
		trial = &t
		req.Persist = false // trials never keep a volume
	} else if err := billing.EnsureCanCreate(r.Context(), s.db, u, billing.DimSandbox); err != nil {
		// Per-plan count cap.
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	if s.deployer == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine unavailable")
		return
	}

	expires := time.Now().Add(deploy.DefaultSandboxLifetime)
	if trial != nil {
		expires = time.Now().Add(time.Duration(trial.RemainingSeconds) * time.Second)
	}
	mem := sandboxDefaultMemMB
	if m := deploy.ImageMinMemory(image); m > mem {
		mem = m
	}
	sb, err := s.db.CreateSandbox(r.Context(), u.ID, name, image, mem, sandboxDefaultCPU, req.Persist, expires)
	if err != nil {
		s.log.Error().Err(err).Msg("create sandbox row failed")
		writeError(w, http.StatusInternalServerError, "failed to create sandbox")
		return
	}
	if trial != nil {
		if err := s.db.MarkSandboxTrial(r.Context(), sb.ID, expires); err != nil {
			_ = s.db.DeleteSandbox(r.Context(), sb.ID)
			writeError(w, http.StatusInternalServerError, "failed to create sandbox")
			return
		}
		sb.Trial, sb.Persist = true, false
	}

	// Provision in the background — the image pull can take a while.
	go func(id string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		fresh, gerr := s.db.GetSandbox(ctx, id)
		if gerr != nil || fresh == nil {
			return
		}
		if fresh.Image == "agents" {
			for k, v := range s.sandboxAIEnv(ctx, fresh) {
				env[k] = v // saved keys win over anything typed in
			}
		}
		fresh.Env = env
		cid, cerr := s.deployer.CreateSandbox(ctx, fresh)
		if cerr != nil {
			s.log.Warn().Err(cerr).Str("sandbox", id).Msg("sandbox provision failed")
			_ = s.db.UpdateSandboxStatus(context.Background(), id, "error", cerr.Error())
			return
		}
		if serr := s.db.SetSandboxContainer(context.Background(), id, cid); serr != nil {
			s.log.Warn().Err(serr).Str("sandbox", id).Msg("record sandbox container failed")
		}
		if fresh.Trial && fresh.ExpiresAt != nil {
			if terr := s.db.StartTrialSession(context.Background(), fresh.UserID, id, *fresh.ExpiresAt); terr != nil {
				s.log.Warn().Err(terr).Str("sandbox", id).Msg("start trial session failed")
			}
		}
	}(sb.ID)

	s.withPreview(r.Context(), sb)
	writeJSON(w, http.StatusCreated, map[string]any{"sandbox": sb})
}

// sandboxOwnedByCaller loads a sandbox and enforces owner-or-admin access.
func (s *Server) sandboxOwnedByCaller(w http.ResponseWriter, r *http.Request) *db.Sandbox {
	u := auth.GetUser(r)
	id := chi.URLParam(r, "sandboxId")
	sb, err := s.db.GetSandbox(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup failed")
		return nil
	}
	if sb == nil {
		writeError(w, http.StatusNotFound, "sandbox not found")
		return nil
	}
	if sb.UserID != u.ID {
		if isAdmin, _ := s.db.IsUserAdmin(r.Context(), u.ID); !isAdmin {
			writeError(w, http.StatusNotFound, "sandbox not found")
			return nil
		}
	}
	return sb
}

func (s *Server) handleGetSandbox(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	s.withPreview(r.Context(), sb)
	writeJSON(w, http.StatusOK, map[string]any{"sandbox": sb})
}

func (s *Server) handleStopSandbox(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	if s.deployer != nil {
		s.deployer.ForgetSandboxIP(sb.ID)
		if err := s.deployer.StopSandbox(r.Context(), sb); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("stop sandbox failed")
		}
	}
	if err := s.db.UpdateSandboxStatus(r.Context(), sb.ID, "stopped", ""); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stop sandbox")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (s *Server) handleStartSandbox(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	// Restarting is gated like creating: a plan without sandboxes can't bring a
	// stopped one back — except a trial sandbox with trial minutes left today.
	// (Running over the cap is caught by the reaper.)
	var trialEnds *time.Time
	if u := auth.GetUser(r); u.ID == sb.UserID {
		if !billing.IsFeatureAllowed(r.Context(), s.db, u, "sandboxes") {
			if !sb.Trial {
				writeError(w, http.StatusPaymentRequired,
					"Sandboxes aren't on your plan — upgrade to start this sandbox again.")
				return
			}
			t := s.sandboxTrial(r.Context(), u)
			if !t.Enabled || !t.Eligible {
				msg := t.Reason
				if msg == "" {
					msg = "The free sandbox trial is off right now — upgrade to keep using sandboxes."
				}
				writeError(w, http.StatusPaymentRequired, msg)
				return
			}
			end := time.Now().Add(time.Duration(t.RemainingSeconds) * time.Second)
			trialEnds = &end
		} else if sb.Trial {
			// Upgraded since: it's a normal sandbox now.
			end := time.Now().Add(deploy.DefaultSandboxLifetime)
			_ = s.db.SetSandboxExpiry(r.Context(), sb.ID, end)
		}
	}
	if s.deployer == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine unavailable")
		return
	}
	s.deployer.ForgetSandboxIP(sb.ID)
	if err := s.deployer.StartSandbox(r.Context(), sb); err != nil {
		writeError(w, http.StatusBadGateway, "failed to start sandbox: "+err.Error())
		return
	}
	// Starting resets the idle clock and extends the hard lifetime.
	_ = s.db.SetSandboxContainer(r.Context(), sb.ID, derefStr(sb.ContainerID))
	if trialEnds != nil {
		_ = s.db.SetSandboxExpiry(r.Context(), sb.ID, *trialEnds)
		if err := s.db.StartTrialSession(r.Context(), sb.UserID, sb.ID, *trialEnds); err != nil {
			s.log.Warn().Err(err).Str("sandbox", sb.ID).Msg("start trial session failed")
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "running"})
}

func (s *Server) handleDeleteSandbox(w http.ResponseWriter, r *http.Request) {
	sb := s.sandboxOwnedByCaller(w, r)
	if sb == nil {
		return
	}
	_ = s.db.UpdateSandboxStatus(r.Context(), sb.ID, "deleting", "")
	go func(id string) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if s.deployer != nil {
			if err := s.deployer.DeleteSandbox(ctx, sb); err != nil {
				s.log.Warn().Err(err).Str("sandbox", id).Msg("delete sandbox container failed")
			}
		}
		if err := s.db.DeleteSandbox(context.Background(), id); err != nil {
			s.log.Warn().Err(err).Str("sandbox", id).Msg("delete sandbox row failed")
		}
	}(sb.ID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleting"})
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// handleAdminListSandboxes lists every sandbox on the platform with its owner.
// Admins stop/delete through the normal sandbox routes (owner-or-admin).
func (s *Server) handleAdminListSandboxes(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListAllSandboxesAdmin(r.Context())
	if err != nil {
		s.log.Error().Err(err).Msg("admin: list sandboxes")
		writeError(w, http.StatusInternalServerError, "failed to list sandboxes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": list})
}
