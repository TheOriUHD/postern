package mail

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/providers"
	"postern/hub/internal/providers/devmail"
)

// Backfill-done contract (CONTRACT.md "Mailbox.backfill"): once a mailbox
// reports backfill.done, every list the server answers for it is complete
// for the history it holds, the final list invalidation is already in the
// change feed (at a lower seq than the mailbox change that says done), and
// progress rose monotonically to 1 at that moment and not before.

// backfillEnv starts devmail with about perAccount messages per account and
// returns the environment (real IMAP adapter, real time).
func backfillEnv(t *testing.T, perAccount int) (*testEnv, map[string]any) {
	t.Helper()
	st := devmail.NewStore()
	devmail.Seed(st, devmail.SeedOptions{PerAccount: perAccount, FillDays: 365})
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	sln, ssrv, err := devmail.ServeSMTP(st, "127.0.0.1:0", devmail.SMTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ssrv.Close() })
	e := newTestEnv(t)
	e.s.providers = providers.Registry()
	e.clock.t = time.Now().UTC() // the adapter and devmail use real time
	ih, ip := splitHP(t, ln.Addr().String())
	sh, spt := splitHP(t, sln.Addr().String())
	body := map[string]any{"kind": "password", "email": devmail.DefaultAccounts[0], "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": ih, "port": ip, "security": "none"}, "smtp": map[string]any{"host": sh, "port": spt, "security": "none"}}
	return e, body
}

func (e *testEnv) addMailboxHTTP(body map[string]any) Mailbox {
	e.t.Helper()
	resp, b := e.do("POST", "/api/v1/mailboxes", userA, body)
	if resp.StatusCode != 200 {
		e.t.Fatalf("add mailbox: %d %s", resp.StatusCode, b)
	}
	var mbx Mailbox
	if err := json.Unmarshal(b, &mbx); err != nil {
		e.t.Fatal(err)
	}
	return mbx
}

// apiMailbox is what GET /api/v1/mailboxes answers for id.
func (e *testEnv) apiMailbox(id string) Mailbox {
	e.t.Helper()
	var out struct {
		Mailboxes []Mailbox `json:"mailboxes"`
	}
	if code := e.getJSON("/api/v1/mailboxes", userA, &out); code != 200 {
		e.t.Fatalf("mailboxes: %d", code)
	}
	for _, m := range out.Mailboxes {
		if m.ID == id {
			return m
		}
	}
	e.t.Fatalf("mailbox %s not listed", id)
	return Mailbox{}
}

// allLists reads every list (all pages) the server answers for the user:
// the system views and one per folder. Values are "id@sortKey" in order.
func (e *testEnv) allLists() map[string][]string {
	e.t.Helper()
	views := []string{"inbox", "all", "sent", "archive", "starred", "spam", "trash"}
	fids, err := queryStrings(e.ctx, e.d.Store.R, `SELECT id FROM mail_folders WHERE user_id = ? ORDER BY id`, userA)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range fids {
		views = append(views, "folder:"+f)
	}
	out := map[string][]string{}
	for _, v := range views {
		var rows []string
		cur := ""
		for {
			p, err := e.s.listThreads(e.ctx, userA, listQuery{View: v, Limit: 200, Cursor: cur})
			if err != nil {
				e.t.Fatalf("list %s: %v", v, err)
			}
			for _, t := range p.Threads {
				rows = append(rows, t.ID+"@"+t.SortKey)
			}
			if p.NextCursor == nil || *p.NextCursor == "" {
				break
			}
			cur = *p.NextCursor
		}
		out[v] = rows
	}
	return out
}

// backfillWatch follows one mailbox's backfill step by step and checks the
// contract after each step. It returns the lists as they were when done was
// first reported.
type backfillWatch struct {
	e        *testEnv
	id       string
	seq      int64 // change feed position already checked
	progress float64
	steps    int
	doneSeen bool
}

func (b *backfillWatch) check(where string) (done bool) {
	e, t := b.e, b.e.t
	t.Helper()
	m := e.apiMailbox(b.id)
	if m.Backfill.Progress < b.progress {
		t.Fatalf("%s: progress went back from %.3f to %.3f", where, b.progress, m.Backfill.Progress)
	}
	b.progress = m.Backfill.Progress
	if (m.Backfill.Progress >= 1) != m.Backfill.Done {
		t.Fatalf("%s: progress %.3f with done=%v", where, m.Backfill.Progress, m.Backfill.Done)
	}
	if m.Backfill.Done && m.Status == StatusBackfilling {
		t.Fatalf("%s: done while status %s", where, m.Status)
	}
	if !m.Backfill.Done && m.Status == StatusLive {
		t.Fatalf("%s: status live while the backfill is not done", where)
	}
	// Feed order: the first mailbox change that says done comes after the
	// last thread-list invalidation of this mailbox.
	lastInvalidate, doneAt := int64(0), int64(0)
	for _, c := range e.changesSince(userA, b.seq) {
		switch {
		case c.Entity == entInvalidate && c.ID == "threads" && strings.Contains(string(c.Data), b.id):
			lastInvalidate = c.Seq
		case c.Entity == entMailbox && c.ID == b.id && doneAt == 0:
			var mb Mailbox
			_ = json.Unmarshal(c.Data, &mb)
			if mb.Backfill.Done && !b.doneSeen {
				doneAt = c.Seq
			}
		}
		b.seq = c.Seq
	}
	if doneAt != 0 && (lastInvalidate == 0 || lastInvalidate > doneAt) {
		t.Fatalf("%s: done published at seq %d, the final list invalidation at %d", where, doneAt, lastInvalidate)
	}
	return m.Backfill.Done
}

// run steps the worker until the mailbox reports done and returns every
// list at that moment.
func (b *backfillWatch) run() map[string][]string {
	e, t := b.e, b.e.t
	t.Helper()
	w := e.s.getWorker(b.id, userA)
	for i := 0; i < 2000; i++ {
		more, err := w.step(e.ctx)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		b.steps++
		if b.check("step " + itoa(b.steps)) {
			b.doneSeen = true
			return e.allLists()
		}
		if !more {
			t.Fatalf("worker idle after step %d without done", b.steps)
		}
	}
	t.Fatal("backfill did not finish")
	return nil
}

// settledLists syncs again (nothing new at the provider) and returns the lists.
func (b *backfillWatch) settledLists() map[string][]string {
	b.e.t.Helper()
	b.e.sync(b.id)
	b.e.sync(b.id)
	return b.e.allLists()
}

func compareLists(t *testing.T, where string, atDone, settled map[string][]string) {
	t.Helper()
	for v, want := range settled {
		got := atDone[v]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: list %s had %d rows when done was reported, %d once settled", where, v, len(got), len(want))
		}
	}
}

// Full mode (the web app's Hub; a device engine syncs the same way).
func TestBackfillDoneMeansListsComplete(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	e, body := backfillEnv(t, 1500)
	mbx := e.addMailboxHTTP(body)
	b := &backfillWatch{e: e, id: mbx.ID}
	b.check("created")
	atDone := b.run()
	settled := b.settledLists()
	compareLists(t, "full mode", atDone, settled)
	var stored int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&stored)
	t.Logf("full mode: %d steps, %d messages, %d inbox / %d all threads", b.steps, stored, len(settled["inbox"]), len(settled["all"]))
	if len(settled["inbox"]) < 400 {
		t.Fatalf("corpus too small: %d inbox threads", len(settled["inbox"]))
	}
}

// Watch mode → full mode: the reviewer's scenario (core e2e). The Hub holds
// only the inbox's last seven days until the web app is used; from the
// first web request on it intends to hold everything, and done must say no
// until it does.
func TestBackfillDoneAcrossWatchToFull(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	e, body := backfillEnv(t, 1500)
	act := &fakeActivity{last: map[string]time.Time{}}
	e.d.Activity = act
	mbx := e.addMailboxHTTP(body)
	b := &backfillWatch{e: e, id: mbx.ID}
	b.check("created")
	watchLists := b.run()
	if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.SyncMode != modeWatch {
		t.Fatalf("expected watch mode, got %s", m.SyncMode)
	}
	compareLists(t, "watch mode", watchLists, b.settledLists())
	b.check("watch settled")

	// The web app's first request: from now on the Hub keeps a full copy.
	act.set(userA, e.clock.now())
	if resp, _ := e.doCookie(http.MethodGet, "/api/v1/counts", userA); resp.StatusCode != 200 {
		t.Fatalf("counts %d", resp.StatusCode)
	}
	m := e.apiMailbox(mbx.ID)
	if m.Backfill.Done || m.Status == StatusLive {
		t.Fatalf("right after web use the Hub holds %d inbox threads of a full copy still to come, but reports status=%s done=%v",
			len(watchLists["inbox"]), m.Status, m.Backfill.Done)
	}
	// A new backfill starts from zero; progress is monotonic within it.
	b.progress, b.doneSeen = 0, false
	b.check("after web use")
	atDone := b.run()
	settled := b.settledLists()
	compareLists(t, "watch → full", atDone, settled)
	t.Logf("watch → full: watch copy %d inbox threads; full copy %d inbox / %d all threads after %d steps",
		len(watchLists["inbox"]), len(settled["inbox"]), len(settled["all"]), b.steps)
	if len(settled["inbox"]) <= len(watchLists["inbox"]) {
		t.Fatalf("full copy (%d inbox threads) should exceed the watch window (%d)", len(settled["inbox"]), len(watchLists["inbox"]))
	}
}
