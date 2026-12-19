package automation

import (
	"context"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// Batch 2I: triggers, Quick Steps, run on folder.

func (h *harness) msgIn(id, mailbox, date string, from mailapi.Address, subject string, folders ...string) mailapi.Message {
	m := mailapi.Message{ID: id, ThreadID: "thr_" + id, MailboxID: mailbox, From: from, Subject: subject, FolderIDs: folders,
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Date: date, MessageIDHeader: id + "@mail.test"}
	h.core.AddMessage(user1, mailapi.Content{Message: m, Text: "body of " + id})
	return m
}

func (h *harness) folders() {
	h.core.AddRuleFolder(mailapi.RuleFolder{ID: "fld_inbox", MailboxID: "mbx_work", Name: "INBOX", Path: "INBOX", Role: "inbox"})
	h.core.AddRuleFolder(mailapi.RuleFolder{ID: "fld_clients", MailboxID: "mbx_work", Name: "Clients", Path: "Clients"})
	h.core.AddRuleFolder(mailapi.RuleFolder{ID: "fld_acme", MailboxID: "mbx_work", Name: "Acme", Path: "Clients/Acme", ParentID: "fld_clients"})
	h.core.AddRuleFolder(mailapi.RuleFolder{ID: "fld_home_inbox", MailboxID: "mbx_home", Name: "INBOX", Path: "INBOX", Role: "inbox"})
}

// stepCalls records the calls of a (fake) step runner.
func (h *harness) fakeStep(typ string) *[]string {
	var calls []string
	h.svc.RegisterStep(typ, StepRunnerFunc(func(_ context.Context, sc *StepContext) StepResult {
		calls = append(calls, sc.Message.Message.ID+" "+sc.Trigger)
		return StepResult{Detail: "queued"}
	}))
	return &calls
}

func TestTriggerFieldsCRUD(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	var e apiErr

	// Old-style rules come back as newMail.
	r := h.createRule(map[string]any{"name": "Plain", "query": "from:x", "actions": map[string]any{"flag": true}})
	if r.Trigger != "newMail" || r.IntervalMinutes != 0 || r.QuickStep != nil {
		t.Errorf("default: %+v", r)
	}
	// Periodic: interval defaults to 60, folders checked.
	p := h.createRule(map[string]any{"name": "Old newsletters", "trigger": "periodic", "folderIds": []string{"fld_clients", "fld_clients"},
		"conditions": []any{map[string]any{"kind": "age", "op": "older", "count": 7, "unit": "days"}}, "actions": map[string]any{"archive": true}})
	if p.Trigger != "periodic" || p.IntervalMinutes != 60 || strings.Join(p.FolderIDs, ",") != "fld_clients" {
		t.Errorf("periodic: %+v", p)
	}
	for _, bad := range []map[string]any{
		{"name": "x", "trigger": "periodic", "intervalMinutes": 5, "query": "from:x", "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "periodic", "intervalMinutes": 20000, "query": "from:x", "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "periodic", "folderIds": []string{"fld_nope"}, "query": "from:x", "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "periodic", "mailboxIds": []string{"mbx_home"}, "folderIds": []string{"fld_clients"}, "query": "from:x", "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "sometimes", "query": "from:x", "actions": map[string]any{"flag": true}},
		{"name": "x", "query": "from:x", "quickStep": map[string]any{"toolbar": true}, "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "manual", "quickStep": map[string]any{"toolbar": true, "icon": "rocket"}, "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "manual", "quickStep": map[string]any{"shortcut": 10}, "actions": map[string]any{"flag": true}},
		{"name": "x", "conditions": []any{map[string]any{"kind": "age", "op": "older", "count": 7, "unit": "days"}}, "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "send", "conditions": []any{map[string]any{"kind": "age", "op": "older", "count": 7, "unit": "days"}}, "actions": map[string]any{"flag": true}},
		{"name": "x", "trigger": "manual", "actions": map[string]any{}},
	} {
		if c := h.do(user1, "POST", "/api/v1/rules", bad, &e); c != 400 {
			t.Errorf("%v: %d", bad, c)
		}
	}
	// Manual rules need no query or condition and start live even when they send.
	q := h.createRule(map[string]any{"name": "Send to boss", "trigger": "manual", "quickStep": map[string]any{"toolbar": true, "shortcut": 3, "icon": "forward"},
		"steps": []any{map[string]any{"type": "forward", "to": []string{"boss@example.org"}}}})
	if q.Mode != "live" || q.QuickStep == nil || q.QuickStep.Shortcut != 3 || q.QuickStep.Icon != "forward" || !q.QuickStep.Toolbar {
		t.Errorf("quick step: %+v %+v", q, q.QuickStep)
	}
	// A shortcut belongs to one Quick Step.
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Other", "trigger": "manual", "quickStep": map[string]any{"shortcut": 3},
		"actions": map[string]any{"flag": true}}, &e); c != 400 || !strings.Contains(e.Error.Message, "Send to boss") {
		t.Errorf("duplicate shortcut: %d %+v", c, e)
	}
	// Its own shortcut can be saved again.
	var upd mailapi.Rule
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+q.ID, map[string]any{"name": "Send to the boss", "quickStep": map[string]any{"shortcut": 3}}, &upd); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	// Switching to another trigger drops the Quick Step; a query is needed again.
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+q.ID, map[string]any{"trigger": "newMail"}, &e); c != 400 {
		t.Errorf("newMail without query: %d", c)
	}
	upd = mailapi.Rule{}
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+q.ID, map[string]any{"trigger": "newMail", "query": "from:x"}, &upd); c != 200 ||
		upd.QuickStep != nil || upd.Trigger != "newMail" || upd.Mode != "live" {
		t.Errorf("to newMail: %d %+v", c, upd)
	}
	// quickStep: null clears it.
	m := h.createRule(map[string]any{"name": "Q2", "trigger": "manual", "quickStep": map[string]any{"toolbar": true}, "actions": map[string]any{"flag": true}})
	upd = mailapi.Rule{}
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+m.ID, map[string]any{"quickStep": nil}, &upd); c != 200 || upd.QuickStep != nil || upd.ID != m.ID {
		t.Errorf("clear: %d %+v", c, upd)
	}
	// Persisted: the list carries the fields.
	var list struct{ Rules []mailapi.Rule }
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	found := false
	for _, x := range list.Rules {
		if x.ID == p.ID {
			found = x.Trigger == "periodic" && x.IntervalMinutes == 60 && len(x.FolderIDs) == 1
		}
	}
	if !found {
		t.Errorf("list: %+v", list.Rules)
	}
	// Sync carries the change.
	if ch := h.env.LastChange(t, user1, "rule", p.ID); ch == nil || !strings.Contains(string(ch.Data), `"trigger":"periodic"`) {
		t.Errorf("change: %+v", ch)
	}
}

func TestOnlyArrivalRulesRunOnNewMail(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	h.createRule(map[string]any{"name": "Manual", "trigger": "manual", "actions": map[string]any{"flag": true}})
	h.createRule(map[string]any{"name": "Periodic", "trigger": "periodic", "query": "from:x", "actions": map[string]any{"archive": true}})
	h.createRule(map[string]any{"name": "Send", "trigger": "send", "query": "from:x", "actions": map[string]any{"markRead": true}})
	arrival := h.createRule(map[string]any{"name": "Arrival", "query": "from:x", "actions": map[string]any{"addTagIds": []string{"tag_1"}}})
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "x@example.org"}, "Hi")
	out, err := h.svc.OnNewMessages(context.Background(), user1, []string{"msg_1"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(out["msg_1"].Matched, ",") != arrival.ID {
		t.Errorf("matched: %+v", out)
	}
	if got := h.commandTypes(); len(got) != 1 || got["rules:msg_1:tag:tag_1"].Type != "thread.tag" {
		t.Errorf("commands: %+v", got)
	}
}

func TestPeriodicRule(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	fwd := h.fakeStep(mailapi.StepForward)
	old := h.msgIn("msg_old", "mbx_work", "2026-10-01T08:00:00.000Z", mailapi.Address{Email: "news@shop.test"}, "Deals", "fld_inbox")
	h.msgIn("msg_new", "mbx_work", "2026-11-07T08:00:00.000Z", mailapi.Address{Email: "news@shop.test"}, "More deals", "fld_inbox")
	h.msgIn("msg_other", "mbx_work", "2026-10-01T08:00:00.000Z", mailapi.Address{Email: "friend@example.org"}, "Hello", "fld_inbox")
	h.msgIn("msg_home", "mbx_home", "2026-10-01T08:00:00.000Z", mailapi.Address{Email: "news@shop.test"}, "Deals", "fld_home_inbox")
	h.msgIn("msg_folder", "mbx_work", "2026-10-01T08:00:00.000Z", mailapi.Address{Email: "news@shop.test"}, "Deals", "fld_clients")
	r := h.createRule(map[string]any{"name": "Archive old deals", "trigger": "periodic", "intervalMinutes": 30, "mailboxIds": []string{"mbx_work"},
		"conditions": []any{map[string]any{"kind": "age", "op": "older", "count": 7, "unit": "days"},
			map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "shop.test"}},
		"actions": map[string]any{"archive": true, "category": "newsletters"},
		"steps":   []any{map[string]any{"type": "unflag"}, map[string]any{"type": "forward", "to": []string{"me@elsewhere.test"}}}, "mode": "live"})
	if r.Mode != "live" {
		t.Fatalf("mode %s", r.Mode)
	}
	ctx := context.Background()
	h.svc.runDueRules(ctx)
	got := h.commandTypes()
	tag := "rules:p" + versionTag(&r) + ":"
	if got[tag+"msg_old:archive"].Type != "thread.archive" || got[tag+"msg_old:"+r.ID+":step:0"].Type != "message.flag" || len(got) != 2 {
		t.Errorf("commands: %+v", got)
	}
	if len(*fwd) != 0 {
		t.Errorf("forward ran: %v", *fwd)
	}
	acts := byAction(h.activity("").Items)
	if a := acts["msg_old/forward"]; a.Outcome != "skipped" || a.Detail != detailOldMail || a.Trigger != "periodic" {
		t.Errorf("forward entry: %+v", a)
	}
	if a := acts["msg_old/category"]; a.Outcome != "skipped" || a.Detail != detailArrival {
		t.Errorf("category entry: %+v", a)
	}
	if a := acts["msg_old/archive"]; a.Outcome != "done" || !a.Undoable || a.Trigger != "periodic" {
		t.Errorf("archive entry: %+v", a)
	}
	var cur mailapi.Rule
	var list struct{ Rules []mailapi.Rule }
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	for _, x := range list.Rules {
		if x.ID == r.ID {
			cur = x
		}
	}
	if cur.LastRunAt == "" || cur.MatchCount != 1 {
		t.Errorf("after the run: %+v", cur)
	}
	if ch := h.env.LastChange(t, user1, "rule", r.ID); ch == nil || !strings.Contains(string(ch.Data), "lastRunAt") {
		t.Errorf("change: %+v", ch)
	}
	// Not due again before its interval; when due, the same message is not
	// handled twice.
	if ruleDue(&cur, t0.Add(10*time.Minute)) || !ruleDue(&cur, t0.Add(30*time.Minute)) {
		t.Error("due")
	}
	calls := len(h.core.ExecCalls)
	h.svc.now = func() time.Time { return t0.Add(31 * time.Minute) }
	h.svc.runDueRules(ctx)
	for _, c := range h.core.ExecCalls[calls:] {
		if len(c.Commands) > 0 {
			t.Errorf("second run acted again: %+v", c.Commands)
		}
	}
	_ = old
	// Editing the rule lets it look at everything again.
	var upd mailapi.Rule
	h.svc.now = func() time.Time { return t0.Add(40 * time.Minute) }
	h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"name": "Archive old deals!"}, &upd)
	if versionTag(&upd) == versionTag(&r) {
		t.Fatal("tag did not change")
	}
	h.svc.now = func() time.Time { return t0.Add(80 * time.Minute) }
	h.svc.runDueRules(ctx)
	if got := h.commandTypes(); got["rules:p"+versionTag(&upd)+":msg_old:archive"].Type != "thread.archive" {
		t.Errorf("after edit: %+v", got)
	}
}

func TestPeriodicRuleFolders(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	h.msgIn("msg_a", "mbx_work", "2026-11-01T08:00:00.000Z", mailapi.Address{Email: "a@x.test"}, "A", "fld_inbox")
	h.msgIn("msg_b", "mbx_work", "2026-11-01T08:00:00.000Z", mailapi.Address{Email: "b@x.test"}, "B", "fld_clients")
	r := h.createRule(map[string]any{"name": "Flag client mail", "trigger": "periodic", "folderIds": []string{"fld_clients"},
		"conditions": []any{map[string]any{"kind": "date_range", "from": "2026-10-01"}}, "actions": map[string]any{"flag": true}, "mode": "test"})
	h.svc.runDueRules(context.Background())
	if len(h.core.Commands()) != 0 {
		t.Errorf("test mode acted: %+v", h.core.Commands())
	}
	acts := byAction(h.activity("").Items)
	if a := acts["msg_b/flag"]; a.Outcome != "simulated" || a.RuleID != r.ID {
		t.Errorf("flag: %+v", acts)
	}
	if _, ok := acts["msg_a/flag"]; ok {
		t.Error("ran outside its folders")
	}
}

func TestQuickStepOnSelection(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	fwd := h.fakeStep(mailapi.StepForward)
	// A conversation: their mail, my reply, their answer (newest not from me).
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "m1", ThreadID: "thr_x", MailboxID: "mbx_work", From: mailapi.Address{Email: "bob@x.test"},
		Subject: "Plan", Date: "2026-11-01T08:00:00.000Z"}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "m2", ThreadID: "thr_x", MailboxID: "mbx_work", From: mailapi.Address{Email: "bob@x.test"},
		Subject: "Re: Plan", Date: "2026-11-02T08:00:00.000Z", Seen: true}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "m3", ThreadID: "thr_x", MailboxID: "mbx_work", From: mailapi.Address{Email: "alice@acme.test"},
		Subject: "Re: Plan", Date: "2026-11-03T08:00:00.000Z", Seen: true}})
	h.core.RuleMessageFunc = func(rm *mailapi.RuleMessage) { rm.Outgoing = rm.Message.From.Email == "alice@acme.test" }
	h.msg("solo", "mbx_work", mailapi.Address{Email: "carol@x.test"}, "Solo")
	q := h.createRule(map[string]any{"name": "Hand over", "trigger": "manual", "quickStep": map[string]any{"toolbar": true},
		"actions": map[string]any{"addTagIds": []string{"tag_todo"}, "archive": true},
		"steps":   []any{map[string]any{"type": "forward", "to": []string{"boss@example.org"}}, map[string]any{"type": "markUnread"}}})
	var res RuleRunResult
	if c := h.do(user1, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{"threadIds": []string{"thr_x", "thr_solo", "thr_gone"}}, &res); c != 200 {
		t.Fatalf("run: %d", c)
	}
	if res.Matched != 2 || res.Simulated || len(res.NotRun) != 0 {
		t.Errorf("result: %+v", res)
	}
	// forward once per conversation, on its newest message not from me.
	if strings.Join(*fwd, ",") != "m2 manual,solo manual" {
		t.Errorf("forward: %v", *fwd)
	}
	var tags, archives, unread int
	var lastType string
	for _, c := range h.core.Commands() {
		switch c.Type {
		case "thread.tag":
			tags++
		case "thread.archive":
			archives++
		case "message.markRead":
			unread++
		}
		lastType = c.Type
	}
	if tags != 2 || archives != 2 || unread != 4 || lastType != "thread.archive" {
		t.Errorf("commands: %+v", h.core.Commands())
	}
	items := h.activity("").Items
	for _, a := range items {
		if a.Trigger != "manual" {
			t.Errorf("trigger: %+v", a)
		}
	}
	acts := byAction(items)
	if a := acts["m2/archive"]; a.Outcome != "done" || !a.Undoable {
		t.Errorf("archive on the anchor: %+v", acts)
	}
	// Running it again acts again (fresh keys).
	before := len(h.core.Commands())
	h.do(user1, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{"messageIds": []string{"solo"}}, &res)
	if res.Matched != 1 || len(h.core.Commands()) == before {
		t.Errorf("second run: %+v", res)
	}
	// Exactly one of the selections.
	if c := h.do(user1, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{"threadIds": []string{"thr_x"}, "folderId": "fld_inbox"}, nil); c != 400 {
		t.Errorf("two modes: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{}, nil); c != 400 {
		t.Errorf("no mode: %d", c)
	}
	if c := h.do(user2, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{"threadIds": []string{"thr_x"}}, nil); c != 404 {
		t.Errorf("other user: %d", c)
	}
}

func TestQuickStepInTestModeSimulates(t *testing.T) {
	h := newHarness(t, false)
	h.msg("m1", "mbx_work", mailapi.Address{Email: "bob@x.test"}, "Hi")
	q := h.createRule(map[string]any{"name": "Q", "trigger": "manual", "mode": "test", "actions": map[string]any{"flag": true},
		"steps": []any{map[string]any{"type": "markUnread"}}})
	var res RuleRunResult
	if c := h.do(user1, "POST", "/api/v1/rules/"+q.ID+"/run", map[string]any{"messageIds": []string{"m1"}}, &res); c != 200 || !res.Simulated || res.Matched != 1 {
		t.Fatalf("run: %d %+v", c, res)
	}
	if len(h.core.Commands()) != 0 {
		t.Errorf("acted: %+v", h.core.Commands())
	}
	acts := byAction(h.activity("").Items)
	if acts["m1/flag"].Outcome != "simulated" || acts["m1/markUnread"].Outcome != "simulated" {
		t.Errorf("activity: %+v", acts)
	}
}

func TestRunOnFolder(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	fwd := h.fakeStep(mailapi.StepForward)
	h.msgIn("a1", "mbx_work", "2026-11-01T08:00:00.000Z", mailapi.Address{Email: "news@acme.test"}, "A", "fld_clients")
	h.msgIn("a2", "mbx_work", "2026-11-02T08:00:00.000Z", mailapi.Address{Email: "news@acme.test"}, "B", "fld_acme")
	h.msgIn("a3", "mbx_work", "2026-11-02T08:00:00.000Z", mailapi.Address{Email: "other@x.test"}, "C", "fld_acme")
	h.msgIn("a4", "mbx_work", "2026-11-02T08:00:00.000Z", mailapi.Address{Email: "news@acme.test"}, "D", "fld_inbox")
	r := h.createRule(map[string]any{"name": "Acme", "query": "from:acme", "mode": "live", "actions": map[string]any{"markRead": true, "notify": "never"},
		"steps": []any{map[string]any{"type": "forward", "to": []string{"x@example.org"}}, map[string]any{"type": "delete", "permanent": true}}})
	var res RuleRunResult
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/run", map[string]any{"folderId": "fld_clients"}, &res); c != 200 {
		t.Fatalf("run: %d", c)
	}
	if res.Matched != 1 || strings.Join(res.NotRun, ",") != "notify,forward,delete.permanent" {
		t.Errorf("result: %+v", res)
	}
	if len(*fwd) != 0 {
		t.Errorf("forward ran: %v", *fwd)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/run", map[string]any{"folderId": "fld_clients", "includeSubfolders": true}, &res); c != 200 || res.Matched != 2 {
		t.Errorf("with subfolders: %d %+v", c, res)
	}
	read := map[string]bool{}
	for _, c := range h.core.Commands() {
		if c.Type == "message.markRead" && c.Read != nil && *c.Read {
			read[c.MessageIDs[0]] = true
		}
	}
	if !read["a1"] || !read["a2"] || read["a3"] || read["a4"] {
		t.Errorf("read: %v", read)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/run", map[string]any{"folderId": "fld_nope"}, nil); c != 404 {
		t.Errorf("unknown folder: %d", c)
	}
	scoped := h.createRule(map[string]any{"name": "Home only", "query": "from:acme", "mailboxIds": []string{"mbx_home"}, "actions": map[string]any{"flag": true}})
	if c := h.do(user1, "POST", "/api/v1/rules/"+scoped.ID+"/run", map[string]any{"folderId": "fld_clients"}, nil); c != 400 {
		t.Errorf("out of scope: %d", c)
	}
}

func TestSendRules(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	fwd := h.fakeStep(mailapi.StepForward)
	reply := h.fakeStep(mailapi.StepReply)
	r := h.createRule(map[string]any{"name": "Cc the boss on offers", "trigger": "send", "mode": "live",
		"conditions": []any{map[string]any{"kind": "text", "part": "subject", "op": "contains", "value": "offer"}},
		"actions":    map[string]any{"flag": true},
		"steps":      []any{map[string]any{"type": "forward", "to": []string{"boss@example.org"}}, map[string]any{"type": "reply", "text": "Thanks"}}})
	h.msg("before", "mbx_work", mailapi.Address{Email: "alice@acme.test"}, "Old offer")
	h.core.AddSent(user1, "before")
	h.svc.runSendRules(ctx) // first look: starts from now
	if len(h.core.Commands()) != 0 || len(*fwd) != 0 {
		t.Fatalf("history was handled: %+v", h.core.Commands())
	}
	h.msg("s1", "mbx_work", mailapi.Address{Email: "alice@acme.test"}, "Your offer")
	h.msg("s2", "mbx_work", mailapi.Address{Email: "alice@acme.test"}, "Lunch?")
	h.core.AddSent(user1, "s1")
	h.core.AddSent(user1, "s2")
	h.svc.runSendRules(ctx)
	if got := h.commandTypes(); got["rules:s:s1:flag"].Type != "message.flag" || len(got) != 1 {
		t.Errorf("commands: %+v", got)
	}
	if strings.Join(*fwd, ",") != "s1 send" || len(*reply) != 0 {
		t.Errorf("forward %v reply %v", *fwd, *reply)
	}
	acts := byAction(h.activity("").Items)
	if a := acts["s1/reply"]; a.Outcome != "skipped" || a.Detail != detailOwnMail || a.Trigger != "send" || a.RuleID != r.ID {
		t.Errorf("reply: %+v", a)
	}
	// Nothing new: nothing runs again.
	n := len(*fwd)
	h.svc.runSendRules(ctx)
	if len(*fwd) != n {
		t.Error("ran twice")
	}
}

func TestArrivalRulesListFilter(t *testing.T) {
	in := []mailapi.Rule{{ID: "a"}, {ID: "b", Trigger: "periodic"}, {ID: "c", Trigger: "newMail"}, {ID: "d", Trigger: "manual"}}
	var ids []string
	for _, r := range arrivalRules(in) {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "a,c" {
		t.Errorf("%v", ids)
	}
}

func TestDeviceRunsQuickStepsLocally(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	ctl := &fakeControl{rules: []mailapi.Rule{
		{ID: "rul_q", Name: "Hand over", Enabled: true, Mode: "live", Trigger: "manual", Actions: mailapi.RuleActions{Flag: true},
			Steps: []mailapi.RuleStep{{Type: mailapi.StepForward, To: []string{"boss@example.org"}}, {Type: mailapi.StepMarkUnread}}},
		{ID: "rul_p", Name: "Periodic", Enabled: true, Mode: "live", Trigger: "periodic", Query: "from:bob", Actions: mailapi.RuleActions{Archive: true}},
	}}
	h.svc.SetClientMode(ctl)
	h.msg("m1", "mbx_work", mailapi.Address{Email: "bob@x.test"}, "Hi")
	// Mirrored periodic rules don't run on new mail on a device either.
	if out, _ := h.svc.OnNewMessages(ctx, user1, []string{"m1"}); len(out) != 0 || len(h.core.Commands()) != 0 {
		t.Fatalf("periodic rule ran on arrival: %+v %+v", out, h.core.Commands())
	}
	rule, err := h.svc.hubRule(ctx, "rul_q")
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.svc.runOnSelection(ctx, user1, rule, []string{"thr_m1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 1 || strings.Join(res.NotRun, ",") != "forward" {
		t.Errorf("result: %+v", res)
	}
	types := map[string]bool{}
	for _, c := range h.core.Commands() {
		types[c.Type] = true
	}
	if !types["thread.flag"] || !types["message.markRead"] || len(types) != 2 {
		t.Errorf("commands: %+v", h.core.Commands())
	}
}
