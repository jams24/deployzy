package deploy

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/serverme/serverme/server/internal/db"
)

// SANDBOX_LIVE=1 on the primary: creates an agents sandbox with a fake key and
// checks the key reaches the container env but not docker's argv.
func TestAgentsSandboxLive(t *testing.T) {
	if os.Getenv("SANDBOX_LIVE") != "1" {
		t.Skip("set SANDBOX_LIVE=1")
	}
	e := &Engine{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sb := &db.Sandbox{ID: "livetest-agents-0000", UserID: "test", Image: "agents", MemoryMB: 1024, CPULimit: 1, Persist: true,
		Env: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-fake-123", "EVIL": "x"}}
	defer exec.Command("docker", "rm", "-f", sandboxContainerName(sb.ID)).Run()
	defer os.RemoveAll(e.sandboxDataDir(sb.ID))
	if _, err := e.CreateSandbox(ctx, sb); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("docker", "exec", sandboxContainerName(sb.ID), "sh", "-c", "echo $ANTHROPIC_API_KEY/$EVIL/$HOME; mkdir -p $HOME && touch $HOME/.claude.json && ls -a /workspace").CombinedOutput()
	t.Logf("%s", out)
	if !strings.Contains(string(out), "sk-ant-fake-123///workspace/.home") || !strings.Contains(string(out), ".home") {
		t.Fatalf("env not as expected: %s", out)
	}
	args, _ := exec.Command("docker", "inspect", "-f", "{{json .Args}}", sandboxContainerName(sb.ID)).CombinedOutput()
	if strings.Contains(string(args), "sk-ant") {
		t.Fatal("key leaked into argv")
	}
}
