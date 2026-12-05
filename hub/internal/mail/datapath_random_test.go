package mail

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// TestDerivedDataUnderRandomWrites drives a mailbox through a long random
// mix of every kind of write the engine knows (new mail, replies that merge
// threads, removals that split them, remote flag changes and moves, folder
// resets, folder removal, local commands and their provider operations,
// snooze wake-ups, a second backfill-like resync) and, after every step,
// compares what migration 2300's triggers maintain (folder counters,
// mail_thread_labels) with a full recount. Any trigger gap shows up as drift.
func TestDerivedDataUnderRandomWrites(t *testing.T) {
	steps := 120
	if testing.Short() {
		steps = 40
	}
	for _, kind := range []string{"imap", "gmail"} {
		for _, seed := range []int64{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/seed%d", kind, seed), func(t *testing.T) {
				randomWrites(t, kind, seed, steps)
			})
		}
	}
}

func randomWrites(t *testing.T, kind string, seed int64, steps int) {
	rnd := rand.New(rand.NewSource(seed))
	var acct *fakeprovider.Account
	folders := []string{"INBOX", "Archive", "Trash", "Junk"}
	if kind == "imap" {
		acct = imapAccount("me@example.com")
		acct.AddFolder("Projects", "Projects", provider.RoleCustom)
		folders = append(folders, "Projects")
	} else {
		acct = gmailAccount("me@example.com")
		acct.AddFolder("Label_1", "Projects", provider.RoleCustom)
		folders = []string{"INBOX", "TRASH", "SPAM", "Label_1"}
	}
	e := newTestEnv(t, acct)
	e.s.noRecount = true // the triggers alone must keep the counters
	now := e.clock.now()

	var refs []provider.MessageRef
	headers := []string{}
	deliver := func(folder string) {
		n := len(headers)
		id := fmt.Sprintf("r%d@x", n)
		opts := []func(*provider.Message){func(m *provider.Message) { m.Seen = rnd.Intn(3) == 0 }}
		if n > 0 && rnd.Intn(2) == 0 {
			opts = append(opts, replyTo(headers[rnd.Intn(n)]))
		}
		refs = append(refs, acct.Deliver(folder, msg(id, fmt.Sprintf("Topic %d", rnd.Intn(8)), addr("A", fmt.Sprintf("a%d@x.com", rnd.Intn(5))),
			now.Add(time.Duration(-500+n)*time.Minute), opts...)))
		headers = append(headers, id)
	}
	for i := 0; i < 40; i++ {
		deliver(folders[rnd.Intn(2)])
	}
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	checkDerived(t, e, "after backfill")

	var tag Tag
	if r, b := e.do("POST", "/api/v1/tags", userA, map[string]any{"name": "Later"}); r.StatusCode != 200 || json.Unmarshal(b, &tag) != nil {
		t.Fatalf("create tag: %d %s", r.StatusCode, b)
	}
	localFolder := func() string {
		var fl struct{ Folders []Folder }
		e.getJSON("/api/v1/folders", userA, &fl)
		if len(fl.Folders) == 0 {
			return ""
		}
		return fl.Folders[rnd.Intn(len(fl.Folders))].ID
	}
	someThreads := func() []string {
		views := []string{"inbox", "all", "archive", "trash", "spam"}
		list := e.threads(userA, views[rnd.Intn(len(views))])
		if len(list) == 0 {
			return nil
		}
		var out []string
		for i := 0; i < 1+rnd.Intn(3); i++ {
			out = append(out, list[rnd.Intn(len(list))].ID)
		}
		return out
	}
	cmdN := 0
	command := func(c mailapi.Command) {
		cmdN++
		c.ID = fmt.Sprintf("c%d", cmdN)
		_ = e.exec(userA, c) // a command that does not apply is fine; drift is not
	}
	removedFolder := false
	for step := 0; step < steps; step++ {
		var what string
		switch r := rnd.Intn(20); {
		case r < 3:
			what = "deliver"
			deliver(folders[rnd.Intn(len(folders))])
			e.sync(mbx.ID)
		case r == 3:
			what = "remote flag"
			if len(refs) > 0 {
				acct.Update(refs[rnd.Intn(len(refs))], func(m *provider.Message) { m.Seen = !m.Seen; m.Draft = rnd.Intn(10) == 0 })
			}
			e.sync(mbx.ID)
		case r == 4:
			what = "remote remove"
			if len(refs) > 0 {
				acct.Remove(refs[rnd.Intn(len(refs))])
			}
			e.sync(mbx.ID)
		case r == 5:
			what = "remote move"
			if len(refs) > 0 {
				i := rnd.Intn(len(refs))
				refs[i] = acct.MoveTo(refs[i], folders[rnd.Intn(len(folders))])
			}
			e.sync(mbx.ID)
		case r == 6 && kind == "imap":
			what = "folder reset"
			acct.ResetFolder(folders[rnd.Intn(len(folders))])
			e.sync(mbx.ID)
		case r == 7 && !removedFolder && step > steps/2:
			what = "folder removed"
			acct.RemoveFolder(folders[len(folders)-1])
			removedFolder = true
			e.sync(mbx.ID)
		case r < 15:
			what = "command"
			ids := someThreads()
			switch rnd.Intn(9) {
			case 0:
				command(mailapi.Command{Type: "thread.markRead", ThreadIDs: ids, Read: bp(rnd.Intn(2) == 0)})
			case 1:
				command(mailapi.Command{Type: "thread.archive", ThreadIDs: ids})
			case 2:
				command(mailapi.Command{Type: "thread.trash", ThreadIDs: ids})
			case 3:
				command(mailapi.Command{Type: "thread.spam", ThreadIDs: ids, Spam: bp(rnd.Intn(2) == 0)})
			case 4:
				command(mailapi.Command{Type: "thread.delete", ThreadIDs: ids})
			case 5:
				command(mailapi.Command{Type: "thread.move", ThreadIDs: ids, FolderID: localFolder()})
			case 6:
				command(mailapi.Command{Type: "thread.tag", ThreadIDs: ids, TagID: tag.ID, Add: bp(rnd.Intn(2) == 0)})
			case 7:
				command(mailapi.Command{Type: "thread.moveToInbox", ThreadIDs: ids})
			case 8:
				command(mailapi.Command{Type: "thread.snooze", ThreadIDs: ids, Until: sp(store.FormatTime(e.clock.now().Add(time.Duration(1+rnd.Intn(90)) * time.Minute)))})
			}
		case r < 18:
			what = "provider operations"
			e.runOps(mbx.ID)
			e.sync(mbx.ID)
		default:
			what = "time passes"
			e.clock.advance(time.Duration(rnd.Intn(60)) * time.Minute)
			e.s.runDueTimers(e.ctx)
		}
		checkDerived(t, e, fmt.Sprintf("step %d (%s)", step, what))
		if t.Failed() {
			return
		}
	}
	// A full resync (re-reads everything; counters are recounted at its end
	// as self-repair, so check right before that, too).
	e.runOps(mbx.ID)
	e.sync(mbx.ID)
	checkDerived(t, e, "at the end")

	if r, b := e.do("DELETE", "/api/v1/mailboxes/"+mbx.ID, userA, nil); r.StatusCode >= 300 {
		t.Fatalf("delete mailbox: %d %s", r.StatusCode, b)
	}
	var left int
	_ = e.d.Store.R.QueryRow(`SELECT (SELECT COUNT(*) FROM mail_message_folders) + (SELECT COUNT(*) FROM mail_thread_labels)
		+ (SELECT COUNT(*) FROM mail_threads WHERE user_id = ? AND message_count > 0)`, userA).Scan(&left)
	if left != 0 {
		t.Fatalf("%d rows left after deleting the mailbox", left)
	}
}
