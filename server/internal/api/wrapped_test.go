package api

import (
	"testing"
	"time"

	"github.com/serverme/serverme/server/internal/db"
)

func TestComputeWrapped(t *testing.T) {
	loc, _ := time.LoadLocation("Africa/Lagos") // UTC+1
	at := func(s string) time.Time { tt, _ := time.Parse(time.RFC3339, s); return tt }
	raw := &db.WrappedRaw{
		ProjectNames: map[string]string{"a": "api", "b": "site"},
		Deploys: []db.WrappedDeploy{
			{At: at("2026-03-01T23:30:00Z"), ProjectID: "a"}, // 00:30 on 03-02 in Lagos
			{At: at("2026-03-03T10:00:00Z"), ProjectID: "a"},
			{At: at("2026-03-04T10:00:00Z"), ProjectID: "b"},
			{At: at("2026-03-04T11:00:00Z"), ProjectID: "a"},
			{At: at("2026-06-10T10:00:00Z"), ProjectID: "b"},
		},
	}
	o := computeWrapped(raw, 2026, loc)
	if o.Deploys != 5 || o.ActiveDays != 4 || o.LongestStreak != 3 || o.StreakEnd != "2026-03-04" {
		t.Fatalf("%+v", o)
	}
	if o.BusiestDay != "2026-03-04" || o.BusiestDayN != 2 || o.TopProject != "api" || o.TopProjectDeploys != 3 || o.ProjectsShipped != 2 {
		t.Fatalf("%+v", o)
	}
	if o.Hours[0] != 1 || o.Months[2] != 4 || o.Months[5] != 1 {
		t.Fatalf("hours/months %v %v", o.Hours, o.Months)
	}
	if p := pickPersona(o); p.ID != "steady" {
		t.Fatalf("persona %v", p)
	}
	if got := topPercent([]int{90, 50, 20, 10, 5, 1}, 50); got != 34 {
		t.Fatalf("top%% = %d", got)
	}
	if got := topPercent([]int{90, 50, 20, 10, 5, 1}, 90); got != 17 {
		t.Fatalf("top%% = %d", got)
	}
}
