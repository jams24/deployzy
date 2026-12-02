package api

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/serverme/serverme/server/internal/auth"
	"github.com/serverme/serverme/server/internal/db"
)

// Deployzy Wrapped — a user's year on the platform, computed live from deploy
// logs, build usage, analytics and tunnel sessions. Bucketed in the viewer's
// timezone (?tz=Area/City) so "night owl" means their night.

type wrappedPersona struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Line  string `json:"line"`
}

type wrappedOut struct {
	Year        int       `json:"year"`
	Name        string    `json:"name"`
	MemberSince time.Time `json:"member_since"`
	Timezone    string    `json:"timezone"`

	Deploys       int            `json:"deploys"`
	ActiveDays    int            `json:"active_days"`
	LongestStreak int            `json:"longest_streak"`
	StreakEnd     string         `json:"streak_end,omitempty"`
	BusiestDay    string         `json:"busiest_day,omitempty"`
	BusiestDayN   int            `json:"busiest_day_deploys"`
	Days          map[string]int `json:"days"` // YYYY-MM-DD → deploys
	Months        [12]int        `json:"months"`
	Weekdays      [7]int         `json:"weekdays"` // Sun..Sat
	Hours         [24]int        `json:"hours"`
	PeakHour      int            `json:"peak_hour"`
	TopPercent    int            `json:"top_percent,omitempty"` // 0 = not ranked

	TopProject        string `json:"top_project,omitempty"`
	TopProjectDeploys int    `json:"top_project_deploys"`
	ProjectsShipped   int    `json:"projects_shipped"` // distinct projects deployed
	ProjectsCreated   int    `json:"projects_created"`
	FirstProject      string `json:"first_project,omitempty"`
	FirstProjectAt    string `json:"first_project_at,omitempty"`
	TopFramework      string `json:"top_framework,omitempty"`
	DatabasesCreated  int    `json:"databases_created"`
	DomainsAdded      int    `json:"domains_added"`

	BuildMinutes  int `json:"build_minutes"`
	Builds        int `json:"builds"`
	BuildFailures int `json:"build_failures"`
	AIFixes       int `json:"ai_fixes"`

	Visitors       int64  `json:"visitors"`
	Pageviews      int64  `json:"pageviews"`
	TopVisited     string `json:"top_visited,omitempty"`
	TopVisitedN    int64  `json:"top_visited_visitors"`
	BandwidthBytes int64  `json:"bandwidth_bytes"`

	TunnelSessions int     `json:"tunnel_sessions"`
	TunnelRequests int64   `json:"tunnel_requests"`
	TunnelBytes    int64   `json:"tunnel_bytes"`
	TunnelHours    float64 `json:"tunnel_hours"`

	AICalls  int   `json:"ai_calls"`
	AITokens int64 `json:"ai_tokens"`

	Persona wrappedPersona `json:"persona"`
}

var (
	wrappedMu    sync.Mutex
	wrappedCache = map[string]wrappedCached{}
	rankCache    = map[int]rankCached{}
)

type wrappedCached struct {
	out *wrappedOut
	at  time.Time
}
type rankCached struct {
	sorted []int // deploy counts, descending
	at     time.Time
}

func (s *Server) handleWrapped(w http.ResponseWriter, r *http.Request) {
	u := auth.GetUser(r)
	year := time.Now().UTC().Year()
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y >= 2025 && y <= year {
		year = y
	}
	loc := time.UTC
	if tz := r.URL.Query().Get("tz"); tz != "" && len(tz) < 64 {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	key := u.ID + "|" + strconv.Itoa(year) + "|" + loc.String()
	wrappedMu.Lock()
	if c, ok := wrappedCache[key]; ok && time.Since(c.at) < 10*time.Minute {
		wrappedMu.Unlock()
		writeJSON(w, http.StatusOK, c.out)
		return
	}
	wrappedMu.Unlock()

	from := time.Date(year, 1, 1, 0, 0, 0, 0, loc)
	to := from.AddDate(1, 0, 0)
	raw, err := s.db.WrappedData(r.Context(), u.ID, from, to)
	if err != nil {
		s.log.Warn().Err(err).Str("user", u.ID).Msg("wrapped: query failed")
		writeError(w, http.StatusInternalServerError, "couldn't build your Wrapped right now")
		return
	}
	out := computeWrapped(raw, year, loc)
	if out.Deploys > 0 {
		out.TopPercent = s.deployRankPercent(r, year, from, to, out.Deploys)
	}
	out.Persona = pickPersona(out)

	wrappedMu.Lock()
	wrappedCache[key] = wrappedCached{out: out, at: time.Now()}
	for k, c := range wrappedCache { // keep it small
		if time.Since(c.at) > 15*time.Minute {
			delete(wrappedCache, k)
		}
	}
	wrappedMu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// deployRankPercent: "top N%" among everyone who deployed this year.
func (s *Server) deployRankPercent(r *http.Request, year int, from, to time.Time, mine int) int {
	wrappedMu.Lock()
	rc, ok := rankCache[year]
	wrappedMu.Unlock()
	if !ok || time.Since(rc.at) > time.Hour {
		counts, err := s.db.WrappedDeployCounts(r.Context(), from.UTC(), to.UTC())
		if err != nil {
			return 0
		}
		rc = rankCached{at: time.Now()}
		for _, n := range counts {
			rc.sorted = append(rc.sorted, n)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(rc.sorted)))
		wrappedMu.Lock()
		rankCache[year] = rc
		wrappedMu.Unlock()
	}
	return topPercent(rc.sorted, mine)
}

func topPercent(desc []int, mine int) int {
	if len(desc) < 5 {
		return 0 // not meaningful on a tiny sample
	}
	above := sort.Search(len(desc), func(i int) bool { return desc[i] <= mine }) // users with strictly more
	p := int(math.Ceil(float64(above+1) * 100 / float64(len(desc))))
	if p < 1 {
		p = 1
	}
	if p > 100 {
		p = 100
	}
	return p
}

func computeWrapped(raw *db.WrappedRaw, year int, loc *time.Location) *wrappedOut {
	o := &wrappedOut{Year: year, Name: raw.Name, MemberSince: raw.MemberSince, Timezone: loc.String(), Days: map[string]int{}}
	perProject := map[string]int{}
	for _, d := range raw.Deploys {
		t := d.At.In(loc)
		o.Deploys++
		o.Days[t.Format("2006-01-02")]++
		o.Months[int(t.Month())-1]++
		o.Weekdays[int(t.Weekday())]++
		o.Hours[t.Hour()]++
		perProject[d.ProjectID]++
	}
	o.ActiveDays = len(o.Days)
	for day, n := range o.Days {
		if n > o.BusiestDayN || (n == o.BusiestDayN && day < o.BusiestDay) {
			o.BusiestDay, o.BusiestDayN = day, n
		}
	}
	// Longest run of consecutive active days.
	days := make([]string, 0, len(o.Days))
	for d := range o.Days {
		days = append(days, d)
	}
	sort.Strings(days)
	run := 0
	var prev time.Time
	for _, ds := range days {
		t, _ := time.Parse("2006-01-02", ds)
		if run > 0 && t.Sub(prev) == 24*time.Hour {
			run++
		} else {
			run = 1
		}
		if run > o.LongestStreak {
			o.LongestStreak, o.StreakEnd = run, ds
		}
		prev = t
	}
	for h := range o.Hours {
		if o.Hours[h] > o.Hours[o.PeakHour] {
			o.PeakHour = h
		}
	}
	o.ProjectsShipped = len(perProject)
	topID := ""
	for id, n := range perProject {
		if n > o.TopProjectDeploys || (n == o.TopProjectDeploys && id < topID) {
			topID, o.TopProjectDeploys = id, n
		}
	}
	o.TopProject = raw.ProjectNames[topID]

	o.ProjectsCreated, o.FirstProject = raw.ProjectsCreated, raw.FirstProject
	if raw.FirstProjectAt != nil {
		o.FirstProjectAt = raw.FirstProjectAt.In(loc).Format("2006-01-02")
	}
	best := 0
	for fw, n := range raw.Frameworks {
		if n > best || (n == best && fw < o.TopFramework) {
			o.TopFramework, best = fw, n
		}
	}
	o.DatabasesCreated, o.DomainsAdded = raw.DatabasesCreated, raw.DomainsAdded
	o.BuildMinutes = int(math.Round(float64(raw.BuildSeconds) / 60))
	o.Builds, o.BuildFailures, o.AIFixes = int(raw.Builds), raw.BuildFailures, raw.AIFixes
	o.Visitors, o.Pageviews, o.BandwidthBytes = raw.Visitors, raw.Pageviews, raw.BandwidthBytes
	if raw.TopVisitedCount > 0 {
		o.TopVisited, o.TopVisitedN = raw.ProjectNames[raw.TopVisitedID], raw.TopVisitedCount
	}
	o.TunnelSessions, o.TunnelRequests, o.TunnelBytes = raw.TunnelSessions, raw.TunnelRequests, raw.TunnelBytes
	o.TunnelHours = math.Round(raw.TunnelHours*10) / 10
	o.AICalls, o.AITokens = raw.AICalls, raw.AITokens
	return o
}

// pickPersona names the year from the strongest signal in it.
func pickPersona(o *wrappedOut) wrappedPersona {
	share := func(n int) float64 {
		if o.Deploys == 0 {
			return 0
		}
		return float64(n) / float64(o.Deploys)
	}
	night, early := 0, 0
	for h, n := range o.Hours {
		if h >= 22 || h < 5 {
			night += n
		}
		if h >= 5 && h < 9 {
			early += n
		}
	}
	weekend := o.Weekdays[0] + o.Weekdays[6]
	switch {
	case o.Deploys == 0 && o.TunnelSessions > 0:
		return wrappedPersona{"tunneler", "The Tunneler", "You didn't need a server. You opened tunnels and shipped from localhost."}
	case o.Deploys == 0:
		return wrappedPersona{"first-light", "First Light", "Your first deploy is still ahead of you. 2027 starts with one command."}
	case o.Deploys >= 20 && share(night) >= 0.4:
		return wrappedPersona{"night-owl", "Night Owl", "Most of your deploys went out after 10pm. The servers kept you company."}
	case o.Deploys >= 20 && share(early) >= 0.3:
		return wrappedPersona{"early-riser", "Early Riser", "You shipped before most people had coffee."}
	case o.LongestStreak >= 7:
		return wrappedPersona{"streak", "Streak Runner", "You deployed " + strconv.Itoa(o.LongestStreak) + " days in a row. Consistency is a feature."}
	case o.Deploys >= 20 && share(weekend) >= 0.4:
		return wrappedPersona{"weekender", "Weekend Shipper", "Weekdays are for meetings. Weekends are for deploys."}
	case o.Deploys >= 200:
		return wrappedPersona{"machine", "Ship Machine", "Hundreds of deploys. Your CI pipeline knows you by name."}
	case o.ProjectsCreated >= 8:
		return wrappedPersona{"builder", "Serial Builder", "New idea, new project. You started " + strconv.Itoa(o.ProjectsCreated) + " this year."}
	case o.BuildFailures >= 10:
		return wrappedPersona{"debugger", "The Debugger", "You met \"Build failed\" " + strconv.Itoa(o.BuildFailures) + " times and shipped anyway."}
	case o.Visitors >= 10000:
		return wrappedPersona{"crowd", "Crowd Pleaser", "Your apps had real traffic. People showed up."}
	default:
		return wrappedPersona{"steady", "Steady Shipper", "Deploy, check, repeat. You kept things running."}
	}
}
