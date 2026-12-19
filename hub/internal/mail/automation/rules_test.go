package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/api"
	hubcore "postern/hub/internal/core"
	"postern/hub/internal/mail/compose/composetest"
	"postern/hub/internal/mail/mailapi"
)

const (
	user1 = "usr_alice"
	user2 = "usr_bob"
)

var t0 = time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)

type harness struct {
	t    testing.TB
	env  *composetest.Env
	core *composetest.Core
	svc  *Service
	api  *api.Server
	srv  *httptest.Server
}

func newHarness(t testing.TB, dev bool) *harness {
	t.Helper()
	env := composetest.NewEnv(t, user1, user2)
	env.Deps.Config.Dev = dev
	fc := composetest.NewCore()
	svc, err := New(env.Deps, fc)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return t0 }
	n := 0
	svc.newID = func(prefix string) string {
		n++
		return fmt.Sprintf("%s_test%04d", prefix, n)
	}
	svc.newMessageID = func(domain string) string { return "01jtestrsvp@" + domain }
	svc.userAgent = "Postern/test"
	srv := api.New(env.Deps.Config, env.Deps.Log, composetest.Auth{})
	svc.Routes(srv)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	fc.AddMailbox("mbx_work", "alice@acme.test")
	fc.AddMailbox("mbx_home", "alice@gmail.com")
	fc.AddIdentity(user1, mailapi.Identity{ID: "idn_work", MailboxID: "mbx_work", Email: "alice@acme.test", Name: "Alice Smith", IsDefault: true, SortOrder: 1})
	fc.AddIdentity(user1, mailapi.Identity{ID: "idn_home", MailboxID: "mbx_home", Email: "alice@gmail.com", Name: "Alice", IsDefault: true, SortOrder: 2})
	return &harness{t: t, env: env, core: fc, svc: svc, api: srv, srv: ts}
}

func (h *harness) do(user, method, path string, body any, out any) int {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("X-Test-User", user)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			h.t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return res.StatusCode
}

type apiErr struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (h *harness) msg(id, mailbox string, from mailapi.Address, subject string) mailapi.Message {
	m := mailapi.Message{ID: id, ThreadID: "thr_" + id, MailboxID: mailbox, From: from, Subject: subject,
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Date: "2026-11-08T08:00:00.000Z", MessageIDHeader: id + "@mail.test"}
	h.core.AddMessage(user1, mailapi.Content{Message: m, Text: "body of " + id})
	return m
}

func (h *harness) createRule(body map[string]any) mailapi.Rule {
	h.t.Helper()
	var r mailapi.Rule
	if c := h.do(user1, "POST", "/api/v1/rules", body, &r); c != 200 {
		h.t.Fatalf("create rule %v: %d", body, c)
	}
	return r
}

func TestRulesCRUDAndValidation(t *testing.T) {
	h := newHarness(t, false)
	var e apiErr
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Bad", "query": "from:(x", "actions": map[string]any{"archive": true}}, &e); c != 400 ||
		!strings.Contains(e.Error.Message, "unbalanced parenthesis") {
		t.Errorf("invalid query: %d %+v", c, e)
	}
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "No actions", "query": "from:x", "actions": map[string]any{}}, nil); c != 400 {
		t.Errorf("no actions: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Empty", "query": "  ", "actions": map[string]any{"flag": true}}, nil); c != 400 {
		t.Errorf("empty query: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Mbx", "query": "from:x", "mailboxIds": []string{"mbx_nope"}, "actions": map[string]any{"flag": true}}, nil); c != 400 {
		t.Errorf("unknown mailbox: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Cat", "query": "from:x", "actions": map[string]any{"category": "promo"}}, nil); c != 400 {
		t.Errorf("bad category: %d", c)
	}

	r := h.createRule(map[string]any{"name": "Newsletters", "query": "from:news", "actions": map[string]any{"archive": true, "category": "newsletters"}})
	if !r.Enabled || r.MailboxIDs == nil || r.SortOrder != 0 || r.MatchCount != 0 || r.CreatedAt == "" {
		t.Errorf("rule: %+v", r)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"mailboxIds":[]`) {
		t.Errorf("mailboxIds must encode as []: %s", b)
	}
	r2 := h.createRule(map[string]any{"name": "Boss", "query": "from:boss", "enabled": false, "actions": map[string]any{"flag": true}})
	if r2.SortOrder != 1 || r2.Enabled {
		t.Errorf("second rule: %+v", r2)
	}

	var up mailapi.Rule
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"mailboxIds": []string{"mbx_work"}, "stopProcessing": true}, &up); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	if up.Name != "Newsletters" || !up.StopProcessing || len(up.MailboxIDs) != 1 || !up.Actions.Archive {
		t.Errorf("patched: %+v", up)
	}
	if c := h.do(user1, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"query": "subject:(oops"}, nil); c != 400 {
		t.Errorf("patch invalid query: %d", c)
	}
	if c := h.do(user2, "PATCH", "/api/v1/rules/"+r.ID, map[string]any{"name": "x"}, nil); c != 404 {
		t.Errorf("foreign patch: %d", c)
	}
	var list struct{ Rules []mailapi.Rule }
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	if len(list.Rules) != 2 || list.Rules[0].ID != r.ID {
		t.Errorf("list: %+v", list)
	}
	if c := h.do(user1, "DELETE", "/api/v1/rules/"+r2.ID, nil, nil); c != 204 {
		t.Errorf("delete: %d", c)
	}
	if ch := h.env.LastChange(t, user1, "rule", r2.ID); ch == nil || ch.Op != "delete" {
		t.Errorf("delete change: %+v", ch)
	}
	if ch := h.env.LastChange(t, user1, "rule", r.ID); ch == nil || ch.Op != "upsert" {
		t.Errorf("upsert change: %+v", ch)
	}

	boot, err := h.api.Bootstrap(context.Background(), &hubcore.Principal{UserID: user2})
	if err != nil {
		t.Fatal(err)
	}
	if bb, _ := json.Marshal(boot["rules"]); string(bb) != "[]" {
		t.Errorf("bootstrap rules: %s", bb)
	}
}

func TestRulesTestAndApply(t *testing.T) {
	h := newHarness(t, false)
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	h.msg("msg_2", "mbx_home", mailapi.Address{Email: "news@shop.test"}, "More deals")
	h.msg("msg_3", "mbx_work", mailapi.Address{Email: "boss@acme.test"}, "Status")

	var res struct {
		Count  int                     `json:"count"`
		Sample []mailapi.ThreadSummary `json:"sample"`
	}
	if c := h.do(user1, "POST", "/api/v1/rules/test", map[string]any{"query": "from:news", "mailboxIds": []string{}}, &res); c != 200 || res.Count != 2 || len(res.Sample) != 2 {
		t.Errorf("test: %d %+v", c, res)
	}
	h.do(user1, "POST", "/api/v1/rules/test", map[string]any{"query": "from:news", "mailboxIds": []string{"mbx_home"}}, &res)
	if res.Count != 1 || res.Sample[0].ID != "thr_msg_2" {
		t.Errorf("scoped test: %+v", res)
	}
	var none struct {
		Sample json.RawMessage `json:"sample"`
	}
	h.do(user1, "POST", "/api/v1/rules/test", map[string]any{"query": "from:nobody"}, &none)
	if string(none.Sample) != "[]" {
		t.Errorf("empty sample: %s", none.Sample)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/test", map[string]any{"query": "from:(x"}, nil); c != 400 {
		t.Errorf("bad test query: %d", c)
	}

	r := h.createRule(map[string]any{"name": "News", "query": "from:news", "actions": map[string]any{"markRead": true, "archive": true, "addTagIds": []string{"tag_promo"}}})
	var applied struct {
		Matched int `json:"matched"`
	}
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied); c != 200 || applied.Matched != 2 {
		t.Fatalf("apply: %d %+v", c, applied)
	}
	if len(h.core.ExecCalls) == 0 || h.core.ExecCalls[0].DeviceID != "rules" {
		t.Fatalf("exec calls: %+v", h.core.ExecCalls)
	}
	// The shared existing-mail path acts per message and skips what is
	// already so (msg_1 is read already), so each command names the
	// conversations it changes.
	types := map[string][]string{}
	for _, c := range h.core.Commands() {
		types[c.Type] = append(types[c.Type], c.ThreadIDs...)
	}
	for _, typ := range []string{"thread.tag", "thread.archive"} {
		if !strings.Contains(strings.Join(types[typ], ","), "thr_msg_2") {
			t.Errorf("%s: %v", typ, types[typ])
		}
	}
	var rr mailapi.Rule
	h.do(user1, "GET", "/api/v1/rules", nil, &struct{ Rules *[]mailapi.Rule }{})
	list, _ := h.svc.listRules(context.Background(), user1)
	rr = list[0]
	if rr.MatchCount != 2 || rr.LastMatchedAt == "" {
		t.Errorf("match count: %+v", rr)
	}
	if c := h.do(user2, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, nil); c != 404 {
		t.Errorf("foreign apply: %d", c)
	}
}

func TestOnNewMessages(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()
	news := h.createRule(map[string]any{"name": "News", "query": "from:news", "actions": map[string]any{"archive": true, "markRead": true, "category": "newsletters"}})
	invoice := h.createRule(map[string]any{"name": "Invoices", "query": "subject:invoice", "stopProcessing": true,
		"actions": map[string]any{"addTagIds": []string{"tag_fin"}, "notify": "always"}})
	boss := h.createRule(map[string]any{"name": "Boss", "query": "from:boss", "actions": map[string]any{"flag": true}})
	homeOnly := h.createRule(map[string]any{"name": "Home spam", "query": "from:news", "mailboxIds": []string{"mbx_home"}, "actions": map[string]any{"trash": true}})
	h.createRule(map[string]any{"name": "Disabled", "query": "from:boss", "enabled": false, "actions": map[string]any{"spam": true}})

	h.msg("msg_news", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Weekly deals")
	h.msg("msg_inv", "mbx_work", mailapi.Address{Email: "boss@acme.test"}, "Invoice 42")
	h.msg("msg_boss", "mbx_work", mailapi.Address{Email: "boss@acme.test"}, "Status")
	h.msg("msg_homenews", "mbx_home", mailapi.Address{Email: "news@shop.test"}, "Deals")
	h.msg("msg_plain", "mbx_work", mailapi.Address{Email: "friend@x.test"}, "Lunch?")

	out, err := h.svc.OnNewMessages(ctx, user1, []string{"msg_news", "msg_inv", "msg_boss", "msg_homenews", "msg_plain", "msg_missing"})
	if err != nil {
		t.Fatal(err)
	}
	if oc := out["msg_news"]; oc.Category != "newsletters" || oc.Notify != "never" || strings.Join(oc.Matched, ",") != news.ID {
		t.Errorf("news outcome: %+v", oc)
	}
	if oc := out["msg_inv"]; oc.Notify != "always" || strings.Join(oc.Matched, ",") != invoice.ID {
		t.Errorf("invoice outcome (stopProcessing): %+v", oc)
	}
	if oc := out["msg_boss"]; oc.Notify != "" || strings.Join(oc.Matched, ",") != boss.ID {
		t.Errorf("boss outcome: %+v", oc)
	}
	if oc := out["msg_homenews"]; strings.Join(oc.Matched, ",") != news.ID+","+homeOnly.ID {
		t.Errorf("home news outcome: %+v", oc)
	}
	if _, ok := out["msg_plain"]; ok {
		t.Error("unmatched message has an outcome")
	}

	if len(h.core.ExecCalls) != 1 || h.core.ExecCalls[0].DeviceID != "rules" {
		t.Fatalf("exec: %+v", h.core.ExecCalls)
	}
	got := map[string]mailapi.Command{}
	for _, c := range h.core.Commands() {
		got[c.ID] = c
	}
	want := map[string]string{
		"rules:msg_news:read":       "message.markRead",
		"rules:msg_news:archive":    "thread.archive",
		"rules:msg_inv:tag:tag_fin": "thread.tag",
		"rules:msg_boss:flag":       "message.flag",
		"rules:msg_homenews:read":   "message.markRead",
		"rules:msg_homenews:trash":  "message.trash", // trash wins over archive
	}
	for id, typ := range want {
		if got[id].Type != typ {
			t.Errorf("command %s: got %+v want type %s", id, got[id], typ)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected commands: %+v", got)
	}
	if c := got["rules:msg_news:read"]; len(c.MessageIDs) != 1 || c.Read == nil || !*c.Read {
		t.Errorf("markRead command: %+v", c)
	}
	if c := got["rules:msg_inv:tag:tag_fin"]; c.TagID != "tag_fin" || c.Add == nil || !*c.Add || c.ThreadIDs[0] != "thr_msg_inv" {
		t.Errorf("tag command: %+v", c)
	}

	counts := map[string]int{}
	rules, _ := h.svc.listRules(ctx, user1)
	for _, r := range rules {
		counts[r.Name] = r.MatchCount
	}
	if counts["News"] != 2 || counts["Invoices"] != 1 || counts["Boss"] != 1 || counts["Home spam"] != 1 || counts["Disabled"] != 0 {
		t.Errorf("match counts: %v", counts)
	}

	// No rules for this user: empty map, no Exec.
	out, err = h.svc.OnNewMessages(ctx, user2, []string{"msg_x"})
	if err != nil || len(out) != 0 {
		t.Errorf("user2: %v %v", out, err)
	}
}
