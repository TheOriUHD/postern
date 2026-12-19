package query

import (
	"unicode"
	"unicode/utf8"
)

// Operators lists operator completions for /search/suggest, in display order.
var Operators = []string{
	"from:", "to:", "cc:", "bcc:", "subject:", "body:", "filename:",
	"has:attachment", "has:pdf", "has:document", "has:spreadsheet", "has:presentation", "has:image",
	"has:invite", "has:link",
	"is:unread", "is:read", "is:starred", "is:pinned", "is:muted", "is:vip", "is:snoozed",
	"in:inbox", "in:sent", "in:archive", "in:trash", "in:spam", "in:drafts", "in:all", "in:",
	"mailbox:", "space:", "tag:",
	"category:people", "category:notifications", "category:newsletters",
	"before:", "after:", "older_than:", "newer_than:",
	"larger:", "smaller:", "list:",
}

// LastToken returns the token being typed at the end of q: the canonical
// field ("" for bare words), the value typed so far (quotes removed) and the
// byte offset where the token starts (after any "-" or "("), so a suggestion
// replaces q[start:]. When q ends with whitespace or a closer, it returns
// ("", "", len(q)).
func LastToken(q string) (field, prefix string, start int) {
	if q == "" {
		return "", "", 0
	}
	if r, _ := utf8.DecodeLastRuneInString(q); unicode.IsSpace(r) {
		return "", "", len(q)
	}
	toks := lex(q)
	if len(toks) == 0 {
		return "", "", len(q)
	}
	t := toks[len(toks)-1]
	if t.end != len(q) {
		return "", "", len(q)
	}
	switch t.kind {
	case tkTerm:
		return t.field, t.value, t.start
	case tkOr, tkAnd:
		if t.text != "|" {
			return "", t.text, t.start
		}
	case tkNeg:
		if t.text == "NOT" {
			return "", t.text, t.start
		}
	}
	return "", "", len(q)
}
