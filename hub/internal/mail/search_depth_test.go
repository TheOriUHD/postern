package mail

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// tinyPDF is an uncompressed one-page PDF saying text.
func tinyPDF(text string) []byte {
	content := "BT /F1 12 Tf 72 712 Td (" + text + ") Tj ET"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	for i, o := range objs {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	b.WriteString("trailer << /Root 1 0 R >>\n%%EOF\n")
	return []byte(b.String())
}

func withAttachment(msgID, subject, body, filename, ct string, data []byte) []byte {
	return []byte("From: Alice <alice@acme.com>\r\nSubject: " + subject + "\r\nMessage-ID: <" + msgID + ">\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=XX\r\n\r\n" +
		"--XX\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n" +
		"--XX\r\nContent-Type: " + ct + "\r\nContent-Disposition: attachment; filename=\"" + filename + "\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(data) + "\r\n--XX--\r\n")
}

func TestSearchDepthAttachmentsTopAndSaved(t *testing.T) {
	acct := imapAccount("me@work.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	now := e.clock.now()
	acct.Deliver("INBOX", msg("inv@x", "Your invoice", addr("Alice", "alice@acme.com"), now.Add(-3*time.Hour),
		func(m *provider.Message) { m.HasAttachments = true }))
	acct.SetRaw("inv@x", withAttachment("inv@x", "Your invoice", "Please find it attached.", "invoice.pdf", "application/pdf", tinyPDF("Invoice number INV-4711")))
	acct.Deliver("INBOX", msg("pic@x", "Holiday", addr("Bob", "bob@family.net"), now.Add(-2*time.Hour),
		func(m *provider.Message) { m.HasAttachments = true }))
	acct.SetRaw("pic@x", withAttachment("pic@x", "Holiday", "A photo about the invoice from the beach.", "beach.png", "image/png", []byte("\x89PNG fake")))
	acct.Deliver("INBOX", msg("plain@x", "Lunch", addr("Carol", "carol@acme.com"), now.Add(-time.Hour)))
	e.sync(mbx.ID)
	for _, h := range []string{"inv@x", "pic@x", "plain@x"} {
		if _, err := e.s.ensureBody(e.ctx, userA, e.msgByHeader(userA, h).ID); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(q string) []string {
		t.Helper()
		_, threads, _, err := e.s.SearchThreads(e.ctx, userA, q, nil, 10)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		var out []string
		for _, th := range threads {
			out = append(out, th.Subject)
		}
		return out
	}
	// Text inside the PDF is found; body: looks only at the message text.
	if got := ids("INV-4711"); len(got) != 1 || got[0] != "Your invoice" {
		t.Fatalf("attachment text: %v", got)
	}
	if got := ids("body:4711"); len(got) != 0 {
		t.Fatalf("body: matched attachment text: %v", got)
	}
	if got := ids("body:beach"); len(got) != 1 || got[0] != "Holiday" {
		t.Fatalf("body: %v", got)
	}
	if got := ids("has:pdf"); len(got) != 1 || got[0] != "Your invoice" {
		t.Fatalf("has:pdf: %v", got)
	}
	if got := ids("has:image"); len(got) != 1 || got[0] != "Holiday" {
		t.Fatalf("has:image: %v", got)
	}

	// Top results: the subject match first.
	var top struct{ Threads []mailapi.ThreadSummary }
	if st := e.getJSON("/api/v1/search/top?q=invoice", userA, &top); st != 200 || len(top.Threads) != 2 || top.Threads[0].Subject != "Your invoice" {
		t.Fatalf("top: %d %+v", st, top.Threads)
	}
	if e.getJSON("/api/v1/search/top?q=from:alice", userA, &top); len(top.Threads) != 0 {
		t.Fatalf("top without free text: %+v", top.Threads)
	}

	// Attachments across mailboxes.
	var page AttachmentPage
	if st := e.getJSON("/api/v1/attachments", userA, &page); st != 200 || len(page.Attachments) != 2 ||
		page.Attachments[0].Filename != "beach.png" || page.Attachments[0].Kind != "image" || page.Attachments[1].Kind != "pdf" {
		t.Fatalf("attachments: %d %+v", st, page.Attachments)
	}
	if e.getJSON("/api/v1/attachments?kind=pdf&from=alice", userA, &page); len(page.Attachments) != 1 || page.Attachments[0].Subject != "Your invoice" {
		t.Fatalf("kind+from: %+v", page.Attachments)
	}
	if e.getJSON("/api/v1/attachments?kind=other", userA, &page); len(page.Attachments) != 0 {
		t.Fatalf("other: %+v", page.Attachments)
	}
	if e.getJSON("/api/v1/attachments?limit=1", userA, &page); len(page.Attachments) != 1 || page.NextCursor == nil {
		t.Fatalf("page 1: %+v", page)
	}
	if e.getJSON("/api/v1/attachments?limit=1&cursor="+*page.NextCursor, userA, &page); len(page.Attachments) != 1 || page.Attachments[0].Filename != "invoice.pdf" {
		t.Fatalf("page 2: %+v", page)
	}
	if resp, _ := e.do("GET", "/api/v1/attachments?kind=bogus", userA, nil); resp.StatusCode != 400 {
		t.Fatalf("bogus kind: %d", resp.StatusCode)
	}

	// A saved search: in the sidebar, never an inbox split.
	resp, body := e.do("POST", "/api/v1/splits", userA, map[string]any{"name": "Files", "query": "has:attachment", "placement": "sidebar"})
	if resp.StatusCode != 200 {
		t.Fatalf("create: %s", body)
	}
	var sp Split
	if err := jsonUnmarshal(body, &sp); err != nil || sp.Placement != "sidebar" {
		t.Fatalf("split: %s", body)
	}
	if th := e.threads(userA, "saved:"+sp.ID); len(th) != 2 {
		t.Fatalf("saved view: %+v", th)
	}
	if resp, _ := e.do("GET", "/api/v1/threads?view=inbox&split="+sp.ID, userA, nil); resp.StatusCode != 404 {
		t.Fatalf("sidebar split as inbox tab: %d", resp.StatusCode)
	}
	var c Counts
	e.getJSON("/api/v1/counts", userA, &c)
	if got := c.Splits[sp.ID]; got.Total != 2 || got.Unread != 2 {
		t.Fatalf("saved count: %+v", got)
	}
	// Back to the inbox: an inbox split again.
	if resp, body := e.do("PATCH", "/api/v1/splits/"+sp.ID, userA, map[string]any{"placement": "inbox"}); resp.StatusCode != 200 || strings.Contains(string(body), "sidebar") {
		t.Fatalf("patch: %s", body)
	}
	if resp, _ := e.do("GET", "/api/v1/threads?view=saved:"+sp.ID, userA, nil); resp.StatusCode != 404 {
		t.Fatalf("inbox split as saved view: %d", resp.StatusCode)
	}
	if resp, _ := e.do("PATCH", "/api/v1/splits/people", userA, map[string]any{"placement": "sidebar"}); resp.StatusCode != 400 {
		t.Fatalf("built-in to sidebar: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/v1/splits", userA, map[string]any{"name": "x", "query": "a", "placement": "nowhere"}); resp.StatusCode != 400 {
		t.Fatalf("bad placement: %d", resp.StatusCode)
	}
}

func TestServerSearch(t *testing.T) {
	work, home := imapAccount("me@work.com"), imapAccount("me@home.com")
	work.Searchable = true
	e := newTestEnv(t, work, home)
	mw, mh := e.addMailbox(userA, work), e.addMailbox(userA, home)
	now := e.clock.now()
	work.Deliver("INBOX", msg("known@x", "Zebra crossing", addr("Alice", "alice@acme.com"), now.Add(-time.Hour)))
	e.sync(mw.ID)
	e.sync(mh.ID)
	// Mail the engine has not stored (older than its window, still syncing…).
	work.Deliver("Archive", msg("old@x", "Old zebra notes", addr("Bob", "bob@acme.com"), now.AddDate(-3, 0, 0)))
	if e.msgByHeader(userA, "old@x") != nil {
		t.Fatal("stored before the search")
	}
	resp, body := e.do("POST", "/api/v1/search/server", userA, map[string]any{"q": "zebra -lion in:inbox"})
	if resp.StatusCode != 200 {
		t.Fatalf("server search: %s", body)
	}
	var res ServerSearchResult
	if err := jsonUnmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Threads) != 2 || res.Threads[0].Subject != "Zebra crossing" || res.Threads[1].Subject != "Old zebra notes" {
		t.Fatalf("threads: %+v", res.Threads)
	}
	st := map[string]ServerSearchMailbox{}
	for _, m := range res.Mailboxes {
		st[m.MailboxID] = m
	}
	if st[mw.ID].Status != "searched" || st[mw.ID].Matches != 2 || st[mh.ID].Status != "unsupported" {
		t.Fatalf("mailboxes: %+v", res.Mailboxes)
	}
	if q := work.Searched; len(q) != 1 || len(q[0].Text) != 1 || q[0].Text[0] != "zebra" {
		t.Fatalf("provider query: %+v", q)
	}
	if e.msgByHeader(userA, "old@x") == nil {
		t.Fatal("match not stored")
	}
	if resp, _ := e.do("POST", "/api/v1/search/server", userA, map[string]any{"q": "  "}); resp.StatusCode != 400 {
		t.Fatalf("empty q: %d", resp.StatusCode)
	}
	// Operators a provider can't answer: nothing to ask.
	_, body = e.do("POST", "/api/v1/search/server", userA, map[string]any{"q": "is:unread"})
	if err := jsonUnmarshal(body, &res); err != nil || len(res.Threads) != 0 || len(work.Searched) != 1 {
		t.Fatalf("is:unread: %s", body)
	}
}
