package devmail

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
)

// part is a MIME entity under construction.
type part struct {
	header [][2]string // ordered
	body   []byte      // leaf body (already transfer-encoded)
	parts  []*part     // multipart children
	ctype  string      // for multipart: "multipart/mixed" etc.
}

func (p *part) set(k, v string) *part {
	for i := range p.header {
		if strings.EqualFold(p.header[i][0], k) {
			p.header[i][1] = v
			return p
		}
	}
	p.header = append(p.header, [2]string{k, v})
	return p
}

func qp(s string) []byte {
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")))
	_ = w.Close()
	return b.Bytes()
}

func b64(data []byte) []byte {
	enc := base64.StdEncoding.EncodeToString(data)
	var b bytes.Buffer
	for len(enc) > 76 {
		b.WriteString(enc[:76])
		b.WriteString("\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	b.WriteString("\r\n")
	return b.Bytes()
}

func textPart(s string) *part {
	p := &part{body: qp(s)}
	p.set("Content-Type", "text/plain; charset=utf-8")
	p.set("Content-Transfer-Encoding", "quoted-printable")
	return p
}

func htmlPart(s string) *part {
	p := &part{body: qp(s)}
	p.set("Content-Type", "text/html; charset=utf-8")
	p.set("Content-Transfer-Encoding", "quoted-printable")
	return p
}

// rawTextPart uses an already-encoded body in another charset.
func rawTextPart(ctype, cte string, body []byte) *part {
	p := &part{body: body}
	p.set("Content-Type", ctype)
	if cte != "" {
		p.set("Content-Transfer-Encoding", cte)
	}
	return p
}

func attachmentPart(filename, ctype string, data []byte) *part {
	p := &part{body: b64(data)}
	p.set("Content-Type", fmt.Sprintf("%s; name=%q", ctype, filename))
	p.set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	p.set("Content-Transfer-Encoding", "base64")
	return p
}

func inlinePart(filename, ctype, cid string, data []byte) *part {
	p := &part{body: b64(data)}
	p.set("Content-Type", fmt.Sprintf("%s; name=%q", ctype, filename))
	p.set("Content-Disposition", fmt.Sprintf("inline; filename=%q", filename))
	p.set("Content-ID", "<"+cid+">")
	p.set("Content-Transfer-Encoding", "base64")
	return p
}

func multipart(ctype string, parts ...*part) *part {
	return &part{ctype: ctype, parts: parts}
}

func (p *part) write(b *bytes.Buffer, rnd *rand.Rand) {
	if p.ctype != "" {
		boundary := fmt.Sprintf("=_dm_%016x", rnd.Uint64())
		ct := fmt.Sprintf("%s; boundary=%q", p.ctype, boundary)
		if p.ctype == "multipart/related" {
			ct += `; type="multipart/alternative"`
		}
		p.set("Content-Type", ct)
		for _, h := range p.header {
			fmt.Fprintf(b, "%s: %s\r\n", h[0], h[1])
		}
		b.WriteString("\r\n")
		if len(p.header) > 0 && strings.EqualFold(p.header[0][0], "MIME-Version") {
			b.WriteString("This is a multi-part message in MIME format.\r\n")
		}
		for _, c := range p.parts {
			fmt.Fprintf(b, "\r\n--%s\r\n", boundary)
			c.write(b, rnd)
		}
		fmt.Fprintf(b, "\r\n--%s--\r\n", boundary)
		return
	}
	for _, h := range p.header {
		fmt.Fprintf(b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	b.Write(p.body)
}

// msgSpec is a top-level message.
type msgSpec struct {
	From       mail.Address
	To, Cc     []mail.Address
	ReplyTo    *mail.Address
	Subject    string
	Date       time.Time
	MessageID  string // without <>
	InReplyTo  string
	References []string
	Extra      [][2]string // additional headers (List-Unsubscribe, ...)
	Body       *part
	// RawSubject is used verbatim instead of encoding Subject (charset tests).
	RawSubject string
}

func addrList(l []mail.Address) string {
	s := make([]string, len(l))
	for i := range l {
		s[i] = l[i].String()
	}
	return strings.Join(s, ", ")
}

func encodeSubject(s string) string {
	for _, r := range s {
		if r > 127 {
			return mime.QEncoding.Encode("utf-8", s)
		}
	}
	return s
}

func (m *msgSpec) bytes(rnd *rand.Rand) []byte {
	top := m.Body
	if top == nil {
		top = textPart("")
	}
	hdr := [][2]string{{"MIME-Version", "1.0"}}
	hdr = append(hdr, [2]string{"Date", m.Date.Format(time.RFC1123Z)})
	hdr = append(hdr, [2]string{"From", m.From.String()})
	if len(m.To) > 0 {
		hdr = append(hdr, [2]string{"To", addrList(m.To)})
	}
	if len(m.Cc) > 0 {
		hdr = append(hdr, [2]string{"Cc", addrList(m.Cc)})
	}
	if m.ReplyTo != nil {
		hdr = append(hdr, [2]string{"Reply-To", m.ReplyTo.String()})
	}
	subj := m.RawSubject
	if subj == "" {
		subj = encodeSubject(m.Subject)
	}
	hdr = append(hdr, [2]string{"Subject", subj})
	hdr = append(hdr, [2]string{"Message-ID", "<" + m.MessageID + ">"})
	if m.InReplyTo != "" {
		hdr = append(hdr, [2]string{"In-Reply-To", "<" + m.InReplyTo + ">"})
	}
	if len(m.References) > 0 {
		refs := make([]string, len(m.References))
		for i, r := range m.References {
			refs[i] = "<" + r + ">"
		}
		hdr = append(hdr, [2]string{"References", strings.Join(refs, " ")})
	}
	hdr = append(hdr, m.Extra...)
	top.header = append(hdr, top.header...)
	var b bytes.Buffer
	top.write(&b, rnd)
	return b.Bytes()
}
