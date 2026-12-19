package query

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// fieldAliases maps every accepted operator name (lowercase) to its canonical
// field name.
var fieldAliases = map[string]string{
	"from":       "from",
	"to":         "to",
	"cc":         "cc",
	"bcc":        "bcc",
	"subject":    "subject",
	"filename":   "filename",
	"body":       "body",
	"has":        "has",
	"is":         "is",
	"in":         "in",
	"mailbox":    "mailbox",
	"space":      "space",
	"tag":        "tag",
	"label":      "tag",
	"category":   "category",
	"before":     "before",
	"after":      "after",
	"older":      "before",
	"newer":      "after",
	"older_than": "older_than",
	"newer_than": "newer_than",
	"larger":     "larger",
	"smaller":    "smaller",
	"list":       "list",
}

type tokKind int

const (
	tkNone tokKind = iota - 1
	tkTerm         // free text word/phrase or field:value
	tkLParen
	tkRParen
	tkLBrace
	tkRBrace
	tkOr
	tkAnd
	tkNeg
	tkFieldGroup // field:( … )
)

type token struct {
	kind   tokKind
	field  string // canonical field ("" = free text)
	value  string
	quoted bool
	text   string // raw text for keyword tokens
	start  int    // byte offset where the token starts (field name included)
	end    int    // byte offset just past the token
}

const wordStop = `()"{}|`

// lex splits the input into tokens. It never fails.
func lex(s string) []token {
	var toks []token
	i := 0
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch {
		case unicode.IsSpace(r):
			i += w
		case r == '(':
			toks = append(toks, token{kind: tkLParen, start: i, end: i + 1, text: "("})
			i++
		case r == ')':
			toks = append(toks, token{kind: tkRParen, start: i, end: i + 1, text: ")"})
			i++
		case r == '{':
			toks = append(toks, token{kind: tkLBrace, start: i, end: i + 1, text: "{"})
			i++
		case r == '}':
			toks = append(toks, token{kind: tkRBrace, start: i, end: i + 1, text: "}"})
			i++
		case r == '|':
			toks = append(toks, token{kind: tkOr, start: i, end: i + 1, text: "|"})
			i++
		case r == '-':
			// Negation when it prefixes something; a lone "-" is ignored.
			if i+1 < len(s) {
				nr, _ := utf8.DecodeRuneInString(s[i+1:])
				if !unicode.IsSpace(nr) && nr != ')' && nr != '}' && nr != '|' {
					toks = append(toks, token{kind: tkNeg, start: i, end: i + 1, text: "-"})
					i++
					continue
				}
			}
			i++
		case r == '"':
			val, end := readQuoted(s, i)
			toks = append(toks, token{kind: tkTerm, value: val, quoted: true, start: i, end: end})
			i = end
		default:
			j := i
			for j < len(s) {
				r2, w2 := utf8.DecodeRuneInString(s[j:])
				if unicode.IsSpace(r2) || strings.ContainsRune(wordStop, r2) {
					break
				}
				j += w2
			}
			word := s[i:j]
			switch word {
			case "OR":
				toks = append(toks, token{kind: tkOr, start: i, end: j, text: word})
				i = j
				continue
			case "AND":
				toks = append(toks, token{kind: tkAnd, start: i, end: j, text: word})
				i = j
				continue
			case "NOT":
				toks = append(toks, token{kind: tkNeg, start: i, end: j, text: word})
				i = j
				continue
			}
			if k := strings.IndexByte(word, ':'); k > 0 {
				if f, ok := fieldAliases[strings.ToLower(word[:k])]; ok {
					tok := token{kind: tkTerm, field: f, value: word[k+1:], start: i, end: j}
					if tok.value == "" && j < len(s) {
						switch s[j] {
						case '"':
							tok.value, tok.end = readQuoted(s, j)
							tok.quoted = true
							j = tok.end
						case '(':
							toks = append(toks, token{kind: tkFieldGroup, field: f, start: i, end: j + 1})
							i = j + 1
							continue
						}
					}
					toks = append(toks, tok)
					i = j
					continue
				}
			}
			toks = append(toks, token{kind: tkTerm, value: word, start: i, end: j})
			i = j
		}
	}
	return toks
}

// readQuoted reads a double-quoted string starting at s[i] == '"'. `\"` and
// `\\` are escapes. An unterminated quote runs to the end of the input.
func readQuoted(s string, i int) (val string, end int) {
	var b strings.Builder
	j := i + 1
	for j < len(s) {
		c := s[j]
		if c == '\\' && j+1 < len(s) && (s[j+1] == '"' || s[j+1] == '\\') {
			b.WriteByte(s[j+1])
			j += 2
			continue
		}
		if c == '"' {
			return b.String(), j + 1
		}
		b.WriteByte(c)
		j++
	}
	return b.String(), len(s)
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) kind() tokKind {
	if p.pos >= len(p.toks) {
		return tkNone
	}
	return p.toks[p.pos].kind
}

// Parse parses a query. It returns a nil Node for an empty or blank query.
// Values of keyword operators are normalized (aliases resolved, keyword
// values lowercased) and validated.
func Parse(input string) (Node, error) {
	p := &parser{toks: lex(input)}
	n := p.parseSeq(tkNone)
	if n == nil {
		return nil, nil
	}
	return normalizeTree(n)
}

func (p *parser) parseSeq(closer tokKind) Node {
	var items []Node
	for p.pos < len(p.toks) {
		k := p.kind()
		if closer != tkNone && k == closer {
			break
		}
		switch k {
		case tkRParen, tkRBrace, tkAnd, tkOr:
			p.pos++ // stray closer or dangling operator
			continue
		}
		if n := p.parseOr(closer); n != nil {
			items = append(items, n)
		}
	}
	return mkAnd(items)
}

func (p *parser) parseOr(closer tokKind) Node {
	var items []Node
	if n := p.parseUnary(closer); n != nil {
		items = append(items, n)
	}
	for p.kind() == tkOr {
		for p.kind() == tkOr {
			p.pos++
		}
		switch k := p.kind(); k {
		case tkNone, tkRParen, tkRBrace, tkAnd:
			return mkOr(items)
		}
		if n := p.parseUnary(closer); n != nil {
			items = append(items, n)
		}
	}
	return mkOr(items)
}

func (p *parser) parseUnary(closer tokKind) Node {
	if p.kind() != tkNeg {
		return p.parsePrimary()
	}
	p.pos++
	switch p.kind() {
	case tkNone, tkRParen, tkRBrace, tkOr, tkAnd:
		return nil
	}
	c := p.parseUnary(closer)
	if c == nil {
		return nil
	}
	if nn, ok := c.(Not); ok {
		return nn.Child
	}
	return Not{Child: c}
}

func (p *parser) parsePrimary() Node {
	if p.pos >= len(p.toks) {
		return nil
	}
	t := p.toks[p.pos]
	p.pos++
	switch t.kind {
	case tkLParen:
		n := p.parseSeq(tkRParen)
		if p.kind() == tkRParen {
			p.pos++
		}
		return n
	case tkLBrace:
		var items []Node
		for p.pos < len(p.toks) && p.kind() != tkRBrace {
			switch p.kind() {
			case tkOr, tkAnd, tkRParen:
				p.pos++
				continue
			}
			if n := p.parseUnary(tkRBrace); n != nil {
				items = append(items, n)
			}
		}
		if p.kind() == tkRBrace {
			p.pos++
		}
		return mkOr(items)
	case tkFieldGroup:
		n := p.parseSeq(tkRParen)
		if p.kind() == tkRParen {
			p.pos++
		}
		return applyField(n, t.field)
	case tkTerm:
		if t.value == "" {
			return nil
		}
		return Term{Field: t.field, Value: t.value, Quoted: t.quoted}
	}
	return nil
}

func mkAnd(items []Node) Node {
	var flat []Node
	for _, it := range items {
		if a, ok := it.(And); ok {
			flat = append(flat, a.Children...)
		} else if it != nil {
			flat = append(flat, it)
		}
	}
	switch len(flat) {
	case 0:
		return nil
	case 1:
		return flat[0]
	}
	return And{Children: flat}
}

func mkOr(items []Node) Node {
	var flat []Node
	for _, it := range items {
		if o, ok := it.(Or); ok {
			flat = append(flat, o.Children...)
		} else if it != nil {
			flat = append(flat, it)
		}
	}
	switch len(flat) {
	case 0:
		return nil
	case 1:
		return flat[0]
	}
	return Or{Children: flat}
}

// applyField gives every free-text term in n the field (subject:(a b)).
func applyField(n Node, field string) Node {
	switch v := n.(type) {
	case Term:
		if v.Field == "" {
			v.Field = field
		}
		return v
	case And:
		out := make([]Node, len(v.Children))
		for i, c := range v.Children {
			out[i] = applyField(c, field)
		}
		return And{Children: out}
	case Or:
		out := make([]Node, len(v.Children))
		for i, c := range v.Children {
			out[i] = applyField(c, field)
		}
		return Or{Children: out}
	case Not:
		return Not{Child: applyField(v.Child, field)}
	}
	return n
}

func normalizeTree(n Node) (Node, error) {
	switch v := n.(type) {
	case Term:
		return normalizeTerm(v)
	case And:
		out := make([]Node, len(v.Children))
		for i, c := range v.Children {
			x, err := normalizeTree(c)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return And{Children: out}, nil
	case Or:
		out := make([]Node, len(v.Children))
		for i, c := range v.Children {
			x, err := normalizeTree(c)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return Or{Children: out}, nil
	case Not:
		x, err := normalizeTree(v.Child)
		if err != nil {
			return nil, err
		}
		return Not{Child: x}, nil
	}
	return n, nil
}

var isValues = map[string]string{
	"unread":   "unread",
	"read":     "read",
	"starred":  "starred",
	"flagged":  "starred",
	"pinned":   "pinned",
	"muted":    "muted",
	"vip":      "vip",
	"snoozed":  "snoozed",
	"answered": "answered",
	"replied":  "answered",
	"draft":    "draft",
}

var hasValues = map[string]string{
	"attachment":    "attachment",
	"attachments":   "attachment",
	"invite":        "invite",
	"invites":       "invite",
	"link":          "link",
	"links":         "link",
	"pdf":           "pdf",
	"pdfs":          "pdf",
	"document":      "document",
	"documents":     "document",
	"doc":           "document",
	"docs":          "document",
	"spreadsheet":   "spreadsheet",
	"spreadsheets":  "spreadsheet",
	"sheet":         "spreadsheet",
	"presentation":  "presentation",
	"presentations": "presentation",
	"slides":        "presentation",
	"image":         "image",
	"images":        "image",
	"picture":       "image",
}

var inRoles = map[string]string{
	"inbox":    "inbox",
	"sent":     "sent",
	"archive":  "archive",
	"archived": "archive",
	"trash":    "trash",
	"bin":      "trash",
	"spam":     "spam",
	"junk":     "spam",
	"drafts":   "drafts",
	"draft":    "drafts",
	"all":      "all",
}

var categoryValues = map[string]string{
	"people":        "people",
	"person":        "people",
	"primary":       "people",
	"notifications": "notifications",
	"notification":  "notifications",
	"newsletters":   "newsletters",
	"newsletter":    "newsletters",
}

// normalizeTerm resolves aliases and validates operator values.
func normalizeTerm(t Term) (Term, error) {
	if t.Field != "" {
		f, ok := fieldAliases[strings.ToLower(t.Field)]
		if !ok {
			return t, errf("Unknown search operator %q", t.Field+":")
		}
		t.Field = f
	}
	lv := strings.ToLower(strings.TrimSpace(t.Value))
	switch t.Field {
	case "is":
		v, ok := isValues[lv]
		if !ok {
			return t, errf("Unknown value %q for is: (try unread, read, starred, pinned, muted, vip or snoozed)", t.Value)
		}
		t.Value = v
	case "has":
		v, ok := hasValues[lv]
		if !ok {
			return t, errf("Unknown value %q for has: (try attachment, pdf, document, spreadsheet, presentation, image, invite or link)", t.Value)
		}
		t.Value = v
	case "in":
		if v, ok := inRoles[lv]; ok {
			t.Value = v
		}
	case "category":
		v, ok := categoryValues[lv]
		if !ok {
			return t, errf("Unknown category %q (use people, notifications or newsletters)", t.Value)
		}
		t.Value = v
	case "before", "after":
		if _, err := parseDate(t.Value, nil); err != nil {
			return t, errf("Invalid date %q for %s: (use YYYY-MM-DD)", t.Value, t.Field)
		}
	case "older_than", "newer_than":
		if _, _, err := parseRelative(lv); err != nil {
			return t, errf("Invalid age %q for %s: (use e.g. 7d, 2w, 3m or 1y)", t.Value, t.Field)
		}
		t.Value = lv
	case "larger", "smaller":
		if _, err := parseSize(lv); err != nil {
			return t, errf("Invalid size %q for %s: (use e.g. 500K or 5M)", t.Value, t.Field)
		}
		t.Value = strings.ToUpper(lv)
	}
	return t, nil
}
