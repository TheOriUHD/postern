package mail

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// The engine performance test fills a mailbox the way production does
// (adapter → Sink → SQLite: no hand-written rows, no ANALYZE in the test)
// and asserts the interactive budgets on the result:
//
//	open a thread            <   5 ms
//	one command              <  20 ms
//	ten commands, one POST   < 100 ms
//	GET /counts              <  20 ms
//	a page of any list       <  30 ms
//	a search                 < 150 ms
//	backfill cost / message  flat as the mailbox grows
//
// Everything is measured twice: as production leaves the database (with the
// planner statistics its own maintenance wrote), and again with the
// statistics deleted, because the hot queries must not depend on them (a
// mailbox that is still filling up has none worth the name).
//
// The size is perfMessages: 25,000, the mailbox the budgets were set for.
// POSTERN_PERF_MESSAGES overrides it (the race detector runs a smaller one).
const perfMessages = 25000

func perfSize(t testing.TB) int {
	if v := os.Getenv("POSTERN_PERF_MESSAGES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2000 {
			t.Fatalf("POSTERN_PERF_MESSAGES=%q: want a number >= 2000", v)
		}
		return n
	}
	if raceFactor > 1 {
		return perfMessages / raceFactor
	}
	return perfMessages
}

// perfCorpus delivers n messages shaped like a real mailbox: mostly
// single-message threads, every 50th message starts a 5-message
// conversation, 45% of the mail is still in the inbox, a little is unread,
// about 300 senders in 40 domains, 20 messages in a small folder. It returns
// the Message-IDs of one single-message thread and of the first message of
// one 5-message thread.
func perfCorpus(acct *fakeprovider.Account, n int, now time.Time) (single, conv string) {
	acct.AddFolder("Receipts", "Receipts", provider.RoleCustom)
	base := now.Add(-time.Duration(n) * 30 * time.Minute)
	words := []string{"invoice", "meeting", "release", "holiday", "contract", "review", "budget", "launch"}
	i := 0
	for i < n {
		at := base.Add(time.Duration(i) * 30 * time.Minute)
		folder := "INBOX"
		switch {
		case i%1250 == 7:
			folder = "Receipts"
		case i%20 >= 9:
			folder = "Archive"
		}
		from := addr(fmt.Sprintf("Sender %d", i%300), fmt.Sprintf("s%d@d%d.example", i%300, i%40))
		k := i
		opt := func(m *provider.Message) {
			m.Seen = k%400 != 0
			m.Snippet = fmt.Sprintf("lorem ipsum %s number %d", words[k%len(words)], k)
			if k == n/3 {
				m.Snippet += " zanzibar" // a word that occurs once
			}
		}
		id := fmt.Sprintf("p%d@perf", i)
		if i%50 == 0 && i+5 <= n {
			subj := fmt.Sprintf("Planning topic%d round %d", i%100, i)
			acct.Deliver(folder, msg(id, subj, from, at, opt))
			for j := 1; j < 5; j++ {
				acct.Deliver(folder, msg(fmt.Sprintf("p%d@perf", i+j), "Re: "+subj, from, at.Add(time.Duration(j)*time.Minute), opt,
					replyTo(fmt.Sprintf("p%d@perf", i+j-1), id)))
			}
			if i >= n/2 && conv == "" {
				conv = id
			}
			i += 5
			continue
		}
		acct.Deliver(folder, msg(id, fmt.Sprintf("Update %d about topic%d", i, i%100), from, at, opt))
		if i >= n/2 && single == "" && folder == "INBOX" {
			single = id
		}
		i++
	}
	return single, conv
}

// ciSlack loosens the wall-clock budgets on shared CI runners (GitHub's arm64 machines are several
// times slower than a laptop and noisy). Local runs and the release script keep the real budgets.
var ciSlack = func() time.Duration {
	if os.Getenv("CI") != "" {
		return 4
	}
	return 1
}()

func median(ds []time.Duration) time.Duration {
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	return ds[len(ds)/2]
}

func TestEnginePerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if raceFactor > 1 {
		// Wall-clock budgets mean nothing under the race detector (10-40x
		// slower, and the smaller mailbox it forces gives too few samples).
		// The same code paths run race-checked in the other tests.
		t.Skip("timing test: skipped under the race detector")
	}
	n := perfSize(t)
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	single, conv := perfCorpus(acct, n, e.clock.now())
	mbx := e.addMailbox(userA, acct)

	// Backfill step by step (what the worker loop does) and record what one
	// stored message costs as the mailbox grows.
	w := e.s.getWorker(mbx.ID, userA)
	var steps []time.Duration
	// Meanwhile someone triages: a command every 20 ms. There is one writer,
	// so this measures how long a command waits behind the backfill.
	stopTriage := make(chan struct{})
	triaged := make(chan []time.Duration, 1)
	start := time.Now()
	for {
		st := time.Now()
		more, err := w.step(e.ctx)
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		steps = append(steps, time.Since(st))
		if len(steps) == 1 {
			first := e.threads(userA, "inbox")
			go func() {
				var waits []time.Duration
				for i := 0; ; i++ {
					select {
					case <-stopTriage:
						triaged <- waits
						return
					case <-time.After(20 * time.Millisecond):
					}
					st := time.Now()
					res, err := e.s.Exec(e.ctx, userA, "dev", []mailapi.Command{{ID: fmt.Sprintf("triage-%d", i), Type: "thread.flag",
						ThreadIDs: []string{first[i%len(first)].ID}, Flagged: bp(i%2 == 0)}})
					if err == nil && len(res) == 1 && res[0].OK {
						waits = append(waits, time.Since(st))
					}
				}
			}()
		}
		if !more {
			break
		}
	}
	total := time.Since(start)
	close(stopTriage)
	waits := <-triaged
	switch {
	case len(waits) < 20 && raceFactor > 1:
		// Under the race detector each command waits about a second behind a
		// backfill batch, so too few fit in to judge a percentile.
		t.Logf("only %d commands ran during the backfill (race detector): wait budget not checked", len(waits))
	case len(waits) < 20:
		t.Fatalf("only %d commands ran during the backfill", len(waits))
	default:
		sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
		p50, p95 := waits[len(waits)/2], waits[len(waits)*95/100]
		t.Logf("commands during the backfill: %d, median %v, 95%% under %v, slowest %v", len(waits),
			p50.Round(100*time.Microsecond), p95.Round(100*time.Microsecond), waits[len(waits)-1].Round(100*time.Microsecond))
		if p95 > 100*time.Millisecond*raceFactor*ciSlack {
			t.Errorf("a command waits %v (95th percentile) behind the backfill, budget %v", p95, 100*time.Millisecond*raceFactor*ciSlack)
		}
	}
	var stored int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&stored)
	if stored != n {
		t.Fatalf("stored %d of %d messages", stored, n)
	}
	// Per-message cost in the first and the last fifth of the backfill (the
	// final step also finishes the backfill, so it is left out).
	perMsg := func(part []time.Duration) time.Duration {
		var sum time.Duration
		for _, d := range part {
			sum += d
		}
		return sum / time.Duration(len(part)*syncBatchSize)
	}
	body := steps[:len(steps)-1]
	fifth := len(body) / 5
	if fifth < 1 {
		t.Fatalf("too few backfill steps (%d) to compare", len(body))
	}
	early, late := perMsg(body[:fifth]), perMsg(body[len(body)-fifth:])
	t.Logf("backfill: %d messages in %v; %v per message at the start, %v at the end (x%.2f)",
		n, total.Round(time.Millisecond), early.Round(time.Microsecond), late.Round(time.Microsecond), float64(late)/float64(early))
	if late > early*2 {
		t.Errorf("backfill slows down as the mailbox grows: %v per message at the start, %v at the end", early, late)
	}
	// Production wrote the planner statistics itself.
	if !e.d.Store.HasStats(e.ctx, "mail_messages") || !e.d.Store.HasStats(e.ctx, "mail_threads") {
		t.Fatal("the backfill left no planner statistics behind")
	}
	checkDerived(t, e, "after the backfill")

	// A little state the views and counts need: a tag, snoozed and follow-up
	// conversations.
	inbox := e.threads(userA, "inbox")
	if len(inbox) < 200 {
		t.Fatalf("inbox has %d threads", len(inbox))
	}
	var tag Tag
	if r, b := e.do("POST", "/api/v1/tags", userA, map[string]any{"name": "Later"}); r.StatusCode != 200 || json.Unmarshal(b, &tag) != nil {
		t.Fatalf("create tag: %d %s", r.StatusCode, b)
	}
	ids := func(from, to int) []string {
		var out []string
		for _, th := range inbox[from:to] {
			out = append(out, th.ID)
		}
		return out
	}
	e.mustOK(e.exec(userA,
		mailapi.Command{ID: "prep-tag", Type: "thread.tag", ThreadIDs: ids(150, 170), TagID: tag.ID, Add: bp(true)},
		mailapi.Command{ID: "prep-snooze", Type: "thread.snooze", ThreadIDs: ids(170, 173), Until: sp(store.FormatTime(e.clock.now().Add(24 * time.Hour)))},
		mailapi.Command{ID: "prep-follow", Type: "thread.followUp", ThreadIDs: ids(173, 176), At: sp(store.FormatTime(e.clock.now().Add(24 * time.Hour)))}))
	var inboxFolder, smallFolder string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND role = 'inbox'`, mbx.ID).Scan(&inboxFolder)
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND remote_id = 'Receipts'`, mbx.ID).Scan(&smallFolder)
	one := e.msgByHeader(userA, single)
	five := e.msgByHeader(userA, conv)
	if one == nil || five == nil || inboxFolder == "" || smallFolder == "" {
		t.Fatal("corpus incomplete")
	}

	cmdN := 0
	nextCmd := func(typ string, read bool) mailapi.Command {
		c := mailapi.Command{ID: fmt.Sprintf("perf-%d", cmdN), Type: typ, ThreadIDs: []string{inbox[cmdN%140].ID}}
		if typ == "thread.markRead" {
			c.Read = bp(read)
		}
		cmdN++
		return c
	}
	post := func(cmds ...mailapi.Command) error {
		resp, b := e.do("POST", "/api/v1/commands", userA, map[string]any{"commands": cmds})
		if resp.StatusCode != 200 {
			return fmt.Errorf("status %d: %s", resp.StatusCode, b)
		}
		if strings.Contains(string(b), `"ok":false`) {
			return fmt.Errorf("command failed: %s", b)
		}
		return nil
	}
	list := func(q listQuery, want int) func(int) error {
		return func(int) error {
			p, err := e.s.listThreads(e.ctx, userA, q)
			if err == nil && len(p.Threads) < want {
				err = fmt.Errorf("%d threads, want at least %d", len(p.Threads), want)
			}
			return err
		}
	}

	measureAll := func(label string) {
		measure := func(name string, budget time.Duration, runs int, fn func(i int) error) {
			t.Helper()
			ds := make([]time.Duration, 0, runs)
			for i := 0; i < runs; i++ {
				st := time.Now()
				if err := fn(i); err != nil {
					t.Fatalf("%s (%s): %v", name, label, err)
				}
				ds = append(ds, time.Since(st))
			}
			med := median(ds)
			t.Logf("%-16s %-34s %10v   (budget %v)", label, name, med.Round(10*time.Microsecond), budget)
			if med > budget*raceFactor*ciSlack {
				t.Errorf("%s (%s) took %v (budget %v)", name, label, med, budget*raceFactor*ciSlack)
			}
		}
		measure("open thread (1 message)", 5*time.Millisecond, 15, func(int) error {
			d, err := e.s.ThreadDetail(e.ctx, userA, one.ThreadID)
			if err == nil && len(d.Messages) != 1 {
				err = fmt.Errorf("%d messages", len(d.Messages))
			}
			return err
		})
		measure("open thread (5 messages)", 5*time.Millisecond, 15, func(int) error {
			d, err := e.s.ThreadDetail(e.ctx, userA, five.ThreadID)
			if err == nil && len(d.Messages) != 5 {
				err = fmt.Errorf("%d messages", len(d.Messages))
			}
			return err
		})
		measure("one command (markRead)", 20*time.Millisecond, 9, func(i int) error { return post(nextCmd("thread.markRead", i%2 == 0)) })
		measure("one command (flag)", 20*time.Millisecond, 9, func(i int) error {
			c := nextCmd("thread.flag", false)
			c.Flagged = bp(i%2 == 0)
			return post(c)
		})
		measure("ten commands in one request", 100*time.Millisecond, 5, func(i int) error {
			var cmds []mailapi.Command
			for k := 0; k < 10; k++ {
				cmds = append(cmds, nextCmd("thread.markRead", i%2 == 1))
			}
			return post(cmds...)
		})
		measure("one command, 30 threads", 100*time.Millisecond, 5, func(i int) error {
			c := nextCmd("thread.markRead", i%2 == 0)
			c.ThreadIDs = ids(0, 30)
			return post(c)
		})
		measure("counts", 20*time.Millisecond, 9, func(int) error {
			c, err := e.s.counts(e.ctx, userA, "", "")
			if err == nil && (c.Views["inbox"].Total == 0 || c.Tags[tag.ID].Total != 20 || c.Views["snoozed"].Total != 3) {
				err = fmt.Errorf("counts %s", jsonOf(c))
			}
			return err
		})
		measure("counts (one mailbox)", 20*time.Millisecond, 9, func(int) error {
			_, err := e.s.counts(e.ctx, userA, "", mbx.ID)
			return err
		})
		measure("folders (bootstrap)", 20*time.Millisecond, 9, func(int) error {
			f, err := e.s.allFolders(e.ctx, userA)
			if err == nil && len(f) < 6 {
				err = fmt.Errorf("%d folders", len(f))
			}
			return err
		})
		page1, err := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Limit: 50})
		if err != nil || page1.NextCursor == nil {
			t.Fatalf("inbox page: %v", err)
		}
		measure("inbox, first page", 30*time.Millisecond, 9, list(listQuery{View: "inbox", Limit: 50}, 50))
		measure("inbox, second page", 30*time.Millisecond, 9, list(listQuery{View: "inbox", Limit: 50, Cursor: *page1.NextCursor}, 50))
		measure("inbox, one category", 30*time.Millisecond, 9, list(listQuery{View: "inbox", Split: "newsletters", Limit: 50}, 0))
		measure("inbox, one mailbox", 30*time.Millisecond, 9, list(listQuery{View: "inbox", Mailbox: mbx.ID, Limit: 50}, 50))
		measure("archive", 30*time.Millisecond, 9, list(listQuery{View: "archive", Limit: 50}, 50))
		measure("folder: inbox", 30*time.Millisecond, 9, list(listQuery{View: "folder:" + inboxFolder, Limit: 50}, 50))
		measure("folder: 20 messages", 30*time.Millisecond, 9, list(listQuery{View: "folder:" + smallFolder, Limit: 50}, n/1250))
		measure("tag: 20 threads", 30*time.Millisecond, 9, list(listQuery{View: "tag:" + tag.ID, Limit: 50}, 20))
		measure("snoozed (3 threads)", 30*time.Millisecond, 9, list(listQuery{View: "snoozed", Limit: 50}, 3))
		measure("follow-ups (3 threads)", 30*time.Millisecond, 9, list(listQuery{View: "followups", Limit: 50}, 3))
		measure("search: a rare word", 150*time.Millisecond, 7, list(listQuery{View: "search", Q: "zanzibar", Limit: 50}, 1))
		measure("search: a word in every mail", 150*time.Millisecond, 7, list(listQuery{View: "search", Q: "lorem", Limit: 50}, 50))
		measure("search: a short prefix", 150*time.Millisecond, 7, list(listQuery{View: "search", Q: "in", Limit: 50}, 50))
		measure("search: from:domain", 150*time.Millisecond, 7, list(listQuery{View: "search", Q: "from:@d7.example", Limit: 50}, 50))
		measure("search: is:unread word", 150*time.Millisecond, 7, list(listQuery{View: "search", Q: "is:unread invoice", Limit: 50}, 1))
		measure("contacts: autocomplete", 30*time.Millisecond, 9, func(int) error {
			cs, err := e.s.searchContacts(e.ctx, userA, "sender 1", 8)
			if err == nil && len(cs) != 8 {
				err = fmt.Errorf("%d contacts", len(cs))
			}
			return err
		})
	}
	measureAll("with statistics")

	// The same without planner statistics: delete them and make every
	// connection forget what it loaded (a schema change does that).
	if _, err := e.d.Store.W.Exec(`DELETE FROM main.sqlite_stat1; ANALYZE main.sqlite_schema; CREATE TABLE main.perf_forget (x); DROP TABLE main.perf_forget;
		DELETE FROM mail.sqlite_stat1; ANALYZE mail.sqlite_schema; CREATE TABLE mail.perf_forget (x); DROP TABLE mail.perf_forget`); err != nil {
		t.Fatal(err)
	}
	if e.d.Store.HasStats(e.ctx, "mail_messages") {
		t.Fatal("statistics still there")
	}
	measureAll("no statistics")
	checkDerived(t, e, "after the measurements")
}
