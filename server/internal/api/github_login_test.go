package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGhFailRoutesByFlow(t *testing.T) {
	s := &Server{google: &GoogleOAuthConfig{FrontendURL: "https://app.example.com"}}

	// Repo-connect flow → Projects page with an error code.
	w := httptest.NewRecorder()
	s.ghFail(w, httptest.NewRequest("GET", "/cb", nil), "github_denied")
	if loc := w.Header().Get("Location"); loc != "https://app.example.com/projects?error=github_denied" {
		t.Fatalf("connect flow → %s", loc)
	}

	// Sign-in flow → sign-in page with a readable message, login cookie cleared.
	r := httptest.NewRequest("GET", "/cb", nil)
	r.AddCookie(&http.Cookie{Name: ghLoginCookie, Value: "1"})
	w = httptest.NewRecorder()
	s.ghFail(w, r, "github_denied")
	loc := w.Header().Get("Location")
	if !strings.HasPrefix(loc, "https://app.example.com/sign-in?error=") || !strings.Contains(loc, "cancelled") {
		t.Fatalf("login flow → %s", loc)
	}
	if c := w.Header().Get("Set-Cookie"); !strings.Contains(c, ghLoginCookie+"=;") {
		t.Fatalf("login cookie not cleared: %s", c)
	}
}
