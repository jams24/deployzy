package api

import (
	"context"
	"net/http"
	"time"

	"github.com/rs/zerolog"
	db "github.com/serverme/serverme/server/internal/db"
)

// StartStatusProber probes each tracked component every 2 minutes and records an
// up/down sample with latency. The public status page (handleStatusPage) reads
// these. Probes hit the real public URLs end-to-end where possible so the page
// reflects what users actually experience; the DB is pinged directly.
func StartStatusProber(ctx context.Context, database *db.DB, log zerolog.Logger) {
	log = log.With().Str("component", "status_prober").Logger()
	client := &http.Client{Timeout: 8 * time.Second}

	httpCheck := func(url string) func(context.Context) (bool, int, string) {
		return func(c context.Context) (bool, int, string) {
			start := time.Now()
			req, _ := http.NewRequestWithContext(c, http.MethodGet, url, nil)
			resp, err := client.Do(req)
			lat := int(time.Since(start).Milliseconds())
			if err != nil {
				return false, lat, err.Error()
			}
			defer resp.Body.Close()
			up := resp.StatusCode >= 200 && resp.StatusCode < 400
			return up, lat, http.StatusText(resp.StatusCode)
		}
	}

	type target struct {
		key   string
		check func(context.Context) (bool, int, string)
	}
	targets := []target{
		{"website", httpCheck("https://deployzy.com/")},
		{"api", httpCheck("https://api.deployzy.com/api/v1/health")},
		{"proxy", httpCheck("http://127.0.0.1:9080/health")},
		{"database", func(c context.Context) (bool, int, string) {
			start := time.Now()
			pc, cancel := context.WithTimeout(c, 5*time.Second)
			defer cancel()
			err := database.Pool.Ping(pc)
			lat := int(time.Since(start).Milliseconds())
			if err != nil {
				return false, lat, err.Error()
			}
			return true, lat, "reachable"
		}},
	}

	runOnce := func() {
		for _, t := range targets {
			c, cancel := context.WithTimeout(ctx, 10*time.Second)
			up, lat, detail := t.check(c)
			cancel()
			if len(detail) > 200 {
				detail = detail[:200]
			}
			if err := database.RecordStatusCheck(ctx, t.key, up, lat, detail); err != nil {
				log.Warn().Err(err).Str("component", t.key).Msg("record status check")
			}
		}
	}

	runOnce() // seed immediately so the page isn't blank on boot
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	pruneTicker := time.NewTicker(24 * time.Hour)
	defer pruneTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		case <-pruneTicker.C:
			if err := database.PruneStatusChecks(ctx, 95); err != nil {
				log.Warn().Err(err).Msg("prune status checks")
			}
		}
	}
}
