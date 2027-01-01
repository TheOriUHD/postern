package query

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

type mapResolver struct {
	mailboxes map[string][]string
	spaces    map[string][]string
	tags      map[string][]string
	folders   map[string][]string
}

func (r mapResolver) MailboxIDs(v string) []string      { return r.mailboxes[strings.ToLower(v)] }
func (r mapResolver) SpaceMailboxIDs(v string) []string { return r.spaces[strings.ToLower(v)] }
func (r mapResolver) TagIDs(v string) []string          { return r.tags[strings.ToLower(v)] }
func (r mapResolver) FolderIDs(v string) []string       { return r.folders[strings.ToLower(v)] }

var testResolver = mapResolver{
	mailboxes: map[string][]string{"me@example.com": {"mbx1"}},
	spaces:    map[string][]string{"work": {"mbx1", "mbx3"}},
	tags:      map[string][]string{"clients": {"tagA"}},
	folders:   map[string][]string{"clients": {"fld1", "fld2"}, "clients/acme": {"fld2"}},
}

func TestCompile(t *testing.T) {
	const fts = "m.n IN (SELECT rowid FROM mail_fts WHERE mail_fts MATCH ?)"
	const fromLike = `(m.from_email LIKE ? ESCAPE '\' OR iif(length(CAST(m.from_name AS BLOB)) = length(m.from_name), m.from_name, fold(m.from_name)) LIKE ? ESCAPE '\')`
	const toLike = `(iif(length(CAST(m.to_json AS BLOB)) = length(m.to_json), m.to_json, fold(m.to_json)) LIKE ? ESCAPE '\' OR iif(length(CAST(m.cc_json AS BLOB)) = length(m.cc_json), m.cc_json, fold(m.cc_json)) LIKE ? ESCAPE '\' OR iif(length(CAST(m.bcc_json AS BLOB)) = length(m.bcc_json), m.bcc_json, fold(m.bcc_json)) LIKE ? ESCAPE '\')`
	const cat = "(CASE WHEN m.category_override <> '' THEN m.category_override ELSE m.category END) = ?"
	cases := []struct {
		q    string
		expr string
		args []any
	}{
		{"", "1", nil},
		{"hello", fts, []any{`"hello"*`}},
		{`"exact phrase"`, fts, []any{`"exact phrase"`}},
		{`"he said \"hi\""`, fts, []any{`"he said ""hi"""`}},
		{"hello world", fts, []any{`"hello"* "world"*`}},
		{`hello "big world" is:unread`, "(" + fts + " AND m.seen = 0)", []any{`"hello"* "big world"`}},
		{"hello -world", "(" + fts + " AND NOT (" + fts + "))", []any{`"hello"*`, `"world"*`}},
		{"alice@example.com", fts, []any{`"alice@example.com"*`}},
		{"foo*", fts, []any{`"foo"*`}},
		{"***", "1", nil},
		{"*** is:unread", "m.seen = 0", nil},
		{"from:alice", fromLike, []any{"%alice%", "%alice%"}},
		{"from:@Acme.com", `m.from_email LIKE ? ESCAPE '\'`, []any{"%@acme.com"}},
		{"from:50%_off", fromLike, []any{`%50\%\_off%`, `%50\%\_off%`}},
		{`from:"Alice Smith"`, fromLike, []any{"%Alice Smith%", "%Alice Smith%"}},
		{"to:bob", toLike, []any{"%bob%", "%bob%", "%bob%"}},
		{"to:@acme.com", toLike, []any{`%@acme.com"%`, `%@acme.com"%`, `%@acme.com"%`}},
		{"cc:carol", `iif(length(CAST(m.cc_json AS BLOB)) = length(m.cc_json), m.cc_json, fold(m.cc_json)) LIKE ? ESCAPE '\'`, []any{"%carol%"}},
		{`cc:"Tom & Jerry"`, `(iif(length(CAST(m.cc_json AS BLOB)) = length(m.cc_json), m.cc_json, fold(m.cc_json)) LIKE ? ESCAPE '\' OR iif(length(CAST(m.cc_json AS BLOB)) = length(m.cc_json), m.cc_json, fold(m.cc_json)) LIKE ? ESCAPE '\')`, []any{`%Tom \\u0026 Jerry%`, `%Tom & Jerry%`}},
		{`cc:"O\"Neil"`, `iif(length(CAST(m.cc_json AS BLOB)) = length(m.cc_json), m.cc_json, fold(m.cc_json)) LIKE ? ESCAPE '\'`, []any{`%O\\"Neil%`}},
		{"bcc:dave", `iif(length(CAST(m.bcc_json AS BLOB)) = length(m.bcc_json), m.bcc_json, fold(m.bcc_json)) LIKE ? ESCAPE '\'`, []any{"%dave%"}},
		{"subject:Report", `iif(length(CAST(m.subject AS BLOB)) = length(m.subject), m.subject, fold(m.subject)) LIKE ? ESCAPE '\'`, []any{"%Report%"}},
		{"filename:Report.PDF", `iif(length(CAST(m.attachment_names AS BLOB)) = length(m.attachment_names), m.attachment_names, fold(m.attachment_names)) LIKE ? ESCAPE '\'`, []any{"%report.pdf%"}},
		{"list:<News.Example.com>", `m.list_id LIKE ? ESCAPE '\'`, []any{"%news.example.com%"}},
		{"has:attachment", "m.has_attachments = 1", nil},
		{"has:invite", "m.has_invite = 1", nil},
		{"has:link", "m.has_link = 1", nil},
		{"is:unread", "m.seen = 0", nil},
		{"is:read", "m.seen = 1", nil},
		{"is:starred", "m.flagged = 1", nil},
		{"is:flagged", "m.flagged = 1", nil},
		{"is:answered", "m.answered = 1", nil},
		{"is:draft", "m.draft = 1", nil},
		{"is:pinned", "t.pinned = 1", nil},
		{"is:muted", "t.muted = 1", nil},
		{"is:vip", "t.is_vip = 1", nil},
		{"is:snoozed", "t.snoozed_until IS NOT NULL", nil},
		{"in:inbox", "m.in_inbox = 1", nil},
		{"in:sent", "m.in_sent = 1", nil},
		{"in:archive", "m.in_archive = 1", nil},
		{"in:trash", "m.in_trash = 1", nil},
		{"in:spam", "m.in_spam = 1", nil},
		{"in:drafts", "(m.in_drafts = 1 OR m.draft = 1)", nil},
		{"in:all", "(m.in_trash = 0 AND m.in_spam = 0)", nil},
		{"in:Clients", "EXISTS (SELECT 1 FROM mail_message_folders mf WHERE mf.message_id = m.id AND mf.folder_id IN (?,?))", []any{"fld1", "fld2"}},
		{`in:"Clients/Acme"`, "EXISTS (SELECT 1 FROM mail_message_folders mf WHERE mf.message_id = m.id AND mf.folder_id IN (?))", []any{"fld2"}},
		{"in:Nothing", "0", nil},
		{"mailbox:me@example.com", "m.mailbox_id IN (?)", []any{"mbx1"}},
		{"mailbox:other@example.com", "0", nil},
		{"space:work", "m.mailbox_id IN (?,?)", []any{"mbx1", "mbx3"}},
		{"space:Home", "0", nil},
		{"tag:Clients", "EXISTS (SELECT 1 FROM mail_message_tags mt WHERE mt.message_id = m.id AND mt.tag_id IN (?))", []any{"tagA"}},
		{"label:clients", "EXISTS (SELECT 1 FROM mail_message_tags mt WHERE mt.message_id = m.id AND mt.tag_id IN (?))", []any{"tagA"}},
		{"tag:none", "0", nil},
		{"category:newsletters", cat, []any{"newsletters"}},
		{"category:person", cat, []any{"people"}},
		{"before:2026-01-31", "m.received_at < ?", []any{"2026-01-31T00:00:00.000Z"}},
		{"after:2026/01/01", "m.received_at >= ?", []any{"2026-01-01T00:00:00.000Z"}},
		{"after:2026-1-5", "m.received_at >= ?", []any{"2026-01-05T00:00:00.000Z"}},
		{"after:1767225600", "m.received_at >= ?", []any{"2026-01-01T00:00:00.000Z"}},
		{"older_than:7d", "m.received_at < ?", []any{"2026-11-01T12:00:00.000Z"}},
		{"newer_than:2w", "m.received_at >= ?", []any{"2026-10-25T12:00:00.000Z"}},
		{"older_than:3m", "m.received_at < ?", []any{"2026-08-08T12:00:00.000Z"}},
		{"newer_than:1y", "m.received_at >= ?", []any{"2025-11-08T12:00:00.000Z"}},
		{"older_than:12h", "m.received_at < ?", []any{"2026-11-08T00:00:00.000Z"}},
		{"older_than:10", "m.received_at < ?", []any{"2026-10-29T12:00:00.000Z"}},
		{"larger:5M", "m.size > ?", []any{int64(5 << 20)}},
		{"larger:5mb", "m.size > ?", []any{int64(5 << 20)}},
		{"smaller:100K", "m.size < ?", []any{int64(100 << 10)}},
		{"larger:1.5G", "m.size > ?", []any{int64(1610612736)}},
		{"larger:500", "m.size > ?", []any{int64(500)}},
		{"a b OR c", "(" + fts + " AND (" + fts + " OR " + fts + "))", []any{`"a"*`, `"b"*`, `"c"*`}},
		{"-(in:trash OR in:spam)", "NOT ((m.in_trash = 1 OR m.in_spam = 1))", nil},
		{"is:unread is:starred", "(m.seen = 0 AND m.flagged = 1)", nil},
		{"-from:alice is:unread", "(NOT (" + fromLike + ") AND m.seen = 0)", []any{"%alice%", "%alice%"}},
		{"(from:alice OR from:@x.org) has:attachment", "((" + fromLike + ` OR m.from_email LIKE ? ESCAPE '\') AND m.has_attachments = 1)`, []any{"%alice%", "%alice%", "%@x.org"}},
	}
	env := Env{Now: testNow, Resolver: testResolver}
	for _, c := range cases {
		n, err := Parse(c.q)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.q, err)
			continue
		}
		expr, args, err := Compile(n, env)
		if err != nil {
			t.Errorf("Compile(%q): %v", c.q, err)
			continue
		}
		if expr != c.expr {
			t.Errorf("Compile(%q) expr\n got: %s\nwant: %s", c.q, expr, c.expr)
		}
		if len(args) == 0 && len(c.args) == 0 {
			continue
		}
		if !reflect.DeepEqual(args, c.args) {
			t.Errorf("Compile(%q) args\n got: %#v\nwant: %#v", c.q, args, c.args)
		}
	}
}

func TestCompileLocation(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	n, _ := Parse("before:2026-01-31")
	_, args, err := Compile(n, Env{Now: testNow, Location: cet})
	if err != nil || args[0] != "2026-01-30T23:00:00.000Z" {
		t.Fatalf("before in CET: %v %v", args, err)
	}
}

func TestCompileNilResolverAndManualNodes(t *testing.T) {
	n, _ := Parse("mailbox:x space:y tag:z in:Folder")
	expr, args, err := Compile(n, Env{Now: testNow})
	if err != nil || expr != "(0 AND 0 AND 0 AND 0)" || len(args) != 0 {
		t.Fatalf("nil resolver: %q %v %v", expr, args, err)
	}
	if expr, _, _ := Compile(nil, Env{}); expr != "1" {
		t.Fatalf("nil node: %q", expr)
	}
	var np *And
	if expr, _, _ := Compile(np, Env{}); expr != "1" {
		t.Fatalf("typed nil: %q", expr)
	}
	// Hand-built (unnormalized) nodes are normalized and validated.
	expr, _, err = Compile(&And{Children: []Node{Term{Field: "IS", Value: "Flagged"}, &Not{Child: &Term{Field: "In", Value: "TRASH"}}}}, Env{})
	if err != nil || expr != "(m.flagged = 1 AND NOT (m.in_trash = 1))" {
		t.Fatalf("manual nodes: %q %v", expr, err)
	}
	for _, bad := range []Node{
		Term{Field: "is", Value: "bogus"},
		Term{Field: "weird", Value: "x"},
		Term{Field: "before", Value: "soon"},
		Or{Children: []Node{Term{Value: "a"}, Term{Field: "larger", Value: "big"}}},
	} {
		if _, _, err := Compile(bad, Env{}); err == nil {
			t.Errorf("Compile(%s): want error", bad)
		}
	}
	// Empty-valued field terms are ignored.
	if expr, _, err := Compile(Term{Field: "from", Value: " "}, Env{}); err != nil || expr != "1" {
		t.Fatalf("empty value: %q %v", expr, err)
	}
}
