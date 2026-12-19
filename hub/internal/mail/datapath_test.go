package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Regression tests for the data path review (findings D-xxx).

// ─── derived data kept by triggers (D-004, D-015) ───

// checkDerived compares everything migration 2300 maintains with what it is
// derived from: folder counters against a scan of the memberships, and
// mail_thread_labels against the threads' folder and tag lists.
func checkDerived(t *testing.T, e *testEnv, when string) {
	t.Helper()
	folders, err := e.s.listFolderRows(e.ctx, e.d.Store.R, userA, "")
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(folders))
	for i, f := range folders {
		ids[i] = f.ID
	}
	want, err := e.s.countFolderMessages(e.ctx, e.d.Store.R, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range folders {
		if got := [2]int{f.LocalTotal, f.LocalUnread}; got != want[f.ID] {
			t.Errorf("%s: folder %s counters = %v, counted %v", when, f.Path, got, want[f.ID])
		}
	}
	rows, err := e.d.Store.R.Query(`SELECT id, sort_key, folder_ids, tag_ids FROM mail_threads WHERE user_id = ?`, userA)
	if err != nil {
		t.Fatal(err)
	}
	var expect []string
	for rows.Next() {
		var id, key, fl, tg string
		if err := rows.Scan(&id, &key, &fl, &tg); err != nil {
			t.Fatal(err)
		}
		for _, l := range append(parseJSON[[]string](fl), parseJSON[[]string](tg)...) {
			expect = append(expect, l+"|"+key+"|"+id)
		}
	}
	rows.Close()
	got, err := queryStrings(e.ctx, e.d.Store.R, `SELECT label_id || '|' || sort_key || '|' || thread_id FROM mail_thread_labels
		WHERE thread_id IN (SELECT id FROM mail_threads WHERE user_id = ?)`, userA)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(expect)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(expect, "\n") {
		t.Errorf("%s: mail_thread_labels has %d rows, threads imply %d", when, len(got), len(expect))
	}
	var orphans int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_thread_labels WHERE thread_id NOT IN (SELECT id FROM mail_threads)`).Scan(&orphans)
	if orphans != 0 {
		t.Errorf("%s: %d label rows of deleted threads", when, orphans)
	}
}

func TestDerivedDataFollowsEveryWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		acct *fakeprovider.Account
	}{{"imap", imapAccount("me@example.com")}, {"gmail", gmailAccount("me@example.com")}} {
		t.Run(tc.name, func(t *testing.T) {
			acct := tc.acct
			e := newTestEnv(t, acct)
			now := e.clock.now()
			var refs []provider.MessageRef
			for i := 0; i < 30; i++ {
				folder := "INBOX"
				if i%5 == 4 && tc.name == "imap" {
					folder = "Archive"
				}
				refs = append(refs, acct.Deliver(folder, msg(fmt.Sprintf("d%d@x", i), fmt.Sprintf("Topic %d", i/2), addr("A", fmt.Sprintf("a%d@x.com", i%4)),
					now.Add(time.Duration(-60+i)*time.Minute), func(m *provider.Message) {
						m.Seen = i%3 == 0
						if i%2 == 1 {
							m.InReplyTo = fmt.Sprintf("d%d@x", i-1)
						}
					})))
			}
			mbx := e.addMailbox(userA, acct)
			e.sync(mbx.ID)
			checkDerived(t, e, "after backfill")

			inbox := e.threads(userA, "inbox")
			if len(inbox) < 8 {
				t.Fatalf("inbox threads: %d", len(inbox))
			}
			tid := func(i int) []string { return []string{inbox[i].ID} }
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d1", Type: "thread.markRead", ThreadIDs: tid(0), Read: bp(true)}))
			checkDerived(t, e, "after markRead")
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d2", Type: "thread.markRead", ThreadIDs: tid(0), Read: bp(false)}))
			checkDerived(t, e, "after markUnread")
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d3", Type: "thread.archive", ThreadIDs: tid(1)}))
			checkDerived(t, e, "after archive")
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d4", Type: "thread.trash", ThreadIDs: tid(2)}))
			checkDerived(t, e, "after trash")
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d5", Type: "thread.delete", ThreadIDs: tid(2)}))
			checkDerived(t, e, "after delete (queued)")
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d6", Type: "thread.spam", ThreadIDs: tid(3), Spam: bp(true)}))
			e.runOps(mbx.ID)
			e.sync(mbx.ID)
			checkDerived(t, e, "after provider operations and sync")

			// A tag and a pin (the pin changes no folder; the tag adds a label row).
			var tag Tag
			if r, b := e.do("POST", "/api/v1/tags", userA, map[string]any{"name": "Later"}); r.StatusCode != 200 || json.Unmarshal(b, &tag) != nil {
				t.Fatalf("create tag: %d %s", r.StatusCode, b)
			}
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d7", Type: "thread.tag", ThreadIDs: tid(4), TagID: tag.ID, Add: bp(true)}))
			checkDerived(t, e, "after tag")
			if got := e.threads(userA, "tag:"+tag.ID); len(got) != 1 || got[0].ID != inbox[4].ID {
				t.Fatalf("tag view: %+v", got)
			}

			// The provider changes things behind our back.
			acct.Update(refs[20], func(m *provider.Message) { m.Seen = !m.Seen })
			acct.Remove(refs[22])
			acct.Deliver("INBOX", msg("late@x", "Late", addr("Z", "z@x.com"), now))
			e.sync(mbx.ID)
			checkDerived(t, e, "after remote changes")
			if tc.name == "imap" {
				acct.ResetFolder("INBOX")
				e.sync(mbx.ID)
				checkDerived(t, e, "after UIDVALIDITY reset")
			}

			// A snooze wake-up bumps the sort key: the label rows follow.
			e.mustOK(e.exec(userA, mailapi.Command{ID: "d8", Type: "thread.snooze", ThreadIDs: tid(5), Until: sp(store.FormatTime(now.Add(time.Hour)))}))
			e.clock.advance(2 * time.Hour)
			e.s.runDueTimers(e.ctx)
			checkDerived(t, e, "after snooze wake-up")

			// The folder change that clients get carries the maintained numbers.
			var fl struct{ Folders []Folder }
			e.getJSON("/api/v1/folders", userA, &fl)
			for _, f := range fl.Folders {
				if f.Role != "inbox" {
					continue
				}
				counted, _ := e.s.countFolderMessages(e.ctx, e.d.Store.R, []string{f.ID})
				if f.TotalCount != counted[f.ID][0] || f.UnreadCount != counted[f.ID][1] {
					t.Fatalf("GET /folders inbox %d/%d, counted %v", f.TotalCount, f.UnreadCount, counted[f.ID])
				}
			}

			// Removing the mailbox leaves nothing behind.
			if r, b := e.do("DELETE", "/api/v1/mailboxes/"+mbx.ID, userA, nil); r.StatusCode >= 300 {
				t.Fatalf("delete mailbox: %d %s", r.StatusCode, b)
			}
			var left int
			_ = e.d.Store.R.QueryRow(`SELECT (SELECT COUNT(*) FROM mail_message_folders) + (SELECT COUNT(*) FROM mail_thread_labels
				WHERE label_id LIKE 'fld_%')`).Scan(&left)
			if left != 0 {
				t.Fatalf("%d membership/label rows left after deleting the mailbox", left)
			}
		})
	}
}

// ─── folder and tag views (D-015, D-034) ───

// A folder view is read from mail_thread_labels: same threads, same order
// and the same pages as "threads with a message in the folder".
func TestFolderViewMatchesMemberships(t *testing.T) {
	acct := gmailAccount("me@example.com")
	acct.AddFolder("Label_1", "Projects", provider.RoleCustom)
	e := newTestEnv(t, acct)
	now := e.clock.now()
	for i := 0; i < 130; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("f%d@x", i), fmt.Sprintf("Subject %d", i), addr("A", "a@x.com"), now.Add(time.Duration(-200+i)*time.Minute),
			func(m *provider.Message) {
				if i%3 == 0 {
					m.FolderRemoteIDs = []string{"INBOX", "Label_1"}
				}
				if i%3 == 0 && i%2 == 0 {
					m.InReplyTo = fmt.Sprintf("f%d@x", i-3) // conversations inside the label
				}
			}))
	}
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	var folderID string
	if err := e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND remote_id = 'Label_1'`, mbx.ID).Scan(&folderID); err != nil {
		t.Fatal(err)
	}
	want, err := queryStrings(e.ctx, e.d.Store.R, `SELECT t.id FROM mail_threads t WHERE t.user_id = ? AND t.id IN (
		SELECT m.thread_id FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id WHERE mf.folder_id = ? AND m.deleting = 0)
		ORDER BY t.sort_key DESC, t.id DESC`, userA, folderID)
	if err != nil || len(want) < 20 {
		t.Fatalf("reference list: %d %v", len(want), err)
	}
	var got []string
	cursor := ""
	for page := 0; page < 20; page++ {
		p, err := e.s.listThreads(e.ctx, userA, listQuery{View: "folder:" + folderID, Limit: 7, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range p.Threads {
			got = append(got, th.ID)
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("folder view pages: %d threads, want %d (first got %v, want %v)", len(got), len(want), got[:3], want[:3])
	}
	// With a mailbox filter (the only mailbox: the filter is dropped) and for
	// another user (nothing).
	if p, err := e.s.listThreads(e.ctx, userA, listQuery{View: "folder:" + folderID, Mailbox: mbx.ID, Limit: 200}); err != nil || len(p.Threads) != len(want) {
		t.Fatalf("folder view with mailbox filter: %v", err)
	}
	if p, err := e.s.listThreads(e.ctx, userB, listQuery{View: "folder:" + folderID, Limit: 200}); err != nil || len(p.Threads) != 0 {
		t.Fatalf("another user's folder view: %+v %v", p, err)
	}
	// The plan reads the label rows in order: no scan of the mailbox, no sort.
	plan := explain(t, e, `SELECT `+threadCols+` FROM mail_thread_labels tl CROSS JOIN mail_threads t ON t.id = tl.thread_id
		WHERE +t.user_id = ? AND tl.label_id = ? ORDER BY tl.sort_key DESC, tl.thread_id DESC LIMIT 51`, userA, folderID)
	if !strings.Contains(plan, "SEARCH tl USING PRIMARY KEY (label_id=?)") || strings.Contains(plan, "TEMP B-TREE") || strings.Contains(plan, "SCAN") {
		t.Fatalf("folder view plan: %s", plan)
	}
}

func explain(t *testing.T, e *testEnv, q string, args ...any) string {
	t.Helper()
	rows, err := e.d.Store.R.Query("EXPLAIN QUERY PLAN "+q, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b, c int
		var d string
		_ = rows.Scan(&a, &b, &c, &d)
		out = append(out, d)
	}
	return strings.Join(out, " | ")
}

// ─── counts (D-005) ───

// referenceCounts is the straightforward definition of GET /counts (one
// plain query per number), to check the index-driven implementation against.
func referenceCounts(t *testing.T, e *testEnv, userID string, mbx []string) *Counts {
	t.Helper()
	out := &Counts{Views: map[string]CountPair{}, Splits: map[string]CountPair{}, Mailboxes: map[string]MailboxCount{}, Tags: map[string]CountPair{}}
	q := e.d.Store.R
	filter := func(msgCond string) (string, []any) {
		if mbx == nil {
			return "", nil
		}
		c, a := mailboxFilterCond(mbx, msgCond)
		return " AND " + c, a
	}
	one := func(cond, msgCond string) CountPair {
		fc, fa := filter(msgCond)
		var p CountPair
		if err := q.QueryRow(`SELECT COUNT(*), COALESCE(SUM(t.unread_count > 0), 0) FROM mail_threads t WHERE t.user_id = ? AND `+cond+fc,
			append([]any{userID}, fa...)...).Scan(&p.Total, &p.Unread); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, v := range []string{"inbox", "starred", "snoozed", "followups", "screener", "spam"} {
		cond, msgCond, _, _ := e.s.viewCond(e.ctx, userID, v, "")
		out.Views[v] = one(cond, msgCond)
	}
	inbox, inboxMsg, _, _ := e.s.viewCond(e.ctx, userID, "inbox", "")
	for _, c := range []string{"people", "notifications", "newsletters"} {
		out.Splits[c] = one(inbox+` AND t.category = '`+c+`'`, inboxMsg)
	}
	all, _ := e.s.listMailboxRows(e.ctx, q, userID)
	for _, m := range all {
		var n int
		_ = q.QueryRow(`SELECT COUNT(DISTINCT m.thread_id) FROM mail_messages m JOIN mail_threads t ON t.id = m.thread_id
			WHERE m.mailbox_id = ? AND m.in_inbox = 1 AND m.seen = 0 AND m.draft = 0 AND m.deleting = 0
			AND t.snoozed_until IS NULL AND t.screened = 0`, m.ID).Scan(&n)
		out.Mailboxes[m.ID] = MailboxCount{InboxUnread: n}
	}
	tags, _ := queryStrings(e.ctx, q, `SELECT id FROM mail_tags WHERE user_id = ?`, userID)
	for _, id := range tags {
		tq := `SELECT COUNT(DISTINCT t.id), COUNT(DISTINCT CASE WHEN t.unread_count > 0 THEN t.id END)
			FROM mail_message_tags mt JOIN mail_messages m ON m.id = mt.message_id JOIN mail_threads t ON t.id = m.thread_id
			WHERE mt.tag_id = ? AND m.deleting = 0 AND t.in_all = 1`
		args := []any{id}
		if mbx != nil {
			tq += ` AND m.mailbox_id IN (` + placeholders(len(mbx)) + `)`
			args = append(args, anyArgs(mbx)...)
		}
		var p CountPair
		_ = q.QueryRow(tq, args...).Scan(&p.Total, &p.Unread)
		if p.Total > 0 {
			out.Tags[id] = p
		}
	}
	return out
}

func TestCountsMatchReference(t *testing.T) {
	work, home := imapAccount("me@example.com"), gmailAccount("me@home.test")
	e := newTestEnv(t, work, home)
	e.settings.set(userA, "screener", true)
	now := e.clock.now()
	hdr := func(k, v string) func(*provider.Message) {
		return func(m *provider.Message) {
			if m.Headers == nil {
				m.Headers = map[string][]string{}
			}
			m.Headers[k] = []string{v}
		}
	}
	for i := 0; i < 60; i++ {
		acct, folder := work, "INBOX"
		if i%4 == 3 {
			acct = home
		}
		if i%7 == 6 {
			folder = map[bool]string{true: "Junk", false: "SPAM"}[acct == work]
		}
		opts := []func(*provider.Message){func(m *provider.Message) { m.Seen = i%3 != 0; m.Flagged = i%11 == 0 }}
		if i%5 == 0 {
			opts = append(opts, hdr("List-Unsubscribe", "<https://x.example/u>"), hdr("List-Id", "<news.x.example>"))
		}
		acct.Deliver(folder, msg(fmt.Sprintf("c%d@x", i), fmt.Sprintf("Count %d", i), addr("S", fmt.Sprintf("s%d@x.com", i%6)),
			now.Add(time.Duration(-90+i)*time.Minute), opts...))
	}
	wm, hm := e.addMailbox(userA, work), e.addMailbox(userA, home)
	e.sync(wm.ID)
	e.sync(hm.ID)
	// Live mail from a stranger lands in the Screener.
	work.Deliver("INBOX", msg("stranger@x", "Hello", addr("New", "new@stranger.test"), e.clock.now()))
	e.sync(wm.ID)
	inbox := e.threads(userA, "inbox")
	var tag Tag
	if r, b := e.do("POST", "/api/v1/tags", userA, map[string]any{"name": "Todo"}); r.StatusCode != 200 || json.Unmarshal(b, &tag) != nil {
		t.Fatalf("create tag: %d %s", r.StatusCode, b)
	}
	e.mustOK(e.exec(userA,
		mailapi.Command{ID: "k1", Type: "thread.tag", ThreadIDs: []string{inbox[0].ID, inbox[1].ID, inbox[5].ID}, TagID: tag.ID, Add: bp(true)},
		mailapi.Command{ID: "k2", Type: "thread.snooze", ThreadIDs: []string{inbox[2].ID}, Until: sp(store.FormatTime(now.Add(time.Hour)))},
		mailapi.Command{ID: "k3", Type: "thread.followUp", ThreadIDs: []string{inbox[3].ID}, At: sp(store.FormatTime(now.Add(2 * time.Hour)))},
		mailapi.Command{ID: "k4", Type: "thread.archive", ThreadIDs: []string{inbox[4].ID}}))

	for _, tc := range []struct {
		name    string
		mailbox string
		mbx     []string
	}{{"all", "", nil}, {"work only", wm.ID, []string{wm.ID}}, {"home only", hm.ID, []string{hm.ID}}} {
		got, err := e.s.counts(e.ctx, userA, "", tc.mailbox)
		if err != nil {
			t.Fatal(err)
		}
		want := referenceCounts(t, e, userA, tc.mbx)
		if jsonOf(got) != jsonOf(want) {
			t.Errorf("%s:\n got  %s\n want %s", tc.name, jsonOf(got), jsonOf(want))
		}
	}
	c, _ := e.s.counts(e.ctx, userA, "", "")
	if c.Views["inbox"].Total == 0 || c.Views["screener"].Total != 1 || c.Views["snoozed"].Total != 1 || c.Views["followups"].Total != 1 ||
		c.Views["spam"].Total == 0 || c.Tags[tag.ID].Total != 3 || c.Splits["newsletters"].Total == 0 {
		t.Fatalf("the corpus does not exercise every count: %s", jsonOf(c))
	}
	// A space that holds every mailbox is no filter (and costs no probes).
	var sp Space
	if r, b := e.do("POST", "/api/v1/spaces", userA, map[string]any{"name": "Everything", "mailboxIds": []string{wm.ID, hm.ID}}); r.StatusCode != 200 || json.Unmarshal(b, &sp) != nil {
		t.Fatalf("create space: %d %s", r.StatusCode, b)
	}
	if got, err := e.s.counts(e.ctx, userA, sp.ID, ""); err != nil || jsonOf(got) != jsonOf(c) {
		t.Fatalf("space with all mailboxes: %v\n got  %s\n want %s", err, jsonOf(got), jsonOf(c))
	}
}

// ─── commands (D-016) ───

// A batch runs in one transaction, each command on its own: a failing one
// neither stops nor undoes the others, and ids stay idempotent.
func TestCommandBatchIsolatesFailures(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	for i := 0; i < 3; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("b%d@x", i), fmt.Sprintf("Batch %d", i), addr("A", "a@x.com"), now.Add(time.Duration(-10+i)*time.Minute)))
	}
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	th := e.threads(userA, "inbox")
	seq := e.head()
	res := e.exec(userA,
		mailapi.Command{ID: "b1", Type: "thread.markRead", ThreadIDs: []string{th[0].ID}, Read: bp(true)},
		mailapi.Command{ID: "b2", Type: "thread.archive", ThreadIDs: []string{th[1].ID, "thr_does_not_exist"}}, // refused as a whole
		mailapi.Command{ID: "b3", Type: "thread.archive", ThreadIDs: []string{th[2].ID}},
		mailapi.Command{ID: "b1", Type: "thread.markRead", ThreadIDs: []string{th[0].ID}, Read: bp(false)}, // same id: the first result
		mailapi.Command{ID: "b5", Type: "thread.nope", ThreadIDs: []string{th[0].ID}})
	if len(res) != 5 || !res[0].OK || res[1].OK || !res[2].OK || !res[3].OK || res[4].OK {
		t.Fatalf("results: %s", jsonOf(res))
	}
	if res[1].Error == nil || res[1].Error.Code != "not_found" || res[4].Error.Code != "invalid_request" {
		t.Fatalf("error codes: %s", jsonOf(res))
	}
	after := map[string]mailapi.ThreadSummary{}
	for _, v := range []string{"inbox", "archive"} {
		for _, x := range e.threads(userA, v) {
			after[v+":"+x.ID] = x
		}
	}
	if x, ok := after["inbox:"+th[0].ID]; !ok || x.UnreadCount != 0 {
		t.Fatalf("b1 not applied (or undone by its repeat): %+v", x)
	}
	if _, ok := after["inbox:"+th[1].ID]; !ok {
		t.Fatal("the refused command archived a thread")
	}
	if _, ok := after["archive:"+th[2].ID]; !ok {
		t.Fatal("the command after the refused one did not run")
	}
	// The refused command left nothing in the feed or the provider queue.
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == entThread && c.ID == th[1].ID {
			t.Fatalf("change of a refused command: %+v", c)
		}
	}
	if n := e.opCount(mbx.ID); n != 2 {
		t.Fatalf("%d provider operations queued, want 2", n)
	}
	// Repeating the request returns the stored results and changes nothing.
	seq = e.head()
	again := e.exec(userA,
		mailapi.Command{ID: "b2", Type: "thread.archive", ThreadIDs: []string{th[1].ID}},
		mailapi.Command{ID: "b3", Type: "thread.archive", ThreadIDs: []string{th[2].ID}})
	if again[0].OK || !again[1].OK || len(e.changesSince(userA, seq)) != 0 {
		t.Fatalf("repeat: %s, %d changes", jsonOf(again), len(e.changesSince(userA, seq)))
	}
}

// ─── new mail: once, in its final place (D-021) ───

// ruleAuto archives new mail from a sender, like a rule would.
type ruleAuto struct {
	e       *testEnv
	archive string
}

func (r *ruleAuto) OnNewMessages(ctx context.Context, userID string, ids []string) (map[string]mailapi.RuleOutcome, error) {
	out := map[string]mailapi.RuleOutcome{}
	for _, id := range ids {
		m, err := r.e.s.Message(ctx, userID, id)
		if err != nil || m.From.Email != r.archive {
			continue
		}
		res, _ := r.e.s.Exec(ctx, userID, "rules", []mailapi.Command{{ID: "rule:" + id, Type: "thread.archive", ThreadIDs: []string{m.ThreadID}}})
		if len(res) == 1 && res[0].OK {
			out[id] = mailapi.RuleOutcome{Matched: []string{"rul_1"}, Notify: "never"}
		}
	}
	return out, nil
}

func (r *ruleAuto) HandleCommand(context.Context, string, mailapi.Command) (any, error) {
	return nil, nil
}

func threadStates(cs []changeRow, threadID string) []bool {
	var out []bool
	for _, c := range cs {
		if c.Entity == entThread && c.ID == threadID && c.Op == "upsert" {
			var s mailapi.ThreadSummary
			_ = json.Unmarshal(c.Data, &s)
			out = append(out, s.InInbox)
		}
	}
	return out
}

func TestNewMailIsAnnouncedAfterRulesAndMute(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	rules := &ruleAuto{e: e, archive: "news@shop.test"}
	e.s.auto, e.s.cmds = rules, rules
	now := e.clock.now()
	acct.Deliver("INBOX", msg("old@x", "Chat", addr("Ann", "ann@x.com"), now.Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	chat := e.threads(userA, "inbox")[0].ID
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m1", Type: "thread.mute", ThreadIDs: []string{chat}, Muted: bp(true)}))
	e.notes.take()

	seq := e.head()
	acct.Deliver("INBOX", msg("promo@x", "Sale", addr("Shop", "news@shop.test"), e.clock.now()))              // a rule archives it
	acct.Deliver("INBOX", msg("hello@x", "Hello", addr("Ben", "ben@x.com"), e.clock.now()))                   // stays
	acct.Deliver("INBOX", msg("re@x", "Re: Chat", addr("Ann", "ann@x.com"), e.clock.now(), replyTo("old@x"))) // muted thread
	e.sync(mbx.ID)
	cs := e.changesSince(userA, seq)

	promo, hello := e.msgByHeader(userA, "promo@x"), e.msgByHeader(userA, "hello@x")
	if promo == nil || promo.InInbox || hello == nil || !hello.InInbox {
		t.Fatalf("stored state: promo %+v hello %+v", promo, hello)
	}
	if st := threadStates(cs, promo.ThreadID); len(st) == 0 || contains(boolStrings(st), "true") {
		t.Fatalf("a mail the rule archived was announced in the inbox first: %v", st)
	}
	if st := threadStates(cs, hello.ThreadID); len(st) != 1 || !st[0] {
		t.Fatalf("plain new mail: announced %v, want once in the inbox", st)
	}
	if st := threadStates(cs, chat); len(st) == 0 || contains(boolStrings(st), "true") {
		// Muting archived the conversation; the reply must not bring it back,
		// not even for a moment.
		t.Fatalf("muted conversation announced %v", st)
	}
	if re := e.msgByHeader(userA, "re@x"); re == nil || re.InInbox {
		t.Fatalf("reply to a muted conversation stayed in the inbox: %+v", re)
	}
	// Exactly one notification: the plain mail (the rule said never, the
	// conversation is muted).
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].MessageID != hello.ID {
		t.Fatalf("notifications: %+v", notes)
	}
}

func boolStrings(b []bool) []string {
	out := make([]string, len(b))
	for i, v := range b {
		out[i] = fmt.Sprint(v)
	}
	return out
}

// ─── quiet when nothing changed (D-013, server side) ───

func TestNothingChangedEmitsNothing(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	ref := acct.Deliver("INBOX", msg("q1@x", "Quiet", addr("Ann", "ann@x.com"), now.Add(-time.Hour)))
	acct.Deliver("INBOX", msg("q2@x", "Other", addr("Ben", "ben@x.com"), now.Add(-2*time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)

	// The provider reports a message again without any difference.
	seq := e.head()
	acct.Update(ref, func(m *provider.Message) {})
	e.sync(mbx.ID)
	if cs := e.changesSince(userA, seq); len(cs) != 0 {
		t.Fatalf("an unchanged message produced changes: %+v", cs)
	}

	// Opening a message stores its body: the message changes (body state),
	// its thread does not, and neither do the counts.
	m := e.msgByHeader(userA, "q1@x")
	seq = e.head()
	if _, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	cs := e.changesSince(userA, seq)
	if countEntity(cs, entMessage, "upsert") != 1 || countEntity(cs, entThread, "") != 0 || countEntity(cs, entInvalidate, "") != 0 {
		t.Fatalf("opening a body emitted %+v", cs)
	}
	// A real change still comes through.
	seq = e.head()
	acct.Update(ref, func(m *provider.Message) { m.Flagged = true })
	e.sync(mbx.ID)
	cs = e.changesSince(userA, seq)
	if countEntity(cs, entThread, "upsert") != 1 || countEntity(cs, entMessage, "upsert") != 1 {
		t.Fatalf("a flag change emitted %+v", cs)
	}
}

// ─── sort key (D-012, server side) ───

func TestThreadSummaryCarriesSortKey(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	acct.Deliver("INBOX", msg("s1@x", "Older", addr("Ann", "ann@x.com"), now.Add(-3*time.Hour)))
	acct.Deliver("INBOX", msg("s2@x", "Newer", addr("Ben", "ben@x.com"), now.Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	th := e.threads(userA, "inbox")
	if th[0].Subject != "Newer" || th[0].SortKey != th[0].LastMessageAt || th[0].SortKey == "" {
		t.Fatalf("list head: %+v", th[0])
	}
	older := th[1].ID
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s1", Type: "thread.snooze", ThreadIDs: []string{older}, Until: sp(store.FormatTime(now.Add(time.Hour)))}))
	e.clock.advance(time.Hour + time.Minute)
	seq := e.head()
	e.s.runDueTimers(e.ctx)
	woke := store.FormatTime(e.clock.now())
	// The woken conversation is on top, and both the list and the change that
	// announces it say why: its sort key is the wake-up time.
	th = e.threads(userA, "inbox")
	if th[0].ID != older || th[0].SortKey != woke || th[0].LastMessageAt >= th[0].SortKey {
		t.Fatalf("after wake-up: %+v", th[0])
	}
	var announced mailapi.ThreadSummary
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == entThread && c.ID == older {
			_ = json.Unmarshal(c.Data, &announced)
		}
	}
	if announced.SortKey != woke {
		t.Fatalf("the thread change carries sort key %q, want %q", announced.SortKey, woke)
	}
	// Reading it changes nothing about its place.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s2", Type: "thread.markRead", ThreadIDs: []string{older}, Read: bp(true)}))
	if th = e.threads(userA, "inbox"); th[0].ID != older || th[0].SortKey != woke {
		t.Fatalf("after reading: %+v", th[0])
	}
}

// ─── bodies (D-008, D-010) ───

func TestBodyDownloadIsSharedAndOutlivesItsRequest(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	acct.Deliver("INBOX", msg("big@x", "Big", addr("Ann", "ann@x.com"), e.clock.now().Add(-40*24*time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "big@x")
	acct.FetchDelay = 300 * time.Millisecond
	fetched := func() int {
		n := 0
		for _, r := range acct.Ops() {
			_ = r
		}
		// Account.Fetched is appended under the account's lock; Count() takes it.
		acct.Count()
		n = len(acct.Fetched)
		return n
	}

	// The sync loop is busy (a step holds the mailbox): opening a message
	// does not wait for it.
	w := e.s.getWorker(mbx.ID, userA)
	if err := w.acquire(e.ctx); err != nil {
		t.Fatal(err)
	}
	defer w.release()

	// A request that gives up (the client's 30 s timeout, scaled down).
	short, cancel := context.WithTimeout(e.ctx, 50*time.Millisecond)
	_, err := e.s.messageBody(short, userA, m.ID, "")
	cancel()
	if err == nil {
		t.Fatal("the short request should have timed out")
	}
	// Two more ask while the first download is still running: they join it.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.s.messageBody(e.ctx, userA, m.ID, "")
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("joined request: %v", err)
		}
	}
	if n := fetched(); n != 1 {
		t.Fatalf("the provider was asked %d times for one body", n)
	}
	if got := e.msgByHeader(userA, "big@x"); got.BodyState != "available" {
		t.Fatalf("body state %q", got.BodyState)
	}
	// And once more: from disk, then from memory.
	acct.FetchDelay = 0
	for i := 0; i < 2; i++ {
		if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || b.Text == "" {
			t.Fatalf("stored body: %+v %v", b, err)
		}
	}
	if n := fetched(); n != 1 {
		t.Fatalf("a stored body was fetched again (%d)", n)
	}
}

// Bodies of recent mail are fetched while the backfill is still running, and
// they do not flood the change feed.
func TestBodiesPrefetchedDuringBackfill(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	for i := 0; i < 450; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("p%d@x", i), fmt.Sprintf("Prefetch %d", i), addr("A", "a@x.com"), now.Add(time.Duration(-i)*time.Hour)))
	}
	mbx := e.addMailbox(userA, acct)
	w := e.s.getWorker(mbx.ID, userA)
	more, err := w.step(e.ctx)
	if err != nil || !more {
		t.Fatalf("first backfill step: more=%v err=%v", more, err)
	}
	seq := e.head()
	ctx, cancel := contextWithCancel(e)
	defer cancel()
	w.kickPrefetch(ctx)
	waitFor(t, func() bool {
		var n int
		_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ? AND body_state = 'available'`, mbx.ID).Scan(&n)
		return n >= 100 && !w.prefetching.Load()
	})
	if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.BackfillDone {
		t.Fatal("the backfill finished: the test proves nothing")
	}
	if cs := e.changesSince(userA, seq); len(cs) != 0 {
		t.Fatalf("prefetching bodies emitted %d changes, e.g. %+v", len(cs), cs[0])
	}
}

// ─── mail that arrives during a backfill (D-036) ───

func TestMailArrivingDuringBackfillIsLive(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	start := e.clock.now()
	for i := 0; i < 450; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("h%d@x", i), fmt.Sprintf("History %d", i), addr("A", "a@x.com"), start.Add(time.Duration(-1-i)*time.Minute)))
	}
	mbx := e.addMailbox(userA, acct)
	w := e.s.getWorker(mbx.ID, userA)
	if more, err := w.step(e.ctx); err != nil || !more {
		t.Fatalf("first step: %v %v", more, err)
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("history must not notify (it includes mail from minutes ago)")
	}
	// Mail arrives while the backfill is still running.
	e.clock.advance(time.Minute)
	acct.Deliver("INBOX", msg("fresh@x", "Fresh", addr("Zed", "zed@x.com"), e.clock.now()))
	seq := e.head()
	e.sync(mbx.ID)
	fresh := e.msgByHeader(userA, "fresh@x")
	if fresh == nil {
		t.Fatal("new mail not stored")
	}
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].MessageID != fresh.ID {
		t.Fatalf("notifications for mail that arrived during the backfill: %+v", notes)
	}
	cs := e.changesSince(userA, seq)
	if st := threadStates(cs, fresh.ThreadID); len(st) != 1 || !st[0] {
		t.Fatalf("the new conversation was announced %v, want once", st)
	}
	if n := countEntity(cs, entThread, "upsert"); n != 1 {
		t.Fatalf("%d thread changes during the backfill: history must stay quiet", n)
	}
}

// ─── notification tap on a device (D-019, engine side) ───

func TestLookupMissWakesSync(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	w := e.s.getWorker(mbx.ID, userA)
	select {
	case <-w.wakeCh:
	default:
	}
	if code := e.getJSON("/api/v1/threads/lookup?messageIdHeader=%3Cnot-yet%40x%3E", userA, nil); code != 404 {
		t.Fatalf("lookup of unknown mail: %d", code)
	}
	select {
	case <-w.wakeCh:
	default:
		t.Fatal("a lookup miss must wake the mailbox worker")
	}
	// The mail is there after that sync: the next lookup finds it.
	acct.Deliver("INBOX", msg("not-yet@x", "Pushed", addr("Ann", "ann@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	var got ThreadLookup
	if code := e.getJSON("/api/v1/threads/lookup?messageIdHeader=%3Cnot-yet%40x%3E", userA, &got); code != 200 || got.ThreadID == "" {
		t.Fatalf("lookup after sync: %d %+v", code, got)
	}
}

// ─── reconciliation lookup (D-003) ───

func TestStaleLookupUsesItsIndex(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	for _, q := range []string{
		`SELECT m.n FROM mail_messages m WHERE m.mailbox_id = ? AND m.stale = 1 AND m.message_id_header = ? ORDER BY (m.folder_remote_id = ?) DESC, m.n LIMIT 1`,
		`SELECT m.n FROM mail_messages m WHERE m.mailbox_id = ? AND m.stale = 1 AND m.message_id_header = '' AND m.from_email = ? AND m.subject = ? LIMIT 1`,
	} {
		if plan := explain(t, e, q, mbx.ID, "x", "y"); !strings.Contains(plan, "mail_messages_stale") {
			t.Fatalf("stale lookup plan: %s", plan)
		}
	}
	if plan := explain(t, e, `SELECT EXISTS (SELECT 1 FROM mail_messages WHERE mailbox_id = ? AND stale = 1)`, mbx.ID); !strings.Contains(plan, "mail_messages_stale") {
		t.Fatalf("stale probe plan: %s", plan)
	}
}

// ─── serving a stored body (D-025) ───

func TestStoredBodyIsServedFromMemory(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	var html strings.Builder
	html.WriteString("<html><body>")
	for i := 0; html.Len() < 300<<10; i++ {
		fmt.Fprintf(&html, `<table><tr><td style="color:#333"><a href="https://shop.example/item/%d">Item %d</a> <img src="https://cdn.example/i/%d.png" width="40"></td></tr></table>`+"\r\n", i, i, i)
	}
	html.WriteString("</body></html>")
	raw := "From: Shop <news@shop.example>\r\nTo: me@example.com\r\nSubject: Newsletter\r\nMessage-ID: <nl@x>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n\r\n" + html.String()
	acct.Deliver("INBOX", msg("nl@x", "Newsletter", addr("Shop", "news@shop.example"), e.clock.now().Add(-time.Hour)))
	acct.SetRaw("nl@x", []byte(raw))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "nl@x")
	timed := func(remote string) (*MessageBody, time.Duration) {
		st := time.Now()
		b, err := e.s.messageBody(e.ctx, userA, m.ID, remote)
		if err != nil {
			t.Fatal(err)
		}
		return b, time.Since(st)
	}
	first, d1 := timed("")
	again, d2 := timed("")
	loaded, d3 := timed("load")
	t.Logf("300 KB newsletter: first open %v, again %v, with images %v", d1.Round(100*time.Microsecond), d2.Round(10*time.Microsecond), d3.Round(100*time.Microsecond))
	if again.HTML != first.HTML || len(first.HTML) < 100<<10 {
		t.Fatalf("repeat open differs (%d vs %d bytes)", len(again.HTML), len(first.HTML))
	}
	if first.RemoteContent != "blocked" || loaded.RemoteContent != "loaded" || loaded.HTML == first.HTML {
		t.Fatalf("remote content: %q then %q", first.RemoteContent, loaded.RemoteContent)
	}
	if d2 > 5*time.Millisecond*raceFactor {
		t.Errorf("reopening a stored body took %v: it was sanitized again", d2)
	}
	// Storing the body again (a re-fetch) must not serve the old one.
	changed := strings.Replace(raw, "<html><body>", "<html><body><p>Updated edition</p>", 1)
	if err := e.s.storeBody(e.ctx, userA, m.ID, []byte(changed), true); err != nil {
		t.Fatal(err)
	}
	if b, _ := timed(""); !strings.Contains(b.HTML, "Updated edition") {
		t.Fatal("a stale body was served from memory")
	}
}

// ─── the head of each list during a backfill (D-009) ───

func TestBackfillAnnouncesListHeads(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	for i := 0; i < 450; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("i%d@x", i), fmt.Sprintf("Inbox %d", i), addr("A", "a@x.com"), now.Add(time.Duration(-1-i)*time.Hour)))
	}
	for i := 0; i < 30; i++ {
		acct.Deliver("Sent", msg(fmt.Sprintf("s%d@x", i), fmt.Sprintf("Sent %d", i), addr("Me", "me@example.com"), now.Add(time.Duration(-2000-i)*time.Hour)))
	}
	mbx := e.addMailbox(userA, acct)
	seq := e.head()
	e.sync(mbx.ID)
	cs := e.changesSince(userA, seq)
	announced := map[string]bool{}
	lists, counts := 0, 0
	for _, c := range cs {
		switch {
		case c.Entity == entThread && c.Op == "upsert":
			announced[c.ID] = true
		case c.Entity == entInvalidate && c.ID == "threads":
			lists++
		case c.Entity == entInvalidate && c.ID == "counts":
			counts++
		}
	}
	// The first listHead inbox conversations, and the sent ones (older than
	// every inbox conversation, but the head of their own list).
	inbox := e.threads(userA, "inbox")
	if len(inbox) != listHead {
		t.Fatalf("inbox page: %d", len(inbox))
	}
	for i, th := range inbox {
		if !announced[th.ID] {
			t.Fatalf("inbox row %d was not announced during the backfill", i)
		}
	}
	sent := e.threads(userA, "sent")
	for _, th := range sent {
		if !announced[th.ID] {
			t.Fatalf("sent conversation %q was not announced", th.Subject)
		}
	}
	if want := listHead + len(sent); len(announced) != want {
		t.Fatalf("%d conversations announced, want %d (the list heads only)", len(announced), want)
	}
	if lists != 1 || counts == 0 {
		t.Fatalf("lists invalidated %d times (want once, at the end), counts %d times", lists, counts)
	}
}

// ─── additions for the client layer ───

func TestCommandBatchReportsCursor(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	acct.Deliver("INBOX", msg("c@x", "Cursor", addr("A", "a@x.com"), e.clock.now().Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	th := e.threads(userA, "inbox")[0]
	var out struct {
		Results []mailapi.CommandResult `json:"results"`
		Cursor  *int64                  `json:"cursor"`
	}
	resp, b := e.do("POST", "/api/v1/commands", userA, map[string]any{"commands": []any{
		map[string]any{"id": "cur-1", "type": "thread.markRead", "threadIds": []string{th.ID}, "read": true}}})
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil || out.Cursor == nil || len(out.Results) != 1 || !out.Results[0].OK {
		t.Fatalf("commands: %d %s", resp.StatusCode, b)
	}
	// It is the position a client reaches by pulling: nothing is left after it.
	changes, next, _, err := e.d.Changes.Since(e.ctx, userA, 0, 1000)
	if err != nil || next != *out.Cursor || len(changes) == 0 {
		t.Fatalf("cursor %d, pulling ends at %d (%v)", *out.Cursor, next, err)
	}
	if rest, _, _, _ := e.d.Changes.Since(e.ctx, userA, *out.Cursor, 1000); len(rest) != 0 {
		t.Fatalf("changes after the reported cursor: %+v", rest)
	}
}

func TestCheckMailWaitsForLastPage(t *testing.T) {
	acct := gmailAccount("me@gmail.com")
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	before := e.apiMailbox(m.ID)
	e.clock.advance(time.Hour)
	for i := 0; i <= syncBatchSize; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("m%d@x", i), "Hi", addr("Ann", "ann@x.com"), e.clock.now().Add(time.Duration(i-syncBatchSize)*time.Second)))
	}
	acct.ExpireCursor() // Force a paginated re-list on an already live mailbox.
	if resp, b := e.do("POST", "/api/v1/mailboxes/check", userA, nil); resp.StatusCode != 200 || !e.apiMailbox(m.ID).CheckPending {
		t.Fatalf("check not queued: %d %s", resp.StatusCode, b)
	}
	w := e.s.getWorker(m.ID, userA)
	if more, err := w.step(e.ctx); err != nil || !more {
		t.Fatalf("first page: more=%v err=%v", more, err)
	}
	if first := e.apiMailbox(m.ID); first.LastSyncAt == before.LastSyncAt || !first.CheckPending || e.msgByHeader(userA, "m0@x") != nil {
		t.Fatalf("after first page: lastSyncAt=%s, pending=%v, expected one more message", first.LastSyncAt, first.CheckPending)
	}
	e.sync(m.ID)
	if e.apiMailbox(m.ID).CheckPending || e.msgByHeader(userA, "m0@x") == nil {
		t.Fatal("check should finish with the last message available")
	}
}

func TestCheckMailNow(t *testing.T) {
	work, home := imapAccount("me@example.com"), imapAccount("me@home.test")
	e := newTestEnv(t, work, home)
	wm, hm := e.addMailbox(userA, work), e.addMailbox(userA, home)
	e.sync(wm.ID)
	e.sync(hm.ID)
	drain := func() map[string]bool {
		woke := map[string]bool{}
		for _, id := range []string{wm.ID, hm.ID} {
			select {
			case <-e.s.getWorker(id, userA).wakeCh:
				woke[id] = true
			default:
			}
		}
		return woke
	}
	drain()
	var out struct {
		MailboxIDs []string `json:"mailboxIds"`
	}
	// Without a body: every mailbox of the user.
	resp, b := e.do("POST", "/api/v1/mailboxes/check", userA, nil)
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil || len(out.MailboxIDs) != 2 {
		t.Fatalf("check all: %d %s", resp.StatusCode, b)
	}
	if woke := drain(); !woke[wm.ID] || !woke[hm.ID] {
		t.Fatalf("workers woken: %v", woke)
	}
	// One mailbox; a paused one is left alone; someone else's is not found.
	resp, b = e.do("POST", "/api/v1/mailboxes/check", userA, map[string]any{"mailboxId": hm.ID})
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil || len(out.MailboxIDs) != 1 || out.MailboxIDs[0] != hm.ID {
		t.Fatalf("check one: %d %s", resp.StatusCode, b)
	}
	if woke := drain(); woke[wm.ID] || !woke[hm.ID] {
		t.Fatalf("workers woken: %v", woke)
	}
	if _, err := e.d.Store.W.Exec(`UPDATE mail_mailboxes SET paused = 1 WHERE id = ?`, hm.ID); err != nil {
		t.Fatal(err)
	}
	resp, b = e.do("POST", "/api/v1/mailboxes/check", userA, map[string]any{})
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil || len(out.MailboxIDs) != 1 || out.MailboxIDs[0] != wm.ID {
		t.Fatalf("check with a paused mailbox: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("POST", "/api/v1/mailboxes/check", userB, map[string]any{"mailboxId": wm.ID}); resp.StatusCode != 404 {
		t.Fatalf("another user's mailbox: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/v1/mailboxes/check", "", nil); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
}

func TestThreadDetailCarriesNewestStoredBody(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	acct.Deliver("INBOX", msg("n1@x", "Thread", addr("Ann", "ann@x.com"), now.Add(-2*time.Hour)))
	acct.Deliver("INBOX", msg("n2@x", "Re: Thread", addr("Ben", "ben@x.com"), now.Add(-time.Hour), replyTo("n1@x")))
	acct.SetRaw("n2@x", []byte("From: Ben <ben@x.com>\r\nSubject: Re: Thread\r\nMessage-ID: <n2@x>\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>The <b>newest</b> one</p>\r\n"))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	tid := e.threads(userA, "inbox")[0].ID
	var d struct {
		Messages   []mailapi.Message `json:"messages"`
		NewestBody *MessageBody      `json:"newestBody"`
	}
	// Not stored yet: the thread comes without it (and does not wait for the provider).
	e.d.Config.BodyCacheDays = 0
	if code := e.getJSON("/api/v1/threads/"+tid, userA, &d); code != 200 || len(d.Messages) != 2 {
		t.Fatalf("thread: %d %+v", code, d)
	}
	newest := d.Messages[1].ID
	// The read-ahead started by that request (or the person opening it) stores it.
	if _, err := e.s.messageBody(e.ctx, userA, newest, ""); err != nil {
		t.Fatal(err)
	}
	d.NewestBody = nil
	if code := e.getJSON("/api/v1/threads/"+tid, userA, &d); code != 200 || d.NewestBody == nil {
		t.Fatalf("thread with a stored newest body: %d %+v", code, d.NewestBody)
	}
	if d.NewestBody.MessageID != newest || !strings.Contains(d.NewestBody.HTML, "<b>newest</b>") {
		t.Fatalf("newest body: %+v", d.NewestBody)
	}
	direct, err := e.s.messageBody(e.ctx, userA, newest, "")
	if err != nil || jsonOf(direct) != jsonOf(d.NewestBody) {
		t.Fatalf("the inlined body differs from GET /messages/{id}/body: %v", err)
	}
}

// ─── migration 2300 on a mailbox that already exists ───

// An existing database gets its counters and label rows from the migration's
// own backfill statements. They are run here against a filled mailbox whose
// derived data was wiped (the state before the migration).
func TestMigrationBackfillsExistingMailbox(t *testing.T) {
	sqlBytes, err := os.ReadFile("../store/migrations/2300_mail_data_path.sql")
	if err != nil {
		t.Fatal(err)
	}
	var backfill []string
	for _, stmt := range strings.Split(string(sqlBytes), ";\n") {
		var lines []string
		for _, l := range strings.Split(stmt, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "--") {
				lines = append(lines, l)
			}
		}
		body := strings.TrimSpace(strings.Join(lines, "\n"))
		if strings.HasPrefix(body, "UPDATE mail_folders SET") || strings.HasPrefix(body, "INSERT OR IGNORE INTO mail_thread_labels(label_id, sort_key, thread_id)\n  SELECT j.value") {
			backfill = append(backfill, body)
		}
	}
	if len(backfill) != 3 {
		t.Fatalf("found %d backfill statements in the migration, want 3", len(backfill))
	}
	acct := gmailAccount("me@example.com")
	acct.AddFolder("Label_1", "Projects", provider.RoleCustom)
	e := newTestEnv(t, acct)
	now := e.clock.now()
	for i := 0; i < 60; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("g%d@x", i), fmt.Sprintf("Old %d", i/2), addr("A", "a@x.com"), now.Add(time.Duration(-90+i)*time.Minute),
			func(m *provider.Message) {
				m.Seen = i%3 == 0
				if i%4 == 0 {
					m.FolderRemoteIDs = []string{"INBOX", "Label_1"}
				}
			}))
	}
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	checkDerived(t, e, "before")
	if _, err := e.d.Store.W.Exec(`UPDATE mail_folders SET local_total = 0, local_unread = 0; DELETE FROM mail_thread_labels`); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range backfill {
		if _, err := e.d.Store.W.Exec(stmt); err != nil {
			t.Fatalf("%v\n%s", err, stmt)
		}
	}
	checkDerived(t, e, "after the migration's backfill")
	var labels int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_thread_labels`).Scan(&labels)
	if labels < 30 {
		t.Fatalf("only %d label rows", labels)
	}
}

// ─── recipient autocomplete (D-035) ───

func TestContactAutocompleteWithManyContacts(t *testing.T) {
	e := newTestEnv(t)
	const n = 5000
	now := store.FormatTime(e.clock.now())
	err := e.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("con_%05d", i)
			email := fmt.Sprintf("person%d@company%d.example", i, i%97)
			if _, err := tx.Exec(`INSERT INTO mail_contacts(id, user_id, name, known, message_count, sent_count, last_contacted_at, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, userA, fmt.Sprintf("Person %d Anders", i), b2i(i%10 == 0), i%60, i%7, now, now, now); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO mail_contact_emails(user_id, email, contact_id) VALUES (?, ?, ?)`, userA, email, id); err != nil {
				return err
			}
			if i%500 == 3 {
				if _, err := tx.Exec(`INSERT INTO mail_senders(user_id, email, id, vip, updated_at) VALUES (?, ?, ?, 1, ?)`, userA, email, "snd_"+id, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"an", "person42", "company7.example", ""} {
		var ds []time.Duration
		var got []Contact
		for i := 0; i < 7; i++ {
			st := time.Now()
			if got, err = e.s.searchContacts(e.ctx, userA, q, 8); err != nil {
				t.Fatal(err)
			}
			ds = append(ds, time.Since(st))
		}
		med := median(ds)
		t.Logf("contacts?q=%-18q %d results, median %v", q, len(got), med.Round(10*time.Microsecond))
		if len(got) != 8 {
			t.Fatalf("q=%q: %d results", q, len(got))
		}
		if med > 30*time.Millisecond*raceFactor {
			t.Errorf("q=%q took %v with %d contacts (budget 30ms)", q, med, n)
		}
	}
	// A VIP ranks above an otherwise equal contact.
	top, _ := e.s.searchContacts(e.ctx, userA, "person3@", 8)
	if len(top) == 0 || !top[0].VIP {
		t.Fatalf("VIP boost: %+v", top)
	}
}

// ─── leftovers of a folder reset ───

// After a UIDVALIDITY change every message of the folder is stale until it
// is matched again by Message-ID. One that is no longer on the server finds
// no match: once the folder has been read again completely it is removed,
// with its thread, its counters and its label rows.
func TestFolderResetRemovesUnmatchedMessages(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	refs := map[string]provider.MessageRef{}
	for _, id := range []string{"keep1@x", "keep2@x", "gone1@x", "gone2@x", "moved@x"} {
		refs[id] = acct.Deliver("INBOX", msg(id, "Subject "+id, addr("A", "a@x.com"), now.Add(-time.Hour)))
	}
	refs["reply@x"] = acct.Deliver("INBOX", msg("reply@x", "Re: Subject keep1@x", addr("B", "b@x.com"), now.Add(-30*time.Minute), replyTo("keep1@x")))
	acct.Deliver("Archive", msg("arch@x", "Archived", addr("A", "a@x.com"), now.Add(-2*time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	before := map[string]string{} // Message-ID → local id
	for id := range refs {
		before[id] = e.msgByHeader(userA, id).ID
	}
	goneThread := e.msgByHeader(userA, "gone1@x").ThreadID

	// The engine archives one message; the provider gives it a new identity
	// that the engine has not seen yet when the reset happens.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "r1", Type: "thread.archive", ThreadIDs: []string{e.msgByHeader(userA, "moved@x").ThreadID}}))
	e.runOps(mbx.ID)
	if m := e.msgByHeader(userA, "moved@x"); !m.Stale {
		t.Fatalf("a moved message waits for its new identity: %+v", m)
	}
	// The server restarts: new UIDVALIDITY, and two messages are not there
	// any more (one alone in its thread, one a reply in a thread that stays).
	acct.Remove(refs["gone1@x"])
	acct.Remove(refs["reply@x"])
	acct.ResetFolder("INBOX")
	acct.ResetFolder("Archive")
	seq := e.head()
	e.sync(mbx.ID)

	if e.msgByHeader(userA, "gone1@x") != nil || e.msgByHeader(userA, "reply@x") != nil {
		t.Fatal("messages that are gone at the provider are still stored")
	}
	var stale, resetting int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ? AND stale = 1`, mbx.ID).Scan(&stale)
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_folders WHERE mailbox_id = ? AND reset_at IS NOT NULL`, mbx.ID).Scan(&resetting)
	if stale != 0 || resetting != 0 {
		t.Fatalf("%d stale messages and %d folders still marked reset after the re-sync", stale, resetting)
	}
	// Everything else kept its identity (matched, not stored again).
	for _, id := range []string{"keep1@x", "keep2@x", "gone2@x", "moved@x"} {
		m := e.msgByHeader(userA, id)
		if m == nil || m.ID != before[id] || m.Stale {
			t.Fatalf("%s after the reset: %+v (was %s)", id, m, before[id])
		}
	}
	if m := e.msgByHeader(userA, "moved@x"); !m.InArchive || m.InInbox {
		t.Fatalf("the archived message: %+v", m)
	}
	checkDerived(t, e, "after the reset")
	// Folder totals equal what the provider holds.
	var fl struct{ Folders []Folder }
	e.getJSON("/api/v1/folders", userA, &fl)
	totals := map[string]int{}
	for _, f := range fl.Folders {
		totals[f.Role] = f.TotalCount
	}
	if totals["inbox"] != 3 || totals["archive"] != 2 {
		t.Fatalf("folder totals %v, the provider has 3 in the inbox and 2 archived", totals)
	}
	// Clients are told: the lone message's thread is deleted, the other
	// thread loses a message.
	cs := e.changesSince(userA, seq)
	deleted := map[string]bool{}
	for _, c := range cs {
		if c.Op == "delete" {
			deleted[c.Entity+":"+c.ID] = true
		}
	}
	if !deleted[entMessage+":"+before["gone1@x"]] || !deleted[entMessage+":"+before["reply@x"]] || !deleted[entThread+":"+goneThread] {
		t.Fatalf("deletions announced: %v", deleted)
	}
	if th := e.detail(userA, e.msgByHeader(userA, "keep1@x").ThreadID); len(th.Messages) != 1 || th.Thread.MessageCount != 1 {
		t.Fatalf("the thread that lost its reply: %+v", th.Thread)
	}

	// What must not be removed: a message that went stale after the reset
	// began (a move made meanwhile), one older than the backfill limit, and
	// anything while the adapter still has more to read.
	w := e.s.getWorker(mbx.ID, userA)
	reset := store.FormatTime(e.clock.now())
	later := store.FormatTime(e.clock.now().Add(time.Minute))
	mark := func(header string, since any) {
		t.Helper()
		if _, err := e.d.Store.W.Exec(`UPDATE mail_messages SET stale = 1, stale_since = ? WHERE mailbox_id = ? AND message_id_header = ?`, since, mbx.ID, header); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.d.Store.W.Exec(`UPDATE mail_folders SET reset_at = ? WHERE mailbox_id = ? AND role = 'inbox'`, reset, mbx.ID); err != nil {
		t.Fatal(err)
	}
	mark("keep1@x", later) // moved by the engine after the reset began
	mark("keep2@x", reset) // stale from the reset, but older than the limit below
	if err := w.dropUnmatchedStale(e.ctx, provider.SyncOptions{BackfillBefore: e.clock.now().Add(-10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if e.msgByHeader(userA, "keep1@x") == nil || e.msgByHeader(userA, "keep2@x") == nil {
		t.Fatal("a message that was not asked about was removed")
	}
	// Without the limit the one from the reset goes, the later one stays.
	if _, err := e.d.Store.W.Exec(`UPDATE mail_folders SET reset_at = ? WHERE mailbox_id = ? AND role = 'inbox'`, reset, mbx.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.dropUnmatchedStale(e.ctx, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if e.msgByHeader(userA, "keep1@x") == nil || e.msgByHeader(userA, "keep2@x") != nil {
		t.Fatalf("after the full pass: keep1 %v keep2 %v", e.msgByHeader(userA, "keep1@x") != nil, e.msgByHeader(userA, "keep2@x") != nil)
	}
	checkDerived(t, e, "after removing leftovers")
}

// A provider that allows a single connection per account refuses the second
// one. Opening a message then uses the sync connection, and the engine does
// not try a new login for every message (a server that counts failed logins
// may lock the account); it tries again after fetchShareFor.
func TestBodiesWhenProviderAllowsOneConnection(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.MaxConns = 1
	e := newTestEnv(t, acct)
	for i := 0; i < 6; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("one%d@x", i), fmt.Sprintf("Mail %d", i), addr("Ann", "ann@x.com"), e.clock.now().Add(-time.Duration(i+1)*time.Hour)))
	}
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.s.bgWG.Wait() // read-ahead / prefetch started by the sync
	logins := func() int { acct.Count(); return acct.Logins }
	for i := 0; i < 6; i++ {
		m := e.msgByHeader(userA, fmt.Sprintf("one%d@x", i))
		if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || b.Text == "" {
			t.Fatalf("body %d with one connection: %+v %v", i, b, err)
		}
	}
	if n := logins(); n != 1 {
		t.Fatalf("%d refused logins for six bodies, want 1", n)
	}
	// Later the second connection is tried again (the limit may be gone).
	acct.MaxConns = 0
	acct.Deliver("INBOX", msg("later@x", "Later", addr("Ann", "ann@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	e.s.bgWG.Wait()
	e.clock.advance(fetchShareFor + time.Minute)
	m := e.msgByHeader(userA, "later@x")
	if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || b.Text == "" {
		t.Fatalf("body after the pause: %+v %v", b, err)
	}
	if w := e.s.getWorker(mbx.ID, userA); w.sharingSyncConn() {
		t.Fatal("still sharing the sync connection after a successful second connection")
	}
}

// New mail whose announcement was interrupted (the Hub stopped between
// storing it and running rules) is announced, ruled and notified at the next
// sync step, exactly once.
func TestNewMailAnnouncedAfterInterruption(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	rules := &ruleAuto{e: e, archive: "news@shop.test"}
	e.s.auto, e.s.cmds = rules, rules
	acct.Deliver("INBOX", msg("old@x", "Old", addr("Ann", "ann@x.com"), e.clock.now().Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.notes.take()

	seq := e.head()
	e.s.stopBeforeAnnounce = true
	acct.Deliver("INBOX", msg("promo@x", "Sale", addr("Shop", "news@shop.test"), e.clock.now()))
	acct.Deliver("INBOX", msg("hello@x", "Hello", addr("Ben", "ben@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	e.s.stopBeforeAnnounce = false
	hello := e.msgByHeader(userA, "hello@x")
	if hello == nil {
		t.Fatal("not stored")
	}
	if st := threadStates(e.changesSince(userA, seq), hello.ThreadID); len(st) != 0 {
		t.Fatalf("announced although interrupted: %v", st)
	}
	e.notes.take() // whatever the interrupted step decided is gone with the process
	var pending int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_unsettled WHERE mailbox_id = ?`, mbx.ID).Scan(&pending)
	if pending != 2 {
		t.Fatalf("%d messages remembered as unannounced, want 2", pending)
	}

	// The next step (after a restart: the rows are in the database) finishes it.
	e.sync(mbx.ID)
	cs := e.changesSince(userA, seq)
	if st := threadStates(cs, hello.ThreadID); len(st) != 1 || !st[0] {
		t.Fatalf("recovered mail announced %v, want once in the inbox", st)
	}
	promo := e.msgByHeader(userA, "promo@x")
	if promo.InInbox {
		t.Fatal("the rule did not run for the recovered mail")
	}
	if st := threadStates(cs, promo.ThreadID); contains(boolStrings(st), "true") {
		t.Fatalf("a mail the rule archived was announced in the inbox: %v", st)
	}
	if notes := e.notes.take(); len(notes) != 1 || notes[0].MessageID != hello.ID {
		t.Fatalf("notifications after recovery: %+v", notes)
	}
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_unsettled`).Scan(&pending)
	if pending != 0 {
		t.Fatalf("%d unannounced rows left", pending)
	}
	seq = e.head()
	e.sync(mbx.ID)
	if st := threadStates(e.changesSince(userA, seq), hello.ThreadID); len(st) != 0 {
		t.Fatalf("announced twice: %v", st)
	}
	if notes := e.notes.take(); len(notes) != 0 {
		t.Fatalf("notified twice: %+v", notes)
	}
}

// The end of a backfill or resync invalidates lists and counts once even when
// this process stored nothing in it: a Hub restarted after the last history
// was stored still has to tell clients that their lists are incomplete.
func TestEndOfBackfillInvalidatesAfterRestart(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	acct.Deliver("INBOX", msg("a@x", "A", addr("Ann", "ann@x.com"), e.clock.now().Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	// Restarted in the middle of a resync whose history was all stored
	// already: the next step stores nothing and ends it.
	if _, err := e.d.Store.W.Exec(`UPDATE mail_mailboxes SET resyncing = 1 WHERE id = ?`, mbx.ID); err != nil {
		t.Fatal(err)
	}
	e.s.stopAllWorkers() // the in-memory flags are gone with the process
	seq := e.head()
	e.sync(mbx.ID)
	got := map[string]int{}
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == entInvalidate {
			got[c.ID]++
		}
	}
	if got["threads"] != 1 || got["counts"] != 1 {
		t.Fatalf("invalidations at the end of the resync: %v, want threads and counts once", got)
	}
}
