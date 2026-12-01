package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/notify"
)

// ── New-repo watcher ─────────────────────────────────────────────────────────
//
// Every connected GitHub account is scanned about once an hour. The first scan
// records every existing repo as a baseline (never emailed). A repo that
// appears afterwards is suggested by email once it has code in it:
//
//   - owned by the user (not forks, archives or org repos),
//   - not already deployed on Deployzy,
//   - at least repoMinAge old (gives people who deploy right away a chance to
//     do it before we nudge), and at most repoMaxAge (stale ones are dropped),
//   - at most one email per user per repoEmailGap; repos found in between are
//     batched into the next email,
//   - never when the user turned new-repo emails off.

const (
	repoWatchTick     = 10 * time.Minute
	repoWatchInterval = 55 * time.Minute // per-user rescan interval
	repoWatchBatch    = 120              // users per tick
	repoMinAge        = 30 * time.Minute
	repoMaxAge        = 7 * 24 * time.Hour
	repoEmailGap      = 24 * time.Hour
)

type ghWatchRepo struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	FullName      string    `json:"full_name"`
	Private       bool      `json:"private"`
	Fork          bool      `json:"fork"`
	Archived      bool      `json:"archived"`
	Disabled      bool      `json:"disabled"`
	IsTemplate    bool      `json:"is_template"`
	Size          int       `json:"size"`
	Language      string    `json:"language"`
	DefaultBranch string    `json:"default_branch"`
	CreatedAt     time.Time `json:"created_at"`
	PushedAt      time.Time `json:"pushed_at"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
}

func (s *Server) runRepoWatcher() {
	time.Sleep(3 * time.Minute) // let the API settle after a restart
	t := time.NewTicker(repoWatchTick)
	defer t.Stop()
	for {
		s.repoWatchSweep(context.Background())
		<-t.C
	}
}

func (s *Server) repoWatchSweep(ctx context.Context) {
	conns, err := s.db.ListRepoWatchDue(ctx, repoWatchInterval, repoWatchBatch)
	if err != nil {
		s.log.Warn().Err(err).Msg("repo watch: list connections")
		return
	}
	emailed := 0
	for _, c := range conns {
		n, err := s.repoWatchUser(ctx, c)
		if err != nil {
			s.log.Debug().Err(err).Str("user", c.UserID).Msg("repo watch: scan failed")
		}
		emailed += n
		time.Sleep(250 * time.Millisecond) // spread GitHub + SMTP load
	}
	if emailed > 0 {
		s.log.Info().Int("scanned", len(conns)).Int("emailed", emailed).Msg("repo watch sweep")
	}
}

// repoWatchUser scans one account; returns 1 if an email went out.
func (s *Server) repoWatchUser(ctx context.Context, c db.RepoWatchConn) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	baselined := c.BaselineAt != nil
	tookBaseline := false
	// Stamp the scan however it ends, so a broken token isn't retried every
	// tick. The baseline is only marked once it was actually captured.
	defer func() { _ = s.db.MarkRepoWatchChecked(context.Background(), c.UserID, tookBaseline) }()

	tok, ok := s.bestUserGitHubToken(ctx, c.UserID)
	if !ok {
		return 0, fmt.Errorf("no usable github token")
	}
	repos, err := s.listOwnedRepos(ctx, tok, c.GitHubUsername)
	if err != nil {
		return 0, err
	}
	known, err := s.db.RepoWatchStates(ctx, c.UserID)
	if err != nil {
		return 0, err
	}

	// First scan: everything that exists today is the baseline.
	if !baselined {
		for _, r := range repos {
			if _, seen := known[r.ID]; !seen {
				if err := s.db.AddRepoWatch(ctx, c.UserID, r.ID, r.FullName, "baseline", r.CreatedAt); err != nil {
					return 0, err
				}
			}
		}
		tookBaseline = true
		return 0, nil
	}

	var ready []ghWatchRepo
	for _, r := range repos {
		state, seen := known[r.ID]
		if !seen {
			state = "pending"
			if !strings.EqualFold(r.Owner.Login, c.GitHubUsername) || r.Fork || r.Archived || r.Disabled || r.CreatedAt.Before(*c.BaselineAt) {
				state = "skipped"
			}
			if err := s.db.AddRepoWatch(ctx, c.UserID, r.ID, r.FullName, state, r.CreatedAt); err != nil {
				return 0, err
			}
		}
		if state != "pending" {
			continue
		}
		age := time.Since(r.CreatedAt)
		switch {
		case s.db.UserHasRepoProject(ctx, c.UserID, r.FullName):
			_ = s.db.SetRepoWatchState(ctx, c.UserID, r.ID, "deployed")
		case age > repoMaxAge || r.Archived:
			_ = s.db.SetRepoWatchState(ctx, c.UserID, r.ID, "skipped")
		case age < repoMinAge:
			// too new; look again next scan
		case r.Size == 0 && !r.PushedAt.After(r.CreatedAt.Add(5*time.Second)):
			// still empty (no first push yet)
		default:
			ready = append(ready, r)
		}
	}
	if len(ready) == 0 {
		return 0, nil
	}

	if s.db.EmailOptedOut(ctx, c.UserID, db.EmailKindRepoAlerts) || c.Email == "" {
		for _, r := range ready {
			_ = s.db.SetRepoWatchState(ctx, c.UserID, r.ID, "skipped")
		}
		return 0, nil
	}
	if last, _ := s.db.LastRepoEmailAt(ctx, c.UserID); last != nil && time.Since(*last) < repoEmailGap {
		return 0, nil // batched into the next email
	}

	sort.Slice(ready, func(i, j int) bool { return ready[i].CreatedAt.After(ready[j].CreatedAt) })
	sugg := make([]notify.RepoSuggestion, 0, len(ready))
	for i, r := range ready {
		fw := ""
		if i < 3 {
			fw = s.detectRepoFramework(ctx, tok, r)
		}
		sugg = append(sugg, notify.RepoSuggestion{
			FullName:  r.FullName,
			Private:   r.Private,
			Language:  r.Language,
			Framework: fw,
			CreatedAt: r.CreatedAt,
			DeployURL: notify.AppURL + "/new?repo=" + url.QueryEscape(r.FullName) + "&utm_source=email&utm_campaign=new_repo",
		})
	}

	subject := "Deploy " + ready[0].FullName + " on Deployzy"
	if len(ready) > 1 {
		subject = fmt.Sprintf("%d new repositories ready to deploy", len(ready))
	}
	unsub := s.unsubURL(c.UserID, db.EmailKindRepoAlerts)
	body := notify.NewRepoEmail(c.Name, sugg, unsub)
	if err := s.emailSvc.SendOneWith(c.Email, subject, body, notify.SendOptions{ListUnsubscribe: unsub}); err != nil {
		return 0, fmt.Errorf("send: %w", err)
	}
	for _, r := range ready {
		_ = s.db.SetRepoWatchState(ctx, c.UserID, r.ID, "notified")
	}
	_ = s.db.CreateNotification(ctx, c.UserID, "info", "New repo ready to deploy",
		ready[0].FullName+" was just created on GitHub.", "/new?repo="+url.QueryEscape(ready[0].FullName))
	return 1, nil
}

// listOwnedRepos returns the newest repos the user owns: the user's own list
// (includes private repos the GitHub App can see) merged with their public
// list (covers new public repos even when the App is installed on selected
// repos only).
func (s *Server) listOwnedRepos(ctx context.Context, tok, login string) ([]ghWatchRepo, error) {
	byID := map[int64]ghWatchRepo{}
	var firstErr error
	add := func(u string) {
		var list []ghWatchRepo
		if err := ghGetJSON(ctx, tok, u, &list); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		for _, r := range list {
			byID[r.ID] = r
		}
	}
	add("https://api.github.com/user/repos?affiliation=owner&sort=created&direction=desc&per_page=30")
	if login != "" {
		add("https://api.github.com/users/" + url.PathEscape(login) + "/repos?type=owner&sort=created&direction=desc&per_page=30")
	}
	if len(byID) == 0 && firstErr != nil {
		return nil, firstErr
	}
	out := make([]ghWatchRepo, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	return out, nil
}

// detectRepoFramework guesses the framework from the repo's root file names.
func (s *Server) detectRepoFramework(ctx context.Context, tok string, r ghWatchRepo) string {
	var items []struct {
		Name string `json:"name"`
	}
	u := "https://api.github.com/repos/" + r.FullName + "/contents/"
	if r.DefaultBranch != "" {
		u += "?ref=" + url.QueryEscape(r.DefaultBranch)
	}
	if err := ghGetJSON(ctx, tok, u, &items); err != nil {
		return ""
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return frameworkFromRootFiles(names)
}

func frameworkFromRootFiles(names []string) string {
	has := map[string]bool{}
	prefix := func(p string) bool {
		for n := range has {
			if strings.HasPrefix(n, p) {
				return true
			}
		}
		return false
	}
	for _, n := range names {
		has[strings.ToLower(n)] = true
	}
	switch {
	case prefix("next.config."):
		return "Next.js"
	case prefix("nuxt.config."):
		return "Nuxt"
	case prefix("astro.config."):
		return "Astro"
	case prefix("svelte.config."):
		return "SvelteKit"
	case prefix("remix.config.") || prefix("react-router.config."):
		return "Remix"
	case prefix("vite.config."):
		return "Vite"
	case prefix("angular.json"):
		return "Angular"
	case has["manage.py"]:
		return "Django"
	case has["go.mod"]:
		return "Go"
	case has["cargo.toml"]:
		return "Rust"
	case has["gemfile"]:
		return "Ruby"
	case has["composer.json"]:
		return "PHP"
	case has["requirements.txt"] || has["pyproject.toml"]:
		return "Python"
	case has["package.json"]:
		return "Node.js"
	case has["dockerfile"]:
		return "Docker"
	case has["index.html"]:
		return "Static site"
	}
	return ""
}

func ghGetJSON(ctx context.Context, tok, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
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
