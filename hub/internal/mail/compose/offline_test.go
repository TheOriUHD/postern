package compose

import (
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// Offline-first devices (DIRECT-MODE.md §11) on the Hub side.

const clientDraftID = "drf_01jclientdraft00000000000a"

func adoptBody(subject string) map[string]any {
	return map[string]any{
		"draft": map[string]any{"id": clientDraftID, "identityId": "idn_work", "to": []any{map[string]any{"email": "zoe@client.test"}},
			"cc": []any{}, "bcc": []any{}, "subject": subject, "html": "<p>later</p>", "attachmentIds": []any{}},
		"messageIdHeader": "<fixed-on-device@acme.test>",
		"sendAt":          t0.Add(time.Hour).Format(time.RFC3339),
	}
}

func TestAdoptScheduledSend(t *testing.T) {
	h := newHarness(t)
	// The device created the draft before (replayed with its client id).
	d := h.createDraft(user1, mailapi.DraftInput{ID: clientDraftID, IdentityID: strp("idn_work"), Subject: "Old", HTML: "<p>x</p>",
		To: []mailapi.Address{{Email: "zoe@client.test"}}, AttachmentIDs: []string{}})
	again := h.createDraft(user1, mailapi.DraftInput{ID: clientDraftID, Subject: "Ignored", AttachmentIDs: []string{}})
	if d.ID != clientDraftID || again.Subject != "Old" || again.CreatedAt != d.CreatedAt {
		t.Fatalf("idempotent create: %+v / %+v", d, again)
	}
	var item mailapi.OutboxItem
	if code := h.do(user1, "POST", "/api/v1/outbox/adopt", adoptBody("Later"), &item); code != 200 {
		t.Fatalf("adopt: %d", code)
	}
	if item.Owner != "hub" || item.Status != "scheduled" || item.IsUndoWindow || item.DraftID != clientDraftID || item.Subject != "Later" {
		t.Fatalf("adopted %+v", item)
	}
	// Idempotent on the Message-ID.
	var again2 mailapi.OutboxItem
	if code := h.do(user1, "POST", "/api/v1/outbox/adopt", adoptBody("Later"), &again2); code != 200 || again2.ID != item.ID {
		t.Fatalf("repeated adopt: %d %+v", code, again2)
	}
	var drafts struct {
		Drafts []mailapi.Draft `json:"drafts"`
	}
	h.do(user1, "GET", "/api/v1/drafts", nil, &drafts)
	if len(drafts.Drafts) != 0 {
		t.Fatalf("adopted draft still listed: %+v", drafts)
	}
	var list struct {
		Items []mailapi.OutboxItem `json:"items"`
	}
	h.do(user1, "GET", "/api/v1/outbox", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Owner != "hub" {
		t.Fatalf("outbox %+v", list)
	}
	// Another user can't take it over.
	if code := h.do(user2, "POST", "/api/v1/outbox/adopt", adoptBody("Mine"), nil); code == 200 {
		t.Fatalf("other user adopted a foreign draft id: %d", code)
	}
	stop := h.runScheduler()
	defer stop()
	h.clock.Advance(time.Hour)
	waitFor(t, "adopted send", func() bool { return len(h.core.Adapter.Messages()) == 1 })
	if raw := string(h.core.Adapter.Messages()[0].Raw); !strings.Contains(strings.ToLower(raw), "message-id: <fixed-on-device@acme.test>") {
		t.Fatalf("Message-ID not kept:\n%s", raw)
	}
}

func TestExecutorSkipsAlreadySent(t *testing.T) {
	h := newHarness(t)
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), Subject: "Once", HTML: "<p>x</p>",
		To: []mailapi.Address{{Email: "zoe@client.test"}}, AttachmentIDs: []string{}})
	h.core.MarkSent("01jtestmsgid0001@acme.test") // e.g. a device sent it during a handoff
	stop := h.runScheduler()
	defer stop()
	var item mailapi.OutboxItem
	if code := h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"undoSeconds": 0}, &item); code != 200 {
		t.Fatalf("send: %d", code)
	}
	waitFor(t, "marked sent", func() bool {
		var list struct {
			Items []mailapi.OutboxItem `json:"items"`
		}
		h.do(user1, "GET", "/api/v1/outbox", nil, &list)
		return len(list.Items) == 1 && list.Items[0].Status == "sent"
	})
	if n := len(h.core.Adapter.Messages()); n != 0 {
		t.Fatalf("sent again: %d", n)
	}
}

func TestTemplateClientIDs(t *testing.T) {
	h := newHarness(t)
	id := "tpl_01jclienttemplate000000000"
	var a, b mailapi.Template
	if code := h.do(user1, "POST", "/api/v1/templates", map[string]any{"id": id, "name": "Thanks", "html": "<p>Thanks</p>"}, &a); code != 200 || a.ID != id {
		t.Fatalf("create: %d %+v", code, a)
	}
	if code := h.do(user1, "POST", "/api/v1/templates", map[string]any{"id": id, "name": "Other"}, &b); code != 200 || b.Name != "Thanks" {
		t.Fatalf("repeated create: %d %+v", code, b)
	}
	if code := h.do(user2, "POST", "/api/v1/templates", map[string]any{"id": id, "name": "Steal"}, nil); code != 409 {
		t.Fatalf("other user's id: %d", code)
	}
	if code := h.do(user1, "POST", "/api/v1/templates", map[string]any{"id": "tpl_x", "name": "Bad"}, nil); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
	for i := 0; i < 2; i++ {
		if code := h.do(user1, "DELETE", "/api/v1/templates/"+id, nil, nil); code != 204 {
			t.Fatalf("delete #%d: %d", i, code)
		}
	}
	if code := h.do(user1, "DELETE", "/api/v1/drafts/drf_01jmissing000000000000000a", nil, nil); code != 204 {
		t.Fatalf("delete missing draft: %d", code)
	}
}
