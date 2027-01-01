// Package mailmime parses RFC 5322 / MIME messages for the mail engine:
// body selection (text and HTML), attachments and inline parts, legacy
// charsets, calendar invites and list headers.
//
// The parser is deliberately tolerant: broken boundaries, unknown charsets
// and malformed headers degrade to "best effort" instead of failing, and no
// input makes it panic.
package mailmime

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
	gmtextproto "github.com/emersion/go-message/textproto"
	"github.com/smallstep/pkcs7"

	htmlcharset "golang.org/x/net/html/charset"
	"postern/hub/internal/mail/tnef"
)

// Part describes a non-body leaf of the MIME tree (attachment or inline part).
type Part struct {
	Index       int    // depth-first index of the part in the MIME tree (root = 0)
	Filename    string // never empty for attachments (synthesized when missing)
	ContentType string // lowercase media type, e.g. "image/png"
	Size        int64  // decoded size in bytes
	Inline      bool   // referenced from the HTML by cid:, or an inline related/unnamed image
	ContentID   string // without angle brackets
	Disguised   bool   // a program whose name pretends to be a document
	// Calendar: the invitation itself, listed as "invite.ics" so that a
	// forward carries it. Clients show the invite card instead, and it is not
	// a paperclip.
	Calendar bool
}

// InviteName names the invitation listed as a file (Part.Calendar).
const InviteName = "invite.ics"

// Parsed is the decoded content of a message.
type Parsed struct {
	Headers     textproto.MIMEHeader // top-level headers, canonical keys, RFC 2047 decoded, valid UTF-8
	Text        string               // text/plain body (UTF-8); "" if the message has none
	HTML        string               // text/html body (UTF-8), unsanitized; "" if none
	ICS         string               // first text/calendar (or application/ics) part
	Attachments []Part               // every non-body leaf, in tree order
	// Reaction: the message is an email reaction (a valid
	// text/vnd.google.email-reaction+json part that isn't an attachment).
	Reaction *Reaction
	// Signed: a multipart/signed message. Its detached signature is not in
	// Attachments: it is shown as the message's signature (msgsig), not as a file.
	Signed bool
	// Encrypted: "smime" or "pgp" when the content can't be read here.
	Encrypted string
}

// IsSignature reports a detached S/MIME or PGP signature part.
func IsSignature(mediaType string) bool {
	switch strings.ToLower(mediaType) {
	case "application/pkcs7-signature", "application/x-pkcs7-signature", "application/pgp-signature":
		return true
	}
	return false
}

// Limits protecting against hostile input.
const (
	maxDepth = 32
	maxParts = 2000
)

// ErrNoPart is returned by OpenPart for an unknown index.
var ErrNoPart = errors.New("mailmime: no such part")

// node is one entity of the parsed MIME tree.
type node struct {
	index     int
	header    hdr
	mediaType string
	params    map[string]string
	disp      string
	dparams   map[string]string
	body      []byte // transfer-decoded body (leaves) or raw body (multiparts)
	children  []*node
	multipart bool
}

// Parse decodes raw into its bodies and parts. It only returns an error for
// empty input; malformed messages are parsed on a best-effort basis.
func Parse(raw []byte) (p *Parsed, err error) {
	defer func() {
		if r := recover(); r != nil {
			p, err = fallbackParse(raw), nil
		}
	}()
	if len(raw) == 0 {
		return nil, errors.New("mailmime: empty message")
	}
	root := buildTree(raw)
	return assemble(root), nil
}

// OpenPart returns the metadata and decoded bytes of the part with the given
// index (as reported in Parsed.Attachments).
func OpenPart(raw []byte, index int) (part Part, data []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			part, data, err = Part{}, nil, fmt.Errorf("mailmime: open part: %v", r)
		}
	}()
	if len(raw) == 0 {
		return Part{}, nil, ErrNoPart
	}
	root := buildTree(raw)
	parsed := assemble(root)
	for _, a := range parsed.Attachments {
		if a.Index != index {
			continue
		}
		if parent, k, ok := tnefPart(index); ok {
			n := findNode(root, parent)
			if n == nil {
				break
			}
			d, err := tnef.Decode(n.body)
			if err != nil || k >= len(d.Attachments) {
				break
			}
			return a, d.Attachments[k].Data, nil
		}
		n := findNode(root, index)
		if n == nil {
			break
		}
		return a, n.body, nil
	}
	return Part{}, nil, ErrNoPart
}

// Files inside a winmail.dat (TNEF) part are listed instead of it, with
// indexes of their own: TNEFBase + 1000 × the part's index + the file's
// position in the stream.
const (
	TNEFBase     = 1_000_000
	tnefPerPart  = 1000
	maxTNEFFiles = 500
)

func tnefPart(index int) (parent, k int, ok bool) {
	if index < TNEFBase {
		return 0, 0, false
	}
	i := index - TNEFBase
	return i / tnefPerPart, i % tnefPerPart, true
}

// isTNEF reports a winmail.dat part.
func isTNEF(n *node) bool {
	if n.mediaType == "application/ms-tnef" || n.mediaType == "application/vnd.ms-tnef" {
		return true
	}
	return strings.EqualFold(rawFilename(n), "winmail.dat")
}

func findNode(n *node, index int) *node {
	if n.index == index {
		return n
	}
	for _, c := range n.children {
		if f := findNode(c, index); f != nil {
			return f
		}
	}
	return nil
}

func fallbackParse(raw []byte) *Parsed {
	h, body := splitHeader(raw)
	return &Parsed{Headers: h.mimeHeader(), Text: decodeText(body, "", "text/plain"), Attachments: []Part{}}
}

// ─────────────────────────────────────────────────────────── headers ──

type field struct{ key, value string }

// hdr is an ordered header with case-insensitive lookup.
type hdr struct{ fields []field }

func (h hdr) get(k string) string {
	for _, f := range h.fields {
		if strings.EqualFold(f.key, k) {
			return f.value
		}
	}
	return ""
}

func (h hdr) mimeHeader() textproto.MIMEHeader {
	out := make(textproto.MIMEHeader, len(h.fields))
	for _, f := range h.fields {
		k := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(f.key))
		if k == "" {
			continue
		}
		out[k] = append(out[k], DecodeHeader(f.value))
	}
	return out
}

func fromGM(h gmtextproto.Header) hdr {
	var out hdr
	fs := h.Fields()
	for fs.Next() {
		out.fields = append(out.fields, field{fs.Key(), unfold(fs.Value())})
	}
	return out
}

func unfold(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return strings.TrimSpace(s)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// splitHeader leniently parses the header block at the start of raw and
// returns it with the remaining body. Invalid header lines are skipped; a
// message that does not start with a header is treated as body only.
func splitHeader(raw []byte) (hdr, []byte) {
	var h hdr
	rest := raw
	first := true
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, '\n')
		var line []byte
		if i < 0 {
			line, rest = rest, nil
		} else {
			line, rest = rest[:i], rest[i+1:]
		}
		line = bytes.TrimRight(line, "\r")
		if len(line) == 0 {
			return h, rest
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(h.fields) > 0 {
				h.fields[len(h.fields)-1].value += " " + strings.TrimSpace(string(line))
			}
			first = false
			continue
		}
		c := bytes.IndexByte(line, ':')
		if c <= 0 || !validKey(line[:c]) {
			if first {
				// Not a header at all: the whole input is the body.
				return hdr{}, raw
			}
			continue // skip junk line
		}
		first = false
		h.fields = append(h.fields, field{string(bytes.TrimSpace(line[:c])), strings.TrimSpace(string(line[c+1:]))})
	}
	return h, nil
}

func validKey(k []byte) bool {
	k = bytes.TrimRight(k, " \t")
	if len(k) == 0 {
		return false
	}
	for _, c := range k {
		if c <= ' ' || c >= 127 {
			return false
		}
	}
	return true
}

var wordDecoder = &mime.WordDecoder{CharsetReader: func(cs string, r io.Reader) (io.Reader, error) {
	cs = strings.ToLower(cs)
	if cs == "utf-8" || cs == "us-ascii" || cs == "utf8" {
		return r, nil
	}
	return charset.Reader(cs, r)
}}

// DecodeHeader decodes RFC 2047 encoded words and returns valid UTF-8
// (raw 8-bit header bytes are interpreted as UTF-8, falling back to
// Windows-1252).
func DecodeHeader(s string) string {
	s = toUTF8([]byte(s))
	if strings.Contains(s, "=?") {
		if d, err := wordDecoder.DecodeHeader(s); err == nil {
			s = d
		} else {
			s = decodeWordsLenient(s)
		}
	}
	return fixC1(strings.ToValidUTF8(s, "�"))
}

// decodeWordsLenient decodes each encoded word separately, keeping the ones
// that fail as-is.
func decodeWordsLenient(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "=?")
		if i < 0 {
			b.WriteString(s)
			break
		}
		j := strings.Index(s[i+2:], "?=")
		// An encoded word has the form =?charset?enc?text?= (3 inner '?').
		end := -1
		if j >= 0 {
			cand := s[i : i+2+j+2]
			if strings.Count(cand, "?") >= 4 {
				end = i + 2 + j + 2
			} else if k := strings.Index(s[i+2+j+2:], "?="); k >= 0 {
				end = i + 2 + j + 2 + k + 2
			}
		}
		if end < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		word := s[i:end]
		if d, err := wordDecoder.Decode(word); err == nil {
			b.WriteString(d)
		} else {
			b.WriteString(word)
		}
		s = s[end:]
		// Whitespace between adjacent encoded words is dropped (RFC 2047 6.2).
		if t := strings.TrimLeft(s, " \t"); strings.HasPrefix(t, "=?") {
			s = t
		}
	}
	return b.String()
}

// parseParams parses a Content-Type / Content-Disposition value leniently.
func parseParams(v string) (string, map[string]string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", map[string]string{}
	}
	mt, params, err := mime.ParseMediaType(v)
	if err == nil {
		for k, pv := range params {
			params[k] = DecodeHeader(pv)
		}
		// mime.ParseMediaType drops RFC 2231 values in charsets other than
		// UTF-8/ASCII: recover them manually.
		if strings.Contains(v, "*=") {
			for k, pv := range lenientParams(v) {
				if _, ok := params[k]; !ok {
					params[k] = pv
				}
			}
		}
		return strings.ToLower(mt), params
	}
	// Lenient fallback: "type/sub; a=b; filename=my file.pdf".
	parts := strings.SplitN(v, ";", 2)
	mt = strings.ToLower(strings.TrimSpace(parts[0]))
	if i := strings.IndexAny(mt, " \t,"); i >= 0 {
		mt = mt[:i]
	}
	params = map[string]string{}
	if len(parts) == 2 {
		params = lenientParams(v)
	}
	return mt, params
}

// lenientParams extracts parameters from a header value without strict
// RFC 2045 validation, including RFC 2231 continuations and charsets.
func lenientParams(v string) map[string]string {
	out := map[string]string{}
	type cont struct {
		parts   map[int]string
		encoded bool
	}
	conts := map[string]*cont{}
	i := strings.IndexByte(v, ';')
	if i < 0 {
		return out
	}
	rest := v[i+1:]
	for len(rest) > 0 {
		rest = strings.TrimLeft(rest, " \t;")
		if rest == "" {
			break
		}
		eq := strings.IndexByte(rest, '=')
		if eq < 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(rest[:eq]))
		rest = strings.TrimLeft(rest[eq+1:], " \t")
		var val string
		if strings.HasPrefix(rest, `"`) {
			// quoted string with backslash escapes
			var b strings.Builder
			j := 1
			for ; j < len(rest); j++ {
				c := rest[j]
				if c == '\\' && j+1 < len(rest) {
					j++
					b.WriteByte(rest[j])
					continue
				}
				if c == '"' {
					break
				}
				b.WriteByte(c)
			}
			val = b.String()
			if j < len(rest) {
				rest = rest[j+1:]
			} else {
				rest = ""
			}
			if k := strings.IndexByte(rest, ';'); k >= 0 {
				rest = rest[k:]
			} else {
				rest = ""
			}
		} else {
			k := strings.IndexByte(rest, ';')
			if k < 0 {
				val, rest = strings.TrimSpace(rest), ""
			} else {
				val, rest = strings.TrimSpace(rest[:k]), rest[k:]
			}
		}
		// RFC 2231: name*=charset'lang'value, name*0*=..., name*1=...
		if star := strings.IndexByte(key, '*'); star >= 0 {
			base := key[:star]
			suffix := key[star+1:]
			encoded := strings.HasSuffix(key, "*")
			n := 0
			if suffix != "" && suffix != "*" {
				num := strings.TrimSuffix(suffix, "*")
				if x, err := strconv.Atoi(num); err == nil {
					n = x
				}
			}
			c := conts[base]
			if c == nil {
				c = &cont{parts: map[int]string{}}
				conts[base] = c
			}
			if n == 0 && encoded {
				c.encoded = true
			}
			if encoded && n > 0 {
				val = "\x00enc" + val
			}
			c.parts[n] = val
			continue
		}
		out[key] = DecodeHeader(val)
	}
	for base, c := range conts {
		var raw strings.Builder
		cs := ""
		for n := 0; n < len(c.parts)+8; n++ {
			p, ok := c.parts[n]
			if !ok {
				if n > 0 {
					break
				}
				continue
			}
			if n == 0 && c.encoded {
				segs := strings.SplitN(p, "'", 3)
				if len(segs) == 3 {
					cs = strings.ToLower(segs[0])
					p = segs[2]
				}
				raw.WriteString(pctDecode(p))
				continue
			}
			if strings.HasPrefix(p, "\x00enc") {
				raw.WriteString(pctDecode(strings.TrimPrefix(p, "\x00enc")))
			} else {
				raw.WriteString(p)
			}
		}
		val := raw.String()
		if cs != "" && cs != "utf-8" && cs != "us-ascii" {
			if r, err := charset.Reader(cs, strings.NewReader(val)); err == nil {
				if b, err := io.ReadAll(r); err == nil {
					val = string(b)
				}
			}
		}
		out[base] = strings.ToValidUTF8(val, "�")
	}
	return out
}

func pctDecode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if x, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(x))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ─────────────────────────────────────────────────────────────── tree ──

type builder struct{ next int }

func buildTree(raw []byte) *node {
	h, body := splitHeader(raw)
	b := &builder{}
	return b.build(h, body, 0)
}

func (b *builder) build(h hdr, body []byte, depth int) *node {
	n := &node{index: b.next, header: h}
	b.next++
	ct := h.get("Content-Type")
	n.mediaType, n.params = parseParams(ct)
	if n.mediaType == "" || !strings.Contains(n.mediaType, "/") {
		n.mediaType = "text/plain"
	}
	n.disp, n.dparams = parseParams(h.get("Content-Disposition"))

	if strings.HasPrefix(n.mediaType, "multipart/") && depth < maxDepth && b.next < maxParts {
		boundary := n.params["boundary"]
		if boundary != "" {
			n.multipart = true
			n.body = body
			mr := gmtextproto.NewMultipartReader(bytes.NewReader(body), boundary)
			for b.next < maxParts {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				data, rerr := io.ReadAll(p)
				child := b.build(fromGM(p.Header), data, depth+1)
				n.children = append(n.children, child)
				if rerr != nil {
					break
				}
			}
			if len(n.children) > 0 {
				return n
			}
		}
		// Broken or missing boundary: treat the body as plain text.
		n.multipart = false
		n.mediaType = "text/plain"
		n.params = map[string]string{"charset": n.params["charset"]}
		n.body = decodeTransfer(h.get("Content-Transfer-Encoding"), body)
		return n
	}
	n.body = decodeTransfer(h.get("Content-Transfer-Encoding"), body)
	if inner := opaqueSigned(n); inner != nil && depth < maxDepth && b.next < maxParts {
		// S/MIME signed-data (opaque): the message is inside the signature.
		ih, ibody := splitHeader(inner)
		n.multipart = true
		n.children = []*node{b.build(ih, ibody, depth+1)}
	}
	return n
}

// opaqueSigned returns the content of an opaque S/MIME signed part.
func opaqueSigned(n *node) []byte {
	if n.mediaType != "application/pkcs7-mime" && n.mediaType != "application/x-pkcs7-mime" {
		return nil
	}
	if t := strings.ToLower(n.params["smime-type"]); t != "signed-data" && t != "" {
		return nil
	}
	p7, err := pkcs7.Parse(n.body)
	if err != nil || len(p7.Content) == 0 {
		return nil
	}
	return p7.Content
}

// decodeTransfer undoes the Content-Transfer-Encoding, tolerating errors.
func decodeTransfer(enc string, body []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		return decodeBase64(body)
	case "quoted-printable":
		r := quotedprintable.NewReader(bytes.NewReader(body))
		out, err := io.ReadAll(r)
		if err != nil {
			// Keep what decoded cleanly and append the rest verbatim.
			return lenientQP(body)
		}
		return out
	default:
		return body
	}
}

// decodeBase64 is forgiving: it skips stray characters and reads chunks that
// were padded one by one. It stops where the data plainly ends: at a footer a
// list or a scanner appended after it.
func decodeBase64(body []byte) []byte {
	var out, clean []byte
	flush := func() {
		// Drop a trailing partial quantum that cannot be decoded.
		if len(clean)%4 == 1 {
			clean = clean[:len(clean)-1]
		}
		buf := make([]byte, base64.RawStdEncoding.DecodedLen(len(clean)))
		n, _ := base64.RawStdEncoding.Decode(buf, clean)
		out = append(out, buf[:n]...)
		clean = clean[:0]
	}
	padded, blank := false, false
	for len(body) > 0 {
		line := body
		if i := bytes.IndexByte(body, '\n'); i >= 0 {
			line, body = body[:i], body[i+1:]
		} else {
			body = nil
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			blank = true
			continue
		}
		if bytes.HasPrefix(line, []byte("____")) || bytes.HasPrefix(line, []byte("----")) {
			break
		}
		if (padded || blank) && !base64Line(line) {
			break
		}
		padded, blank = false, false
		for _, c := range line {
			switch {
			case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
				clean = append(clean, c)
			case c == '-':
				clean = append(clean, '+')
			case c == '_':
				clean = append(clean, '/')
			case c == '=':
				if len(clean) > 0 {
					flush()
				}
				padded = true
			}
		}
	}
	flush()
	return out
}

// base64Line reports a line made of nothing but base64.
func base64Line(line []byte) bool {
	for _, c := range line {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=') {
			return false
		}
	}
	return true
}

func lenientQP(body []byte) []byte {
	var out bytes.Buffer
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '=' {
			out.WriteByte(c)
			continue
		}
		if i+1 < len(body) && body[i+1] == '\n' {
			i++
			continue
		}
		if i+2 < len(body) && body[i+1] == '\r' && body[i+2] == '\n' {
			i += 2
			continue
		}
		if i+2 < len(body) {
			if x, err := strconv.ParseUint(string(body[i+1:i+3]), 16, 8); err == nil {
				out.WriteByte(byte(x))
				i += 2
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

// DecodeText converts a body in the declared charset to UTF-8 as Parse does.
func DecodeText(body []byte, cs, mediaType string) string { return decodeText(body, cs, mediaType) }

// decodeText converts a body in the given charset to UTF-8.
func decodeText(body []byte, cs, mediaType string) string {
	cs = strings.ToLower(strings.Trim(strings.TrimSpace(cs), `"'`))
	if latin1Labels[cs] {
		cs = "windows-1252"
	}
	switch cs {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		if utf8.Valid(body) {
			return string(body)
		}
		if mediaType == "text/html" && !mostlyUTF8(body) {
			if enc, name, _ := htmlcharset.DetermineEncoding(body, "text/html"); enc != nil && name != "utf-8" {
				if d, err := enc.NewDecoder().Bytes(body); err == nil {
					return strings.ToValidUTF8(string(d), "�")
				}
			}
		}
		return toUTF8(body)
	}
	r, err := charset.Reader(cs, bytes.NewReader(body))
	if err == nil {
		if d, err := io.ReadAll(r); err == nil {
			return strings.ToValidUTF8(string(d), "�")
		}
	}
	return toUTF8(body)
}

// ──────────────────────────────────────────────────────── assembling ──

type segment struct {
	text, html string
	hasText    bool
	hasHTML    bool
}

type assembler struct {
	segs     []segment
	atts     []*node
	ics      string
	cal      *node // the part ics came from
	reaction *Reaction
	signed   bool // a detached signature was left out of atts

	related   map[int]bool // parts beside the root of a multipart/related
	report    bool         // inside a multipart/report
	machine   []*node      // its machine-readable parts, left out of atts
	encrypted string       // "pgp" or "smime"
}

func assemble(root *node) *Parsed {
	a := &assembler{related: map[int]bool{}}
	a.walk(root, false)
	p := &Parsed{Headers: root.header.mimeHeader(), ICS: a.ics, Attachments: []Part{}, Reaction: a.reaction}

	var textB, htmlB strings.Builder
	anyHTML, anyText := false, false
	for _, s := range a.segs {
		if s.hasHTML {
			anyHTML = true
		}
		if s.hasText {
			anyText = true
		}
	}
	for _, s := range a.segs {
		if anyText {
			t := s.text
			if !s.hasText {
				t = HTMLToText(s.html)
			}
			if t = strings.Trim(t, "\r\n"); t != "" {
				if textB.Len() > 0 {
					textB.WriteString("\n\n")
				}
				textB.WriteString(t)
			}
		}
		if anyHTML {
			hs := s.html
			if !s.hasHTML {
				if strings.TrimSpace(s.text) == "" {
					continue
				}
				hs = `<div dir="auto" style="white-space:pre-wrap">` + html.EscapeString(s.text) + `</div>`
			}
			htmlB.WriteString(hs)
		}
	}
	p.Text = textB.String()
	p.HTML = htmlB.String()
	p.Signed = a.signed
	p.Encrypted = a.encrypted
	if p.Encrypted == "" {
		p.Encrypted = encryptedKind(root, p)
	}
	if p.Text == "" && p.HTML == "" {
		// A bounce without a text part: its report is the message.
		for _, n := range a.machine {
			if t := strings.TrimSpace(decodeText(n.body, n.params["charset"], "text/plain")); t != "" {
				p.Text = strings.ReplaceAll(t, "\r\n", "\n")
				break
			}
		}
	}

	var tnefBodies []*tnef.Data
	refs := cidRefs(p.HTML)
	count := 0
	for _, n := range a.atts {
		count++
		if isTNEF(n) {
			if d, err := tnef.Decode(n.body); err == nil && (len(d.Attachments) > 0 || d.HTML != "" || d.Text != "" || d.RTFText != "") {
				tnefBodies = append(tnefBodies, d)
				for k, f := range d.Attachments {
					if k >= maxTNEFFiles {
						break
					}
					p.Attachments = append(p.Attachments, tnefFile(n.index, k, f, count))
					count++
				}
				continue
			}
		}
		part := Part{
			Index:       n.index,
			ContentType: n.mediaType,
			Size:        int64(len(n.body)),
			ContentID:   contentID(n.header.get("Content-ID")),
		}
		part.Filename = filename(n, count)
		part.Disguised = Disguised(rawFilename(n))
		// Inline parts are shown inside the HTML body and left out of the
		// attachment list. Only what the body really refers to counts: a
		// picture nothing shows is a file, however the sender packed it.
		// An unnamed inline picture beside an HTML body (not one packed
		// with it as multipart/related) is taken to be part of the text.
		switch {
		case part.ContentID != "" && refs[strings.ToLower(part.ContentID)]:
			part.Inline = true
		case p.HTML != "" && !a.related[n.index] && n.disp == "inline" && strings.HasPrefix(n.mediaType, "image/") && rawFilename(n) == "":
			part.Inline = true
		}
		p.Attachments = append(p.Attachments, part)
	}
	if n := a.cal; n != nil && p.ICS != "" && !slices.ContainsFunc(p.Attachments, func(x Part) bool {
		return x.ContentType == "text/calendar" || x.ContentType == "application/ics" || strings.HasSuffix(strings.ToLower(x.Filename), ".ics")
	}) {
		p.Attachments = append(p.Attachments, Part{Index: n.index, Filename: InviteName, ContentType: "text/calendar", Size: int64(len(n.body)), Calendar: true})
	}
	if p.Text == "" && p.HTML == "" {
		// Outlook sent the only body inside winmail.dat.
		for _, d := range tnefBodies {
			switch {
			case d.HTML != "":
				p.HTML = d.HTML
				p.Text = HTMLToText(d.HTML)
			case d.Text != "":
				p.Text = d.Text
			case d.RTFText != "":
				p.Text = d.RTFText
			default:
				continue
			}
			break
		}
	}
	return p
}

// tnefFile is the Part of file k in the winmail.dat part with index parent.
func tnefFile(parent, k int, f tnef.Attachment, ordinal int) Part {
	ct := f.MimeType
	name := CleanFilename(f.Name)
	if ct == "" || !strings.Contains(ct, "/") {
		ct = ""
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			ct, _, _ = strings.Cut(mime.TypeByExtension(strings.ToLower(name[i:])), ";")
		}
		if ct == "" {
			ct = "application/octet-stream"
		}
	}
	if name == "" {
		name = fallbackName(ordinal, ct)
	}
	return Part{Index: TNEFBase + parent*tnefPerPart + k, Filename: name, ContentType: strings.ToLower(ct), Size: int64(len(f.Data)), Disguised: Disguised(f.Name)}
}

func contentID(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "<")
	v = strings.TrimSuffix(v, ">")
	return strings.TrimSpace(v)
}

func rawFilename(n *node) string {
	if f := n.dparams["filename"]; f != "" {
		return f
	}
	return n.params["name"]
}

func filename(n *node, ordinal int) string {
	name := rawFilename(n)
	if n.mediaType == "message/rfc822" && name == "" {
		h, _ := splitHeader(n.body)
		subj := strings.TrimSpace(DecodeHeader(h.get("Subject")))
		if subj == "" {
			subj = "message"
		}
		name = subj + ".eml"
	}
	name = CleanFilename(name)
	if name == "" {
		name = fallbackName(ordinal, n.mediaType)
	}
	return name
}

var extensions = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/jpg": ".jpg", "image/gif": ".gif",
	"image/webp": ".webp", "image/svg+xml": ".svg", "image/bmp": ".bmp", "image/tiff": ".tif",
	"image/heic": ".heic", "application/pdf": ".pdf", "text/plain": ".txt", "text/html": ".html",
	"text/calendar": ".ics", "application/ics": ".ics", "message/rfc822": ".eml", "text/csv": ".csv",
	"application/zip": ".zip", "application/json": ".json", "application/xml": ".xml", "text/xml": ".xml",
	"audio/mpeg": ".mp3", "video/mp4": ".mp4", "application/msword": ".doc",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   ".docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         ".xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": ".pptx",
	"application/vnd.ms-excel": ".xls", "application/pgp-signature": ".asc", "application/pkcs7-signature": ".p7s",
	"text/vcard": ".vcf", "text/x-vcard": ".vcf",
}

func extFor(mt string) string { return extensions[mt] }

// isBodyText reports whether a leaf is displayable body text.
func isBodyText(n *node) bool {
	if n.mediaType != "text/plain" && n.mediaType != "text/html" && n.mediaType != "text/enriched" {
		return false
	}
	if n.disp == "attachment" {
		return false
	}
	return rawFilename(n) == ""
}

func isCalendar(n *node) bool {
	return n.mediaType == "text/calendar" || n.mediaType == "application/ics" || n.mediaType == "text/x-vcalendar"
}

func (a *assembler) leafText(n *node) segment {
	s := decodeText(n.body, n.params["charset"], n.mediaType)
	if n.mediaType == "text/html" {
		return segment{html: s, hasHTML: true}
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if n.mediaType == "text/plain" && strings.EqualFold(n.params["format"], "flowed") {
		s = unflow(s, strings.EqualFold(n.params["delsp"], "yes"))
	}
	return segment{text: s, hasText: true}
}

func (a *assembler) noteCalendar(n *node) {
	if a.ics == "" {
		a.ics, a.cal = decodeText(n.body, n.params["charset"], n.mediaType), n
	}
}

// walk appends the segments and attachments of n in document order.
func (a *assembler) walk(n *node, inRelated bool) {
	if !n.multipart {
		switch {
		case isBodyText(n):
			a.segs = append(a.segs, a.leafText(n))
		case n.mediaType == ReactionContentType && n.disp != "attachment":
			// A reaction part is neither body text nor a file.
			if a.reaction == nil {
				a.reaction = parseReaction(decodeText(n.body, n.params["charset"], "text/plain"))
			}
		case isCalendar(n):
			a.noteCalendar(n)
			if n.disp == "attachment" || rawFilename(n) != "" {
				a.atts = append(a.atts, n)
			}
		case a.report && isReportPart(n):
			// Machine-readable parts of a bounce or receipt: the text above
			// them says the same to people.
			a.machine = append(a.machine, n)
		case n.mediaType == "application/pgp-encrypted":
			// PGP/MIME's version line, not a file.
		default:
			a.atts = append(a.atts, n)
			if inRelated {
				a.related[n.index] = true
			}
		}
		return
	}
	switch n.mediaType {
	case "multipart/report":
		a.report = true
	case "multipart/encrypted":
		a.encrypted = "pgp"
	}
	if t := n.mediaType; t == "application/pkcs7-mime" || t == "application/x-pkcs7-mime" {
		a.signed = true // opaque signed: the message is inside
	}
	switch n.mediaType {
	case "multipart/alternative":
		a.walkAlternative(n)
	case "multipart/related":
		rootIdx := 0
		if start := contentID(n.params["start"]); start != "" {
			for i, c := range n.children {
				if strings.EqualFold(contentID(c.header.get("Content-ID")), start) {
					rootIdx = i
					break
				}
			}
		}
		a.walk(n.children[rootIdx], false)
		for i, c := range n.children {
			if i != rootIdx {
				a.walk(c, true)
			}
		}
	default: // mixed, digest, report, signed, unknown
		for _, c := range n.children {
			if n.mediaType == "multipart/signed" && IsSignature(c.mediaType) {
				a.signed = true
				continue
			}
			a.walk(c, inRelated)
		}
	}
}

// walkAlternative picks the richest HTML alternative and the best plain-text
// alternative. Attachments inside the chosen alternatives are kept.
func (a *assembler) walkAlternative(n *node) {
	type alt struct {
		segs []segment
		atts []*node
		ics  string
	}
	var alts []alt
	for _, c := range n.children {
		sub := &assembler{report: a.report, related: a.related}
		sub.walk(c, false)
		alts = append(alts, alt{sub.segs, sub.atts, sub.ics})
		if a.cal == nil {
			a.cal = sub.cal
		}
		a.machine = append(a.machine, sub.machine...)
		if a.encrypted == "" {
			a.encrypted = sub.encrypted
		}
		a.signed = a.signed || sub.signed
		if a.reaction == nil && sub.reaction != nil {
			a.reaction = sub.reaction
		}
		if a.ics == "" && sub.ics != "" {
			a.ics = sub.ics
		}
	}
	htmlAlt, textAlt := -1, -1
	for i, al := range alts {
		hasH, hasT := false, false
		for _, s := range al.segs {
			hasH = hasH || s.hasHTML
			hasT = hasT || s.hasText
		}
		if hasH {
			htmlAlt = i
		}
		if hasT && !hasH {
			textAlt = i
		}
	}
	if textAlt < 0 {
		// No pure text alternative: use any alternative with text.
		for i, al := range alts {
			for _, s := range al.segs {
				if s.hasText {
					textAlt = i
				}
			}
		}
	}
	var seg segment
	if htmlAlt >= 0 {
		for _, s := range alts[htmlAlt].segs {
			if s.hasHTML {
				seg.html += s.html
				seg.hasHTML = true
			} else if s.hasText && strings.TrimSpace(s.text) != "" {
				seg.html += `<div dir="auto" style="white-space:pre-wrap">` + html.EscapeString(s.text) + `</div>`
			}
		}
	}
	if textAlt >= 0 {
		var parts []string
		for _, s := range alts[textAlt].segs {
			if s.hasText {
				parts = append(parts, s.text)
			}
		}
		seg.text = strings.Join(parts, "\n\n")
		seg.hasText = true
	}
	if seg.hasHTML || seg.hasText {
		a.segs = append(a.segs, seg)
	}
	chosen := map[int]bool{}
	if htmlAlt >= 0 {
		chosen[htmlAlt] = true
	}
	if textAlt >= 0 {
		chosen[textAlt] = true
	}
	if len(chosen) == 0 && len(alts) > 0 {
		chosen[len(alts)-1] = true
	}
	for i, al := range alts {
		if !chosen[i] {
			continue
		}
		a.atts = append(a.atts, al.atts...)
	}
}
