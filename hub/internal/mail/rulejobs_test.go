package mail

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/automation"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Rules phase C (docs/dev/rules/PHASE-C.md) end to end: automatic replies,
// webhooks, rule notifications, alerts and alert channels, the outbound
// guard, restarts, and the MailManager import. Same environment as the
// phase B tests (rulemail_test.go): the real automation service, the real
// IMAP/SMTP adapter, devmail, and httptest servers for webhooks and
// channels.

// ─── helpers ───

// arriveRaw delivers a hand-made message to nmMe's inbox and syncs.
func (r *rmEnv) arriveRaw(from, subject string, extra ...string) string {
	r.t.Helper()
	r.seq++
	id := fmt.Sprintf("raw-%d-%d@shop.test", time.Now().UnixNano(), r.seq)
	var b strings.Builder
	for _, h := range extra {
		b.WriteString(h + "\r\n")
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nBody of %s\r\n",
		from, nmMe, subject, time.Now().Format(time.RFC1123Z), id, subject)
	r.box(nmMe, "INBOX").Append([]byte(b.String()), nil, time.Now())
	r.sync(r.mbxID)
	return id
}

// sentTo returns the rule mails delivered to an address (local or not).
func (r *rmEnv) sentTo(addr string) []*mail.Message {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*mail.Message
	for _, d := range r.got {
		if !contains(d.To, addr) && !contains(d.External, addr) {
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

// stepActivity returns the activity entries of one step type, oldest first.
func (r *rmEnv) stepActivity(action string) []mailapi.RuleActivity {
	var out []mailapi.RuleActivity
	all := r.activity()
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Action == action {
			out = append(out, all[i])
		}
	}
	return out
}

func (r *rmEnv) drainJobs() { r.s.automation.DrainJobs(r.ctx) }

type ruleJob struct{ ID, Kind, Target, Status, Error string }

func (r *rmEnv) ruleJobs(kind string) []ruleJob {
	r.t.Helper()
	rows, err := r.d.Store.R.Query(`SELECT id, kind, target, status, error FROM rule_jobs WHERE user_id = ? AND kind = ? ORDER BY created_at, id`, userA, kind)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []ruleJob
	for rows.Next() {
		var j ruleJob
		_ = rows.Scan(&j.ID, &j.Kind, &j.Target, &j.Status, &j.Error)
		out = append(out, j)
	}
	return out
}

func (r *rmEnv) alertList() []automation.Alert {
	r.t.Helper()
	var l struct {
		Alerts []automation.Alert `json:"alerts"`
	}
	if c := r.getJSON("/api/v1/alerts", userA, &l); c != 200 {
		r.t.Fatalf("alerts: %d", c)
	}
	return l.Alerts
}

// hookServer records requests and answers with a settable status.
type hookServer struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	reqs   []hookReq
}

type hookReq struct {
	Method, Path, Query string
	Header              http.Header
	Body                []byte
}

func newHookServer(t *testing.T) *hookServer {
	h := &hookServer{status: 200}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		h.mu.Lock()
		h.reqs = append(h.reqs, hookReq{req.Method, req.URL.Path, req.URL.RawQuery, req.Header.Clone(), b})
		st := h.status
		h.mu.Unlock()
		w.WriteHeader(st)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hookServer) setStatus(s int) {
	h.mu.Lock()
	h.status = s
	h.mu.Unlock()
}

func (h *hookServer) requests() []hookReq {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]hookReq(nil), h.reqs...)
}

// ─── automatic replies ───

func TestRuleAutoReply(t *testing.T) {
	r := newRMEnv(t)
	ruleID := r.rule("Away", map[string]any{"type": "reply", "text": "I'm away until Monday."})
	msgID := r.arrive("Question 1")

	// The rule only queued the reply.
	if j := r.job(); j.Kind != "reply" || j.Stage != mailapi.StagePending || len(r.sentTo(rmShop)) != 0 {
		t.Fatalf("job: %+v", j)
	}
	r.drain()

	got := r.sentTo(rmShop)
	if len(got) != 1 {
		t.Fatalf("replies: %d", len(got))
	}
	h := got[0].Header
	if h.Get("Subject") != "Re: Question 1" || h.Get("Auto-Submitted") != "auto-replied" || h.Get("In-Reply-To") != "<"+msgID+">" ||
		!strings.Contains(h.Get("References"), "<"+msgID+">") || !strings.Contains(h.Get("From"), nmMe) || !strings.Contains(h.Get("To"), rmShop) ||
		h.Get("X-Postern-Rule") != ruleID || !strings.Contains(h.Get("X-Postern-Id"), "/rob_") {
		t.Errorf("reply headers: %v", h)
	}
	body, _ := io.ReadAll(got[0].Body)
	if !strings.Contains(string(body), "away until Monday") {
		t.Errorf("reply body: %q", body)
	}
	if !r.in("INBOX", msgID) {
		t.Error("the original left the inbox")
	}
	if n := r.box(nmMe, "Sent").Len(); n != 1 {
		t.Errorf("Sent copies: %d (keepSentCopy defaults to true)", n)
	}
	if j := r.job(); j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent || j.CustodyID != "" {
		t.Errorf("job: %+v", j)
	}
	q := r.queue()
	if len(q.Items) != 1 || q.Items[0].Kind != "reply" || q.Items[0].Status != mailapi.OutboundSent {
		t.Errorf("queue: %+v", q.Items)
	}
	resp, eml := r.do("GET", "/api/v1/rules/queue/"+q.Items[0].ID+"/eml", userA, nil)
	if resp.StatusCode != 200 || !bytes.Contains(eml, []byte("away until Monday")) {
		t.Errorf("queue .eml: %d %s", resp.StatusCode, eml)
	}
	if a := r.stepActivity("reply"); len(a) != 1 || a[0].Outcome != mailapi.OutcomeDone || a[0].Undoable {
		t.Errorf("activity: %+v", a)
	}

	// Once per sender per mailbox a day (durable: the rows are the record).
	r.arrive("Question 2")
	r.drain()
	if n := len(r.sentTo(rmShop)); n != 1 {
		t.Errorf("second reply within a day: %d sent", n)
	}
	if a := r.stepActivity("reply"); len(a) != 2 || a[1].Outcome != mailapi.OutcomeSkipped || !strings.Contains(a[1].Detail, "Already replied") {
		t.Errorf("activity: %+v", a)
	}
	// After a restart the earlier reply still counts.
	r.restart()
	r.arrive("Question 3")
	r.drain()
	if n := len(r.sentTo(rmShop)); n != 1 {
		t.Errorf("reply after a restart within a day: %d sent", n)
	}
	// A day later the sender gets one again.
	r.setOffset(25 * time.Hour)
	r.arrive("Question 4")
	r.drain()
	if n := len(r.sentTo(rmShop)); n != 2 {
		t.Errorf("reply a day later: %d sent, want 2", n)
	}
}

func TestRuleAutoReplyGuards(t *testing.T) {
	r := newRMEnv(t)
	const tag = "feedc0ffee00"
	if err := r.d.Store.Tx(r.ctx, func(tx *store.Tx) error { return store.SetKV(tx, "rules:hub_tag", tag) }); err != nil {
		t.Fatal(err)
	}
	r.rule("Away", map[string]any{"type": "reply", "text": "Away."})
	r.arriveRaw("Ann <a1@shop.test>", "Auto", "Auto-Submitted: auto-replied")
	r.arriveRaw("Ann <a2@shop.test>", "List", "List-Id: <news.shop.test>")
	r.arriveRaw("Shop <noreply@shop.test>", "No reply")
	r.arriveRaw("Ann <a3@shop.test>", "Bulk", "Precedence: bulk")
	r.arriveRaw("Ann <a4@shop.test>", "Suppress", "X-Auto-Response-Suppress: OOF, AutoReply")
	r.arriveRaw("Ann <a5@shop.test>", "Reply-To no-reply", "Reply-To: <do-not-reply@shop.test>")
	// Only in the full header block (not in the stored subset): checked by the worker.
	r.arriveRaw("Ann <a6@shop.test>", "Ours", "X-Postern-Id: "+tag+"/rob_abc")
	r.arriveRaw("Ann <a7@shop.test>", "DSN", "Return-Path: <>")
	r.drain()

	r.mu.Lock()
	n := len(r.got)
	r.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d automatic replies sent, want none", n)
	}
	acts := r.stepActivity("reply")
	if len(acts) != 8 {
		t.Fatalf("activity: %d entries", len(acts))
	}
	for _, a := range acts {
		t.Logf("%q: %s", a.Subject, a.Detail)
		if a.Outcome != mailapi.OutcomeSkipped || a.Detail == "" {
			t.Errorf("%q: %s %q", a.Subject, a.Outcome, a.Detail)
		}
	}
	for _, j := range r.jobs() {
		if j.Status != "skipped" {
			t.Errorf("job not skipped: %+v", j)
		}
	}
}

// Automatic replies count in the daily limits like any rule mail.
func TestRuleAutoReplyLimit(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.Limits.PerRulePerDay = 1 })
	r.rule("Away", map[string]any{"type": "reply", "text": "Away."})
	now := time.Now()
	r.deliver(nmMe, "INBOX", "ann@shop.test", "One", now, now, false)
	r.deliver(nmMe, "INBOX", "bob@shop.test", "Two", now, now, false)
	r.sync(r.mbxID)
	r.drain()
	r.mu.Lock()
	n := len(r.got)
	r.mu.Unlock()
	if n != 1 {
		t.Fatalf("sent %d, want 1", n)
	}
	var paused int
	for _, j := range r.jobs() {
		if j.Status == mailapi.OutboundPaused && j.ErrorClass == "limit" {
			paused++
		}
	}
	if paused != 1 {
		t.Errorf("jobs: %+v", r.jobs())
	}
	if al := r.alertList(); len(al) != 1 || al[0].Kind != automation.AlertSendingPaused {
		t.Errorf("alerts: %+v", al)
	}
}

// A kill at each point of a reply's way, then a restart: exactly one reply.
func TestRuleAutoReplyRestart(t *testing.T) {
	for _, p := range []struct{ name, stage, send string }{
		{name: "pending"},
		{name: "queued", stage: mailapi.StageQueued},
		{name: "send_started", send: "before"},
		{name: "sent_not_recorded", send: "after"},
	} {
		t.Run(p.name, func(t *testing.T) {
			r := newRMEnv(t)
			r.rule("Away", map[string]any{"type": "reply", "text": "Away."})
			dead := p.name == "pending"
			crash := func(cond bool) error {
				if dead || cond {
					dead = true
					return fmt.Errorf("killed")
				}
				return nil
			}
			r.setHooks(automation.RuleMailHooks{
				BeforeStage: func(string, string) error { return crash(false) },
				AfterStage:  func(_, s string) error { return crash(p.stage != "" && s == p.stage) },
				BeforeSend:  func(string) error { return crash(p.send == "before") },
				AfterSend:   func(string) error { return crash(p.send == "after") },
			})
			r.arrive("Crash " + p.name)
			r.s.automation.DrainRuleMail(r.ctx)
			if !dead {
				t.Fatalf("no crash: %+v", r.jobs())
			}
			r.setHooks(automation.RuleMailHooks{})
			r.restart()
			if p.send != "" {
				r.s.automation.DrainRuleMail(r.ctx)
				if j := r.job(); j.Stage != mailapi.StageQueued {
					t.Fatalf("in-doubt reply resolved too early: %+v", j)
				}
				r.sync(r.mbxID)
				// The Sent folder is asked once the in-doubt grace (10 min,
				// REVIEW-B #2) has passed.
				r.setOffset(11 * time.Minute)
			}
			r.drain()
			r.sync(r.mbxID)
			r.drain()
			if n := len(r.sentTo(rmShop)); n != 1 {
				t.Errorf("%d replies sent, want 1", n)
			}
			if j := r.job(); j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
				t.Errorf("job: %+v", j)
			}
		})
	}
}

// ─── webhooks ───

func TestRuleWebhook(t *testing.T) {
	r := newRMEnv(t)
	hook := newHookServer(t)
	ruleID := r.rule("Hook", map[string]any{"type": "webhook", "url": hook.URL + "/in"})
	msgID := r.arrive("Order 1")

	// The new-mail path only queued it.
	if js := r.ruleJobs("webhook"); len(js) != 1 || js[0].Status != "waiting" || len(hook.requests()) != 0 {
		t.Fatalf("jobs: %+v, requests %d", js, len(hook.requests()))
	}
	r.drainJobs()
	reqs := hook.requests()
	if len(reqs) != 1 || reqs[0].Method != "POST" || reqs[0].Path != "/in" || reqs[0].Header.Get("Content-Type") != "application/json" {
		t.Fatalf("requests: %+v", reqs)
	}
	var p automation.WebhookPayload
	if err := json.Unmarshal(reqs[0].Body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Event != "rule.matched" || p.RuleID != ruleID || p.Rule != "Hook" || p.Mailbox != nmMe || p.MailboxID != r.mbxID || p.Sender != rmShop ||
		p.Subject != "Order 1" || p.MessageIDHeader != msgID || p.ReceivedAt == "" || p.DeliveryID != reqs[0].Header.Get("X-Postern-Delivery") {
		t.Errorf("payload: %+v", p)
	}
	if bytes.Contains(reqs[0].Body, []byte("Body of")) {
		t.Error("the webhook carries the message body")
	}
	if a := r.stepActivity("webhook"); len(a) != 1 || a[0].Outcome != mailapi.OutcomeDone || !strings.Contains(a[0].Detail, "HTTP 200") {
		t.Errorf("activity: %+v", a)
	}

	// A server error is retried.
	hook.setStatus(503)
	r.arrive("Order 2")
	r.drainJobs()
	if js := r.ruleJobs("webhook"); js[1].Status != "waiting" || !strings.Contains(js[1].Error, "503") {
		t.Fatalf("after a 503: %+v", js[1])
	}
	hook.setStatus(200)
	r.drainJobs()
	if n := len(hook.requests()); n != 2 {
		t.Fatalf("retried before its time: %d requests", n)
	}
	r.setOffset(2 * time.Minute)
	r.drainJobs()
	if js := r.ruleJobs("webhook"); len(hook.requests()) != 3 || js[1].Status != "done" {
		t.Errorf("after the retry: %+v, %d requests", js[1], len(hook.requests()))
	}

	// A refusal (4xx) fails at once: activity failed, alert rule_failed.
	hook.setStatus(404)
	r.arrive("Order 3")
	r.drainJobs()
	if js := r.ruleJobs("webhook"); js[2].Status != "failed" {
		t.Errorf("after a 404: %+v", js[2])
	}
	if a := r.stepActivity("webhook"); a[2].Outcome != mailapi.OutcomeFailed {
		t.Errorf("activity: %+v", a[2])
	}
	if al := r.alertList(); len(al) != 1 || al[0].Kind != automation.AlertRuleFailed || al[0].RuleID != ruleID {
		t.Errorf("alerts: %+v", al)
	}
}

// The outbound guard: a webhook to an internal address is never called.
func TestRuleWebhookGuard(t *testing.T) {
	r := newRMEnv(t)
	r.strict = true
	r.wire()
	hook := newHookServer(t) // on 127.0.0.1
	r.rule("Hook", map[string]any{"type": "webhook", "url": hook.URL + "/in"})
	r.arrive("Order")
	r.drainJobs()
	if n := len(hook.requests()); n != 0 {
		t.Fatalf("the guard let %d requests through to loopback", n)
	}
	js := r.ruleJobs("webhook")
	if len(js) != 1 || js[0].Status != "failed" || !strings.Contains(js[0].Error, "non-public") {
		t.Errorf("job: %+v", js)
	}
	// The LAN setting does not open loopback.
	r.s.automation.SetHookPolicy(true, false)
	r.arrive("Order 2")
	r.drainJobs()
	if n := len(hook.requests()); n != 0 {
		t.Errorf("loopback reached with LAN allowed: %d", n)
	}
}

// A kill while a webhook job runs: after the restart it is delivered once.
func TestRuleWebhookRestart(t *testing.T) {
	r := newRMEnv(t)
	hook := newHookServer(t)
	r.rule("Hook", map[string]any{"type": "webhook", "url": hook.URL})
	r.jobHook = automation.JobHooks{AfterStart: func(string, string) error { return fmt.Errorf("killed") }}
	r.wire()
	r.arrive("Order")
	r.drainJobs()
	if js := r.ruleJobs("webhook"); len(js) != 1 || js[0].Status != "running" || len(hook.requests()) != 0 {
		t.Fatalf("jobs: %+v", js)
	}
	r.jobHook = automation.JobHooks{}
	r.restart()
	r.s.automation.ReconcileJobs(r.ctx)
	r.drainJobs()
	r.drainJobs()
	if n := len(hook.requests()); n != 1 {
		t.Errorf("%d deliveries, want 1", n)
	}
	if js := r.ruleJobs("webhook"); js[0].Status != "done" {
		t.Errorf("job: %+v", js[0])
	}
	if a := r.stepActivity("webhook"); len(a) != 1 || a[0].Outcome != mailapi.OutcomeDone {
		t.Errorf("activity: %+v", a)
	}
}

// ─── notifications and alert channels ───

func TestRuleNotify(t *testing.T) {
	r := newRMEnv(t)
	ntfy := newHookServer(t)
	r.putJSON("/api/v1/alerts/channels", map[string]any{"ntfy": map[string]any{"enabled": true, "server": ntfy.URL, "topic": "mail-alerts"}}, 200)
	r.rule("VIP", map[string]any{"type": "notifyMessage", "message": "VIP mail", "alertChannels": true})
	r.arrive("Hello")
	r.notes.take()
	r.drainJobs()
	var found *core.Notification
	for _, n := range r.notes.take() {
		if n.Title == "VIP mail" {
			n := n
			found = &n
		}
	}
	if found == nil || found.Kind != core.NotifyMail || found.Subject != "Hello" || found.ThreadID == "" {
		t.Fatalf("notification: %+v", found)
	}
	reqs := ntfy.requests()
	if len(reqs) != 1 || reqs[0].Path != "/mail-alerts" || !strings.Contains(string(reqs[0].Body), "VIP mail") {
		t.Fatalf("ntfy: %+v", reqs)
	}
	if a := r.stepActivity("notifyMessage"); len(a) != 1 || a[0].Outcome != mailapi.OutcomeDone {
		t.Errorf("activity: %+v", a)
	}
	// A re-run of the same evaluation does not notify twice.
	r.drainJobs()
	if len(r.notes.take()) != 0 || len(ntfy.requests()) != 1 {
		t.Error("notified twice")
	}
}

func (r *rmEnv) putJSON(path string, body any, want int) []byte {
	r.t.Helper()
	resp, b := r.do("PUT", path, userA, body)
	if resp.StatusCode != want {
		r.t.Fatalf("PUT %s: %d %s", path, resp.StatusCode, b)
	}
	return b
}

func TestAlertChannels(t *testing.T) {
	r := newRMEnv(t)
	ntfy, discord, gotify := newHookServer(t), newHookServer(t), newHookServer(t)
	var ch automation.AlertChannels
	if c := r.getJSON("/api/v1/alerts/channels", userA, &ch); c != 200 || ch.Ntfy.Server != "https://ntfy.sh" || ch.Ntfy.Enabled {
		t.Fatalf("defaults: %d %+v", c, ch)
	}
	b := r.putJSON("/api/v1/alerts/channels", map[string]any{
		"ntfy":    map[string]any{"enabled": true, "server": ntfy.URL, "topic": "alerts", "token": "ntok-secret"},
		"discord": map[string]any{"enabled": true, "webhookUrl": discord.URL + "/api/webhooks/1/dsecret"},
		"gotify":  map[string]any{"enabled": true, "server": gotify.URL, "token": "gtok-secret"},
	}, 200)
	if bytes.Contains(b, []byte("secret")) {
		t.Errorf("a secret came back: %s", b)
	}
	_ = json.Unmarshal(b, &ch)
	if !ch.Ntfy.TokenConfigured || !ch.Discord.WebhookConfigured || !ch.Gotify.TokenConfigured || ch.Gotify.Server != gotify.URL {
		t.Errorf("channels: %+v", ch)
	}
	var raw []byte
	_ = r.d.Store.R.QueryRow(`SELECT discord_webhook FROM rule_alert_channels WHERE user_id = ?`, userA).Scan(&raw)
	if len(raw) == 0 || bytes.Contains(raw, []byte("dsecret")) {
		t.Error("the Discord webhook is not stored sealed")
	}

	// Send test, each channel in its own format.
	for _, k := range []string{"ntfy", "discord", "gotify"} {
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(r.post("/api/v1/alerts/channels/test", map[string]any{"channel": k}, 200), &res)
		if !res.OK {
			t.Errorf("test %s: %+v", k, res)
		}
	}
	if q := ntfy.requests(); len(q) != 1 || q[0].Path != "/alerts" || q[0].Header.Get("Authorization") != "Bearer ntok-secret" {
		t.Errorf("ntfy: %+v", q)
	}
	if q := discord.requests(); len(q) != 1 || q[0].Path != "/api/webhooks/1/dsecret" || !bytes.Contains(q[0].Body, []byte(`"embeds"`)) {
		t.Errorf("discord: %+v", q)
	}
	if q := gotify.requests(); len(q) != 1 || q[0].Path != "/message" || q[0].Query != "" || q[0].Header.Get("X-Gotify-Key") != "gtok-secret" {
		t.Errorf("gotify: %+v", q)
	}
	r.post("/api/v1/alerts/channels/test", map[string]any{"channel": "smoke"}, 400)
	gotify.setStatus(401)
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(r.post("/api/v1/alerts/channels/test", map[string]any{"channel": "gotify"}, 200), &res)
	if res.OK || !strings.Contains(res.Error, "401") {
		t.Errorf("failing test: %+v", res)
	}
	gotify.setStatus(200)

	// "" clears a secret; absent keeps it.
	_ = json.Unmarshal(r.putJSON("/api/v1/alerts/channels", map[string]any{"ntfy": map[string]any{"token": ""}, "gotify": map[string]any{"enabled": true}}, 200), &ch)
	if ch.Ntfy.TokenConfigured || !ch.Gotify.TokenConfigured {
		t.Errorf("after clearing: %+v", ch)
	}
	r.putJSON("/api/v1/alerts/channels", map[string]any{"discord": map[string]any{"webhookUrl": "ftp://x"}}, 400)
	r.putJSON("/api/v1/alerts/channels", map[string]any{"ntfy": map[string]any{"topic": "no spaces"}}, 400)

	// With the production guard, local servers are refused unless the admin allows LAN targets.
	r.strict = true
	r.wire()
	resp, eb := r.do("PUT", "/api/v1/alerts/channels", userA, map[string]any{"gotify": map[string]any{"server": "http://192.168.1.5"}})
	if resp.StatusCode != 400 || !strings.Contains(string(eb), "gotify.server: ") {
		t.Errorf("LAN server accepted: %d %s", resp.StatusCode, eb)
	}
	r.putJSON("/api/v1/alerts/channels", map[string]any{"discord": map[string]any{"webhookUrl": "https://example.com/hook"}}, 400)
	r.s.automation.SetHookPolicy(true, false)
	r.putJSON("/api/v1/alerts/channels", map[string]any{"gotify": map[string]any{"server": "http://192.168.1.5"}}, 200)
	r.putJSON("/api/v1/alerts/channels", map[string]any{"gotify": map[string]any{"server": "http://127.0.0.1:8080"}}, 400)
}

func TestAlertsDedupeAndDismiss(t *testing.T) {
	r := newRMEnv(t)
	ntfy, gotify := newHookServer(t), newHookServer(t)
	r.putJSON("/api/v1/alerts/channels", map[string]any{
		"ntfy":   map[string]any{"enabled": true, "server": ntfy.URL, "topic": "alerts"},
		"gotify": map[string]any{"enabled": false, "server": gotify.URL, "token": "t"},
	}, 200)
	if al := r.alertList(); len(al) != 0 {
		t.Fatalf("alerts: %+v", al)
	}
	a := r.s.automation
	r.notes.take()
	d := automation.AlertDetail{Message: "Sending failed", MailboxID: r.mbxID, RuleID: "rul_1"}
	for i := 0; i < 3; i++ {
		a.RecordAlert(r.ctx, userA, automation.AlertQueueNeedsAttention, d)
	}
	r.drainJobs()
	al := r.alertList()
	if len(al) != 1 || al[0].Kind != automation.AlertQueueNeedsAttention || !strings.Contains(al[0].Message, "3 times") || al[0].DismissedAt != "" {
		t.Fatalf("alerts: %+v", al)
	}
	if n := len(ntfy.requests()); n != 1 {
		t.Errorf("ntfy got %d alerts, want 1", n)
	}
	if n := len(gotify.requests()); n != 0 {
		t.Errorf("a disabled channel got %d alerts", n)
	}
	var system int
	for _, n := range r.notes.take() {
		if n.Kind == core.NotifySystem {
			system++
		}
	}
	if system != 1 {
		t.Errorf("%d device notifications, want 1", system)
	}
	// Another condition is another alert.
	a.RecordAlert(r.ctx, userA, automation.AlertMailboxNeedsSignin, automation.AlertDetail{Message: "Sign in", MailboxID: r.mbxID})
	if n := len(r.alertList()); n != 2 {
		t.Errorf("alerts: %d", n)
	}
	// Dismissed: listed after the open ones; the next occurrence is new.
	resp, _ := r.do("POST", "/api/v1/alerts/"+al[0].ID+"/dismiss", userA, nil)
	if resp.StatusCode != 204 {
		t.Fatalf("dismiss: %d", resp.StatusCode)
	}
	r.post("/api/v1/alerts/"+al[0].ID+"/dismiss", nil, 204)
	r.post("/api/v1/alerts/alr_nope/dismiss", nil, 404)
	if resp, _ := r.do("POST", "/api/v1/alerts/"+al[0].ID+"/dismiss", userB, nil); resp.StatusCode != 404 {
		t.Errorf("another user dismissed it: %d", resp.StatusCode)
	}
	a.RecordAlert(r.ctx, userA, automation.AlertQueueNeedsAttention, d)
	r.drainJobs()
	al = r.alertList()
	if len(al) != 3 || al[0].DismissedAt != "" || al[1].DismissedAt != "" || al[2].DismissedAt == "" {
		t.Errorf("order: %+v", al)
	}
	if n := len(ntfy.requests()); n != 3 {
		t.Errorf("ntfy got %d alerts, want 3", n)
	}
	var other struct {
		Alerts []automation.Alert `json:"alerts"`
	}
	r.getJSON("/api/v1/alerts", userB, &other)
	if len(other.Alerts) != 0 {
		t.Error("alerts leak to another user")
	}
}

// Rule mail that runs out of retries raises one stored alert per
// condition, not one per attempt or item.
func TestAlertFromRuleMail(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.stopSMTP()
	r.arrive("Will fail")
	r.failUntilAttention()
	al := r.alertList()
	if len(al) != 1 || al[0].Kind != automation.AlertQueueNeedsAttention || al[0].OutboundID == "" {
		t.Errorf("alerts: %+v", al)
	}
}

// ─── import from MailManager ───

// mmFixture builds a MailManager database from its migrations.
func mmFixture(t *testing.T, accounts [][2]string, rules []map[string]any) string {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("testdata", "mailmanager_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mailmanager.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatalf("schema: %v", err)
	}
	for i, a := range accounts {
		if _, err := db.Exec(`INSERT INTO accounts(id, provider, display_name, mailbox_address, login_identity, imap_host, imap_port, imap_secure,
			smtp_host, smtp_port, smtp_secure, created_at) VALUES (?, 'outlook', ?, ?, ?, 'outlook.office365.com', 993, 1, 'smtp.office365.com', 587, 0, ?)`,
			a[0], a[1], a[1], a[1], 1700000000000+i); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range rules {
		def := map[string]any{"match": "all", "conditions": r["conditions"], "exceptions": []any{}, "actions": r["actions"], "stopProcessing": false}
		if def["conditions"] == nil {
			def["conditions"] = []any{}
		}
		b, _ := json.Marshal(def)
		var acc any
		if r["account"] != nil {
			acc = r["account"]
		}
		if _, err := db.Exec(`INSERT INTO rules(id, account_id, name, enabled, mode, position, definition, created_at, updated_at) VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?)`,
			r["id"], acc, r["name"], r["mode"], i+1, string(b), 1700000000000+i, 1700000000000+i); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestImportMailManager(t *testing.T) {
	r := newRMEnv(t)
	from := []any{map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "shop.test"}}
	path := mmFixture(t, [][2]string{{"acc-me", strings.ToUpper(nmMe)}, {"acc-other", "other@elsewhere.test"}}, []map[string]any{
		{"id": "r1", "account": "acc-me", "name": "Redirect shop", "mode": "live", "conditions": from,
			"actions": []any{map[string]any{"type": "redirect", "to": []string{nmMe2}, "subjectPrefix": "[FWD]"}}},
		{"id": "r2", "name": "Everything read", "mode": "dry_run", "actions": []any{map[string]any{"type": "mark_read"}, map[string]any{"type": "flag"}}},
		{"id": "r3", "account": "acc-other", "name": "Other box", "mode": "live", "conditions": from, "actions": []any{map[string]any{"type": "capture"}}},
		{"id": "r4", "account": "acc-me", "name": "Scripted", "mode": "live", "conditions": from,
			"actions": []any{map[string]any{"type": "run_script", "scriptId": "s1"}}},
		{"id": "r5", "account": "acc-me", "name": "File it", "mode": "live", "conditions": from,
			"actions": []any{map[string]any{"type": "copy", "folder": "Keep"}, map[string]any{"type": "move", "folder": "Keep"}}},
		{"id": "r6", "account": "acc-me", "name": "Lookahead", "mode": "live",
			"conditions": []any{map[string]any{"kind": "text", "part": "subject", "op": "regex", "value": "^(?=invoice)"}},
			"actions":    []any{map[string]any{"type": "delete", "permanent": true}}},
		{"id": "r7", "account": "acc-me", "name": "Missing folder", "mode": "live", "conditions": from,
			"actions": []any{map[string]any{"type": "move", "folder": "Nowhere"}}},
		{"id": "r8", "account": "acc-me", "name": "Tell me", "mode": "live", "conditions": from, "actions": []any{
			map[string]any{"type": "notify", "message": "Shop mail"}, map[string]any{"type": "webhook", "url": "https://hooks.example.com/x"},
			map[string]any{"type": "reply", "text": "Thanks!", "keepSentCopy": false}, map[string]any{"type": "mark_unread"}}},
	})
	mm, err := automation.OpenMailManagerDB(r.ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer mm.Close()
	a := r.s.automation
	rules := func() []mailapi.Rule {
		var l struct {
			Rules []mailapi.Rule `json:"rules"`
		}
		r.getJSON("/api/v1/rules", userA, &l)
		return l.Rules
	}

	// Dry run: a report, nothing created.
	res, err := a.ImportMailManager(r.ctx, mm, userA, true)
	if err != nil {
		t.Fatal(err)
	}
	if in, ex, sk := res.Counts(); in != 4 || ex != 0 || sk != 4 || len(rules()) != 0 {
		t.Fatalf("dry run: %d %d %d, rules %d\n%+v", in, ex, sk, len(rules()), res.Rules)
	}

	res, err = a.ImportMailManager(r.ctx, mm, userA, false)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	res.Print(&out)
	report := out.String()
	for _, want := range []string{"other@elsewhere.test → no Postern mailbox", "\"Scripted\": it runs a script", "\"Other box\": unknown mailbox",
		"\"Lookahead\" [me@dev.test]: Postern can't use it", "\"Missing folder\" [me@dev.test]: folder \"Nowhere\"", "Live in MailManager; imported in Test mode",
		"4 imported, 0 already there, 4 skipped", "captured mail"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	got := map[string]mailapi.Rule{}
	for _, x := range rules() {
		got[x.Name] = x
		if x.Mode != mailapi.RuleModeTest {
			t.Errorf("%q is not in test mode", x.Name)
		}
	}
	if len(got) != 4 {
		t.Fatalf("rules: %+v", got)
	}
	if x := got["Redirect shop"]; len(x.Steps) != 1 || x.Steps[0].Type != "redirect" || *x.Steps[0].SubjectPrefix != "[FWD]" ||
		len(x.MailboxIDs) != 1 || x.MailboxIDs[0] != r.mbxID || len(x.Conditions) != 1 || x.Conditions[0].Op != "domain" {
		t.Errorf("redirect rule: %+v", x)
	}
	if x := got["Everything read"]; !x.Actions.MarkRead || !x.Actions.Flag || len(x.Conditions) != 1 || x.Conditions[0].Kind != "header" ||
		len(x.MailboxIDs) != 1 || x.MailboxIDs[0] != r.mbxID {
		t.Errorf("global rule: %+v", x)
	}
	if x := got["File it"]; x.Actions.MoveToFolderID != r.folderID("Keep") || len(x.Steps) != 1 || x.Steps[0].FolderID != r.folderID("Keep") {
		t.Errorf("folder rule: %+v", x)
	}
	x := got["Tell me"]
	var types []string
	for _, s := range x.Steps {
		types = append(types, s.Type)
	}
	if strings.Join(types, ",") != "notifyMessage,webhook,reply,markUnread" || !x.Steps[0].AlertChannels || x.Steps[0].Message != "Shop mail" ||
		x.Steps[2].KeepSentCopy == nil || *x.Steps[2].KeepSentCopy {
		t.Errorf("notify rule: %+v", x.Steps)
	}

	// Idempotent: a re-run adds nothing.
	res, err = a.ImportMailManager(r.ctx, mm, userA, false)
	if err != nil {
		t.Fatal(err)
	}
	if in, ex, sk := res.Counts(); in != 0 || ex != 4 || sk != 4 || len(rules()) != 4 {
		t.Errorf("re-run: %d %d %d, rules %d", in, ex, sk, len(rules()))
	}

	// The imported rules run in test mode: they record, they don't act.
	msgID := r.arrive("Imported")
	r.drain()
	if !r.in("INBOX", msgID) || len(r.deliveries()) != 0 {
		t.Error("an imported rule acted in test mode")
	}
	sim := 0
	for _, e := range r.activity() {
		if e.Outcome == mailapi.OutcomeSimulated {
			sim++
		}
	}
	if sim == 0 {
		t.Error("no simulated activity from the imported rules")
	}
}
