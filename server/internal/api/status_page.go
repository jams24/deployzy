package api

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

// Public status page served at status.deployzy.com (Caddy rewrites that host to
// /_status on the API). Self-contained HTML with current component health + a
// 90-day uptime history; auto-refreshes every 60s. No auth.

type statusDef struct{ Key, Label, Desc string }

var statusComponents = []statusDef{
	{"website", "Website &amp; Dashboard", "deployzy.com"},
	{"api", "Platform API", "api.deployzy.com"},
	{"proxy", "App Hosting &amp; Tunnels", "Deployed apps and live tunnels"},
	{"database", "Database", "Control-plane Postgres"},
}

const statusDays = 90

func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	latest, _ := s.db.LatestStatus(ctx)
	matrix, _ := s.db.DailyUptimeMatrix(ctx, statusDays)

	// Overall banner state.
	anyData, anyDown, downCount := false, false, 0
	for _, c := range statusComponents {
		if st, ok := latest[c.Key]; ok {
			anyData = true
			if !st.Up {
				anyDown = true
				downCount++
			}
		}
	}

	var bannerClass, bannerText string
	switch {
	case !anyData:
		bannerClass, bannerText = "warn", "Collecting status data…"
	case anyDown:
		bannerClass = "down"
		if downCount == 1 {
			bannerText = "1 service is experiencing issues"
		} else {
			bannerText = fmt.Sprintf("%d services are experiencing issues", downCount)
		}
	default:
		bannerClass, bannerText = "ok", "All systems operational"
	}

	var b strings.Builder
	fmt.Fprintf(&b, statusHead, bannerClass, bannerClass, html.EscapeString(bannerText))

	for _, c := range statusComponents {
		st, hasData := latest[c.Key]
		pillClass, pillText := "nodata", "No data"
		if hasData {
			if st.Up {
				pillClass, pillText = "ok", "Operational"
			} else {
				pillClass, pillText = "down", "Down"
			}
		}

		// Build 90 day-cells, oldest → newest, keyed by UTC date.
		byDay := map[string]float64{}
		samplesByDay := map[string]int{}
		for _, d := range matrix[c.Key] {
			k := d.Day.UTC().Format("2006-01-02")
			byDay[k] = d.Uptime
			samplesByDay[k] = d.Samples
		}
		today := time.Now().UTC()
		var bars strings.Builder
		var upSum, sampSum float64
		for i := 0; i < statusDays; i++ {
			day := today.AddDate(0, 0, -(statusDays - 1 - i))
			k := day.Format("2006-01-02")
			up, ok := byDay[k]
			cls, title := "nd", k+" · no data"
			if ok {
				switch {
				case up >= 0.99:
					cls = "up"
				case up >= 0.5:
					cls = "part"
				default:
					cls = "dn"
				}
				title = fmt.Sprintf("%s · %.1f%% uptime", k, up*100)
				s := float64(samplesByDay[k])
				upSum += up * s
				sampSum += s
			}
			fmt.Fprintf(&bars, `<span class="cell %s" title="%s"></span>`, cls, title)
		}
		uptimeStr := "—"
		if sampSum > 0 {
			uptimeStr = fmt.Sprintf("%.2f%%", (upSum/sampSum)*100)
		}

		fmt.Fprintf(&b, statusRow,
			c.Label, c.Desc,
			pillClass, pillText,
			bars.String(),
			uptimeStr,
		)
	}

	updated := "just now"
	if st, ok := latest["api"]; ok {
		updated = st.CheckedAt.UTC().Format("Jan 2, 15:04 MST")
	}
	fmt.Fprintf(&b, statusFoot, html.EscapeString(updated))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	_, _ = w.Write([]byte(b.String()))
}

const statusHead = `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="60">
<title>Deployzy Status</title>
<style>
:root{color-scheme:dark}
*{box-sizing:border-box}
body{margin:0;background:#0a0a0b;color:#ededed;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,Roboto,sans-serif;-webkit-font-smoothing:antialiased}
.wrap{max-width:760px;margin:0 auto;padding:56px 20px 80px}
.brand{display:flex;align-items:center;gap:10px;justify-content:center;margin-bottom:40px}
.brand .dot{width:30px;height:30px;border-radius:999px;background:#fff;display:flex;align-items:center;justify-content:center}
.brand .dot svg{width:15px;height:15px;margin-left:2px}
.brand b{font-size:19px;font-weight:650;letter-spacing:-.01em}
.banner{display:flex;align-items:center;gap:12px;border-radius:16px;padding:18px 20px;margin-bottom:28px;border:1px solid}
.banner .ic{width:11px;height:11px;border-radius:999px;flex:0 0 auto}
.banner h1{margin:0;font-size:17px;font-weight:600;letter-spacing:-.01em}
.banner.ok{background:rgba(34,197,94,.08);border-color:rgba(34,197,94,.25)}
.banner.ok .ic{background:#22c55e;box-shadow:0 0 0 4px rgba(34,197,94,.15)}
.banner.down{background:rgba(239,68,68,.08);border-color:rgba(239,68,68,.25)}
.banner.down .ic{background:#ef4444;box-shadow:0 0 0 4px rgba(239,68,68,.15)}
.banner.warn{background:rgba(245,158,11,.08);border-color:rgba(245,158,11,.25)}
.banner.warn .ic{background:#f59e0b;box-shadow:0 0 0 4px rgba(245,158,11,.15)}
.card{border:1px solid #1f1f22;border-radius:16px;background:#101012;overflow:hidden}
.row{padding:18px 20px;border-bottom:1px solid #1a1a1d}
.row:last-child{border-bottom:none}
.rtop{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-bottom:12px}
.rname{font-weight:560;letter-spacing:-.01em}
.rdesc{color:#8a8a90;font-size:12.5px;margin-top:1px}
.pill{font-size:12px;font-weight:600;padding:4px 10px;border-radius:999px;white-space:nowrap}
.pill.ok{color:#4ade80;background:rgba(34,197,94,.12)}
.pill.down{color:#f87171;background:rgba(239,68,68,.12)}
.pill.nodata{color:#8a8a90;background:#1a1a1d}
.bars{display:flex;gap:2px;align-items:flex-end;height:30px}
.cell{flex:1 1 0;height:30px;border-radius:2px;background:#26262a;min-width:2px}
.cell.up{background:#22c55e}
.cell.part{background:#f59e0b}
.cell.dn{background:#ef4444}
.cell.nd{background:#242428}
.rfoot{display:flex;justify-content:space-between;color:#8a8a90;font-size:11.5px;margin-top:8px}
.foot{text-align:center;color:#6b6b70;font-size:12.5px;margin-top:28px}
.foot a{color:#9a9aa0}
</style></head>
<body><div class="wrap">
<div class="brand"><span class="dot"><svg viewBox="0 0 24 24" fill="#0a0a0b"><path d="M8 5v14l11-7z"/></svg></span><b>Deployzy</b></div>
<div class="banner %s"><span class="ic"></span><h1 class="%s">%s</h1></div>
<div class="card">`

const statusRow = `<div class="row">
<div class="rtop">
<div><div class="rname">%s</div><div class="rdesc">%s</div></div>
<span class="pill %s">%s</span>
</div>
<div class="bars">%s</div>
<div class="rfoot"><span>90 days ago</span><span>%s uptime</span></div>
</div>`

const statusFoot = `</div>
<div class="foot">Checked every 2 minutes · Last updated %s · <a href="https://deployzy.com">deployzy.com</a></div>
</div></body></html>`
