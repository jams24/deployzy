package notify

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

// Mailer is the minimal interface the deploy engine needs to send alert emails.
type Mailer interface {
	SendOne(to, subject, htmlBody string) error
	SendOneWith(to, subject, htmlBody string, opts SendOptions) error
}

type EmailService struct {
	host      string
	port      string
	login     string
	password  string
	fromEmail string
	fromName  string
	log       zerolog.Logger
}

func NewEmailService(host, port, login, password, fromEmail, fromName string, log zerolog.Logger) *EmailService {
	return &EmailService{
		host:      host,
		port:      port,
		login:     login,
		password:  password,
		fromEmail: fromEmail,
		fromName:  fromName,
		log:       log.With().Str("component", "email").Logger(),
	}
}

// SendOptions carries per-message extras.
type SendOptions struct {
	// ListUnsubscribe is a one-click unsubscribe URL (RFC 8058). Set it on
	// optional mail (new-repo alerts, product updates, deploy alerts) so Gmail
	// and Outlook show their native "Unsubscribe" link.
	ListUnsubscribe string
}

// Send delivers an HTML email (with a generated plain-text alternative) to one
// or more recipients.
func (e *EmailService) Send(to []string, subject, htmlBody string) error {
	return e.send(to, subject, htmlBody, SendOptions{})
}

// SendOne is a convenience wrapper for a single recipient.
func (e *EmailService) SendOne(to, subject, htmlBody string) error {
	return e.send([]string{to}, subject, htmlBody, SendOptions{})
}

// SendOneWith sends to a single recipient with extra headers.
func (e *EmailService) SendOneWith(to, subject, htmlBody string, opts SendOptions) error {
	return e.send([]string{to}, subject, htmlBody, opts)
}

func (e *EmailService) send(to []string, subject, htmlBody string, opts SendOptions) error {
	auth := smtp.PlainAuth("", e.login, e.password, e.host)
	msg := e.buildMessage(to, subject, htmlBody, opts)

	addr := net.JoinHostPort(e.host, e.port)
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	c, err := smtp.NewClient(conn, e.host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Quit()

	// STARTTLS on port 587
	if ok, _ := c.Extension("STARTTLS"); ok {
		cfg := &tls.Config{ServerName: e.host}
		if err := c.StartTLS(cfg); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if err := c.Auth(auth); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err := c.Mail(e.fromEmail); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	for _, addr := range to {
		if err := c.Rcpt(addr); err != nil {
			e.log.Warn().Err(err).Str("to", addr).Msg("rcpt failed, skipping")
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err = w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	return w.Close()
}

// buildMessage renders a multipart/alternative message: a plain-text part
// (spam filters and text-only clients) and the HTML part, both base64 so no
// line ever exceeds SMTP's 998-byte limit. Non-ASCII subjects and names are
// RFC 2047 encoded.
func (e *EmailService) buildMessage(to []string, subject, htmlBody string, opts SendOptions) string {
	boundary := "dz-" + randHex(12)
	from := fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", e.fromName), e.fromEmail)
	domain := "deployzy.com"
	if at := strings.LastIndex(e.fromEmail, "@"); at >= 0 {
		domain = e.fromEmail[at+1:]
	}
	headers := []string{
		"MIME-Version: 1.0",
		"From: " + from,
		"To: " + strings.Join(to, ", "),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
		fmt.Sprintf("Message-ID: <%d.%s@%s>", time.Now().UnixNano(), randHex(8), domain),
		"Reply-To: Deployzy Support <support@deployzy.com>",
	}
	if opts.ListUnsubscribe != "" {
		headers = append(headers,
			"List-Unsubscribe: <"+opts.ListUnsubscribe+">, <mailto:support@deployzy.com?subject=unsubscribe>",
			"List-Unsubscribe-Post: List-Unsubscribe=One-Click")
	}
	headers = append(headers, `Content-Type: multipart/alternative; boundary="`+boundary+`"`)

	var b strings.Builder
	b.WriteString(strings.Join(headers, "\r\n"))
	b.WriteString("\r\n\r\n")
	part := func(ctype, content string) {
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + ctype + "; charset=UTF-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(wrap76(base64.StdEncoding.EncodeToString([]byte(content))))
		b.WriteString("\r\n")
	}
	part("text/plain", HTMLToText(htmlBody))
	part("text/html", htmlBody)
	b.WriteString("--" + boundary + "--\r\n")
	return b.String()
}

func wrap76(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76])
		b.WriteString("\r\n")
		s = s[76:]
	}
	b.WriteString(s)
	return b.String()
}

func randHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
