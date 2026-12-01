package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/notify"
)

// ─────────────────────────────────────────────────────────────────────────────
// "Report a problem" — a lightweight in-app bug/feedback channel. Any signed-in
// user can file a report (message + up to 3 small image/log attachments). Each
// report is stored, drops a bell notification into every admin's inbox, and is
// e-mailed to support. Admins review and resolve them in the admin Feedback tab.
// ─────────────────────────────────────────────────────────────────────────────

const (
	feedbackMaxBody    = 8 << 20 // 8 MB request cap (attachments are base64)
	feedbackMaxMsg     = 5000
	feedbackMaxFiles   = 3
	feedbackMaxFileLen = 2_900_000 // ~2 MB of base64 per attachment
)

type createFeedbackRequest struct {
	Message     string `json:"message"`
	PageURL     string `json:"page_url"`
	Attachments []struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Data string `json:"data"`
	} `json:"attachments"`
}

// POST /api/v1/feedback
func (s *Server) handleCreateFeedback(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	if u == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, feedbackMaxBody)

	var body createFeedbackRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	msg := strings.TrimSpace(body.Message)
	if len(msg) < 2 {
		writeError(w, http.StatusBadRequest, "Please describe what went wrong.")
		return
	}
	if len(msg) > feedbackMaxMsg {
		msg = msg[:feedbackMaxMsg]
	}

	atts := make([]db.FeedbackAttachment, 0, feedbackMaxFiles)
	for _, a := range body.Attachments {
		if len(atts) >= feedbackMaxFiles {
			break
		}
		data := strings.TrimSpace(a.Data)
		if data == "" {
			continue
		}
		if len(data) > feedbackMaxFileLen {
			writeError(w, http.StatusRequestEntityTooLarge, "Each attachment must be under 2 MB.")
			return
		}
		typ := strings.ToLower(strings.TrimSpace(a.Type))
		// Only raster images or plain-text logs — never arbitrary payloads.
		// Blocks text/html and image/svg+xml, which can carry markup/script an
		// admin might open from the review tab.
		if typ == "image/svg+xml" || (!strings.HasPrefix(typ, "image/") && typ != "text/plain" && typ != "") {
			continue
		}
		name := strings.TrimSpace(a.Name)
		if len(name) > 200 {
			name = name[:200]
		}
		atts = append(atts, db.FeedbackAttachment{Name: name, Type: typ, Data: data})
	}

	pageURL := strings.TrimSpace(body.PageURL)
	if len(pageURL) > 500 {
		pageURL = pageURL[:500]
	}
	ua := r.Header.Get("User-Agent")
	if len(ua) > 400 {
		ua = ua[:400]
	}

	uid := u.ID
	id, err := s.db.CreateFeedback(r.Context(), &uid, u.Email, "", msg, pageURL, ua, atts)
	if err != nil {
		s.log.Error().Err(err).Msg("create feedback")
		writeError(w, http.StatusInternalServerError, "Could not submit your report.")
		return
	}

	// Fan-out notifications off the request path so the user gets an instant ack.
	go s.dispatchFeedback(id, u.Email, msg, pageURL, len(atts))

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// dispatchFeedback pings every admin's bell and e-mails support. Best-effort:
// failures are logged, never surfaced to the reporter.
func (s *Server) dispatchFeedback(id int64, email, msg, pageURL string, nFiles int) {
	ctx := context.Background()

	preview := msg
	if len(preview) > 140 {
		preview = preview[:140] + "…"
	}
	body := fmt.Sprintf("%s — %s", preview, email)
	if err := s.db.NotifyAdminsFeedback(ctx, "New problem report", body); err != nil {
		s.log.Error().Err(err).Msg("notify admins of feedback")
	}

	if s.emailSvc != nil {
		attLine := ""
		if nFiles > 0 {
			attLine = fmt.Sprintf("<p style=\"color:#64748b\">%d attachment(s) — view in the admin Feedback tab.</p>", nFiles)
		}
		html := fmt.Sprintf(
			`<p><strong>New problem report</strong> (#%d)</p>
			 <p><strong>From:</strong> %s</p>
			 <p><strong>Page:</strong> %s</p>
			 <p style="white-space:pre-wrap;border-left:3px solid #e2e8f0;padding-left:12px;color:#0f172a">%s</p>
			 %s
			 <p><a href="https://deployzy.com/admin?tab=feedback">Open the Feedback tab →</a></p>`,
			id, htmlEscapeSafe(email), htmlEscapeSafe(orDash(pageURL)), htmlEscapeSafe(msg), attLine)
		subject := fmt.Sprintf("[Deployzy] Problem report #%d from %s", id, email)
		if err := s.emailSvc.SendOne("support@deployzy.com", subject, notify.BroadcastEmail(subject, html)); err != nil {
			s.log.Error().Err(err).Msg("email support of feedback")
		}
	}
}

// GET /api/v1/admin/feedback?status=open|resolved|all
func (s *Server) handleAdminListFeedback(w http.ResponseWriter, r *http.Request) {
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	items, err := s.db.ListFeedback(r.Context(), status, 200)
	if err != nil {
		s.log.Error().Err(err).Msg("list feedback")
		writeError(w, http.StatusInternalServerError, "failed to load reports")
		return
	}
	open, _ := s.db.CountOpenFeedback(r.Context())
	docs, err := s.db.DocsVoteSummaries(r.Context())
	if err != nil {
		s.log.Error().Err(err).Msg("docs vote summaries")
		docs = []db.DocsVoteSummary{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"feedback": items, "open": open, "docs_votes": docs})
}

type setFeedbackStatusRequest struct {
	Status string `json:"status"`
}

// POST /api/v1/admin/feedback/{id}/status
func (s *Server) handleAdminSetFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var body setFeedbackStatusRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	status := strings.ToLower(strings.TrimSpace(body.Status))
	if status != "open" && status != "resolved" {
		writeError(w, http.StatusBadRequest, "status must be open or resolved")
		return
	}
	if err := s.db.SetFeedbackStatus(r.Context(), id, status); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update report")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
