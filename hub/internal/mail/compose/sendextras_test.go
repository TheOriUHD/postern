package compose

import (
	"context"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

// incoming adds a message from Bob to Alice's work address.
func (h *harness) incoming(id string, hdr textproto.MIMEHeader, mod ...func(*mailapi.Message)) {
	m := mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Name: "Bob", Email: "bob@partner.test"},
		To:        []mailapi.Address{{Email: "alice@acme.test"}, {Name: "Carol", Email: "carol@partner.test"}},
		Subject:   "Plan",
	}
	for _, f := range mod {
		f(&m)
	}
	h.addMsg(id, m, "<p>The plan</p>", hdr)
}

func (h *harness) archives() []string {
	var out []string
	for _, c := range h.core.Commands() {
		if c.Type == "thread.archive" {
			out = append(out, c.ThreadIDs...)
		}
	}
	return out
}

func TestSendAndArchive(t *testing.T) {
	h := newHarness(t)
	h.incoming("msg_a", nil)
	stop := h.runScheduler()
	defer stop()

	// A reply sent with archive: the conversation is archived once it went out.
	d := h.createDraft(user1, h.prefill("reply", "msg_a"))
	c, item := h.send(d.ID, map[string]any{"undoSeconds": 0, "archive": true})
	if c != 200 || !item.Archive {
		t.Fatalf("send: %d %+v", c, item)
	}
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })
	waitFor(t, "archive", func() bool { return len(h.archives()) == 1 })
	if got := h.archives(); got[0] != "thr_msg_a" {
		t.Errorf("archived %v", got)
	}

	// Canceled in the undo window: nothing is archived.
	h.incoming("msg_b", nil)
	d2 := h.createDraft(user1, h.prefill("reply", "msg_b"))
	_, item2 := h.send(d2.ID, map[string]any{"undoSeconds": 20, "archive": true})
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item2.ID+"/cancel", nil, nil); c != 200 {
		t.Fatalf("cancel: %d", c)
	}
	h.settle()
	h.clock.Advance(time.Minute)
	h.settle()
	if got := h.archives(); len(got) != 1 {
		t.Errorf("archived after cancel: %v", got)
	}

	// New mail has no conversation to archive.
	d3 := simpleDraft(h)
	if _, item3 := h.send(d3.ID, map[string]any{"archive": true}); item3.Archive {
		t.Errorf("new mail kept archive: %+v", item3)
	}

	// Send later through adopt keeps it.
	in := h.prefill("forward", "msg_b")
	in.ID = "drf_01jadoptarchive00000000000"
	in.To = []mailapi.Address{{Email: "dave@partner.test"}}
	var adopted mailapi.OutboxItem
	if c := h.do(user1, "POST", "/api/v1/outbox/adopt", map[string]any{"draft": in, "messageIdHeader": "x1@acme.test",
		"sendAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "archive": true}, &adopted); c != 200 || !adopted.Archive {
		t.Errorf("adopt: %d %+v", c, adopted)
	}
}

func TestRequestReadReceiptHeader(t *testing.T) {
	h := newHarness(t)
	stop := h.runScheduler()
	defer stop()
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}},
		Subject: "Hi", HTML: "<p>Hello</p>", RequestReadReceipt: true})
	if !d.RequestReadReceipt {
		t.Fatalf("draft lost requestReadReceipt: %+v", d)
	}
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "send", func() bool { return h.core.Adapter.SentCount() == 1 })
	raw := string(h.core.Adapter.Messages()[0].Raw)
	if !strings.Contains(raw, "Disposition-Notification-To: \"Alice Smith\" <alice@acme.test>") {
		t.Errorf("no receipt request:\n%s", raw)
	}
}

func TestReactionMail(t *testing.T) {
	h := newHarness(t)
	h.incoming("msg_r", nil, func(m *mailapi.Message) { m.References = []string{"root@partner.test"} })
	stop := h.runScheduler()
	defer stop()

	for _, bad := range []string{"", "hi", "👍👍", "a👍", "1"} {
		if c := h.do(user1, "POST", "/api/v1/messages/msg_r/react", map[string]string{"emoji": bad}, nil); c != 400 {
			t.Errorf("emoji %q: %d", bad, c)
		}
	}
	var item mailapi.OutboxItem
	if c := h.do(user1, "POST", "/api/v1/messages/msg_r/react", map[string]string{"emoji": "👍🏽"}, &item); c != 200 {
		t.Fatalf("react: %d", c)
	}
	if !item.IsUndoWindow || item.Status != "scheduled" || item.Subject != "Re: Plan" {
		t.Errorf("item: %+v", item)
	}
	var list struct{ Drafts []mailapi.Draft }
	h.do(user1, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 0 {
		t.Errorf("a reaction showed up as a draft")
	}
	h.settle()
	h.clock.Advance(time.Minute)
	waitFor(t, "send", func() bool { return h.core.Adapter.SentCount() == 1 })
	out := h.core.Adapter.Messages()[0]
	raw := string(out.Raw)
	plain := strings.Index(raw, "Content-Type: text/plain")
	react := strings.Index(raw, "Content-Type: text/vnd.google.email-reaction+json; charset=UTF-8")
	htm := strings.Index(raw, "Content-Type: text/html")
	if plain < 0 || react < plain || htm < react {
		t.Errorf("part order plain %d reaction %d html %d:\n%s", plain, react, htm, raw)
	}
	for _, want := range []string{"In-Reply-To: <msg_r@mail.test>", "References: <root@partner.test> <msg_r@mail.test>",
		"multipart/alternative", "Alice Smith reacted to your message with"} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(raw, "data-mc-signature") {
		t.Error("a reaction got the signature")
	}
	if got := strings.Join(out.Recipients, ","); got != "bob@partner.test,carol@partner.test" {
		t.Errorf("recipients %s", got)
	}
	parsed, err := mailmime.Parse(out.Raw)
	if err != nil || parsed.Reaction == nil || parsed.Reaction.Emoji != "👍🏽" || len(parsed.Attachments) != 0 {
		t.Errorf("parsed back: %+v %v", parsed, err)
	}
	// Not answered: a reaction doesn't mark the original answered.
	waitFor(t, "sent info", func() bool { return len(h.core.Sent()) == 1 })
	if info := h.core.Sent()[0]; info.InReplyToMessageID != "" {
		t.Errorf("sent info: %+v", info)
	}

	// Refused: mailing lists, own mail, Bcc only, too many recipients.
	h.incoming("msg_list", nil, func(m *mailapi.Message) { m.ListUnsubscribe = &mailapi.ListUnsubscribe{URL: "https://x.test/u"} })
	h.incoming("msg_own", nil, func(m *mailapi.Message) { m.From = mailapi.Address{Email: "alice@acme.test"} })
	h.incoming("msg_bcc", nil, func(m *mailapi.Message) { m.To = []mailapi.Address{{Email: "list@partner.test"}} })
	h.incoming("msg_many", nil, func(m *mailapi.Message) {
		for i := 0; i < 21; i++ {
			m.Cc = append(m.Cc, mailapi.Address{Email: "p" + itoa(i) + "@partner.test"})
		}
	})
	for _, id := range []string{"msg_list", "msg_own", "msg_bcc", "msg_many"} {
		if c := h.do(user1, "POST", "/api/v1/messages/"+id+"/react", map[string]string{"emoji": "🎉"}, nil); c != 400 {
			t.Errorf("%s: %d", id, c)
		}
	}
	if c := h.do(user1, "POST", "/api/v1/messages/msg_nope/react", map[string]string{"emoji": "🎉"}, nil); c != 404 {
		t.Errorf("missing message: %d", c)
	}

	// Undo drops it: no draft comes back.
	var item2 mailapi.OutboxItem
	h.do(user1, "POST", "/api/v1/messages/msg_r/react", map[string]string{"emoji": "❤️"}, &item2)
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item2.ID+"/cancel", nil, nil); c != 200 {
		t.Fatalf("cancel: %d", c)
	}
	h.do(user1, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 0 {
		t.Errorf("a canceled reaction came back as a draft")
	}
	if ch := h.env.LastChange(t, user1, "draft", item2.DraftID); ch != nil {
		t.Errorf("draft change for a reaction: %+v", ch)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestReadReceipt(t *testing.T) {
	h := newHarness(t)
	dnt := textproto.MIMEHeader{"Disposition-Notification-To": {"Bob <bob@partner.test>"}}
	h.incoming("msg_dnt", dnt)
	h.incoming("msg_dnt2", dnt)
	h.incoming("msg_plain", nil)
	h.core.SetFolder("mbx_work", provider.RoleTrash, "fld_trash", "Trash")
	h.incoming("msg_trash", dnt, func(m *mailapi.Message) { m.FolderIDs = []string{"fld_trash"} })
	stop := h.runScheduler()
	defer stop()

	var res struct{ State string }
	if c := h.do(user1, "POST", "/api/v1/messages/msg_dnt/read-receipt", map[string]bool{"send": true}, &res); c != 200 || res.State != "sent" {
		t.Fatalf("send: %d %+v", c, res)
	}
	waitFor(t, "receipt", func() bool { return h.core.Adapter.SentCount() == 1 })
	out := h.core.Adapter.Messages()[0]
	raw := string(out.Raw)
	for _, want := range []string{"multipart/report", "report-type=disposition-notification", "message/disposition-notification",
		"Final-Recipient: rfc822;alice@acme.test", "Original-Message-ID: <msg_dnt@mail.test>",
		"Disposition: manual-action/MDN-sent-manually; displayed", "Subject: Read: Plan", "To: <bob@partner.test>", "was displayed on"} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %q in\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "data-mc-signature") || strings.Contains(raw, "text/html") {
		t.Error("the receipt has a signature or HTML")
	}
	// Answered once: asking again sends nothing more.
	h.do(user1, "POST", "/api/v1/messages/msg_dnt/read-receipt", map[string]bool{"send": true}, &res)
	if res.State != "sent" || h.core.Adapter.SentCount() != 1 {
		t.Errorf("second answer: %+v, sent %d", res, h.core.Adapter.SentCount())
	}
	if st := ReadReceiptState(context.Background(), h.env.Deps.Store.R, user1, "msg_dnt"); st != "sent" {
		t.Errorf("stored state %q", st)
	}
	// Declining only remembers it.
	if c := h.do(user1, "POST", "/api/v1/messages/msg_dnt2/read-receipt", map[string]bool{"send": false}, &res); c != 200 || res.State != "declined" {
		t.Errorf("decline: %d %+v", c, res)
	}
	// No request, Trash, the setting "never".
	if c := h.do(user1, "POST", "/api/v1/messages/msg_plain/read-receipt", map[string]bool{"send": true}, nil); c != 400 {
		t.Errorf("no request: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/messages/msg_trash/read-receipt", map[string]bool{"send": true}, nil); c != 400 {
		t.Errorf("trash: %d", c)
	}
	h.incoming("msg_dnt3", dnt)
	h.env.Settings.Set(user1, "readReceipts", "never")
	if c := h.do(user1, "POST", "/api/v1/messages/msg_dnt3/read-receipt", map[string]bool{"send": true}, nil); c != 400 {
		t.Errorf("never: %d", c)
	}
	time.Sleep(50 * time.Millisecond)
	if n := h.core.Adapter.SentCount(); n != 1 {
		t.Errorf("sent %d receipts", n)
	}
}

func TestTemplateAttachments(t *testing.T) {
	h := newHarness(t)
	_, up, _ := h.upload(user1, "price list.pdf", "application/pdf", []byte("%PDF-1.4 prices"), false)
	var tpl mailapi.Template
	if c := h.do(user1, "POST", "/api/v1/templates", map[string]any{"name": "Prices", "html": "<p>Hi {first name}</p>",
		"attachmentIds": []string{up.ID}}, &tpl); c != 200 {
		t.Fatalf("create: %d", c)
	}
	if len(tpl.Attachments) != 1 || tpl.Attachments[0].ID != up.ID || tpl.Attachments[0].Filename != "price list.pdf" {
		t.Fatalf("attachments: %+v", tpl.Attachments)
	}
	if ch := h.env.LastChange(t, user1, "template", tpl.ID); ch == nil || !strings.Contains(string(ch.Data), up.ID) {
		t.Errorf("feed lacks the files: %+v", ch)
	}
	var list struct{ Templates []mailapi.Template }
	h.do(user1, "GET", "/api/v1/templates", nil, &list)
	if len(list.Templates) != 1 || len(list.Templates[0].Attachments) != 1 {
		t.Errorf("list: %+v", list.Templates)
	}
	// A rename keeps the files (attachmentIds absent = unchanged).
	h.do(user1, "PATCH", "/api/v1/templates/"+tpl.ID, map[string]any{"name": "Price list"}, &tpl)
	if len(tpl.Attachments) != 1 {
		t.Errorf("patch dropped files: %+v", tpl)
	}
	// Upload housekeeping keeps template files.
	h.clock.Advance(48 * time.Hour)
	if n, _ := h.svc.gcUploads(context.Background()); n != 0 {
		t.Fatalf("gc removed %d template files", n)
	}
	// use: fresh copies for a draft.
	var used struct{ Attachments []mailapi.Upload }
	if c := h.do(user1, "POST", "/api/v1/templates/"+tpl.ID+"/use", nil, &used); c != 200 || len(used.Attachments) != 1 {
		t.Fatalf("use: %d %+v", c, used)
	}
	cp := used.Attachments[0]
	if cp.ID == up.ID || cp.Filename != "price list.pdf" || cp.Size != up.Size {
		t.Errorf("copy: %+v", cp)
	}
	d := h.createDraft(user1, mailapi.DraftInput{To: []mailapi.Address{{Email: "x@partner.test"}}, AttachmentIDs: []string{cp.ID}})
	if len(d.Attachments) != 1 {
		t.Errorf("draft with the copy: %+v", d)
	}
	if c := h.do(user2, "POST", "/api/v1/templates/"+tpl.ID+"/use", nil, nil); c != 404 {
		t.Errorf("other user: %d", c)
	}
	// Another user's upload can't be attached.
	_, bobUp, _ := h.upload(user2, "b.pdf", "application/pdf", []byte("%PDF-1.4 b"), false)
	if c := h.do(user1, "PATCH", "/api/v1/templates/"+tpl.ID, map[string]any{"attachmentIds": []string{bobUp.ID}}, nil); c != 400 {
		t.Errorf("foreign upload: %d", c)
	}
	// Deleting the template frees its files.
	if c := h.do(user1, "DELETE", "/api/v1/templates/"+tpl.ID, nil, nil); c != 204 {
		t.Fatalf("delete: %d", c)
	}
	if n, _ := h.svc.gcUploads(context.Background()); n == 0 {
		t.Error("the template's file was kept after the template was deleted")
	}
	if _, _, err := h.svc.uploadMeta(context.Background(), h.env.Deps.Store.R, user1, up.ID); err == nil {
		t.Error("template upload still there")
	}
}
