package deploy

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/serverme/serverme/server/internal/db"
)

// Sandbox previews: https://sbx-<token>-<port>.<AppDomain> is proxied to that
// port on the sandbox container's private bridge IP. Nothing is published on
// the host, so a sandbox still has zero inbound surface except through our
// proxy, and only while it's running. Local (primary) host only, like sandboxes.

var previewLabelRe = regexp.MustCompile(`^sbx-([a-z0-9]{10,32})-(\d{1,5})$`)

// SandboxPreviewHost is the hostname template for a sandbox ("{port}" placeholder).
func (e *Engine) SandboxPreviewHost(token string) string {
	return "sbx-" + token + "-{port}." + e.AppDomain
}

type sbIPEntry struct {
	ip string
	at time.Time
}

var (
	sbIPMu    sync.Mutex
	sbIPCache = map[string]sbIPEntry{} // sandbox id → bridge IP
	sbTouchMu sync.Mutex
	sbTouched = map[string]time.Time{} // throttles last_active_at writes
)

// SandboxPreviewTarget resolves a preview host to "ip:port". ok=false with a
// reason: "not_found", "stopped" or "unreachable". Only hosts on AppDomain
// qualify — previews never appear under the brand domain.
func (e *Engine) SandboxPreviewTarget(host string) (target string, ok bool, reason string) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	suffix := "." + strings.ToLower(e.AppDomain)
	if !strings.HasSuffix(host, suffix) {
		return "", false, "not_found"
	}
	m := previewLabelRe.FindStringSubmatch(strings.TrimSuffix(host, suffix))
	if m == nil {
		return "", false, "not_found"
	}
	port, _ := strconv.Atoi(m[2])
	if port < 1 || port > 65535 {
		return "", false, "not_found"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sb, err := e.db.GetSandboxByPreviewToken(ctx, m[1])
	if err != nil || sb == nil {
		return "", false, "not_found"
	}
	if sb.Trial {
		return "", false, "trial"
	}
	if sb.Status != "running" {
		return "", false, "stopped"
	}
	ip := e.sandboxIP(ctx, sb.ID)
	if ip == "" {
		return "", false, "unreachable"
	}
	e.touchSandboxThrottled(sb.ID)
	return fmt.Sprintf("%s:%d", ip, port), true, ""
}

// sandboxIP returns the container's bridge IP, cached for 30s.
func (e *Engine) sandboxIP(ctx context.Context, id string) string {
	sbIPMu.Lock()
	if c, ok := sbIPCache[id]; ok && time.Since(c.at) < 30*time.Second {
		sbIPMu.Unlock()
		return c.ip
	}
	sbIPMu.Unlock()
	out, err := NewLocalRunner().Run(ctx, "docker", "inspect", "-f",
		"{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", sandboxContainerName(id))
	if err != nil {
		return ""
	}
	ip := ""
	if f := strings.Fields(string(out)); len(f) > 0 {
		ip = f[0]
	}
	sbIPMu.Lock()
	sbIPCache[id] = sbIPEntry{ip: ip, at: time.Now()}
	sbIPMu.Unlock()
	return ip
}

// ForgetSandboxIP drops the cached IP (call on stop/start/delete).
func (e *Engine) ForgetSandboxIP(id string) {
	sbIPMu.Lock()
	delete(sbIPCache, id)
	sbIPMu.Unlock()
}

// Preview traffic counts as activity, so the idle reaper doesn't stop a
// sandbox someone is actively looking at. At most one write a minute.
func (e *Engine) touchSandboxThrottled(id string) {
	sbTouchMu.Lock()
	last := sbTouched[id]
	if time.Since(last) < time.Minute {
		sbTouchMu.Unlock()
		return
	}
	sbTouched[id] = time.Now()
	sbTouchMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.db.TouchSandbox(ctx, id)
	}()
}

// SandboxListeningPorts lists TCP ports something is listening on inside the
// sandbox (from /proc/net/tcp{,6}), so the UI can offer a preview link.
func (e *Engine) SandboxListeningPorts(ctx context.Context, sb *db.Sandbox) ([]int, error) {
	out, err := NewLocalRunner().Run(ctx, "docker", "exec", sandboxContainerName(sb.ID),
		"sh", "-c", "cat /proc/net/tcp /proc/net/tcp6 2>/dev/null")
	if err != nil {
		return nil, err
	}
	return parseListeningPorts(string(out)), nil
}

// parseListeningPorts reads /proc/net/tcp-format text: state 0A = LISTEN.
// Loopback-only listeners are skipped — the proxy can't reach 127.0.0.1.
func parseListeningPorts(s string) []int {
	seen := map[int]bool{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		addr := f[1] // HEXIP:HEXPORT
		i := strings.LastIndex(addr, ":")
		if i < 0 {
			continue
		}
		ipHex := addr[:i]
		if isLoopbackHex(ipHex) {
			continue
		}
		p, err := strconv.ParseInt(addr[i+1:], 16, 32)
		if err == nil && p > 0 {
			seen[int(p)] = true
		}
	}
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}

// SandboxLoopbackOnly reports ports bound only to localhost (so the UI can say
// "listen on 0.0.0.0").
func (e *Engine) SandboxLoopbackPorts(ctx context.Context, sb *db.Sandbox) []int {
	out, err := NewLocalRunner().Run(ctx, "docker", "exec", sandboxContainerName(sb.ID),
		"sh", "-c", "cat /proc/net/tcp /proc/net/tcp6 2>/dev/null")
	if err != nil {
		return nil
	}
	all := map[int]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		addr := f[1]
		i := strings.LastIndex(addr, ":")
		if i < 0 {
			continue
		}
		ipHex := addr[:i]
		if isLoopbackHex(ipHex) {
			if p, err := strconv.ParseInt(addr[i+1:], 16, 32); err == nil {
				all[int(p)] = true
			}
		}
	}
	for _, p := range parseListeningPorts(string(out)) {
		delete(all, p)
	}
	ports := []int{}
	for p := range all {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}

// ExportSandboxWorkspace streams /workspace as an uncompressed tar; the caller
// filters + sanitises it. A persistent sandbox is read from its host volume
// (works stopped or running). Otherwise the files only exist inside the
// running sandbox — gVisor keeps the root filesystem in its own memory, so
// docker cp can't see it — and we stream a tar from inside the container.
func (e *Engine) ExportSandboxWorkspace(ctx context.Context, sb *db.Sandbox, w io.Writer) error {
	var cmd *exec.Cmd
	switch {
	case sb.Persist:
		cmd = exec.CommandContext(ctx, "tar", "-C", e.sandboxDataDir(sb.ID), "-cf", "-", ".")
	case sb.Status == "running":
		cmd = exec.CommandContext(ctx, "docker", "exec", sandboxContainerName(sb.ID), "tar", "-C", "/workspace", "-cf", "-", ".")
	default:
		return ErrWorkspaceGone
	}
	cmd.Stdout = w
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("export workspace: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ErrWorkspaceGone: a stopped, non-persistent sandbox has no files left.
var ErrWorkspaceGone = fmt.Errorf("this sandbox is stopped and has no persistent storage, so its files are gone — start it, recreate your files and deploy while it's running")

// isLoopbackHex: 127.0.0.1, ::1 and ::ffff:127.0.0.1 in /proc/net hex form.
func isLoopbackHex(h string) bool {
	return h == "0100007F" || h == "00000000000000000000000001000000" || h == "0000000000000000FFFF00000100007F"
}
