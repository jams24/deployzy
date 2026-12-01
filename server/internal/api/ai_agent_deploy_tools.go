package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	"github.com/serverme/serverme/server/internal/db"
)

// Deployment-focused agent tools: inspect a project, fix its build settings,
// and find the user's GitHub repos. Registered in agentTools via init().

func init() {
	agentTools = append(agentTools,
		map[string]any{"type": "function", "function": map[string]any{
			"name":        "get_project",
			"description": "Get one project's full picture: status, URL, source (GitHub repo/branch, template, upload), framework, build settings (install/build/start command, root dir, Node version, port), environment variable KEYS, last deploy time and recent error lines. Use this before changing settings or diagnosing a failure.",
			"parameters": map[string]any{"type": "object", "properties": map[string]any{
				"project": map[string]any{"type": "string", "description": "project name, subdomain, or id"},
			}, "required": []string{"project"}},
		}},
		map[string]any{"type": "function", "function": map[string]any{
			"name":        "update_build_settings",
			"description": "Change how a project is built and started. Only the fields you pass change. Typical fixes: wrong start command, monorepo app in a subfolder (root_dir), app listening on a fixed port (port), needing Node 18/20/22. Call redeploy_project afterwards for it to take effect.",
			"parameters": map[string]any{"type": "object", "properties": map[string]any{
				"project":           map[string]any{"type": "string"},
				"install_cmd":       map[string]any{"type": "string", "description": "e.g. 'npm ci' (empty string = auto-detect)"},
				"build_cmd":         map[string]any{"type": "string", "description": "e.g. 'npm run build'"},
				"start_cmd":         map[string]any{"type": "string", "description": "e.g. 'node dist/server.js'"},
				"root_dir":          map[string]any{"type": "string", "description": "subfolder of the repo that holds the app, e.g. 'apps/web'"},
				"node_version":      map[string]any{"type": "string", "enum": []string{"", "18", "20", "22"}},
				"port":              map[string]any{"type": "integer", "description": "port the app listens on (0 = auto-detect / $PORT)"},
				"health_check_path": map[string]any{"type": "string", "description": "e.g. '/health' (paid plans)"},
			}, "required": []string{"project"}},
		}},
		map[string]any{"type": "function", "function": map[string]any{
			"name":        "list_github_repos",
			"description": "List the user's GitHub repositories (most recently updated first), with whether each is already deployed. Use when the user refers to a repo by name without a URL ('deploy my blog repo'), then call deploy_github with its full_name.",
			"parameters": map[string]any{"type": "object", "properties": map[string]any{
				"search": map[string]any{"type": "string", "description": "optional name filter"},
			}},
		}},
	)
}

// runAgentDeployTool handles the tools above; ok=false means "not mine".
func (s *Server) runAgentDeployTool(ctx context.Context, u *auth.AuthenticatedUser, name string, args map[string]any) (string, bool) {
	switch name {
	case "get_project":
		return s.agentGetProject(ctx, u, str(args["project"])), true
	case "update_build_settings":
		return s.agentUpdateBuildSettings(ctx, u, args), true
	case "list_github_repos":
		return s.agentListGitHubRepos(ctx, u, str(args["search"])), true
	}
	return "", false
}

func (s *Server) agentGetProject(ctx context.Context, u *auth.AuthenticatedUser, ref string) string {
	p := s.findUserProject(ctx, u.ID, ref)
	if p == nil {
		return jsonStr(map[string]any{"error": "no project matched that name"})
	}
	keys := make([]string, 0, len(p.EnvVars))
	for k := range p.EnvVars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	logs, _ := s.db.GetDeployLogs(ctx, p.ID, 300)
	var errs []string
	for i := len(logs) - 1; i >= 0 && len(errs) < 200; i-- {
		if logs[i].Level == "error" {
			errs = append(errs, logs[i].Message)
		}
	}
	if len(errs) > 8 {
		errs = errs[len(errs)-8:]
	}
	source := p.DeploySource
	if source == "" {
		source = "git"
	}
	out := map[string]any{
		"name": p.Name, "subdomain": p.Subdomain, "status": p.Status,
		"url":       fmt.Sprintf("https://%s.%s", p.Subdomain, s.deployer.AppDomain),
		"source":    source,
		"framework": p.Framework,
		"settings": map[string]any{
			"install_cmd": p.InstallCmd, "build_cmd": p.BuildCmd, "start_cmd": p.StartCmd,
			"root_dir": p.RootDir, "node_version": p.NodeVersion, "port": p.PortOverride,
			"health_check_path": p.HealthCheckPath, "dockerfile_path": p.DockerfilePath,
		},
		"env_keys":      keys,
		"recent_errors": errs,
	}
	if p.GitHubRepo != "" {
		out["github_repo"] = p.GitHubRepo
		out["branch"] = firstNonEmpty(p.GitHubBranch, p.Branch)
		out["auto_deploy"] = p.AutoDeploy
	}
	if p.LastDeployAt != nil {
		out["last_deploy_at"] = p.LastDeployAt.UTC().Format(time.RFC3339)
	}
	return jsonStr(out)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func (s *Server) agentUpdateBuildSettings(ctx context.Context, u *auth.AuthenticatedUser, args map[string]any) string {
	p := s.findUserProject(ctx, u.ID, str(args["project"]))
	if p == nil {
		return jsonStr(map[string]any{"error": "no project matched that name"})
	}
	cfg := db.BuildConfig{
		InstallCmd: p.InstallCmd, BuildCmd: p.BuildCmd, StartCmd: p.StartCmd, RootDir: p.RootDir,
		NodeVersion: p.NodeVersion, PortOverride: p.PortOverride, MemoryMB: p.MemoryMB, CPUs: p.CPUs,
		HealthCheckPath: p.HealthCheckPath, ReleaseCmd: p.ReleaseCmd, BuildMode: p.BuildMode,
		DockerfilePath: p.DockerfilePath, Services: p.Services,
	}
	var changed []string
	setStr := func(key string, dst *string) {
		if v, ok := args[key]; ok {
			nv := strings.TrimSpace(fmt.Sprint(v))
			if nv != *dst {
				*dst = nv
				changed = append(changed, key)
			}
		}
	}
	setStr("install_cmd", &cfg.InstallCmd)
	setStr("build_cmd", &cfg.BuildCmd)
	setStr("start_cmd", &cfg.StartCmd)
	setStr("root_dir", &cfg.RootDir)
	setStr("node_version", &cfg.NodeVersion)
	setStr("health_check_path", &cfg.HealthCheckPath)
	if v, ok := args["port"].(float64); ok && int(v) != cfg.PortOverride {
		cfg.PortOverride = int(v)
		changed = append(changed, "port")
	}

	// Same validation as the settings page (handleUpdateBuildConfig).
	for _, c := range []string{cfg.InstallCmd, cfg.BuildCmd, cfg.StartCmd} {
		if len(c) > 500 || strings.ContainsAny(c, "\n\r") {
			return jsonStr(map[string]any{"error": "commands must be a single line under 500 characters"})
		}
	}
	if cfg.RootDir != "" && (strings.Contains(cfg.RootDir, "..") || strings.HasPrefix(cfg.RootDir, "/") || strings.ContainsAny(cfg.RootDir, ";|&`$()")) {
		return jsonStr(map[string]any{"error": "root_dir must be a relative folder inside the repo, e.g. apps/web"})
	}
	if cfg.NodeVersion != "" && cfg.NodeVersion != "18" && cfg.NodeVersion != "20" && cfg.NodeVersion != "22" {
		return jsonStr(map[string]any{"error": "node_version must be 18, 20 or 22"})
	}
	if cfg.PortOverride < 0 || cfg.PortOverride > 65535 {
		return jsonStr(map[string]any{"error": "port must be 0-65535"})
	}
	if cfg.HealthCheckPath != "" && !strings.HasPrefix(cfg.HealthCheckPath, "/") {
		return jsonStr(map[string]any{"error": "health_check_path must start with /"})
	}
	if cfg.HealthCheckPath != p.HealthCheckPath && cfg.HealthCheckPath != "" && !billing.IsFeatureAllowed(ctx, s.db, u, "health_checks") {
		return jsonStr(map[string]any{"error": "plan_limit", "note": "Health checks need a paid plan."})
	}
	if len(changed) == 0 {
		return jsonStr(map[string]any{"status": "unchanged", "note": "Those settings already have these values."})
	}
	if err := s.db.UpdateProjectBuildConfig(ctx, p.ID, cfg); err != nil {
		return jsonStr(map[string]any{"error": "couldn't save the settings"})
	}
	return jsonStr(map[string]any{"status": "updated", "project": p.Subdomain, "changed": changed,
		"note": "Saved. Call redeploy_project for it to take effect."})
}

func (s *Server) agentListGitHubRepos(ctx context.Context, u *auth.AuthenticatedUser, search string) string {
	tok, ok := s.bestUserGitHubToken(ctx, u.ID)
	if !ok {
		return jsonStr(map[string]any{"error": "github_not_connected",
			"note": "GitHub isn't connected. Tell the user to connect it from New → Import from GitHub (or paste a public repo URL and use deploy_github)."})
	}
	var repos []ghWatchRepo
	err := ghGetJSON(ctx, tok, "https://api.github.com/user/repos?sort=updated&per_page=100&affiliation=owner,collaborator,organization_member", &repos)
	if err != nil {
		return jsonStr(map[string]any{"error": "couldn't list repositories from GitHub"})
	}
	q := strings.ToLower(strings.TrimSpace(search))
	out := []map[string]any{}
	for _, r := range repos {
		if r.Archived || (q != "" && !strings.Contains(strings.ToLower(r.FullName), q)) {
			continue
		}
		out = append(out, map[string]any{
			"full_name": r.FullName, "private": r.Private, "language": r.Language,
			"default_branch": r.DefaultBranch, "deployed": s.db.UserHasRepoProject(ctx, u.ID, r.FullName),
		})
		if len(out) == 25 {
			break
		}
	}
	return jsonStr(map[string]any{"repos": out, "count": len(out),
		"note": "Only repositories the Deployzy GitHub App can access are listed. If one is missing, the user can grant access in GitHub → Settings → Applications → Deployzy."})
}

// githubRepoInfo looks a repo up (with the user's token when available, so
// private repos resolve). notFound=true means it doesn't exist or isn't visible.
func (s *Server) githubRepoInfo(ctx context.Context, userID, fullName string) (info *ghWatchRepo, notFound bool) {
	var r ghWatchRepo
	u := "https://api.github.com/repos/" + fullName
	tok, _ := s.bestUserGitHubToken(ctx, userID)
	if err := ghGetJSONMaybeAnon(ctx, tok, u, &r); err != nil {
		return nil, strings.Contains(err.Error(), "404")
	}
	return &r, false
}

// ghGetJSONMaybeAnon is ghGetJSON that also works without a token (public data).
func ghGetJSONMaybeAnon(ctx context.Context, tok, u string, out any) error {
	if tok != "" {
		return ghGetJSON(ctx, tok, u, out)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Deployzy")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github %s: %s", u, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// existingRepoProject returns the user's project already deploying fullName.
func (s *Server) existingRepoProject(ctx context.Context, userID, fullName string) *db.Project {
	projects, _ := s.db.ListProjects(ctx, userID)
	for i := range projects {
		if strings.EqualFold(projects[i].GitHubRepo, fullName) && projects[i].ParentProjectID == nil {
			return &projects[i]
		}
	}
	return nil
}
