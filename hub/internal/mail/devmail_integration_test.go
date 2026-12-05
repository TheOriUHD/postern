package mail

import (
	"fmt"
	"net"
	"net/mail"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/providers"
	"postern/hub/internal/providers/devmail"

	goimap "github.com/emersion/go-imap/v2"
)

// TestRealIMAPAdapterAgainstDevmail drives the real IMAP adapter (from
// internal/providers) against the in-process devmail server end to end.
func TestRealIMAPAdapterAgainstDevmail(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	st := devmail.NewStore()
	devmail.Seed(st, devmail.SeedOptions{PerAccount: 120})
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
	email := devmail.DefaultAccounts[0]
	resp, b := e.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "password", "email": email, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": ih, "port": ip, "security": "none"}, "smtp": map[string]any{"host": sh, "port": spt, "security": "none"}})
	if resp.StatusCode != 200 {
		t.Fatalf("add mailbox: %d %s", resp.StatusCode, b)
	}
	var mbx Mailbox
	_ = jsonUnmarshal(b, &mbx)
	e.sync(mbx.ID)
	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusLive || !m.BackfillDone {
		t.Fatalf("status %s done=%v err=%s", m.Status, m.BackfillDone, m.LastError)
	}
	var stored int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&stored)
	inbox := e.threads(userA, "inbox")
	if stored < 50 || len(inbox) == 0 {
		t.Fatalf("stored %d messages, %d inbox threads", stored, len(inbox))
	}
	t.Logf("devmail: %d messages, %d inbox threads", stored, len(inbox))

	// New mail arrives in INBOX (live).
	u := st.User(email)
	in, _ := u.Mailbox("INBOX")
	raw, msgID := devmail.NewMessage(mail.Address{Name: "Zed", Address: "zed@elsewhere.test"}, []mail.Address{{Address: email}}, nil,
		"Integration hello", "Body text for the integration test", "", "", time.Now())
	in.Append(raw, nil, time.Now())
	e.sync(mbx.ID)
	nm := e.msgByHeader(userA, trimBrackets(msgID))
	if nm == nil || !nm.InInbox {
		t.Fatalf("new message not synced (id %s)", msgID)
	}
	if len(e.notes.take()) == 0 {
		t.Fatal("new mail did not notify")
	}
	// Mark read + archive through commands; the provider state follows.
	e.mustOK(e.exec(userA,
		mailapi.Command{ID: "i1", Type: "thread.markRead", ThreadIDs: []string{nm.ThreadID}, Read: bp(true)},
		mailapi.Command{ID: "i2", Type: "thread.archive", ThreadIDs: []string{nm.ThreadID}}))
	e.runOps(mbx.ID)
	if n := e.opCount(mbx.ID); n != 0 {
		var lastErr string
		_ = e.d.Store.R.QueryRow(`SELECT last_error FROM mail_ops WHERE mailbox_id = ?`, mbx.ID).Scan(&lastErr)
		t.Fatalf("%d ops left: %s", n, lastErr)
	}
	arch, _ := u.Mailbox("Archive")
	found := false
	for _, mi := range arch.Messages() {
		if r, ok := arch.Raw(goimap.UID(mi.UID)); ok && containsBytes(r, "Integration hello") {
			found = true
			for _, f := range mi.Flags {
				_ = f
			}
		}
	}
	if !found {
		t.Fatal("message not moved to Archive at the provider")
	}
	e.sync(mbx.ID)
	after := e.msgByHeader(userA, trimBrackets(msgID))
	if after == nil || after.ID != nm.ID || !after.InArchive || after.InInbox || !after.Seen || after.Stale {
		t.Fatalf("after archive+sync: %+v", after)
	}
	// Another client flags a message in the inbox.
	msgs := in.Messages()
	if len(msgs) == 0 {
		t.Fatal("empty inbox")
	}
	in.SetFlags(goimap.UID(msgs[0].UID), goimap.StoreFlagsAdd, goimap.FlagFlagged)
	e.sync(mbx.ID)
	if got := e.threads(userA, "starred"); len(got) == 0 {
		t.Fatal("remote flag not synced")
	}
	// UIDVALIDITY reset keeps local data.
	var before int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&before)
	in.ResetUIDValidity(in.UIDValidity() + 1000)
	e.sync(mbx.ID)
	var afterN, staleN int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*), COALESCE(SUM(stale), 0) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&afterN, &staleN)
	if afterN != before || staleN != 0 {
		t.Fatalf("after UIDVALIDITY reset: %d messages (was %d), %d stale", afterN, before, staleN)
	}
	// Bodies are fetched on demand through the real adapter.
	b2, err := e.s.messageBody(e.ctx, userA, inbox[0].ID, "")
	_ = b2
	if err == nil {
		t.Log("thread id passed as message id unexpectedly succeeded")
	}
	d := e.detail(userA, inbox[0].ID)
	body, err := e.s.messageBody(e.ctx, userA, d.Messages[len(d.Messages)-1].ID, "")
	if err != nil || (body.HTML == "" && body.Text == "") {
		t.Fatalf("body via real adapter: %+v %v", body, err)
	}
}

func splitHP(t *testing.T, addr string) (string, int) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(p)
	return h, n
}

func trimBrackets(s string) string {
	if len(s) > 1 && s[0] == '<' && s[len(s)-1] == '>' {
		return s[1 : len(s)-1]
	}
	return s
}

func containsBytes(b []byte, s string) bool { return indexOf(string(b), s) >= 0 }

// TestDevmailLargeMailbox backfills a large devmail mailbox through the real
// IMAP adapter and times the API over HTTP: the setup the numbers in
// the published speed measurements were taken with. It needs a few hundred MB
// of memory and about a minute, so it only runs when asked:
//
//	POSTERN_PERF_DEVMAIL=25000 go test -run TestDevmailLargeMailbox -v ./internal/mail/
func TestDevmailLargeMailbox(t *testing.T) {
	per, _ := strconv.Atoi(os.Getenv("POSTERN_PERF_DEVMAIL"))
	if per < 1000 {
		t.Skip("set POSTERN_PERF_DEVMAIL=<messages per account> to run")
	}
	st := devmail.NewStore()
	devmail.Seed(st, devmail.SeedOptions{PerAccount: per, FillDays: 1500})
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	e := newTestEnv(t)
	e.s.providers = providers.Registry()
	e.clock.t = time.Now().UTC()
	e.d.Config.BodyCacheDays = 0 // headers only: this measures the mailbox, not downloads
	ih, ip := splitHP(t, ln.Addr().String())
	email := devmail.DefaultAccounts[0]
	resp, b := e.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "password", "email": email, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": ih, "port": ip, "security": "none"}, "smtp": map[string]any{"host": ih, "port": ip, "security": "none"}})
	if resp.StatusCode != 200 {
		t.Fatalf("add mailbox: %d %s", resp.StatusCode, b)
	}
	var mbx Mailbox
	_ = jsonUnmarshal(b, &mbx)
	start := time.Now()
	e.sync(mbx.ID)
	var stored, threads int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&stored)
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_threads WHERE user_id = ?`, userA).Scan(&threads)
	t.Logf("backfill through IMAP: %d messages, %d threads in %v", stored, threads, time.Since(start).Round(time.Millisecond))
	checkDerived(t, e, "after the backfill")

	inbox := e.threads(userA, "inbox")
	if len(inbox) < 150 {
		t.Fatalf("inbox: %d threads", len(inbox))
	}
	var multi string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_threads WHERE user_id = ? AND message_count >= 4 ORDER BY sort_key DESC LIMIT 1`, userA).Scan(&multi)
	timeIt := func(name string, budget time.Duration, runs int, fn func(i int) (int, []byte)) {
		t.Helper()
		ds := make([]time.Duration, 0, runs)
		for i := 0; i < runs; i++ {
			st := time.Now()
			code, body := fn(i)
			ds = append(ds, time.Since(st))
			if code != 200 || strings.Contains(string(body), `"ok":false`) {
				t.Fatalf("%s: %d %.200s", name, code, body)
			}
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		t.Logf("%-40s min %8v  median %8v   (budget %v)", name, ds[0].Round(10*time.Microsecond), ds[len(ds)/2].Round(10*time.Microsecond), budget)
		if ds[len(ds)/2] > budget*raceFactor {
			t.Errorf("%s: median %v over the budget of %v", name, ds[len(ds)/2], budget)
		}
	}
	get := func(path string) func(int) (int, []byte) {
		return func(int) (int, []byte) {
			r, b := e.do("GET", path, userA, nil)
			return r.StatusCode, b
		}
	}
	n := 0
	cmds := func(k int) func(int) (int, []byte) {
		return func(i int) (int, []byte) {
			var list []map[string]any
			for j := 0; j < k; j++ {
				list = append(list, map[string]any{"id": fmt.Sprintf("big-%d", n), "type": "thread.markRead", "threadIds": []string{inbox[n%140].ID}, "read": i%2 == 0})
				n++
			}
			r, b := e.do("POST", "/api/v1/commands", userA, map[string]any{"commands": list})
			return r.StatusCode, b
		}
	}
	timeIt("GET /threads/{id} (1 message)", 5*time.Millisecond, 15, get("/api/v1/threads/"+inbox[60].ID))
	if multi != "" {
		timeIt("GET /threads/{id} (4+ messages)", 5*time.Millisecond, 15, get("/api/v1/threads/"+multi))
	}
	timeIt("POST /commands, one markRead", 20*time.Millisecond, 9, cmds(1))
	timeIt("POST /commands, ten markRead", 100*time.Millisecond, 5, cmds(10))
	timeIt("GET /counts", 20*time.Millisecond, 9, get("/api/v1/counts"))
	timeIt("GET /counts?mailbox=", 20*time.Millisecond, 9, get("/api/v1/counts?mailbox="+mbx.ID))
	timeIt("GET /threads?view=inbox", 30*time.Millisecond, 9, get("/api/v1/threads?view=inbox&limit=50"))
	timeIt("GET /sync/bootstrap parts (folders)", 30*time.Millisecond, 9, get("/api/v1/folders"))
	timeIt("GET /threads?view=search&q=lorem", 150*time.Millisecond, 5, get("/api/v1/threads?view=search&q=lorem&limit=50"))
	timeIt("GET /threads?view=search&q=migration", 150*time.Millisecond, 5, get("/api/v1/threads?view=search&q=migration&limit=50"))
}
