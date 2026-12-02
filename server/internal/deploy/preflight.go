package deploy

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Preflight: run AI-generated code in a throwaway gVisor sandbox before the
// real build — install, build, start, and request "/" — so a broken app is
// fixed before it ever reaches a project. Infra trouble (pull failed, registry
// slow, host busy) is "inconclusive" and never blocks the deploy.

type PreflightResult struct {
	Passed       bool
	Inconclusive bool   // couldn't judge the code; deploy normally
	Stage        string // install | build | start | request
	Summary      string // one line for the deploy log
	Log          string // output to hand to the repair model on failure
	Duration     time.Duration
}

// One preflight at a time per two cores is plenty on the shared primary.
var preflightSlots = make(chan struct{}, 2)

var (
	dfFromRe   = regexp.MustCompile(`(?im)^\s*FROM\s+(?:--platform=\S+\s+)?(\S+)`)
	dfExposeRe = regexp.MustCompile(`(?im)^\s*EXPOSE\s+(\d{2,5})`)
	dfCmdRe    = regexp.MustCompile(`(?im)^\s*CMD\s+(.+)$`)
	dfWorkRe   = regexp.MustCompile(`(?im)^\s*WORKDIR\s+(\S+)`)
	officialRe = regexp.MustCompile(`^(?:docker\.io/)?(?:library/)?(node|python):[\w.\-]+$`)
)

// preflightPlan reads the Dockerfile for the base image, port and start
// command, so the test runs the app the way production will.
type preflightPlan struct {
	image, workdir, start string
	port                  int
	install, build        string
	// serves: the Dockerfile EXPOSEs a port, i.e. it's an HTTP app. Bots and
	// workers aren't started here — with the user's real tokens that would run
	// them twice (a second Telegram poller, a duplicate trade, a sent email).
	serves bool
}

func planPreflight(language string, files map[string]string) preflightPlan {
	df := files["Dockerfile"]
	p := preflightPlan{workdir: "/app", port: 8080}
	if m := dfFromRe.FindStringSubmatch(df); m != nil && officialRe.MatchString(m[1]) {
		p.image = m[1] // first stage = the builder, which has the toolchain
	}
	if m := dfExposeRe.FindStringSubmatch(df); m != nil {
		p.serves = true
		if n, _ := strconv.Atoi(m[1]); n > 0 && n < 65536 {
			p.port = n
		}
	}
	// An app that reads $PORT is a server even if the Dockerfile forgot
	// EXPOSE — but a bot is never started, whatever it reads.
	if !p.serves && readsPortRe.MatchString(sourceText(files)) {
		p.serves = true
	}
	if botLibRe.MatchString(sourceText(files)) {
		p.serves = false
	}
	if ms := dfWorkRe.FindAllStringSubmatch(df, -1); len(ms) > 0 {
		p.workdir = ms[0][1]
	}
	if ms := dfCmdRe.FindAllStringSubmatch(df, -1); len(ms) > 0 {
		p.start = cmdToShell(strings.TrimSpace(ms[len(ms)-1][1]))
	}
	switch language {
	case "python":
		if p.image == "" {
			p.image = "python:3.12-slim"
		}
		if _, ok := files["requirements.txt"]; ok {
			p.install = "pip install --no-cache-dir --disable-pip-version-check -q -r requirements.txt"
		}
		if p.start == "" {
			p.start = "python main.py"
		}
	default: // typescript / node
		if p.image == "" {
			p.image = "node:20-slim"
		}
		// --include=dev: the build needs devDependencies (tsc, vite…) even if
		// the project's env sets NODE_ENV=production, same as a Dockerfile
		// that sets NODE_ENV only after RUN npm run build.
		p.install = "npm install --include=dev --no-audit --no-fund --loglevel=error"
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		_ = json.Unmarshal([]byte(files["package.json"]), &pkg)
		if pkg.Scripts["build"] != "" {
			p.build = "npm run build"
		}
		// Multi-stage images often CMD into a path that only exists in the
		// runtime stage (e.g. ".next/standalone/server.js" copied elsewhere);
		// npm start runs the same app from the builder layout.
		if pkg.Scripts["start"] != "" && (p.start == "" || strings.Contains(df, "--from=")) {
			p.start = "npm start"
		}
		if p.start == "" {
			p.start = "node index.js"
		}
	}
	return p
}

var (
	readsPortRe = regexp.MustCompile(`process\.env\.PORT|process\.env\[["']PORT["']\]|environ(\.get)?\(\s*["']PORT["']|environ\[\s*["']PORT["']|getenv\(\s*["']PORT["']`)
	// Telegram/Discord libraries (JS + Python): running a second copy with the
	// user's real token would double-poll or double-send.
	botLibRe = regexp.MustCompile(`["'](telegraf|grammy|node-telegram-bot-api|discord\.js|python-telegram-bot|aiogram|pyTelegramBotAPI|discord\.py|nextcord|disnake)["']|(?m)^\s*(from|import)\s+(telegram|aiogram|telebot|discord|nextcord|disnake)\b|(?m)^\s*(python-telegram-bot|aiogram|pyTelegramBotAPI|discord\.py|nextcord|disnake)\b`)
)

// sourceText joins the files that can say what the app is (code + manifests).
func sourceText(files map[string]string) string {
	var b strings.Builder
	for path, c := range files {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".js", ".mjs", ".cjs", ".ts", ".mts", ".py", ".json", ".txt", ".toml":
			if len(c) <= 200_000 {
				b.WriteString(c)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

// cmdToShell turns CMD ["a","b"] or CMD a b into a shell command.
func cmdToShell(cmd string) string {
	if strings.HasPrefix(cmd, "[") {
		var parts []string
		if json.Unmarshal([]byte(cmd), &parts) == nil && len(parts) > 0 {
			if len(parts) >= 3 && (parts[0] == "sh" || parts[0] == "/bin/sh") && parts[1] == "-c" {
				return parts[2]
			}
			q := make([]string, len(parts))
			for i, s := range parts {
				q[i] = shellWord(s)
			}
			return strings.Join(q, " ")
		}
	}
	return cmd
}

// shellWord quotes only when needed, so logged commands stay readable.
func shellWord(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"$`\\|&;<>()*?[]{}!#~") {
		return s
	}
	return shellQuote(s)
}

// PreflightCodegen tests a generated file set. env is the project's env (so
// required config is present); hasExternalDeps relaxes the "/" check for apps
// that talk to a database or external service we don't stand up here.
func (e *Engine) PreflightCodegen(ctx context.Context, language string, files map[string]string, env map[string]string, logf func(string)) PreflightResult {
	start := time.Now()
	res := e.preflight(ctx, language, files, env, logf)
	res.Duration = time.Since(start)
	return res
}

func inconclusive(why string) PreflightResult {
	return PreflightResult{Inconclusive: true, Summary: why}
}

func (e *Engine) preflight(ctx context.Context, language string, files map[string]string, env map[string]string, logf func(string)) PreflightResult {
	select {
	case preflightSlots <- struct{}{}:
		defer func() { <-preflightSlots }()
	case <-time.After(45 * time.Second):
		return inconclusive("sandbox test skipped (test runners busy)")
	case <-ctx.Done():
		return inconclusive("sandbox test cancelled")
	}

	plan := planPreflight(language, files)
	runner := NewLocalRunner()
	name := fmt.Sprintf("pf-%d", time.Now().UnixNano())
	args := []string{"run", "-d", "--name", name, "--restart", "no",
		"--memory", "1536m", "--cpus", "1", "--cpu-shares", "512", "--pids-limit", "512",
		"--security-opt", "no-new-privileges=true", "--cap-drop", "NET_RAW",
		"--label", "deployzy.preflight=1", "--workdir", plan.workdir,
		"-e", "PORT=" + strconv.Itoa(plan.port), "-e", "HOST=0.0.0.0",
		"-e", "NEXT_TELEMETRY_DISABLED=1", "-e", "PYTHONUNBUFFERED=1",
	}
	for k, v := range env {
		if k == "PORT" || k == "" {
			continue
		}
		args = append(args, "-e", k+"="+v)
	}
	if rt := e.sandboxRuntime(ctx, runner); rt != "" {
		args = append(args, "--runtime", rt)
	}
	args = append(args, plan.image, "sh", "-c", "mkdir -p "+shellQuote(plan.workdir)+"; while true; do sleep 3600; done")

	pullCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	out, err := runner.Run(pullCtx, "docker", args...)
	cancel()
	defer func() {
		c, cl := context.WithTimeout(context.Background(), 20*time.Second)
		defer cl()
		runner.Exec(c, "docker", "rm", "-f", name)
	}()
	if err != nil {
		return inconclusive("sandbox test skipped (couldn't start a " + plan.image + " sandbox: " + firstLine(string(out)) + ")")
	}

	// Copy the files in through tar — docker cp can't see a gVisor rootfs.
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for p, c := range files {
		_ = tw.WriteHeader(&tar.Header{Name: p, Mode: 0o644, Size: int64(len(c)), Typeflag: tar.TypeReg, ModTime: time.Now()})
		_, _ = tw.Write([]byte(c))
	}
	_ = tw.Close()
	cp := exec.CommandContext(ctx, "docker", "exec", "-i", name, "tar", "-C", plan.workdir, "-xf", "-")
	cp.Stdin = &buf
	if o, err := cp.CombinedOutput(); err != nil {
		return inconclusive("sandbox test skipped (copy failed: " + firstLine(string(o)) + ")")
	}

	sh := func(timeout time.Duration, cmd string) (string, error, bool) {
		c, cl := context.WithTimeout(ctx, timeout)
		defer cl()
		o, err := runner.Run(c, "docker", "exec", name, "sh", "-c", "cd "+shellQuote(plan.workdir)+" && "+cmd+" 2>&1")
		return string(o), err, c.Err() == context.DeadlineExceeded
	}

	if plan.install != "" {
		logf("🧪 Installing dependencies in a test sandbox…")
		o, err, timedOut := sh(5*time.Minute, plan.install)
		if timedOut {
			return inconclusive("sandbox test skipped (dependency install took too long)")
		}
		if err != nil {
			if registryTrouble(o) {
				return inconclusive("sandbox test skipped (package registry unreachable)")
			}
			return PreflightResult{Stage: "install", Summary: "dependency install failed", Log: tailLines(o, 80)}
		}
	}
	if plan.build != "" {
		logf("🧪 Building…")
		o, err, timedOut := sh(5*time.Minute, plan.build)
		if timedOut {
			return inconclusive("sandbox test skipped (build took too long)")
		}
		if err != nil {
			if strings.Contains(o, "Killed") || strings.Contains(o, "heap out of memory") {
				return inconclusive("sandbox test skipped (build needs more memory than the test sandbox has)")
			}
			return PreflightResult{Stage: "build", Summary: "build failed", Log: tailLines(o, 80)}
		}
	}

	if !plan.serves {
		return PreflightResult{Passed: true, Summary: "dependencies installed and the build passed (not started: no HTTP port, so it runs only in the real deploy)"}
	}

	// Start the app in the background; record its exit code if it dies.
	logf("🧪 Starting the app on port " + strconv.Itoa(plan.port) + "…")
	// NODE_ENV=production only for the running app (never for install/build,
	// where it would drop devDependencies like tsc); the project's own value wins.
	runCmd := "cd " + shellQuote(plan.workdir) + " && export NODE_ENV=${NODE_ENV:-production} && (" + plan.start + ") > /tmp/pf-app.log 2>&1; echo $? > /tmp/pf-app.exit"
	if o, err := runner.Run(ctx, "docker", "exec", "-d", name, "sh", "-c", runCmd); err != nil {
		return inconclusive("sandbox test skipped (couldn't exec: " + firstLine(string(o)) + ")")
	}
	appLog := func() string {
		o, _ := runner.Run(ctx, "docker", "exec", name, "sh", "-c", "tail -n 80 /tmp/pf-app.log 2>/dev/null")
		return string(o)
	}

	ipOut, _ := runner.Run(ctx, "docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", name)
	ip := ""
	if f := strings.Fields(string(ipOut)); len(f) > 0 {
		ip = f[0]
	}
	if ip == "" {
		return inconclusive("sandbox test skipped (no sandbox IP)")
	}

	deadline := time.Now().Add(45 * time.Second)
	var listening []int
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return inconclusive("sandbox test cancelled")
		}
		o, _ := runner.Run(ctx, "docker", "exec", name, "sh", "-c", "cat /tmp/pf-app.exit 2>/dev/null; echo ---; cat /proc/net/tcp /proc/net/tcp6 2>/dev/null")
		parts := strings.SplitN(string(o), "---", 2)
		if code := strings.TrimSpace(parts[0]); code != "" {
			return PreflightResult{Stage: "start", Summary: "the app exited on startup (exit code " + code + ")",
				Log: "Start command: " + plan.start + "\n" + appLog()}
		}
		if len(parts) == 2 {
			listening = parseListeningPorts(parts[1])
			for _, p := range listening {
				if p == plan.port {
					return e.preflightRequest(ctx, ip, plan, appLog, env)
				}
			}
			// Bound to localhost on the right port: no need to wait it out.
			if len(listening) == 0 && time.Until(deadline) < 40*time.Second {
				for _, p := range loopbackFrom(parts[1]) {
					if p == plan.port {
						deadline = time.Now()
					}
				}
			}
		}
		time.Sleep(time.Second)
	}
	msg := fmt.Sprintf("nothing listened on port %d within 45s", plan.port)
	if len(listening) > 0 {
		msg = fmt.Sprintf("the app listens on %v but must listen on $PORT (%d) on 0.0.0.0", listening, plan.port)
	} else if lb := loopbackListeners(runner, ctx, name); len(lb) > 0 {
		msg = fmt.Sprintf("the app listens on 127.0.0.1:%v only — it must bind 0.0.0.0 and read $PORT (%d)", lb, plan.port)
	}
	return PreflightResult{Stage: "start", Summary: msg, Log: "Start command: " + plan.start + "\n" + msg + "\n" + appLog()}
}

func (e *Engine) preflightRequest(ctx context.Context, ip string, plan preflightPlan, appLog func() string, env map[string]string) PreflightResult {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	url := fmt.Sprintf("http://%s:%d/", ip, plan.port)
	var resp *http.Response
	var err error
	for i := 0; i < 3; i++ { // the port can open a beat before the router is ready
		req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		t0 := time.Now()
		resp, err = client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4000))
			resp.Body.Close()
			ms := time.Since(t0).Milliseconds()
			if resp.StatusCode >= 500 {
				// An app that needs a database/external API we don't run here
				// can legitimately 500 — don't "fix" working code for that.
				if usesExternalService(env) {
					return inconclusive(fmt.Sprintf("app started; GET / → %d (it needs services the test sandbox doesn't run)", resp.StatusCode))
				}
				return PreflightResult{Stage: "request", Summary: fmt.Sprintf("GET / returned %d", resp.StatusCode),
					Log: fmt.Sprintf("GET / → HTTP %d\nResponse body:\n%s\n\nServer log:\n%s", resp.StatusCode, string(body), appLog())}
			}
			return PreflightResult{Passed: true, Summary: fmt.Sprintf("app started — GET / → %d in %dms", resp.StatusCode, ms)}
		}
		time.Sleep(2 * time.Second)
	}
	return PreflightResult{Stage: "request", Summary: "the port is open but GET / never answered",
		Log: fmt.Sprintf("GET / failed: %v\n\nServer log:\n%s", err, appLog())}
}

func usesExternalService(env map[string]string) bool {
	for k := range env {
		u := strings.ToUpper(k)
		if strings.Contains(u, "DATABASE") || strings.Contains(u, "REDIS") || strings.Contains(u, "MONGO") ||
			strings.HasSuffix(u, "_URL") || strings.HasSuffix(u, "_API_KEY") || strings.HasSuffix(u, "_TOKEN") || strings.HasSuffix(u, "_SECRET") {
			return true
		}
	}
	return false
}

func loopbackListeners(runner *Runner, ctx context.Context, name string) []int {
	o, err := runner.Run(ctx, "docker", "exec", name, "sh", "-c", "cat /proc/net/tcp /proc/net/tcp6 2>/dev/null")
	if err != nil {
		return nil
	}
	return loopbackFrom(string(o))
}

func loopbackFrom(o string) []int {
	var out []int
	for _, line := range strings.Split(o, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		i := strings.LastIndex(f[1], ":")
		if i < 0 || !isLoopbackHex(f[1][:i]) {
			continue
		}
		if p, err := strconv.ParseInt(f[1][i+1:], 16, 32); err == nil {
			out = append(out, int(p))
		}
	}
	return out
}

func registryTrouble(o string) bool {
	for _, s := range []string{"ETIMEDOUT", "EAI_AGAIN", "ECONNRESET", "ENOTFOUND registry", "Temporary failure in name resolution", "Could not fetch URL", "Max retries exceeded", "network timeout"} {
		if strings.Contains(o, s) {
			return true
		}
	}
	return false
}

// ErrorHint picks the most telling line from a failure log ("src/index.ts(4,8):
// error TS2307: Cannot find module 'cors'"), so the user sees WHY in the build
// log, not just "build failed". Empty when nothing looks like an error.
func ErrorHint(log string) string {
	lines := strings.Split(log, "\n")
	pick := func(match func(string) bool) string {
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l != "" && match(l) {
				if len(l) > 180 {
					l = l[:177] + "…"
				}
				return l
			}
		}
		return ""
	}
	strong := []string{"error TS", "SyntaxError", "ModuleNotFoundError", "ImportError", "Cannot find module",
		"ERR_MODULE_NOT_FOUND", "TypeError", "ReferenceError", "NameError", "AttributeError", "No matching distribution",
		"ERESOLVE", "E404", "npm ERR! code", "npm error code"}
	if h := pick(func(l string) bool {
		for _, k := range strong {
			if strings.Contains(l, k) {
				return true
			}
		}
		return false
	}); h != "" {
		return h
	}
	return pick(func(l string) bool {
		ll := strings.ToLower(l)
		return strings.Contains(ll, "error") && !strings.HasPrefix(ll, "npm warn") && !strings.Contains(ll, "0 errors")
	})
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{"…"}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}
