package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
)

// ─────────────────────────────────────────────────────────────────────────────
// Docs "Was this page helpful?" — public, anonymous, rate-limited. A vote is a
// row in docs_feedback (one per page per visitor per day). A "No" can carry an
// optional note; notes go into the regular Feedback queue so admins see them
// where they already triage reports.
// ─────────────────────────────────────────────────────────────────────────────

var docsSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9/-]{0,79}$`)

// docsVoterSalt is random per process, so a stored voter hash can't be mapped
// back to an IP. Restarting only resets same-day de-duplication.
var docsVoterSalt = func() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}()

const docsFeedbackMaxNote = 1000

type docsFeedbackRequest struct {
	Slug    string `json:"slug"`
	Helpful bool   `json:"helpful"`
	Comment string `json:"comment"`
}

// POST /api/v1/docs/feedback
func (s *Server) handleDocsFeedback(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var body docsFeedbackRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	slug := strings.Trim(strings.ToLower(strings.TrimSpace(body.Slug)), "/")
	if !docsSlugRe.MatchString(slug) {
		writeError(w, http.StatusBadRequest, "invalid page")
		return
	}

	h := sha256.New()
	h.Write(docsVoterSalt)
	h.Write([]byte(requestIP(r)))
	voter := hex.EncodeToString(h.Sum(nil))[:32]

	if err := s.db.RecordDocsVote(r.Context(), slug, body.Helpful, voter); err != nil {
		s.log.Error().Err(err).Str("slug", slug).Msg("record docs vote")
		writeError(w, http.StatusInternalServerError, "could not record feedback")
		return
	}

	note := strings.TrimSpace(body.Comment)
	if note != "" && !body.Helpful {
		if len(note) > docsFeedbackMaxNote {
			note = note[:docsFeedbackMaxNote]
		}
		pageURL := "https://docs.deployzy.com/" + slug
		ua := r.Header.Get("User-Agent")
		if len(ua) > 400 {
			ua = ua[:400]
		}
		msg := "[Docs: " + slug + "] " + note
		id, err := s.db.CreateFeedback(r.Context(), nil, "", "Docs reader", msg, pageURL, ua, nil)
		if err != nil {
			s.log.Error().Err(err).Msg("docs feedback note")
		} else {
			go s.dispatchFeedback(id, "anonymous docs reader", msg, pageURL, 0)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
