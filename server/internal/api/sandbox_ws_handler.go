package api

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// handleSandboxTerminalWS gives the user an interactive shell inside their
// running sandbox container — the whole point of a sandbox. It mirrors
// handleProjectTerminalWS: ?token= auth (browsers can't set Authorization on a
// WS upgrade), owner-or-admin only, paid-feature gated, then hands off to the
// shared pumpTerminal (which includes the server-side keepalive ping).
func (s *Server) handleSandboxTerminalWS(w http.ResponseWriter, r *http.Request) {
	sandboxID := chi.URLParam(r, "sandboxId")

	tok := r.URL.Query().Get("token")
	if tok == "" {
		http.Error(w, "token required", http.StatusUnauthorized)
		return
	}
	claims, err := s.jwt.Validate(tok)
	if err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}

	isAdmin, _ := s.db.IsUserAdmin(r.Context(), claims.UserID)
	sb, _ := s.db.GetSandbox(r.Context(), sandboxID)
	if sb == nil || (sb.UserID != claims.UserID && !isAdmin) {
		http.Error(w, "sandbox not found", http.StatusNotFound)
		return
	}
	if sb.Status != "running" {
		http.Error(w, "sandbox is not running", http.StatusConflict)
		return
	}
	if !isAdmin && !s.isFeatureAllowedForUser(r.Context(), claims.UserID, "sandboxes") {
		http.Error(w, "sandboxes require a paid plan", http.StatusPaymentRequired)
		return
	}
	if s.deployer == nil {
		http.Error(w, "deploy engine unavailable", http.StatusServiceUnavailable)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log.Debug().Err(err).Msg("sandbox terminal ws upgrade failed")
		return
	}
	defer conn.Close()

	// Opening a shell counts as activity, so the idle reaper's clock resets.
	_ = s.db.TouchSandbox(r.Context(), sb.ID)

	// Detach from r.Context(): a hijacked WebSocket is long-lived, but the API
	// http.Server cancels the request context ~30s in (ReadHeaderTimeout), which
	// was tearing down the terminal (and its docker exec) mid-session — every
	// shell died at exactly 30s. Real client disconnects are still caught by the
	// socket read/write errors + the keepalive ping; this just stops the request
	// timeout from killing an in-use shell.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd, localPTY := s.deployer.ShellExecSandboxCmd(ctx, sb)
	s.log.Info().Str("sandbox", sb.ID).Msg("sandbox terminal session opening")
	// Keep the sandbox's idle clock fresh for as long as the terminal is open,
	// so the reaper can't stop it mid-session (which froze the shell). Fires on
	// each ~40s keepalive tick; a detached context so it survives request cancel.
	sbID := sb.ID
	s.pumpTerminal(ctx, cancel, conn, cmd, localPTY, func() {
		tctx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = s.db.TouchSandbox(tctx, sbID)
	})
}
