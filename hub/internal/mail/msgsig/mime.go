package msgsig

import (
	"bytes"
	"encoding/base64"
	"mime"
	"net/textproto"
	"strings"
)

// A signature covers the exact bytes of the signed part, so this package
// cuts entities out of the raw message itself instead of using a parser that
// decodes them.

// entity is one MIME entity of the raw message.
type entity struct {
	raw       []byte // header and body as transmitted
	header    textproto.MIMEHeader
	body      []byte
	mediaType string
	params    map[string]string
}

func parseEntity(raw []byte) *entity {
	e := &entity{raw: raw, header: textproto.MIMEHeader{}}
	rest := raw
	var last string
	var value []string // the lines of last's current value
	flush := func() {
		if last != "" {
			e.header[last] = append(e.header[last], strings.Join(value, " "))
		}
		last, value = "", value[:0]
	}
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
			break
		}
		if (line[0] == ' ' || line[0] == '\t') && last != "" {
			value = append(value, strings.TrimSpace(string(line)))
			continue
		}
		k, v, ok := strings.Cut(string(line), ":")
		if !ok {
			continue
		}
		flush()
		last = textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(k))
		value = append(value, strings.TrimSpace(v))
	}
	flush()
	e.body = rest
	ct := e.header.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
		params = map[string]string{}
	}
	e.mediaType, e.params = strings.ToLower(mt), params
	return e
}

// parts splits a multipart body into its parts' raw bytes (header and
// body, without the line break that belongs to the next delimiter).
func parts(body []byte, boundary string) [][]byte {
	if boundary == "" {
		return nil
	}
	delim := []byte("--" + boundary)
	var out [][]byte
	start := -1
	pos := 0
	for pos <= len(body) {
		lineEnd := bytes.IndexByte(body[pos:], '\n')
		var line []byte
		next := len(body) + 1
		if lineEnd < 0 {
			line = body[pos:]
		} else {
			line = body[pos : pos+lineEnd]
			next = pos + lineEnd + 1
		}
		trimmed := bytes.TrimRight(line, " \t\r")
		if bytes.HasPrefix(trimmed, delim) {
			tail := trimmed[len(delim):]
			if len(tail) == 0 || bytes.Equal(tail, []byte("--")) {
				if start >= 0 {
					end := pos
					// The line break before the delimiter belongs to it.
					if end > start && body[end-1] == '\n' {
						end--
						if end > start && body[end-1] == '\r' {
							end--
						}
					}
					out = append(out, body[start:end])
				}
				if len(tail) == 2 {
					return out
				}
				start = next
				if start > len(body) {
					start = len(body)
				}
			}
		}
		if lineEnd < 0 {
			break
		}
		pos = next
	}
	return out
}

// decodedBody undoes the entity's Content-Transfer-Encoding (base64 only;
// signatures and certificates come base64-encoded or plain).
func (e *entity) decodedBody() []byte {
	if strings.EqualFold(strings.TrimSpace(e.header.Get("Content-Transfer-Encoding")), "base64") {
		clean := bytes.Map(func(r rune) rune {
			switch {
			case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/':
				return r
			}
			return -1
		}, e.body)
		if len(clean)%4 == 1 {
			clean = clean[:len(clean)-1]
		}
		out := make([]byte, base64.RawStdEncoding.DecodedLen(len(clean)))
		n, _ := base64.RawStdEncoding.Decode(out, clean)
		return out[:n]
	}
	return e.body
}

// canonical converts line endings to CRLF, as the signer hashed them.
func canonical(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b) + len(b)/40)
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c == '\n' && (i == 0 || b[i-1] != '\r') {
			out.WriteByte('\r')
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}
