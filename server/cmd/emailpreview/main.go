// emailpreview sends one copy of every email template to a single address,
// for checking the design in real inboxes. Subjects are prefixed "[Test]".
//
//	BREVO_SMTP_KEY=... emailpreview -to you@example.com [-only welcome,grace]
//
// Unsubscribe links in the copies are placeholders (they open the "link isn't
// valid" page); real sends carry signed links.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/serverme/serverme/server/internal/notify"
)

func main() {
	to := flag.String("to", "", "recipient address")
	name := flag.String("name", "Jamal", "recipient name used in greetings")
	only := flag.String("only", "", "comma-separated template keys to send (default all)")
	flag.Parse()
	key := os.Getenv("BREVO_SMTP_KEY")
	if *to == "" || key == "" {
		fmt.Fprintln(os.Stderr, "usage: BREVO_SMTP_KEY=... emailpreview -to addr")
		os.Exit(2)
	}
	svc := notify.NewEmailService("smtp-relay.brevo.com", "587", "9988d2001@smtp-brevo.com", key,
		"noreply@deployzy.com", "Deployzy", zerolog.Nop())

	unsub := notify.AppURL + "/notifications"
	app := notify.AppURL
	renew := time.Now().AddDate(0, 1, 0).Format("2 January 2006")
	grace := time.Now().AddDate(0, 0, 3).Format("2 January 2006")
	logs := "> node server.js\nServer starting on port 3000...\nError: Cannot find module 'express'\nRequire stack:\n- /app/server.js\n    at Module._resolveFilename (node:internal/modules/cjs/loader:1145:15)\n    at Module._load (node:internal/modules/cjs/loader:986:27)"

	type mail struct{ key, subject, body string }
	all := []mail{
		{"verify", "Your Deployzy verification code", notify.VerifyCodeEmail(*name, "482913")},
		{"welcome", "Welcome to Deployzy", notify.WelcomeEmail(*name)},
		{"announcement", "Introducing one-click databases", notify.BroadcastEmailFor("Introducing one-click databases",
			`<h2 style="margin:0 0 10px;font-size:20px;color:#0B0D12;">Introducing one-click databases</h2>
<p>You can now add <strong>Postgres, Redis or MongoDB</strong> to any project in a single click. Connection strings are injected as environment variables automatically, and backups run every night.</p>
<p>Open any project, go to <strong>Databases</strong>, and pick an engine.</p>
<p><a href="`+app+`/databases" style="color:#2B59FF;font-weight:600;">Try it now &rarr;</a></p>
<p style="color:#6B7280;">— The Deployzy team</p>`, unsub)},
		{"newrepo", "Deploy jams24/portfolio-site on Deployzy", notify.NewRepoEmail(*name, []notify.RepoSuggestion{
			{FullName: "jams24/portfolio-site", Framework: "Next.js", CreatedAt: time.Now().Add(-3 * time.Hour), DeployURL: app + "/new?repo=jams24/portfolio-site"},
		}, unsub)},
		{"newrepos", "3 new repositories ready to deploy", notify.NewRepoEmail(*name, []notify.RepoSuggestion{
			{FullName: "jams24/portfolio-site", Framework: "Next.js", CreatedAt: time.Now().Add(-3 * time.Hour), DeployURL: app + "/new?repo=jams24/portfolio-site"},
			{FullName: "jams24/invoice-api", Private: true, Framework: "Go", CreatedAt: time.Now().Add(-26 * time.Hour), DeployURL: app + "/new?repo=jams24/invoice-api"},
			{FullName: "jams24/landing", Framework: "Static site", CreatedAt: time.Now().Add(-50 * time.Hour), DeployURL: app + "/new?repo=jams24/landing"},
		}, unsub)},
		{"invite", "Jamal invited you to Acme Labs on Deployzy", notify.TeamInviteEmail("Jamal Akin", "Acme Labs", app+"/invite/test-preview")},
		{"deployfail", "Deploy failed — invoice-api", notify.DeployFailedEmailWith("invoice-api", app+"/projects", app+"/projects", logs, unsub, false)},
		{"crashed", "Your app crashed — invoice-api is offline", notify.DeployFailedEmailWith("invoice-api", app+"/projects", app+"/projects", "Exited with code 137 (out of memory) after 5 restarts.\n\n"+logs, unsub, true)},
		{"sub-new", "Your Deployzy Hobby plan is active", notify.SubscriptionEmail(*name, "hobby", "new", 5, "USD", renew)},
		{"sub-upgrade", "You've upgraded to Deployzy Pro", notify.SubscriptionEmail(*name, "pro", "upgrade", 12, "USD", renew)},
		{"sub-downgrade", "Your Deployzy plan changed to Hobby", notify.SubscriptionEmail(*name, "hobby", "downgrade", 5, "USD", renew)},
		{"sub-renewal", "Your Deployzy Pro plan renewed", notify.SubscriptionEmail(*name, "pro", "renewal", 12, "USD", renew)},
		{"sub-reminder", "Your Deployzy plan renews soon", notify.SubscriptionEmail(*name, "pro", "reminder", 12, "USD", grace)},
		{"sub-grace", "Your Deployzy plan has expired — renew to keep your features", notify.SubscriptionEmail(*name, "pro", "grace", 12, "USD", grace)},
		{"sub-expired", "You've been moved to the Deployzy Free plan", notify.SubscriptionEmail(*name, "pro", "expired", 0, "USD", "")},
		{"password", "Your Deployzy password was changed", notify.PasswordChangedEmail(*name)},
		{"suspended", "Your Deployzy account has been suspended", notify.AccountSuspendedEmail(*name, []string{"invoice-api", "portfolio-site"})},
		{"internal", "[Deployzy] Problem report #42 from user@example.com", notify.InternalAlertEmail("New problem report",
			[][2]string{{"Report", "#42"}, {"From", "user@example.com"}, {"Page", app + "/projects"}},
			"The deploy button does nothing when I click it on Safari.", "Open the Feedback tab", app+"/admin?tab=feedback")},
	}

	want := map[string]bool{}
	for _, k := range strings.Split(*only, ",") {
		if k = strings.TrimSpace(k); k != "" {
			want[k] = true
		}
	}
	sent := 0
	for _, m := range all {
		if len(want) > 0 && !want[m.key] {
			continue
		}
		var err error
		if strings.HasPrefix(m.key, "newrepo") || m.key == "announcement" || m.key == "deployfail" || m.key == "crashed" {
			err = svc.SendOneWith(*to, "[Test] "+m.subject, m.body, notify.SendOptions{ListUnsubscribe: unsub})
		} else {
			err = svc.SendOne(*to, "[Test] "+m.subject, m.body)
		}
		if err != nil {
			fmt.Printf("FAIL %-14s %v\n", m.key, err)
			continue
		}
		sent++
		fmt.Printf("sent %-14s %s\n", m.key, m.subject)
		time.Sleep(1500 * time.Millisecond) // keep inbox order readable, stay under rate limits
	}
	fmt.Printf("%d/%d sent\n", sent, len(all))
}
