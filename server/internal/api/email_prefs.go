package api

import (
	"crypto/hmac"
	"net/http"
	"net/url"
	"strings"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
)

// ── Signed unsubscribe links ─────────────────────────────────────────────────
//
// Optional emails (new-repo suggestions, deploy alerts, product updates) carry
// a one-click unsubscribe link that works without signing in. The link is
// HMAC-signed over user + kind, so it can't be forged for someone else.

func (s *Server) unsubToken(userID, kind string) string {
	return s.jwt.MAC("unsub:" + userID + ":" + kind)
}

// unsubURL is the public unsubscribe link for one user and email kind.
func (s *Server) unsubURL(userID, kind string) string {
	q := url.Values{"u": {userID}, "k": {kind}, "t": {s.unsubToken(userID, kind)}}
	return "https://api." + s.baseDomain() + "/api/v1/email/unsubscribe?" + q.Encode()
}

func (s *Server) baseDomain() string {
	if s.cfDomain != "" {
		return s.cfDomain
	}
	return "deployzy.com"
}

var emailKindLabels = map[string]string{
	db.EmailKindRepoAlerts:     "new-repository suggestions",
	db.EmailKindDeployFailed:   "deploy-failure alerts",
	db.EmailKindProductUpdates: "product updates",
}

// handleEmailUnsubscribe: GET shows a confirm page (link scanners prefetch
// GETs, so a GET must never change state); POST unsubscribes. Mail clients'
// one-click unsubscribe (RFC 8058) POSTs to the same URL.
func (s *Server) handleEmailUnsubscribe(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	userID, kind, tok := q.Get("u"), q.Get("k"), q.Get("t")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src https:; form-action 'self'")
	if !db.ValidEmailKind(kind) || userID == "" || !hmac.Equal([]byte(tok), []byte(s.unsubToken(userID, kind))) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(unsubPage("This link isn’t valid", "It may have been copied incompletely. You can manage every email from your notification settings.", "", "")))
		return
	}
	label := emailKindLabels[kind]
	if r.Method == http.MethodPost {
		if err := s.db.SetEmailOptOut(r.Context(), userID, kind, true); err != nil {
			s.log.Error().Err(err).Str("user", userID).Msg("unsubscribe failed")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(unsubPage("Something went wrong", "We couldn’t update your preferences. Please try again, or turn these emails off in your notification settings.", "", "")))
			return
		}
		w.Write([]byte(unsubPage("You’re unsubscribed", "You won’t get "+label+" from Deployzy any more. Account, security and billing emails still arrive.", "", "")))
		return
	}
	w.Write([]byte(unsubPage("Unsubscribe from "+label+"?", "You’ll stop getting these emails. Account, security and billing emails still arrive.", r.URL.RequestURI(), "Unsubscribe")))
}

// unsubPage renders the small standalone confirm/done page.
func unsubPage(title, body, action, buttonLabel string) string {
	form := ""
	if action != "" {
		form = `<form method="post" action="` + htmlEscapeSafe(action) + `"><button type="submit">` + buttonLabel + `</button></form>`
	}
	return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Email preferences · Deployzy</title>
<style>
body{margin:0;background:#F3F4F6;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#3F4654;}
main{max-width:440px;margin:12vh auto 0;padding:0 16px;}
.card{background:#fff;border:1px solid #E5E7EB;border-radius:12px;padding:32px;}
h1{margin:0 0 8px;font-size:19px;line-height:1.3;color:#0B0D12;font-weight:600;}
p{margin:0 0 20px;font-size:14px;line-height:1.6;}
button{background:#2B59FF;color:#fff;border:0;border-radius:8px;padding:10px 18px;font-size:14px;font-weight:600;cursor:pointer;}
a{color:#6B7280;font-size:13px;}
img{display:block;margin:0 0 20px 2px;}
</style></head><body><main>
<img src="https://deployzy.com/email/logo.png" width="141" height="24" alt="Deployzy">
<div class="card"><h1>` + htmlEscapeSafe(title) + `</h1><p>` + htmlEscapeSafe(body) + `</p>` + form + `</div>
<p style="margin-top:16px;padding-left:2px;"><a href="https://app.deployzy.com/notifications">Manage all email preferences</a></p>
</main></body></html>`
}

// GET /users/me/email-prefs → {"repo_alerts":true,...}
func (s *Server) handleGetEmailPrefs(w http.ResponseWriter, r *http.Request) {
	prefs, err := s.db.EmailPrefs(r.Context(), auth.GetUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load email preferences")
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

// PUT /users/me/email-prefs {"repo_alerts":false} — any subset of kinds.
func (s *Server) handleUpdateEmailPrefs(w http.ResponseWriter, r *http.Request) {
	var req map[string]bool
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	uid := auth.GetUser(r).ID
	for k, on := range req {
		k = strings.TrimSpace(k)
		if !db.ValidEmailKind(k) {
			writeError(w, http.StatusBadRequest, "unknown email type: "+k)
			return
		}
		if err := s.db.SetEmailOptOut(r.Context(), uid, k, !on); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save email preferences")
			return
		}
	}
	s.handleGetEmailPrefs(w, r)
}
