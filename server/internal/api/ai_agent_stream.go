package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	"github.com/serverme/serverme/server/internal/db"
)

// handleAIAgentStream is the streaming (SSE) version of the agent. It emits:
//
//	event: step        {tool, args}            — a tool is about to run (live)
//	event: step_done   {tool, result_summary}  — tool finished
//	event: token       {text}                  — a chunk of the final answer
//	event: build_log   {line, level}           — a live deploy/build/fix log line
//	event: build_status{ok, url, error}        — terminal build result
//	event: done        {}
//
// so the chat can show tool activity + the agent's build/self-repair progress
// in-line, instead of the user having to open the project logs page.
func (s *Server) handleAIAgentStream(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	if s.agentKey(r.Context()) == "" || s.deployer == nil {
		http.Error(w, "agent unavailable", http.StatusServiceUnavailable)
		return
	}
	if !s.userHasBYOK(r.Context(), u.ID) {
		if err := billing.EnsureAICredits(r.Context(), s.db, u); err != nil {
			writeError(w, http.StatusPaymentRequired, err.Error())
			return
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// All writes to w go through this mutex — the heartbeat goroutine below and
	// the main loop both write, and concurrent writes to a ResponseWriter race.
	var writeMu sync.Mutex
	emit := func(event string, data any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, jsonStr(data))
		flusher.Flush()
	}

	// Heartbeat: SSE comment pings every 10s keep the connection alive through
	// long docker builds (60-90s+) where few new log lines arrive. Without this,
	// Cloudflare / the reverse proxy idle-times-out the stream mid-build and the
	// client sees "Connection interrupted".
	hbCtx, hbStop := context.WithCancel(r.Context())
	defer hbStop()
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-t.C:
				writeMu.Lock()
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
				writeMu.Unlock()
			}
		}
	}()

	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Engine string `json:"engine"` // "" / "deployzy" = platform; else a BYOK provider id
		Model  string `json:"model"`  // optional model id within a BYOK engine ("" = preset default)
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		emit("token", map[string]string{"text": "⚠️ bad request"})
		emit("done", map[string]any{})
		return
	}
	// Guardrails: rate-limit + moderation (SSE can't set a 429 status after the
	// stream opens, so surface it as a chat message).
	if isAdmin, _ := s.db.IsUserAdmin(r.Context(), u.ID); !isAdmin {
		if ok, retry := aiLimiter.allow(u.ID); !ok {
			emit("token", map[string]string{"text": "You're doing a lot right now — please wait ~" + strconv.Itoa(int(retry.Minutes())+1) + " min before the next AI action."})
			emit("done", map[string]any{})
			return
		}
	}
	if last := lastUserMsg(req.Messages); last != "" {
		if reason := moderatePrompt(last); reason != "" {
			emit("token", map[string]string{"text": reason})
			emit("done", map[string]any{})
			return
		}
	}

	msgs := []map[string]any{{"role": "system", "content": agentSystem}}
	for _, m := range req.Messages {
		if m.Role == "user" || m.Role == "assistant" {
			msgs = append(msgs, map[string]any{"role": m.Role, "content": m.Content})
		}
	}

	ctx := withAIBillEngineModel(r.Context(), u, "agent", "", req.Engine, req.Model)

	turnStart := time.Now()
	res := s.agentLoop(ctx, u, msgs, emit, agentLoopOpts{AllowCreate: true, MaxRedeploys: 2})
	streamText(res.Text, emit)

	// A deploy started this turn: stream its build into the chat. If it fails,
	// the agent reads the error, explains it, and may apply ONE config fix and
	// redeploy — then we stream that build too (no further rounds).
	if res.Touched != "" {
		if p := s.findUserProject(ctx, u.ID, res.Touched); p != nil {
			ok, tail := s.streamBuildToChat(ctx, p.ID, turnStart, emit)
			if !ok && tail != "" && ctx.Err() == nil {
				follow := append(res.Msgs,
					map[string]any{"role": "assistant", "content": res.Text},
					map[string]any{"role": "user", "content": agentDiagnosePrompt(p.Subdomain, tail)})
				diagStart := time.Now()
				diag := s.agentLoop(ctx, u, follow, emit, agentLoopOpts{MaxSteps: 6, AllowCreate: false, MaxRedeploys: 1})
				streamText(diag.Text, emit)
				if diag.Touched != "" {
					if p2 := s.findUserProject(ctx, u.ID, diag.Touched); p2 != nil {
						s.streamBuildToChat(ctx, p2.ID, diagStart, emit)
					}
				}
			}
		}
	}
	emit("done", map[string]any{})
}

// agentDiagnosePrompt hands a failed build back to the agent.
func agentDiagnosePrompt(sub, tail string) string {
	return "[deploy monitor] The deploy of project \"" + sub + "\" just FAILED. Last log lines:\n```\n" + tail + "\n```\n" +
		"Diagnose it for the user:\n" +
		"1. In one or two plain sentences, say what actually went wrong (quote the key error line).\n" +
		"2. Give the exact fix.\n" +
		"3. If the fix is a setting you can change yourself and you're confident — e.g. start/build/install command, root directory, Node version or port (update_build_settings), or a missing env var whose value you know (set_env) — apply it and call redeploy_project once. If it needs a code change in their repo or a secret only they have, don't guess: tell them exactly what to change.\n" +
		"Use get_project if you need its current settings. Keep it short."
}

// streamText chunks a completed answer out as token events so it types in like
// a streamed reply (DeepSeek's tool loop returns the final text whole; this
// gives the streaming feel without a second API call).
func streamText(text string, emit func(string, any)) {
	if text == "" {
		return
	}
	// stream by whitespace-preserving words
	var b strings.Builder
	for _, r := range text {
		b.WriteRune(r)
		if r == ' ' || r == '\n' {
			emit("token", map[string]string{"text": b.String()})
			b.Reset()
			time.Sleep(12 * time.Millisecond)
		}
	}
	if b.Len() > 0 {
		emit("token", map[string]string{"text": b.String()})
	}
}

// streamBuildToChat tails a project's deploy_logs and emits each new line as a
// build_log event until the project reaches a terminal status (running/failed/
// crashed) or it times out. This is what surfaces the agent's self-repair
// ("🤖 Build failed — AI is analysing…", "🤖 Applied a fix — redeploying…") in
// the chat, not just on the project page.
func (s *Server) streamBuildToChat(ctx context.Context, projectID string, since time.Time, emit func(string, any)) (bool, string) {
	emit("build_log", map[string]string{"line": "Starting deployment…", "level": "deploy"})
	// note narrates in the agent's own voice (rendered as assistant text), once each.
	narrated := map[string]bool{}
	note := func(id, text string) {
		if narrated[id] {
			return
		}
		narrated[id] = true
		emit("note", map[string]string{"text": text})
	}

	// deploy_logs keeps history across deploys, so only lines written since
	// this deploy was triggered belong to it.
	since = since.Add(-2 * time.Second)
	seen := map[int64]bool{}
	start := time.Now()
	// The window slides: every new line buys more time (a failed build + up
	// to 3 AI repair rounds can take a while), but never past hardStop.
	hardStop := start.Add(20 * time.Minute)
	deadline := start.Add(8 * time.Minute)
	sawBuilding, deployed := false, false
	var fresh []db.DeployLog

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false, ""
		default:
		}
		logs, _ := s.db.GetDeployLogs(ctx, projectID, 600)
		fresh = fresh[:0]
		for _, l := range logs { // newest-first
			if !l.CreatedAt.Before(since) {
				fresh = append(fresh, l)
			}
		}
		progressed := false
		for i := len(fresh) - 1; i >= 0; i-- {
			l := fresh[i]
			if seen[l.ID] {
				continue
			}
			seen[l.ID] = true
			progressed = true
			emit("build_log", map[string]string{"line": l.Message, "level": l.Level})
			switch {
			case l.Level == "deploy" && strings.HasPrefix(l.Message, "Deployed at "):
				deployed = true
			case strings.HasPrefix(l.Message, "🤖 Build failed"):
				// The builder's own repair loop; narrate each attempt once.
				note(l.Message, "\n\nThe build failed — I'm reading the error and fixing the code ("+attemptOf(l.Message)+")…")
			case strings.HasPrefix(l.Message, "🧪 Sandbox test failed"):
				note(l.Message, "\n\nI test-ran it in a sandbox first and it failed ("+strings.TrimSuffix(strings.SplitN(strings.TrimPrefix(l.Message, "🧪 Sandbox test failed: "), " — ", 2)[0], ".")+"). Fixing the code before it goes live ("+attemptOf(l.Message)+")…")
			case strings.HasPrefix(l.Message, "🧪 Sandbox test passed"):
				note("pf-pass", "\n\nTest run passed in a sandbox — deploying it for real.")
			case strings.HasPrefix(l.Message, "🤖 Applied a fix"):
				note(l.Message+fmt.Sprint(l.ID), "\nApplied a fix — rebuilding.")
			}
		}
		if progressed {
			deadline = time.Now().Add(8 * time.Minute)
			if deadline.After(hardStop) {
				deadline = hardStop
			}
		}

		p, _ := s.db.GetProject(ctx, projectID)
		_, repairing := codegenRepairing.Load(projectID)
		if p != nil && p.Status == "building" {
			sawBuilding = true
		}
		// Wait until the deploy has visibly started (or had ample time to),
		// and until any AI repair loop has finished, before calling it.
		settled := sawBuilding || deployed || time.Since(start) > 20*time.Second
		if p != nil && settled && !repairing && p.Status != "building" {
			url := fmt.Sprintf("https://%s.%s", p.Subdomain, s.deployer.AppDomain)
			switch {
			case p.Status == "running" && (deployed || !sawBuilding && !hasError(fresh)):
				if narratedPrefix(narrated, "🤖 Build failed") || narratedPrefix(narrated, "🧪 Sandbox test failed") {
					note("fixed", "\n\nFixed it — the app is deployed.")
				}
				emit("build_status", map[string]any{"ok": true, "url": url})
				return true, ""
			case p.Status == "running":
				// A failed redeploy rolls back: status says running, but it's
				// the previous version still serving.
				emit("build_status", map[string]any{"ok": false, "error": firstError(fresh) + " (the previous version is still serving)"})
				return false, buildFailureTail(fresh)
			case p.Status == "failed" || p.Status == "crashed" || p.Status == "stopped":
				emit("build_status", map[string]any{"ok": false, "error": firstError(fresh)})
				return false, buildFailureTail(fresh)
			}
		}
		time.Sleep(1500 * time.Millisecond)
	}
	emit("build_status", map[string]any{"ok": false, "error": "timed out waiting for the build"})
	return false, ""
}

func attemptOf(msg string) string {
	if i := strings.Index(msg, "attempt "); i >= 0 {
		rest := msg[i:]
		if j := strings.Index(rest, ")"); j > 0 {
			return rest[:j]
		}
	}
	return "attempt"
}

func narratedPrefix(m map[string]bool, prefix string) bool {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func hasError(logs []db.DeployLog) bool { return firstError(logs) != "" }

// firstError is the newest error line, preferring the "Build failed:" headline.
func firstError(logs []db.DeployLog) string {
	for _, l := range logs {
		if l.Level == "error" && strings.HasPrefix(l.Message, "Build failed") {
			return l.Message
		}
	}
	for _, l := range logs {
		if l.Level == "error" {
			return l.Message
		}
	}
	return ""
}

// buildFailureTail returns the last ~40 log lines (oldest first) of a failed
// build, with any earlier error lines kept, for the agent to diagnose.
// logs are newest-first, as GetDeployLogs returns them.
func buildFailureTail(logs []db.DeployLog) string {
	const keep = 40
	var tail []string
	for i := 0; i < len(logs) && len(tail) < keep; i++ {
		m := logs[i].Message
		if len(m) > 300 {
			m = m[:300] + "…"
		}
		tail = append(tail, m)
	}
	// Earlier error lines often name the real cause (the tail is just "exit 1").
	var errs []string
	for i := keep; i < len(logs) && len(errs) < 8; i++ {
		if logs[i].Level == "error" {
			m := logs[i].Message
			if len(m) > 300 {
				m = m[:300] + "…"
			}
			errs = append(errs, m)
		}
	}
	var b strings.Builder
	for i := len(errs) - 1; i >= 0; i-- {
		b.WriteString(errs[i] + "\n")
	}
	if len(errs) > 0 {
		b.WriteString("…\n")
	}
	for i := len(tail) - 1; i >= 0; i-- {
		b.WriteString(tail[i] + "\n")
	}
	return strings.TrimSpace(b.String())
}
