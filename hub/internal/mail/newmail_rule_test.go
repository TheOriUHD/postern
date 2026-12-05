package mail

import (
	"context"
	"net/mail"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
	"postern/hub/internal/providers/devmail"

	goimap "github.com/emersion/go-imap/v2"
)

// The new-mail rule (notify.go isNewMail): only a message that is genuinely
// new to the user notifies, runs "new mail" rules and counts as new. These
// tests drive the real IMAP adapter against the in-process devmail server, in
// Hub watch mode, Hub full mode and on a device engine whose Hub is away.

const (
	nmMe    = "me@dev.test"
	nmMe2   = "me2@dev.test"
	nmRuled = "rules@shop.test"
)

// nmRules records every "new mail" rule run (by Message-ID) and archives mail
// from nmRuled, asking for a notification anyway (so a rule that moves new
// mail is visible in the notification count).
type nmRules struct {
	e    *testEnv
	mu   sync.Mutex
	runs []string
}

func (r *nmRules) OnNewMessages(ctx context.Context, userID string, ids []string) (map[string]mailapi.RuleOutcome, error) {
	out := map[string]mailapi.RuleOutcome{}
	for _, id := range ids {
		m, err := r.e.s.Message(ctx, userID, id)
		if err != nil {
			continue
		}
		r.mu.Lock()
		r.runs = append(r.runs, m.MessageIDHeader)
		r.mu.Unlock()
		if m.From.Email != nmRuled {
			continue
		}
		res, _ := r.e.s.Exec(ctx, userID, "rules", []mailapi.Command{{ID: "rule:" + id, Type: "thread.archive", ThreadIDs: []string{m.ThreadID}}})
		if len(res) == 1 && res[0].OK {
			out[id] = mailapi.RuleOutcome{Matched: []string{"rul_1"}, Notify: "always"}
		}
	}
	return out, nil
}

func (r *nmRules) HandleCommand(context.Context, string, mailapi.Command) (any, error) {
	return nil, nil
}

func (r *nmRules) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.runs
	r.runs = nil
	return out
}

type nmEnv struct {
	*testEnv
	t        *testing.T
	mode     string
	st       *devmail.Store
	host     string
	port     int
	smtpPort int
	seq      int // makes Message-IDs unique (devmail derives them from the date)
	rules    *nmRules
	mbx      map[string]string // email → mailbox id
}

// newNMEnv starts devmail with two accounts and a Hub in mode (watch: the
// web app was never used, so nothing outside the recent inbox is kept).
func newNMEnv(t *testing.T, mode string) *nmEnv {
	t.Helper()
	st := devmail.NewStore()
	devmail.CreateAccount(st, nmMe, devmail.DefaultPassword)
	devmail.CreateAccount(st, nmMe2, devmail.DefaultPassword)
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
	h, p := splitHP(t, ln.Addr().String())
	_, sp := splitHP(t, sln.Addr().String())
	n := &nmEnv{testEnv: e, t: t, mode: mode, st: st, host: h, port: p, smtpPort: sp, mbx: map[string]string{}}
	n.setup(e)
	return n
}

// setup wires a (new) Service: real IMAP adapter, real time, rule recorder.
func (n *nmEnv) setup(e *testEnv) {
	e.s.providers = providers.Registry()
	e.s.now = func() time.Time { return time.Now().UTC() }
	e.s.sched.now = e.s.now
	if n.mode == modeWatch {
		e.d.Activity = &fakeActivity{last: map[string]time.Time{}}
	}
	if n.rules == nil {
		n.rules = &nmRules{e: e}
	}
	n.rules.e = e
	e.s.auto, e.s.cmds = n.rules, n.rules
}

// restart replaces the Service with a new one over the same database, as a
// Hub restart does (nothing in memory survives).
func (n *nmEnv) restart() {
	n.t.Helper()
	n.s.stopAllWorkers()
	s, err := NewWithOptions(n.d, providers.Registry(), mailapi.Options{Mode: mailapi.ModeHub})
	if err != nil {
		n.t.Fatal(err)
	}
	n.s = s
	n.setup(n.testEnv)
	n.t.Cleanup(s.stopAllWorkers)
}

func (n *nmEnv) add(email string) string {
	n.t.Helper()
	resp, b := n.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "password", "email": email, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": n.host, "port": n.port, "security": "none"},
		"smtp": map[string]any{"host": n.host, "port": n.smtpPort, "security": "none"}})
	if resp.StatusCode != 200 {
		n.t.Fatalf("add mailbox: %d %s", resp.StatusCode, b)
	}
	var m Mailbox
	_ = jsonUnmarshal(b, &m)
	n.mbx[email] = m.ID
	n.sync(m.ID)
	if got := n.s.syncMode(n.ctx, userA); got != n.mode {
		n.t.Fatalf("mode %s, want %s", got, n.mode)
	}
	return m.ID
}

func (n *nmEnv) box(email, name string) *devmail.Mailbox {
	n.t.Helper()
	b, err := n.st.User(email).Mailbox(name)
	if err != nil {
		n.t.Fatal(err)
	}
	return b
}

// deliver appends a message (Date header date, INTERNALDATE internal) and
// returns its Message-ID without brackets.
func (n *nmEnv) deliver(email, folder, from, subject string, date, internal time.Time, seen bool, to ...string) string {
	n.t.Helper()
	rcpts := []mail.Address{{Address: email}}
	for _, x := range to {
		rcpts = append(rcpts, mail.Address{Address: x})
	}
	n.seq++
	date = date.Add(time.Duration(n.seq) * time.Microsecond)
	raw, id := devmail.NewMessage(mail.Address{Name: strings.Split(from, "@")[0], Address: from}, rcpts, nil, subject, "Body of "+subject, "", "", date)
	var flags []goimap.Flag
	if seen {
		flags = append(flags, goimap.FlagSeen)
	}
	n.box(email, folder).Append(raw, flags, internal)
	if len(to) > 0 {
		for _, x := range to {
			n.box(x, folder).Append(raw, flags, internal)
		}
	}
	return trimBrackets(id)
}

func (n *nmEnv) uid(b *devmail.Mailbox, msgID string) (goimap.UID, devmail.MessageInfo) {
	n.t.Helper()
	for _, mi := range b.Messages() {
		if trimBrackets(mi.MessageID) == msgID {
			return goimap.UID(mi.UID), mi
		}
	}
	n.t.Fatalf("%s not in %s", msgID, b.Name())
	return 0, devmail.MessageInfo{}
}

// serverMove moves a message as another client does: copy + expunge. With
// keepTime the INTERNALDATE is kept (IMAP MOVE/COPY); without, the message
// is appended anew (APPEND, as clients that move between accounts do).
func (n *nmEnv) serverMove(email, from, to, msgID string, keepTime bool) {
	n.t.Helper()
	src, dst := n.box(email, from), n.box(email, to)
	u, mi := n.uid(src, msgID)
	raw, _ := src.Raw(u)
	var flags []goimap.Flag
	for _, f := range mi.Flags {
		if f != `\Recent` {
			flags = append(flags, goimap.Flag(f))
		}
	}
	at := mi.Date
	if !keepTime {
		at = time.Now()
	}
	dst.Append(raw, flags, at)
	src.ExpungeUIDs(u)
}

// settle syncs every mailbox twice (the second step must not change anything).
func (n *nmEnv) settle() {
	n.t.Helper()
	for i := 0; i < 2; i++ {
		for _, id := range n.mbx {
			n.runOps(id)
			n.sync(id)
			n.runOps(id)
		}
	}
}

func (n *nmEnv) thread(msgID string) string {
	n.t.Helper()
	m := n.msgByHeader(userA, msgID)
	if m == nil {
		n.t.Fatalf("%s not stored", msgID)
	}
	return m.ThreadID
}

func (n *nmEnv) cmd(c mailapi.Command) {
	n.t.Helper()
	n.mustOK(n.exec(userA, c))
}

// expect checks the mail notifications and rule runs since the last call.
func (n *nmEnv) expect(what string, notified, ruled []string) {
	n.t.Helper()
	var got []string
	for _, x := range n.notes.take() {
		if x.Kind == core.NotifyMail {
			got = append(got, x.MessageIDHeader)
		}
	}
	runs := n.rules.take()
	sort.Strings(got)
	sort.Strings(runs)
	notified = append([]string(nil), notified...)
	ruled = append([]string(nil), ruled...)
	sort.Strings(notified)
	sort.Strings(ruled)
	if strings.Join(got, ",") != strings.Join(notified, ",") {
		n.t.Errorf("%s: notified %v, want %v", what, got, notified)
	}
	if strings.Join(runs, ",") != strings.Join(ruled, ",") {
		n.t.Errorf("%s: rules ran for %v, want %v", what, runs, ruled)
	}
}

func forModes(t *testing.T, f func(t *testing.T, n *nmEnv)) {
	if testing.Short() {
		t.Skip("short mode")
	}
	for _, mode := range []string{modeWatch, modeFull} {
		t.Run(mode, func(t *testing.T) { f(t, newNMEnv(t, mode)) })
	}
}

// (1) read → archive → undo: the message comes back, nothing is new.
func TestNewMailRuleUndoArchive(t *testing.T) {
	forModes(t, func(t *testing.T, n *nmEnv) {
		n.add(nmMe)
		now := time.Now()
		a := n.deliver(nmMe, "INBOX", "ann@x.test", "Undo right away", now, now, false)
		b := n.deliver(nmMe, "INBOX", "ben@x.test", "Undo after a sync", now, now, false)
		n.settle()
		n.expect("arrival", []string{a, b}, []string{a, b})

		// Undo before the Hub synced again: the Hub's own move.
		ta := n.thread(a)
		n.cmd(mailapi.Command{ID: "r1", Type: "thread.markRead", ThreadIDs: []string{ta}, Read: bp(true)})
		n.cmd(mailapi.Command{ID: "a1", Type: "thread.archive", ThreadIDs: []string{ta}})
		n.runOps(n.mbx[nmMe])
		n.cmd(mailapi.Command{ID: "u1", Type: "thread.moveToInbox", ThreadIDs: []string{ta}})
		n.settle()
		if m := n.msgByHeader(userA, a); m == nil || !m.InInbox {
			t.Fatalf("undone message not in the inbox: %+v", m)
		}
		n.expect("undo of the Hub's archive", nil, nil)

		// Undo after the Hub synced the archive (watch mode dropped its copy):
		// the app moves it back itself, or the Hub when it still has it.
		tb := n.thread(b)
		n.cmd(mailapi.Command{ID: "r2", Type: "thread.markRead", ThreadIDs: []string{tb}, Read: bp(true)})
		n.cmd(mailapi.Command{ID: "a2", Type: "thread.archive", ThreadIDs: []string{tb}})
		n.settle()
		if m := n.msgByHeader(userA, b); m != nil && m.InInbox {
			t.Fatal("archive not applied")
		}
		if m := n.msgByHeader(userA, b); m != nil {
			n.cmd(mailapi.Command{ID: "u2", Type: "thread.moveToInbox", ThreadIDs: []string{m.ThreadID}})
		} else {
			n.serverMove(nmMe, "Archive", "INBOX", b, true)
		}
		n.settle()
		if m := n.msgByHeader(userA, b); m == nil || !m.InInbox {
			t.Fatalf("undone message not in the inbox: %+v", m)
		}
		n.expect("undo after a sync", nil, nil)
	})
}

// (2) "Move to inbox" from Archive of a read message, an unread old one and
// an unread recent one the account had before.
func TestNewMailRuleMoveBackFromArchive(t *testing.T) {
	forModes(t, func(t *testing.T, n *nmEnv) {
		now := time.Now()
		read := n.deliver(nmMe, "INBOX", "ann@x.test", "Read one", now.Add(-3*time.Hour), now.Add(-3*time.Hour), true)
		old := n.deliver(nmMe, "Archive", "old@x.test", "Unread old one", now.Add(-72*time.Hour), now.Add(-72*time.Hour), false)
		recent := n.deliver(nmMe, "INBOX", "ben@x.test", "Unread recent one", now.Add(-5*time.Hour), now.Add(-5*time.Hour), false)
		n.add(nmMe)
		n.expect("first sync", nil, nil)
		n.serverMove(nmMe, "INBOX", "Archive", read, true)
		n.serverMove(nmMe, "INBOX", "Archive", recent, true)
		n.settle()
		n.expect("archived elsewhere", nil, nil)
		for _, id := range []string{read, old, recent} {
			if m := n.msgByHeader(userA, id); m != nil {
				n.cmd(mailapi.Command{ID: "u-" + id, Type: "thread.moveToInbox", ThreadIDs: []string{m.ThreadID}})
			} else {
				n.serverMove(nmMe, "Archive", "INBOX", id, true)
			}
		}
		n.settle()
		for _, id := range []string{read, old, recent} {
			if m := n.msgByHeader(userA, id); m == nil || !m.InInbox {
				t.Fatalf("%s not back in the inbox", id)
			}
		}
		n.expect("moved back from Archive", nil, nil)
	})
}

// (3) Moves made by another client directly on the mail server, also by
// APPEND (a new INTERNALDATE).
func TestNewMailRuleMoveByAnotherClient(t *testing.T) {
	forModes(t, func(t *testing.T, n *nmEnv) {
		n.add(nmMe)
		now := time.Now()
		w := n.deliver(nmMe, "INBOX", "ann@x.test", "Seen by the Hub", now.Add(-6*time.Hour), now, false)
		n.settle()
		n.expect("arrival", []string{w}, []string{w})
		old := n.deliver(nmMe, "Archive", "old@x.test", "Old, never in the inbox", now.Add(-4*24*time.Hour), now.Add(-4*24*time.Hour), false)
		trash := n.deliver(nmMe, "Trash", "tr@x.test", "Trashed", now.Add(-48*time.Hour), now.Add(-48*time.Hour), true)

		n.serverMove(nmMe, "INBOX", "Archive", w, true)
		n.settle()
		n.serverMove(nmMe, "Archive", "INBOX", w, false) // APPEND: INTERNALDATE is now
		n.serverMove(nmMe, "Archive", "INBOX", old, false)
		n.serverMove(nmMe, "Trash", "INBOX", trash, true)
		n.settle()
		for _, id := range []string{w, old, trash} {
			if m := n.msgByHeader(userA, id); m == nil || !m.InInbox {
				t.Fatalf("%s not in the inbox", id)
			}
		}
		n.expect("moved by another client", nil, nil)
	})
}

// (4) UIDVALIDITY reset, a resync and a mailbox removed and added again.
func TestNewMailRuleResync(t *testing.T) {
	forModes(t, func(t *testing.T, n *nmEnv) {
		id := n.add(nmMe)
		now := time.Now()
		a := n.deliver(nmMe, "INBOX", "ann@x.test", "Before the reset", now, now, false)
		n.settle()
		n.expect("arrival", []string{a}, []string{a})

		in := n.box(nmMe, "INBOX")
		in.ResetUIDValidity(in.UIDValidity() + 1000)
		n.settle()
		n.expect("UIDVALIDITY reset", nil, nil)

		if resp, b := n.do("POST", "/api/v1/mailboxes/"+id+"/resync", userA, nil); resp.StatusCode >= 300 {
			t.Fatalf("resync: %d %s", resp.StatusCode, b)
		}
		n.settle()
		n.expect("resync", nil, nil)

		m, err := n.s.loadMailbox(n.ctx, n.d.Store.R, userA, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := n.s.deleteMailbox(n.ctx, m); err != nil {
			t.Fatal(err)
		}
		delete(n.mbx, nmMe)
		n.add(nmMe)
		n.settle()
		if m := n.msgByHeader(userA, a); m == nil || !m.InInbox {
			t.Fatal("message not synced again")
		}
		n.expect("mailbox added again", nil, nil)
	})
}

// (5) and (6): genuinely new mail notifies exactly once: in two mailboxes,
// seen by two sync steps, across restarts, interrupted before it was
// announced, and moved by a rule.
func TestNewMailRuleGenuinelyNew(t *testing.T) {
	forModes(t, func(t *testing.T, n *nmEnv) {
		n.add(nmMe)
		n.add(nmMe2)
		now := time.Now()
		a := n.deliver(nmMe, "INBOX", "ann@x.test", "Hello", now, now, false)
		n.sync(n.mbx[nmMe]) // what IDLE triggers
		n.expect("new mail", []string{a}, []string{a})
		n.settle()
		n.restart()
		n.settle()
		n.expect("next steps and a restart", nil, nil)

		// One message to both mailboxes: one notification (rules run per copy).
		both := n.deliver(nmMe, "INBOX", "ben@x.test", "To both", now, now, false, nmMe2)
		n.settle()
		n.expect("two mailboxes", []string{both}, []string{both, both})

		// Interrupted between storing and announcing, then restarted.
		n.s.stopBeforeAnnounce = true
		c := n.deliver(nmMe, "INBOX", "cat@x.test", "Interrupted", now, now, false)
		n.sync(n.mbx[nmMe])
		n.notes.take()
		n.rules.take()
		n.restart()
		n.settle()
		n.expect("recovered after a restart", []string{c}, []string{c})

		// A rule moves it: notified once, never again as it is synced in its
		// new place.
		r := n.deliver(nmMe, "INBOX", nmRuled, "Ruled", now, now, false)
		n.settle()
		if m := n.msgByHeader(userA, r); m != nil && m.InInbox {
			t.Fatal("rule did not move the message")
		}
		n.expect("moved by a rule", []string{r}, []string{r})
		n.restart()
		n.settle()
		n.expect("after the rule's move", nil, nil)
	})
}

// The device engine's fallback while the Hub is away (DIRECT-MODE.md §11.3)
// follows the same rule: first sync, undo, moves elsewhere and a genuinely new
// message.
func TestNewMailRuleDeviceFallback(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	st := devmail.NewStore()
	devmail.CreateAccount(st, nmMe, devmail.DefaultPassword)
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	h, p := splitHP(t, ln.Addr().String())
	now := time.Now()
	box := func(name string) *devmail.Mailbox { b, _ := st.User(nmMe).Mailbox(name); return b }
	deliver := func(folder, subject string, at time.Time, seen bool) string {
		raw, id := devmail.NewMessage(mail.Address{Name: "Ann", Address: "ann@x.test"}, []mail.Address{{Address: nmMe}}, nil, subject, "Body", "", "", at)
		var flags []goimap.Flag
		if seen {
			flags = append(flags, goimap.FlagSeen)
		}
		box(folder).Append(raw, flags, at)
		return trimBrackets(id)
	}
	// Mail of the last hours, on a mailbox the Hub added two days ago.
	earlier := deliver("INBOX", "Earlier today", now.Add(-3*time.Hour), false)

	ctl := &offlineControl{fakeControl: &fakeControl{}}
	ctl.setDown(time.Hour)
	creds := &devmailCreds{cfg: provider.Config{Kind: provider.KindIMAP, Email: nmMe,
		IMAP:  &provider.ServerConfig{Host: h, Port: p, Security: provider.SecurityNone},
		Creds: provider.Credentials{Password: devmail.DefaultPassword}}}
	e := newTestEnvWith(t, mailapi.Options{Mode: mailapi.ModeClient, Control: ctl, Credentials: creds})
	e.s.providers = providers.Registry()
	e.s.now = func() time.Time { return time.Now().UTC() }
	e.s.sched.now = e.s.now
	mbxID := "mbx_device1"
	m := Mailbox{ID: mbxID, Email: nmMe, Provider: string(provider.KindIMAP), Status: StatusLive,
		CreatedAt: now.Add(-48 * time.Hour).UTC().Format(time.RFC3339)}
	b, _ := jsonMarshal(m)
	if err := e.s.ApplyControl(e.ctx, userA, "mailbox", "upsert", mbxID, b); err != nil {
		t.Fatal(err)
	}
	e.s.stopAllWorkers()
	settle := func() {
		for i := 0; i < 2; i++ {
			e.runOps(mbxID)
			e.sync(mbxID)
			e.runOps(mbxID)
		}
	}
	notes := func() []string {
		var out []string
		for _, x := range e.notes.take() {
			if x.Kind == core.NotifyMail {
				out = append(out, x.MessageIDHeader)
			}
		}
		return out
	}
	settle()
	if e.msgByHeader(userA, earlier) == nil {
		t.Fatal("first sync stored nothing")
	}
	if got := notes(); len(got) != 0 {
		t.Fatalf("first sync of the device notified %v", got)
	}

	a := deliver("INBOX", "New on the device", time.Now(), false)
	settle()
	if got := notes(); len(got) != 1 || got[0] != a {
		t.Fatalf("new mail on the device: %v", got)
	}
	ta := e.msgByHeader(userA, a).ThreadID
	e.mustOK(e.exec(userA, mailapi.Command{ID: "r1", Type: "thread.markRead", ThreadIDs: []string{ta}, Read: bp(true)},
		mailapi.Command{ID: "a1", Type: "thread.archive", ThreadIDs: []string{ta}}))
	settle()
	e.mustOK(e.exec(userA, mailapi.Command{ID: "u1", Type: "thread.moveToInbox", ThreadIDs: []string{ta}}))
	settle()
	if m := e.msgByHeader(userA, a); m == nil || !m.InInbox {
		t.Fatal("undo did not bring the message back")
	}
	// Unread and moved back by another client with a new INTERNALDATE.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "r2", Type: "thread.markRead", ThreadIDs: []string{ta}, Read: bp(false)},
		mailapi.Command{ID: "a2", Type: "thread.archive", ThreadIDs: []string{ta}}))
	settle()
	in, arch := box("INBOX"), box("Archive")
	for _, mi := range arch.Messages() {
		if trimBrackets(mi.MessageID) == a {
			raw, _ := arch.Raw(goimap.UID(mi.UID))
			in.Append(raw, nil, time.Now())
			arch.ExpungeUIDs(goimap.UID(mi.UID))
		}
	}
	settle()
	if got := notes(); len(got) != 0 {
		t.Fatalf("device notified a message that came back: %v", got)
	}
}

type devmailCreds struct{ cfg provider.Config }

func (d *devmailCreds) MailboxConfig(context.Context, string) (provider.Config, error) {
	return d.cfg, nil
}

func jsonMarshal(v any) ([]byte, error) { return []byte(jsonOf(v)), nil }
