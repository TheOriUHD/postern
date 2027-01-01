// Package mimebuild builds RFC 5322 / MIME messages for sending: the
// multipart/alternative text+HTML body, multipart/related for inline cid
// images, multipart/mixed for attachments, optional text/calendar parts
// (iTIP), RFC 2047 encoded headers and RFC 2231 encoded filenames.
//
// It is pure (no I/O besides writing to memory) and deterministic when
// Message.Boundary is set, which keeps golden-file tests stable.
package mimebuild

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"

	"postern/hub/internal/core"
	"postern/hub/internal/provider"
)

// Address is an email address with an optional display name.
type Address = core.Address

// Part is an inline or attached file.
type Part struct {
	Filename    string
	ContentType string // e.g. "image/png"; "application/octet-stream" when empty
	ContentID   string // without angle brackets; required for inline parts
	Data        []byte
}

// Calendar is an iCalendar body added as an alternative representation
// (text/calendar; method=...), as used for iTIP replies.
type Calendar struct {
	Method string // "REPLY", "REQUEST", ...
	Data   []byte
}

// Message is everything needed to build an outgoing message.
type Message struct {
	From Address
	// Sender: who actually sends when it isn't From (sending on behalf of From).
	Sender     *Address
	To, Cc     []Address
	ReplyTo    []Address
	Subject    string
	Date       time.Time
	MessageID  string   // without angle brackets
	InReplyTo  string   // without angle brackets
	References []string // without angle brackets, oldest first
	UserAgent  string
	// Headers are extra header fields written after User-Agent (e.g.
	// X-Postern-Id, Auto-Submitted). Values are written as given (ASCII).
	Headers [][2]string

	Text     string // plain text body; derived from HTML when empty and HTML is set
	HTML     string // HTML body (fragment or full document)
	Calendar *Calendar

	// PlainText sends Text only, as format=flowed text/plain (no HTML
	// alternative); HTML and inline parts are not used (inline parts go
	// out as attachments).
	PlainText bool

	Inline      []Part // multipart/related parts referenced by cid: from HTML
	Attachments []Part

	// DispositionNotificationTo asks for a read receipt (RFC 8098).
	DispositionNotificationTo *Address
	// Reaction makes the message an email reaction in Gmail's format: a
	// text/vnd.google.email-reaction+json part between the plain-text and
	// HTML fallbacks.
	Reaction *Reaction
	// Report makes the message a read receipt (RFC 8098 MDN): a
	// multipart/report with Text as the human-readable part. HTML, Inline
	// and Attachments are ignored.
	Report *Report

	// Boundary returns a multipart boundary; nil uses random boundaries.
	// The n-th call (0-based) is for the n-th multipart container created.
	Boundary func(n int) string
}

// MaxReferences caps the References header (RFC 5322 suggests keeping the
// first and the most recent identifiers when trimming).
const MaxReferences = 20

// Build renders the message as RFC 5322 bytes with CRLF line endings. It
// never writes a Bcc header.
func Build(m *Message) ([]byte, error) {
	if m.From.Email == "" {
		return nil, errors.New("mimebuild: missing From")
	}
	if m.MessageID == "" {
		return nil, errors.New("mimebuild: missing Message-ID")
	}
	b := &builder{m: m}
	body, err := b.bodyTree()
	if err != nil {
		return nil, err
	}

	// Headers in the order they should appear.
	type kv struct{ k, v string }
	var hs []kv
	add := func(k, v string) {
		if strings.ContainsAny(v, "\r\n") {
			v = strings.NewReplacer("\r", " ", "\n", " ").Replace(v)
		}
		hs = append(hs, kv{k, v})
	}
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	add("MIME-Version", "1.0")
	add("Date", date.UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700"))
	add("From", formatAddress(m.From))
	if m.Sender != nil && m.Sender.Email != "" && !strings.EqualFold(m.Sender.Email, m.From.Email) {
		add("Sender", formatAddress(*m.Sender))
	}
	if len(m.ReplyTo) > 0 {
		add("Reply-To", formatAddressList(m.ReplyTo))
	}
	if len(m.To) > 0 {
		add("To", formatAddressList(m.To))
	}
	if len(m.Cc) > 0 {
		add("Cc", formatAddressList(m.Cc))
	}
	if len(m.To) == 0 && len(m.Cc) == 0 {
		// Only Bcc recipients: RFC 5322 allows an empty group to hide them.
		add("To", "undisclosed-recipients:;")
	}
	add("Subject", EncodeHeader(m.Subject))
	add("Message-ID", "<"+trimID(m.MessageID)+">")
	if m.InReplyTo != "" {
		add("In-Reply-To", "<"+trimID(m.InReplyTo)+">")
	}
	if refs := CapReferences(m.References, MaxReferences); len(refs) > 0 {
		add("References", "<"+strings.Join(refs, "> <")+">")
	}
	if m.UserAgent != "" {
		add("User-Agent", m.UserAgent)
	}
	if m.DispositionNotificationTo != nil && m.DispositionNotificationTo.Email != "" {
		add("Disposition-Notification-To", formatAddress(*m.DispositionNotificationTo))
	}
	for _, x := range m.Headers {
		add(x[0], x[1])
	}
	for _, f := range body.header {
		add(f.k, f.v)
	}

	// go-message's header inserts new fields at the top: add in reverse.
	var h message.Header
	for i := len(hs) - 1; i >= 0; i-- {
		h.Add(hs[i].k, hs[i].v)
	}
	var buf bytes.Buffer
	w, err := message.CreateWriter(&buf, h)
	if err != nil {
		return nil, fmt.Errorf("mimebuild: %w", err)
	}
	if err := writeBody(w, body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type field struct{ k, v string }

// node is one MIME entity: a leaf with data or a multipart container.
type node struct {
	header   []field // Content-* fields
	data     []byte
	children []*node
}

type builder struct {
	m        *Message
	nextBndy int
}

func (b *builder) boundary() string {
	n := b.nextBndy
	b.nextBndy++
	if b.m.Boundary != nil {
		return b.m.Boundary(n)
	}
	var r [12]byte
	_, _ = rand.Read(r[:])
	return "mc-" + hex.EncodeToString(r[:])
}

func (b *builder) multipart(sub string, children ...*node) *node {
	ct := mime.FormatMediaType("multipart/"+sub, map[string]string{"boundary": b.boundary()})
	return &node{header: []field{{"Content-Type", ct}}, children: children}
}

func (b *builder) bodyTree() (*node, error) {
	m := b.m
	text := m.Text
	if text == "" && m.HTML != "" {
		text = HTMLToText(m.HTML)
	}
	text = normalizeNewlines(text)
	html := m.HTML
	if m.PlainText {
		html = ""
	}

	if m.Report != nil {
		return b.reportTree(text), nil
	}

	var alts []*node
	if m.PlainText {
		alts = append(alts, &node{
			header: []field{{"Content-Type", FlowedContentType}, {"Content-Transfer-Encoding", "quoted-printable"}},
			data:   []byte(EncodeFlowed(m.Text)),
		})
	} else {
		alts = append(alts, textLeaf("text/plain", text))
	}
	if m.Reaction != nil {
		alts = append(alts, reactionLeaf(m.Reaction.Emoji))
	}
	if html != "" {
		alts = append(alts, textLeaf("text/html", WrapHTMLDocument(m.HTML)))
	}
	if m.Calendar != nil {
		ct := mime.FormatMediaType("text/calendar", map[string]string{"charset": "utf-8", "method": strings.ToUpper(m.Calendar.Method)})
		alts = append(alts, &node{
			header: []field{{"Content-Type", ct}, {"Content-Transfer-Encoding", "base64"}},
			data:   m.Calendar.Data,
		})
	}

	// Pre-allocate boundaries outermost-first so they read naturally.
	needMixed := len(m.Attachments) > 0
	needRelated := len(m.Inline) > 0 && html != ""
	var mixed, related *node
	if needMixed {
		mixed = b.multipart("mixed")
	}
	if needRelated {
		related = b.multipart("related")
	}
	var root *node
	if len(alts) == 1 {
		root = alts[0]
	} else {
		root = b.multipart("alternative", alts...)
	}
	if needRelated {
		related.children = append(related.children, root)
		for _, p := range m.Inline {
			if p.ContentID == "" {
				return nil, fmt.Errorf("mimebuild: inline part %q has no Content-ID", p.Filename)
			}
			related.children = append(related.children, fileLeaf(p, "inline"))
		}
		root = related
	}
	inlineAsAttachments := !needRelated && len(m.Inline) > 0
	if needMixed || inlineAsAttachments {
		if mixed == nil {
			mixed = b.multipart("mixed")
		}
		mixed.children = append(mixed.children, root)
		if inlineAsAttachments {
			for _, p := range m.Inline {
				mixed.children = append(mixed.children, fileLeaf(p, "attachment"))
			}
		}
		for _, p := range m.Attachments {
			mixed.children = append(mixed.children, fileLeaf(p, "attachment"))
		}
		root = mixed
	}
	return root, nil
}

func textLeaf(mediaType, body string) *node {
	ct := mime.FormatMediaType(mediaType, map[string]string{"charset": "utf-8"})
	return &node{
		header: []field{{"Content-Type", ct}, {"Content-Transfer-Encoding", "quoted-printable"}},
		data:   []byte(body),
	}
}

func fileLeaf(p Part, disposition string) *node {
	name := SanitizeFilename(p.Filename)
	ct := p.ContentType
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt == "" || !strings.Contains(mt, "/") {
		mt, params = "application/octet-stream", nil
	}
	if params == nil {
		params = map[string]string{}
	}
	// Legacy "name" parameter, RFC 2047-encoded (read by older Outlook versions).
	params["name"] = EncodeHeader(name)
	hdr := []field{
		{"Content-Type", mime.FormatMediaType(mt, params)},
		// RFC 2231 (filename*=utf-8''...) for non-ASCII names.
		{"Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name})},
	}
	if p.ContentID != "" {
		hdr = append(hdr, field{"Content-ID", "<" + trimID(p.ContentID) + ">"})
	}
	cte := "base64"
	if mt == "message/rfc822" {
		// RFC 2046 §5.2.1: an attached message is not encoded (receivers
		// show it as a message only then); base64 stays the fallback for
		// data that can't travel as lines.
		cte = lineSafeEncoding(p.Data)
	}
	hdr = append(hdr, field{"Content-Transfer-Encoding", cte})
	return &node{header: hdr, data: p.Data}
}

// lineSafeEncoding returns "7bit" or "8bit" for data that is CRLF lines of
// at most 998 octets without NUL or bare CR/LF, else "base64".
func lineSafeEncoding(data []byte) string {
	enc := "7bit"
	lineLen := 0
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case c == '\r':
			if i+1 >= len(data) || data[i+1] != '\n' {
				return "base64"
			}
			i++
			lineLen = 0
			continue
		case c == '\n', c == 0:
			return "base64"
		case c >= 0x80:
			enc = "8bit"
		}
		if lineLen++; lineLen > 998 {
			return "base64"
		}
	}
	return enc
}

func headerOf(fs []field) message.Header {
	var h message.Header
	for i := len(fs) - 1; i >= 0; i-- {
		h.Add(fs[i].k, fs[i].v)
	}
	return h
}

func writeBody(w *message.Writer, n *node) error {
	if len(n.children) == 0 {
		if _, err := w.Write(n.data); err != nil {
			return err
		}
		return nil
	}
	for _, c := range n.children {
		cw, err := w.CreatePart(headerOf(c.header))
		if err != nil {
			return fmt.Errorf("mimebuild: %w", err)
		}
		if err := writeBody(cw, c); err != nil {
			return err
		}
		if err := cw.Close(); err != nil {
			return err
		}
	}
	return nil
}

// EncodeHeader RFC 2047-encodes s when it contains non-ASCII characters.
func EncodeHeader(s string) string {
	return mime.QEncoding.Encode("utf-8", s)
}

func formatAddress(a Address) string {
	name := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(a.Name))
	// gomail.Address is net/mail.Address: RFC 2047 for non-ASCII names,
	// quoting for names with specials. An umlaut domain is written in ASCII:
	// headers must not need more than any server understands.
	return (&gomail.Address{Name: name, Address: provider.ASCIIAddress(strings.TrimSpace(a.Email))}).String()
}

func formatAddressList(l []Address) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i] = formatAddress(a)
	}
	return strings.Join(s, ", ")
}

func trimID(id string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(id), "<"), ">")
}

// CapReferences de-duplicates ids and keeps at most max of them: the first
// (thread root) and the most recent max-1.
func CapReferences(ids []string, max int) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = trimID(id)
		if id == "" || seen[id] || strings.ContainsAny(id, " <>\r\n") {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if max > 0 && len(out) > max {
		out = append([]string{out[0]}, out[len(out)-(max-1):]...)
	}
	return out
}

// SanitizeFilename strips path components and control characters and caps
// the length (in bytes, on a rune boundary).
func SanitizeFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '"' {
			continue
		}
		b.WriteRune(r)
	}
	name = strings.TrimSpace(b.String())
	name = strings.Trim(name, ".")
	if name == "" {
		name = "attachment"
	}
	const max = 180
	if len(name) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		ext := ""
		if i := strings.LastIndex(name, "."); i > 0 && len(name)-i <= 10 {
			ext = name[i:]
		}
		for cut > 0 && cut+len(ext) > max {
			cut--
			for cut > 0 && !utf8.RuneStart(name[cut]) {
				cut--
			}
		}
		name = name[:cut] + ext
	}
	return name
}

// WrapHTMLDocument returns html as a complete document with a UTF-8 charset
// declaration (fragments are wrapped; documents are returned unchanged).
func WrapHTMLDocument(html string) string {
	l := strings.ToLower(html)
	if strings.Contains(l, "<html") {
		return html
	}
	return "<!DOCTYPE html>\n<html>\n<head>\n<meta http-equiv=\"Content-Type\" content=\"text/html; charset=utf-8\">\n</head>\n<body>\n" +
		html + "\n</body>\n</html>\n"
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// Reaction is an email reaction (Gmail's format).
type Reaction struct {
	Emoji string
}

// ReactionContentType is the media type of the reaction part.
const ReactionContentType = "text/vnd.google.email-reaction+json"

func reactionLeaf(emoji string) *node {
	data, _ := json.Marshal(struct {
		Version int    `json:"version"`
		Emoji   string `json:"emoji"`
	}{1, emoji})
	return &node{
		header: []field{{"Content-Type", ReactionContentType + "; charset=UTF-8"}, {"Content-Transfer-Encoding", "quoted-printable"}},
		data:   data,
	}
}

// Report is the machine-readable part of a read receipt (RFC 8098
// message/disposition-notification): its fields in order.
type Report struct {
	Fields [][2]string
}

func (b *builder) reportTree(text string) *node {
	var buf strings.Builder
	for _, f := range b.m.Report.Fields {
		v := strings.NewReplacer("\r", " ", "\n", " ").Replace(f[1])
		buf.WriteString(f[0] + ": " + v + "\r\n")
	}
	data := []byte(buf.String())
	ct := mime.FormatMediaType("multipart/report", map[string]string{"report-type": "disposition-notification", "boundary": b.boundary()})
	return &node{header: []field{{"Content-Type", ct}}, children: []*node{
		textLeaf("text/plain", text),
		{header: []field{{"Content-Type", "message/disposition-notification"}, {"Content-Transfer-Encoding", lineSafeEncoding(data)}}, data: data},
	}}
}
