package mail

import (
	"testing"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// JMAP offers labels (mailboxes) and keywords: a tag is a keyword there, like
// on IMAP, not a mailbox per tag.
func TestTagsAreKeywordsOnJMAP(t *testing.T) {
	acct := imapAccount("me@fastmail.test")
	acct.Caps.Labels, acct.Caps.Keywords = true, true
	f := newCmdFixture(t, acct)
	e := f.e
	tag := createTag(t, e, "Client Work")
	e.mustOK(e.exec(userA, mailapi.Command{ID: "j1", Type: "thread.tag", ThreadIDs: []string{f.thread}, TagID: tag, Add: bp(true)}))
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpAddKeyword || op.Keyword != "$MC_client-work" {
		t.Fatalf("tag op = %+v", op)
	}
	if len(acct.Created) != 0 {
		t.Fatalf("a mailbox was created for the tag: %+v", acct.Created)
	}
}

func TestTagDeleteAndRenameReachTheProvider(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e, acct := f.e, f.acct
	tag := createTag(t, e, "Client Work")
	e.mustOK(e.exec(userA, mailapi.Command{ID: "t1", Type: "thread.tag", ThreadIDs: []string{f.thread}, TagID: tag, Add: bp(true)}))
	e.runOps(f.mbx.ID)
	e.sync(f.mbx.ID)

	// Outlook categories are the tag's name: a rename moves the messages
	// to the new category. (The fake IMAP account stands in for Graph here.)
	if _, err := e.d.Store.W.Exec(`UPDATE mail_tag_remotes SET remote = 'Client Work' WHERE tag_id = ?`, tag); err != nil {
		t.Fatal(err)
	}
	if resp, b := e.do("PATCH", "/api/v1/tags/"+tag, userA, map[string]string{"name": "Customers"}); resp.StatusCode != 200 {
		t.Fatalf("rename: %d %s", resp.StatusCode, b)
	}
	before := len(acct.Ops())
	e.runOps(f.mbx.ID)
	ops := acct.Ops()[before:]
	if len(ops) != 2 || ops[0].Kind != provider.OpRemoveKeyword || ops[0].Keyword != "Client Work" ||
		ops[1].Kind != provider.OpAddKeyword || ops[1].Keyword != "Customers" {
		t.Fatalf("rename ops = %+v", ops)
	}
	var remote string
	_ = e.d.Store.R.QueryRow(`SELECT remote FROM mail_tag_remotes WHERE tag_id = ?`, tag).Scan(&remote)
	if remote != "Customers" {
		t.Fatalf("remote after rename = %q", remote)
	}

	// Back to a $MC_ keyword; a rename leaves it alone (the slug is stable).
	if _, err := e.d.Store.W.Exec(`UPDATE mail_tag_remotes SET remote = '$MC_client-work' WHERE tag_id = ?`, tag); err != nil {
		t.Fatal(err)
	}
	e.do("PATCH", "/api/v1/tags/"+tag, userA, map[string]string{"name": "Clients"})
	before = len(acct.Ops())
	e.runOps(f.mbx.ID)
	if n := len(acct.Ops()) - before; n != 0 {
		t.Fatalf("a rename of a $MC_ tag sent %d ops", n)
	}

	// Deleting the tag takes the keyword off the messages, so the next sync
	// doesn't bring the tag back.
	if resp, _ := e.do("DELETE", "/api/v1/tags/"+tag, userA, nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	e.runOps(f.mbx.ID)
	if op := lastOp(t, acct); op.Kind != provider.OpRemoveKeyword || op.Keyword != "$MC_client-work" {
		t.Fatalf("delete op = %+v", op)
	}
	e.sync(f.mbx.ID)
	var n int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_tags WHERE user_id = ?`, userA).Scan(&n)
	if n != 0 {
		t.Fatalf("the deleted tag came back with the sync (%d tags)", n)
	}
}
