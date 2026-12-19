package plus

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Message is one transactional email.
type Message struct {
	To       string
	From     string
	FromName string
	ReplyTo  string
	Subject  string
	Text     string
	HTML     string
	Kind     string // template name, for logs and tests
}

// Mailer sends transactional email.
type Mailer interface {
	Send(ctx context.Context, m *Message) error
}

func newMailer(cfg *Config, log *slog.Logger) Mailer {
	switch cfg.Mailer {
	case "smtp":
		return &smtpMailer{host: cfg.SMTPHost, port: cfg.SMTPPort, user: cfg.SMTPUser, pass: cfg.SMTPPassword}
	case "cloudflare":
		return &cloudflareMailer{account: cfg.CFAccountID, token: cfg.CFToken, http: &http.Client{Timeout: 20 * time.Second},
			base: "https://api.cloudflare.com/client/v4"}
	}
	return &LogMailer{log: log}
}

// LogMailer writes emails to the log (development). It keeps the last ones
// for tests.
type LogMailer struct {
	log  *slog.Logger
	mu   sync.Mutex
	sent []Message
}

// NewLogMailer returns a mailer that only logs.
func NewLogMailer(log *slog.Logger) *LogMailer { return &LogMailer{log: log} }

// Send logs the message.
func (l *LogMailer) Send(_ context.Context, m *Message) error {
	l.mu.Lock()
	l.sent = append(l.sent, *m)
	if len(l.sent) > 200 {
		l.sent = l.sent[len(l.sent)-200:]
	}
	l.mu.Unlock()
	if l.log != nil {
		l.log.Info("email (not sent: POSTERN_PLUS_MAILER=log)", "to", m.To, "kind", m.Kind, "subject", m.Subject, "text", m.Text)
	}
	return nil
}

// Sent returns the messages sent so far.
func (l *LogMailer) Sent() []Message {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Message(nil), l.sent...)
}

// ─── SMTP ───

type smtpMailer struct {
	host       string
	port       int
	user, pass string
}

func encodeHeader(s string) string { return mime.QEncoding.Encode("utf-8", s) }

func buildMIME(m *Message, now time.Time) ([]byte, error) {
	var b bytes.Buffer
	from := mail.Address{Name: m.FromName, Address: m.From}
	h := textproto.MIMEHeader{}
	h.Set("From", from.String())
	h.Set("To", m.To)
	if m.ReplyTo != "" {
		h.Set("Reply-To", m.ReplyTo)
	}
	h.Set("Subject", encodeHeader(m.Subject))
	h.Set("Date", now.Format(time.RFC1123Z))
	_, domain, _ := strings.Cut(m.From, "@")
	h.Set("Message-ID", "<"+token(16)+"@"+domain+">")
	h.Set("MIME-Version", "1.0")
	h.Set("Auto-Submitted", "auto-generated")
	mw := multipart.NewWriter(&b)
	h.Set("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	var head bytes.Buffer
	for _, k := range []string{"From", "To", "Reply-To", "Subject", "Date", "Message-ID", "MIME-Version", "Auto-Submitted", "Content-Type"} {
		if v := h.Get(k); v != "" {
			fmt.Fprintf(&head, "%s: %s\r\n", k, v)
		}
	}
	head.WriteString("\r\n")
	for _, part := range []struct{ ctype, body string }{{"text/plain; charset=utf-8", m.Text}, {"text/html; charset=utf-8", m.HTML}} {
		pw, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {part.ctype}, "Content-Transfer-Encoding": {"quoted-printable"}})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(pw)
		if _, err := io.WriteString(qp, strings.ReplaceAll(part.body, "\n", "\r\n")); err != nil {
			return nil, err
		}
		qp.Close()
	}
	mw.Close()
	return append(head.Bytes(), b.Bytes()...), nil
}

func (m *smtpMailer) Send(ctx context.Context, msg *Message) error {
	data, err := buildMIME(msg, time.Now())
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(m.host, strconv.Itoa(m.port))
	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if m.port == 465 {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if m.port != 465 {
		if okTLS, _ := c.Extension("STARTTLS"); !okTLS {
			return fmt.Errorf("smtp: %s doesn't offer STARTTLS", m.host)
		}
		if err := c.StartTLS(&tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if m.user != "" {
		if err := c.Auth(smtp.PlainAuth("", m.user, m.pass, m.host)); err != nil {
			return err
		}
	}
	if err := c.Mail(msg.From); err != nil {
		return err
	}
	if err := c.Rcpt(msg.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// ─── Cloudflare Email Service ───

type cloudflareMailer struct {
	account, token, base string
	http                 *http.Client
}

func (c *cloudflareMailer) Send(ctx context.Context, m *Message) error {
	body := map[string]any{
		"to":      m.To,
		"from":    map[string]string{"address": m.From, "name": m.FromName},
		"subject": m.Subject,
		"text":    m.Text,
		"html":    m.HTML,
	}
	if m.ReplyTo != "" {
		body["reply_to"] = m.ReplyTo
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/accounts/"+c.account+"/email/sending/send", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_ = json.Unmarshal(data, &out)
	if resp.StatusCode >= 300 || !out.Success {
		if len(out.Errors) > 0 {
			return fmt.Errorf("cloudflare email: %d %s", out.Errors[0].Code, out.Errors[0].Message)
		}
		return fmt.Errorf("cloudflare email: HTTP %d", resp.StatusCode)
	}
	return nil
}

// ─── sending ───

var billingKinds = map[string]bool{
	"subscribed": true, "plan_changed": true, "subscription_canceled": true, "read_only": true, "trial_ended": true,
	"trial_ending": true, "payment_failed": true, "invoice": true, "hub_deleted": true, "deletion_soon": true,
}

// send renders and sends an email in the background (failures are logged).
func (s *Service) send(ctx context.Context, to, lang, kind string, data map[string]string) {
	m, err := s.render(to, lang, kind, data)
	if err != nil {
		s.log.Error("email template failed", "kind", kind, "err", err)
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		for attempt := 0; attempt < 3; attempt++ {
			sctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			err = s.mailer.Send(sctx, m)
			cancel()
			if err == nil {
				return
			}
			s.log.Warn("sending email failed", "kind", kind, "attempt", attempt+1, "err", err)
			select {
			case <-time.After(time.Duration(attempt+1) * 10 * time.Second):
			case <-s.ctx.Done():
				return
			}
		}
		s.log.Error("email not sent", "kind", kind, "err", err)
	}()
}

func (s *Service) sendBilling(ctx context.Context, a *account, kind string, data map[string]string) {
	if s.cfg.Free() {
		return
	}
	s.send(ctx, a.Email, a.Lang, kind, data)
}
