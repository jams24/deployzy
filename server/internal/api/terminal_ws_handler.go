package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/creack/pty"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

// termClientMsg is what the browser sends us. Every client→server frame is a
// JSON text message so keystrokes and control (resize) share one channel.
//
//	{"type":"input","data":"ls\n"}
//	{"type":"resize","cols":120,"rows":30}
type termClientMsg struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// handleProjectTerminalWS gives the user an interactive shell inside their
// running container, straight from the dashboard (like Railway's Shell tab).
//
// Wire protocol:
//   - client → server: JSON text frames (termClientMsg above)
//   - server → client: raw container output as BINARY frames; lifecycle
//     notices ({"type":"status"|"error","msg":...}) as JSON TEXT frames.
//
// Auth is via ?token= (browsers can't set Authorization on WS upgrades),
// the same JWT used for REST. Owner-or-admin only.
func (s *Server) handleProjectTerminalWS(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "projectId")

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
	project, _ := s.db.GetProject(r.Context(), projectID)
	if project == nil || (project.UserID != claims.UserID && !isAdmin) {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	if project.ContainerID == "" {
		http.Error(w, "no container running", http.StatusConflict)
		return
	}
	// Same paid gate as live logs (admins exempt). The web shell is a
	// debugging power-tool, so it rides the same feature flag.
	if !isAdmin && !s.isFeatureAllowedForUser(r.Context(), claims.UserID, "live_logs") {
		http.Error(w, "web terminal requires a paid plan", http.StatusPaymentRequired)
		return
	}
	if s.deployer == nil {
		http.Error(w, "deploy engine unavailable", http.StatusServiceUnavailable)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log.Debug().Err(err).Msg("terminal ws upgrade failed")
		return
	}
	defer conn.Close()

	// Detach from r.Context(): a hijacked WebSocket is long-lived, but the API
	// http.Server cancels the request context ~30s in (ReadHeaderTimeout), which
	// was tearing down the terminal (and its shell) mid-session — every shell died
	// at exactly 30s. Real client disconnects are still caught by the socket
	// read/write errors + the keepalive ping; this just stops the request timeout
	// from killing an in-use shell.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd, localPTY := s.deployer.ShellExecCmd(ctx, project)
	s.log.Info().Str("project", projectID).Bool("local_pty", localPTY).Msg("terminal session opening")
	s.pumpTerminal(ctx, cancel, conn, cmd, localPTY, nil)
}

// pumpTerminal wires an interactive shell command to a WebSocket: it opens the
// (local or remote) PTY, streams container output → client, keystrokes/resize
// client → container, and keeps the connection warm. Shared by the project and
// sandbox terminal handlers. It takes over the connection until the shell exits
// or either side drops.
// onKeepAlive, when non-nil, is invoked on every keepalive tick (~40s) while the
// terminal is open. It lets a caller refresh backend liveness — e.g. a sandbox's
// idle clock — so an open, in-use terminal can't be stopped/reaped out from
// under the user (which looked like the shell "going stale").
func (s *Server) pumpTerminal(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, cmd *exec.Cmd, localPTY bool, onKeepAlive func()) {
	var shellIn io.Writer  // where we write the user's keystrokes
	var shellOut io.Reader // where container output comes from
	var ptmx *os.File      // set only in local-PTY mode
	var cleanup func()

	if localPTY {
		p, perr := pty.Start(cmd)
		if perr != nil {
			_ = conn.WriteJSON(map[string]string{"type": "error", "msg": "failed to open shell: " + perr.Error()})
			return
		}
		// Give the shell a sane default window so bash renders a prompt; the
		// client sends a real resize on connect.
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
		// Remote: ssh -tt already allocated a PTY on the host, so stdout
		// carries the merged stream. Pipe stdin/stdout raw.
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

	// Deadlock-breaker: when any path cancels the session, force-close BOTH the
	// socket and the PTY. A goroutine blocked in conn.Write / conn.Read, or in a
	// write to a backed-up PTY, only returns once the underlying fd is closed —
	// cancel() alone can't interrupt a blocking syscall. Without this, a client
	// that stalls mid-output could wedge the output write AND the input→PTY write
	// at the same time, so the handler never returned and the socket was never
	// closed: the terminal showed "connected" but was frozen forever. This closes
	// the fds so both goroutines unblock and the session tears down cleanly.
	go func() {
		<-ctx.Done()
		_ = conn.Close()
		if ptmx != nil {
			_ = ptmx.Close()
		}
		if c, ok := shellIn.(io.Closer); ok {
			_ = c.Close()
		}
	}()

	start := time.Now()
	endReason := "client closed"
	defer func() {
		s.log.Info().Str("reason", endReason).Dur("dur", time.Since(start)).Msg("terminal session ended")
	}()

	_ = conn.WriteJSON(map[string]string{"type": "status", "msg": "connected"})

	// Keep the (Cloudflare-proxied) WebSocket warm from the SERVER side. CF idles
	// a WS out after ~100s with no frames, and the browser THROTTLES its own
	// client-side keepalive timer when the tab is backgrounded. A server ping
	// isn't subject to tab throttling. WriteControl is safe concurrently with the
	// output goroutine's writes.
	go func() {
		t := time.NewTicker(40 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second)); err != nil {
					endReason = "ping failed: " + err.Error()
					cancel()
					return
				}
				// Keep the backend session alive (e.g. reset a sandbox's idle
				// clock) so an open terminal isn't reaped mid-use.
				if onKeepAlive != nil {
					onKeepAlive()
				}
			}
		}
	}()

	// container → client: stream raw output as binary frames. The write deadline
	// is the core fix: a stalled/dead client can no longer block this write
	// forever (which backed up the PTY and froze the whole session) — it errors,
	// cancels, and the deadlock-breaker tears the session down cleanly.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, rerr := shellOut.Read(buf)
			if n > 0 {
				_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
				if werr := conn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					endReason = "output write failed: " + werr.Error()
					cancel()
					return
				}
			}
			if rerr != nil {
				// Shell exited or pipe closed — tell the client and stop.
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				_ = conn.WriteJSON(map[string]string{"type": "status", "msg": "session ended"})
				endReason = "shell exited"
				cancel()
				return
			}
		}
	}()

	// client → container: keystrokes + resize.
	for {
		mt, data, rerr := conn.ReadMessage()
		if rerr != nil {
			if endReason == "client closed" {
				endReason = "read closed: " + rerr.Error()
			}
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
				endReason = "pty write failed: " + werr.Error()
				cancel()
				return
			}
		case "resize":
			if ptmx != nil && msg.Cols > 0 && msg.Rows > 0 {
				_ = pty.Setsize(ptmx, &pty.Winsize{Rows: msg.Rows, Cols: msg.Cols})
			}
			// Remote resize is best-effort skipped; ssh -tt uses a default size.
		}
	}
}
