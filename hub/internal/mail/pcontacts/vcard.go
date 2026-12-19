package pcontacts

import (
	"strings"
)

// vProp is one parsed content line.
type vProp struct {
	name   string              // upper case, group removed
	params map[string][]string // upper-case keys, lower-case values split on ","
	value  string              // raw (still escaped)
}

// unfoldVCard splits text into logical lines (RFC 6350 3.2 folding).
func unfoldVCard(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += l[1:]
			continue
		}
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// parseLine splits "group.NAME;P=a,b;Q="x:y":value".
func parseLine(line string) (vProp, bool) {
	inQuote := false
	colon := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuote = !inQuote
		case ':':
			if !inQuote {
				colon = i
			}
		}
		if colon >= 0 {
			break
		}
	}
	if colon < 0 {
		return vProp{}, false
	}
	head, value := line[:colon], line[colon+1:]
	parts := splitOutsideQuotes(head, ';')
	name := strings.ToUpper(strings.TrimSpace(parts[0]))
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	p := vProp{name: name, params: map[string][]string{}, value: value}
	for _, raw := range parts[1:] {
		k, v, has := strings.Cut(raw, "=")
		k = strings.ToUpper(strings.TrimSpace(k))
		if !has { // vCard 2.1 bare type: "TEL;WORK;VOICE:"
			v, k = k, "TYPE"
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1] // TYPE="voice,work"
		}
		for _, x := range strings.Split(v, ",") {
			x = strings.ToLower(strings.TrimSpace(x))
			if x != "" {
				p.params[k] = append(p.params[k], x)
			}
		}
	}
	return p, true
}

func splitOutsideQuotes(s string, sep byte) []string {
	var out []string
	inQuote := false
	start := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			inQuote = !inQuote
		case s[i] == sep && !inQuote:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// splitEscaped splits on sep not preceded by a backslash escape.
func splitEscaped(s string, sep byte) []string {
	var out []string
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			b.WriteByte(c)
			b.WriteByte(s[i+1])
			i++
			continue
		}
		if c == sep {
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	return append(out, b.String())
}

// unescape handles \n \N \, \; \\ (and keeps unknown escapes' character).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return strings.TrimSpace(s)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n', 'N':
				b.WriteByte('\n')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return strings.TrimSpace(b.String())
}

var ignoredTypes = map[string]bool{"pref": true, "internet": true, "voice": true, "text": true, "msg": true, "x400": true, "dom": true, "intl": true, "postal": true, "parcel": true}

// vLabel picks the first meaningful TYPE.
func vLabel(p vProp) string {
	for _, t := range p.params["TYPE"] {
		if ignoredTypes[t] || strings.HasPrefix(t, "x-") {
			continue
		}
		switch t {
		case "cell":
			return "mobile"
		case "iphone":
			return "mobile"
		}
		return t
	}
	return ""
}

// parseVCard parses the first vCard in text into a Card (RemoteID unset).
func parseVCard(text string) (Card, bool) {
	var c Card
	var emails []string
	var nName string
	inCard, seen := false, false
	for _, line := range unfoldVCard(text) {
		p, okLine := parseLine(line)
		if !okLine {
			continue
		}
		switch p.name {
		case "BEGIN":
			if strings.EqualFold(strings.TrimSpace(p.value), "VCARD") {
				if seen {
					return c, false
				}
				inCard, seen = true, true
			}
			continue
		case "END":
			if strings.EqualFold(strings.TrimSpace(p.value), "VCARD") && inCard {
				c.Emails = cleanEmails(emails)
				if c.Name == "" {
					c.Name = nName
				}
				return c, true
			}
			continue
		}
		if !inCard {
			continue
		}
		switch p.name {
		case "FN":
			if c.Name == "" {
				c.Name = unescape(p.value)
			}
		case "N":
			f := splitEscaped(p.value, ';')
			get := func(i int) string {
				if i < len(f) {
					return unescape(strings.ReplaceAll(f[i], ",", " "))
				}
				return ""
			}
			// prefix given additional family suffix
			nName = joinNonEmpty(" ", get(3), get(1), get(2), get(0), get(4))
		case "EMAIL":
			emails = append(emails, unescape(p.value))
		case "TEL":
			v := unescape(p.value)
			if strings.HasPrefix(strings.ToLower(v), "tel:") {
				v = v[4:]
				if i := strings.IndexByte(v, ';'); i >= 0 { // ";ext=" parameters of the URI
					v = v[:i]
				}
			}
			c.Phones = addLabeled(c.Phones, vLabel(p), v)
		case "ORG":
			if c.Company == "" {
				c.Company = unescape(splitEscaped(p.value, ';')[0])
			}
		case "TITLE":
			if c.JobTitle == "" {
				c.JobTitle = unescape(p.value)
			}
		case "ADR":
			f := splitEscaped(p.value, ';')
			for len(f) < 7 {
				f = append(f, "")
			}
			for i := range f {
				f[i] = oneLine(unescape(f[i]))
			}
			line := joinNonEmpty(", ", f[0], f[1], f[2], joinNonEmpty(" ", f[5], f[3]), f[4], f[6])
			c.Addresses = addLabeled(c.Addresses, vLabel(p), line)
		case "BDAY":
			if c.Birthday == "" {
				c.Birthday = vBirthday(p)
			}
		}
	}
	if seen && inCard { // missing END: still usable
		c.Emails = cleanEmails(emails)
		if c.Name == "" {
			c.Name = nName
		}
		return c, true
	}
	return c, false
}

func vBirthday(p vProp) string {
	v := strings.TrimSpace(unescape(p.value))
	d := normDate(v)
	if d == "" || strings.HasPrefix(d, "--") {
		return d
	}
	if omit := p.params["X-APPLE-OMIT-YEAR"]; len(omit) > 0 && strings.HasPrefix(d, omit[0]+"-") {
		return "--" + d[5:]
	}
	return d
}
