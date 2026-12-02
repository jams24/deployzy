package api

import (
	"strings"
	"testing"

	"github.com/serverme/serverme/server/internal/db"
)

func TestCanonicalArgsOrderInsensitive(t *testing.T) {
	a := canonicalArgs(map[string]any{"project": "Blog", "lines": 40.0})
	b := canonicalArgs(map[string]any{"lines": 40.0, "project": "blog"})
	if a != b {
		t.Fatalf("same call should match: %q vs %q", a, b)
	}
	if a == canonicalArgs(map[string]any{"project": "blog", "lines": 80.0}) {
		t.Fatal("different args must not match")
	}
}

func TestBuildFailureTailKeepsEarlierErrors(t *testing.T) {
	// newest-first, like GetDeployLogs
	var logs []db.DeployLog
	for i := 0; i < 60; i++ {
		logs = append(logs, db.DeployLog{Message: "noise line", Level: "info"})
	}
	logs = append(logs, db.DeployLog{Message: "Error: Cannot find module 'express'", Level: "error"})
	logs[0] = db.DeployLog{Message: "exit code 1", Level: "error"}
	tail := buildFailureTail(logs)
	if !strings.Contains(tail, "Cannot find module 'express'") {
		t.Error("early error line should be kept")
	}
	if !strings.HasSuffix(tail, "exit code 1") {
		t.Errorf("newest line should be last, got …%q", tail[len(tail)-30:])
	}
}

func TestAgentStepLabel(t *testing.T) {
	if got := agentStepLabel("get_deploy_logs", map[string]any{"project": "api-demo"}); got != "Reading deploy logs · api-demo" {
		t.Errorf("got %q", got)
	}
	if got := agentStepLabel("deploy_github", map[string]any{"repo_url": "https://github.com/a/b"}); got != "Deploying a/b" {
		t.Errorf("got %q", got)
	}
}

func TestFixPortFallback(t *testing.T) {
	cases := map[string]string{
		`const PORT = process.env.PORT || 3000;`:            `const PORT = (Number(process.env.PORT) || 3000);`,
		`const PORT = process.env.PORT ?? 8080;`:            `const PORT = (Number(process.env.PORT) || 8080);`,
		`const PORT = Number(process.env.PORT || 3000);`:    `const PORT = Number(process.env.PORT || 3000);`,
		`const p = parseInt(process.env.PORT || "3000", 10)`: `const p = parseInt(process.env.PORT || "3000", 10)`,
		`app.listen(process.env.PORT || 3000, "0.0.0.0")`:    `app.listen((Number(process.env.PORT) || 3000), "0.0.0.0")`,
	}
	for in, want := range cases {
		if got := fixPortFallback(in); got != want {
			t.Errorf("\n in: %s\ngot: %s\nwant: %s", in, got, want)
		}
	}
}
