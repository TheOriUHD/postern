package query

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"postern/hub/internal/store"
)

type execMsg struct {
	n                                             int
	id, mailbox, thread                           string
	fromName, fromEmail, to, cc                   string
	subject, received, body, attachments, listID  string
	category, override                            string
	seen, flagged, draft, hasAtt, hasLink, hasInv int
	inInbox, inSent, inTrash, inSpam, inArchive   int
	size                                          int64
}

func TestExecute(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}

	msgs := []execMsg{
		{n: 1, id: "msg1", mailbox: "mbx1", thread: "thr1", fromName: "Alice Smith", fromEmail: "alice@acme.com",
			to: `[{"name":"Bob","email":"bob@example.com"}]`, subject: "Quarterly report", received: "2026-11-01T10:00:00.000Z",
			body: "Numbers for Q3 are attached", attachments: "report.pdf", category: "people",
			flagged: 1, hasAtt: 1, inInbox: 1, size: 6 << 20},
		{n: 2, id: "msg2", mailbox: "mbx1", thread: "thr1", fromName: "Bob", fromEmail: "bob@example.com",
			to: `[{"name":"Alice Smith","email":"alice@acme.com"}]`, subject: "Re: Quarterly report", received: "2026-11-02T09:00:00.000Z",
			body: "Thanks, looks great", category: "people", seen: 1, inSent: 1, size: 2 << 10},
		{n: 3, id: "msg3", mailbox: "mbx2", thread: "thr2", fromName: "Example News", fromEmail: "news@news.example.com",
			to: `[{"email":"me@example.org"}]`, subject: "Weekly digest", received: "2026-10-01T08:00:00.000Z",
			body: "Top stories this week at the café", listID: "news.example.com", category: "newsletters",
			hasLink: 1, inArchive: 1, size: 50 << 10},
		{n: 4, id: "msg4", mailbox: "mbx2", thread: "thr3", fromName: "Carol", fromEmail: "carol@acme.com.au",
			to: `[{"email":"me@example.org"}]`, cc: `[{"name":"Tom & Jerry","email":"tj@example.com"}]`, subject: "Lunch?",
			received: "2025-12-31T12:00:00.000Z", body: "Meet at noon", category: "people", seen: 1, inTrash: 1, size: 20 << 10},
		{n: 5, id: "msg5", mailbox: "mbx1", thread: "thr4", fromName: "Service", fromEmail: "noreply@service.com",
			to: `[{"email":"me@example.com"}]`, subject: "Your invitation", received: "2026-11-05T08:00:00.000Z",
			body: "Calendar invitation attached", category: "notifications", hasInv: 1, inSpam: 1, size: 15 << 10},
		{n: 6, id: "msg6", mailbox: "mbx3", thread: "thr5", fromName: "Dave", fromEmail: "dave@example.org",
			to: `[{"email":"me@example.net"}]`, subject: "e-mail setup", received: "2026-11-07T08:00:00.000Z",
			body: "Your e-mail is ready", category: "notifications", override: "people", seen: 1, draft: 1, size: 30 << 10},
	}
	err = st.Tx(ctx, func(tx *store.Tx) error {
		for _, th := range []struct {
			id                 string
			pinned, muted, vip int
			snoozed            any
		}{{"thr1", 1, 0, 0, nil}, {"thr2", 0, 1, 0, nil}, {"thr3", 0, 0, 1, nil}, {"thr4", 0, 0, 0, "2026-11-20T00:00:00.000Z"}, {"thr5", 0, 0, 0, nil}} {
			if _, err := tx.Exec(`INSERT INTO mail_threads(id, user_id, pinned, muted, is_vip, snoozed_until, updated_at) VALUES (?, 'u1', ?, ?, ?, ?, '2026-11-08T00:00:00.000Z')`,
				th.id, th.pinned, th.muted, th.vip, th.snoozed); err != nil {
				return err
			}
		}
		for _, m := range msgs {
			cc := m.cc
			if cc == "" {
				cc = "[]"
			}
			if _, err := tx.Exec(`INSERT INTO mail_messages(n, id, user_id, mailbox_id, thread_id, ref_key, remote_id,
				from_name, from_email, to_json, cc_json, subject, date, received_at, seen, flagged, draft, size,
				has_attachments, has_link, has_invite, attachment_names, list_id, category, category_override,
				in_inbox, in_sent, in_trash, in_spam, in_archive, created_at, updated_at)
				VALUES (?, ?, 'u1', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				m.n, m.id, m.mailbox, m.thread, m.id, m.id, m.fromName, m.fromEmail, m.to, cc, m.subject, m.received, m.received,
				m.seen, m.flagged, m.draft, m.size, m.hasAtt, m.hasLink, m.hasInv, m.attachments, m.listID, m.category, m.override,
				m.inInbox, m.inSent, m.inTrash, m.inSpam, m.inArchive, m.received, m.received); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO mail_fts(rowid, subject, sender, recipients, body, attachments) VALUES (?, ?, ?, ?, ?, ?)`,
				m.n, m.subject, m.fromName+" "+m.fromEmail, m.to+" "+cc, m.body, m.attachments); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO mail_message_folders(message_id, folder_id) VALUES ('msg1', 'fldInbox'), ('msg1', 'fld1'), ('msg3', 'fld2')`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO mail_attachments(id, user_id, message_id, part, filename, content_type) VALUES
			('att1', 'u1', 'msg1', 2, 'report.pdf', 'application/pdf'), ('att2', 'u1', 'msg1', 3, 'logo.png', 'image/png')`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO mail_message_tags(message_id, tag_id) VALUES ('msg1', 'tagA')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	all := []string{"msg1", "msg2", "msg3", "msg4", "msg5", "msg6"}
	cases := []struct {
		q    string
		want []string
	}{
		{"", all},
		{"cc:", all},
		{"quarterly", []string{"msg1", "msg2"}},
		{"QUART", []string{"msg1", "msg2"}},
		{`"quarterly report"`, []string{"msg1", "msg2"}},
		{`"report quarterly"`, nil},
		{"cafe", []string{"msg3"}},
		{"e-mail", []string{"msg6"}},
		{"alice@acme.com", []string{"msg1", "msg2"}},
		{"quarterly -thanks", []string{"msg1"}},
		{"alice OR carol", []string{"msg1", "msg2", "msg4"}},
		{"from:alice", []string{"msg1"}},
		{"from:@acme.com", []string{"msg1"}},
		{"from:@ACME.com.au", []string{"msg4"}},
		{"to:alice", []string{"msg2"}},
		{"to:@example.com", []string{"msg1", "msg4", "msg5"}},
		{`cc:"Tom & Jerry"`, []string{"msg4"}},
		{"-from:alice", []string{"msg2", "msg3", "msg4", "msg5", "msg6"}},
		{"subject:lunch", []string{"msg4"}},
		{"body:numbers", []string{"msg1"}},
		{"body:quarterly", nil},
		{`body:"looks great"`, []string{"msg2"}},
		{"has:pdf", []string{"msg1"}},
		{"has:image", []string{"msg1"}},
		{"has:spreadsheet", nil},
		{"subject:(quarterly re)", []string{"msg1", "msg2"}},
		{"filename:REPORT", []string{"msg1"}},
		{"is:unread", []string{"msg1", "msg3", "msg5"}},
		{"is:starred", []string{"msg1"}},
		{"is:draft", []string{"msg6"}},
		{"is:pinned", []string{"msg1", "msg2"}},
		{"is:muted", []string{"msg3"}},
		{"is:vip", []string{"msg4"}},
		{"is:snoozed", []string{"msg5"}},
		{"has:attachment", []string{"msg1"}},
		{"has:invite", []string{"msg5"}},
		{"has:link", []string{"msg3"}},
		{"in:inbox", []string{"msg1"}},
		{"in:sent", []string{"msg2"}},
		{"in:archive", []string{"msg3"}},
		{"in:drafts", []string{"msg6"}},
		{"in:all", []string{"msg1", "msg2", "msg3", "msg6"}},
		{"in:Clients", []string{"msg1", "msg3"}},
		{`in:"Clients/Acme"`, []string{"msg3"}},
		{`in:"No Such Folder"`, nil},
		{"mailbox:me@example.com", []string{"msg1", "msg2", "msg5"}},
		{"space:Work", []string{"msg1", "msg2", "msg5", "msg6"}},
		{"tag:Clients", []string{"msg1"}},
		{"category:newsletters", []string{"msg3"}},
		{"category:people", []string{"msg1", "msg2", "msg4", "msg6"}},
		{"category:notifications", []string{"msg5"}},
		{"before:2026-01-01", []string{"msg4"}},
		{"after:2026-11-01", []string{"msg1", "msg2", "msg5", "msg6"}},
		{"older_than:30d", []string{"msg3", "msg4"}},
		{"newer_than:1w", []string{"msg2", "msg5", "msg6"}},
		{"larger:5M", []string{"msg1"}},
		{"smaller:10K", []string{"msg2"}},
		{"list:news.example.com", []string{"msg3"}},
		{"(from:alice OR from:carol) -is:starred", []string{"msg4"}},
		{"-(in:trash OR in:spam) is:unread", []string{"msg1", "msg3"}},
		{"{from:bob from:dave}", []string{"msg2", "msg6"}},
		{"foo:bar", nil},
		{"invitation is:unread OR is:starred", []string{"msg5"}},
		{"report OR digest -in:archive", []string{"msg1", "msg2"}},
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
		q := `SELECT m.id FROM mail_messages m JOIN mail_threads t ON t.id = m.thread_id
			WHERE m.user_id = ? AND (` + expr + `) ORDER BY m.n`
		rows, err := st.R.QueryContext(ctx, q, append([]any{"u1"}, args...)...)
		if err != nil {
			t.Errorf("query %q: %v\n%s", c.q, err, expr)
			continue
		}
		var got []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got = append(got, id)
		}
		rows.Close()
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q matched %v, want %v\n  sql: %s\n  args: %v", c.q, got, c.want, expr, args)
		}
	}

	// Contentless FTS rows can be deleted and re-inserted (body fetched later).
	err = st.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM mail_fts WHERE rowid = 4`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO mail_fts(rowid, subject, sender, recipients, body, attachments) VALUES (4, 'Lunch?', 'Carol', '', 'Meet at the pizzeria', '')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{"pizzeria": 1, "noon": 0} {
		n, _ := Parse(q)
		expr, args, _ := Compile(n, env)
		var cnt int
		if err := st.R.QueryRowContext(ctx, `SELECT count(*) FROM mail_messages m JOIN mail_threads t ON t.id = m.thread_id WHERE `+expr, args...).Scan(&cnt); err != nil {
			t.Fatal(err)
		}
		if cnt != want {
			t.Errorf("after reindex %q: %d rows, want %d", q, cnt, want)
		}
	}
}
