package api

import (
	"testing"
	"time"
)

func TestPendingGitHubSingleUse(t *testing.T) {
	code := putPendingGitHub(pendingGitHub{AccessToken: "gho_x", Login: "octo"})
	if len(code) < 32 {
		t.Fatalf("code too short: %q", code)
	}
	p, ok := takePendingGitHub(code)
	if !ok || p.AccessToken != "gho_x" || p.Login != "octo" {
		t.Fatalf("first take = %+v %v", p, ok)
	}
	if _, ok := takePendingGitHub(code); ok {
		t.Fatal("code redeemed twice")
	}
	if _, ok := takePendingGitHub("nope"); ok {
		t.Fatal("unknown code accepted")
	}
	old := putPendingGitHub(pendingGitHub{AccessToken: "y"})
	pendingGHMu.Lock()
	e := pendingGH[old]
	e.expires = time.Now().Add(-time.Second)
	pendingGH[old] = e
	pendingGHMu.Unlock()
	if _, ok := takePendingGitHub(old); ok {
		t.Fatal("expired code accepted")
	}
}
