package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/serverme/serverme/server/internal/db"
	"github.com/serverme/serverme/server/internal/notify"
)

type broadcastRequest struct {
	Subject  string `json:"subject"`
	HTMLBody string `json:"html_body"`
	Audience string `json:"audience"` // "all", "free", "pro"
}

func (s *Server) handleAdminBroadcast(w http.ResponseWriter, r *http.Request) {
	if s.emailSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "email service not configured")
		return
	}

	var req broadcastRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.HTMLBody = strings.TrimSpace(req.HTMLBody)
	if req.Subject == "" || req.HTMLBody == "" {
		writeError(w, http.StatusBadRequest, "subject and html_body are required")
		return
	}
	if req.Audience == "" {
		req.Audience = "all"
	}

	recipients, err := s.db.AdminGetEmailRecipients(r.Context(), req.Audience)
	if err != nil {
		s.log.Error().Err(err).Msg("get email recipients")
		writeError(w, http.StatusInternalServerError, "failed to load recipients")
		return
	}

	// Send one individual email per recipient so nobody sees others' addresses.
	// Pause every 10 sends to stay within Brevo's rate limits.
	sent, failed := 0, 0

	for i, rcpt := range recipients {
		// Wrapped per recipient: each copy carries that user's own one-click
		// unsubscribe link (footer + List-Unsubscribe header).
		unsub := s.unsubURL(rcpt.ID, db.EmailKindProductUpdates)
		body := notify.BroadcastEmailFor(req.Subject, req.HTMLBody, unsub)
		if err := s.emailSvc.SendOneWith(rcpt.Email, req.Subject, body, notify.SendOptions{ListUnsubscribe: unsub}); err != nil {
			s.log.Warn().Err(err).Str("to", rcpt.Email).Msg("broadcast send failed")
			failed++
		} else {
			sent++
		}
		if (i+1)%10 == 0 {
			time.Sleep(200 * time.Millisecond)
		}
	}

	s.log.Info().
		Int("sent", sent).
		Int("failed", failed).
		Str("audience", req.Audience).
		Str("subject", req.Subject).
		Msg("broadcast complete")

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"sent":   sent,
		"failed": failed,
		"total":  len(recipients),
	})
}

// handleAdminBroadcastPreview returns the recipient count for a given audience.
func (s *Server) handleAdminBroadcastPreview(w http.ResponseWriter, r *http.Request) {
	audience := r.URL.Query().Get("audience")
	if audience == "" {
		audience = "all"
	}

	recipients, err := s.db.AdminGetEmailRecipients(r.Context(), audience)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count recipients")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"count":    len(recipients),
		"audience": audience,
	})
}

// ── In-app bell broadcast ─────────────────────────────────────────────────────

type notifyBroadcastRequest struct {
	Type     string `json:"type"` // info|success|warning|error
	Title    string `json:"title"`
	Body     string `json:"body"`
	Link     string `json:"link"`
	Audience string `json:"audience"` // "all", "free", "pro"
}

// handleAdminNotifyBroadcast writes one in-app notification into every targeted
// user's bell inbox in a single query. Admin only (route is under the admin
// group). Independent of email — the dashboard can call this, the email
// broadcast, or both.
func (s *Server) handleAdminNotifyBroadcast(w http.ResponseWriter, r *http.Request) {
	var req notifyBroadcastRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Body = strings.TrimSpace(req.Body)
	req.Link = strings.TrimSpace(req.Link)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	switch strings.ToLower(strings.TrimSpace(req.Type)) {
	case "info", "success", "warning", "error":
		req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	default:
		req.Type = "info"
	}
	if req.Audience == "" {
		req.Audience = "all"
	}

	n, err := s.db.BroadcastNotification(r.Context(), req.Type, req.Title, req.Body, req.Link, req.Audience)
	if err != nil {
		s.log.Error().Err(err).Msg("notify broadcast")
		writeError(w, http.StatusInternalServerError, "failed to send")
		return
	}
	s.log.Info().Int64("sent", n).Str("audience", req.Audience).Str("title", req.Title).Msg("in-app broadcast complete")
	writeJSON(w, http.StatusOK, map[string]interface{}{"sent": n})
}
