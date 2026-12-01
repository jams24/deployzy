package db

import (
	"context"
	"time"
)

// DocsVoteSummary is the per-page tally shown in the admin Feedback tab.
type DocsVoteSummary struct {
	Slug     string    `json:"slug"`
	Yes      int       `json:"yes"`
	No       int       `json:"no"`
	LastVote time.Time `json:"last_vote"`
}

// RecordDocsVote stores a "Was this page helpful?" vote. A visitor gets one vote
// per page per day; voting again the same day flips it instead of adding a row.
func (db *DB) RecordDocsVote(ctx context.Context, slug string, helpful bool, voter string) error {
	_, err := db.Pool.Exec(ctx,
		`INSERT INTO docs_feedback (slug, helpful, voter) VALUES ($1, $2, $3)
		 ON CONFLICT (slug, voter, day) DO UPDATE SET helpful = EXCLUDED.helpful, created_at = now()`,
		slug, helpful, voter)
	return err
}

// DocsVoteSummaries tallies votes per page, least-helpful first so the pages
// that need work float to the top.
func (db *DB) DocsVoteSummaries(ctx context.Context) ([]DocsVoteSummary, error) {
	rows, err := db.Pool.Query(ctx,
		`SELECT slug,
		        COUNT(*) FILTER (WHERE helpful)     AS yes,
		        COUNT(*) FILTER (WHERE NOT helpful) AS no,
		        COALESCE(MAX(created_at), now())    AS last_vote
		   FROM docs_feedback
		  GROUP BY slug
		  ORDER BY COUNT(*) FILTER (WHERE NOT helpful) DESC, COUNT(*) DESC
		  LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DocsVoteSummary{}
	for rows.Next() {
		var v DocsVoteSummary
		if err := rows.Scan(&v.Slug, &v.Yes, &v.No, &v.LastVote); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
