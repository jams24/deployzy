package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/billing"
	"github.com/serverme/serverme/server/internal/db"
)

// handleGitHubConnect starts the GitHub OAuth flow.
// Generates a random state, stores it in a short-lived signed cookie, and
// sends the same value as the `state` OAuth param. The callback compares
// them to prevent CSRF-driven account takeover.
func (s *Server) handleGitHubConnect(w http.ResponseWriter, r *http.Request) {
	if s.deployer == nil || s.deployer.GitHub == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub integration not configured")
		return
	}

	state := generateGHState()
	http.SetCookie(w, &http.Cookie{
		Name:     "sm_gh_state",
		Value:    state,
		Path:     "/",
		MaxAge:   600, // 10 min; OAuth hops are short
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode, // Lax required — GitHub redirects cross-site
	})

	redirectURI := fmt.Sprintf("https://api.%s/api/v1/github/callback", s.deployer.Domain)
	authURL := s.deployer.GitHub.GetOAuthURL(state, redirectURI)

	http.Redirect(w, r, authURL, http.StatusFound)
}

// handleGitHubCallback handles the OAuth callback from GitHub.
func (s *Server) handleGitHubCallback(w http.ResponseWriter, r *http.Request) {
	if s.deployer == nil || s.deployer.GitHub == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub integration not configured")
		return
	}

	// CSRF guard: the state we set in a cookie during /connect MUST match the
	// `state` param GitHub echoes back. A missing or mismatched state means
	// the callback wasn't triggered by our own /connect flow.
	stateParam := r.URL.Query().Get("state")
	stateCookie, _ := r.Cookie("sm_gh_state")
	if stateParam == "" || stateCookie == nil || stateCookie.Value == "" ||
		subtle.ConstantTimeCompare([]byte(stateParam), []byte(stateCookie.Value)) != 1 {
		s.log.Warn().Msg("GitHub OAuth state mismatch — possible CSRF attempt")
		s.ghFail(w, r, "invalid_state")
		return
	}
	// Consume the cookie so it can't be replayed.
	http.SetCookie(w, &http.Cookie{Name: "sm_gh_state", Value: "", Path: "/", MaxAge: -1})

	code := r.URL.Query().Get("code")
	if code == "" {
		s.ghFail(w, r, "github_denied")
		return
	}

	// Exchange code for token
	tokenResp, err := s.deployer.GitHub.ExchangeCodeForToken(code)
	if err != nil || tokenResp.AccessToken == "" {
		s.log.Error().Err(err).Msg("GitHub token exchange failed")
		s.ghFail(w, r, "token_exchange")
		return
	}

	// Get GitHub user info
	ghUser, err := getGitHubUser(tokenResp.AccessToken)
	if err != nil {
		s.log.Error().Err(err).Msg("GitHub user info failed")
		s.ghFail(w, r, "user_info")
		return
	}

	// Find installation ID for this user
	installID := int64(0)
	if s.deployer != nil && s.deployer.GitHub != nil {
		installations, _ := s.deployer.GitHub.GetInstallations()
		for _, inst := range installations {
			if acct, ok := inst["account"].(map[string]interface{}); ok {
				if login, ok := acct["login"].(string); ok && login == ghUser.Login {
					if id, ok := inst["id"].(float64); ok {
						installID = int64(id)
					}
				}
			}
		}
	}

	// "Sign in with GitHub" reuses this callback (GitHub only allows the
	// callback URLs registered on the App); the start endpoint marks the flow.
	if c, _ := r.Cookie(ghLoginCookie); c != nil && c.Value == "1" {
		http.SetCookie(w, &http.Cookie{Name: ghLoginCookie, Value: "", Path: "/", MaxAge: -1})
		s.finishGitHubLogin(w, r, tokenResp, ghUser, installID)
		return
	}

	// Hand the dashboard a one-time code, NOT the token: anything in a URL ends
	// up in browser history, Cloudflare logs and Referer headers. The signed-in
	// dashboard redeems the code (POST /github/connect {code}) and the server
	// binds the connection to that user. Lands on the app host, where the
	// dashboard session lives (the root domain has no token since the move to
	// app.deployzy.com, which is what broke GitHub connect).
	oneTime := putPendingGitHub(pendingGitHub{
		AccessToken: tokenResp.AccessToken, RefreshToken: tokenResp.RefreshToken,
		Login: ghUser.Login, InstallationID: installID,
		ExpiresIn: tokenResp.ExpiresIn, RefreshExpiresIn: tokenResp.RefreshTokenExpiresIn,
	})
	http.Redirect(w, r, s.appURL()+"/projects?github_code="+url.QueryEscape(oneTime), http.StatusFound)
}

// appURL is the dashboard origin (https://app.deployzy.com in production),
// from --frontend-url, falling back to app.<domain>.
func (s *Server) appURL() string {
	if s.google != nil && s.google.FrontendURL != "" {
		return strings.TrimRight(s.google.FrontendURL, "/")
	}
	if s.deployer != nil && s.deployer.Domain != "" {
		return "https://app." + s.deployer.Domain
	}
	return "https://app.deployzy.com"
}

// pendingGitHub holds a finished OAuth exchange until the dashboard redeems
// its one-time code. In memory: codes live 10 minutes and a restart only means
// the user clicks Connect again.
type pendingGitHub struct {
	AccessToken, RefreshToken, Login string
	InstallationID                   int64
	ExpiresIn, RefreshExpiresIn      int
	expires                          time.Time
}

var (
	pendingGHMu sync.Mutex
	pendingGH   = map[string]pendingGitHub{}
)

func putPendingGitHub(p pendingGitHub) string {
	code := generateGHState()
	p.expires = time.Now().Add(10 * time.Minute)
	pendingGHMu.Lock()
	defer pendingGHMu.Unlock()
	for k, v := range pendingGH { // opportunistic sweep; the map stays tiny
		if time.Now().After(v.expires) {
			delete(pendingGH, k)
		}
	}
	pendingGH[code] = p
	return code
}

// takePendingGitHub returns and deletes the entry (single use).
func takePendingGitHub(code string) (pendingGitHub, bool) {
	pendingGHMu.Lock()
	defer pendingGHMu.Unlock()
	p, ok := pendingGH[code]
	delete(pendingGH, code)
	if !ok || time.Now().After(p.expires) {
		return pendingGitHub{}, false
	}
	return p, true
}

// handleGitHubSaveConnection saves the GitHub connection for the authenticated user.
func (s *Server) handleGitHubSaveConnection(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)

	var req struct {
		Code                  string `json:"code"` // one-time code from the OAuth callback
		AccessToken           string `json:"access_token"`
		RefreshToken          string `json:"refresh_token"`
		GitHubUsername        string `json:"github_username"`
		InstallationID        int64  `json:"installation_id"`
		ExpiresIn             int    `json:"expires_in"`
		RefreshTokenExpiresIn int    `json:"refresh_token_expires_in"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Code != "" {
		p, ok := takePendingGitHub(req.Code)
		if !ok {
			writeError(w, http.StatusBadRequest, "GitHub connection link expired — click Connect GitHub again")
			return
		}
		req.AccessToken, req.RefreshToken, req.GitHubUsername = p.AccessToken, p.RefreshToken, p.Login
		req.InstallationID, req.ExpiresIn, req.RefreshTokenExpiresIn = p.InstallationID, p.ExpiresIn, p.RefreshExpiresIn
	}
	if req.AccessToken == "" {
		writeError(w, http.StatusBadRequest, "access_token required")
		return
	}

	err := s.db.SaveGitHubConnection(r.Context(), u.ID, req.GitHubUsername, req.AccessToken, req.RefreshToken, req.InstallationID, req.ExpiresIn, req.RefreshTokenExpiresIn)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save connection")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "connected"})
}

// handleGitHubStatus returns the user's GitHub connection status.
// Also surfaces expiry + whether the user has to reconnect, so the UI can
// show a proactive "your token expires in N hours" banner instead of
// silently failing the next action.
func (s *Server) handleGitHubStatus(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	gc, _ := s.db.GetGitHubConnection(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, s.githubStatusFor(r.Context(), gc))
}

// handleGitHubDisconnect removes the GitHub connection.
func (s *Server) handleGitHubDisconnect(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	s.db.DeleteGitHubConnection(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

// handleGitHubRepos lists the user's GitHub repos. Must use the USER OAuth
// token — /user/repos is a user-scope endpoint that rejects installation
// tokens (GitHub returns an empty list + 403 semantics, which previously
// surfaced in the UI as a persistent "no repos found" state even after
// disconnect/reconnect).
func (s *Server) handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	token, ok := s.bestUserGitHubToken(r.Context(), u.ID)
	if !ok {
		writeError(w, http.StatusUnauthorized, "GitHub connection expired — please reconnect")
		return
	}

	repos, err := s.deployer.GitHub.ListUserRepos(token)
	if err != nil {
		// Refresh may have silently succeeded but list still failed — could be
		// a revoked install or GitHub 5xx. If the error looks like a 401,
		// invalidate the installation cache so next call re-fetches.
		if gc, _ := s.db.GetGitHubConnection(r.Context(), u.ID); gc != nil && gc.InstallationID > 0 {
			s.deployer.GitHub.InvalidateInstallationToken(gc.InstallationID)
		}
		writeError(w, http.StatusInternalServerError, "failed to list repos")
		return
	}

	// Filter out private repos for users whose plan doesn't include them.
	// This prevents free-tier users from accidentally picking a private repo
	// that would fail at clone time due to missing token scope.
	if !billing.IsFeatureAllowed(r.Context(), s.db, u, "private_repos") {
		filtered := repos[:0]
		for _, repo := range repos {
			if !repo.Private {
				filtered = append(filtered, repo)
			}
		}
		repos = filtered
	}

	writeJSON(w, http.StatusOK, repos)
}

// handleGitHubCommits lists the 20 most recent commits for a repo+branch.
// Used by the UI's "Select Commit" dropdown for pin/rollback deploys.
func (s *Server) handleGitHubCommits(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	repo := r.URL.Query().Get("repo")
	branch := r.URL.Query().Get("branch")
	if repo == "" || branch == "" {
		writeError(w, http.StatusBadRequest, "repo and branch are required")
		return
	}

	// Use user token — /repos/:owner/:repo/commits works with either token,
	// but the user token covers more cases (public repos + repos user has
	// access to without the app being installed).
	token, ok := s.bestUserGitHubToken(r.Context(), u.ID)
	if !ok {
		writeError(w, http.StatusUnauthorized, "GitHub connection expired — please reconnect")
		return
	}

	commits, err := s.deployer.GitHub.ListCommits(token, repo, branch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list commits")
		return
	}
	writeJSON(w, http.StatusOK, commits)
}

// handleGitHubContents lists directories/files at a path in a repo, powering the
// "Select Base Directory" picker. Defaults to the repo root; `path` drills in.
func (s *Server) handleGitHubContents(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	repo := r.URL.Query().Get("repo")
	branch := r.URL.Query().Get("branch")
	path := r.URL.Query().Get("path") // optional — empty means repo root
	if repo == "" {
		writeError(w, http.StatusBadRequest, "repo is required")
		return
	}

	token, ok := s.bestUserGitHubToken(r.Context(), u.ID)
	if !ok {
		writeError(w, http.StatusUnauthorized, "GitHub connection expired — please reconnect")
		return
	}

	entries, err := s.deployer.GitHub.ListRepoContents(token, repo, path, branch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list directory contents")
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

// handleGitHubWebhook processes push events for auto-deploy.
func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	// Verify webhook signature if secret is configured
	if s.deployer != nil && s.deployer.GitHub != nil {
		sig := r.Header.Get("X-Hub-Signature-256")
		if !s.deployer.GitHub.VerifyWebhookSignature(body, sig) {
			s.log.Warn().Msg("GitHub webhook signature verification failed")
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}

	event := r.Header.Get("X-GitHub-Event")
	if event == "ping" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"pong"}`))
		return
	}
	if event == "pull_request" {
		s.handlePullRequestEvent(w, r, body)
		return
	}
	if event != "" && event != "push" {
		w.WriteHeader(http.StatusOK)
		return
	}

	var payload struct {
		Ref        string `json:"ref"`
		After      string `json:"after"` // SHA of the new branch tip after this push
		Repository struct {
			FullName string `json:"full_name"`
			CloneURL string `json:"clone_url"`
		} `json:"repository"`
	}
	json.Unmarshal(body, &payload)

	if payload.Repository.FullName == "" {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Extract pushed branch name from ref (refs/heads/main → main)
	pushedBranch := strings.TrimPrefix(payload.Ref, "refs/heads/")

	// Sanity-check the pushed SHA before we interpolate it into `git checkout`.
	// Empty / non-hex → fall back to deploying the branch tip.
	pushedSHA := ""
	if isHexSHA(payload.After) {
		pushedSHA = payload.After
	}

	s.log.Info().Str("repo", payload.Repository.FullName).Str("branch", pushedBranch).Str("sha", pushedSHA).Msg("GitHub push webhook")

	// Find all projects linked to this repo with auto_deploy enabled
	projects, _ := s.db.GetProjectsByGitHubRepo(r.Context(), payload.Repository.FullName)
	if len(projects) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}

	deployed := 0
	for _, project := range projects {
		// Branch filter: only deploy if the pushed branch matches the project's configured branch
		projectBranch := project.GitHubBranch
		if projectBranch == "" {
			projectBranch = project.Branch
		}
		if projectBranch == "" {
			projectBranch = "main"
		}
		if pushedBranch != projectBranch {
			s.log.Debug().Str("project", project.ID).Str("pushed", pushedBranch).Str("expected", projectBranch).Msg("skipping — branch mismatch")
			continue
		}

		// Pin to the pushed SHA (not the previously-deployed one, which the
		// engine otherwise checks out and causes "redeploys old code" bugs
		// after a new push). If the payload is missing the SHA, clear the
		// pin so the engine does a shallow clone of the current branch tip.
		p := project // capture for goroutine
		p.CommitSHA = pushedSHA
		s.db.UpdateProjectCommitSHA(r.Context(), p.ID, pushedSHA)

		// Get a fresh GitHub token for cloning (auto-refreshes + cached).
		if token, ok := s.bestGitHubToken(r.Context(), p.UserID); ok {
			p.RepoURL = fmt.Sprintf("https://x-access-token:%s@github.com/%s.git", token, payload.Repository.FullName)
		}

		s.log.Info().Str("project", p.ID).Str("repo", payload.Repository.FullName).Str("branch", pushedBranch).Str("sha", pushedSHA).Msg("auto-deploying on push")
		go func() {
			ctx := context.Background()
			if err := s.deployer.Deploy(ctx, &p); err != nil {
				s.log.Error().Err(err).Str("project", p.ID).Msg("auto-deploy failed")
			}
		}()
		deployed++
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(fmt.Sprintf(`{"status":"deploying","count":%d}`, deployed)))
}

// handlePullRequestEvent handles opened/reopened/synchronize/closed events to
// manage preview deployments. One preview child-project per (parent, PR#).
// Signature verification has already happened in the caller.
func (s *Server) handlePullRequestEvent(w http.ResponseWriter, r *http.Request, body []byte) {
	var payload struct {
		Action      string `json:"action"`
		Number      int    `json:"number"`
		PullRequest struct {
			Title string `json:"title"`
			Head  struct {
				Ref string `json:"ref"` // branch name on the fork/head repo
				SHA string `json:"sha"`
			} `json:"head"`
		} `json:"pull_request"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	if payload.Repository.FullName == "" || payload.Number == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}

	s.log.Info().Str("repo", payload.Repository.FullName).Int("pr", payload.Number).Str("action", payload.Action).Msg("PR event")

	// Find parent projects linked to this repo that have previews enabled.
	parents, _ := s.db.GetProjectsByGitHubRepo(r.Context(), payload.Repository.FullName)
	for _, parent := range parents {
		parent := parent
		if !parent.PreviewEnabled || parent.ParentProjectID != nil {
			continue // either disabled, or this IS a preview (no nested previews)
		}
		switch payload.Action {
		case "opened", "reopened", "synchronize", "edited":
			go s.deployPreview(parent, payload.Number, payload.PullRequest.Title, payload.PullRequest.Head.Ref, payload.PullRequest.Head.SHA, payload.Repository.FullName)
		case "closed":
			go s.teardownPreview(parent.ID, payload.Number)
		}
	}
	w.WriteHeader(http.StatusOK)
}

// deployPreview creates (if needed) and redeploys the preview project for a PR.
func (s *Server) deployPreview(parent db.Project, prNumber int, prTitle, branch, sha, repoFull string) {
	ctx := context.Background()

	// Find or create the preview child project.
	preview, _ := s.db.GetPreviewByPR(ctx, parent.ID, prNumber)
	if preview == nil {
		// Plan-cap check: max active previews. Done before insert so we don't
		// create a child project we can't deploy.
		user, _ := s.db.GetUserByID(ctx, parent.UserID)
		if user != nil {
			isAdmin, _ := s.db.IsUserAdmin(ctx, user.ID)
			if !isAdmin {
				limits, _ := s.db.GetPlanLimits(ctx, user.Plan)
				if limits != nil && !db.Unlimited(limits.MaxPreviewDeploys) {
					active, _ := s.db.CountActivePreviewsForUser(ctx, user.ID)
					if active >= limits.MaxPreviewDeploys {
						s.log.Warn().Str("user", user.ID).Int("pr", prNumber).Int("active", active).Int("max", limits.MaxPreviewDeploys).Msg("preview cap reached — skipping")
						return
					}
				}
				// Per-plan feature flag: previews can be off entirely.
				if limits != nil && !limits.AllowPreviews {
					s.log.Debug().Str("user", user.ID).Msg("previews not allowed on this plan")
					return
				}
			}
		}
		subdomain := previewSubdomain(parent.Subdomain, prNumber)
		p, err := s.db.CreatePreviewProject(ctx, &parent, prNumber, prTitle, branch, subdomain)
		if err != nil {
			s.log.Error().Err(err).Str("parent", parent.ID).Int("pr", prNumber).Msg("create preview failed")
			return
		}
		preview = p
	} else {
		// Update branch + title if the PR was retargeted or renamed.
		if preview.Branch != branch || preview.PRTitle != prTitle {
			s.db.UpdateProjectConfig(ctx, preview.ID, preview.RepoURL, branch, preview.BuildCmd, preview.StartCmd, preview.EnvVars)
			// pr_title isn't in UpdateProjectConfig — direct update:
			s.db.Pool.Exec(ctx, `UPDATE projects SET pr_title = $2, branch = $3 WHERE id = $1`, preview.ID, prTitle, branch)
			preview.Branch = branch
			preview.PRTitle = prTitle
		}
	}

	// Pin to the PR head SHA so subsequent pushes to the PR redeploy cleanly.
	s.db.UpdateProjectCommitSHA(ctx, preview.ID, sha)
	preview.CommitSHA = sha

	// Inject auth token into repo URL for private repos (matches the push flow).
	if token, ok := s.bestGitHubToken(ctx, preview.UserID); ok {
		preview.RepoURL = fmt.Sprintf("https://x-access-token:%s@github.com/%s.git", token, repoFull)
	}

	if err := s.deployer.Deploy(ctx, preview); err != nil {
		s.log.Error().Err(err).Str("preview", preview.ID).Msg("preview deploy failed")
		return
	}

	// Refetch after deploy to get the post-deploy status + container_port.
	fresh, _ := s.db.GetProject(ctx, preview.ID)
	if fresh == nil {
		return
	}
	s.postOrEditPRComment(ctx, fresh, repoFull)
}

// teardownPreview stops + removes the preview project (and its container) when
// a PR closes. Leaves history in place by letting the existing delete path
// handle container + DB cleanup.
func (s *Server) teardownPreview(parentID string, prNumber int) {
	ctx := context.Background()
	preview, _ := s.db.GetPreviewByPR(ctx, parentID, prNumber)
	if preview == nil {
		return
	}
	s.log.Info().Str("preview", preview.ID).Int("pr", prNumber).Msg("tearing down preview")
	// Stop container + remove
	if s.deployer != nil {
		_ = s.deployer.Stop(ctx, preview)
	}
	// Hard delete: removes DB row + cascades deploy_logs (FK ON DELETE CASCADE).
	s.db.DeleteProject(ctx, preview.ID, preview.UserID)
}

// postOrEditPRComment posts (or edits) the preview-URL comment on the PR.
// Uses pr_comment_id to decide whether to POST or PATCH.
func (s *Server) postOrEditPRComment(ctx context.Context, preview *db.Project, repoFull string) {
	if s.deployer == nil || s.deployer.GitHub == nil {
		return
	}
	token, ok := s.bestGitHubToken(ctx, preview.UserID)
	if !ok {
		return
	}

	domain := "deployzy.com"
	if s.deployer.Domain != "" {
		domain = s.deployer.Domain
	}
	url := fmt.Sprintf("https://%s.%s", preview.Subdomain, domain)

	statusEmoji := "🚀"
	statusText := "Preview deployed"
	if preview.Status != "running" {
		statusEmoji = "⚠️"
		statusText = fmt.Sprintf("Preview status: %s", preview.Status)
	}
	sha := preview.CommitSHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	body := fmt.Sprintf("%s **%s**\n\n- **URL**: %s\n- **Commit**: `%s`\n- **Status**: `%s`\n\n_Automatically deployed by [Deployzy](https://%s) when this PR is updated. Closed PRs are torn down automatically._",
		statusEmoji, statusText, url, sha, preview.Status, domain,
	)

	if preview.PRCommentID > 0 {
		if err := s.deployer.GitHub.UpdateIssueComment(token, repoFull, preview.PRCommentID, body); err == nil {
			return
		}
		// Fall through and POST a new one if the update failed (e.g. user deleted it).
	}
	id, err := s.deployer.GitHub.PostIssueComment(token, repoFull, preview.PRNumber, body)
	if err != nil {
		s.log.Warn().Err(err).Int("pr", preview.PRNumber).Msg("post PR comment failed")
		return
	}
	s.db.UpdatePreviewCommentID(ctx, preview.ID, id)
}

// previewSubdomain builds a safe subdomain for a PR's preview:
//
//	<parent-subdomain>-pr-<number>    e.g. "myapp-pr-42"
//
// Capped at 63 chars to stay within DNS limits; if the parent's subdomain is
// too long we truncate it.
func previewSubdomain(parent string, pr int) string {
	suffix := fmt.Sprintf("-pr-%d", pr)
	max := 63 - len(suffix)
	if len(parent) > max {
		parent = parent[:max]
	}
	return parent + suffix
}

type ghUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"` // public profile email; GitHub only allows verified ones
}

func getGitHubUser(accessToken string) (*ghUser, error) {
	req, _ := http.NewRequest("GET", "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var user ghUser
	json.NewDecoder(resp.Body).Decode(&user)
	return &user, nil
}

func generateGHState() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
