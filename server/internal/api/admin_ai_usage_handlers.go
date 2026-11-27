package api

import (
	"net/http"
	"strconv"
	"time"
)

// handleAdminAIUsage — GET /api/v1/admin/ai/usage?days=30
// Admin oversight of how users consume AI-agent credits. Everything is derived
// from ai_credit_ledger (spend rows have delta < 0). All numeric sums are cast
// to float8 in SQL so pgx scans cleanly into float64, and COALESCE guards every
// nullable aggregate so one empty window never breaks the scan.
func (s *Server) handleAdminAIUsage(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 365 {
			days = n
		}
	}
	since := time.Now().AddDate(0, 0, -days)
	ctx := r.Context()

	resp := map[string]any{"days": days}

	// Totals
	var creditsSpent, tokensIn, tokensOut float64
	var calls, users int64
	err := s.db.Pool.QueryRow(ctx, `
		SELECT COALESCE(sum(-delta),0)::float8,
		       COALESCE(sum(tokens_in),0)::float8,
		       COALESCE(sum(tokens_out),0)::float8,
		       COALESCE(count(*),0),
		       COALESCE(count(DISTINCT user_id),0)
		FROM ai_credit_ledger
		WHERE delta < 0 AND created_at >= $1`, since).
		Scan(&creditsSpent, &tokensIn, &tokensOut, &calls, &users)
	if err != nil {
		s.log.Error().Err(err).Msg("ai usage: totals query failed")
		writeError(w, http.StatusInternalServerError, "failed to load usage")
		return
	}
	resp["totals"] = map[string]any{
		"credits_spent": creditsSpent, "tokens_in": tokensIn, "tokens_out": tokensOut,
		"calls": calls, "users": users,
	}

	// By model
	byModel := []map[string]any{}
	if rows, err := s.db.Pool.Query(ctx, `
		SELECT COALESCE(NULLIF(model,''),'(default)') AS model,
		       COALESCE(sum(-delta),0)::float8,
		       COALESCE(sum(tokens_in+tokens_out),0)::float8,
		       count(*)
		FROM ai_credit_ledger
		WHERE delta < 0 AND created_at >= $1
		GROUP BY 1 ORDER BY 2 DESC LIMIT 20`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var m string
			var credits, tokens float64
			var n int64
			if err := rows.Scan(&m, &credits, &tokens, &n); err != nil {
				s.log.Warn().Err(err).Msg("ai usage: by_model scan")
				break
			}
			byModel = append(byModel, map[string]any{"model": m, "credits": credits, "tokens": tokens, "calls": n})
		}
	}
	resp["by_model"] = byModel

	// By reason (agent / build / email_verify …)
	byReason := []map[string]any{}
	if rows, err := s.db.Pool.Query(ctx, `
		SELECT COALESCE(NULLIF(reason,''),'(other)') AS reason,
		       COALESCE(sum(-delta),0)::float8, count(*)
		FROM ai_credit_ledger
		WHERE delta < 0 AND created_at >= $1
		GROUP BY 1 ORDER BY 2 DESC`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var reason string
			var credits float64
			var n int64
			if err := rows.Scan(&reason, &credits, &n); err != nil {
				break
			}
			byReason = append(byReason, map[string]any{"reason": reason, "credits": credits, "calls": n})
		}
	}
	resp["by_reason"] = byReason

	// Top users (join for email)
	topUsers := []map[string]any{}
	if rows, err := s.db.Pool.Query(ctx, `
		SELECT l.user_id, COALESCE(u.email,''),
		       COALESCE(sum(-l.delta),0)::float8,
		       COALESCE(sum(l.tokens_in+l.tokens_out),0)::float8,
		       count(*)
		FROM ai_credit_ledger l
		LEFT JOIN users u ON u.id = l.user_id
		WHERE l.delta < 0 AND l.created_at >= $1
		GROUP BY l.user_id, u.email
		ORDER BY 3 DESC LIMIT 15`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var uid, email string
			var credits, tokens float64
			var n int64
			if err := rows.Scan(&uid, &email, &credits, &tokens, &n); err != nil {
				break
			}
			topUsers = append(topUsers, map[string]any{
				"user_id": uid, "email": email, "credits": credits, "tokens": tokens, "calls": n,
			})
		}
	}
	resp["top_users"] = topUsers

	// Daily time series
	daily := []map[string]any{}
	if rows, err := s.db.Pool.Query(ctx, `
		SELECT to_char(date_trunc('day', created_at),'YYYY-MM-DD') AS day,
		       COALESCE(sum(-delta),0)::float8, count(*)
		FROM ai_credit_ledger
		WHERE delta < 0 AND created_at >= $1
		GROUP BY 1 ORDER BY 1`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var day string
			var credits float64
			var n int64
			if err := rows.Scan(&day, &credits, &n); err != nil {
				break
			}
			daily = append(daily, map[string]any{"date": day, "credits": credits, "calls": n})
		}
	}
	resp["daily"] = daily

	writeJSON(w, http.StatusOK, resp)
}
