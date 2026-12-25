package automation

import (
	"context"
	"testing"

	"postern/hub/internal/mail/mailapi"
)

func TestColorAction(t *testing.T) {
	h := newHarness(t, false)
	h.createRule(map[string]any{"name": "Red", "query": "from:news", "actions": map[string]any{"color": 0}})
	h.createRule(map[string]any{"name": "Blue", "query": "subject:deals", "actions": map[string]any{"color": 4}})
	if c := h.do(user1, "POST", "/api/v1/rules", map[string]any{"name": "Bad", "query": "from:x", "enabled": true,
		"actions": map[string]any{"color": 7}}, nil); c != 400 {
		t.Errorf("color 7: %d", c)
	}
	h.msg("msg_n", "mbx_work", mailapi.Address{Email: "news@shop.test"}, "Deals")
	if _, err := h.svc.OnNewMessages(context.Background(), user1, []string{"msg_n"}); err != nil {
		t.Fatal(err)
	}
	var colors []mailapi.Command
	for _, c := range h.core.Commands() {
		if c.Type == "thread.color" {
			colors = append(colors, c)
		}
	}
	if len(colors) != 1 || colors[0].Color.V == nil || *colors[0].Color.V != 0 || colors[0].ThreadIDs[0] != "thr_msg_n" {
		t.Fatalf("the first rule's color should win: %+v", colors)
	}
	items := h.activity("").Items
	if len(items) != 2 {
		t.Fatalf("activity %+v", items)
	}
	for _, a := range items {
		if a.Action != "color" || (a.RuleName == "Red") != a.Undoable || (a.RuleName == "Blue") != (a.Outcome == "skipped") {
			t.Errorf("%+v", a)
		}
	}
}

func TestColorOnExistingMail(t *testing.T) {
	h := newHarness(t, false)
	h.msg("msg_1", "mbx_work", mailapi.Address{Email: "max@firma.de"}, "A")
	r := h.createRule(map[string]any{"name": "Green", "query": "from:firma", "actions": map[string]any{"color": 3}})
	var applied struct{ Matched int }
	if c := h.do(user1, "POST", "/api/v1/rules/"+r.ID+"/apply", nil, &applied); c != 200 || applied.Matched != 1 {
		t.Fatalf("apply: %d %+v", c, applied)
	}
	if cmds := h.core.Commands(); len(cmds) != 1 || cmds[0].Type != "thread.color" || *cmds[0].Color.V != 3 {
		t.Errorf("commands: %+v", cmds)
	}
}
