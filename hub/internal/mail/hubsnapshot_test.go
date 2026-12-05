package mail

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A device copies a mailbox's list from its Hub instead of listing it at the
// provider, and continues from the Hub's cursor.
func TestDeviceCopiesMailboxFromHub(t *testing.T) {
	acct := imapAccount("me@example.com")
	at := time.Now().UTC().Add(-48 * time.Hour)
	const n = 950 // several pages
	for i := 0; i < n; i++ {
		folder := "INBOX"
		if i%5 == 0 {
			folder = "Archive"
		}
		acct.Deliver(folder, msg(fmt.Sprintf("m%04d@x", i), fmt.Sprintf("Subject %d", i), addr("Ann", "ann@x.com"), at.Add(time.Duration(i)*time.Minute)))
	}
	hub := newTestEnv(t, acct)
	hm := hub.addMailbox(userA, acct)
	hub.sync(hm.ID)

	// Not for someone else, and only a finished copy.
	if resp, _ := hub.do("GET", "/api/v1/mailboxes/"+hm.ID+"/snapshot", userB, nil); resp.StatusCode != 404 {
		t.Fatalf("another user's mailbox: %d", resp.StatusCode)
	}

	c := newClientEnv(t, acct)
	c.ctl.hub = hub.testEnvPtr()
	c.mirrorMailbox(hm.api())
	listed := len(acct.SyncOpts)
	c.sync(hm.ID)

	pages := 0
	for _, call := range c.ctl.calls {
		if strings.Contains(call, "/snapshot?") {
			pages++
		}
	}
	if pages < 3 {
		t.Fatalf("snapshot pages requested: %d (%v)", pages, c.ctl.calls)
	}
	q := `SELECT id FROM mail_messages WHERE mailbox_id = ?`
	a, b := sortedIDs(hub.testEnvPtr(), q, hm.ID), sortedIDs(c.testEnv, q, hm.ID)
	if len(a) != n || jsonOf(a) != jsonOf(b) {
		t.Fatalf("device has %d messages, Hub %d", len(b), len(a))
	}
	// Thread ids are each engine's own; the grouping must be the same.
	q = `SELECT id FROM mail_threads WHERE user_id = ?`
	if a, b := sortedIDs(hub.testEnvPtr(), q, userA), sortedIDs(c.testEnv, q, userA); len(a) != len(b) || len(a) == 0 {
		t.Fatalf("thread counts differ: %d vs %d", len(a), len(b))
	}
	q = `SELECT message_id || ':' || folder_id FROM mail_message_folders WHERE message_id IN (SELECT id FROM mail_messages WHERE mailbox_id = ?)`
	if a, b := sortedIDs(hub.testEnvPtr(), q, hm.ID), sortedIDs(c.testEnv, q, hm.ID); jsonOf(a) != jsonOf(b) || len(a) != n {
		t.Fatalf("folder memberships differ: %d vs %d", len(a), len(b))
	}
	m, _ := c.s.loadMailbox(c.ctx, c.d.Store.R, "", hm.ID)
	if !m.BackfillDone || len(m.SyncState) == 0 {
		t.Fatalf("device mailbox after the copy: done=%v state=%d bytes", m.BackfillDone, len(m.SyncState))
	}
	// The provider was only asked for what changed since the Hub's cursor: one short round, not a listing in batches.
	if rounds := len(acct.SyncOpts) - listed; rounds > 2 {
		t.Fatalf("the device listed the mailbox at the provider anyway (%d sync rounds)", rounds)
	}

	// New mail after the copy arrives the normal way.
	acct.Deliver("INBOX", msg("new@x", "New", addr("Ben", "ben@x.com"), time.Now().UTC()))
	c.sync(hm.ID)
	if c.msgByHeader(userA, "new@x") == nil {
		t.Fatal("new mail after the copy is missing")
	}
}
