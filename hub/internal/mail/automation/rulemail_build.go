package automation

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"html"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

// Building rule mail from the kept original (RULES-PLAN §2.5): a redirect
// keeps the body bytes unchanged and rewrites only the envelope headers
// (From = the mailbox and nothing that points to the original sender, so it
// is plainly a mail from you; To = the targets, subject prefix; or, from the
// original sender: From and Reply-To unchanged, Resent-From = the mailbox,
// RFC 5322 §3.6.6); a forward is a new message from the mailbox with the
// original inline or attached. Both carry X-Postern-Id and X-Postern-Rule.

func redirectSubject(subject string, st mailapi.RuleStep) string {
	prefix := mailapi.DefaultRedirectPrefix
	if st.SubjectPrefix != nil {
		prefix = *st.SubjectPrefix
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || strings.HasPrefix(strings.ToLower(subject), strings.ToLower(prefix)) {
		return subject
	}
	return prefix + " " + subject
}

func forwardSubject(subject string) string {
	l := strings.ToLower(strings.TrimSpace(subject))
	if strings.HasPrefix(l, "fwd:") || strings.HasPrefix(l, "fw:") {
		return subject
	}
	return "Fwd: " + subject
}

// splitMessage returns the header block (with its line endings) and the body
// (everything after the blank line, byte for byte).
func splitMessage(raw []byte) (head, body []byte) {
	crlf := bytes.Index(raw, []byte("\r\n\r\n"))
	lf := bytes.Index(raw, []byte("\n\n"))
	switch {
	case crlf >= 0 && (lf < 0 || crlf < lf):
		return raw[:crlf+2], raw[crlf+4:]
	case lf >= 0:
		return raw[:lf+1], raw[lf+2:]
	}
	return raw, nil
}

// headerField is one header field with its raw lines (folding kept).
type headerField struct {
	name string // as written
	raw  []byte // the field's lines including line endings
}

func parseFields(head []byte) []headerField {
	var out []headerField
	lines := bytes.SplitAfter(head, []byte("\n"))
	for _, ln := range lines {
		if len(ln) == 0 {
			continue
		}
		if (ln[0] == ' ' || ln[0] == '\t') && len(out) > 0 {
			out[len(out)-1].raw = append(out[len(out)-1].raw, ln...)
			continue
		}
		name := ""
		if i := bytes.IndexByte(ln, ':'); i > 0 {
			name = string(bytes.TrimSpace(ln[:i]))
		}
		out = append(out, headerField{name: name, raw: append([]byte(nil), ln...)})
	}
	return out
}

// headerValues returns the (unfolded) values of a header in a message.
func headerValues(raw []byte, name string) []string {
	head, _ := splitMessage(raw)
	h, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(append([]byte(nil), head...), '\r', '\n')))).ReadMIMEHeader()
	if err != nil && len(h) == 0 {
		return nil
	}
	return h.Values(textproto.CanonicalMIMEHeaderKey(name))
}

// redirectDrop are the header fields a redirect replaces or must not carry
// (trace and authentication results of the original delivery, recipients
// the provider would otherwise send to again, old signatures).
var redirectDrop = map[string]bool{
	"from": true, "sender": true, "reply-to": true, "to": true, "cc": true, "bcc": true, "subject": true, "message-id": true,
	"return-path": true, "delivered-to": true, "received": true, "x-received": true, "dkim-signature": true,
	"x-google-dkim-signature": true, "arc-seal": true, "arc-message-signature": true, "arc-authentication-results": true,
	"authentication-results": true, "received-spf": true, "x-original-to": true, "x-postern-rule": true,
	"auto-submitted": true, "resent-from": true, "resent-to": true, "resent-date": true, "resent-message-id": true,
	"resent-cc": true, "resent-bcc": true, "resent-sender": true,
}

func encodeAddress(a mailapi.Address) string {
	name := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(a.Name))
	email := provider.ASCIIAddress(strings.TrimSpace(a.Email))
	if name == "" {
		return "<" + email + ">"
	}
	if plainPhrase(name) {
		return name + " <" + email + ">"
	}
	// net/mail quotes names with specials and B-encodes non-ASCII ones, as
	// forwards do: "Smith, John" must not read as two mailboxes.
	return (&mail.Address{Name: name, Address: email}).String()
}

// plainPhrase reports whether s is printable ASCII without RFC 5322
// specials, so it can stand unquoted as a display name.
func plainPhrase(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < ' ' || c > '~' || strings.IndexByte("()<>[]:;@\\,.\"", c) >= 0 {
			return false
		}
	}
	return true
}

func encodeAddresses(list []mailapi.Address) string {
	parts := make([]string, 0, len(list))
	for _, a := range list {
		parts = append(parts, encodeAddress(a))
	}
	return strings.Join(parts, ", ")
}

// buildRedirect rewrites the original's header and keeps its body bytes.
func buildRedirect(raw []byte, from mailapi.Address, r *obRow, posternID string) []byte {
	head, body := splitMessage(raw)
	eol := "\r\n"
	if !bytes.Contains(head, []byte("\r\n")) && bytes.Contains(head, []byte("\n")) {
		eol = "\n"
	}
	original := r.Step.From == mailapi.RedirectFromOriginal && r.Source.From.Email != ""
	// From you: a mail from you, replies come back to you. From the original sender: their Reply-To stays.
	var replyTo []mailapi.Address
	if original {
		replyTo = r.Source.ReplyTo
	}
	to := make([]mailapi.Address, 0, len(r.Recipients))
	for _, a := range r.Recipients {
		to = append(to, mailapi.Address{Email: a})
	}
	var b bytes.Buffer
	add := func(k, v string) { b.WriteString(k + ": " + v + eol) }
	if original {
		// The recipient sees the original sender; the mailbox that sent it on is named in Resent-From.
		add("From", encodeAddress(r.Source.From))
		add("Resent-From", encodeAddress(from))
		add("Resent-To", encodeAddresses(to))
		add("Resent-Date", r.resentDate())
		add("Resent-Message-ID", "<"+r.OutMessageID+">")
	} else {
		add("From", encodeAddress(from))
	}
	if len(replyTo) > 0 {
		add("Reply-To", encodeAddresses(replyTo))
	}
	add("To", encodeAddresses(to))
	add("Subject", mimebuild.EncodeHeader(r.Subject))
	add("Message-ID", "<"+r.OutMessageID+">")
	add("Auto-Submitted", "auto-forwarded")
	add("X-Postern-Id", posternID)
	if r.RuleID != "" {
		add("X-Postern-Rule", r.RuleID)
	}
	if r.Source.MessageIDHeader != "" {
		add("X-Postern-Original-Message-Id", "<"+strings.Trim(r.Source.MessageIDHeader, "<>")+">")
	}
	hasDate := false
	for _, f := range parseFields(head) {
		n := strings.ToLower(f.name)
		if n == "" && len(bytes.TrimSpace(f.raw)) == 0 {
			continue // the separator line
		}
		if redirectDrop[n] {
			continue
		}
		if n == "date" {
			hasDate = true
		}
		b.Write(f.raw)
	}
	if !hasDate {
		add("Date", time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700"))
	}
	b.WriteString(eol)
	b.Write(body)
	return b.Bytes()
}

// buildForward builds a new message from the mailbox: the comment, then the
// original inline (text, HTML and its attachments) or as a message/rfc822
// attachment. The header above the original is in the user's language.
func buildForward(raw []byte, from mailapi.Address, r *obRow, posternID, userAgent string, now time.Time, lang i18n.Lang) ([]byte, error) {
	tr := func(s string) string { return i18n.T(lang, s) }
	to := make([]mailapi.Address, 0, len(r.Recipients))
	for _, a := range r.Recipients {
		to = append(to, mailapi.Address{Email: a})
	}
	m := &mimebuild.Message{
		From: from, To: to, Subject: r.Subject, Date: now, MessageID: r.OutMessageID, UserAgent: userAgent,
		Headers: [][2]string{{"Auto-Submitted", "auto-forwarded"}, {"X-Postern-Id", posternID}},
	}
	// The ids of other Hubs' rules the original went through travel along,
	// so a loop between Hubs ends after maxPosternHops (REVIEW-B #7).
	for _, v := range headerValues(raw, "X-Postern-Id") {
		if v = strings.TrimSpace(v); v != "" {
			m.Headers = append(m.Headers, [2]string{"X-Postern-Id", v})
		}
	}
	if r.RuleID != "" {
		m.Headers = append(m.Headers, [2]string{"X-Postern-Rule", r.RuleID})
	}
	comment := strings.TrimSpace(r.Step.Comment)
	if r.Step.AsAttachment {
		m.Text = comment
		if m.Text == "" {
			m.Text = tr("Forwarded message attached.")
		}
		m.Attachments = []mimebuild.Part{{Filename: emlFilename(r.Source.Subject), ContentType: "message/rfc822", Data: toCRLF(raw)}}
		return mimebuild.Build(m)
	}
	p, err := mailmime.Parse(raw)
	if err != nil {
		return nil, err
	}
	hdr := func(k string) string { return strings.TrimSpace(p.Headers.Get(k)) }
	lines := []string{tr("---------- Forwarded message ---------"), tr("From:") + " " + hdr("From"), tr("Date:") + " " + hdr("Date"),
		tr("Subject:") + " " + hdr("Subject"), tr("To:") + " " + hdr("To")}
	if cc := hdr("Cc"); cc != "" {
		lines = append(lines, tr("Cc:")+" "+cc)
	}
	text := p.Text
	if text == "" && p.HTML != "" {
		text = mailmime.HTMLToText(p.HTML)
	}
	var tb strings.Builder
	if comment != "" {
		tb.WriteString(comment + "\n\n")
	}
	tb.WriteString(strings.Join(lines, "\n") + "\n\n" + text)
	m.Text = tb.String()
	if p.HTML != "" {
		var hb strings.Builder
		if comment != "" {
			hb.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(comment), "\n", "<br>") + "</p>\n")
		}
		hb.WriteString(`<div class="postern-forward">` + strings.ReplaceAll(html.EscapeString(strings.Join(lines, "\n")), "\n", "<br>") + "<br><br>\n")
		hb.WriteString(p.HTML)
		hb.WriteString("</div>")
		m.HTML = hb.String()
	}
	for _, a := range p.Attachments {
		_, data, err := mailmime.OpenPart(raw, a.Index)
		if err != nil {
			continue
		}
		part := mimebuild.Part{Filename: a.Filename, ContentType: a.ContentType, Data: data}
		if a.Inline && a.ContentID != "" && m.HTML != "" {
			part.ContentID = a.ContentID
			m.Inline = append(m.Inline, part)
			continue
		}
		m.Attachments = append(m.Attachments, part)
	}
	return mimebuild.Build(m)
}

// mailboxSender is who rule mail of a mailbox comes from: its default
// identity, else its address.
func (s *Service) mailboxSender(ctx context.Context, userID, mailboxID string) (mailapi.Address, error) {
	if ids, err := s.core.Identities(ctx, userID); err == nil {
		var best *mailapi.Identity
		for i := range ids {
			id := &ids[i]
			if id.MailboxID != mailboxID {
				continue
			}
			if best == nil || (id.IsDefault && !best.IsDefault) {
				best = id
			}
		}
		if best != nil {
			return mailapi.Address{Name: best.Name, Email: best.Email}, nil
		}
	}
	email, err := s.core.MailboxEmail(ctx, userID, mailboxID)
	if err != nil {
		return mailapi.Address{}, err
	}
	return mailapi.Address{Email: email}, nil
}

// buildOutgoing builds the rule mail of a row from its kept original.
func (s *Service) buildOutgoing(ctx context.Context, r *obRow) ([]byte, mailapi.Address, error) {
	if r.Kind == kindReply {
		// Built from the row alone (autoreply.go): no kept copy.
		from, err := s.mailboxSender(ctx, r.UserID, r.MailboxID)
		if err != nil {
			return nil, mailapi.Address{}, err
		}
		out, err := buildReply(from, r, s.posternID(ctx, r.ID), s.userAgent, s.rowDate(r))
		return out, from, err
	}
	raw, _, err := s.readCustody(ctx, r.UserID, r.CustodyID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, mailapi.Address{}, errors.New("the kept copy of the message no longer exists")
		}
		return nil, mailapi.Address{}, err
	}
	from, err := s.mailboxSender(ctx, r.UserID, r.MailboxID)
	if err != nil {
		return nil, mailapi.Address{}, err
	}
	pid := s.posternID(ctx, r.ID)
	if r.Kind == kindRedirect {
		return buildRedirect(raw, from, r, pid), from, nil
	}
	loc, _ := i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, r.UserID, i18n.Device{})
	out, err := buildForward(raw, from, r, pid, s.userAgent, s.rowDate(r), loc.Lang)
	return out, from, err
}

// rowDate is the Date of a built rule mail: when the row was created, so a
// rebuild after a restart produces the same message.
func (s *Service) rowDate(r *obRow) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, r.CreatedAt); err == nil {
		return t
	}
	return s.now()
}

// toCRLF turns bare LF line ends into CRLF (stored sources may use either).
func toCRLF(b []byte) []byte {
	if !bytes.Contains(b, []byte("\n")) || bytes.Count(b, []byte("\n")) == bytes.Count(b, []byte("\r\n")) {
		return b
	}
	out := make([]byte, 0, len(b)+len(b)/40)
	for i, c := range b {
		if c == '\n' && (i == 0 || b[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, c)
	}
	return out
}

// resentDate is the Resent-Date of a redirect: when the row was created, so a
// rebuild after a restart produces the same message.
func (r *obRow) resentDate() string {
	t, err := time.Parse(time.RFC3339Nano, r.CreatedAt)
	if err != nil {
		t = time.Now()
	}
	return t.UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700")
}
