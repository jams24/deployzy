package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// A single site-wide announcement banner (Black-Friday-style), stored as JSON in
// app_settings and shown across the dashboard until the viewer dismisses it.
const settingAnnouncement = "announcement"

type announcement struct {
	ID        string `json:"id"`
	Type      string `json:"type,omitempty"` // info | success | warning | danger
	Message   string `json:"message"`
	LinkURL   string `json:"linkUrl,omitempty"`
	LinkLabel string `json:"linkLabel,omitempty"`
	Enabled   bool   `json:"enabled"`
}

func (s *Server) loadAnnouncement(ctx context.Context) announcement {
	var a announcement
	if v, _ := s.db.GetSetting(ctx, settingAnnouncement); v != "" {
		_ = json.Unmarshal([]byte(v), &a)
	}
	return a
}

// GET /api/v1/announcement — PUBLIC. The current banner, or {enabled:false} when
// nothing is live. No auth: the banner shows on the dashboard before anything
// heavy loads, and leaking a marketing message is harmless.
func (s *Server) handleGetAnnouncement(w http.ResponseWriter, r *http.Request) {
	a := s.loadAnnouncement(r.Context())
	if !a.Enabled || strings.TrimSpace(a.Message) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// GET /api/v1/admin/announcement — the raw stored banner for the admin editor.
func (s *Server) handleAdminGetAnnouncement(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.loadAnnouncement(r.Context()))
}

// PUT /api/v1/admin/announcement — set/replace the banner. A fresh id is minted
// on every save so a banner that viewers previously dismissed re-appears for
// everyone (dismissal is keyed by id in the browser).
func (s *Server) handleAdminSetAnnouncement(w http.ResponseWriter, r *http.Request) {
	var body announcement
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	body.Message = strings.TrimSpace(body.Message)
	body.LinkURL = strings.TrimSpace(body.LinkURL)
	body.LinkLabel = strings.TrimSpace(body.LinkLabel)
	if body.LinkLabel == "" && body.LinkURL != "" {
		body.LinkLabel = "Open"
	}
	body.Type = strings.ToLower(strings.TrimSpace(body.Type))
	switch body.Type {
	case "info", "success", "warning", "danger":
	default:
		body.Type = "info"
	}
	body.ID = strconv.FormatInt(time.Now().UnixMilli(), 10)
	out, _ := json.Marshal(body)
	if err := s.db.SetSetting(r.Context(), settingAnnouncement, string(out)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save")
		return
	}
	writeJSON(w, http.StatusOK, body)
}
