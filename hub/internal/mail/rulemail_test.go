package mail

import (
	"bytes"
	"context"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/mail/automation"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/providers/devmail"

	goimap "github.com/emersion/go-imap/v2"
)

// Rule mail (docs/dev/rules/PHASE-B.md) end to end: the real automation
// service, the real IMAP/SMTP adapter and the in-process devmail server. A
// rule matches mail from rmShop in nmMe's inbox; rule mail goes to nmMe2
// (a devmail account the Hub does not have, so deliveries are counted on the
// server).

const rmShop = "ann@shop.test"

type rmEnv struct {
	*nmEnv
	mbxID string

	smtpAddr string
	smtpSrv  interface{ Close() error }

	mu      sync.Mutex
	got     []devmail.Delivery
	gate    chan struct{} // non-nil: deliveries wait for it to close
	entered chan struct{} // a delivery is waiting at the gate
	alerts  []string
	offset  time.Duration // automation clock offset
	hooks   automation.RuleMailHooks
	jobHook automation.JobHooks
	strict  bool // the production outbound guard (no loopback webhooks)
}

func newRMEnv(t *testing.T) *rmEnv {
	t.Helper()
	if testing.Short() {
		t.Skip("short mode")
	}
	r := &rmEnv{}
	st := devmail.NewStore()
	devmail.CreateAccount(st, nmMe, devmail.DefaultPassword, "Keep")
	devmail.CreateAccount(st, nmMe2, devmail.DefaultPassword)
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	sln, ssrv, err := devmail.ServeSMTP(st, "127.0.0.1:0", devmail.SMTPOptions{OnDeliver: r.onDeliver})
	if err != nil {
		t.Fatal(err)
	}
	r.smtpAddr, r.smtpSrv = sln.Addr().String(), ssrv
	t.Cleanup(func() { _ = r.smtpSrv.Close() })
	e := newTestEnv(t)
	h, p := splitHP(t, ln.Addr().String())
	_, sp := splitHP(t, sln.Addr().String())
	n := &nmEnv{testEnv: e, t: t, mode: modeFull, st: st, host: h, port: p, smtpPort: sp, mbx: map[string]string{}}
	n.setup(e)
	r.nmEnv = n
	r.wire()
	r.mbxID = n.add(nmMe)
	return r
}

// wire connects the real automation service (again after a restart).
func (r *rmEnv) wire() {
	a := r.s.automation
	r.s.auto, r.s.cmds = a, a
	a.RaiseAlert = func(ctx context.Context, userID string, kind string, d automation.AlertDetail) {
		r.mu.Lock()
		r.alerts = append(r.alerts, kind)
		r.mu.Unlock()
		a.RecordAlert(ctx, userID, kind, d) // stored as on a Hub (phase C)
	}
	a.SetRuleMailHooks(r.hooks)
	a.SetJobHooks(r.jobHook)
	a.SetHookPolicy(false, !r.strict) // httptest servers listen on loopback
	off := r.offset
	a.SetNow(func() time.Time { return time.Now().UTC().Add(off) })
}

func (r *rmEnv) restart() {
	r.t.Helper()
	r.nmEnv.restart()
	r.wire()
	r.s.automation.ReconcileRuleMail(r.ctx)
}

func (r *rmEnv) setOffset(d time.Duration) {
	r.offset = d
	r.wire()
}

func (r *rmEnv) setHooks(h automation.RuleMailHooks) {
	r.hooks = h
	r.wire()
}

func (r *rmEnv) onDeliver(d devmail.Delivery) {
	r.mu.Lock()
	gate, entered := r.gate, r.entered
	r.mu.Unlock()
	if gate != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-gate
	}
	r.mu.Lock()
	r.got = append(r.got, d)
	r.mu.Unlock()
}

// deliveries returns the rule mails nmMe2 received.
func (r *rmEnv) deliveries() []*mail.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*mail.Message
	for _, d := range r.got {
		if !contains(d.To, nmMe2) {
			continue
		}
		m, err := mail.ReadMessage(bytes.NewReader(d.Raw))
		if err != nil {
			r.t.Fatalf("delivered message: %v", err)
		}
		out = append(out, m)
	}
	return out
}

func (r *rmEnv) takeAlerts() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.alerts
	r.alerts = nil
	return out
}

// rule creates a live rule for mail from shop.test in nmMe's mailbox.
func (r *rmEnv) rule(name string, steps ...map[string]any) string {
	r.t.Helper()
	resp, b := r.do("POST", "/api/v1/rules", userA, map[string]any{"name": name, "mode": "live", "mailboxIds": []string{r.mbxID},
		"conditions": []any{map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "shop.test"}}, "steps": steps})
	if resp.StatusCode != 200 {
		r.t.Fatalf("create rule: %d %s", resp.StatusCode, b)
	}
	var rule mailapi.Rule
	_ = jsonUnmarshal(b, &rule)
	return rule.ID
}

// arrive delivers new mail from rmShop to nmMe's inbox and syncs: the
// rules run on the new-mail path.
func (r *rmEnv) arrive(subject string) string {
	r.t.Helper()
	now := time.Now()
	id := r.deliver(nmMe, "INBOX", rmShop, subject, now, now, false)
	r.sync(r.mbxID)
	return id
}

// drain runs the rule mail worker until idle, then the mailbox's provider
// operations (the removals it queued), then once more (cleanup).
func (r *rmEnv) drain() {
	r.t.Helper()
	// At least two passes, then on until the jobs stop changing: a job that waits for another rule's
	// action on the same message moves only on the pass after that action settled, and how many
	// passes that takes depends on the order the jobs were picked up in.
	prev := ""
	for i := 0; i < 8; i++ {
		r.s.automation.DrainRuleMail(r.ctx)
		r.runOps(r.mbxID)
		now := fmt.Sprintf("%+v", r.jobs())
		if i >= 1 && now == prev {
			return
		}
		prev = now
	}
}

// in reports whether a message is in a devmail folder of nmMe.
func (r *rmEnv) in(folder, msgID string) bool {
	for _, mi := range r.box(nmMe, folder).Messages() {
		if trimBrackets(mi.MessageID) == msgID {
			return true
		}
	}
	return false
}

func (r *rmEnv) info(folder, msgID string) (devmail.MessageInfo, []byte) {
	r.t.Helper()
	u, mi := r.uid(r.box(nmMe, folder), msgID)
	raw, _ := r.box(nmMe, folder).Raw(u)
	return mi, raw
}

type rmJob struct {
	ID, Kind, Stage, Status, ErrorClass, Error, CustodyID, OutMessageID string
	Attempts                                                            int
}

func (r *rmEnv) jobs() []rmJob {
	r.t.Helper()
	rows, err := r.d.Store.R.Query(`SELECT id, kind, stage, status, error_class, error, custody_id, out_message_id, attempts
		FROM rule_outbound WHERE user_id = ? ORDER BY created_at, id`, userA)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []rmJob
	for rows.Next() {
		var j rmJob
		if err := rows.Scan(&j.ID, &j.Kind, &j.Stage, &j.Status, &j.ErrorClass, &j.Error, &j.CustodyID, &j.OutMessageID, &j.Attempts); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, j)
	}
	return out
}

func (r *rmEnv) job() rmJob {
	r.t.Helper()
	js := r.jobs()
	if len(js) != 1 {
		r.t.Fatalf("jobs: %+v", js)
	}
	return js[0]
}

func (r *rmEnv) queue() mailapi.RuleOutboundList {
	r.t.Helper()
	var l mailapi.RuleOutboundList
	if c := r.getJSON("/api/v1/rules/queue", userA, &l); c != 200 {
		r.t.Fatalf("queue: %d", c)
	}
	return l
}

func (r *rmEnv) post(path string, body any, want int) []byte {
	r.t.Helper()
	resp, b := r.do("POST", path, userA, body)
	if resp.StatusCode != want {
		r.t.Fatalf("POST %s: %d %s", path, resp.StatusCode, b)
	}
	return b
}

func (r *rmEnv) putSettings(f func(st *mailapi.RuleSettings)) {
	r.t.Helper()
	var st mailapi.RuleSettings
	if c := r.getJSON("/api/v1/rules/settings", userA, &st); c != 200 {
		r.t.Fatalf("settings: %d", c)
	}
	f(&st)
	resp, b := r.do("PUT", "/api/v1/rules/settings", userA, st)
	if resp.StatusCode != 200 {
		r.t.Fatalf("put settings: %d %s", resp.StatusCode, b)
	}
}

func (r *rmEnv) activity() []mailapi.RuleActivity {
	r.t.Helper()
	var l struct {
		Items []mailapi.RuleActivity `json:"items"`
	}
	if c := r.getJSON("/api/v1/rules/activity", userA, &l); c != 200 {
		r.t.Fatalf("activity: %d", c)
	}
	return l.Items
}

func (r *rmEnv) folderID(name string) string {
	r.t.Helper()
	var id string
	if err := r.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND name = ?`, r.mbxID, name).Scan(&id); err != nil {
		r.t.Fatalf("folder %s: %v", name, err)
	}
	return id
}

func bodyOf(raw []byte) []byte {
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		return raw[i+4:]
	}
	if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		return raw[i+2:]
	}
	return nil
}

func hasFlag(mi devmail.MessageInfo, f goimap.Flag) bool {
	for _, x := range mi.Flags {
		if x == string(f) {
			return true
		}
	}
	return false
}

// ─── steps ───

func TestRuleMailRedirect(t *testing.T) {
	r := newRMEnv(t)
	ruleID := r.rule("Shop to me2", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	msgID := r.arrive("Your order")
	_, original := r.info("INBOX", msgID)

	// The rule only queued the job: nothing removed or sent yet.
	if j := r.job(); j.Kind != "redirect" || j.Stage != mailapi.StagePending {
		t.Fatalf("job: %+v", j)
	}
	r.drain()

	if r.in("INBOX", msgID) {
		t.Error("the redirected message is still in the inbox")
	}
	if r.in("Trash", msgID) {
		t.Error("the redirected message went to Trash")
	}
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	h := ds[0].Header
	if h.Get("Subject") != "[REDIR] Your order" || !strings.Contains(h.Get("From"), nmMe) || !strings.Contains(h.Get("Reply-To"), rmShop) ||
		!strings.Contains(h.Get("To"), nmMe2) || h.Get("X-Postern-Rule") != ruleID || !strings.Contains(h.Get("X-Postern-Id"), "/rob_") ||
		h.Get("Auto-Submitted") != "auto-forwarded" || trimBrackets(h.Get("X-Postern-Original-Message-Id")) != msgID {
		t.Errorf("redirect headers: %v", h)
	}
	r.mu.Lock()
	sentRaw := r.got[len(r.got)-1].Raw
	r.mu.Unlock()
	// (SMTP ends the data with a line break the stored original lacks.)
	if !bytes.Equal(bytes.TrimRight(bodyOf(sentRaw), "\r\n"), bytes.TrimRight(bodyOf(original), "\r\n")) {
		t.Errorf("redirect body changed:\n%q\n%q", bodyOf(sentRaw), bodyOf(original))
	}
	// The Sent copy (kept to recognise an interrupted send) was removed.
	if n := r.box(nmMe, "Sent").Len(); n != 0 {
		t.Errorf("Sent folder has %d messages", n)
	}
	j := r.job()
	if j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
		t.Errorf("job: %+v", j)
	}
	q := r.queue()
	if len(q.Items) != 1 || q.Items[0].Status != mailapi.OutboundSent || q.Items[0].To[0] != nmMe2 || q.Attention != 0 {
		t.Errorf("queue: %+v", q)
	}
	// The original is kept (redirect source) and downloadable byte for byte.
	resp, eml := r.do("GET", "/api/v1/rules/captured/"+j.CustodyID+"/eml", userA, nil)
	if resp.StatusCode != 200 || !bytes.Equal(eml, original) {
		t.Errorf("custody eml: %d (%d bytes, want %d)", resp.StatusCode, len(eml), len(original))
	}
	var act *mailapi.RuleActivity
	for _, a := range r.activity() {
		if a.Action == "redirect" {
			a := a
			act = &a
		}
	}
	if act == nil || act.Outcome != mailapi.OutcomeDone || !act.Undoable {
		t.Errorf("activity: %+v", act)
	}
	// A later sync does not bring it back or run the rule again.
	r.settle()
	if len(r.jobs()) != 1 || len(r.deliveries()) != 1 || r.in("INBOX", msgID) {
		t.Error("the redirect ran again")
	}
}

func TestRuleMailForward(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Forward", map[string]any{"type": "forward", "to": []string{nmMe2}, "comment": "FYI from the shop"})
	inline := r.arrive("Inline please")
	r.drain()
	if !r.in("INBOX", inline) {
		t.Error("a forward removed the original")
	}
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(ds[0].Body)
	if ds[0].Header.Get("Subject") != "Fwd: Inline please" || !strings.Contains(body.String(), "FYI from the shop") ||
		!strings.Contains(body.String(), "Body of Inline please") || ds[0].Header.Get("X-Postern-Id") == "" {
		t.Errorf("forward: %v\n%s", ds[0].Header, body)
	}
	// keepSentCopy (default): the forward stays in Sent.
	if n := r.box(nmMe, "Sent").Len(); n != 1 {
		t.Errorf("Sent folder has %d messages, want 1", n)
	}
	// Captured hides the forward's working copy by default.
	var l struct {
		Items []mailapi.RuleCustodyItem `json:"items"`
	}
	if r.getJSON("/api/v1/rules/captured", userA, &l); len(l.Items) != 0 {
		t.Errorf("captured lists the forward's copy: %+v", l.Items)
	}

	// As an attachment, without a Sent copy.
	r.rule("Attach", map[string]any{"type": "forward", "to": []string{nmMe2}, "asAttachment": true, "keepSentCopy": false})
	att := r.arrive("Attach please")
	r.drain()
	ds = r.deliveries()
	if len(ds) != 3 { // the first rule forwards it too
		t.Fatalf("deliveries: %d", len(ds))
	}
	found := false
	r.mu.Lock()
	for _, d := range r.got {
		if bytes.Contains(d.Raw, []byte("Content-Type: message/rfc822")) && bytes.Contains(d.Raw, []byte("Content-Transfer-Encoding: 7bit")) &&
			bytes.Contains(d.Raw, []byte("\r\nBody of Attach please")) {
			found = true
		}
	}
	r.mu.Unlock()
	if !found {
		t.Error("no forward with the original attached")
	}
	if !r.in("INBOX", att) {
		t.Error("a forward removed the original")
	}
	if n := r.box(nmMe, "Sent").Len(); n != 2 {
		t.Errorf("Sent folder has %d messages, want 2 (the attached forward's copy removed)", n)
	}
}

func TestRuleMailCaptureAndRestore(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Capture", map[string]any{"type": "capture"})
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	msgID := r.deliver(nmMe, "INBOX", rmShop, "Keep me safe", now, now, false)
	u, _ := r.uid(r.box(nmMe, "INBOX"), msgID)
	r.box(nmMe, "INBOX").SetFlags(u, goimap.StoreFlagsAdd, goimap.FlagFlagged)
	_, original := r.info("INBOX", msgID)
	r.sync(r.mbxID)
	r.drain()
	if r.in("INBOX", msgID) {
		t.Fatal("captured message still in the inbox")
	}
	var l struct {
		Items []mailapi.RuleCustodyItem `json:"items"`
	}
	if c := r.getJSON("/api/v1/rules/captured", userA, &l); c != 200 || len(l.Items) != 1 {
		t.Fatalf("captured: %d %+v", c, l.Items)
	}
	it := l.Items[0]
	if it.Kind != mailapi.CustodyCapture || it.Subject != "Keep me safe" || it.From.Email != rmShop || it.ExpiresAt != "" ||
		it.Size != int64(len(original)) {
		t.Errorf("item: %+v", it)
	}
	var d mailapi.RuleCustodyDetail
	if c := r.getJSON("/api/v1/rules/captured/"+it.ID, userA, &d); c != 200 || !strings.Contains(d.Text, "Body of Keep me safe") {
		t.Errorf("detail: %d %+v", c, d)
	}
	_, eml := r.do("GET", "/api/v1/rules/captured/"+it.ID+"/eml", userA, nil)
	if !bytes.Equal(eml, original) {
		t.Error("downloaded .eml differs from the original")
	}

	// Restore: back into the inbox with its flags and date, once.
	r.post("/api/v1/rules/captured/"+it.ID+"/restore", nil, 200)
	r.post("/api/v1/rules/captured/"+it.ID+"/restore", nil, 200) // idempotent
	if n := countMsg(r, "INBOX", msgID); n != 1 {
		t.Fatalf("restored copies in the inbox: %d", n)
	}
	mi, raw := r.info("INBOX", msgID)
	if !hasFlag(mi, goimap.FlagFlagged) || hasFlag(mi, goimap.FlagSeen) || !mi.Date.Equal(now) || !bytes.Equal(raw, original) {
		t.Errorf("restored: flags %v date %v (want %v) same bytes %v", mi.Flags, mi.Date, now, bytes.Equal(raw, original))
	}
	// The restored message is not new mail: the rule does not capture it again.
	r.settle()
	r.drain()
	if !r.in("INBOX", msgID) || len(r.jobs()) != 1 {
		t.Errorf("restored message captured again: %+v", r.jobs())
	}

	// Delete the kept copy.
	if resp, b := r.do("DELETE", "/api/v1/rules/captured/"+it.ID, userA, nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d %s", resp.StatusCode, b)
	}
	if c := r.getJSON("/api/v1/rules/captured/"+it.ID, userA, nil); c != 404 {
		t.Errorf("deleted capture: %d", c)
	}
}

func countMsg(r *rmEnv, folder, msgID string) int {
	n := 0
	for _, mi := range r.box(nmMe, folder).Messages() {
		if trimBrackets(mi.MessageID) == msgID {
			n++
		}
	}
	return n
}

func TestRuleMailDeletePermanentAndUndo(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Delete", map[string]any{"type": "delete", "permanent": true})
	msgID := r.arrive("Spammy offer")
	_, original := r.info("INBOX", msgID)
	r.drain()
	if r.in("INBOX", msgID) || r.in("Trash", msgID) {
		t.Fatal("not deleted for good")
	}
	j := r.job()
	var kind string
	_ = r.d.Store.R.QueryRow(`SELECT kind FROM mail_custody WHERE id = ?`, j.CustodyID).Scan(&kind)
	if kind != mailapi.CustodyDeleted {
		t.Fatalf("custody kind %q", kind)
	}
	var act *mailapi.RuleActivity
	for _, a := range r.activity() {
		if a.Undoable && a.MessageIDHeader != "" && strings.Contains(a.MessageIDHeader, msgID) {
			a := a
			act = &a
		}
	}
	if act == nil {
		t.Fatalf("no undoable activity: %+v", r.activity())
	}
	r.post("/api/v1/rules/activity/"+act.ID+"/undo", nil, 200)
	if n := countMsg(r, "INBOX", msgID); n != 1 {
		t.Fatalf("undo: %d copies in the inbox", n)
	}
	if _, raw := r.info("INBOX", msgID); !bytes.Equal(raw, original) {
		t.Error("undo restored different bytes")
	}
	if j := r.job(); j.Status != mailapi.OutboundRestored {
		t.Errorf("job after undo: %+v", j)
	}
}

func TestRuleMailCopy(t *testing.T) {
	r := newRMEnv(t)
	keep := r.folderID("Keep")
	r.rule("Copy", map[string]any{"type": "copy", "folderId": keep})
	msgID := r.arrive("Copy me")
	r.drain()
	if !r.in("INBOX", msgID) || !r.in("Keep", msgID) {
		t.Fatalf("copy: inbox %v keep %v", r.in("INBOX", msgID), r.in("Keep", msgID))
	}
	if j := r.job(); j.Stage != mailapi.StageDone || j.Status != "done" || j.CustodyID != "" {
		t.Errorf("job: %+v", j)
	}
	// Copy jobs are not sending items.
	if q := r.queue(); len(q.Items) != 0 {
		t.Errorf("queue: %+v", q.Items)
	}
}

// Copy and redirect of the same message: the copy reads the message before
// the redirect removes it.
func TestRuleMailCopyThenRedirect(t *testing.T) {
	r := newRMEnv(t)
	keep := r.folderID("Keep")
	r.rule("Both", map[string]any{"type": "copy", "folderId": keep}, map[string]any{"type": "redirect", "to": []string{nmMe2}})
	msgID := r.arrive("Copy and send")
	r.drain()
	if r.in("INBOX", msgID) || !r.in("Keep", msgID) || len(r.deliveries()) != 1 {
		t.Fatalf("inbox %v keep %v deliveries %d jobs %+v", r.in("INBOX", msgID), r.in("Keep", msgID), len(r.deliveries()), r.jobs())
	}
}

// ─── crash safety ───

// A kill between any two stages (and while a send is in flight): after a
// restart the reconciler finishes the job with exactly one copy sent and
// the original never lost.
func TestRuleMailCrashBetweenStages(t *testing.T) {
	type point struct {
		name   string
		stage  string // crash right after this stage was recorded
		send   string // or: "before" / "after" the provider Send
		inDoub bool
	}
	points := []point{
		{name: "pending"}, // killed right after the rule ran
		{name: "custody_saved", stage: mailapi.StageCustodySaved},
		{name: "source_removed", stage: mailapi.StageSourceRemoved},
		{name: "queued", stage: mailapi.StageQueued},
		{name: "send_started", send: "before", inDoub: true},
		{name: "sent_not_recorded", send: "after", inDoub: true},
		{name: "sent", stage: mailapi.StageSent},
	}
	hooksFor := func(p point, dead *bool) automation.RuleMailHooks {
		crash := func(cond bool) error {
			if *dead || cond {
				*dead = true
				return fmt.Errorf("killed")
			}
			return nil
		}
		return automation.RuleMailHooks{
			BeforeStage: func(string, string) error { return crash(false) },
			AfterStage:  func(_, s string) error { return crash(p.stage != "" && s == p.stage) },
			BeforeSend:  func(string) error { return crash(p.send == "before") },
			AfterSend:   func(string) error { return crash(p.send == "after") },
		}
	}
	for _, p := range points {
		t.Run(p.name, func(t *testing.T) {
			r := newRMEnv(t)
			r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
			crashed := p.name == "pending"
			r.setHooks(hooksFor(p, &crashed))
			msgID := r.arrive("Crash " + p.name)
			_, original := r.info("INBOX", msgID)
			r.s.automation.DrainRuleMail(r.ctx)
			if j := r.job(); !crashed || (p.stage != "" && j.Stage != p.stage) {
				t.Fatalf("no crash at %s: %+v", p.name, j)
			}
			// The pipeline's removal may or may not have run before the kill.
			if p.name == "source_removed" {
				r.runOps(r.mbxID)
			}
			r.setHooks(automation.RuleMailHooks{})
			r.restart()
			if p.inDoub {
				// The send is in doubt: before the grace period it is not sent
				// again; the Sent folder is synced, then it is resolved.
				r.s.automation.DrainRuleMail(r.ctx)
				r.runOps(r.mbxID)
				if j := r.job(); j.Stage != mailapi.StageQueued {
					t.Fatalf("in-doubt send resolved too early: %+v", j)
				}
				r.sync(r.mbxID)
				// The Sent folder is asked once the in-doubt grace (10 min,
				// REVIEW-B #2) has passed.
				r.setOffset(11 * time.Minute)
			}
			r.drain()
			r.sync(r.mbxID)
			r.drain()

			if n := len(r.deliveries()); n != 1 {
				t.Errorf("%d copies sent, want 1", n)
			}
			if r.in("INBOX", msgID) {
				t.Error("source still in the inbox")
			}
			j := r.job()
			if j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
				t.Errorf("job: %+v", j)
			}
			_, kept := r.do("GET", "/api/v1/rules/captured/"+j.CustodyID+"/eml", userA, nil)
			if !bytes.Equal(kept, original) {
				t.Error("the kept original is not the message")
			}
			if n := r.box(nmMe, "Sent").Len(); n != 0 {
				t.Errorf("Sent folder has %d messages", n)
			}
		})
	}
}

// ─── speed ───

// The new-mail path with a redirect rule removes the message from the inbox
// without waiting for the send (which hangs here at the SMTP server).
func TestRuleMailRemovalDoesNotWaitForSend(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate, r.entered = gate, make(chan struct{}, 1)
	entered := r.entered
	r.mu.Unlock()
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = r.s.automation.Run(ctx) }()
	defer func() { cancel(); <-done }()
	released := false
	defer func() {
		if !released {
			close(gate)
		}
	}()

	start := time.Now()
	msgID := r.arrive("Fast please")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the new-mail path took %v", d)
	}
	// The source leaves the inbox within moments, while the send waits at
	// SMTP (the test runs the mailbox's provider operations itself).
	deadline := time.Now().Add(10 * time.Second)
	for {
		r.runOps(r.mbxID)
		if !r.in("INBOX", msgID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not removed: %+v", r.jobs())
		}
		time.Sleep(10 * time.Millisecond)
	}
	removedAfter := time.Since(start)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the send never started")
	}
	if len(r.deliveries()) != 0 {
		t.Fatal("the send finished before the check")
	}
	t.Logf("removal queued after %v; the send is still in flight", removedAfter)
	released = true
	close(gate)
	waitFor(t, func() bool { j := r.job(); return j.Stage == mailapi.StageDone })
	if len(r.deliveries()) != 1 {
		t.Errorf("deliveries: %d", len(r.deliveries()))
	}
}

// ─── guards ───

func TestRuleMailPerRuleLimit(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.Limits.PerRulePerDay = 2 })
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, r.arrive(fmt.Sprintf("Limit %d", i)))
	}
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Fatalf("sent %d, want 2", n)
	}
	// The third waits in the queue, visible, its original kept.
	var paused *mailapi.RuleOutboundItem
	for _, it := range r.queue().Items {
		if it.Status == mailapi.OutboundPaused {
			it := it
			paused = &it
		}
	}
	if paused == nil || paused.ErrorClass != "limit" || paused.Stage != mailapi.StageQueued || paused.NextAttemptAt == "" {
		t.Fatalf("paused item: %+v", paused)
	}
	if r.in("INBOX", ids[2]) {
		t.Error("the redirect removes before sending; the source should be gone")
	}
	if a := r.takeAlerts(); !contains(a, automation.AlertSendingPaused) {
		t.Errorf("alerts: %v", a)
	}
	// Retry without raising the limit: still paused.
	r.post("/api/v1/rules/queue/"+paused.ID+"/retry", nil, 200)
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Errorf("sent %d past the limit", n)
	}
	// A day later it goes out by itself.
	r.setOffset(24*time.Hour + time.Minute)
	r.drain()
	if n := len(r.deliveries()); n != 3 {
		t.Errorf("sent %d after a day, want 3", n)
	}
}

func TestRuleMailPerMailboxLimit(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.Limits.PerMailboxPerDay = 1 })
	r.rule("A", map[string]any{"type": "forward", "to": []string{nmMe2}})
	r.arrive("One")
	r.arrive("Two")
	r.drain()
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("sent %d, want 1", n)
	}
	q := r.queue()
	if len(q.Items) != 2 || (q.Items[0].ErrorClass != "limit" && q.Items[1].ErrorClass != "limit") {
		t.Errorf("queue: %+v", q.Items)
	}
}

func TestRuleMailCircuitBreaker(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.Limits.BreakerPerMinute = 2; st.Limits.BreakerPauseMinutes = 15 })
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	for i := 0; i < 4; i++ {
		r.arrive(fmt.Sprintf("Burst %d", i))
	}
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Fatalf("sent %d before the breaker, want 2", n)
	}
	var until string
	if err := r.d.Store.R.QueryRow(`SELECT until FROM rule_send_pause WHERE mailbox_id = ?`, r.mbxID).Scan(&until); err != nil {
		t.Fatalf("no pause: %v", err)
	}
	if a := r.takeAlerts(); !contains(a, automation.AlertSendingPaused) {
		t.Errorf("alerts: %v", a)
	}
	for _, it := range r.queue().Items {
		if it.Status != mailapi.OutboundSent && (it.Status != mailapi.OutboundPaused || it.ErrorClass != "breaker") {
			t.Errorf("item: %+v", it)
		}
	}
	// Still paused after 10 minutes; going again after 15.
	r.setOffset(10 * time.Minute)
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Errorf("sent %d while paused", n)
	}
	r.setOffset(16 * time.Minute)
	r.drain()
	if n := len(r.deliveries()); n != 4 {
		t.Errorf("sent %d after the pause, want 4", n)
	}
}

func TestRuleMailLoopGuard(t *testing.T) {
	r := newRMEnv(t)
	// At save time: a rule must not send to the mailbox it runs on.
	resp, b := r.do("POST", "/api/v1/rules", userA, map[string]any{"name": "Loop", "mode": "live", "mailboxIds": []string{r.mbxID},
		"steps": []any{map[string]any{"type": "redirect", "to": []string{strings.ToUpper(nmMe)}}}, "query": "from:shop.test"})
	if resp.StatusCode != 400 || !strings.Contains(string(b), "steps.0.to") {
		t.Errorf("own address: %d %s", resp.StatusCode, b)
	}
	// Mail carrying this Hub's X-Postern-Id is never processed by sending rules.
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	first := r.arrive("First")
	r.drain()
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	pid := ds[0].Header.Get("X-Postern-Id")
	raw := "From: Ann <" + rmShop + ">\r\nTo: " + nmMe + "\r\nSubject: Came back\r\nMessage-ID: <loop-1@shop.test>\r\nDate: " +
		time.Now().Format(time.RFC1123Z) + "\r\nX-Postern-Id: " + pid + "\r\n\r\nLooping body\r\n"
	r.box(nmMe, "INBOX").Append([]byte(raw), nil, time.Now())
	r.sync(r.mbxID)
	r.drain()
	if len(r.deliveries()) != 1 || !r.in("INBOX", "loop-1@shop.test") {
		t.Errorf("loop: deliveries %d, in inbox %v", len(r.deliveries()), r.in("INBOX", "loop-1@shop.test"))
	}
	skipped := false
	for _, a := range r.activity() {
		if a.Action == "redirect" && a.Outcome == mailapi.OutcomeSkipped && strings.Contains(a.Detail, "Loop guard") {
			skipped = true
		}
	}
	if !skipped {
		t.Errorf("no loop-guard entry: %+v", r.activity())
	}
	_ = first
}

// ─── failures and the user's actions ───

// stopSMTP makes every send fail (connection refused) until startSMTP.
func (r *rmEnv) stopSMTP() { _ = r.smtpSrv.Close() }

func (r *rmEnv) startSMTP() {
	r.t.Helper()
	var err error
	for i := 0; i < 50; i++ {
		_, srv, e := devmail.ServeSMTP(r.st, r.smtpAddr, devmail.SMTPOptions{OnDeliver: r.onDeliver})
		if err = e; err == nil {
			r.smtpSrv = srv
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatalf("restart SMTP: %v", err)
}

// failUntilAttention drives a failing send through every retry.
func (r *rmEnv) failUntilAttention() rmJob {
	r.t.Helper()
	off := time.Duration(0)
	for i := 0; i < 8; i++ {
		r.drain()
		j := r.job()
		if j.Status == mailapi.OutboundNeedsAttention {
			return j
		}
		off += 7 * time.Hour
		r.setOffset(off)
	}
	r.t.Fatalf("never needed attention: %+v", r.jobs())
	return rmJob{}
}

func TestRuleMailRetryAndChangeRecipient(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.stopSMTP()
	msgID := r.arrive("Will fail")
	r.drain()
	j := r.job()
	if j.Stage != mailapi.StageQueued || j.Status != mailapi.OutboundWaiting || j.Attempts != 1 || j.ErrorClass != "temporary" {
		t.Fatalf("after the first failure: %+v", j)
	}
	if r.in("INBOX", msgID) {
		t.Error("source not removed")
	}
	j = r.failUntilAttention()
	if j.Attempts != 6 {
		t.Errorf("attempts: %d", j.Attempts)
	}
	if a := r.takeAlerts(); !contains(a, automation.AlertQueueNeedsAttention) {
		t.Errorf("alerts: %v", a)
	}
	// It waits for the user; a failed send never puts mail back by itself.
	r.setOffset(48 * time.Hour)
	r.drain()
	if r.in("INBOX", msgID) || r.job().Status != mailapi.OutboundNeedsAttention || r.queue().Attention != 1 {
		t.Fatalf("needs attention: %+v", r.job())
	}
	// Download .eml of what would be sent.
	resp, eml := r.do("GET", "/api/v1/rules/queue/"+j.ID+"/eml", userA, nil)
	if resp.StatusCode != 200 || !bytes.Contains(eml, []byte("Subject: [REDIR] Will fail")) {
		t.Errorf("eml: %d %s", resp.StatusCode, eml)
	}
	// Change recipient (own mailbox refused), then it sends with a new Message-ID.
	resp, b := r.do("POST", "/api/v1/rules/queue/"+j.ID+"/recipients", userA, map[string]any{"to": []string{nmMe}})
	if resp.StatusCode != 400 {
		t.Errorf("own address accepted: %d %s", resp.StatusCode, b)
	}
	r.startSMTP()
	r.post("/api/v1/rules/queue/"+j.ID+"/recipients", map[string]any{"to": []string{nmMe2, "someone@elsewhere.test"}}, 200)
	r.drain()
	ds := r.deliveries()
	if len(ds) != 1 || !strings.Contains(ds[0].Header.Get("To"), "someone@elsewhere.test") ||
		!strings.Contains(ds[0].Header.Get("Message-ID"), ".r1@") {
		t.Fatalf("after change: %d %v", len(ds), ds)
	}
	if j := r.job(); j.Status != mailapi.OutboundSent || j.Stage != mailapi.StageDone {
		t.Errorf("job: %+v", j)
	}
	// A sent item can't be retried.
	r.post("/api/v1/rules/queue/"+j.ID+"/retry", nil, 409)
}

func TestRuleMailRestoreFromQueue(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.stopSMTP()
	msgID := r.arrive("Put it back")
	_, original := r.info("INBOX", msgID)
	j := r.failUntilAttention()
	var it mailapi.RuleOutboundItem
	_ = jsonUnmarshal(r.post("/api/v1/rules/queue/"+j.ID+"/restore", nil, 200), &it)
	if it.Status != mailapi.OutboundRestored {
		t.Errorf("item: %+v", it)
	}
	if n := countMsg(r, "INBOX", msgID); n != 1 {
		t.Fatalf("restored copies: %d", n)
	}
	if _, raw := r.info("INBOX", msgID); !bytes.Equal(raw, original) {
		t.Error("restored different bytes")
	}
	// Never sent afterwards, and the restored message is not redirected again.
	r.startSMTP()
	r.setOffset(72 * time.Hour)
	r.settle()
	r.drain()
	if len(r.deliveries()) != 0 || len(r.jobs()) != 1 || !r.in("INBOX", msgID) {
		t.Errorf("after restore: deliveries %d jobs %+v", len(r.deliveries()), r.jobs())
	}
	r.post("/api/v1/rules/queue/"+j.ID+"/retry", nil, 409)
}

// Undo of a redirect that has not been sent yet: put back, never sent.
func TestRuleMailUndoRedirectBeforeSend(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.stopSMTP()
	msgID := r.arrive("Undo me")
	r.drain()
	var act *mailapi.RuleActivity
	for _, a := range r.activity() {
		if a.Action == "redirect" && a.Undoable {
			a := a
			act = &a
		}
	}
	if act == nil {
		t.Fatalf("activity: %+v", r.activity())
	}
	r.post("/api/v1/rules/activity/"+act.ID+"/undo", nil, 200)
	r.startSMTP()
	r.setOffset(time.Hour)
	r.drain()
	if !r.in("INBOX", msgID) || len(r.deliveries()) != 0 || r.job().Status != mailapi.OutboundRestored {
		t.Errorf("undo: inbox %v deliveries %d job %+v", r.in("INBOX", msgID), len(r.deliveries()), r.job())
	}
}

// Undo right after the rule ran (nothing removed yet): the job is cancelled.
func TestRuleMailUndoBeforeRemoval(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Capture", map[string]any{"type": "capture"})
	msgID := r.arrive("Too quick")
	var act *mailapi.RuleActivity
	for _, a := range r.activity() {
		if a.Action == "capture" && a.Undoable {
			a := a
			act = &a
		}
	}
	if act == nil {
		t.Fatalf("activity: %+v", r.activity())
	}
	r.post("/api/v1/rules/activity/"+act.ID+"/undo", nil, 200)
	r.drain()
	if countMsg(r, "INBOX", msgID) != 1 || r.job().Status != mailapi.OutboundRestored {
		t.Errorf("inbox %d job %+v", countMsg(r, "INBOX", msgID), r.job())
	}
	var n int
	_ = r.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_custody`).Scan(&n)
	if n != 0 {
		t.Errorf("custody rows: %d", n)
	}
}

func TestRuleMailBounce(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.arrive("Will bounce")
	r.drain()
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	pid, outID := ds[0].Header.Get("X-Postern-Id"), ds[0].Header.Get("Message-ID")
	bounce := "From: Mail Delivery System <MAILER-DAEMON@dev.test>\r\nTo: " + nmMe + "\r\nSubject: Undelivered Mail Returned to Sender\r\n" +
		"Message-ID: <bounce-1@dev.test>\r\nDate: " + time.Now().Format(time.RFC1123Z) + "\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"b1\"\r\n\r\n--b1\r\nContent-Type: text/plain\r\n\r\n" +
		"Your message could not be delivered.\r\n--b1\r\nContent-Type: message/delivery-status\r\n\r\nReporting-MTA: dns; dev.test\r\n\r\n" +
		"Final-Recipient: rfc822; " + nmMe2 + "\r\nAction: failed\r\nStatus: 5.1.1\r\nDiagnostic-Code: smtp; 550 5.1.1 user unknown\r\n" +
		"--b1\r\nContent-Type: text/rfc822-headers\r\n\r\nFrom: " + nmMe + "\r\nMessage-ID: " + outID + "\r\nX-Postern-Id: " + pid + "\r\n--b1--\r\n"
	r.box(nmMe, "INBOX").Append([]byte(bounce), nil, time.Now())
	r.sync(r.mbxID)
	r.drain()
	q := r.queue()
	if len(q.Items) != 1 || q.Items[0].Bounce == nil || !strings.Contains(q.Items[0].Bounce.Reason, "550 5.1.1") ||
		q.Items[0].Status != mailapi.OutboundNeedsAttention || q.Attention != 1 {
		t.Fatalf("queue: %+v", q)
	}
	if r.in("INBOX", "bounce-1@dev.test") || !r.in("Trash", "bounce-1@dev.test") {
		t.Error("the bounce was not moved to Trash")
	}
	if a := r.takeAlerts(); !contains(a, automation.AlertQueueNeedsAttention) {
		t.Errorf("alerts: %v", a)
	}
	// Retry sends it again with a new Message-ID.
	r.post("/api/v1/rules/queue/"+q.Items[0].ID+"/retry", nil, 200)
	r.drain()
	ds = r.deliveries()
	if len(ds) != 2 || ds[1].Header.Get("Message-ID") == outID {
		t.Errorf("resend: %d", len(ds))
	}
}

// ─── housekeeping ───

func TestRuleMailCustodyRetention(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.CustodyRetentionDays = 1 })
	// A redirect's kept source expires; a capture is kept until deleted.
	red := r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.arrive("Expiring")
	r.drain()
	if resp, b := r.do("DELETE", "/api/v1/rules/"+red, userA, nil); resp.StatusCode >= 300 {
		t.Fatalf("delete rule: %d %s", resp.StatusCode, b)
	}
	r.rule("Capture", map[string]any{"type": "capture"})
	r.arrive("Kept")
	r.drain()
	kinds := func() []string {
		rows, err := r.d.Store.R.Query(`SELECT kind FROM mail_custody ORDER BY kind`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			out = append(out, k)
		}
		return out
	}
	if k := kinds(); strings.Join(k, ",") != "capture,redirect_source" {
		t.Fatalf("kinds: %v", k)
	}
	// The sent redirect's copy is kept through the bounce watch window
	// (14 days, REVIEW-B #1), then for the retention after the job finished.
	r.setOffset(49 * time.Hour)
	r.s.automation.CleanupRuleMail(r.ctx)
	if k := kinds(); strings.Join(k, ",") != "capture,redirect_source" {
		t.Errorf("inside the bounce watch window: %v", k)
	}
	r.setOffset(15 * 24 * time.Hour)
	r.s.automation.CleanupRuleMail(r.ctx)
	if k := kinds(); strings.Join(k, ",") != "capture" {
		t.Errorf("after retention: %v", k)
	}
}
