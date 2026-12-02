package db

import "context"

// AddSandboxAIUsage records one gateway request (tokens may be 0 if the
// response carried no usage block).
func (d *DB) AddSandboxAIUsage(ctx context.Context, sandboxID, userID, provider string, in, out int64) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO sandbox_ai_usage (sandbox_id, user_id, day, provider, requests, input_tokens, output_tokens)
		VALUES ($1, $2, CURRENT_DATE, $3, 1, $4, $5)
		ON CONFLICT (sandbox_id, day, provider) DO UPDATE SET
		  requests = sandbox_ai_usage.requests + 1,
		  input_tokens = sandbox_ai_usage.input_tokens + EXCLUDED.input_tokens,
		  output_tokens = sandbox_ai_usage.output_tokens + EXCLUDED.output_tokens`,
		sandboxID, userID, provider, in, out)
	return err
}

type SandboxAIUsage struct {
	Requests     int64 `json:"requests"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// SandboxAIUsageTotals sums gateway usage for each of a user's sandboxes.
func (d *DB) SandboxAIUsageTotals(ctx context.Context, userID string) (map[string]SandboxAIUsage, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT sandbox_id::text, SUM(requests), SUM(input_tokens), SUM(output_tokens)
		FROM sandbox_ai_usage WHERE user_id = $1 GROUP BY 1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SandboxAIUsage{}
	for rows.Next() {
		var id string
		var u SandboxAIUsage
		if err := rows.Scan(&id, &u.Requests, &u.InputTokens, &u.OutputTokens); err != nil {
			return nil, err
		}
		out[id] = u
	}
	return out, rows.Err()
}
