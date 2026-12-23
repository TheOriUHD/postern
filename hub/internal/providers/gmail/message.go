package gmail

import (
	"html"
	"net/mail"
	"net/textproto"
	"net/url"
	"postern/hub/internal/mail/mailmime"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// metadataHeaders are requested with format=metadata.
var metadataHeaders = []string{
	"From", "To", "Cc", "Bcc", "Reply-To", "Subject", "Date",
	"Message-ID", "In-Reply-To", "References",
	"List-Unsubscribe", "List-Unsubscribe-Post", "List-Id",
	"Authentication-Results", "Auto-Submitted", "Precedence",
	"X-Auto-Response-Suppress", "Content-Type", "X-Postern-Id",
}

func metadataQuery() url.Values {
	q := url.Values{"format": {"metadata"}}
	q["metadataHeaders"] = metadataHeaders
	return q
}

type apiHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type apiPart struct {
	PartID   string      `json:"partId"`
	MimeType string      `json:"mimeType"`
	Filename string      `json:"filename"`
	Headers  []apiHeader `json:"headers"`
	Body     struct {
		Size         int64  `json:"size"`
		AttachmentID string `json:"attachmentId"`
	} `json:"body"`
	Parts []apiPart `json:"parts"`
}

type apiMessage struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	Snippet      string   `json:"snippet"`
	HistoryID    string   `json:"historyId"`
	InternalDate string   `json:"internalDate"`
	SizeEstimate int64    `json:"sizeEstimate"`
	Payload      *apiPart `json:"payload"`
	Raw          string   `json:"raw"`
}

func hasLabel(labels []string, id string) bool {
	for _, l := range labels {
		if l == id {
			return true
		}
	}
	return false
}

// folderIDs filters labels down to reported folders; never nil.
func folderIDs(labels []string, folders map[string]bool) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if folders[l] {
			out = append(out, l)
		}
	}
	return out
}

// toMessage converts a format=metadata message.
func (a *Adapter) toMessage(m *apiMessage, folders map[string]bool) provider.Message {
	a.noteLabels(m.LabelIDs)
	msg := provider.Message{
		Ref:              provider.MessageRef{RemoteID: m.ID},
		FolderRemoteIDs:  folderIDs(m.LabelIDs, folders),
		ProviderThreadID: m.ThreadID,
		Seen:             !hasLabel(m.LabelIDs, labelUnread),
		Flagged:          hasLabel(m.LabelIDs, labelStarred),
		Draft:            hasLabel(m.LabelIDs, labelDraft),
		Size:             m.SizeEstimate,
		Snippet:          strings.TrimSpace(html.UnescapeString(m.Snippet)),
		Headers:          make(textproto.MIMEHeader),
	}
	if ms, err := strconv.ParseInt(m.InternalDate, 10, 64); err == nil && ms > 0 {
		msg.ReceivedAt = time.UnixMilli(ms).UTC()
	}
	ct := ""
	if m.Payload != nil {
		for _, h := range m.Payload.Headers {
			msg.Headers.Add(textproto.CanonicalMIMEHeaderKey(h.Name), h.Value)
		}
		ct = m.Payload.MimeType
	}
	hdr := msg.Headers
	if f := a.parseAddressList(hdr.Get("From")); len(f) > 0 {
		from := f[0]
		msg.From = &from
	}
	msg.To = a.parseAddressList(strings.Join(hdr.Values("To"), ", "))
	msg.Cc = a.parseAddressList(strings.Join(hdr.Values("Cc"), ", "))
	msg.Bcc = a.parseAddressList(strings.Join(hdr.Values("Bcc"), ", "))
	msg.ReplyTo = a.parseAddressList(strings.Join(hdr.Values("Reply-To"), ", "))
	msg.Subject = a.decodeHeader(hdr.Get("Subject"))
	if ids := parseMsgIDs(hdr.Get("Message-Id")); len(ids) > 0 {
		msg.MessageID = ids[0]
	}
	if ids := parseMsgIDs(hdr.Get("In-Reply-To")); len(ids) > 0 {
		msg.InReplyTo = ids[0]
	}
	msg.References = parseMsgIDs(strings.Join(hdr.Values("References"), " "))
	if d := strings.TrimSpace(hdr.Get("Date")); d != "" {
		if t, err := mail.ParseDate(d); err == nil {
			msg.Date = t
		}
	}
	if msg.Date.IsZero() {
		msg.Date = msg.ReceivedAt
	}
	if ct == "" {
		ct = hdr.Get("Content-Type")
	}
	msg.HasAttachments = hasAttachments(m.Payload, ct)
	return msg
}

// hasAttachments is a best-effort guess from metadata: any part with a
// filename, or a multipart/mixed top level.
func hasAttachments(p *apiPart, contentType string) bool {
	if p != nil && partHasFilename(p) {
		return true
	}
	mt := strings.ToLower(strings.TrimSpace(contentType))
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	return mt == "multipart/mixed"
}

func partHasFilename(p *apiPart) bool {
	if p.Filename != "" && !mailmime.IsSignature(p.MimeType) {
		return true
	}
	for i := range p.Parts {
		if partHasFilename(&p.Parts[i]) {
			return true
		}
	}
	return false
}

func (a *Adapter) decodeHeader(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !strings.Contains(s, "=?") {
		return s
	}
	if d, err := a.dec.DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// parseAddressList parses an address header leniently: net/mail first, then
// a per-entry fallback that extracts anything that looks like an address.
func (a *Adapter) parseAddressList(v string) []provider.Address {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	p := mail.AddressParser{WordDecoder: a.dec}
	if list, err := p.ParseList(v); err == nil {
		out := make([]provider.Address, 0, len(list))
		for _, ad := range list {
			out = append(out, provider.Address{Name: ad.Name, Email: ad.Address})
		}
		return out
	}
	var out []provider.Address
	for _, part := range splitAddresses(v) {
		if ad, err := p.Parse(part); err == nil {
			out = append(out, provider.Address{Name: ad.Name, Email: ad.Address})
			continue
		}
		if addr := a.looseAddress(part); addr.Email != "" {
			out = append(out, addr)
		}
	}
	return out
}

// looseAddress handles malformed entries like `Foo Bar <foo@x>` with
// unquoted specials or bare `foo@x (Foo)`.
func (a *Adapter) looseAddress(s string) provider.Address {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i:], '>'); j > 0 {
			email := strings.TrimSpace(s[i+1 : i+j])
			if strings.Contains(email, "@") {
				name := strings.Trim(strings.TrimSpace(s[:i]), `"' `)
				return provider.Address{Name: a.decodeHeader(name), Email: email}
			}
		}
	}
	for _, f := range strings.Fields(s) {
		f = strings.Trim(f, "<>()\"',;")
		if strings.Count(f, "@") == 1 && !strings.HasPrefix(f, "@") && !strings.HasSuffix(f, "@") {
			return provider.Address{Email: f}
		}
	}
	return provider.Address{}
}

// splitAddresses splits on commas outside quotes, comments and angle brackets.
func splitAddresses(s string) []string {
	var (
		out     []string
		start   int
		inQuote bool
		depth   int // () comments
		angle   bool
	)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && inQuote:
			i++
		case c == '"':
			inQuote = !inQuote
		case inQuote:
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == '<':
			angle = true
		case c == '>':
			angle = false
		case c == ',' && depth == 0 && !angle:
			if p := strings.TrimSpace(s[start:i]); p != "" {
				out = append(out, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		out = append(out, p)
	}
	return out
}

// parseMsgIDs extracts message ids (without angle brackets) from a
// Message-ID / In-Reply-To / References value, oldest first.
func parseMsgIDs(v string) []string {
	var out []string
	rest := v
	for {
		i := strings.IndexByte(rest, '<')
		if i < 0 {
			break
		}
		j := strings.IndexByte(rest[i:], '>')
		if j < 0 {
			break
		}
		if id := strings.TrimSpace(rest[i+1 : i+j]); id != "" {
			out = append(out, id)
		}
		rest = rest[i+j+1:]
	}
	if len(out) == 0 {
		for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '\t' || r == ',' || r == '\r' || r == '\n' }) {
			if strings.Contains(f, "@") {
				out = append(out, strings.Trim(f, "<>"))
			}
		}
	}
	return out
}
