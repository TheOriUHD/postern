package mail

import (
	"errors"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

type changeRow = changelog.Change

func bp(b bool) *bool     { return &b }
func sp(s string) *string { return &s }
func cmdMsgRead(id string, read bool, ids ...string) mailapi.Command {
	return mailapi.Command{ID: id, Type: "message.markRead", MessageIDs: ids, Read: bp(read)}
}
func cmdPin(id string, pinned bool, ids ...string) mailapi.Command {
	return mailapi.Command{ID: id, Type: "thread.pin", ThreadIDs: ids, Pinned: bp(pinned)}
}
func tcmd(id, typ string, threads ...string) mailapi.Command {
	return mailapi.Command{ID: id, Type: typ, ThreadIDs: threads}
}

// cmdFixture: one mailbox with a two-message thread in the inbox.
type cmdFixture struct {
	e      *testEnv
	acct   *fakeprovider.Account
	mbx    *mailboxRow
	thread string
}

func newCmdFixture(t *testing.T, acct *fakeprovider.Account) *cmdFixture {
	e := newTestEnv(t, acct)
	inbox := "INBOX"
	at := e.clock.now().Add(-2 * time.Hour)
	acct.Deliver(inbox, msg("t1@x", "Topic", addr("Ann", "ann@x.com"), at))
	acct.Deliver(inbox, msg("t2@x", "Re: Topic", addr("Ben", "ben@x.com"), at.Add(time.Minute), replyTo("t1@x")))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	th := e.threads(userA, "inbox")
	if len(th) != 1 {
		t.Fatalf("fixture threads: %d", len(th))
	}
	return &cmdFixture{e: e, acct: acct, mbx: mbx, thread: th[0].ID}
}

func lastOp(t *testing.T, a *fakeprovider.Account) provider.Operation {
	t.Helper()
	ops := a.Ops()
	if len(ops) == 0 {
		t.Fatal("no provider operation applied")
	}
	return ops[len(ops)-1]
}

func TestCommandsIMAP(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e, acct := f.e, f.acct

	// markRead: local state + change log immediately, provider op in the background.
	h := e.head()
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c1", Type: "thread.markRead", ThreadIDs: []string{f.thread}, Read: bp(true)}))
	if th := e.threads(userA, "inbox")[0]; th.UnreadCount != 0 {
		t.Fatalf("unread after markRead = %d", th.UnreadCount)
	}
	cs := e.changesSince(userA, h)
	if countEntity(cs, entThread, "upsert") != 1 || countEntity(cs, entMessage, "upsert") != 2 {
		t.Fatalf("changes: %v", cs)
	}
	if e.opCount(f.mbx.ID) != 1 {
		t.Fatal("op not queued")
	}
	e.runOps(f.mbx.ID)
	op := lastOp(t, acct)
	if op.Kind != provider.OpSetSeen || !op.Value || len(op.Refs) != 2 || op.Refs[0].FolderRemoteID != "INBOX" {
		t.Fatalf("op = %+v", op)
	}
	if e.opCount(f.mbx.ID) != 0 {
		t.Fatal("op not removed")
	}
	// Idempotent by command id.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c1", Type: "thread.markRead", ThreadIDs: []string{f.thread}, Read: bp(false)}))
	if e.opCount(f.mbx.ID) != 0 || e.threads(userA, "inbox")[0].UnreadCount != 0 {
		t.Fatal("replayed command was applied again")
	}

	// flag → latest message only.
	acct.ClearOps()
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c2", Type: "thread.flag", ThreadIDs: []string{f.thread}, Flagged: bp(true)}))
	e.runOps(f.mbx.ID)
	op = lastOp(t, acct)
	if op.Kind != provider.OpSetFlagged || len(op.Refs) != 1 {
		t.Fatalf("flag op = %+v", op)
	}
	if m := e.msgByHeader(userA, "t2@x"); !m.Flagged {
		t.Fatal("latest message not flagged")
	}

	// archive (IMAP move): local move, op, then the next sync reconciles the new UID.
	ids := map[string]string{"t1@x": e.msgByHeader(userA, "t1@x").ID, "t2@x": e.msgByHeader(userA, "t2@x").ID}
	e.mustOK(e.exec(userA, tcmd("c3", "thread.archive", f.thread)))
	if len(e.threads(userA, "inbox")) != 0 || len(e.threads(userA, "archive")) != 1 {
		t.Fatal("archive not applied locally")
	}
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpArchive || len(op.Refs) != 2 {
		t.Fatalf("archive op = %+v", op)
	}
	if !e.msgByHeader(userA, "t1@x").Stale {
		t.Fatal("moved message should await reconciliation")
	}
	e.sync(f.mbx.ID)
	for h, id := range ids {
		m := e.msgByHeader(userA, h)
		if m.ID != id || m.Stale || !m.InArchive || m.FolderRemoteID != "Archive" {
			t.Fatalf("after reconcile %s: %+v", h, m)
		}
	}
	if len(e.threads(userA, "archive")) != 1 || len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("views after reconcile")
	}

	// moveToInbox.
	e.mustOK(e.exec(userA, tcmd("c4", "thread.moveToInbox", f.thread)))
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpMoveToInbox {
		t.Fatalf("op = %+v", op)
	}
	e.sync(f.mbx.ID)
	if len(e.threads(userA, "inbox")) != 1 {
		t.Fatal("not back in inbox")
	}

	// tag → IMAP keyword $MC_<slug>.
	tag := createTag(t, e, "Client Work")
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c5", Type: "thread.tag", ThreadIDs: []string{f.thread}, TagID: tag, Add: bp(true)}))
	if th := e.threads(userA, "inbox")[0]; !contains(th.TagIDs, tag) {
		t.Fatalf("tag not applied locally: %+v", th.TagIDs)
	}
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpAddKeyword || op.Keyword != "$MC_client-work" {
		t.Fatalf("tag op = %+v", op)
	}
	e.sync(f.mbx.ID) // the keyword comes back from the server and maps to the same tag
	if th := e.threads(userA, "inbox")[0]; len(th.TagIDs) != 1 || th.TagIDs[0] != tag {
		t.Fatalf("tags after sync = %v", th.TagIDs)
	}
	if got := e.threads(userA, "tag:"+tag); len(got) != 1 {
		t.Fatal("tag view empty")
	}

	// move to a custom folder.
	acct.AddFolder("Clients", "Clients", provider.RoleCustom)
	e.sync(f.mbx.ID)
	var clients string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE remote_id = 'Clients'`).Scan(&clients)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c6", Type: "thread.move", ThreadIDs: []string{f.thread}, FolderID: clients}))
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpMove || op.TargetFolderRemoteID != "Clients" {
		t.Fatalf("move op = %+v", op)
	}
	e.sync(f.mbx.ID)
	if got := e.threads(userA, "folder:"+clients); len(got) != 1 {
		t.Fatal("folder view empty after move")
	}

	// spam / not spam.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c7", Type: "thread.spam", ThreadIDs: []string{f.thread}, Spam: bp(true)}))
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpSpam {
		t.Fatalf("spam op = %+v", op)
	}
	if len(e.threads(userA, "spam")) != 1 {
		t.Fatal("spam view empty")
	}
	e.sync(f.mbx.ID)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "c8", Type: "thread.spam", ThreadIDs: []string{f.thread}, Spam: bp(false)}))
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpNotSpam {
		t.Fatalf("not spam op = %+v", op)
	}
	e.sync(f.mbx.ID)

	// delete is only allowed from trash/spam.
	res := e.exec(userA, tcmd("c9", "thread.delete", f.thread))
	if res[0].OK || res[0].Error.Code != "invalid_request" {
		t.Fatalf("delete outside trash: %+v", res[0])
	}
	e.mustOK(e.exec(userA, tcmd("c10", "thread.trash", f.thread)))
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpTrash {
		t.Fatalf("trash op = %+v", op)
	}
	e.sync(f.mbx.ID)
	if len(e.threads(userA, "trash")) != 1 {
		t.Fatal("trash view empty")
	}
	h = e.head()
	e.mustOK(e.exec(userA, tcmd("c11", "thread.delete", f.thread)))
	if len(e.threads(userA, "trash")) != 0 {
		t.Fatal("deleted thread still visible")
	}
	e.runOps(f.mbx.ID)
	if op = lastOp(t, acct); op.Kind != provider.OpDelete || len(op.Refs) != 2 {
		t.Fatalf("delete op = %+v", op)
	}
	if acct.Count() != 0 || e.msgByHeader(userA, "t1@x") != nil {
		t.Fatal("messages not deleted")
	}
	if countEntity(e.changesSince(userA, h), entThread, "delete") == 0 {
		t.Fatal("thread delete not emitted")
	}
}

func createTag(t *testing.T, e *testEnv, name string) string {
	t.Helper()
	var tg Tag
	resp, b := e.do("POST", "/api/v1/tags", userA, map[string]string{"name": name, "color": "#ff0000"})
	if resp.StatusCode != 200 {
		t.Fatalf("create tag: %d %s", resp.StatusCode, b)
	}
	if err := jsonUnmarshal(b, &tg); err != nil {
		t.Fatal(err)
	}
	return tg.ID
}

func TestCommandsGmailLabels(t *testing.T) {
	f := newCmdFixture(t, gmailAccount("me@gmail.com"))
	e, acct := f.e, f.acct

	e.mustOK(e.exec(userA, tcmd("g1", "thread.archive", f.thread)))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpArchive || op.Refs[0].FolderRemoteID != "" {
		t.Fatalf("archive op = %+v", op)
	}
	m := e.msgByHeader(userA, "t1@x")
	if m.InInbox || !m.InArchive || m.Stale {
		t.Fatalf("labels archive: %+v", m)
	}
	e.sync(f.mbx.ID)
	if len(e.threads(userA, "archive")) != 1 {
		t.Fatal("archive view")
	}

	// tag → Gmail label created on demand.
	tag := createTag(t, e, "Receipts")
	e.mustOK(e.exec(userA, mailapi.Command{ID: "g2", Type: "thread.tag", ThreadIDs: []string{f.thread}, TagID: tag, Add: bp(true)}))
	e.runOps(f.mbx.ID)
	if len(acct.Created) != 1 || acct.Created[0].Name != "Receipts" {
		t.Fatalf("label not created: %+v", acct.Created)
	}
	if op := lastOp(t, acct); op.Kind != provider.OpAddLabel || op.TargetFolderRemoteID != "Label_Receipts" {
		t.Fatalf("label op = %+v", op)
	}
	e.sync(f.mbx.ID)
	if th := e.threads(userA, "tag:"+tag); len(th) != 1 || !contains(th[0].TagIDs, tag) {
		t.Fatalf("tag after sync: %s", jsonOf(th))
	}
	// Removing the tag removes the label.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "g3", Type: "thread.tag", ThreadIDs: []string{f.thread}, TagID: tag, Add: bp(false)}))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpRemoveLabel {
		t.Fatalf("untag op = %+v", op)
	}
	if len(acct.Created) != 1 {
		t.Fatal("label created twice")
	}
}

func TestCommandRevertOnPermanentError(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e, acct := f.e, f.acct
	acct.ApplyErr = func(op provider.Operation) error {
		return &provider.PermanentError{Err: errors.New("message vanished")}
	}
	e.mustOK(e.exec(userA, tcmd("r1", "thread.archive", f.thread)))
	if len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("optimistic archive missing")
	}
	h := e.head()
	e.runOps(f.mbx.ID)
	if got := e.threads(userA, "inbox"); len(got) != 1 {
		t.Fatal("archive not reverted")
	}
	if m := e.msgByHeader(userA, "t1@x"); !m.InInbox || m.InArchive || m.Stale {
		t.Fatalf("reverted message: %+v", m)
	}
	if countEntity(e.changesSince(userA, h), entThread, "upsert") == 0 {
		t.Fatal("corrected state not emitted")
	}
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifySystem || !strings.Contains(notes[0].Subject, "archiving") {
		t.Fatalf("notification: %+v", notes)
	}
	if e.opCount(f.mbx.ID) != 0 {
		t.Fatal("op not removed")
	}

	// Transient errors are retried later (op stays queued with a delay).
	acct.ApplyErr = func(op provider.Operation) error { return errors.New("timeout") }
	e.mustOK(e.exec(userA, mailapi.Command{ID: "r2", Type: "thread.markRead", ThreadIDs: []string{f.thread}, Read: bp(true)}))
	e.runOps(f.mbx.ID)
	if e.opCount(f.mbx.ID) != 1 {
		t.Fatal("transient failure should keep the op")
	}
	// A sync while the op is pending must not undo the optimistic change.
	e.sync(f.mbx.ID)
	if e.threads(userA, "inbox")[0].UnreadCount != 0 {
		t.Fatal("sync overwrote pending optimistic state")
	}
	acct.ApplyErr = nil
	e.clock.advance(time.Hour)
	e.runOps(f.mbx.ID)
	if e.opCount(f.mbx.ID) != 0 {
		t.Fatal("op not retried")
	}
}

func TestHubSideThreadState(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	e.mustOK(e.exec(userA, cmdPin("h1", true, f.thread)))
	if th := e.threads(userA, "inbox")[0]; !th.Pinned {
		t.Fatal("not pinned")
	}
	until := store_fmt(e.clock.now().Add(2 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "h2", Type: "thread.snooze", ThreadIDs: []string{f.thread}, Until: &until}))
	if len(e.threads(userA, "inbox")) != 0 || len(e.threads(userA, "snoozed")) != 1 {
		t.Fatal("snooze views")
	}
	if len(f.acct.Ops()) != 0 || e.opCount(f.mbx.ID) != 0 {
		t.Fatal("snooze must not touch the provider")
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "h3", Type: "thread.snooze", ThreadIDs: []string{f.thread}, Until: nil}))
	if len(e.threads(userA, "inbox")) != 1 {
		t.Fatal("unsnooze")
	}
	at := store_fmt(e.clock.now().Add(24 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "h4", Type: "thread.followUp", ThreadIDs: []string{f.thread}, At: &at}))
	if got := e.threads(userA, "followups"); len(got) != 1 || got[0].FollowUpAt != at {
		t.Fatalf("followups = %s", jsonOf(got))
	}
	// Mute archives the conversation.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "h5", Type: "thread.mute", ThreadIDs: []string{f.thread}, Muted: bp(true)}))
	if len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("mute should archive")
	}
	e.runOps(f.mbx.ID)
	if op := lastOp(t, f.acct); op.Kind != provider.OpArchive {
		t.Fatalf("mute op %+v", op)
	}
	// Errors.
	res := e.exec(userA, tcmd("h6", "thread.archive", "thr_nope"), mailapi.Command{ID: "h7", Type: "thread.pin", ThreadIDs: []string{f.thread}},
		mailapi.Command{ID: "h8", Type: "nope.nope"}, mailapi.Command{Type: "thread.archive"})
	codes := []string{res[0].Error.Code, res[1].Error.Code, res[2].Error.Code, res[3].Error.Code}
	if strings.Join(codes, ",") != "not_found,invalid_request,invalid_request,invalid_request" {
		t.Fatalf("codes = %v", codes)
	}
	// Another user's thread is not found.
	if r := e.exec(userB, cmdPin("x1", true, f.thread)); r[0].OK || r[0].Error.Code != "not_found" {
		t.Fatalf("cross-user: %+v", r[0])
	}
}

func TestMessageFolderAndSenderCommands(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e, acct := f.e, f.acct
	m1 := e.msgByHeader(userA, "t1@x")

	e.mustOK(e.exec(userA, mailapi.Command{ID: "m1", Type: "message.flag", MessageIDs: []string{m1.ID}, Flagged: bp(true)}))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpSetFlagged || len(op.Refs) != 1 {
		t.Fatalf("message.flag op %+v", op)
	}
	var inbox string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE remote_id = 'INBOX'`).Scan(&inbox)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m2", Type: "folder.markAllRead", FolderID: inbox}))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpSetSeen || len(op.Refs) != 2 {
		t.Fatalf("markAllRead op %+v", op)
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m3", Type: "message.trash", MessageIDs: []string{m1.ID}}))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpTrash || len(op.Refs) != 1 {
		t.Fatalf("message.trash op %+v", op)
	}

	// Senders.
	res := e.exec(userA, mailapi.Command{ID: "s1", Type: "sender.vip", Email: "Ben@X.com", VIP: bp(true)})
	e.mustOK(res)
	if c, ok := res[0].Data.(*Contact); !ok || !c.VIP {
		t.Fatalf("vip data %+v", res[0].Data)
	}
	if th := e.threads(userA, "inbox"); len(th) != 1 || !th[0].IsVIP {
		t.Fatalf("thread VIP: %s", jsonOf(th))
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s2", Type: "sender.allowImages", Email: "ann@x.com", Allow: bp(true)}))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s3", Type: "sender.block", Email: "spammer@bad.com", Blocked: bp(true)}))
	// Future mail from a blocked sender goes to spam.
	acct.Deliver("INBOX", msg("sp1@x", "Buy now", addr("Spam", "spammer@bad.com"), e.clock.now()))
	e.sync(f.mbx.ID)
	sm := e.msgByHeader(userA, "sp1@x")
	if !sm.InSpam || sm.InInbox {
		t.Fatalf("blocked sender mail: %+v", sm)
	}
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpSpam {
		t.Fatalf("blocked op %+v", op)
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("blocked sender must not notify")
	}
	// Routed commands go to automation.
	res = e.exec(userA, mailapi.Command{ID: "u1", Type: "thread.unsubscribe", ThreadID: f.thread},
		mailapi.Command{ID: "u2", Type: "invite.respond", MessageID: m1.ID, Response: "accepted"})
	e.mustOK(res)
	if len(e.auto.handled) != 2 {
		t.Fatalf("automation handled %d", len(e.auto.handled))
	}
	// Bad input.
	if r := e.exec(userA, mailapi.Command{ID: "s4", Type: "sender.vip", Email: "nope", VIP: bp(true)}); r[0].OK {
		t.Fatal("invalid email accepted")
	}
}

func TestCrossMailboxMove(t *testing.T) {
	a, b := imapAccount("a@example.com"), imapAccount("b@example.com")
	e := newTestEnv(t, a, b)
	ma, mb := e.addMailbox(userA, a), e.addMailbox(userA, b)
	raw := []byte("Message-ID: <q1@x>\r\nFrom: X <x@x.com>\r\nSubject: Hi\r\n\r\nhello\r\n")
	a.Deliver("INBOX", msg("q1@x", "Hi", addr("X", "x@x.com"), e.clock.now().Add(-time.Hour), func(m *provider.Message) {
		m.Raw, m.Flagged = raw, true
	}))
	b.AddFolder("Other", "Other", provider.RoleCustom)
	e.sync(ma.ID)
	e.sync(mb.ID)
	th := e.threads(userA, "inbox")[0]
	var other string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND remote_id = 'Other'`, mb.ID).Scan(&other)
	res := e.exec(userA, mailapi.Command{ID: "x", Type: "thread.move", ThreadIDs: []string{th.ID}, FolderID: other})
	e.mustOK(res)
	e.s.bgWG.Wait()
	if len(b.Imports) != 1 || b.Imports[0].Folder != "Other" || !b.Imports[0].Opt.Flagged || !strings.Contains(string(b.Imports[0].Raw), "hello") {
		t.Fatalf("imports: %+v", b.Imports)
	}
	e.runOps(ma.ID)
	trashed := false
	for _, op := range a.Ops() {
		if op.Kind == provider.OpTrash {
			trashed = true
		}
	}
	if !trashed {
		t.Fatalf("original not trashed: %+v", a.Ops())
	}
}
