package phish

import (
	"mime"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
)

// Origin is where a message came from, as its headers tell it: what a mail
// app shows under "details" (mailed-by, signed-by, security).
type Origin struct {
	// MailedBy is the domain that sent it (the envelope sender, from
	// Return-Path or the SPF result), SignedBy the domain whose DKIM
	// signature verified.
	MailedBy string `json:"mailedBy,omitempty"`
	SignedBy string `json:"signedBy,omitempty"`
	// SPF, DKIM and DMARC: pass, fail, softfail, neutral, none, … or "" when
	// the receiving server said nothing.
	SPF   string `json:"spf,omitempty"`
	DKIM  string `json:"dkim,omitempty"`
	DMARC string `json:"dmarc,omitempty"`
	// Encrypted: every hop that says how it was received used TLS. Nil when
	// no hop says.
	Encrypted  *bool  `json:"encrypted,omitempty"`
	ReturnPath string `json:"returnPath,omitempty"`
	ListID     string `json:"listId,omitempty"`
	// Mailer is the program that wrote it (X-Mailer, User-Agent).
	Mailer string `json:"mailer,omitempty"`
}

var (
	receivedWith = regexp.MustCompile(`(?i)\bwith\s+([a-z0-9]+)`)
	receivedTLS  = regexp.MustCompile(`(?i)\b(tls|ssl)v?[0-9.]*\b|\bversion=tls`)
	angle        = regexp.MustCompile(`<([^>]*)>`)
)

// MessageOrigin reads the headers of one message.
func MessageOrigin(h textproto.MIMEHeader) Origin {
	var o Origin
	if h == nil {
		return o
	}
	// The topmost Authentication-Results is the receiving provider's own; a
	// sender can't forge it. Later ones may come from anywhere.
	if vals := h.Values("Authentication-Results"); len(vals) > 0 {
		for _, part := range strings.Split(vals[0], ";") {
			part = strings.TrimSpace(part)
			low := strings.ToLower(part)
			for _, method := range []string{"spf", "dkim", "dmarc"} {
				v, ok := strings.CutPrefix(low, method+"=")
				if !ok {
					continue
				}
				result := strings.Fields(v)[0]
				switch method {
				case "spf":
					o.SPF = better(o.SPF, result)
					if d := hostOf(authProp(low, "smtp.mailfrom")); d != "" && o.MailedBy == "" {
						o.MailedBy = d
					}
				case "dkim":
					o.DKIM = better(o.DKIM, result)
					if result == "pass" && o.SignedBy == "" {
						d := authProp(low, "header.d")
						if d == "" {
							d = hostOf(authProp(low, "header.i"))
						}
						o.SignedBy = d
					}
				case "dmarc":
					o.DMARC = better(o.DMARC, result)
				}
			}
		}
	}
	if o.SPF == "" {
		if f := strings.Fields(strings.ToLower(h.Get("Received-Spf"))); len(f) > 0 {
			o.SPF = f[0]
		}
	}
	if rp := strings.TrimSpace(h.Get("Return-Path")); rp != "" {
		if m := angle.FindStringSubmatch(rp); m != nil {
			rp = m[1]
		}
		o.ReturnPath = rp
		if o.MailedBy == "" {
			o.MailedBy = hostOf(rp)
		}
	}
	if l := strings.TrimSpace(h.Get("List-Id")); l != "" {
		if m := angle.FindStringSubmatch(l); m != nil {
			l = m[1]
		}
		o.ListID = l
	}
	o.Mailer = strings.TrimSpace(h.Get("X-Mailer"))
	if o.Mailer == "" {
		o.Mailer = strings.TrimSpace(h.Get("User-Agent"))
	}
	o.Encrypted = encrypted(h.Values("Received"))
	return o
}

// encrypted: whether the mail reached the receiving provider over TLS. That
// is the topmost Received line that came from another server ("from …"): the
// lines above it are the provider's own internal hops, the ones below it are
// the sender's side, which nobody here can check. Nil when no such line says
// how it was received.
func encrypted(received []string) *bool {
	for _, r := range received {
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(r)), "from ") {
			continue
		}
		tls := receivedTLS.MatchString(r)
		if m := receivedWith.FindStringSubmatch(r); m != nil {
			w := strings.ToUpper(m[1])
			// ESMTPS, ESMTPSA (RFC 3848), UTF8SMTPS: over TLS.
			tls = tls || strings.HasPrefix(w, "ESMTPS") || strings.HasPrefix(w, "UTF8SMTPS")
		} else if !tls {
			return nil
		}
		return &tls
	}
	return nil
}

// better keeps the more telling of two results for one method: a pass from
// any signature counts (a message may carry several DKIM signatures).
func better(have, next string) string {
	if have == "pass" || next == "" {
		return have
	}
	return next
}

// hostOf: the domain of an address, or the domain itself.
func hostOf(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "<>")
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	return strings.ToLower(strings.TrimSuffix(s, "."))
}

// Headers returns a message's header lines in order, decoded where they were
// encoded words, for "show original".
func Headers(raw []byte) ([][2]string, textproto.MIMEHeader, error) {
	end := headerEnd(raw)
	m, err := mail.ReadMessage(strings.NewReader(string(raw[:end]) + "\r\n"))
	if err != nil {
		return nil, nil, err
	}
	h := textproto.MIMEHeader(m.Header)
	var out [][2]string
	dec := new(mime.WordDecoder)
	for _, line := range unfold(raw[:end]) {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out = append(out, [2]string{strings.TrimSpace(name), decodeWords(dec, strings.TrimSpace(value))})
	}
	return out, h, nil
}

func headerEnd(raw []byte) int {
	s := string(raw)
	for _, sep := range []string{"\r\n\r\n", "\n\n"} {
		if i := strings.Index(s, sep); i >= 0 {
			return i
		}
	}
	return len(raw)
}

func unfold(head []byte) []string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n") {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += " " + strings.TrimSpace(l)
			continue
		}
		lines = append(lines, l)
	}
	return lines
}

func decodeWords(d *mime.WordDecoder, v string) string {
	if s, err := d.DecodeHeader(v); err == nil {
		return s
	}
	return v
}
