// Package query implements the Hub's search query language: a tokenizer and
// parser producing a small AST, and a compiler from that AST to a SQL boolean
// expression over the mail-core schema (aliases m = mail_messages,
// t = mail_threads). The same language is used by thread search, rules
// (MatchMessage), SearchThreads and custom splits.
//
// Grammar (informal):
//
//	query   := seq
//	seq     := orExpr ( ["AND"] orExpr )*          implicit AND
//	orExpr  := unary ( ("OR" | "|") unary )*        OR binds tighter than AND (Gmail)
//	unary   := ("-" | "NOT") unary | primary
//	primary := "(" seq ")" | "{" unary* "}"        braces = OR group (Gmail)
//	         | field ":" "(" seq ")"                field applied to every free-text term inside
//	         | field ":" value | "\"phrase\"" | word
//
// So `a b OR c` means a AND (b OR c), like Gmail. The parser is lenient:
// unbalanced parentheses and quotes are closed automatically, stray closers
// and dangling operators are ignored, unknown `foo:bar` is free text. Parse
// returns an error only for clearly invalid operator values (bad date, size,
// relative age, unknown is:/has:/category: value).
package query

import (
	"fmt"
	"strings"
	"unicode"
)

// Node is a node of the query AST. String returns the canonical form, which
// re-parses to the same tree.
type Node interface{ String() string }

// And matches when every child matches.
type And struct{ Children []Node }

// Or matches when any child matches.
type Or struct{ Children []Node }

// Not negates its child.
type Not struct{ Child Node }

// Term is one search term. Field is "" for free text, otherwise the
// canonical lowercase operator name ("from", "is", "in", ...). Quoted is set
// when the value was written in double quotes (free text: exact phrase rather
// than prefix match).
type Term struct {
	Field  string
	Value  string
	Quoted bool
}

func (a And) String() string {
	parts := make([]string, 0, len(a.Children))
	for _, c := range a.Children {
		parts = append(parts, wrap(c))
	}
	return strings.Join(parts, " ")
}

func (o Or) String() string {
	parts := make([]string, 0, len(o.Children))
	for _, c := range o.Children {
		parts = append(parts, wrap(c))
	}
	return strings.Join(parts, " OR ")
}

func (n Not) String() string { return "-" + wrap(n.Child) }

func (t Term) String() string {
	v := t.Value
	if t.Quoted || needsQuote(t.Field, v) {
		v = quoteValue(v)
	}
	if t.Field == "" {
		return v
	}
	return t.Field + ":" + v
}

func wrap(n Node) string {
	switch n.(type) {
	case nil:
		return ""
	case And, *And, Or, *Or:
		return "(" + n.String() + ")"
	}
	return n.String()
}

func needsQuote(field, v string) bool {
	if v == "" {
		return true
	}
	if strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`()"{}|`, r) }) >= 0 {
		return true
	}
	if field != "" {
		return false
	}
	if strings.HasPrefix(v, "-") || v == "OR" || v == "AND" || v == "NOT" {
		return true
	}
	if k := strings.IndexByte(v, ':'); k > 0 {
		if _, ok := fieldAliases[strings.ToLower(v[:k])]; ok {
			return true
		}
	}
	return false
}

func quoteValue(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(v) + `"`
}

// Error is a user-facing query error (invalid operator value).
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}
