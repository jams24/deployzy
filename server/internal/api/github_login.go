package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/serverme/serverme/server/internal/deploy"
	"github.com/serverme/serverme/server/internal/notify"
)

// "Sign in / sign up with GitHub". Uses the same GitHub App and callback as
// the repo connect flow (the App only accepts its registered callback URLs);
// a short-lived cookie set here tells the callback to log the user in instead.
//
// Matching, in order: the account already linked to this GitHub user id →
// the account whose email equals the user's verified GitHub email (linked on
// the way) → a new account. The GitHub token is also saved as the account's
// GitHub connection, so a GitHub signup can deploy repos straight away.

const ghLoginCookie = "sm_gh_login"

func (s *Server) handleGitHubLoginStart(w http.ResponseWriter, r *http.Request) {
	if s.deployer == nil || s.deployer.GitHub == nil {
		redirectWithError(w, r, s.appURL(), "GitHub sign-in isn't available right now.")
		return
	}
	state := generateGHState()
	for _, c := range []*http.Cookie{
		{Name: "sm_gh_state", Value: state},
		{Name: ghLoginCookie, Value: "1"},
	} {
		c.Path, c.MaxAge, c.HttpOnly, c.Secure, c.SameSite = "/", 600, true, true, http.SameSiteLaxMode
		http.SetCookie(w, c)
	}
	redirectURI := fmt.Sprintf("https://api.%s/api/v1/github/callback", s.deployer.Domain)
	http.Redirect(w, r, s.deployer.GitHub.GetOAuthURL(state, redirectURI), http.StatusFound)
}

// ghFail reports a failed GitHub callback where the user started: the sign-in
// page for GitHub login, the Projects page for repo connect.
func (s *Server) ghFail(w http.ResponseWriter, r *http.Request, code string) {
	if c, _ := r.Cookie(ghLoginCookie); c != nil && c.Value == "1" {
		http.SetCookie(w, &http.Cookie{Name: ghLoginCookie, Value: "", Path: "/", MaxAge: -1})
		msg := map[string]string{
			"invalid_state":  "GitHub sign-in expired or was started in another browser. Please try again.",
			"github_denied":  "GitHub sign-in was cancelled.",
			"token_exchange": "GitHub didn't accept the sign-in. Please try again.",
			"user_info":      "We couldn't read your GitHub profile. Please try again.",
		}[code]
		if msg == "" {
			msg = "GitHub sign-in failed. Please try again."
		}
		redirectWithError(w, r, s.appURL(), msg)
		return
	}
	http.Redirect(w, r, s.appURL()+"/projects?error="+url.QueryEscape(code), http.StatusFound)
}

func (s *Server) finishGitHubLogin(w http.ResponseWriter, r *http.Request, tok *deploy.GitHubTokenResponse, gh *ghUser, installID int64) {
	ctx := r.Context()
	fail := func(msg string) { redirectWithError(w, r, s.appURL(), msg) }
	if gh == nil || gh.ID == 0 {
		fail("We couldn't read your GitHub profile. Please try again.")
		return
	}

	user, err := s.db.GetUserByGitHubID(ctx, gh.ID)
	if err != nil {
		fail("Something went wrong. Please try again.")
		return
	}
	isNew := false
	if user == nil {
		email := githubVerifiedEmail(ctx, tok.AccessToken, gh.Email)
		if email == "" {
			fail("Your GitHub account doesn't share a verified email with us. Make your email public on GitHub (Settings → Emails), or sign up with email or Google.")
			return
		}
		if user, err = s.db.GetUserByEmail(ctx, email); err != nil {
			fail("Something went wrong. Please try again.")
			return
		}
		if user == nil {
			// Same throwaway-domain gate as every other signup path.
			if err := validateSignupEmail(ctx, email); err != nil {
				fail(err.Error())
				return
			}
			name := strings.TrimSpace(gh.Name)
			if name == "" {
				name = gh.Login
			}
			pw := make([]byte, 32)
			rand.Read(pw)
			if user, err = s.db.CreateUser(ctx, email, name, hex.EncodeToString(pw)); err != nil {
				fail("Couldn't create your account. Please try again.")
				return
			}
			isNew = true
			s.db.GenerateAPIKey(ctx, user.ID, "default", "full")
		}
		// GitHub vouched for this address, so it's verified either way.
		if !user.EmailVerified {
			s.db.MarkEmailVerified(ctx, user.ID)
		}
		if err := s.db.LinkGitHubID(ctx, user.ID, gh.ID); err != nil {
			s.log.Warn().Err(err).Str("user", user.ID).Msg("link github id failed")
		}
	}

	if msg := s.oauthLoginBlocked(r, user.ID); msg != "" {
		fail(msg)
		return
	}

	// Connect GitHub for deploys too, unless the account already uses a
	// different GitHub login for that.
	if gc, _ := s.db.GetGitHubConnection(ctx, user.ID); gc == nil || strings.EqualFold(gc.GitHubUsername, gh.Login) {
		if err := s.db.SaveGitHubConnection(ctx, user.ID, gh.Login, tok.AccessToken, tok.RefreshToken, installID, tok.ExpiresIn, tok.RefreshTokenExpiresIn); err != nil {
			s.log.Warn().Err(err).Str("user", user.ID).Msg("save github connection on login failed")
		}
	}

	if isNew {
		if s.emailSvc != nil {
			go func(email, name string) {
				if err := s.emailSvc.SendOne(email, "Welcome to Deployzy 🚀", notify.WelcomeEmail(name)); err != nil {
					s.log.Warn().Err(err).Str("email", email).Msg("failed to send welcome email")
				}
			}(user.Email, user.Name)
		}
		s.log.Info().Str("user", user.ID).Str("github", gh.Login).Msg("new user created via GitHub")
	}

	token, err := s.jwt.Generate(user.ID, user.Email, user.Plan)
	if err != nil {
		fail("Something went wrong. Please try again.")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("%s/auth/callback?token=%s", s.appURL(), url.QueryEscape(token)), http.StatusFound)
}

// oauthLoginBlocked applies the password-login gates to OAuth sign-ins:
// suspended accounts and banned networks. Returns a user-facing message, or ""
// (and records the login) when the sign-in may proceed.
func (s *Server) oauthLoginBlocked(r *http.Request, userID string) string {
	if s.db.IsUserBlocked(r.Context(), userID) {
		return "This account has been suspended. Contact support@deployzy.com if you believe this is a mistake."
	}
	ip, country := requestIP(r), requestCountry(r)
	if s.db.IsIPBanned(r.Context(), ip) {
		return "Access from your network is not permitted."
	}
	s.db.TouchUserLogin(r.Context(), userID, ip, country)
	return ""
}

// githubVerifiedEmail returns the user's primary verified email from
// /user/emails (needs the App's "Email addresses" permission), else any other
// verified address there, else the public profile email (GitHub only lets
// users publish verified addresses). GitHub's noreply addresses are skipped:
// we can't email them.
func githubVerifiedEmail(ctx context.Context, accessToken, publicEmail string) string {
	usable := func(e string) bool {
		e = strings.ToLower(e)
		return e != "" && strings.Contains(e, "@") && !strings.HasSuffix(e, "@users.noreply.github.com")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/user/emails", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var list []struct {
				Email    string `json:"email"`
				Primary  bool   `json:"primary"`
				Verified bool   `json:"verified"`
			}
			if json.NewDecoder(resp.Body).Decode(&list) == nil {
				fallback := ""
				for _, e := range list {
					if !e.Verified || !usable(e.Email) {
						continue
					}
					if e.Primary {
						return strings.ToLower(e.Email)
					}
					if fallback == "" {
						fallback = strings.ToLower(e.Email)
					}
				}
				if fallback != "" {
					return fallback
				}
			}
		}
	}
	if usable(publicEmail) {
		return strings.ToLower(publicEmail)
	}
	return ""
}
