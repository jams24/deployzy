package notify

import (
	"strings"
	"testing"
)

// Every transactional email must carry the brand shell: logo, support link,
// and the trademark line. Guards against a new template inventing its own HTML.
func TestAllEmailsUseBrandShell(t *testing.T) {
	cases := map[string]string{
		"welcome":      WelcomeEmail("Jams"),
		"verify":       VerifyCodeEmail("Jams", "123456"),
		"subscription": SubscriptionEmail("Jams", "pro", "upgrade", 12, "USD", "22 August 2026"),
		"invite":       TeamInviteEmail("Jams", "Acme", "https://deployzy.com/invite/x"),
		"deployfail":   DeployFailedEmail("myapp", "https://myapp.deployzy.com", "https://deployzy.com/projects", "boom"),
		"broadcast":    BroadcastEmail("Hi", "<p>body</p>"),
		"password":     PasswordChangedEmail("Jams"),
		"suspended":    AccountSuspendedEmail("Jams", []string{"app"}),
		"newrepo":      NewRepoEmail("Jams", []RepoSuggestion{{FullName: "jams/site", DeployURL: "https://app.deployzy.com/new?repo=jams/site"}}, "https://api.deployzy.com/u"),
		"internal":     InternalAlertEmail("Abuse report", [][2]string{{"Category", "phishing"}}, "details", "Open", "https://app.deployzy.com/admin"),
	}
	for name, html := range cases {
		if !strings.Contains(html, "/email/logo.png") {
			t.Errorf("%s: missing brand logo", name)
		}
		if !strings.Contains(html, "support@deployzy.com") {
			t.Errorf("%s: missing support contact", name)
		}
		if !strings.Contains(html, "Deployzy&trade;") || !strings.Contains(html, "&copy;") {
			t.Errorf("%s: missing trademark/copyright line", name)
		}
		t.Logf("%-13s %6d bytes  logo✓ support✓ ©✓", name, len(html))
	}
}

// The text/plain part must carry the message and its links, not markup.
func TestHTMLToText(t *testing.T) {
	txt := HTMLToText(NewRepoEmail("Ann Lee", []RepoSuggestion{{FullName: "ann/blog", Framework: "Next.js", DeployURL: "https://app.deployzy.com/new?repo=ann/blog"}}, "https://x/u"))
	for _, want := range []string{"Ready to deploy blog?", "Hi Ann,", "ann/blog", "Next.js", "Deploy blog (https://app.deployzy.com/new?repo=ann/blog)", "support@deployzy.com"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text part missing %q\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "<") || strings.Contains(txt, "&nbsp;") || strings.Contains(txt, "&middot;") {
		t.Errorf("text part has markup:\n%s", txt)
	}
}

func TestDeployFailedLogsEscapedOnce(t *testing.T) {
	h := DeployFailedEmail("app", "https://a", "https://b", "Error: a < b && c")
	if !strings.Contains(h, "a &lt; b &amp;&amp; c") || strings.Contains(h, "&amp;lt;") {
		t.Error("crash log should be HTML-escaped exactly once")
	}
}
