// Package mailer delivers bacen_app e-mail through an SMTP relay. Without a
// host it is disabled and the service records messages as "desativado".
package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Config is the SMTP relay (env SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASS, SMTP_FROM).
type Config struct {
	Host, Port, User, Pass, From string
	// InsecureSkipVerify is for tests against a local server only.
	InsecureSkipVerify bool
	Timeout            time.Duration
}

// SMTP implements output.Mailer.
type SMTP struct{ cfg Config }

// New returns a mailer; it is disabled when cfg.Host is empty.
func New(cfg Config) *SMTP {
	if cfg.Port == "" {
		cfg.Port = "587"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &SMTP{cfg: cfg}
}

// Enabled implements output.Mailer.
func (m *SMTP) Enabled() bool { return m.cfg.Host != "" && m.cfg.From != "" }

// Send implements output.Mailer: STARTTLS when the server offers it, AUTH
// PLAIN when a user is set (only over TLS or to localhost, per net/smtp).
func (m *SMTP) Send(ctx context.Context, to, subject, body string) error {
	if !m.Enabled() {
		return errors.New("mailer: SMTP_HOST/SMTP_FROM not configured")
	}
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return errors.New("mailer: header injection")
	}
	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	addr := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: m.cfg.Host, InsecureSkipVerify: m.cfg.InsecureSkipVerify}); err != nil { //nolint:gosec // tests only
			return err
		}
	}
	if m.cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Pass, m.cfg.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.cfg.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(Message(m.cfg.From, to, subject, body, time.Now())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// Message builds the RFC 5322 message (UTF-8 plain text, CRLF line ends).
func Message(from, to, subject, body string, now time.Time) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from, to,
		mime.QEncoding.Encode("utf-8", subject), now.Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	// net/smtp's Data writer does the dot-stuffing.
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		b.WriteString(line + "\r\n")
	}
	return []byte(b.String())
}
