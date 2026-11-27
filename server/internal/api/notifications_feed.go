package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/serverme/serverme/server/internal/auth"
)

// GET /api/v1/notifications — the current user's in-app notification feed plus
// the unread count (for the bell badge).
func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	if u == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.db.ListNotifications(r.Context(), u.ID, 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notifications")
		return
	}
	unread, _ := s.db.CountUnreadNotifications(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unread": unread})
}

// POST /api/v1/notifications/{id}/read — mark one notification read.
func (s *Server) handleMarkNotificationRead(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	if u == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.db.MarkNotificationRead(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /api/v1/notifications/read-all — mark every unread notification read.
func (s *Server) handleMarkAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	if u == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := s.db.MarkAllNotificationsRead(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
