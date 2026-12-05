package query

import (
	"errors"
	"math/rand"
	"strings"
	"testing"
)

func str(n Node) string {
	if n == nil {
		return "<nil>"
	}
	return n.String()
}

func TestParseCanonical(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "<nil>"},
		{"   \t\n", "<nil>"},
		{"hello", "hello"},
		{"hello world", "hello world"},
		{`"exact phrase"`, `"exact phrase"`},
		{`"say \"hi\""`, `"say \"hi\""`},
		{`"a\\b"`, `"a\\b"`},
		{`"unterminated phrase`, `"unterminated phrase"`},
		{`""`, "<nil>"},
		{"from:alice", "from:alice"},
		{"FROM:Alice", "from:Alice"},
		{`from:"Alice Smith"`, `from:"Alice Smith"`},
		{"from:@acme.com", "from:@acme.com"},
		{"-from:alice", "-from:alice"},
		{"e-mail", "e-mail"},
		{"well-known co-op", "well-known co-op"},
		{"-spam", "-spam"},
		{"- spam", "spam"},
		{"-", "<nil>"},
		{"--a", "a"},
		{"NOT a", "-a"},
		{"not a", "not a"},
		{"a AND b", "a b"},
		{"a b OR c", "a (b OR c)"},
		{"a OR b c", "(a OR b) c"},
		{"a OR b OR c", "a OR b OR c"},
		{"a | b", "a OR b"},
		{"a|b", "a OR b"},
		{"(a OR b) c", "(a OR b) c"},
		{"-(a OR b)", "-(a OR b)"},
		{"-(a b)", "-(a b)"},
		{"a -(b c)", "a -(b c)"},
		{"-a OR b", "-a OR b"},
		{"(((a)))", "a"},
		{"()", "<nil>"},
		{"(a (b OR c)", "a (b OR c)"},
		{"a) b", "a b"},
		{"a } b", "a b"},
		{"OR a", "a"},
		{"a OR", "a"},
		{"a OR OR b", "a OR b"},
		{"a AND OR b", "a b"},
		{"{a b c}", "a OR b OR c"},
		{"{from:bob from:dave} is:unread", "(from:bob OR from:dave) is:unread"},
		{"{a", "a"},
		{"subject:(quarterly report)", "subject:quarterly subject:report"},
		{`subject:("q3 report" OR budget)`, `subject:"q3 report" OR subject:budget`},
		{"subject:(a is:unread)", "subject:a is:unread"},
		{"subject:re:hello", "subject:re:hello"},
		{"foo:bar", "foo:bar"},
		{"http://example.com/a?b=c", "http://example.com/a?b=c"},
		{`in:"Clients/Acme"`, `in:"Clients/Acme"`},
		{"in:Inbox", "in:inbox"},
		{"in:junk", "in:spam"},
		{"in:Clients", "in:Clients"},
		{"is:FLAGGED", "is:starred"},
		{"is:Unread", "is:unread"},
		{"has:attachments", "has:attachment"},
		{"label:Work", "tag:Work"},
		{"category:Newsletter", "category:newsletters"},
		{"larger:5m", "larger:5M"},
		{"smaller:100kb", "smaller:100KB"},
		{"older_than:7D", "older_than:7d"},
		{"older:2026-01-01", "before:2026-01-01"},
		{"newer:2026/01/01", "after:2026/01/01"},
		{"from:", "<nil>"},
		{"from: alice", "alice"},
		{"is:unread from:", "is:unread"},
		{"café naïve", "café naïve"},
		{"日本語 メール", "日本語 メール"},
		{`"OR"`, `"OR"`},
		{"or", "or"},
		{`-"phrase here"`, `-"phrase here"`},
		{"from:alice OR to:bob is:unread", "(from:alice OR to:bob) is:unread"},
		{`from:"a\"b"`, `from:"a\"b"`},
		{`from:"(x"`, `from:"(x"`},
		{"mailbox:me@example.com space:Work tag:Clients", "mailbox:me@example.com space:Work tag:Clients"},
		{"list:news.example.com", "list:news.example.com"},
		{"before:2026-01-31 after:2026-01-01", "before:2026-01-31 after:2026-01-01"},
		{"a b", "a b"}, // non-breaking space separates
	}
	for _, c := range cases {
		n, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if got := str(n); got != c.want {
			t.Errorf("Parse(%q) = %s, want %s", c.in, got, c.want)
		}
		// Canonical form must be stable.
		if n != nil {
			n2, err := Parse(n.String())
			if err != nil || str(n2) != str(n) {
				t.Errorf("round trip %q: %q -> %q (%v)", c.in, str(n), str(n2), err)
			}
		}
	}
}

func TestParseStructure(t *testing.T) {
	n, err := Parse(`a b OR c`)
	if err != nil {
		t.Fatal(err)
	}
	and, ok := n.(And)
	if !ok || len(and.Children) != 2 {
		t.Fatalf("want And of 2, got %#v", n)
	}
	if or, ok := and.Children[1].(Or); !ok || len(or.Children) != 2 {
		t.Fatalf("want OR binding tighter, got %#v", and.Children[1])
	}

	n, _ = Parse(`"exact phrase"`)
	if tm := n.(Term); !tm.Quoted || tm.Value != "exact phrase" || tm.Field != "" {
		t.Fatalf("phrase: %#v", tm)
	}
	n, _ = Parse(`from:"Alice Smith"`)
	if tm := n.(Term); tm.Field != "from" || tm.Value != "Alice Smith" || !tm.Quoted {
		t.Fatalf("quoted value: %#v", tm)
	}
	n, _ = Parse(`e-mail`)
	if tm := n.(Term); tm.Field != "" || tm.Value != "e-mail" {
		t.Fatalf("hyphen word: %#v", tm)
	}
	n, _ = Parse(`-from:x`)
	if nt, ok := n.(Not); !ok || nt.Child.(Term).Field != "from" {
		t.Fatalf("negated field: %#v", n)
	}
	n, _ = Parse(`foo:bar`)
	if tm := n.(Term); tm.Field != "" || tm.Value != "foo:bar" {
		t.Fatalf("unknown op: %#v", tm)
	}
	n, _ = Parse(`"say \"hi\""`)
	if tm := n.(Term); tm.Value != `say "hi"` {
		t.Fatalf("escaped quote: %q", tm.Value)
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		"is:bogus",
		"has:nothing",
		"before:yesterday",
		"after:2026-13-01",
		"before:2026-02-30",
		"larger:huge",
		"smaller:-5",
		"older_than:7x",
		"newer_than:d",
		"category:promotions",
		"a OR is:whatever",
		"-(has:x)",
		"subject:(a) is:(nope)",
	}
	for _, q := range bad {
		n, err := Parse(q)
		if err == nil {
			t.Errorf("Parse(%q) = %s, want error", q, str(n))
			continue
		}
		var qe *Error
		if !errors.As(err, &qe) || qe.Msg == "" {
			t.Errorf("Parse(%q) error %T %v, want *Error", q, err, err)
		}
	}
	// Not errors: unknown in: is a folder name, unknown field is free text.
	for _, q := range []string{"in:Whatever", "in:\"My Folder\"", "zzz:yyy", "newer_than:", "(", ")", "\"", "-(", "{}"} {
		if _, err := Parse(q); err != nil {
			t.Errorf("Parse(%q): unexpected error %v", q, err)
		}
	}
}

func TestLexPositions(t *testing.T) {
	toks := lex(`-from:"Alice S" (to:bob OR x) e-mail`)
	kinds := []tokKind{tkNeg, tkTerm, tkLParen, tkTerm, tkOr, tkTerm, tkRParen, tkTerm}
	if len(toks) != len(kinds) {
		t.Fatalf("got %d tokens: %#v", len(toks), toks)
	}
	for i, k := range kinds {
		if toks[i].kind != k {
			t.Errorf("token %d kind %d want %d", i, toks[i].kind, k)
		}
	}
	if toks[1].field != "from" || toks[1].value != "Alice S" || !toks[1].quoted || toks[1].start != 1 || toks[1].end != 15 {
		t.Errorf("from token: %#v", toks[1])
	}
	if toks[7].value != "e-mail" {
		t.Errorf("hyphen word: %#v", toks[7])
	}
}

func TestLastToken(t *testing.T) {
	cases := []struct {
		q             string
		field, prefix string
		start         int
	}{
		{"", "", "", 0},
		{"fr", "", "fr", 0},
		{"hello fr", "", "fr", 6},
		{"from:al", "from", "al", 0},
		{"FROM:al", "from", "al", 0},
		{"is:unread from:", "from", "", 10},
		{"-from:al", "from", "al", 1},
		{"(to:bo", "to", "bo", 1},
		{`from:"Alice Sm`, "from", "Alice Sm", 0},
		{"hello ", "", "", 6},
		{"a)", "", "", 2},
		{"label:wo", "tag", "wo", 0},
		{"a OR", "", "OR", 2},
		{"in:Cli", "in", "Cli", 0},
		{"café", "", "café", 0},
		{"x é", "", "é", 2},
	}
	for _, c := range cases {
		f, p, s := LastToken(c.q)
		if f != c.field || p != c.prefix || s != c.start {
			t.Errorf("LastToken(%q) = (%q, %q, %d), want (%q, %q, %d)", c.q, f, p, s, c.field, c.prefix, c.start)
		}
		if s > len(c.q) {
			t.Errorf("LastToken(%q): start %d out of range", c.q, s)
		}
	}
}

func TestOperatorsParse(t *testing.T) {
	for _, op := range Operators {
		if strings.HasSuffix(op, ":") {
			continue
		}
		n, err := Parse(op)
		if err != nil || n == nil {
			t.Errorf("operator %q does not parse: %v", op, err)
		}
	}
}

type fakeResolver struct{}

func (fakeResolver) MailboxIDs(v string) []string      { return []string{"mbx1"} }
func (fakeResolver) SpaceMailboxIDs(v string) []string { return []string{"mbx1", "mbx2"} }
func (fakeResolver) TagIDs(v string) []string          { return []string{"tag1"} }
func (fakeResolver) FolderIDs(v string) []string       { return []string{"fld1", "fld2"} }

// TestFuzzParse checks that random input never panics, that canonical forms
// are stable and that compiled SQL has one arg per placeholder.
func TestFuzzParse(t *testing.T) {
	atoms := []string{"a", "b", "café", `"`, `\`, "(", ")", "{", "}", "|", "-", ":", " ", " ", " ",
		"OR", "AND", "NOT", "from:", "to:", "is:unread", "is:", "in:", "in:inbox", "has:link", "subject:",
		"tag:", "space:", "mailbox:", "before:2026-01-01", "older_than:3d", "larger:1M", "*", "@x.com",
		"e-mail", "%", "_", "'", "?", "日本", "\x00", "\xff", "category:people", "list:", "filename:",
		"label:", "-(", "\t"}
	rng := rand.New(rand.NewSource(1))
	env := Env{Resolver: fakeResolver{}}
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for j := rng.Intn(12); j >= 0; j-- {
			b.WriteString(atoms[rng.Intn(len(atoms))])
		}
		q := b.String()
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on %q: %v", q, r)
				}
			}()
			LastToken(q)
			n, err := Parse(q)
			if err != nil {
				return
			}
			if n != nil {
				n2, err := Parse(n.String())
				if err != nil || str(n2) != str(n) {
					t.Fatalf("unstable canonical form for %q: %q -> %q (%v)", q, str(n), str(n2), err)
				}
			}
			expr, args, err := Compile(n, env)
			if err != nil {
				t.Fatalf("Compile(%q): %v", q, err)
			}
			if c := strings.Count(expr, "?"); c != len(args) {
				t.Fatalf("Compile(%q): %d placeholders, %d args: %s", q, c, len(args), expr)
			}
		}()
	}
}
