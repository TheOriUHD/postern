package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

type activityList struct {
	Items      []mailapi.RuleActivity `json:"items"`
	NextCursor string                 `json:"nextCursor"`
}

func (h *harness) activity(query string) activityList {
	h.t.Helper()
	var out activityList
	if c := h.do(user1, "GET", "/api/v1/rules/activity"+query, nil, &out); c != 200 {
		h.t.Fatalf("activity: %d", c)
	}
	return out
}

func (h *harness) commandTypes() map[string]mailapi.Command {
	got := map[string]mailapi.Command{}
	for _, c := range h.core.Commands() {
		got[c.ID] = c
	}
	return got
}

func (h *harness) pendingRows() map[string][]string {
	h.t.Helper()
	rows, err := h.env.Deps.Store.R.Query(`SELECT message_id, rule_ids FROM rule_pending`)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var id, raw string
		_ = rows.Scan(&id, &raw)
		var ids []string
		_ = json.Unmarshal([]byte(raw), &ids)
		out[id] = ids
	}
	return out
}

func byAction(items []mailapi.RuleActivity) map[string]mailapi.RuleActivity {
	out := map[string]mailapi.RuleActivity{}
	for _, a := range items {
		out[a.MessageID+"/"+a.Action] = a
	}
	return out
}

func TestRuleConditionsCRUD(t *testing.T) {
	h := newHarness(t, false)
	var e apiErr
	// Conditions-only rule (no query).
	r := h.createRule(map[string]any{"name": "Firma", "conditions": []any{
		map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "firma.de"},
		map[string]any{"kind": "is_automated", "value": false},
	}, "exceptions": []any{map[string]any{"kind": "text", "part": "subject", "op": "contains", "value": "newsletter"}},
		"match": "any", "actions": map[string]any{"flag": true}})
	if r.Mode != "live" || r.Match != "any" || len(r.Conditions) != 2 || len(r.Exceptions) != 1 || r.Steps == nil || r.UpdatedAt == "" {
		t.Fatalf("rule: %+v", r)
	}
	b, _ := json.Marshal(r)
	for _, want := range []string{`"steps":[]`, `"mode":"live"`, `{"kind":"is_automated","value":false}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("encoding lacks %s: %s", want, b)
		}
	}
	// Neither query nor conditions.
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "x", "actions": map[string]any{"flag": true}}, &e); c != 400 ||
		!strings.Contains(e.Error.Message, "query or a condition") {
		t.Errorf("empty rule: %d %+v", c, e)
	}
	// Regex validated on save, with the field path.
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "x", "conditions": []any{
		map[string]any{"kind": "text", "part": "subject", "op": "regex", "value": "([a-z"}}, "actions": map[string]any{"flag": true}}, &e); c != 400 ||
		!strings.HasPrefix(e.Error.Message, "conditions.0.value") {
		t.Errorf("bad regex: %d %+v", c, e)
	}
	// Two terminal actions.
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "x", "query": "from:a", "actions": map[string]any{"archive": true},
		"steps": []any{map[string]any{"type": "delete"}}}, &e); c != 400 {
		t.Errorf("two terminal: %d %+v", c, e)
	}
	// Steps alone are an action. A sending step makes a new rule start in test mode.
	fw := h.createRule(map[string]any{"name": "Fwd", "query": "from:boss", "steps": []any{map[string]any{"type": "forward", "to": []string{"me@example.org"}}}})
	if fw.Mode != "test" || len(fw.Steps) != 1 || fw.Steps[0].To[0] != "me@example.org" {
		t.Errorf("forward rule: %+v", fw)
	}
	explicit := h.createRule(map[string]any{"name": "Fwd live", "query": "from:boss", "mode": "live",
		"steps": []any{map[string]any{"type": "redirect", "to": []string{"me@example.org"}}}})
	if explicit.Mode != "live" || explicit.Steps[0].SubjectPrefix == nil || *explicit.Steps[0].SubjectPrefix != "[REDIR]" {
		t.Errorf("explicit live: %+v", explicit)
	}

	// The web editor patches only the legacy fields: the new ones survive.
	var up mailapi.Rule
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"name": "Firma 2", "enabled": true, "query": "", "mailboxIds": []string{},
		"actions": map[string]any{"flag": true, "markRead": true}, "stopProcessing": false}, &up); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	if up.Name != "Firma 2" || len(up.Conditions) != 2 || len(up.Exceptions) != 1 || up.Match != "any" || !up.Actions.MarkRead {
		t.Errorf("patched: %+v", up)
	}
	// Adding a sending step to a live rule switches it to test mode.
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"steps": []any{map[string]any{"type": "reply", "text": "Thanks"}}}, &up); c != 200 || up.Mode != "test" {
		t.Errorf("patch sending: %d %+v", c, up)
	}
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"mode": "live"}, &up); c != 200 || up.Mode != "live" {
		t.Errorf("patch live: %d %+v", c, up)
	}
	if ch := h.env.LastChange(t, user1, "rule", r.ID); ch == nil || !strings.Contains(string(ch.Data), `"conditions"`) {
		t.Errorf("change feed: %+v", ch)
	}
}

// Rules stored before the migration (only the old columns) keep working.
func TestLegacyRuleRowsKeepWorking(t *testing.T) {
	h := newHarness(t, false)
	err := h.env.Deps.Store.Tx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO automation_rules(id, user_id, name, enabled, query, mailbox_ids, actions, stop_processing, sort_order,
			match_count, created_at, updated_at) VALUES ('rul_old', ?, 'Old', 1, 'from:news', '[]', '{"archive":true}', 0, 0, 0, ?, ?)`,
			user1, "2026-01-01T00:00:00.000Z", "2026-01-01T00:00:00.000Z")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := h.svc.listRules(context.Background(), user1)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if r := list[0]; r.Mode != "live" || r.Match != "all" || r.Conditions == nil || r.Steps == nil || !r.Actions.Archive {
		t.Errorf("legacy rule: %+v", r)
	}
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	out, _ := h.svc.OnNewMessages(context.Background(), user1, []string{"msg_n"})
	if oc := out["msg_n"]; oc.Notify != "never" || len(oc.Matched) != 1 {
		t.Errorf("outcome: %+v", oc)
	}
	if got := h.commandTypes(); got["rules:msg_n:archive"].Type != "thread.archive" || len(got) != 1 {
		t.Errorf("commands: %+v", got)
	}
}

func TestConditionsOnNewMail(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	firma := h.createRule(map[string]any{"name": "Firma", "conditions": []any{
		map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "firma.de"}},
		"exceptions": []any{map[string]any{"kind": "is_automated", "value": true}},
		"actions":    map[string]any{"addTagIds": []string{"tag_work"}}})
	both := h.createRule(map[string]any{"name": "Query and condition", "query": "subject:invoice", "conditions": []any{
		map[string]any{"kind": "size", "op": "gt", "kb": 10}}, "actions": map[string]any{"flag": true}})

	h.msg("msg_a", "mbx_work", mailapi.Address{Email: "max@sales.firma.de"}, "Hello")
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_list", ThreadID: "thr_list", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "news@firma.de"}, Subject: "News", Date: "2026-11-08T08:00:00.000Z"},
		Headers: textproto.MIMEHeader{"List-Id": {"<news.firma.de>"}}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_big", ThreadID: "thr_big", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "a@x.test"}, Subject: "Invoice 7", Size: 50 << 10, Date: "2026-11-08T08:00:00.000Z"}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_small", ThreadID: "thr_small", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "a@x.test"}, Subject: "Invoice 8", Size: 1 << 10, Date: "2026-11-08T08:00:00.000Z"}})

	out, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_a", "msg_list", "msg_big", "msg_small"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(out["msg_a"].Matched, ",") != firma.ID || strings.Join(out["msg_big"].Matched, ",") != both.ID {
		t.Errorf("outcomes: %+v", out)
	}
	if _, ok := out["msg_list"]; ok {
		t.Error("exception did not apply")
	}
	if _, ok := out["msg_small"]; ok {
		t.Error("size condition did not apply")
	}
	got := h.commandTypes()
	if got["rules:msg_a:tag:tag_work"].Type != "thread.tag" || got["rules:msg_big:flag"].Type != "message.flag" || len(got) != 2 {
		t.Errorf("commands: %+v", got)
	}
	if h.core.ContentCalls != 0 {
		t.Errorf("bodies loaded: %d", h.core.ContentCalls)
	}
}

func TestTestModeLeavesMailboxUntouched(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	r := h.createRule(map[string]any{"name": "Dry", "query": "from:news", "mode": "test", "stopProcessing": true,
		"actions": map[string]any{"archive": true, "markRead": true, "addTagIds": []string{"tag_x"}, "category": "newsletters", "notify": "never"},
		"steps":   []any{map[string]any{"type": "unflag"}, map[string]any{"type": "forward", "to": []string{"a@example.org"}}}})
	// A later live rule still runs: a test rule does not stop processing.
	live := h.createRule(map[string]any{"name": "Live", "query": "from:news", "actions": map[string]any{"flag": true}})
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")

	out, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_n"})
	if err != nil {
		t.Fatal(err)
	}
	if oc := out["msg_n"]; strings.Join(oc.Matched, ",") != live.ID || oc.Category != "" || oc.Notify != "" {
		t.Errorf("outcome: %+v", oc)
	}
	got := h.commandTypes()
	if len(got) != 1 || got["rules:msg_n:flag"].Type != "message.flag" {
		t.Errorf("test mode changed the mailbox: %+v", got)
	}
	acts := h.activity("?ruleId=" + r.ID).Items
	if len(acts) != 7 {
		t.Fatalf("activity: %+v", acts)
	}
	for _, a := range acts {
		if a.Outcome != "simulated" || a.Mode != "test" || a.Undoable {
			t.Errorf("entry: %+v", a)
		}
	}
	list, _ := h.svc.listRules(ctx, user1)
	if list[0].MatchCount != 1 {
		t.Errorf("match count of a test rule: %d", list[0].MatchCount)
	}
}

func TestActivityAndUndo(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	h.createRule(map[string]any{"name": "News", "query": "from:news",
		"actions": map[string]any{"archive": true, "markRead": true, "addTagIds": []string{"tag_promo"}, "category": "newsletters"}})
	h.createRule(map[string]any{"name": "Trash", "query": "subject:spammy", "actions": map[string]any{"trash": true}})
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	h.msg("msg_s", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "spammy deals")

	if _, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_n", "msg_s"}); err != nil {
		t.Fatal(err)
	}
	all := h.activity("")
	m := byAction(all.Items)
	if len(all.Items) != 9 {
		t.Fatalf("activity: %d %+v", len(all.Items), all.Items)
	}
	for _, k := range []string{"msg_n/archive", "msg_n/markRead", "msg_n/addTag", "msg_s/trash"} {
		if a := m[k]; a.Outcome != "done" || !a.Undoable || a.Mode != "live" || a.Trigger != "newMail" || a.RuleName == "" || a.Subject == "" {
			t.Errorf("%s: %+v", k, a)
		}
	}
	if a := m["msg_n/category"]; a.Outcome != "done" || a.Undoable {
		t.Errorf("category: %+v", a)
	}
	// msg_s matched both rules: trash wins, archive is recorded as skipped.
	if a := m["msg_s/archive"]; a.Outcome != "skipped" || a.Detail != detailOtherMoved {
		t.Errorf("superseded archive: %+v", a)
	}

	// Filters and paging.
	if l := h.activity("?outcome=skipped"); len(l.Items) != 1 {
		t.Errorf("outcome filter: %+v", l.Items)
	}
	if l := h.activity("?mailboxId=mbx_home"); len(l.Items) != 0 {
		t.Errorf("mailbox filter: %+v", l.Items)
	}
	p1 := h.activity("?limit=4")
	p2 := h.activity("?limit=4&cursor=" + p1.NextCursor)
	p3 := h.activity("?limit=4&cursor=" + p2.NextCursor)
	if len(p1.Items) != 4 || len(p2.Items) != 4 || len(p3.Items) != 1 || p3.NextCursor != "" || p1.Items[0].ID <= p2.Items[0].ID {
		t.Errorf("paging: %d %d %d %q", len(p1.Items), len(p2.Items), len(p3.Items), p3.NextCursor)
	}
	if c := h.do(user1, "GET", "/api/v1/rules/activity?outcome=bogus", nil, nil); c != 400 {
		t.Errorf("bad outcome: %d", c)
	}

	// Undo the archive: the thread goes back to the inbox.
	before := len(h.core.ExecCalls)
	var undone mailapi.RuleActivity
	if c := h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_n/archive"].ID+"/undo", nil, &undone); c != 200 || undone.UndoneAt == "" || undone.Undoable {
		t.Fatalf("undo: %d %+v", c, undone)
	}
	call := h.core.ExecCalls[before]
	if len(call.Commands) != 1 || call.Commands[0].Type != "thread.moveToInbox" || call.Commands[0].ThreadIDs[0] != "thr_msg_n" ||
		!strings.HasPrefix(call.Commands[0].ID, "rules-undo:") {
		t.Errorf("undo commands: %+v", call)
	}
	// Twice: no second Exec.
	if c := h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_n/archive"].ID+"/undo", nil, &undone); c != 200 || len(h.core.ExecCalls) != before+1 {
		t.Errorf("second undo: %d calls=%d", c, len(h.core.ExecCalls))
	}
	// Undo of mark read and tag.
	h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_n/markRead"].ID+"/undo", nil, nil)
	h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_n/addTag"].ID+"/undo", nil, nil)
	cmds := h.core.ExecCalls[before+1].Commands
	if cmds[0].Type != "message.markRead" || *cmds[0].Read {
		t.Errorf("undo read: %+v", cmds)
	}
	cmds = h.core.ExecCalls[before+2].Commands
	if cmds[0].Type != "thread.tag" || *cmds[0].Add || cmds[0].TagID != "tag_promo" {
		t.Errorf("undo tag: %+v", cmds)
	}
	// Not reversible / not found / foreign.
	var e apiErr
	if c := h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_n/category"].ID+"/undo", nil, &e); c != 409 {
		t.Errorf("undo category: %d", c)
	}
	if c := h.do(user2, "POST", "/api/v1/rules/activity/"+m["msg_s/trash"].ID+"/undo", nil, nil); c != 404 {
		t.Errorf("foreign undo: %d", c)
	}
	// A failing undo releases the claim.
	h.core.ExecFunc = func(cmd mailapi.Command) mailapi.CommandResult {
		return mailapi.CommandResult{ID: cmd.ID, Error: &mailapi.CommandError{Code: "provider_error", Message: "offline"}}
	}
	if c := h.do(user1, "POST", "/api/v1/rules/activity/"+m["msg_s/trash"].ID+"/undo", nil, nil); c != 502 {
		t.Errorf("failing undo: %d", c)
	}
	if a := byAction(h.activity("?outcome=done").Items)["msg_s/trash"]; !a.Undoable {
		t.Errorf("claim not released: %+v", a)
	}
}

func TestFailedActionsAreRecorded(t *testing.T) {
	h := newHarness(t, false)
	h.createRule(map[string]any{"name": "Move", "query": "from:news", "actions": map[string]any{"moveToFolderId": "fld_gone", "flag": true}})
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	h.core.ExecFunc = func(cmd mailapi.Command) mailapi.CommandResult {
		if strings.HasSuffix(cmd.ID, ":move") {
			return mailapi.CommandResult{ID: cmd.ID, Error: &mailapi.CommandError{Code: "not_found", Message: "Folder not found"}}
		}
		return mailapi.CommandResult{ID: cmd.ID, OK: true}
	}
	if _, err := h.svc.OnNewMessages(context.Background(), user1, []string{"msg_n"}); err != nil {
		t.Fatal(err)
	}
	m := byAction(h.activity("").Items)
	if a := m["msg_n/move"]; a.Outcome != "failed" || a.Detail != "Folder not found" || a.Undoable {
		t.Errorf("move: %+v", a)
	}
	if a := m["msg_n/flag"]; a.Outcome != "done" {
		t.Errorf("flag: %+v", a)
	}
}

func TestStepsAndRunnerRegistry(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	// A later phase plugs a runner in like this.
	var webhookCalls []string
	h.svc.RegisterStep(mailapi.StepWebhook, StepRunnerFunc(func(_ context.Context, sc *StepContext) StepResult {
		webhookCalls = append(webhookCalls, sc.Key+" "+sc.Step.URL)
		return StepResult{Detail: "queued whk_1"}
	}))
	del := h.createRule(map[string]any{"name": "Delete", "query": "from:junk", "mode": "live", "steps": []any{
		map[string]any{"type": "delete"}, map[string]any{"type": "unflag"}, map[string]any{"type": "markUnread"},
		map[string]any{"type": "webhook", "url": "https://hooks.example.org/x"}, map[string]any{"type": "forward", "to": []string{"a@example.org"}}}})
	later := h.createRule(map[string]any{"name": "Later", "query": "from:junk", "actions": map[string]any{"flag": true}})
	h.msg("msg_j", "mbx_work", mailapi.Address{Email: "junk@x.test"}, "Junk")

	out, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_j"})
	if err != nil {
		t.Fatal(err)
	}
	// delete is terminal: the later rule does not run; the message is not notified.
	if oc := out["msg_j"]; strings.Join(oc.Matched, ",") != del.ID || oc.Notify != "never" {
		t.Errorf("outcome: %+v (later %s)", oc, later.ID)
	}
	key := "rules:msg_j:" + del.ID + ":step:"
	got := h.commandTypes()
	if got[key+"0"].Type != "message.trash" || got[key+"1"].Type != "message.flag" || *got[key+"1"].Flagged ||
		got[key+"2"].Type != "message.markRead" || *got[key+"2"].Read || len(got) != 3 {
		t.Errorf("commands: %+v", got)
	}
	// Terminal step last.
	cmds := h.core.ExecCalls[0].Commands
	if cmds[len(cmds)-1].Type != "message.trash" {
		t.Errorf("order: %+v", cmds)
	}
	if len(webhookCalls) != 1 || webhookCalls[0] != key+"3 https://hooks.example.org/x" {
		t.Errorf("webhook runner: %v", webhookCalls)
	}
	m := byAction(h.activity("").Items)
	if a := m["msg_j/forward"]; a.Outcome != "skipped" || a.Detail != detailNotAvailable {
		t.Errorf("forward: %+v", a)
	}
	if a := m["msg_j/webhook"]; a.Outcome != "done" || a.Detail != "queued whk_1" {
		t.Errorf("webhook: %+v", a)
	}
	if a := m["msg_j/delete"]; a.Outcome != "done" || !a.Undoable {
		t.Errorf("delete: %+v", a)
	}
	if a := m["msg_j/unflag"]; a.Outcome != "done" || a.Undoable { // was not flagged: nothing to undo
		t.Errorf("unflag: %+v", a)
	}
	if _, ok := m["msg_j/flag"]; ok {
		t.Error("the rule after a terminal step ran")
	}
}

func TestBodyRulesAreDeferred(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	fast := h.createRule(map[string]any{"name": "Fast", "query": "from:boss", "actions": map[string]any{"flag": true}})
	body := h.createRule(map[string]any{"name": "Body", "conditions": []any{
		map[string]any{"kind": "text", "part": "body", "op": "contains", "value": "invoice"}},
		"actions": map[string]any{"addTagIds": []string{"tag_fin"}, "category": "notifications"}})
	after := h.createRule(map[string]any{"name": "After", "query": "from:boss", "actions": map[string]any{"markRead": true}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_b", ThreadID: "thr_b", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "boss@acme.test"}, Subject: "Hi", Date: "2026-11-08T08:00:00.000Z"}, Text: "Your invoice is attached"})

	out, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_b"})
	if err != nil {
		t.Fatal(err)
	}
	// The rules that do not need the body ran at once, without loading it.
	if oc := out["msg_b"]; strings.Join(oc.Matched, ",") != fast.ID+","+after.ID {
		t.Errorf("outcome: %+v", oc)
	}
	if h.core.ContentCalls != 0 {
		t.Errorf("body loaded on the new-mail path")
	}
	if p := h.pendingRows(); strings.Join(p["msg_b"], ",") != body.ID {
		t.Fatalf("pending: %+v", p)
	}
	select {
	case <-h.svc.pendingCh:
	default:
		t.Error("pending pass not kicked")
	}

	// The deferred pass fetches the body and finishes.
	h.svc.runPending(ctx)
	if h.core.ContentCalls != 1 || len(h.pendingRows()) != 0 {
		t.Errorf("after pass: content=%d pending=%v", h.core.ContentCalls, h.pendingRows())
	}
	if got := h.commandTypes(); got["rules:msg_b:tag:tag_fin"].Type != "thread.tag" {
		t.Errorf("commands: %+v", got)
	}
	m := byAction(h.activity("?ruleId=" + body.ID).Items)
	if m["msg_b/addTag"].Outcome != "done" || m["msg_b/category"].Outcome != "skipped" || m["msg_b/category"].Detail != detailLate {
		t.Errorf("deferred activity: %+v", m)
	}
	list, _ := h.svc.listRules(ctx, user1)
	for _, r := range list {
		if r.MatchCount != 1 {
			t.Errorf("%s matched %d", r.Name, r.MatchCount)
		}
	}
	// Running the pass again does nothing.
	h.svc.runPending(ctx)
	if h.core.ContentCalls != 1 {
		t.Error("pass ran twice")
	}
}

func TestBodyRuleThatStopsProcessingDefersLaterRules(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	body := h.createRule(map[string]any{"name": "Body", "stopProcessing": true, "conditions": []any{
		map[string]any{"kind": "text", "part": "body", "op": "contains", "value": "secret"}}, "actions": map[string]any{"flag": true}})
	later := h.createRule(map[string]any{"name": "Later", "query": "from:boss", "actions": map[string]any{"markRead": true}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_b", ThreadID: "thr_b", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "boss@acme.test"}, Subject: "Hi", Date: "2026-11-08T08:00:00.000Z"}, Text: "top secret"})
	out, _ := h.svc.OnNewMessages(ctx, user1, []string{"msg_b"})
	if len(out) != 0 || len(h.core.ExecCalls) != 0 {
		t.Fatalf("ran before the stopping rule was decided: %+v", out)
	}
	if p := h.pendingRows(); strings.Join(p["msg_b"], ",") != body.ID+","+later.ID {
		t.Fatalf("pending: %+v", p)
	}
	// The body is not fetchable yet: retried with backoff, nothing lost.
	h.core.ContentErr = errors.New("provider offline")
	h.svc.runPending(ctx)
	var attempts int
	var next string
	_ = h.env.Deps.Store.R.QueryRow(`SELECT attempts, next_attempt_at FROM rule_pending WHERE message_id = 'msg_b'`).Scan(&attempts, &next)
	if attempts != 1 || next <= store.FormatTime(t0) {
		t.Errorf("retry: %d %s", attempts, next)
	}
	h.core.ContentErr = nil
	h.svc.now = func() time.Time { return t0.Add(time.Hour) }
	h.svc.runPending(ctx)
	got := h.commandTypes()
	if got["rules:msg_b:flag"].Type != "message.flag" || len(got) != 1 {
		t.Errorf("commands (stop processing honoured): %+v", got)
	}
}

func TestBodyRuleGivesUpAfterRetries(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	body := h.createRule(map[string]any{"name": "Body", "conditions": []any{
		map[string]any{"kind": "text", "part": "attachment_name", "op": "ends_with", "value": ".pdf"}}, "actions": map[string]any{"flag": true}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_b", ThreadID: "thr_b", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "a@x.test"}, Subject: "Hi", Date: "2026-11-08T08:00:00.000Z",
		Attachments: []mailapi.Attachment{{ID: "att_1", Filename: "a.pdf"}}}})
	h.svc.OnNewMessages(ctx, user1, []string{"msg_b"})
	h.core.ContentErr = errors.New("needs sign-in")
	now := t0
	for i := 0; i < pendingMaxAttempts; i++ {
		now = now.Add(24 * time.Hour)
		h.svc.now = func() time.Time { return now }
		h.svc.runPending(ctx)
	}
	if len(h.pendingRows()) != 0 {
		t.Fatal("not given up")
	}
	if a := h.activity("?ruleId=" + body.ID).Items; len(a) != 1 || a[0].Outcome != "failed" || !strings.Contains(a[0].Detail, "needs sign-in") {
		t.Errorf("failure not recorded: %+v", a)
	}
}

func TestRecoveryDoesNotDuplicateActivity(t *testing.T) {
	h := newHarness(t, false)
	h.createRule(map[string]any{"name": "News", "query": "from:news", "actions": map[string]any{"archive": true}})
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	h.svc.OnNewMessages(context.Background(), user1, []string{"msg_n"})
	h.svc.OnNewMessages(context.Background(), user1, []string{"msg_n"}) // recoverUnsettled re-runs settleNewMail
	if a := h.activity("").Items; len(a) != 1 {
		t.Errorf("activity duplicated: %+v", a)
	}
	got := h.core.Commands()
	if len(got) != 2 || got[0].ID != got[1].ID {
		t.Errorf("command ids must be stable for idempotency: %+v", got)
	}
}

func TestRuleSettingsAndTimeZone(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	var st mailapi.RuleSettings
	if c := h.do(user1, "GET", "/api/v1/rules/settings", nil, &st); c != 200 || st.Limits.PerRulePerDay != 100 || st.Limits.PerMailboxPerDay != 200 ||
		st.Limits.BreakerPerMinute != 20 || st.Limits.BreakerPauseMinutes != 15 || st.ActivityRetentionDays != 90 {
		t.Fatalf("defaults: %d %+v", c, st)
	}
	if c := h.do(user1, "PUT", "/api/v1/rules/settings", map[string]any{"timeZone": "Mars/Base"}, nil); c != 400 {
		t.Errorf("bad zone: %d", c)
	}
	if c := h.do(user1, "PUT", "/api/v1/rules/settings", map[string]any{"limits": map[string]any{"perRulePerDay": 0}}, nil); c != 400 {
		t.Errorf("bad limit: %d", c)
	}
	// 08:00 UTC on Sun 2026-11-08 is 17:00 in Tokyo.
	r := h.createRule(map[string]any{"name": "Evening", "conditions": []any{
		map[string]any{"kind": "received_time", "days": []int{0}, "from": "16:00", "to": "18:00"}}, "actions": map[string]any{"flag": true}})
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "a@x.test"}, "Hi")
	h.svc.tzCache[user1] = time.UTC // the Hub's zone in this test
	if out, _ := h.svc.OnNewMessages(ctx, user1, []string{"msg_1"}); len(out) != 0 {
		t.Errorf("matched in UTC: %+v", out)
	}
	if c := h.do(user1, "PUT", "/api/v1/rules/settings", map[string]any{"timeZone": "Asia/Tokyo", "limits": map[string]any{"perRulePerDay": 50}}, &st); c != 200 ||
		st.TimeZone != "Asia/Tokyo" || st.Limits.PerRulePerDay != 50 || st.Limits.PerMailboxPerDay != 200 {
		t.Fatalf("put: %d %+v", c, st)
	}
	if out, _ := h.svc.OnNewMessages(ctx, user1, []string{"msg_1"}); strings.Join(out["msg_1"].Matched, ",") != r.ID {
		t.Errorf("not matched in Tokyo: %+v", out)
	}
}

func TestRecentMailTest(t *testing.T) {
	h := newHarness(t, false)
	for i := 0; i < 60; i++ {
		from := "someone@x.test"
		if i%10 == 0 {
			from = "max@firma.de"
		}
		h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: fmt.Sprintf("msg_%02d", i), ThreadID: fmt.Sprintf("thr_%02d", i),
			MailboxID: "mbx_work", From: mailapi.Address{Email: from}, Subject: fmt.Sprintf("Mail %d", i),
			Date: fmt.Sprintf("2026-11-08T08:%02d:00.000Z", i)}, Text: "see the invoice"})
	}
	var res struct {
		Count    int               `json:"count"`
		Scanned  int               `json:"scanned"`
		Sample   []json.RawMessage `json:"sample"`
		Messages []RuleTestMessage `json:"messages"`
	}
	body := map[string]any{"conditions": []any{map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "firma.de"},
		map[string]any{"kind": "text", "part": "body", "op": "contains", "value": "INVOICE"}},
		"actions": map[string]any{"flag": true}, "steps": []any{map[string]any{"type": "markUnread"},
			map[string]any{"type": "redirect", "to": []string{"x@example.org"}}}}
	if c := h.do(user1, "POST", "/api/v1/rules/test", body, &res); c != 200 {
		t.Fatalf("test: %d", c)
	}
	// The newest 50 (msg_59 … msg_10): msg_50, 40, 30, 20, 10 match.
	if res.Scanned != 50 || res.Count != 5 || len(res.Messages) != 50 || res.Messages[0].MessageID != "msg_59" || res.Sample == nil {
		t.Fatalf("result: count=%d scanned=%d first=%s", res.Count, res.Scanned, res.Messages[0].MessageID)
	}
	// Bodies were loaded only for messages the address condition did not rule out.
	if h.core.ContentCalls != 5 {
		t.Errorf("bodies loaded: %d", h.core.ContentCalls)
	}
	var hit RuleTestMessage
	for _, m := range res.Messages {
		if m.MessageID == "msg_50" {
			hit = m
		}
	}
	acts := map[string]RuleTestAction{}
	for _, a := range hit.Actions {
		acts[a.Action] = a
	}
	if !hit.Matched || acts["flag"].Outcome != "simulated" || acts["markUnread"].Outcome != "simulated" ||
		acts["redirect"].Outcome != "simulated" {
		t.Errorf("matched message: %+v", hit)
	}
	if len(h.core.ExecCalls) != 0 || len(h.activity("").Items) != 0 {
		t.Error("the test changed or logged something")
	}
	var e apiErr
	if c := h.do(user1, "POST", "/api/v1/rules/test", map[string]any{"conditions": []any{
		map[string]any{"kind": "text", "part": "subject", "op": "regex", "value": "(("}}}, &e); c != 400 {
		t.Errorf("bad regex: %d", c)
	}
}

func TestApplyWithConditions(t *testing.T) {
	h := newHarness(t, false)
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "max@firma.de"}, "A")
	h.msg("msg_2", "mbx_work", mailapi.Address{Email: "eve@other.de"}, "B")
	r := h.createRule(map[string]any{"name": "Firma", "conditions": []any{
		map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "firma.de"}}, "actions": map[string]any{"archive": true}})
	var applied struct {
		Matched   int  `json:"matched"`
		Simulated bool `json:"simulated"`
	}
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied); c != 200 || applied.Matched != 1 || applied.Simulated {
		t.Fatalf("apply: %d %+v", c, applied)
	}
	if cmds := h.core.Commands(); len(cmds) != 1 || cmds[0].Type != "thread.archive" || strings.Join(cmds[0].ThreadIDs, ",") != "thr_msg_1" {
		t.Errorf("commands: %+v", cmds)
	}
	tr := h.createRule(map[string]any{"name": "Dry", "query": "from:firma", "mode": "test", "actions": map[string]any{"archive": true}})
	if c := h.do(user1, "POST", "/api/v1/rules/"+tr.ID+"/apply", nil, &applied); c != 200 || !applied.Simulated || len(h.core.ExecCalls) != 1 {
		t.Errorf("apply test-mode rule: %d %+v", c, applied)
	}
}

// ─── device engines ───

type fakeControl struct {
	rules []mailapi.Rule
}

func (f *fakeControl) PutMarks(context.Context, []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	return nil, nil
}
func (f *fakeControl) PutSender(context.Context, mailapi.SenderUpdate) (mailapi.Sender, error) {
	return mailapi.Sender{}, nil
}
func (f *fakeControl) Upload(context.Context, string, string, io.Reader) (mailapi.Upload, error) {
	return mailapi.Upload{}, nil
}
func (f *fakeControl) HubJSON(context.Context, string, string, any, any) error {
	return errors.New("hub unreachable")
}
func (f *fakeControl) MirroredRules(context.Context) ([]mailapi.Rule, error) { return f.rules, nil }

func TestDeviceSkipsHubOnlySteps(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	steps := []mailapi.RuleStep{{Type: mailapi.StepRedirect, To: []string{"x@example.org"}}, {Type: mailapi.StepMarkUnread},
		{Type: mailapi.StepWebhook, URL: "https://h.example.org"}, {Type: mailapi.StepForward, To: []string{"y@example.org"}},
		{Type: mailapi.StepReply, Text: "hi"}, {Type: mailapi.StepNotifyMessage}, {Type: mailapi.StepUnflag}}
	ctl := &fakeControl{rules: []mailapi.Rule{
		{ID: "rul_a", Name: "Send", Enabled: true, Query: "from:boss", Mode: "live", Actions: mailapi.RuleActions{Flag: false, AddTagIDs: []string{"tag_x"}}, Steps: steps},
		{ID: "rul_b", Name: "Purge", Enabled: true, Query: "from:junk", Mode: "live", SortOrder: 1, Steps: []mailapi.RuleStep{{Type: mailapi.StepDelete, Permanent: true}}},
		{ID: "rul_c", Name: "Trash", Enabled: true, Query: "from:spam", Mode: "live", SortOrder: 2, Steps: []mailapi.RuleStep{{Type: mailapi.StepDelete}}},
		{ID: "rul_d", Name: "Body", Enabled: true, Mode: "live", SortOrder: 3, Conditions: []mailapi.RuleCondition{
			{Kind: mailapi.CondText, Part: "body", Op: "contains", Value: "invoice"}}, Actions: mailapi.RuleActions{Flag: true}},
		{ID: "rul_e", Name: "Test mode", Enabled: true, Query: "from:boss", Mode: "test", SortOrder: 4, Actions: mailapi.RuleActions{Archive: true}},
	}}
	// Hub-only runners registered on a device must still not run.
	called := false
	h.svc.RegisterStep(mailapi.StepRedirect, StepRunnerFunc(func(context.Context, *StepContext) StepResult { called = true; return StepResult{} }))
	h.svc.SetClientMode(ctl)
	var batches []*evalBatch
	h.svc.observeActivity = func(b *evalBatch) { batches = append(batches, b) }
	h.msg("msg_boss", "mbx_work", mailapi.Address{Email: "boss@acme.test"}, "Status")
	h.msg("msg_junk", "mbx_work", mailapi.Address{Email: "junk@x.test"}, "Junk")
	h.msg("msg_spam", "mbx_work", mailapi.Address{Email: "spam@x.test"}, "Spam")
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_body", ThreadID: "thr_body", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "a@x.test"}, Subject: "x", Date: "2026-11-08T08:00:00.000Z"}, Text: "the invoice"})

	if _, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_boss", "msg_junk", "msg_spam", "msg_body"}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("a Hub-only runner ran on a device")
	}
	got := h.commandTypes()
	want := map[string]string{
		"rules:msg_boss:tag:tag_x":    "thread.tag",
		"rules:msg_boss:rul_a:step:1": "message.markRead",
		"rules:msg_boss:rul_a:step:6": "message.flag",
		"rules:msg_spam:rul_c:step:0": "message.trash",
		"rules:msg_body:flag":         "message.flag", // body loaded inline on a device
	}
	for id, typ := range want {
		if got[id].Type != typ {
			t.Errorf("%s: %+v", id, got[id])
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected commands: %+v", got)
	}
	outcomes := map[string]string{}
	for _, b := range batches {
		for _, e := range b.acts {
			outcomes[e.row.MessageID+"/"+e.row.Action+"/"+e.row.Outcome] = e.row.Detail
		}
	}
	for _, k := range []string{"msg_boss/redirect/skipped", "msg_boss/webhook/skipped", "msg_boss/forward/skipped", "msg_boss/reply/skipped",
		"msg_boss/notifyMessage/skipped", "msg_junk/delete/skipped"} {
		if d, ok := outcomes[k]; !ok || d != detailHubOnly {
			t.Errorf("%s: %q (%v)", k, d, ok)
		}
	}
	if _, ok := outcomes["msg_boss/archive/simulated"]; !ok {
		t.Errorf("test-mode rule on a device: %v", outcomes)
	}
	// Devices keep no activity log or pending rows (the Hub owns them).
	if len(h.activity("").Items) != 0 || len(h.pendingRows()) != 0 {
		t.Error("device wrote Hub-owned rows")
	}
	for _, st := range steps {
		if rulematch.IsHubOnly(st) == (st.Type == mailapi.StepMarkUnread || st.Type == mailapi.StepUnflag) {
			t.Errorf("classification of %s", st.Type)
		}
	}
}

// BenchmarkOnNewMessages200Rules: the whole new-mail rule pass (rules from
// the database, compiled-matcher cache, RuleMessages, evaluation) for 200
// condition rules and one message that matches none of them.
func BenchmarkOnNewMessages200Rules(b *testing.B) {
	h := newHarness(b, false)
	for i := 0; i < 200; i++ {
		h.createRule(map[string]any{"name": fmt.Sprintf("R%d", i), "match": "any", "conditions": []any{
			map[string]any{"kind": "address", "part": "from", "op": "domain", "value": fmt.Sprintf("example%d.org", i)},
			map[string]any{"kind": "text", "part": "subject", "op": "regex", "value": fmt.Sprintf(`^(invoice|rechnung) #?%d\b`, i)},
		}, "exceptions": []any{map[string]any{"kind": "is_automated", "value": true}}, "actions": map[string]any{"flag": true}})
	}
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "a@nowhere.test"}, "Hello")
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_1"}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestApplyRunsSteps(t *testing.T) {
	h := newHarness(t, false)
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "max@firma.de"}, "A")
	h.msg("msg_2", "mbx_work", mailapi.Address{Email: "eve@other.de"}, "B")
	r := h.createRule(map[string]any{"name": "Firma", "conditions": []any{
		map[string]any{"kind": "address", "part": "from", "op": "domain", "value": "firma.de"}},
		"steps": []any{
			map[string]any{"type": "markUnread"},
			map[string]any{"type": "webhook", "url": "https://hooks.example.com/x"},
			map[string]any{"type": "delete"},
		}})
	var applied ApplyResult
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied); c != 200 || applied.Matched != 1 || applied.NothingToApply {
		t.Fatalf("apply: %d %+v", c, applied)
	}
	if strings.Join(applied.NotRun, ",") != "webhook" {
		t.Errorf("notRun: %v", applied.NotRun)
	}
	types := map[string]mailapi.Command{}
	for _, c := range h.core.Commands() {
		types[c.Type] = c
	}
	if c, ok := types["message.markRead"]; !ok || c.Read == nil || *c.Read || strings.Join(c.MessageIDs, ",") != "msg_1" {
		t.Errorf("mark unread not run: %+v", h.core.Commands())
	}
	if c, ok := types["message.trash"]; !ok || strings.Join(c.MessageIDs, ",") != "msg_1" {
		t.Errorf("delete not run: %+v", h.core.Commands())
	}
	acts := byAction(h.activity("").Items)
	if a := acts["msg_1/markUnread"]; a.Outcome != mailapi.OutcomeDone || a.Trigger != triggerExistingMail || a.MessageID != "msg_1" {
		t.Errorf("activity: %+v", h.activity("").Items)
	}
	if a, ok := acts["msg_1/webhook"]; ok && a.Outcome == mailapi.OutcomeDone {
		t.Error("the webhook ran on existing mail")
	}
	// Applying again runs the local steps again (new run keys).
	before := len(h.core.Commands())
	h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied)
	if len(h.core.Commands()) <= before {
		t.Error("a second apply didn't run the steps again")
	}
}

func TestApplyNothingToApply(t *testing.T) {
	h := newHarness(t, false)
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "max@firma.de"}, "A")
	r := h.createRule(map[string]any{"name": "Hook", "query": "from:firma",
		"actions": map[string]any{"notify": "always"},
		"steps":   []any{map[string]any{"type": "webhook", "url": "https://hooks.example.com/x"}}})
	var applied ApplyResult
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied); c != 200 || !applied.NothingToApply || applied.Matched != 0 {
		t.Fatalf("apply: %d %+v", c, applied)
	}
	if strings.Join(applied.NotRun, ",") != "notify,webhook" {
		t.Errorf("notRun: %v", applied.NotRun)
	}
	if len(h.core.ExecCalls) != 0 || len(h.activity("").Items) != 0 {
		t.Error("nothing should run")
	}
	list, _ := h.svc.listRules(context.Background(), user1)
	if list[0].MatchCount != 0 {
		t.Errorf("match count inflated: %d", list[0].MatchCount)
	}
}

func TestBodyRuleWaitsWhileLocked(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	h.createRule(map[string]any{"name": "Body", "conditions": []any{
		map[string]any{"kind": "text", "part": "body", "op": "contains", "value": "invoice"}}, "actions": map[string]any{"flag": true}})
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_b", ThreadID: "thr_b", MailboxID: "mbx_work",
		From: mailapi.Address{Email: "a@x.test"}, Subject: "Hi", Date: "2026-11-08T08:00:00.000Z"}, Text: "Your invoice"})
	h.svc.OnNewMessages(ctx, user1, []string{"msg_b"})
	// Zero-access: the data stays locked for days; no attempt is used up.
	h.core.ContentErr = fmt.Errorf("content: %w", vault.ErrLocked)
	now := t0
	for i := 0; i < 2*pendingMaxAttempts; i++ {
		now = now.Add(24 * time.Hour)
		h.svc.now = func() time.Time { return now }
		h.svc.runPending(ctx)
	}
	var attempts int
	var next string
	if err := h.env.Deps.Store.R.QueryRow(`SELECT attempts, next_attempt_at FROM rule_pending WHERE message_id = 'msg_b'`).Scan(&attempts, &next); err != nil {
		t.Fatalf("pending row dropped: %v", err)
	}
	if attempts != 0 || next != store.FormatTime(now.Add(time.Minute)) {
		t.Errorf("locked wait: attempts=%d next=%s", attempts, next)
	}
	// Once unlocked, the rule runs.
	h.core.ContentErr = nil
	now = now.Add(time.Minute)
	h.svc.runPending(ctx)
	if got := h.commandTypes(); got["rules:msg_b:flag"].Type != "message.flag" {
		t.Errorf("commands: %+v", got)
	}
}

func TestRuleMailWaitsWhileLocked(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	var alerts []string
	h.svc.RaiseAlert = func(_ context.Context, _, kind string, _ AlertDetail) { alerts = append(alerts, kind) }
	ts := store.FormatTime(t0)
	if err := h.env.Deps.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO rule_outbound (id, user_id, run_key, kind, mailbox_id, message_id, stage, status, attempts, next_attempt_at, created_at, updated_at)
			VALUES ('rob_1', ?, 'k1', 'redirect', 'mbx_work', 'msg_1', ?, ?, ?, ?, ?, ?)`,
			user1, mailapi.StagePending, mailapi.OutboundWaiting, len(retryDelays), ts, ts, ts)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r, err := scanOB(h.env.Deps.Store.R.QueryRow(`SELECT ` + obCols + ` FROM rule_outbound WHERE id = 'rob_1'`))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.fail(ctx, r, fmt.Errorf("source: %w", vault.ErrLocked)); !errors.Is(err, errWait) {
		t.Fatalf("fail: %v", err)
	}
	var status string
	var attempts int
	var next string
	_ = h.env.Deps.Store.R.QueryRow(`SELECT status, attempts, next_attempt_at FROM rule_outbound WHERE id = 'rob_1'`).Scan(&status, &attempts, &next)
	if status != mailapi.OutboundWaiting || attempts != len(retryDelays) || next != store.FormatTime(t0.Add(time.Minute)) {
		t.Errorf("locked wait: status=%s attempts=%d next=%s", status, attempts, next)
	}
	if len(alerts) != 0 {
		t.Errorf("alerts: %v", alerts)
	}
}
