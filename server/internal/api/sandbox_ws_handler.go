package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"

	"github.com/creack/pty"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

// handleSandboxTerminalWS gives the user an interactive shell inside their
// running sandbox container — the whole point of a sandbox. It mirrors
// handleProjectTerminalWS: ?token= auth (browsers can't set Authorization on a
// WS upgrade), owner-or-admin only, paid-feature gated, exec via the shared
// ShellExecSandboxCmd primitive.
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

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	cmd, localPTY := s.deployer.ShellExecSandboxCmd(ctx, sb)

	var shellIn io.Writer
	var shellOut io.Reader
	var ptmx *os.File
	var cleanup func()

	if localPTY {
		p, perr := pty.Start(cmd)
		if perr != nil {
			_ = conn.WriteJSON(map[string]string{"type": "error", "msg": "failed to open shell: " + perr.Error()})
			return
		}
		_ = pty.Setsize(p, &pty.Winsize{Rows: 30, Cols: 100})
		ptmx = p
		shellIn = p
		shellOut = p
		cleanup = func() {
			_ = ptmx.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		}
	} else {
		sin, e1 := cmd.StdinPipe()
		sout, e2 := cmd.StdoutPipe()
		if e1 != nil || e2 != nil {
			_ = conn.WriteJSON(map[string]string{"type": "error", "msg": "failed to open shell"})
			return
		}
		if serr := cmd.Start(); serr != nil {
			_ = conn.WriteJSON(map[string]string{"type": "error", "msg": "failed to start shell: " + serr.Error()})
			return
		}
		shellIn = sin
		shellOut = sout
		cleanup = func() {
			_ = sin.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		}
	}
	defer cleanup()

	_ = conn.WriteJSON(map[string]string{"type": "status", "msg": "connected"})

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, rerr := shellOut.Read(buf)
			if n > 0 {
				if werr := conn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					cancel()
					return
				}
			}
			if rerr != nil {
				_ = conn.WriteJSON(map[string]string{"type": "status", "msg": "session ended"})
				cancel()
				return
			}
		}
	}()

	for {
		mt, data, rerr := conn.ReadMessage()
		if rerr != nil {
			cancel()
			return
		}
		if mt != websocket.TextMessage {
			continue
		}
		var msg termClientMsg
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "input":
			if _, werr := io.WriteString(shellIn, msg.Data); werr != nil {
				cancel()
				return
			}
		case "resize":
			if ptmx != nil && msg.Cols > 0 && msg.Rows > 0 {
				_ = pty.Setsize(ptmx, &pty.Winsize{Rows: msg.Rows, Cols: msg.Cols})
			}
		}
	}
}
