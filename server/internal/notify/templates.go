package notify

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ── Brand ────────────────────────────────────────────────────────────────────
//
// One light layout for every email: grey canvas, white card, blue/ink lockup,
// left-aligned type. Light mail renders predictably in Gmail, Outlook and
// Apple Mail (dark templates get colour-inverted unpredictably), and it reads
// like the transactional mail people trust (receipts, sign-in codes).
//
// Rules for new templates: build the card from the blocks below, pass a
// preheader, and never hand-roll colours — the palette lives here.

const (
	// AppURL is the canonical dashboard host; every in-app link uses it.
	AppURL  = "https://app.deployzy.com"
	SiteURL = "https://deployzy.com"
	DocsURL = "https://docs.deployzy.com"
	logoURL = SiteURL + "/email/logo.png" // blue mark + ink wordmark, 749×128
	logoW   = 141
	logoH   = 24

	cCanvas = "#F3F4F6"
	cCard   = "#FFFFFF"
	cBorder = "#E5E7EB"
	cInk    = "#0B0D12"
	cBody   = "#3F4654"
	cMuted  = "#6B7280"
	cFaint  = "#9CA3AF"
	cBrand  = "#2B59FF"
	cWell   = "#F7F8FA"

	fontSans = `-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif`
	fontMono = `ui-monospace,SFMono-Regular,Menlo,Consolas,'Liberation Mono',monospace`
)

// Tone colours for status pills: text, background, border.
var tones = map[string][3]string{
	"blue":  {"#1D4ED8", "#EEF2FF", "#DCE3FF"},
	"green": {"#15803D", "#F0FDF4", "#D3F2DD"},
	"red":   {"#B91C1C", "#FEF2F2", "#FADCDC"},
	"amber": {"#B45309", "#FFFBEB", "#F8E7B9"},
	"gray":  {"#4B5563", "#F3F4F6", "#E5E7EB"},
}

func esc(s string) string { return html.EscapeString(s) }

// layout wraps a card in the full email document. preheader is the inbox
// preview line; footerNote explains why the recipient got this email (HTML
// allowed, e.g. an unsubscribe link).
func layout(preheader, card, footerNote string) string {
	if footerNote == "" {
		footerNote = "You're receiving this because you have a Deployzy account."
	}
	year := strconv.Itoa(time.Now().Year())
	link := func(href, label string) string {
		return `<a href="` + href + `" style="color:` + cMuted + `;text-decoration:none;">` + label + `</a>`
	}
	dot := `<span style="color:#D1D5DB;">&nbsp;&middot;&nbsp;</span>`
	return `<!DOCTYPE html>
<html lang="en" xmlns="http://www.w3.org/1999/xhtml">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light only">
<meta name="supported-color-schemes" content="light only">
<meta name="x-apple-disable-message-reformatting">
<title>Deployzy</title>
<style>
  body{margin:0;padding:0;-webkit-text-size-adjust:100%;}
  a{color:` + cBrand + `;}
  @media (max-width:600px){
    .dz-pad{padding:28px 22px !important;}
    .dz-outer{padding:24px 12px !important;}
    .dz-h1{font-size:20px !important;}
  }
</style>
</head>
<body style="margin:0;padding:0;background:` + cCanvas + `;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;mso-hide:all;">` + esc(preheader) + strings.Repeat("&#847;&zwnj;&nbsp;", 40) + `</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" bgcolor="` + cCanvas + `" style="background:` + cCanvas + `;">
  <tr>
    <td align="center" class="dz-outer" style="padding:40px 16px;">
      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;width:100%;">
        <tr>
          <td style="padding:0 2px 22px;">
            <a href="` + SiteURL + `" style="text-decoration:none;display:inline-block;">
              <img src="` + logoURL + `" width="` + strconv.Itoa(logoW) + `" height="` + strconv.Itoa(logoH) + `" alt="Deployzy" style="display:block;border:0;outline:none;width:` + strconv.Itoa(logoW) + `px;height:` + strconv.Itoa(logoH) + `px;">
            </a>
          </td>
        </tr>
        <tr>
          <td class="dz-pad" bgcolor="` + cCard + `" style="background:` + cCard + `;border:1px solid ` + cBorder + `;border-radius:12px;padding:36px 40px;font-family:` + fontSans + `;font-size:14px;line-height:1.65;color:` + cBody + `;">
` + card + `
          </td>
        </tr>
        <tr>
          <td style="padding:22px 2px 0;font-family:` + fontSans + `;font-size:12px;line-height:1.7;color:` + cFaint + `;">
            <p style="margin:0 0 8px;">` + footerNote + `</p>
            <p style="margin:0 0 8px;">` +
		link(AppURL, "Dashboard") + dot + link(DocsURL, "Docs") + dot + link("https://status.deployzy.com", "Status") + dot + link("mailto:support@deployzy.com", "support@deployzy.com") + `</p>
            <p style="margin:0;">&copy; ` + year + ` Deployzy&trade; &middot; Deploy apps, databases and tunnels in seconds.</p>
          </td>
        </tr>
      </table>
    </td>
  </tr>
</table>
</body>
</html>`
}

// ── Blocks ───────────────────────────────────────────────────────────────────

func h1(text string) string {
	return `<h1 class="dz-h1" style="margin:0 0 10px;font-family:` + fontSans + `;font-size:22px;line-height:1.3;font-weight:600;letter-spacing:-0.01em;color:` + cInk + `;">` + text + `</h1>`
}

func para(htmlText string) string {
	return `<p style="margin:0 0 16px;font-size:14px;line-height:1.65;color:` + cBody + `;">` + htmlText + `</p>`
}

func small(htmlText string) string {
	return `<p style="margin:0 0 12px;font-size:12.5px;line-height:1.6;color:` + cMuted + `;">` + htmlText + `</p>`
}

func strong(s string) string {
	return `<strong style="color:` + cInk + `;font-weight:600;">` + s + `</strong>`
}

func eyebrow(text string) string {
	return `<p style="margin:0 0 10px;font-size:11px;line-height:1.4;font-weight:600;letter-spacing:0.06em;text-transform:uppercase;color:` + cFaint + `;">` + text + `</p>`
}

func pill(text, tone string) string {
	t, ok := tones[tone]
	if !ok {
		t = tones["gray"]
	}
	return `<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:0 0 18px;"><tr>
  <td style="background:` + t[1] + `;border:1px solid ` + t[2] + `;border-radius:999px;padding:3px 10px;font-size:11.5px;line-height:1.4;font-weight:600;color:` + t[0] + `;">&#9679;&nbsp; ` + text + `</td>
</tr></table>`
}

func spacer(px int) string {
	return `<div style="height:` + strconv.Itoa(px) + `px;line-height:` + strconv.Itoa(px) + `px;font-size:1px;">&nbsp;</div>`
}

func rule() string {
	return `<div style="height:1px;line-height:1px;font-size:1px;background:` + cBorder + `;margin:24px 0;">&nbsp;</div>`
}

// button is a bulletproof (table-based) primary action.
func button(label, href string) string {
	return `<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:4px 0 0;"><tr>
  <td bgcolor="` + cBrand + `" style="background:` + cBrand + `;border-radius:8px;">
    <a href="` + esc(href) + `" style="display:inline-block;padding:11px 20px;font-family:` + fontSans + `;font-size:14px;line-height:1.2;font-weight:600;color:#FFFFFF;text-decoration:none;border-radius:8px;">` + label + `</a>
  </td>
</tr></table>`
}

// buttons renders a primary action with a quiet text link beside it.
func buttons(label, href, altLabel, altHref string) string {
	return `<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:4px 0 0;"><tr>
  <td bgcolor="` + cBrand + `" style="background:` + cBrand + `;border-radius:8px;">
    <a href="` + esc(href) + `" style="display:inline-block;padding:11px 20px;font-family:` + fontSans + `;font-size:14px;line-height:1.2;font-weight:600;color:#FFFFFF;text-decoration:none;border-radius:8px;">` + label + `</a>
  </td>
  <td style="padding-left:16px;font-family:` + fontSans + `;font-size:14px;">
    <a href="` + esc(altHref) + `" style="color:` + cBody + `;text-decoration:none;font-weight:500;">` + altLabel + ` &rarr;</a>
  </td>
</tr></table>`
}

// linkFallback prints the raw URL under a button for clients that block links.
func linkFallback(href string) string {
	return `<p style="margin:18px 0 0;font-size:12px;line-height:1.6;color:` + cFaint + `;">Button not working? Paste this link into your browser:<br><a href="` + esc(href) + `" style="color:` + cMuted + `;word-break:break-all;">` + esc(href) + `</a></p>`
}

// details renders a label/value table (receipts, metadata).
func details(rows [][2]string) string {
	var b strings.Builder
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:4px 0 22px;border:1px solid ` + cBorder + `;border-radius:10px;border-collapse:separate;">`)
	for i, r := range rows {
		border := ""
		if i < len(rows)-1 {
			border = "border-bottom:1px solid " + cBorder + ";"
		}
		b.WriteString(`<tr><td style="padding:11px 16px;` + border + `font-size:13px;color:` + cMuted + `;">` + r[0] + `</td>` +
			`<td align="right" style="padding:11px 16px;` + border + `font-size:13px;font-weight:600;color:` + cInk + `;">` + r[1] + `</td></tr>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

// steps renders a numbered list of title/description pairs.
func steps(items [][2]string) string {
	var b strings.Builder
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:6px 0 24px;">`)
	for i, it := range items {
		pad := "padding-bottom:16px;"
		if i == len(items)-1 {
			pad = ""
		}
		b.WriteString(`<tr>
  <td width="34" valign="top" style="` + pad + `">
    <div style="width:22px;height:22px;border-radius:999px;background:#EEF2FF;color:` + cBrand + `;font-size:11.5px;font-weight:700;line-height:22px;text-align:center;">` + strconv.Itoa(i+1) + `</div>
  </td>
  <td valign="top" style="` + pad + `">
    <p style="margin:1px 0 2px;font-size:14px;font-weight:600;color:` + cInk + `;">` + it[0] + `</p>
    <p style="margin:0;font-size:13px;line-height:1.6;color:` + cMuted + `;">` + it[1] + `</p>
  </td>
</tr>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

// codeBlock renders pre-formatted output (logs) in a light well.
func codeBlock(text, accent string) string {
	if accent == "" {
		accent = cBorder
	}
	return `<div style="margin:0 0 24px;background:` + cWell + `;border:1px solid ` + cBorder + `;border-left:3px solid ` + accent + `;border-radius:8px;padding:14px 16px;">
  <pre style="margin:0;font-family:` + fontMono + `;font-size:12px;line-height:1.65;color:#1F2937;white-space:pre-wrap;word-break:break-word;">` + esc(text) + `</pre>
</div>`
}

func firstName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return name
}

func greeting(name string) string {
	if n := firstName(name); n != "" {
		return "Hi " + esc(n) + ","
	}
	return "Hi,"
}

func manageLink(label string) string {
	return `<a href="` + AppURL + `/notifications" style="color:` + cMuted + `;">` + label + `</a>`
}

// ── Templates ────────────────────────────────────────────────────────────────

// WelcomeEmail is sent once an account is created and verified.
func WelcomeEmail(name string) string {
	hello := "Welcome to Deployzy"
	if n := firstName(name); n != "" {
		hello = "Welcome to Deployzy, " + esc(n)
	}
	card := h1(hello) +
		para("Your account is ready. Here’s the quickest way from code to a live URL.") +
		steps([][2]string{
			{"Import a repository", "Connect GitHub and pick a repo. We detect the framework, build it and give it a URL with HTTPS."},
			{"Push to deploy", "Every push to your branch ships a new version. Pull requests get their own preview link."},
			{"Add what your app needs", "Postgres, Redis or MongoDB in a click, custom domains, environment variables and logs in one place."},
		}) +
		buttons("Deploy your first app", AppURL+"/new", "Read the docs", DocsURL) +
		rule() +
		small(`Working locally? Share any port with a public URL: <code style="font-family:`+fontMono+`;font-size:12px;background:`+cWell+`;border:1px solid `+cBorder+`;border-radius:4px;padding:1px 5px;color:`+cInk+`;">npx deployzy http 3000</code>`) +
		small(`Questions? Just reply to this email — it reaches a real person.`)
	return layout("Your account is ready. Deploy your first app in about a minute.", card,
		"You're receiving this because you just created a Deployzy account.")
}

// VerifyCodeEmail renders the 6-digit signup confirmation code.
func VerifyCodeEmail(name, code string) string {
	card := h1("Confirm your email") +
		para(greeting(name)+" enter this code to finish creating your Deployzy account.") +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:6px 0 22px;"><tr>
  <td align="center" style="background:` + cWell + `;border:1px solid ` + cBorder + `;border-radius:10px;padding:20px 12px;">
    <span style="font-family:` + fontMono + `;font-size:30px;line-height:1;font-weight:600;letter-spacing:8px;color:` + cInk + `;">` + esc(code) + `</span>
  </td>
</tr></table>` +
		small("The code expires in 15 minutes. If you didn’t try to sign up, you can ignore this email — no account will be created.")
	return layout("Your Deployzy verification code is "+code, card,
		"You're receiving this because someone signed up for Deployzy with this address.")
}

// TeamInviteEmail invites someone to a workspace.
func TeamInviteEmail(inviterName, teamName, inviteURL string) string {
	who := strings.TrimSpace(inviterName)
	if who == "" {
		who = "A teammate"
	}
	card := h1("Join "+esc(teamName)+" on Deployzy") +
		para(strong(esc(who))+" invited you to collaborate in the "+strong(esc(teamName))+" workspace — shared projects, databases, deploy logs and domains.") +
		button("Accept invitation", inviteURL) +
		linkFallback(inviteURL) +
		rule() +
		small("This invitation expires in 7 days. If you weren’t expecting it, you can ignore this email.")
	return layout(who+" invited you to "+teamName+" on Deployzy.", card,
		"You're receiving this because someone invited this address to a Deployzy team.")
}

// DeployFailedEmail reports a deploy whose new version never went live.
// footerNote may carry an unsubscribe link; pass "" for the default.
func DeployFailedEmail(projectName, projectURL, logsURL, crashLogs string) string {
	return DeployFailedEmailWith(projectName, projectURL, logsURL, crashLogs, "", false)
}

// DeployFailedEmailWith renders either a failed deploy (crashed=false: the
// new version never went live, the old one still serves) or a running app
// that crashed and stopped (crashed=true: the app is offline).
func DeployFailedEmailWith(projectName, projectURL, logsURL, crashLogs, unsubURL string, crashed bool) string {
	tail := lastBytes(strings.TrimSpace(crashLogs), 1800)
	card := pill("Deploy failed", "red") +
		h1(esc(projectName)+" didn’t go live") +
		para("The new version failed its health check, so it never received traffic. "+strong("Your previous version is still serving."))
	pre := projectName + " failed to deploy. Your previous version is still live."
	if crashed {
		card = pill("App offline", "red") +
			h1(esc(projectName)+" crashed and stopped") +
			para("The app kept exiting, so we stopped restarting it and it’s "+strong("offline right now")+". Fix the cause below, then redeploy to bring it back.")
		pre = projectName + " crashed and is offline. Redeploy after fixing the cause."
	}
	card += eyebrow("Last lines of output")
	if tail != "" {
		card += codeBlock(tail, "#DC2626")
	} else {
		card += small("The container exited without printing anything.")
	}
	card += buttons("View build logs", logsURL, "Open project", projectURL) +
		rule() +
		eyebrow("Common causes") +
		`<ul style="margin:0;padding-left:18px;font-size:13px;line-height:1.8;color:` + cMuted + `;">
  <li>A required environment variable is missing</li>
  <li>The start command is wrong, or the app exits right after starting</li>
  <li>The app listens on a different port than the one configured</li>
  <li>The app runs out of memory while starting</li>
</ul>`
	note := "You're receiving this because one of your projects failed. " + manageLink("Manage email notifications")
	if unsubURL != "" {
		note += ` &middot; <a href="` + esc(unsubURL) + `" style="color:` + cMuted + `;">Unsubscribe from deploy alerts</a>`
	}
	return layout(pre, card, note)
}

// lastBytes keeps the tail of s within n bytes, cut on a line (or rune) boundary.
func lastBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < 200 {
		s = s[i+1:]
	}
	return "…\n" + s
}

// SubscriptionEmail confirms a purchase, upgrade, downgrade or renewal, and
// covers the dunning notices. kind is "new" | "upgrade" | "downgrade" |
// "renewal" | "reminder" | "grace" | "expired".
func SubscriptionEmail(name, plan, kind string, amount float64, currency, renewsOn string) string {
	planTitle := "Free"
	if plan != "" {
		planTitle = strings.ToUpper(plan[:1]) + plan[1:]
	}
	planTitle = esc(planTitle)
	status, tone := "Active", "green"
	headline := "You’re on " + planTitle
	blurb := "Your subscription is active and your new limits apply right away. Thanks for backing Deployzy."
	dateLabel, cta, ctaURL := "Renews on", "View billing", AppURL+"/billing"
	switch kind {
	case "upgrade":
		headline = "You’ve upgraded to " + planTitle
		blurb = "Your new limits are live now — no redeploy needed."
	case "downgrade":
		headline = "Your plan is now " + planTitle
		status, tone = "Changed", "blue"
		blurb = "Your plan was changed and the new limits apply immediately."
	case "renewal":
		headline = "Your " + planTitle + " plan renewed"
		status = "Renewed"
		blurb = "Thanks for sticking with Deployzy. Your subscription continues for another month."
	case "reminder":
		headline = "Your " + planTitle + " plan renews soon"
		status, tone = "Upcoming renewal", "blue"
		blurb = "If your payment method is up to date there’s nothing to do. Check it now to keep " + planTitle + " without interruption."
		cta = "Manage billing"
	case "grace":
		headline = "Your " + planTitle + " plan has expired"
		status, tone = "Payment needed", "amber"
		blurb = "Your " + planTitle + " features stay on during a short grace period. Renew before the date below to avoid moving to the Free plan. Your projects keep running either way."
		dateLabel, cta = "Access ends", "Renew now"
	case "expired":
		headline = "You’ve moved to the Free plan"
		status, tone = "Downgraded", "gray"
		blurb = "Your grace period ended, so your account is now on Free. Existing projects keep running; paid features and anything beyond the Free limits pause until you resubscribe."
		dateLabel, cta = "Status", "See plans"
		ctaURL = AppURL + "/billing?tab=plans"
		renewsOn = "Free plan"
	}
	rows := [][2]string{{"Plan", planTitle}}
	if amount > 0 {
		rows = append(rows, [2]string{"Amount", esc(fmt.Sprintf("%.2f %s", amount, strings.ToUpper(currency)))})
	}
	if renewsOn != "" {
		rows = append(rows, [2]string{dateLabel, esc(renewsOn)})
	}
	card := pill(status, tone) +
		h1(headline) +
		para(greeting(name)+" "+blurb) +
		details(rows) +
		button(cta, ctaURL) +
		spacer(20) +
		small(`Questions about billing? Reply to this email or write to <a href="mailto:support@deployzy.com" style="color:`+cMuted+`;">support@deployzy.com</a>.`)
	return layout(stripTags(headline)+".", card, "You're receiving this because you have a Deployzy subscription.")
}

// AccountSuspendedEmail tells a user their account was suspended. Deliberately
// generic: it cites the Acceptable Use Policy, never the detection method, so
// abuse operators learn nothing about how they were caught. apps lists the
// projects that were stopped; when empty the email makes no claim about apps.
func AccountSuspendedEmail(name string, apps []string) string {
	hello := "Hi,"
	if strings.TrimSpace(name) != "" {
		hello = "Hi " + esc(strings.TrimSpace(name)) + ","
	}
	offline := ""
	if len(apps) > 0 {
		offline = ", and the apps listed below have been taken offline"
	}
	card := pill("Account suspended", "amber") +
		h1("Your Deployzy account has been suspended") +
		para(hello) +
		para(`We suspended your account because activity on it violated the <a href="`+SiteURL+`/acceptable-use" style="color:`+cBrand+`;">Deployzy Acceptable Use Policy</a>. While it’s suspended you can’t sign in or deploy`+offline+`.`)
	if len(apps) > 0 {
		var items strings.Builder
		for i, a := range apps {
			if i == 10 {
				items.WriteString(`<li style="color:` + cMuted + `;">…and ` + strconv.Itoa(len(apps)-10) + ` more</li>`)
				break
			}
			items.WriteString(`<li style="font-family:` + fontMono + `;font-size:12.5px;color:` + cInk + `;">` + esc(a) + `</li>`)
		}
		card += eyebrow("Apps taken offline") +
			`<ul style="margin:0 0 20px;padding-left:18px;line-height:1.8;">` + items.String() + `</ul>`
	}
	card += para(`If you think this is a mistake, reply to this email or write to <a href="mailto:support@deployzy.com" style="color:`+cBrand+`;">support@deployzy.com</a> from this address and tell us what your apps do. We review every appeal.`) +
		button("Contact support", "mailto:support@deployzy.com?subject=Account%20suspension%20appeal")
	return layout("Your Deployzy account has been suspended.", card,
		"You're receiving this because your Deployzy account was suspended.")
}

// PasswordChangedEmail is the security notice after a password change.
func PasswordChangedEmail(name string) string {
	when := time.Now().UTC().Format("2 Jan 2006, 15:04 UTC")
	card := pill("Security notice", "blue") +
		h1("Your password was changed") +
		para(greeting(name)+" the password for your Deployzy account was changed on "+strong(when)+".") +
		para("If this was you, there’s nothing else to do.") +
		para(`If it wasn’t, reset your password right away and contact <a href="mailto:support@deployzy.com" style="color:`+cBrand+`;">support@deployzy.com</a> so we can secure your account.`) +
		button("Review account security", AppURL+"/settings")
	return layout("The password for your Deployzy account was just changed.", card,
		"This is a security notice about your Deployzy account. It can’t be turned off.")
}

// SecurityNoticeEmail wraps a pre-built security notice body. Prefer a
// dedicated template (PasswordChangedEmail); kept for ad-hoc notices.
func SecurityNoticeEmail(bodyHTML string) string {
	return layout("A security notice about your Deployzy account.", bodyHTML,
		"This is a security notice about your Deployzy account. It can’t be turned off.")
}

// BroadcastEmail wraps an admin-written body. unsubURL (optional) is the
// recipient's one-click unsubscribe link for product updates.
func BroadcastEmail(subject, bodyHTML string) string {
	return BroadcastEmailFor(subject, bodyHTML, "")
}

func BroadcastEmailFor(subject, bodyHTML, unsubURL string) string {
	card := `<div style="font-size:14px;line-height:1.65;color:` + cBody + `;">` + bodyHTML + `</div>`
	note := "You're receiving this product update because you have a Deployzy account."
	if unsubURL != "" {
		note += ` <a href="` + esc(unsubURL) + `" style="color:` + cMuted + `;">Unsubscribe</a>`
	} else {
		note += " " + manageLink("Email preferences")
	}
	pre := stripTags(bodyHTML)
	if len(pre) > 140 {
		pre = pre[:140]
		for len(pre) > 0 && !utf8.ValidString(pre) {
			pre = pre[:len(pre)-1]
		}
	}
	return layout(pre, card, note)
}

// InternalAlertEmail is for mail to the Deployzy team (abuse reports, user
// feedback): a titled card with metadata rows, a quoted message and a link.
func InternalAlertEmail(title string, rows [][2]string, message, linkLabel, linkURL string) string {
	escaped := make([][2]string, len(rows))
	for i, r := range rows {
		escaped[i] = [2]string{esc(r[0]), esc(r[1])}
	}
	card := pill("Internal", "gray") + h1(esc(title)) + details(escaped)
	if strings.TrimSpace(message) != "" {
		card += codeBlock(message, cBrand)
	}
	if linkURL != "" {
		card += button(esc(linkLabel), linkURL)
	}
	return layout(title, card, "Internal notification for the Deployzy team.")
}

// RepoSuggestion is one new GitHub repository offered for deploy.
type RepoSuggestion struct {
	FullName  string
	Private   bool
	Language  string
	Framework string // detected from root files, e.g. "Next.js"; may be ""
	CreatedAt time.Time
	DeployURL string
}

// NewRepoEmail suggests deploying repositories that recently appeared on the
// user's GitHub account. unsubURL is the one-click opt-out for these emails.
func NewRepoEmail(name string, repos []RepoSuggestion, unsubURL string) string {
	if len(repos) == 0 {
		return ""
	}
	first := repos[0]
	short := first.FullName
	if i := strings.LastIndex(short, "/"); i >= 0 {
		short = short[i+1:]
	}
	var title, intro string
	if len(repos) == 1 {
		title = "Ready to deploy " + esc(short) + "?"
		intro = greeting(name) + " we spotted a new repository on your GitHub. Deployzy can build it and put it on a live URL with HTTPS in about a minute."
	} else {
		title = strconv.Itoa(len(repos)) + " new repositories, ready to deploy"
		intro = greeting(name) + " we spotted new repositories on your GitHub. Each one can be built and live on its own URL in about a minute."
	}

	var list strings.Builder
	list.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:6px 0 24px;border:1px solid ` + cBorder + `;border-radius:10px;border-collapse:separate;">`)
	shown := repos
	if len(shown) > 5 {
		shown = shown[:5]
	}
	for i, r := range shown {
		border := ""
		if i < len(shown)-1 {
			border = "border-bottom:1px solid " + cBorder + ";"
		}
		var meta []string
		if r.Framework != "" {
			meta = append(meta, esc(r.Framework))
		} else if r.Language != "" {
			meta = append(meta, esc(r.Language))
		}
		if r.Private {
			meta = append(meta, "Private")
		} else {
			meta = append(meta, "Public")
		}
		if !r.CreatedAt.IsZero() {
			meta = append(meta, "created "+ago(r.CreatedAt))
		}
		list.WriteString(`<tr>
  <td style="padding:13px 16px;` + border + `">
    <p style="margin:0;font-family:` + fontMono + `;font-size:13px;font-weight:600;color:` + cInk + `;word-break:break-all;">` + esc(r.FullName) + `</p>
    <p style="margin:3px 0 0;font-size:12px;color:` + cMuted + `;">` + strings.Join(meta, " &middot; ") + `</p>
  </td>
  <td align="right" valign="middle" style="padding:13px 16px;` + border + `white-space:nowrap;">
    <a href="` + esc(r.DeployURL) + `" style="font-size:13px;font-weight:600;color:` + cBrand + `;text-decoration:none;">Deploy &rarr;</a>
  </td>
</tr>`)
	}
	list.WriteString(`</table>`)
	if len(repos) > len(shown) {
		list.WriteString(small("…and " + strconv.Itoa(len(repos)-len(shown)) + " more in your dashboard."))
	}

	label := "Deploy " + esc(short)
	card := pill("New on GitHub", "blue") +
		h1(title) +
		para(intro) +
		list.String() +
		button(label, first.DeployURL) +
		spacer(20) +
		small("Every push redeploys automatically, pull requests get preview links, and you can add a database or custom domain any time.")

	note := "You're receiving this because your GitHub account is connected to Deployzy. We only email about new repositories, at most once a day."
	if unsubURL != "" {
		note += ` <a href="` + esc(unsubURL) + `" style="color:` + cMuted + `;">Turn off new-repo emails</a>`
	}
	pre := first.FullName + " is on GitHub — deploy it in a couple of clicks."
	if len(repos) > 1 {
		pre = strconv.Itoa(len(repos)) + " new repositories on your GitHub, ready to deploy."
	}
	return layout(pre, card, note)
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return "just now"
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "an hour ago"
		}
		return strconv.Itoa(h) + " hours ago"
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "yesterday"
		}
		return strconv.Itoa(days) + " days ago"
	}
}

// ── Plain-text alternative ───────────────────────────────────────────────────

var (
	reHead   = regexp.MustCompile(`(?is)<(head|style|title)[^>]*>.*?</(head|style|title)>`)
	rePre    = regexp.MustCompile(`(?is)<div style="display:none[^>]*>.*?</div>`)
	reAnchor = regexp.MustCompile(`(?is)<a\s[^>]*href="([^"]*)"[^>]*>(.*?)</a>`)
	reBreak  = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|h1|h2|h3|tr|li|table|pre)>`)
	reLi     = regexp.MustCompile(`(?i)<li[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpaces = regexp.MustCompile(`[ \t\x{00a0}\x{034f}\x{200c}]+`)
	reBlank  = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

func stripTags(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

// HTMLToText derives the text/plain part from a rendered email.
func HTMLToText(h string) string {
	s := reHead.ReplaceAllString(h, "")
	s = rePre.ReplaceAllString(s, "")
	s = reAnchor.ReplaceAllStringFunc(s, func(m string) string {
		p := reAnchor.FindStringSubmatch(m)
		href, label := html.UnescapeString(p[1]), stripTags(p[2])
		switch {
		case label == "" || label == "Deployzy":
			return ""
		case strings.HasPrefix(href, "mailto:") && strings.Contains(label, "@"):
			return label
		case label == href:
			return href
		default:
			return label + " (" + href + ")"
		}
	})
	s = reLi.ReplaceAllString(s, "\n- ")
	s = reBreak.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(reSpaces.ReplaceAllString(l, " "))
	}
	s = strings.Join(lines, "\n")
	s = reBlank.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s) + "\n"
}

// SubdomainChangedEmail tells a user an admin moved their project (or tunnel
// reservation) to a new address — e.g. the old one impersonated a brand.
func SubdomainChangedEmail(name, kind, oldHost, newHost, reason, manageURL string) string {
	what := "project"
	if kind == "tunnel" {
		what = "reserved tunnel subdomain"
	}
	rows := [][2]string{{"Old address", esc(oldHost)}}
	if newHost != "" {
		rows = append(rows, [2]string{"New address", esc(newHost)})
	}
	if reason != "" {
		rows = append(rows, [2]string{"Reason", esc(reason)})
	}
	intro := "we changed the address of your " + what + "."
	if newHost == "" {
		intro = "we released your " + what + " " + strong(esc(oldHost)) + "."
	}
	card := pill("Address changed", "amber") +
		h1("Your "+what+" has a new address") +
		para(greeting(name)+" "+intro+" The old name is reserved and can’t be used on Deployzy.") +
		details(rows)
	if newHost != "" && kind != "tunnel" {
		card += para("Your app keeps running — nothing to redeploy. Update any links, webhooks or environment variables that point at the old address. You can pick a different name in the project’s settings.")
	} else {
		card += para("Start your tunnel with a different subdomain next time.")
	}
	card += para(`Questions? Reply to this email or write to <a href="mailto:support@deployzy.com" style="color:`+cBrand+`;">support@deployzy.com</a>.`) +
		button("Open dashboard", manageURL)
	return layout("The address of your "+what+" on Deployzy changed.", card,
		"You're receiving this because a Deployzy admin changed an address on your account.")
}
