package compose

import (
	"testing"

	"postern/hub/internal/mail/mailapi"
)

type outboxAnswer struct {
	Error struct {
		Code    string `json:"code"`
		Details struct {
			Item mailapi.OutboxItem `json:"item"`
		} `json:"details"`
	} `json:"error"`
}

// A composer that never heard the answer to its send saves again: it must be
// told the message is in the outbox, not that the draft is gone.
func TestSaveOfQueuedAndSentDraftSaysAlreadySending(t *testing.T) {
	h := newHarness(t)
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "a@b.test"}}, Subject: "once", HTML: "<p>x</p>"}
	in.ID = "drf_01jalreadysending000000000"
	d := h.createDraft(user1, in)
	var item mailapi.OutboxItem
	if code := h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"undoSeconds": 60}, &item); code != 200 {
		t.Fatal(code)
	}
	check := func(when, method, path string, body any, status string) {
		t.Helper()
		var res outboxAnswer
		if code := h.do(user1, method, path, body, &res); code != 409 || res.Error.Code != "already_sending" ||
			res.Error.Details.Item.ID != item.ID || string(res.Error.Details.Item.Status) != status {
			t.Fatalf("%s: %d %+v", when, code, res.Error)
		}
	}
	check("queued", "PUT", "/api/v1/drafts/"+d.ID, in, "scheduled")
	check("queued, save and send", "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"draft": in}, "scheduled")

	stop := h.runScheduler()
	defer stop()
	h.settle()
	h.clock.Advance(61_000_000_000)
	waitFor(t, "sent", func() bool {
		var list struct{ Items []mailapi.OutboxItem }
		h.do(user1, "GET", "/api/v1/outbox", nil, &list)
		return len(list.Items) == 1 && list.Items[0].Status == "sent"
	})
	check("sent", "PUT", "/api/v1/drafts/"+d.ID, in, "sent")
	check("sent, create again", "POST", "/api/v1/drafts", in, "sent")

	// Somebody else's outbox says nothing, and an unknown draft stays 404.
	if code := h.do(user2, "PUT", "/api/v1/drafts/"+d.ID, mailapi.DraftInput{}, nil); code != 404 {
		t.Fatalf("other user: %d", code)
	}
	if code := h.do(user1, "PUT", "/api/v1/drafts/drf_missing", in, nil); code != 404 {
		t.Fatalf("unknown draft: %d", code)
	}
}

// Canceling brings the draft back: it saves as before.
func TestSaveAfterCancel(t *testing.T) {
	h := newHarness(t)
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "a@b.test"}}, HTML: "<p>x</p>"}
	d := h.createDraft(user1, in)
	var item mailapi.OutboxItem
	h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"undoSeconds": 60}, &item)
	h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/cancel", nil, nil)
	in.HTML = "<p>changed</p>"
	if code := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, nil); code != 200 {
		t.Fatalf("save after cancel: %d", code)
	}
}
