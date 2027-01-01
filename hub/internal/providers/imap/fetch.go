package imap

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"postern/hub/internal/mail/mailmime"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"postern/hub/internal/provider"
)

// headerFields are fetched with BODY.PEEK[HEADER.FIELDS (...)].
var headerFields = []string{
	"Message-ID", "In-Reply-To", "References", "List-Unsubscribe", "List-Unsubscribe-Post", "List-Id",
	"Authentication-Results", "Auto-Submitted", "Precedence", "X-Auto-Response-Suppress", "X-Postern-Id",
}

// headerSection also asks for the sender and subject: the server's ENVELOPE
// loses them when a header has raw 8-bit characters.
var headerSection = &goimap.FetchItemBodySection{Specifier: goimap.PartSpecifierHeader, Peek: true,
	HeaderFields: append([]string{"From", "Subject"}, headerFields...)}

const (
	previewBytes = 2048
	snippetRunes = 200
	// rawMaxNew bounds Message.Raw for newly arrived mail; rawMaxRecent for
	// backfilled mail newer than rawRecentWindow.
	rawMaxNew       = 1 << 20
	rawMaxRecent    = 256 << 10
	rawRecentWindow = 3 * 24 * time.Hour
)

// plainHeaderSection also carries what the envelope would.
var plainHeaderSection = &goimap.FetchItemBodySection{Specifier: goimap.PartSpecifierHeader, Peek: true,
	HeaderFields: append([]string{"From", "Sender", "To", "Cc", "Bcc", "Reply-To", "Subject", "Date", "Content-Type"}, headerFields...)}

func (a *Adapter) metaFetchOptions() *goimap.FetchOptions {
	if a.plain.Load() {
		return &goimap.FetchOptions{UID: true, Flags: true, InternalDate: true, RFC822Size: true,
			BodySection: []*goimap.FetchItemBodySection{plainHeaderSection}, ModSeq: a.condstore()}
	}
	return &goimap.FetchOptions{
		UID:           true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		Envelope:      true,
		BodyStructure: &goimap.FetchItemBodyStructure{Extended: true},
		BodySection:   []*goimap.FetchItemBodySection{headerSection},
		ModSeq:        a.condstore(),
	}
}

func remoteID(uv uint32, uid goimap.UID) string {
	return strconv.FormatUint(uint64(uv), 10) + ":" + strconv.FormatUint(uint64(uid), 10)
}

// parseRemoteID splits "<uidvalidity>:<uid>".
func parseRemoteID(id string) (uint32, goimap.UID, error) {
	a, b, ok := strings.Cut(id, ":")
	if !ok {
		return 0, 0, fmt.Errorf("imap: malformed remote id %q", id)
	}
	uv, err1 := strconv.ParseUint(a, 10, 32)
	uid, err2 := strconv.ParseUint(b, 10, 32)
	if err1 != nil || err2 != nil || uid == 0 {
		return 0, 0, fmt.Errorf("imap: malformed remote id %q", id)
	}
	return uint32(uv), goimap.UID(uid), nil
}

func toAddress(a goimap.Address) provider.Address {
	return provider.Address{Name: strings.TrimSpace(mailmime.FixText(a.Name)), Email: a.Addr()}
}

func toAddresses(l []goimap.Address) []provider.Address {
	if len(l) == 0 {
		return nil
	}
	out := make([]provider.Address, 0, len(l))
	for _, a := range l {
		if a.IsGroupStart() || a.IsGroupEnd() || a.Mailbox == "" {
			continue
		}
		out = append(out, toAddress(a))
	}
	return out
}

// flagString canonicalises flags for digests.
func flagString(flags []goimap.Flag) string {
	l := make([]string, 0, len(flags))
	for _, f := range flags {
		s := strings.ToLower(string(f))
		if s == `\recent` {
			continue
		}
		l = append(l, s)
	}
	sortStrings(l)
	return strings.Join(l, " ")
}

func sortStrings(l []string) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j] < l[j-1]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

// ignoredKeywords are server/classifier bookkeeping, not user tags.
var ignoredKeywords = map[string]bool{
	"$junk": true, "$notjunk": true, "junk": true, "nonjunk": true, "notjunk": true,
	"$mdnsent": true, "$recent": true, "$hasattachment": true, "$hasnoattachment": true,
}

type flagBits struct {
	seen, flagged, answered, draft, deleted bool
	keywords                                []string
}

func parseFlags(flags []goimap.Flag) flagBits {
	var fb flagBits
	fb.keywords = []string{}
	for _, f := range flags {
		switch strings.ToLower(string(f)) {
		case `\seen`:
			fb.seen = true
		case `\flagged`:
			fb.flagged = true
		case `\answered`:
			fb.answered = true
		case `\draft`:
			fb.draft = true
		case `\deleted`:
			fb.deleted = true
		case `\recent`:
		default:
			if !strings.HasPrefix(string(f), `\`) && !ignoredKeywords[strings.ToLower(string(f))] {
				fb.keywords = append(fb.keywords, string(f))
			}
		}
	}
	return fb
}

// toMessage converts a FETCH result.
func (a *Adapter) toMessage(folder string, uv uint32, b *imapclient.FetchMessageBuffer) provider.Message {
	fb := parseFlags(b.Flags)
	m := provider.Message{
		Ref:             provider.MessageRef{RemoteID: remoteID(uv, b.UID), FolderRemoteID: folder},
		FolderRemoteIDs: []string{folder},
		ReceivedAt:      b.InternalDate,
		Seen:            fb.seen,
		Flagged:         fb.flagged,
		Answered:        fb.answered,
		Draft:           fb.draft,
		Keywords:        fb.keywords,
		Size:            b.RFC822Size,
		Headers:         textproto.MIMEHeader{},
	}
	if env := b.Envelope; env != nil {
		from := env.From
		if len(from) == 0 {
			from = env.Sender
		}
		if l := toAddresses(from); len(l) > 0 {
			m.From = &l[0]
		}
		m.To = toAddresses(env.To)
		m.Cc = toAddresses(env.Cc)
		m.Bcc = toAddresses(env.Bcc)
		m.ReplyTo = toAddresses(env.ReplyTo)
		// Servers default the envelope Reply-To to From; only keep a
		// Reply-To that actually differs.
		if len(m.ReplyTo) == 1 && m.From != nil && strings.EqualFold(m.ReplyTo[0].Email, m.From.Email) {
			m.ReplyTo = nil
		}
		m.Subject = mailmime.FixText(env.Subject)
		m.Date = env.Date
		m.MessageID = env.MessageID
		if len(env.InReplyTo) > 0 {
			m.InReplyTo = env.InReplyTo[0]
		}
	}
	raw := b.FindBodySection(headerSection)
	if len(raw) == 0 {
		if raw = b.FindBodySection(plainHeaderSection); len(raw) > 0 {
			envelopeFromHeader(&m, parseHeader(raw))
		}
	}
	if len(raw) > 0 {
		h := parseHeader(raw)
		repairEnvelope(&m, h)
		for _, k := range headerFields {
			if v := h.Values(k); len(v) > 0 {
				m.Headers[textproto.CanonicalMIMEHeaderKey(k)] = v
			}
		}
		m.References = msgIDs(h.Get("References"))
		if m.MessageID == "" {
			if ids := msgIDs(h.Get("Message-Id")); len(ids) > 0 {
				m.MessageID = ids[0]
			}
		}
		if m.InReplyTo == "" {
			if ids := msgIDs(h.Get("In-Reply-To")); len(ids) > 0 {
				m.InReplyTo = ids[0]
			}
		}
	}
	if m.Date.IsZero() {
		m.Date = m.ReceivedAt
	}
	if b.BodyStructure != nil {
		m.HasAttachments = hasAttachments(b.BodyStructure)
	}
	return m
}

// repairEnvelope takes the subject and sender from the header lines where the
// ENVELOPE has none or broke their characters.
func repairEnvelope(m *provider.Message, h textproto.MIMEHeader) {
	if m.Subject == "" || strings.ContainsRune(m.Subject, utf8.RuneError) {
		if v := h.Get("Subject"); v != "" {
			m.Subject = mailmime.DecodeHeader(v)
		}
	}
	if m.From == nil || m.From.Email == "" || strings.ContainsRune(m.From.Name, utf8.RuneError) {
		if v := h.Get("From"); v != "" {
			if l := headerAddresses(textproto.MIMEHeader{"From": {mailmime.FixText(v)}}, "From"); len(l) > 0 {
				m.From = &l[0]
			}
		}
	}
}

// envelopeFromHeader fills what toMessage otherwise takes from ENVELOPE and
// BODYSTRUCTURE.
func envelopeFromHeader(m *provider.Message, h textproto.MIMEHeader) {
	from := headerAddresses(h, "From")
	if len(from) == 0 {
		from = headerAddresses(h, "Sender")
	}
	if len(from) > 0 {
		m.From = &from[0]
	}
	m.To, m.Cc, m.Bcc = headerAddresses(h, "To"), headerAddresses(h, "Cc"), headerAddresses(h, "Bcc")
	m.ReplyTo = headerAddresses(h, "Reply-To")
	if len(m.ReplyTo) == 1 && m.From != nil && strings.EqualFold(m.ReplyTo[0].Email, m.From.Email) {
		m.ReplyTo = nil
	}
	m.Subject = mailmime.DecodeHeader(h.Get("Subject"))
	if d, err := mail.ParseDate(h.Get("Date")); err == nil {
		m.Date = d
	}
	m.HasAttachments = strings.HasPrefix(strings.ToLower(strings.TrimSpace(h.Get("Content-Type"))), "multipart/mixed")
}

func decodeHeaderWords(v string) string {
	dec := mime.WordDecoder{CharsetReader: charset.Reader}
	if s, err := dec.DecodeHeader(v); err == nil {
		return s
	}
	return v
}

var looseAddress = regexp.MustCompile(`[^\s<>"(),;:]+@[^\s<>"(),;:]+`)

// headerAddresses reads an address header; one that isn't valid still yields
// the addresses in it.
func headerAddresses(h textproto.MIMEHeader, field string) []provider.Address {
	v := mailmime.FixText(strings.Join(h.Values(field), ", ")) // raw 8-bit bytes
	if strings.TrimSpace(v) == "" {
		return nil
	}
	p := mail.AddressParser{WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}
	if l, err := p.ParseList(v); err == nil {
		out := make([]provider.Address, 0, len(l))
		for _, a := range l {
			out = append(out, provider.Address{Name: strings.TrimSpace(mailmime.FixText(a.Name)), Email: a.Address})
		}
		return out
	}
	var out []provider.Address
	at := 0
	for _, loc := range looseAddress.FindAllStringIndex(v, -1) {
		name := strings.Trim(decodeHeaderWords(v[at:loc[0]]), " \t<>,;\"\\")
		out = append(out, provider.Address{Name: name, Email: v[loc[0]:loc[1]]})
		at = loc[1]
	}
	return out
}

func parseHeader(raw []byte) textproto.MIMEHeader {
	if !bytes.HasSuffix(raw, []byte("\r\n\r\n")) && !bytes.HasSuffix(raw, []byte("\n\n")) {
		raw = append(append([]byte(nil), raw...), "\r\n\r\n"...)
	}
	h, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(raw))).ReadMIMEHeader()
	if err != nil && h == nil {
		return textproto.MIMEHeader{}
	}
	return h
}

// msgIDs extracts <...> message ids (without brackets); bare tokens are
// accepted when no brackets are present.
func msgIDs(v string) []string {
	var out []string
	for {
		i := strings.IndexByte(v, '<')
		if i < 0 {
			break
		}
		j := strings.IndexByte(v[i:], '>')
		if j < 0 {
			break
		}
		if id := strings.TrimSpace(v[i+1 : i+j]); id != "" {
			out = append(out, id)
		}
		v = v[i+j+1:]
	}
	if len(out) == 0 {
		for _, f := range strings.Fields(v) {
			if strings.Contains(f, "@") {
				out = append(out, strings.Trim(f, "<>,"))
			}
		}
	}
	return out
}

// hasAttachments reports parts that are attachments (explicit disposition,
// or a named non-text leaf that is not referenced inline by Content-ID).
func hasAttachments(bs goimap.BodyStructure) bool {
	found := false
	bs.Walk(func(path []int, part goimap.BodyStructure) bool {
		sp, ok := part.(*goimap.BodyStructureSinglePart)
		if !ok {
			return !found
		}
		disp := ""
		if d := sp.Disposition(); d != nil {
			disp = strings.ToLower(d.Value)
		}
		mt := sp.MediaType()
		switch {
		case mailmime.IsSignature(mt): // shown as the message's signature, not a file
		case disp == "attachment":
			found = true
		case disp == "inline" && sp.ID != "":
		case sp.Filename() != "" && !strings.HasPrefix(mt, "text/plain") && !strings.HasPrefix(mt, "text/html") && sp.ID == "":
			found = true
		case strings.HasPrefix(mt, "message/rfc822"):
			found = true
		}
		return !found
	})
	return found
}

// previewPart locates the best text part for a snippet.
type previewPart struct {
	path     []int
	encoding string
	charset  string
	html     bool
}

func findPreviewPart(bs goimap.BodyStructure) *previewPart {
	var plain, htm *previewPart
	bs.Walk(func(path []int, part goimap.BodyStructure) bool {
		sp, ok := part.(*goimap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		if d := sp.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") {
			return true
		}
		p := &previewPart{path: append([]int(nil), path...), encoding: strings.ToLower(sp.Encoding), charset: sp.Params["charset"]}
		switch sp.MediaType() {
		case "text/plain":
			if plain == nil {
				plain = p
			}
		case "text/html":
			if htm == nil {
				p.html = true
				htm = p
			}
		}
		return true
	})
	if plain != nil {
		return plain
	}
	return htm
}

var (
	reStyle  = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpace  = regexp.MustCompile(`\s+`)
	reQuoted = regexp.MustCompile(`(?m)^>.*$`)
)

// decodePreview turns a (possibly truncated) part prefix into a snippet.
func decodePreview(p *previewPart, raw []byte) string {
	var body []byte
	switch p.encoding {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, raw)
		clean = clean[:len(clean)/4*4]
		body, _ = base64.StdEncoding.DecodeString(string(clean))
		if body == nil {
			dec := make([]byte, base64.StdEncoding.DecodedLen(len(clean)))
			n, _ := base64.StdEncoding.Decode(dec, clean)
			body = dec[:n]
		}
	case "quoted-printable":
		// Drop a trailing partial escape so the reader does not fail.
		if i := bytes.LastIndexByte(raw, '='); i >= 0 && len(raw)-i < 3 {
			raw = raw[:i]
		}
		body, _ = io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw)))
	default:
		body = raw
	}
	// The cut may have split a multi-byte character at the end.
	if cs := strings.ToLower(p.charset); cs == "" || cs == "utf-8" {
		for i := len(body) - 1; i >= 0 && i >= len(body)-3; i-- {
			if utf8.RuneStart(body[i]) {
				if !utf8.FullRune(body[i:]) {
					body = body[:i]
				}
				break
			}
		}
	}
	mediaType := "text/plain"
	if p.html {
		mediaType = "text/html"
	}
	// The same reading of charsets as the message itself gets later.
	s := mailmime.DecodeText(body, p.charset, mediaType)
	if p.html {
		s = reStyle.ReplaceAllString(s, " ")
		s = reTag.ReplaceAllString(s, " ")
		s = html.UnescapeString(s)
	} else {
		s = reQuoted.ReplaceAllString(s, " ")
	}
	s = strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
	if utf8.RuneCountInString(s) > snippetRunes {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:snippetRunes])) + "…"
	}
	return s
}
