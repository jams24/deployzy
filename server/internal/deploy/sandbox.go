package deploy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/serverme/serverme/server/internal/db"
)

// SandboxImage is a curated base image a user may launch a sandbox from. We NEVER
// run a user-supplied image on a shared host — only this allowlist.
type SandboxImage struct {
	ID          string `json:"id"`    // stable id the API/UI uses
	Label       string `json:"label"` // human label
	Image       string `json:"image"` // the actual docker image:tag
	Description string `json:"description,omitempty"`
	MinMemoryMB int    `json:"-"`                    // floor for heavier images
	AgentKeys   bool   `json:"agent_keys,omitempty"` // UI offers AI provider keys
}

// SandboxAgentEnv lists the env vars a user may pass into a sandbox (AI
// provider keys for the coding-agent image). Never stored in our database —
// handed to docker via a 0600 env-file that is deleted right after.
var SandboxAgentEnv = map[string]bool{
	"ANTHROPIC_API_KEY": true, "OPENAI_API_KEY": true, "OPENROUTER_API_KEY": true,
	"GEMINI_API_KEY": true, "DEEPSEEK_API_KEY": true,
}

// ImageMinMemory returns the memory floor for a curated image id.
func ImageMinMemory(id string) int {
	for _, im := range SandboxImages {
		if im.ID == id {
			return im.MinMemoryMB
		}
	}
	return 0
}

// SandboxImages is the allowlist, in display order.
var SandboxImages = []SandboxImage{
	{ID: "python", Label: "Python 3.12", Image: "python:3.12-slim"},
	{ID: "node", Label: "Node 22", Image: "node:22-slim"},
	{ID: "ubuntu", Label: "Ubuntu 24.04", Image: "ubuntu:24.04"},
	{ID: "go", Label: "Go 1.23", Image: "golang:1.23-alpine"},
	// Built on the primary from deploy/sandbox-images/agents (never pulled).
	{ID: "agents", Label: "AI coding agents", Image: "deployzy/sandbox-agents:1",
		Description: "Claude Code, Codex and opencode preinstalled, plus Node 22, Python, git",
		MinMemoryMB: 1024, AgentKeys: true},
}

// ResolveSandboxImage maps a curated id to its docker image; ok=false for an
// unknown id (so handlers reject arbitrary image strings).
func ResolveSandboxImage(id string) (string, bool) {
	for _, im := range SandboxImages {
		if im.ID == id {
			return im.Image, true
		}
	}
	return "", false
}

// sandboxContainerName is the docker --name for a sandbox (short, collision-free).
func sandboxContainerName(id string) string {
	if len(id) >= 8 {
		return "sb-" + id[:8]
	}
	return "sb-" + id
}

// SandboxContainerName is the exported form the API/WS layer uses for exec.
func (e *Engine) SandboxContainerName(id string) string { return sandboxContainerName(id) }

// CreateSandbox pulls (if needed) and starts the sandbox container, returning
// the short container id. It runs an idle keepalive so the box stays up for the
// user to exec into. Hardened like app containers but with a HARD cpu cap (no
// burst) and NO published ports — a sandbox is shell-only, so it has zero
// inbound surface and still inherits the host egress firewall. Local host only.
func (e *Engine) CreateSandbox(ctx context.Context, sb *db.Sandbox) (string, error) {
	runner := NewLocalRunner()
	name := sandboxContainerName(sb.ID)

	// Clean up any stale container with the same name from a prior attempt.
	runner.Exec(ctx, "docker", "rm", "-f", name)

	memMB := sb.MemoryMB
	if memMB <= 0 {
		memMB = 512
	}
	cpu := sb.CPULimit
	if cpu <= 0 {
		cpu = 1.0
	}
	// Hard cap, clamped to the host so docker won't reject --cpus on a small box.
	if host := float64(hostCPUs(ctx, runner)); host > 0 && cpu > host {
		cpu = host
	}

	image, ok := ResolveSandboxImage(sb.Image)
	if !ok {
		return "", fmt.Errorf("unknown sandbox image %q", sb.Image)
	}

	args := []string{"run", "-d", "--name", name,
		"--restart", "no",
		"--memory", fmt.Sprintf("%dm", memMB),
		"--cpus", strconv.FormatFloat(cpu, 'f', -1, 64),
		// A sandbox is pure abuse surface, so it gets a low CPU weight and a
		// bounded pid count on top of the standard hardening.
		"--cpu-shares", "512",
		"--pids-limit", "512",
		"--security-opt", "no-new-privileges=true",
		"--cap-drop", "NET_RAW",
		"--label", "deployzy.sandbox=" + sb.ID,
		"--label", "deployzy.user=" + sb.UserID,
		"--workdir", "/workspace",
	}
	// Strongest isolation available: run the sandbox under gVisor (runsc) when
	// it's registered on the host, so the untrusted shell hits gVisor's
	// userspace kernel instead of the real host kernel. Falls back to the stock
	// runtime (and is kill-switchable) via sandboxRuntime — never blocks create.
	if rt := e.sandboxRuntime(ctx, runner); rt != "" {
		args = append(args, "--runtime", rt)
	}
	if sb.Persist {
		runner.Exec(ctx, "mkdir", "-p", e.sandboxDataDir(sb.ID))
		args = append(args, "-v", fmt.Sprintf("%s:/workspace", e.sandboxDataDir(sb.ID)))
		if sb.Image == "agents" {
			// Agent logins/config survive stop/start (gVisor's rootfs doesn't).
			// Deploy-this-sandbox skips .home.
			args = append(args, "-e", "HOME=/workspace/.home")
		}
	}
	// Provider keys go through a private env-file, not argv (visible in ps).
	if len(sb.Env) > 0 {
		f, ferr := os.CreateTemp("", "sbenv-*")
		if ferr != nil {
			return "", fmt.Errorf("env file: %w", ferr)
		}
		defer os.Remove(f.Name())
		for k, v := range sb.Env {
			// Callers validate user-supplied names against SandboxAgentEnv;
			// the API adds its own gateway vars.
			if k != "" && v != "" && !strings.ContainsAny(k, "=\r\n") && !strings.ContainsAny(v, "\r\n") {
				fmt.Fprintf(f, "%s=%s\n", k, v)
			}
		}
		f.Close()
		args = append(args, "--env-file", f.Name())
	}
	args = append(args, image,
		// Keepalive that works on both GNU coreutils and busybox images.
		"sh", "-c", "mkdir -p /workspace; while true; do sleep 86400; done")

	out, err := runner.Run(ctx, "docker", args...)
	if err != nil {
		return "", fmt.Errorf("docker run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	cid := strings.TrimSpace(string(out))
	if len(cid) > 12 {
		cid = cid[:12]
	}
	return cid, nil
}

// sandboxRuntime picks the docker --runtime for a sandbox. It defaults to gVisor
// (runsc) for VM-grade syscall isolation on the shared host kernel. Two safety
// valves: (1) the app_setting "sandbox_runtime" is an instant kill-switch — set
// it to "runc" (or "off") to drop back to the stock runtime with no redeploy;
// (2) if the chosen runtime isn't actually registered on this host's docker, we
// fall back to the default so a missing runsc can never fail sandbox creation.
// Returns "" to mean "docker's default runtime" (emit no --runtime flag).
func (e *Engine) sandboxRuntime(ctx context.Context, runner *Runner) string {
	choice := "runsc" // default: gVisor
	if e.db == nil {
		// no settings available (tests): keep the default
	} else if v, _ := e.db.GetSetting(ctx, "sandbox_runtime"); strings.TrimSpace(v) != "" {
		choice = strings.ToLower(strings.TrimSpace(v))
	}
	switch choice {
	case "runc", "off", "none", "default", "stock":
		return ""
	case "gvisor":
		choice = "runsc"
	}
	if e.dockerHasRuntime(ctx, runner, choice) {
		return choice
	}
	e.log.Warn().Str("runtime", choice).Msg("sandbox runtime not registered on host; falling back to docker default")
	return ""
}

// dockerHasRuntime reports whether docker has the named OCI runtime registered
// (e.g. "runsc" from daemon.json). Cheap check — sandboxes are created rarely.
func (e *Engine) dockerHasRuntime(ctx context.Context, runner *Runner, name string) bool {
	out, err := runner.Run(ctx, "docker", "info", "--format", "{{range $k,$v := .Runtimes}}{{$k}}\n{{end}}")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// StopSandbox stops the container but keeps it (and its volume) around so it can
// be started again.
func (e *Engine) StopSandbox(ctx context.Context, sb *db.Sandbox) error {
	return NewLocalRunner().Exec(ctx, "docker", "stop", "-t", "3", sandboxContainerName(sb.ID))
}

// StartSandbox restarts a stopped sandbox container.
func (e *Engine) StartSandbox(ctx context.Context, sb *db.Sandbox) error {
	return NewLocalRunner().Exec(ctx, "docker", "start", sandboxContainerName(sb.ID))
}

// DeleteSandbox force-removes the container and (if persistent) its volume dir.
func (e *Engine) DeleteSandbox(ctx context.Context, sb *db.Sandbox) error {
	runner := NewLocalRunner()
	err := runner.Exec(ctx, "docker", "rm", "-f", sandboxContainerName(sb.ID))
	if sb.Persist {
		runner.Exec(ctx, "rm", "-rf", e.sandboxDataDir(sb.ID))
	}
	return err
}

// ShellExecSandboxCmd returns an (unstarted) interactive-shell command into the
// sandbox container, reusing the same exec primitive as the project web terminal.
func (e *Engine) ShellExecSandboxCmd(ctx context.Context, sb *db.Sandbox) (*exec.Cmd, bool) {
	return NewLocalRunner().ExecShellCmd(ctx, sandboxContainerName(sb.ID))
}

// sandboxDataDir is the host path backing a persistent sandbox's /workspace.
func (e *Engine) sandboxDataDir(id string) string {
	short := id
	if len(id) >= 8 {
		short = id[:8]
	}
	return fmt.Sprintf("%s/sandbox-data/%s", DataRoot, short)
}

// DefaultSandboxLifetime is the hard max a sandbox runs before the reaper stops
// it, regardless of activity.
const DefaultSandboxLifetime = 8 * time.Hour
