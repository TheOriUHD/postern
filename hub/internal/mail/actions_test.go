package mail

// What the person's actions do at the provider: undo, what a thread command
// takes along, the queue of provider operations, moves into another mailbox
// and mail that shares a Message-ID.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func folderOf(acct *fakeprovider.Account, messageID string) string {
	r, ok := acct.Find(messageID)
	if !ok {
		return "<gone>"
	}
	return r.FolderRemoteID
}

func labelsOf(t *testing.T, acct *fakeprovider.Account, messageID string) []string {
	t.Helper()
	r, ok := acct.Find(messageID)
	if !ok {
		t.Fatalf("%s is gone", messageID)
	}
	m, _ := acct.Message(r)
	return m.FolderRemoteIDs
}

func wantFolders(t *testing.T, acct *fakeprovider.Account, want map[string]string) {
	t.Helper()
	for id, folder := range want {
		if got := folderOf(acct, id); got != folder {
			t.Errorf("%s is in %s, want %s", id, got, folder)
		}
	}
}

// actionEnv is a mailbox with the given mail, synced. do runs a command and
// lets the provider and the next sync catch up.
type actionEnv struct {
	*testEnv
	acct *fakeprovider.Account
	mbx  *mailboxRow
	n    int
}

func newActionEnv(t *testing.T, acct *fakeprovider.Account, mail ...struct {
	folder string
	m      provider.Message
}) *actionEnv {
	t.Helper()
	e := newTestEnv(t, acct)
	for _, x := range mail {
		acct.Deliver(x.folder, x.m)
	}
	a := &actionEnv{testEnv: e, acct: acct, mbx: e.addMailbox(userA, acct)}
	e.sync(a.mbx.ID)
	return a
}

func in(folder string, m provider.Message) struct {
	folder string
	m      provider.Message
} {
	return struct {
		folder string
		m      provider.Message
	}{folder, m}
}

func (a *actionEnv) thread(messageID string) string {
	a.t.(*testing.T).Helper()
	m := a.msgByHeader(userA, messageID)
	if m == nil {
		a.t.Fatalf("no message %s", messageID)
	}
	return m.ThreadID
}

func (a *actionEnv) do(c mailapi.Command) string {
	a.t.(*testing.T).Helper()
	a.n++
	c.ID = "c" + itoa(a.n)
	a.mustOK(a.exec(userA, c))
	a.sync(a.mbx.ID)
	return c.ID
}

func (a *actionEnv) restore(commandID string) {
	a.t.(*testing.T).Helper()
	a.do(mailapi.Command{Type: "command.restore", CommandID: commandID})
}

// settle lets queued operations that wait for a moved message's new place
// run (a server that doesn't say where a message went).
func (a *actionEnv) settle() {
	a.t.(*testing.T).Helper()
	for i := 0; i < 3; i++ {
		a.sync(a.mbx.ID)
		a.clock.advance(time.Minute)
	}
	a.sync(a.mbx.ID)
}

func conversation(base time.Time) []struct {
	folder string
	m      provider.Message
} {
	alice := addr("Alice", "alice@acme.com")
	me := addr("Me", "me@example.com")
	return []struct {
		folder string
		m      provider.Message
	}{
		in("Trash", msg("old@x", "Plan", alice, base)),
		in("Projects", msg("filed@x", "Re: Plan", alice, base.Add(time.Hour), replyTo("old@x"))),
		in("Sent", msg("mine@x", "Re: Plan", me, base.Add(2*time.Hour), replyTo("filed@x", "old@x"))),
		in("INBOX", msg("new@x", "Re: Plan", alice, base.Add(3*time.Hour), replyTo("mine@x", "old@x"))),
	}
}

func projectsAccount() *fakeprovider.Account {
	acct := imapAccount("me@example.com")
	acct.AddFolder("Projects", "Projects", provider.RoleCustom)
	return acct
}

var conversationStart = map[string]string{"old@x": "Trash", "filed@x": "Projects", "mine@x": "Sent", "new@x": "INBOX"}

func TestRestorePutsEveryMessageBack(t *testing.T) {
	commands := map[string]func(a *actionEnv, th string) mailapi.Command{
		"trash": func(_ *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.trash", ThreadIDs: []string{th}}
		},
		"archive": func(_ *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.archive", ThreadIDs: []string{th}}
		},
		"spam": func(_ *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.spam", ThreadIDs: []string{th}, Spam: mailapi.Bool(true)}
		},
		"move": func(a *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.move", ThreadIDs: []string{th}, FolderID: FolderID(a.mbx.ID, "Archive")}
		},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
			id := a.do(command(a, a.thread("new@x")))
			if folderOf(a.acct, "new@x") == "INBOX" {
				t.Fatal("the command did nothing")
			}
			a.restore(id)
			wantFolders(t, a.acct, conversationStart)
			// A second undo of the same command changes nothing.
			a.restore(id)
			wantFolders(t, a.acct, conversationStart)
		})
	}
}

func TestRestoreLeavesWhatMovedSince(t *testing.T) {
	a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
	id := a.do(mailapi.Command{Type: "thread.trash", ThreadIDs: []string{a.thread("new@x")}})
	// Another device files one of them elsewhere.
	ref, _ := a.acct.Find("new@x")
	a.acct.MoveTo(ref, "Archive")
	a.sync(a.mbx.ID)
	a.restore(id)
	wantFolders(t, a.acct, map[string]string{"new@x": "Archive", "mine@x": "Sent", "filed@x": "Projects"})
}

func TestRestoreBeforeTheProviderGotTheCommand(t *testing.T) {
	a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
	th := a.thread("new@x")
	a.mustOK(a.exec(userA, mailapi.Command{ID: "t", Type: "thread.trash", ThreadIDs: []string{th}},
		mailapi.Command{ID: "u", Type: "command.restore", CommandID: "t"}))
	a.settle()
	wantFolders(t, a.acct, conversationStart)
}

func TestRestoreReadState(t *testing.T) {
	a := newActionEnv(t, imapAccount("me@example.com"),
		in("INBOX", msg("a@x", "Hi", addr("Alice", "alice@acme.com"), time.Now().Add(-time.Hour), func(m *provider.Message) { m.Seen = true })),
		in("INBOX", msg("b@x", "Re: Hi", addr("Alice", "alice@acme.com"), time.Now(), replyTo("a@x"))))
	id := a.do(mailapi.Command{Type: "thread.markRead", ThreadIDs: []string{a.thread("a@x")}, Read: mailapi.Bool(true)})
	a.restore(id)
	for msgID, seen := range map[string]bool{"a@x": true, "b@x": false} {
		ref, _ := a.acct.Find(msgID)
		if m, _ := a.acct.Message(ref); m.Seen != seen {
			t.Errorf("%s seen = %v, want %v", msgID, m.Seen, seen)
		}
	}
}

func TestRestoreUnknownCommand(t *testing.T) {
	a := newActionEnv(t, imapAccount("me@example.com"))
	res := a.exec(userA, mailapi.Command{ID: "u", Type: "command.restore", CommandID: "never"})
	if res[0].OK {
		t.Fatal("restoring an unknown command succeeded")
	}
}

func TestRestoreGmailLabels(t *testing.T) {
	for name, kind := range map[string]string{"archive": "thread.archive", "trash": "thread.trash"} {
		t.Run(name, func(t *testing.T) {
			acct := gmailAccount("me@gmail.com")
			acct.AddFolder("Label_1", "Work", provider.RoleCustom)
			a := newActionEnv(t, acct, in("INBOX", msg("a@x", "Hi", addr("Alice", "alice@acme.com"), time.Now().Add(-time.Hour))))
			ref, _ := acct.Find("a@x")
			acct.Update(ref, func(m *provider.Message) { m.FolderRemoteIDs = []string{"INBOX", "Label_1"} })
			a.sync(a.mbx.ID)
			id := a.do(mailapi.Command{Type: kind, ThreadIDs: []string{a.thread("a@x")}})
			a.restore(id)
			got := labelsOf(t, acct, "a@x")
			if len(got) != 2 || !contains(got, "INBOX") || !contains(got, "Label_1") {
				t.Errorf("labels after undo: %v", got)
			}
		})
	}
}

// Clients without command.restore undo with plain commands.
func TestOldClientUndoOfDelete(t *testing.T) {
	t.Run("own replies come back with moveToInbox", func(t *testing.T) {
		a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
		th := a.thread("new@x")
		a.do(mailapi.Command{Type: "thread.trash", ThreadIDs: []string{th}})
		a.do(mailapi.Command{Type: "thread.moveToInbox", ThreadIDs: []string{th}})
		wantFolders(t, a.acct, map[string]string{"new@x": "INBOX", "mine@x": "Sent"})
	})
	t.Run("an archived conversation comes back with archive", func(t *testing.T) {
		alice := addr("Alice", "alice@acme.com")
		a := newActionEnv(t, imapAccount("me@example.com"),
			in("Archive", msg("a@x", "Contract", alice, time.Now().Add(-48*time.Hour))),
			in("Sent", msg("s@x", "Re: Contract", addr("Me", "me@example.com"), time.Now().Add(-47*time.Hour), replyTo("a@x"))))
		th := a.thread("a@x")
		a.do(mailapi.Command{Type: "thread.trash", ThreadIDs: []string{th}})
		a.do(mailapi.Command{Type: "thread.archive", ThreadIDs: []string{th}})
		wantFolders(t, a.acct, map[string]string{"a@x": "Archive", "s@x": "Sent"})
	})
}

func TestThreadCommandsLeaveDeletedMail(t *testing.T) {
	cases := map[string]func(a *actionEnv, th string) mailapi.Command{
		"moveToInbox": func(_ *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.moveToInbox", ThreadIDs: []string{th}}
		},
		"move": func(a *actionEnv, th string) mailapi.Command {
			return mailapi.Command{Type: "thread.move", ThreadIDs: []string{th}, FolderID: FolderID(a.mbx.ID, "Projects")}
		},
	}
	for name, command := range cases {
		t.Run(name, func(t *testing.T) {
			a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
			th := a.thread("new@x")
			a.do(mailapi.Command{Type: "thread.archive", ThreadIDs: []string{th}})
			a.do(command(a, th))
			wantFolders(t, a.acct, map[string]string{"old@x": "Trash"})
		})
	}
	t.Run("from the Trash view everything moves", func(t *testing.T) {
		a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
		a.do(mailapi.Command{Type: "thread.moveToInbox", ThreadIDs: []string{a.thread("new@x")}, View: "trash"})
		wantFolders(t, a.acct, map[string]string{"old@x": "INBOX"})
	})
	t.Run("a conversation wholly in Trash moves", func(t *testing.T) {
		a := newActionEnv(t, imapAccount("me@example.com"), in("Trash", msg("a@x", "Hi", addr("Alice", "alice@acme.com"), time.Now().Add(-time.Hour))))
		a.do(mailapi.Command{Type: "thread.moveToInbox", ThreadIDs: []string{a.thread("a@x")}})
		wantFolders(t, a.acct, map[string]string{"a@x": "INBOX"})
	})
}

func TestSnoozeWakeMovesOnlyTheNewestReceived(t *testing.T) {
	a := newActionEnv(t, projectsAccount(), conversation(time.Now().Add(-48*time.Hour))...)
	th := a.thread("new@x")
	a.do(mailapi.Command{Type: "thread.archive", ThreadIDs: []string{th}})
	until := store_fmt(a.clock.now().Add(time.Hour))
	a.do(mailapi.Command{Type: "thread.snooze", ThreadIDs: []string{th}, Until: &until})
	a.clock.advance(2 * time.Hour)
	a.s.runDueTimers(a.ctx)
	a.sync(a.mbx.ID)
	wantFolders(t, a.acct, map[string]string{"old@x": "Trash", "filed@x": "Projects", "mine@x": "Sent", "new@x": "INBOX"})
}

func TestMoveOutOfGmailTrashAndSpam(t *testing.T) {
	for _, from := range []string{"INBOX", "TRASH", "SPAM"} {
		t.Run(from, func(t *testing.T) {
			acct := gmailAccount("me@gmail.com")
			acct.AddFolder("Label_1", "Projects", provider.RoleCustom)
			a := newActionEnv(t, acct, in(from, msg("a@x", "Invoice", addr("Alice", "alice@acme.com"), time.Now().Add(-time.Hour))))
			a.do(mailapi.Command{Type: "thread.move", ThreadIDs: []string{a.thread("a@x")}, FolderID: FolderID(a.mbx.ID, "Label_1")})
			if got := labelsOf(t, acct, "a@x"); contains(got, from) || !contains(got, "Label_1") {
				t.Errorf("labels after the move: %v", got)
			}
			if m := a.msgByHeader(userA, "a@x"); len(m.FolderIDs) != 1 {
				t.Errorf("local folders: %v", m.FolderIDs)
			}
		})
	}
}

func TestDeleteForeverKeepsTheNewReply(t *testing.T) {
	alice := addr("Alice", "alice@acme.com")
	a := newActionEnv(t, imapAccount("me@example.com"),
		in("Trash", msg("a@x", "Lunch", alice, time.Now().Add(-48*time.Hour))),
		in("INBOX", msg("b@x", "Re: Lunch", alice, time.Now().Add(-time.Hour), replyTo("a@x"))))
	a.do(mailapi.Command{Type: "thread.delete", ThreadIDs: []string{a.thread("a@x")}})
	wantFolders(t, a.acct, map[string]string{"a@x": "<gone>", "b@x": "INBOX"})
}

// ─── one Message-ID, several mails ───

func shown(a *actionEnv) (n int) {
	for _, th := range a.threads(userA, "inbox") {
		n += len(a.detail(userA, th.ID).Messages)
	}
	return n
}

func TestReusedMessageIDShowsEveryMail(t *testing.T) {
	shop := addr("Shop", "shop@example.com")
	base := time.Now().Add(-48 * time.Hour)
	a := newActionEnv(t, imapAccount("me@example.com"),
		in("INBOX", msg("form@web", "Order #1001 from Ann", shop, base)),
		in("INBOX", msg("form@web", "Order #1002 from Ben", shop, base.Add(time.Hour))),
		in("INBOX", msg("form@web", "Order #1002 from Ben", shop, base.Add(5*time.Hour))))
	if n := shown(a); n != 3 {
		t.Fatalf("3 mails on the server, %d shown", n)
	}
	if ths := a.threads(userA, "inbox"); ths[0].MessageCount != 3 {
		t.Errorf("message count %d", ths[0].MessageCount)
	}

	// New mail with a reused id is announced.
	a.notes.take()
	a.acct.Deliver("INBOX", msg("form@web", "Order #1003 from Cem", shop, a.clock.now()))
	a.sync(a.mbx.ID)
	if n := len(a.notes.take()); n != 1 {
		t.Errorf("%d notifications for the new mail", n)
	}
}

func TestCopiesStayOneThroughRewrites(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	me := addr("Me", "me@example.com")
	list := addr("Me via Team", "team@lists.example.com")
	a := newActionEnv(t, imapAccount("me@example.com"),
		in("Sent", msg("p@x", "Friday", me, at)),
		in("INBOX", msg("p@x", "[team] Friday", list, at.Add(time.Minute), func(m *provider.Message) {
			m.Headers = map[string][]string{"List-Id": {"<team.lists.example.com>"}}
		})))
	if n := shown(a); n != 1 {
		t.Fatalf("the Sent copy and the list's copy show as %d messages", n)
	}
}

func TestSameMail(t *testing.T) {
	row := func(from, name, subject, date, list string) *msgRow {
		return &msgRow{FromEmail: from, FromName: name, Subject: subject, Date: date, ListID: list}
	}
	base := row("a@x.com", "Ann", "Plan", "2026-01-05T10:00:00.000Z", "")
	for _, c := range []struct {
		b    *msgRow
		want bool
	}{
		{row("a@x.com", "Ann", "Re: plan", "2026-01-05T10:02:00.000Z", ""), true},
		{row("a@x.com", "Ann", "EXTERNAL: Plan", "2026-01-05T10:00:00.000Z", ""), true},
		{row("a@x.com", "Ann", "[team] Plan", "2026-01-05T10:00:00.000Z", ""), true},
		{row("list@x.com", "Ann via Team", "Plan", "2026-01-05T10:00:00.000Z", "team"), true},
		{row("b@x.com", "Bo", "Plan", "2026-01-05T10:00:00.000Z", ""), false},
		{row("a@x.com", "Ann", "My Plan", "2026-01-05T10:00:00.000Z", ""), false},
		{row("a@x.com", "Ann", "Plan", "2026-01-05T11:00:00.000Z", ""), false},
	} {
		if got := sameMail(base, c.b); got != c.want {
			t.Errorf("sameMail(%q from %s at %s) = %v", c.b.Subject, c.b.FromEmail, c.b.Date, got)
		}
	}
}

// Conversations stored while the Message-ID alone made copies are counted
// again, once.
func TestHealCopies(t *testing.T) {
	shop := addr("Shop", "shop@example.com")
	base := time.Now().Add(-48 * time.Hour)
	a := newActionEnv(t, imapAccount("me@example.com"),
		in("INBOX", msg("form@web", "Order #1001", shop, base)),
		in("INBOX", msg("form@web", "Order #1002", shop, base.Add(time.Hour))))
	if _, err := a.d.Store.W.Exec(`UPDATE mail_threads SET message_count = 1`); err != nil {
		t.Fatal(err)
	}
	if err := a.s.healCopies(a.ctx); err != nil {
		t.Fatal(err)
	}
	if th := a.threads(userA, "inbox")[0]; th.MessageCount != 2 {
		t.Errorf("message count %d after healing", th.MessageCount)
	}
}

// ─── the queue ───

func seenAtServer(a *actionEnv, messageID string) bool {
	ref, _ := a.acct.Find(messageID)
	m, _ := a.acct.Message(ref)
	return m.Seen
}

func twoMails(t *testing.T) *actionEnv {
	return newActionEnv(t, imapAccount("me@example.com"),
		in("INBOX", msg("a@x", "First", addr("Alice", "alice@acme.com"), time.Now().Add(-48*time.Hour))),
		in("INBOX", msg("b@x", "Second", addr("Bob", "bob@acme.com"), time.Now().Add(-47*time.Hour))))
}

func TestRefusedOperationHoldsOnlyItsMessages(t *testing.T) {
	a := twoMails(t)
	refuse := true
	a.acct.ApplyErr = func(op provider.Operation) error {
		if refuse && op.Kind == provider.OpArchive {
			return &provider.RefusedError{Err: errors.New("imap: NO Move failed")}
		}
		return nil
	}
	first, second := a.thread("a@x"), a.thread("b@x")
	a.mustOK(a.exec(userA, mailapi.Command{ID: "1", Type: "thread.archive", ThreadIDs: []string{first}},
		mailapi.Command{ID: "2", Type: "thread.markRead", ThreadIDs: []string{second}, Read: mailapi.Bool(true)},
		mailapi.Command{ID: "3", Type: "thread.markRead", ThreadIDs: []string{first}, Read: mailapi.Bool(true)}))
	a.runOps(a.mbx.ID)
	if !seenAtServer(a, "b@x") {
		t.Fatal("the other message waited")
	}
	if seenAtServer(a, "a@x") {
		t.Fatal("order per message was not kept")
	}
	// It works on a later try: everything catches up.
	refuse = false
	a.clock.advance(2 * time.Minute)
	a.settle()
	if !seenAtServer(a, "a@x") || folderOf(a.acct, "a@x") != "Archive" {
		t.Errorf("after the retry: seen %v in %s", seenAtServer(a, "a@x"), folderOf(a.acct, "a@x"))
	}
}

func TestRefusedOperationIsUndoneAfterAnHour(t *testing.T) {
	a := twoMails(t)
	tries := 0
	var last time.Time
	a.acct.ApplyErr = func(op provider.Operation) error {
		tries, last = tries+1, a.clock.now()
		return &provider.RefusedError{Err: errors.New("imap: NO Move failed")}
	}
	start := a.clock.now()
	a.notes.take()
	a.mustOK(a.exec(userA, mailapi.Command{ID: "1", Type: "thread.archive", ThreadIDs: []string{a.thread("a@x")}}))
	for i := 0; i < 90 && (tries == 0 || a.opCount(a.mbx.ID) > 0); i++ {
		a.runOps(a.mbx.ID)
		a.clock.advance(time.Minute)
	}
	if a.opCount(a.mbx.ID) != 0 || tries != len(refusalDelays)+1 {
		t.Fatalf("%d ops left after %d tries", a.opCount(a.mbx.ID), tries)
	}
	if d := last.Sub(start); d < refusalPatience || d > 75*time.Minute {
		t.Errorf("given up after %v", d)
	}
	if m := a.msgByHeader(userA, "a@x"); !m.InInbox {
		t.Error("not back in the Inbox")
	}
	notes := a.notes.take()
	if len(notes) != 1 || !strings.Contains(notes[0].Subject, "kept refusing archiving") {
		t.Errorf("notifications: %+v", notes)
	}
}

// An outage holds everything back, as before, and undoes nothing.
func TestOutageHoldsTheQueue(t *testing.T) {
	a := twoMails(t)
	a.acct.ApplyErr = func(provider.Operation) error { return errors.New("dial tcp: connection refused") }
	a.mustOK(a.exec(userA, mailapi.Command{ID: "1", Type: "thread.archive", ThreadIDs: []string{a.thread("a@x")}},
		mailapi.Command{ID: "2", Type: "thread.markRead", ThreadIDs: []string{a.thread("b@x")}, Read: mailapi.Bool(true)}))
	for i := 0; i < 5; i++ {
		a.runOps(a.mbx.ID)
		a.clock.advance(time.Hour)
	}
	if a.opCount(a.mbx.ID) != 2 {
		t.Fatalf("ops left: %d", a.opCount(a.mbx.ID))
	}
	a.acct.ApplyErr = nil
	a.clock.advance(time.Hour)
	a.runOps(a.mbx.ID)
	if a.opCount(a.mbx.ID) != 0 || !seenAtServer(a, "b@x") {
		t.Errorf("after the outage: %d ops left", a.opCount(a.mbx.ID))
	}
}

func TestRepeatedOperationIsMarkedAsRetry(t *testing.T) {
	a := twoMails(t)
	var retries []bool
	a.acct.ApplyErr = func(op provider.Operation) error {
		retries = append(retries, op.Retry)
		if len(retries) == 1 {
			return errors.New("connection reset by peer")
		}
		return nil
	}
	a.mustOK(a.exec(userA, mailapi.Command{ID: "1", Type: "thread.archive", ThreadIDs: []string{a.thread("a@x")}}))
	a.runOps(a.mbx.ID)
	a.clock.advance(time.Hour)
	a.runOps(a.mbx.ID)
	if len(retries) != 2 || retries[0] || !retries[1] {
		t.Errorf("Retry flags: %v", retries)
	}
}

// ─── into another mailbox ───

type moveEnv struct {
	*testEnv
	from, to   *fakeprovider.Account
	fromM, toM *mailboxRow
}

func newMoveEnv(t *testing.T, n int) *moveEnv {
	t.Helper()
	from, to := imapAccount("me@example.com"), imapAccount("other@example.com")
	e := newTestEnv(t, from, to)
	for i := 0; i < n; i++ {
		from.Deliver("INBOX", msg("m"+itoa(i)+"@x", "Mail "+itoa(i), addr("Alice", "alice@acme.com"), e.clock.now().Add(-time.Duration(i+1)*time.Hour)))
		r, _ := from.Find("m" + itoa(i) + "@x")
		from.SetRaw("m"+itoa(i)+"@x", []byte("Message-ID: <m"+itoa(i)+"@x>\r\nSubject: Mail "+itoa(i)+"\r\n\r\nx\r\n"))
		_ = r
	}
	m := &moveEnv{testEnv: e, from: from, to: to, fromM: e.addMailbox(userA, from), toM: e.addMailbox(userA, to)}
	e.sync(m.fromM.ID)
	e.sync(m.toM.ID)
	return m
}

func (m *moveEnv) move(n int) {
	m.t.(*testing.T).Helper()
	var threads []string
	for i := 0; i < n; i++ {
		threads = append(threads, m.msgByHeader(userA, "m"+itoa(i)+"@x").ThreadID)
	}
	m.mustOK(m.exec(userA, mailapi.Command{ID: "mv", Type: "thread.move", ThreadIDs: threads, FolderID: FolderID(m.toM.ID, "Archive")}))
	m.s.bgWG.Wait()
}

func (m *moveEnv) later(d time.Duration) {
	m.clock.advance(d)
	m.s.runMoves(m.ctx)
	m.sync(m.fromM.ID)
}

func (m *moveEnv) queued() (n int) {
	if err := m.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_moves`).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

func TestMoveAcrossRetries(t *testing.T) {
	m := newMoveEnv(t, 1)
	m.from.FetchErr = errors.New("connection reset by peer")
	m.move(1)
	if m.queued() != 1 || folderOf(m.from, "m0@x") != "INBOX" {
		t.Fatalf("queued %d, original in %s", m.queued(), folderOf(m.from, "m0@x"))
	}
	m.from.FetchErr = nil
	m.later(time.Hour)
	if m.queued() != 0 || len(m.to.Imports) != 1 || folderOf(m.from, "m0@x") != "Trash" {
		t.Fatalf("queued %d, imports %d, original in %s", m.queued(), len(m.to.Imports), folderOf(m.from, "m0@x"))
	}
}

func TestMoveAcrossReportsOnceWhatStayed(t *testing.T) {
	m := newMoveEnv(t, 3)
	m.from.FetchErr = &provider.PermanentError{Err: errors.New("message too large")}
	m.notes.take()
	m.move(3)
	notes := m.notes.take()
	if len(notes) != 1 || notes[0].Subject != "3 conversations could not be moved to Archive (other@example.com). They are still in me@example.com." {
		t.Fatalf("notifications: %+v", notes)
	}
	if m.queued() != 0 || folderOf(m.from, "m0@x") != "INBOX" {
		t.Errorf("queued %d, original in %s", m.queued(), folderOf(m.from, "m0@x"))
	}
}

// The copy arrived but the answer was lost (or the Hub stopped): it is not
// stored a second time.
func TestMoveAcrossLooksBeforeCopyingAgain(t *testing.T) {
	m := newMoveEnv(t, 1)
	m.from.FetchErr = errors.New("connection reset by peer")
	m.move(1)
	m.from.FetchErr = nil
	// As if the first attempt had stored the copy before it failed.
	raw := []byte("Message-ID: <m0@x>\r\nSubject: Mail 0\r\n\r\nx\r\n")
	m.to.Deliver("Archive", provider.Message{MessageID: "m0@x", Raw: raw})
	m.to.SetRaw("m0@x", raw)
	if _, err := m.d.Store.W.Exec(`UPDATE mail_moves SET started_at = '2026-01-01T00:00:00.000Z'`); err != nil {
		t.Fatal(err)
	}
	m.later(time.Hour)
	if len(m.to.Imports) != 0 {
		t.Errorf("copied again: %d imports", len(m.to.Imports))
	}
	if m.queued() != 0 || folderOf(m.from, "m0@x") != "Trash" {
		t.Errorf("queued %d, original in %s", m.queued(), folderOf(m.from, "m0@x"))
	}
}
