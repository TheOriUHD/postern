package automation

import (
	"context"
	"sort"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

func TestAgeSweep(t *testing.T) {
	h := newHarness(t, false)
	at := func(id string, received time.Time) {
		m := mailapi.Message{ID: id, ThreadID: "thr_" + id, MailboxID: "mbx_work", From: mailapi.Address{Email: "news@shop.test"},
			Subject: id, Date: store.FormatTime(received), MessageIDHeader: id + "@mail.test"}
		h.core.AddMessage(user1, mailapi.Content{Message: m})
	}
	at("msg_crosses_soon", t0.Add(-30*24*time.Hour+5*time.Minute))
	at("msg_already_old", t0.Add(-31*24*time.Hour))
	at("msg_crosses_later", t0.Add(-29*24*time.Hour))
	at("msg_new", t0.Add(-time.Hour))

	now := t0
	h.svc.now = func() time.Time { return now }
	// A fake index: every message older than 30 days at "now", newest first.
	h.core.MatchFunc = func(q string, m mailapi.Message) (bool, error) {
		d, _ := store.ParseTime(m.Date)
		return d.Before(now.AddDate(0, 0, -30)), nil
	}
	h.core.SearchFunc = func(userID, q string, mailboxIDs []string, limit int) (int, []mailapi.ThreadSummary, []string, error) {
		type row struct {
			id string
			at time.Time
		}
		var rows []row
		for _, id := range []string{"msg_crosses_soon", "msg_already_old", "msg_crosses_later", "msg_new"} {
			rms, _ := h.core.RuleMessages(context.Background(), userID, []string{id})
			d, _ := store.ParseTime(rms[0].ReceivedAt)
			if d.Before(now.AddDate(0, 0, -30)) {
				rows = append(rows, row{id, d})
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
		var ids []string
		for _, r := range rows {
			ids = append(ids, r.id)
		}
		return len(ids), nil, ids, nil
	}
	r := h.createRule(map[string]any{"name": "Old news", "query": "from:news older_than:30d", "actions": map[string]any{"archive": true}})

	archived := func() []string {
		var out []string
		for _, c := range h.core.Commands() {
			if c.Type == "thread.archive" {
				out = append(out, c.ThreadIDs...)
			}
		}
		sort.Strings(out)
		return out
	}

	h.svc.SweepAged(context.Background())
	if got := archived(); len(got) != 0 {
		t.Fatalf("nothing grew old yet, archived %v", got)
	}
	now = t0.Add(10 * time.Minute)
	h.svc.SweepAged(context.Background())
	if got := archived(); len(got) != 1 || got[0] != "thr_msg_crosses_soon" {
		t.Fatalf("after 10 minutes: %v", got)
	}
	acts := h.activity("").Items
	if len(acts) != 1 || acts[0].Trigger != triggerAged || acts[0].MessageID != "msg_crosses_soon" || acts[0].Outcome != mailapi.OutcomeDone {
		t.Fatalf("activity: %+v", acts)
	}
	// The same window isn't handled twice.
	h.svc.SweepAged(context.Background())
	if got := archived(); len(got) != 1 {
		t.Fatalf("second sweep: %v", got)
	}
	now = t0.Add(2 * 24 * time.Hour)
	h.svc.SweepAged(context.Background())
	if got := archived(); len(got) != 2 || got[1] != "thr_msg_crosses_soon" || got[0] != "thr_msg_crosses_later" {
		t.Fatalf("after two days: %v", got)
	}
	list, _ := h.svc.listRules(context.Background(), user1)
	if list[0].ID != r.ID || list[0].MatchCount != 2 {
		t.Errorf("match count: %+v", list[0])
	}
	// Mail that was already old when the rule was made is left alone.
	for _, id := range archived() {
		if id == "thr_msg_already_old" || id == "thr_msg_new" {
			t.Errorf("%s archived", id)
		}
	}
}
