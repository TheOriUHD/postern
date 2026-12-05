package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestMovedRekeyAndGraphStyleMoves(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.ReturnMoved = true
	f := newCmdFixture(t, acct)
	e := f.e
	id := e.msgByHeader(userA, "t1@x").ID
	e.mustOK(e.exec(userA, tcmd("mv", "thread.archive", f.thread)))
	e.runOps(f.mbx.ID)
	m := e.msgByHeader(userA, "t1@x")
	if m.Stale || m.FolderRemoteID != "Archive" || m.ID != id {
		t.Fatalf("rekey after Moved: %+v", m)
	}
	h := e.head()
	e.sync(f.mbx.ID) // delete(old) is ignored, upsert(new) matches by ref
	if m := e.msgByHeader(userA, "t1@x"); m == nil || m.ID != id || !m.InArchive {
		t.Fatalf("after sync: %+v", m)
	}
	if countEntity(e.changesSince(userA, h), entMessage, "delete") != 0 {
		t.Fatal("rekeyed message was deleted")
	}
	// Unknown refs in Flags/Delete are ignored.
	w := e.s.getWorker(f.mbx.ID, userA)
	if err := w.Flags(e.ctx, []provider.FlagUpdate{{Ref: provider.MessageRef{RemoteID: "nope"}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Delete(e.ctx, []provider.MessageRef{{RemoteID: "nope", FolderRemoteID: "INBOX"}}); err != nil {
		t.Fatal(err)
	}
}

func TestCoreSearchAPIs(t *testing.T) {
	work, home := imapAccount("me@work.com"), imapAccount("me@home.com")
	e := newTestEnv(t, work, home)
	mw, mh := e.addMailbox(userA, work), e.addMailbox(userA, home)
	at := e.clock.now().Add(-10 * 24 * time.Hour)
	work.Deliver("INBOX", msg("w1@x", "Quarterly report", addr("Alice Smith", "alice@acme.com"), at))
	work.Deliver("INBOX", msg("w2@x", "Lunch", addr("Bob", "bob@acme.com"), at.Add(time.Hour), func(m *provider.Message) { m.Flagged = true; m.Seen = true }))
	home.Deliver("INBOX", msg("h1@x", "Holiday photos", addr("Mum", "mum@family.net"), e.clock.now().Add(-time.Hour), func(m *provider.Message) { m.Size = 9 << 20 }))
	home.Deliver("Junk", msg("j1@x", "Cheap report", addr("Spam", "spam@bad.biz"), e.clock.now()))
	e.sync(mw.ID)
	e.sync(mh.ID)
	_, err := e.s.Exec(e.ctx, userA, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, _ := e.do("POST", "/api/v1/spaces", userA, map[string]any{"name": "Family", "mailboxIds": []string{mh.ID}})
	if resp.StatusCode != 200 {
		t.Fatal("space")
	}
	cases := map[string][]string{
		"report":                      {"w1@x"},
		"report in:spam":              {"j1@x"},
		"from:alice":                  {"w1@x"},
		"from:@acme.com is:starred":   {"w2@x"},
		"from:@acme.com -is:starred":  {"w1@x"},
		"\"quarterly report\"":        {"w1@x"},
		"mailbox:me@home.com":         {"h1@x"},
		"space:Family":                {"h1@x"},
		"larger:5M":                   {"h1@x"},
		"newer_than:2d":               {"h1@x"},
		"older_than:5d":               {"w1@x", "w2@x"},
		"lunch OR holiday":            {"w2@x", "h1@x"},
		"(lunch OR holiday) from:mum": {"h1@x"},
		"is:unread in:inbox":          {"w1@x", "h1@x"},
		"category:people":             {"w1@x", "w2@x", "h1@x"},
		"subject:photos":              {"h1@x"},
	}
	for q, want := range cases {
		total, threads, msgIDs, err := e.s.SearchThreads(e.ctx, userA, q, nil, 10)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		got := map[string]bool{}
		for _, id := range msgIDs {
			m, _ := e.s.loadMessage(e.ctx, e.d.Store.R, userA, id)
			got[m.MessageIDHeader] = true
		}
		if total != len(want) || len(threads) != len(want) || len(got) != len(want) {
			t.Errorf("%q: total=%d threads=%d msgs=%v want %v", q, total, len(threads), got, want)
			continue
		}
		for _, w := range want {
			if !got[w] {
				t.Errorf("%q: missing %s (got %v)", q, w, got)
			}
		}
	}
	// Mailbox restriction and limit 0.
	total, threads, ids, err := e.s.SearchThreads(e.ctx, userA, "category:people", []string{mw.ID}, 0)
	if err != nil || total != 2 || len(threads) != 0 || len(ids) != 2 {
		t.Fatalf("restricted: %d %d %d %v", total, len(threads), len(ids), err)
	}
	if _, _, _, err := e.s.SearchThreads(e.ctx, userA, "before:garbage", nil, 0); err == nil {
		t.Fatal("parser error not returned")
	}
	w1 := e.msgByHeader(userA, "w1@x")
	if ok, err := e.s.MatchMessage(e.ctx, userA, "from:alice subject:report", w1.ID); err != nil || !ok {
		t.Fatalf("match: %v %v", ok, err)
	}
	if ok, _ := e.s.MatchMessage(e.ctx, userA, "from:bob", w1.ID); ok {
		t.Fatal("false match")
	}
	if ok, _ := e.s.MatchMessage(e.ctx, userB, "from:alice", w1.ID); ok {
		t.Fatal("matched another user's message")
	}
	// Custom split + counts.
	resp, b := e.do("POST", "/api/v1/splits", userA, map[string]any{"name": "Acme", "query": "from:@acme.com"})
	var sp Split
	if resp.StatusCode != 200 || jsonUnmarshal(b, &sp) != nil {
		t.Fatal("split")
	}
	p, err := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Split: sp.ID})
	if err != nil || len(p.Threads) != 2 {
		t.Fatalf("custom split: %v %v", p, err)
	}
	c, _ := e.s.counts(e.ctx, userA, "", "")
	if c.Splits[sp.ID].Total != 2 || c.Views["spam"].Total != 1 || c.Views["starred"].Total != 1 {
		t.Fatalf("counts %+v", c)
	}
	// Core identity helpers.
	ids2, _ := e.s.Identities(e.ctx, userA)
	if len(ids2) != 2 {
		t.Fatal("identities")
	}
	if _, err := e.s.Identity(e.ctx, userB, ids2[0].ID); err != mailapi.ErrNotFound {
		t.Fatal("other user's identity")
	}
	fid, remote, err := e.s.FolderByRole(e.ctx, userA, mw.ID, provider.RoleSent)
	if err != nil || remote != "Sent" || fid == "" {
		t.Fatalf("FolderByRole %s %s %v", fid, remote, err)
	}
	var sends int
	err = e.s.WithAdapter(e.ctx, userA, mw.ID, func(a provider.Adapter, caps provider.Caps) error {
		_, err := a.Send(e.ctx, provider.OutgoingMessage{Raw: []byte("x")})
		sends++
		return err
	})
	if err != nil || sends != 1 || len(work.Sent) != 1 {
		t.Fatalf("WithAdapter %v", err)
	}
	if err := e.s.WithAdapter(e.ctx, userB, mw.ID, func(provider.Adapter, provider.Caps) error { return nil }); err != mailapi.ErrNotFound {
		t.Fatalf("WithAdapter other user: %v", err)
	}
}

func TestFolderRemovalAndJMAPAdd(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.AddFolder("Projects", "Projects", provider.RoleCustom)
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	acct.Deliver("Projects", msg("pr1@x", "Plan", addr("P", "p@x.com"), e.clock.now().Add(-time.Hour)))
	acct.Deliver("INBOX", msg("in1@x", "Hi", addr("P", "p@x.com"), e.clock.now().Add(-time.Hour)))
	e.sync(mbx.ID)
	if e.msgByHeader(userA, "pr1@x") == nil {
		t.Fatal("folder message missing")
	}
	h := e.head()
	acct.RemoveFolder("Projects")
	e.sync(mbx.ID)
	if e.msgByHeader(userA, "pr1@x") != nil {
		t.Fatal("message of a deleted IMAP folder kept")
	}
	if e.msgByHeader(userA, "in1@x") == nil {
		t.Fatal("unrelated message removed")
	}
	cs := e.changesSince(userA, h)
	if countEntity(cs, entFolder, "delete") != 1 {
		t.Fatalf("folder delete not emitted: %v", cs)
	}
	// Removing the inbox from a "complete" list is never trusted.
	acct.RemoveFolder("INBOX")
	e.sync(mbx.ID)
	if e.msgByHeader(userA, "in1@x") == nil {
		t.Fatal("inbox messages mass-deleted")
	}

	// JMAP mailboxes need a session URL and token.
	j := imapAccount("me@fastmail.com")
	e2 := newTestEnv(t, j)
	resp, b := e2.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "jmap", "email": "me@fastmail.com",
		"sessionUrl": "https://api.fastmail.com/jmap/session", "token": "tok"})
	if resp.StatusCode != 200 || !jsonContains(b, `"provider":"jmap"`) || !jsonContains(b, `"providerLabel":"Fastmail"`) {
		t.Fatalf("jmap add: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e2.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "jmap", "email": "x@y.com", "sessionUrl": "http://insecure", "token": "t"}); resp.StatusCode != 400 {
		t.Fatal("insecure JMAP URL accepted")
	}
}

func jsonContains(b []byte, s string) bool {
	return len(b) > 0 && contains([]string{string(b)}, string(b)) && indexOf(string(b), s) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

var _ = mailapi.ErrNotFound
