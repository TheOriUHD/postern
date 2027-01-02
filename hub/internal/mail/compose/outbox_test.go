package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	hubcore "postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

var update = flag.Bool("update", false, "rewrite golden files")

func (h *harness) send(draftID string, req map[string]any) (int, mailapi.OutboxItem) {
	h.t.Helper()
	var raw json.RawMessage
	c := h.do(user1, "POST", "/api/v1/drafts/"+draftID+"/send", req, &raw)
	var item mailapi.OutboxItem
	if c == 200 {
		if err := json.Unmarshal(raw, &item); err != nil {
			h.t.Fatal(err)
		}
	}
	return c, item
}

func (h *harness) outbox() []mailapi.OutboxItem {
	h.t.Helper()
	var out struct{ Items []mailapi.OutboxItem }
	h.do(user1, "GET", "/api/v1/outbox", nil, &out)
	return out.Items
}

func simpleDraft(h *harness) mailapi.Draft {
	return h.createDraft(user1, mailapi.DraftInput{
		IdentityID: strp("idn_work"),
		To:         []mailapi.Address{{Name: "Bob", Email: "bob@partner.test"}},
		Bcc:        []mailapi.Address{{Email: "secret@partner.test"}},
		Subject:    "Hi",
		HTML:       "<p>Hello</p>",
	})
}

// The files of one message may add up to POSTERN_MAX_UPLOAD_MB (1 MB in the harness), not
// one upload each.
func TestSendRefusesAttachmentsOverTheLimit(t *testing.T) {
	h := newHarness(t)
	part := bytes.Repeat([]byte("x"), 600<<10)
	_, a, _ := h.upload(user1, "a.bin", "", part, false)
	_, b, _ := h.upload(user1, "b.bin", "", part, false)
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "Files", AttachmentIDs: []string{a.ID, b.ID}}
	d := h.createDraft(user1, in)
	var raw json.RawMessage
	if c := h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{}, &raw); c != 400 || !strings.Contains(string(raw), "add up to 1.2 MB") {
		t.Fatalf("over the limit: %d %s", c, raw)
	}
	in.AttachmentIDs = []string{a.ID}
	in.BaseUpdatedAt = d.UpdatedAt
	d2 := mailapi.Draft{}
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &d2); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if c, _ := h.send(d.ID, map[string]any{}); c != 200 {
		t.Fatalf("one file: %d", c)
	}
}

func TestSendValidation(t *testing.T) {
	h := newHarness(t)
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), Subject: "x"})
	if c, _ := h.send(d.ID, nil); c != 400 {
		t.Errorf("no recipients: %d", c)
	}
	d = h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "not an address"}}})
	if c, _ := h.send(d.ID, nil); c != 400 {
		t.Errorf("bad address: %d", c)
	}
	if c := h.do(user2, "POST", "/api/v1/drafts/"+d.ID+"/send", nil, nil); c != 404 {
		t.Errorf("foreign draft: %d", c)
	}
	// Smart From fills a missing identity.
	d = h.createDraft(user1, mailapi.DraftInput{To: []mailapi.Address{{Email: "bob@partner.test"}}})
	c, item := h.send(d.ID, map[string]any{})
	if c != 200 || item.IdentityID != "idn_home" {
		t.Errorf("smart from on send: %d %+v", c, item)
	}
	if c, _ := h.send(d.ID, nil); c != 409 {
		t.Errorf("double send: %d", c)
	}
}

func TestUndoWindowCancel(t *testing.T) {
	h := newHarness(t)
	h.env.Settings.Set(user1, "undoSendSeconds", 20)
	stop := h.runScheduler()
	defer stop()

	d := simpleDraft(h)
	c, item := h.send(d.ID, nil)
	if c != 200 || item.Status != "scheduled" || !item.IsUndoWindow || item.SendAt != store.FormatTime(t0.Add(20*time.Second)) {
		t.Fatalf("queued: %d %+v", c, item)
	}
	if item.DraftID != d.ID || item.IdentityID != "idn_work" || len(item.To) != 1 || item.Subject != "Hi" {
		t.Errorf("item: %+v", item)
	}
	// The draft left the drafts list (change: delete).
	if ch := h.env.LastChange(t, user1, "draft", d.ID); ch == nil || ch.Op != "delete" {
		t.Errorf("draft change: %+v", ch)
	}
	var list struct{ Drafts []mailapi.Draft }
	h.do(user1, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 0 {
		t.Errorf("queued draft still listed")
	}
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, mailapi.DraftInput{}, nil); c != 409 {
		t.Errorf("editing a queued draft: %d", c)
	}

	h.settle()
	h.clock.Advance(10 * time.Second)
	h.settle()

	var back mailapi.Draft
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/cancel", nil, &back); c != 200 {
		t.Fatalf("cancel: %d", c)
	}
	if back.ID != d.ID || back.Subject != "Hi" || back.UpdatedAt == d.UpdatedAt {
		t.Errorf("draft back: %+v", back)
	}
	if ch := h.env.LastChange(t, user1, "outbox", item.ID); ch == nil || ch.Op != "delete" {
		t.Errorf("outbox change: %+v", ch)
	}
	h.clock.Advance(time.Minute)
	h.settle()
	if n := h.core.Adapter.SentCount(); n != 0 {
		t.Errorf("canceled message was sent (%d)", n)
	}
	if len(h.outbox()) != 0 {
		t.Errorf("outbox not empty: %+v", h.outbox())
	}
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/cancel", nil, nil); c != 404 {
		t.Errorf("cancel twice: %d", c)
	}
}

func TestScheduledSendAtTheRightTime(t *testing.T) {
	h := newHarness(t)
	stop := h.runScheduler()
	defer stop()

	d := simpleDraft(h)
	sendAt := t0.Add(2 * time.Hour)
	follow := t0.Add(72 * time.Hour)
	c, item := h.send(d.ID, map[string]any{"sendAt": store.FormatTime(sendAt), "followUpAt": store.FormatTime(follow)})
	if c != 200 || item.IsUndoWindow || item.SendAt != store.FormatTime(sendAt) {
		t.Fatalf("scheduled: %d %+v", c, item)
	}
	h.settle()
	h.clock.Advance(2*time.Hour - time.Second)
	h.settle()
	if n := h.core.Adapter.SentCount(); n != 0 {
		t.Fatalf("sent early (%d)", n)
	}
	h.clock.Advance(time.Second)
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })

	msgs := h.core.Adapter.Messages()
	if len(msgs) != 1 {
		t.Fatalf("sends: %d", len(msgs))
	}
	m := msgs[0]
	if strings.Join(m.Recipients, ",") != "bob@partner.test,secret@partner.test" || m.SentFolderRemoteID != "Sent" {
		t.Errorf("envelope: %+v / %q", m.Recipients, m.SentFolderRemoteID)
	}
	raw := string(m.Raw)
	if strings.Contains(raw, "secret@partner.test") || strings.Contains(strings.ToLower(raw), "\nbcc:") {
		t.Error("Bcc leaked into headers")
	}
	if !strings.Contains(raw, "Message-Id: <01jtestmsgid0001@acme.test>") || !strings.Contains(raw, "User-Agent: Postern/test") {
		t.Errorf("headers:\n%s", raw[:400])
	}
	// New mail gets the identity signature.
	if !strings.Contains(raw, "data-mc-signature") || !strings.Contains(raw, "Alice Smith") {
		t.Error("signature not appended")
	}

	info := h.core.Sent()[0]
	if info.FollowUpAt == nil || !info.FollowUpAt.Equal(follow) || info.IdentityID != "idn_work" || info.MailboxID != "mbx_work" ||
		info.MessageIDHeader != "01jtestmsgid0001@acme.test" || info.SentRef == nil || len(info.Bcc) != 1 {
		t.Errorf("sent info: %+v", info)
	}
	items := h.outbox()
	if len(items) != 1 || items[0].Status != "sent" || items[0].Error != "" {
		t.Errorf("outbox after send: %+v", items)
	}
	var n int
	h.env.Deps.Store.R.QueryRow(`SELECT count(*) FROM compose_drafts WHERE id = ?`, d.ID).Scan(&n)
	if n != 0 {
		t.Error("draft not deleted after send")
	}
	// Sent history feeds Smart From.
	var out struct {
		IdentityID *string `json:"identityId"`
	}
	h.do(user1, "POST", "/api/v1/compose/identity", map[string]any{"to": []mailapi.Address{{Email: "secret@partner.test"}}}, &out)
	if out.IdentityID == nil || *out.IdentityID != "idn_work" {
		t.Errorf("history after send: %v", out.IdentityID)
	}
	// Sent items disappear after 24 h.
	h.clock.Advance(25 * time.Hour)
	if err := h.svc.pruneSent(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.outbox()) != 0 {
		t.Error("old sent item kept")
	}
}

func TestSendNowAndImmediateSend(t *testing.T) {
	h := newHarness(t)
	stop := h.runScheduler()
	defer stop()
	d := simpleDraft(h)
	_, item := h.send(d.ID, map[string]any{"sendAt": store.FormatTime(t0.Add(48 * time.Hour))})
	var now mailapi.OutboxItem
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/send-now", nil, &now); c != 200 || now.SendAt != store.FormatTime(t0) {
		t.Fatalf("send-now: %d %+v", c, now)
	}
	waitFor(t, "send", func() bool { return h.core.Adapter.SentCount() == 1 })
	waitFor(t, "sent state", func() bool { it := h.outbox(); return len(it) == 1 && it[0].Status == "sent" })
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/send-now", nil, nil); c != 409 {
		t.Errorf("send-now after sent: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/cancel", nil, nil); c != 409 {
		t.Errorf("cancel after sent: %d", c)
	}

	// undoSeconds 0 sends right away.
	d2 := simpleDraft(h)
	h.send(d2.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "second send", func() bool { return h.core.Adapter.SentCount() == 2 })
}

func TestRetriesTransientAndFailsPermanent(t *testing.T) {
	h := newHarness(t)
	h.core.Adapter.SendErrs = []error{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, nil}
	stop := h.runScheduler()
	defer stop()

	d := simpleDraft(h)
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "retry scheduled", func() bool {
		it := h.outbox()
		return len(it) == 1 && it[0].Status == "scheduled" && it[0].Error != ""
	})
	it := h.outbox()[0]
	if it.SendAt != store.FormatTime(t0.Add(time.Minute)) || it.IsUndoWindow {
		t.Errorf("retry: %+v", it)
	}
	h.settle()
	h.clock.Advance(time.Minute)
	waitFor(t, "sent", func() bool { it := h.outbox(); return len(it) == 1 && it[0].Status == "sent" })
	if n := h.core.Adapter.SentCount(); n != 2 {
		t.Errorf("attempts: %d", n)
	}
	if len(h.core.Notified()) != 0 {
		t.Error("notified on a recovered transient error")
	}

	// Auth errors fail at once and notify.
	h.core.Adapter.SendErrs = []error{&provider.AuthError{Err: errors.New("535 bad credentials")}}
	d2 := simpleDraft(h)
	_, item := h.send(d2.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "failed", func() bool {
		for _, it := range h.outbox() {
			if it.ID == item.ID && it.Status == "failed" {
				return true
			}
		}
		return false
	})
	ns := h.core.Notified()
	if len(ns) != 1 || ns[0].Kind != hubcore.NotifySendFail || ns[0].Subject != "Hi" || ns[0].UserID != user1 {
		t.Errorf("notification: %+v", ns)
	}
	// A failed item can go back to the drafts.
	var back mailapi.Draft
	if c := h.do(user1, "POST", "/api/v1/outbox/"+item.ID+"/cancel", nil, &back); c != 200 || back.ID != d2.ID {
		t.Errorf("cancel failed item: %d", c)
	}
}

func TestNoDoubleSendAcrossCrash(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// Item A: the provider call had started when the Hub "crashed".
	dA := simpleDraft(h)
	_, a := h.send(dA.ID, map[string]any{"undoSeconds": 0})
	// Item B: claimed but the provider call had not started.
	dB := simpleDraft(h)
	_, b := h.send(dB.ID, map[string]any{"undoSeconds": 0})

	itemA, ok, err := h.svc.beginSending(ctx, schedEntry{id: a.ID, userID: user1})
	if err != nil || !ok {
		t.Fatalf("claim A: %v %v", ok, err)
	}
	if err := h.svc.markSubmitting(ctx, itemA.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := h.svc.beginSending(ctx, schedEntry{id: b.ID, userID: user1}); !ok {
		t.Fatal("claim B")
	}
	// A second claim of the same item must lose.
	if _, ok, _ := h.svc.beginSending(ctx, schedEntry{id: a.ID, userID: user1}); ok {
		t.Fatal("double claim")
	}

	// "Restart": a new service on the same database.
	svc2, _ := New(h.env.Deps, h.core)
	svc2.SetClock(h.clock)
	h.svc = svc2
	stop := h.runScheduler()
	defer stop()
	waitFor(t, "B sent", func() bool { return len(h.core.Sent()) == 1 })
	h.settle()
	time.Sleep(50 * time.Millisecond)
	if n := h.core.Adapter.SentCount(); n != 1 {
		t.Fatalf("sends after restart: %d (want only B)", n)
	}
	state := map[string]mailapi.OutboxItem{}
	for _, it := range h.outbox() {
		state[it.ID] = it
	}
	if state[a.ID].Status != "failed" || !strings.Contains(state[a.ID].Error, "may already have been delivered") {
		t.Errorf("A after restart: %+v", state[a.ID])
	}
	if state[b.ID].Status != "sent" {
		t.Errorf("B after restart: %+v", state[b.ID])
	}
	if ns := h.core.Notified(); len(ns) != 1 || ns[0].Kind != hubcore.NotifySendFail {
		t.Errorf("notifications: %+v", ns)
	}

	// Concurrent dispatch of one item sends once.
	dC := simpleDraft(h)
	_, cItem := h.send(dC.ID, map[string]any{"sendAt": store.FormatTime(t0.Add(time.Hour))})
	h.clock.Advance(time.Hour)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.svc.processItem(ctx, schedEntry{id: cItem.ID, userID: user1})
		}()
	}
	wg.Wait()
	waitFor(t, "C sent", func() bool { return len(h.core.Sent()) == 2 })
	time.Sleep(50 * time.Millisecond)
	if n := h.core.Adapter.SentCount(); n != 2 {
		t.Errorf("concurrent dispatch sent %d times", n-1)
	}
}

// TestReplyMIMEGolden runs the whole pipeline: a reply with an inline image
// (referenced by its Hub upload URL), an attachment, a quoted original with
// an inline image of its own, unicode names and threading headers.
func TestReplyMIMEGolden(t *testing.T) {
	h := newHarness(t)
	h.addMsg("msg_orig", mailapi.Message{
		MailboxID:       "mbx_work",
		From:            mailapi.Address{Name: "Zoë Ångström", Email: "zoe@client.test"},
		To:              []mailapi.Address{{Email: "alice@acme.test"}},
		Subject:         "Größenordnung",
		MessageIDHeader: "<orig-2@client.test>",
		References:      []string{"root@client.test"},
	}, `<p>Siehe Logo:</p><img src="/api/v1/attachments/att_logo" alt="logo">`, nil)
	h.core.AddAttachment(user1, "att_logo", mailapi.AttachmentMeta{Filename: "logo.gif", ContentType: "image/gif", ContentID: "logo@client", Inline: true}, []byte("GIF89a-logo"))

	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("chart")...)
	_, img, _ := h.upload(user1, "Diagramm.png", "image/png", png, true)
	_, pdf, _ := h.upload(user1, "Prüfbericht – Größe.pdf", "application/pdf", []byte("%PDF-1.4 fake"), false)

	pre := h.prefill("reply", "msg_orig")
	pre.HTML = `<p>Hallo Zoë, anbei der Bericht:</p><img src="/api/v1/uploads/` + img.ID + `" alt="Diagramm">` + pre.HTML
	pre.AttachmentIDs = []string{pdf.ID, img.ID}
	d := h.createDraft(user1, pre)

	stop := h.runScheduler()
	defer stop()
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })
	raw := h.core.Adapter.Messages()[0].Raw
	for i, b := range raw {
		if b == '\n' && (i == 0 || raw[i-1] != '\r') {
			t.Fatalf("bare LF at %d", i)
		}
	}
	golden(t, filepath.Join("testdata", "reply_full_pipeline.golden"), raw)

	s := string(raw)
	for _, want := range []string{
		"In-Reply-To: <orig-2@client.test>",
		"References: <root@client.test> <orig-2@client.test>",
		"Subject: =?utf-8?q?Re:_Gr=C3=B6=C3=9Fenordnung?=",
		"multipart/mixed", "multipart/related", "multipart/alternative",
		"Content-Id: <logo@client>",
		"filename*=utf-8''Pr%C3%BCfbericht",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(s, "/api/v1/") {
		t.Error("Hub URLs leaked into the outgoing message")
	}
	if strings.Count(s, "data-mc-signature") != 1 {
		t.Error("signature duplicated or missing")
	}
	info := h.core.Sent()[0]
	if info.InReplyToMessageID != "msg_orig" || info.ThreadID != "thr_msg_orig" {
		t.Errorf("sent info: %+v", info)
	}
}

func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	norm := bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, norm, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if !bytes.Equal(norm, want) {
		t.Errorf("output differs from %s (run with -update to accept)\n%s", path, norm)
	}
}

var _ = fmt.Sprintf

func TestForwardCarriesOriginalAttachmentsAndTextOnlySignature(t *testing.T) {
	h := newHarness(t)
	h.addMsg("msg_fw", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Email: "carol@client.test"},
		To:        []mailapi.Address{{Email: "alice@acme.test"}},
		Subject:   "Specs",
		Attachments: []mailapi.Attachment{
			{ID: "att_logo2", Filename: "logo.png", ContentType: "image/png", Inline: true, ContentID: "logo2@client"},
			{ID: "att_spec", Filename: "spec.pdf", ContentType: "application/pdf"},
			{ID: "att_unused", Filename: "tracker.gif", ContentType: "image/gif", Inline: true, ContentID: "unused@client"},
		},
	}, `<p>See spec</p><img src="cid:logo2@client">`, nil)
	h.core.AddAttachment(user1, "att_logo2", mailapi.AttachmentMeta{Filename: "logo.png", ContentType: "image/png", ContentID: "<logo2@client>", Inline: true}, []byte("PNGDATA"))
	h.core.AddAttachment(user1, "att_spec", mailapi.AttachmentMeta{Filename: "spec.pdf", ContentType: "application/pdf"}, []byte("%PDF spec"))
	h.core.AddAttachment(user1, "att_unused", mailapi.AttachmentMeta{Filename: "tracker.gif", ContentType: "image/gif", Inline: true}, []byte("GIF"))

	pre := h.prefill("forward", "msg_fw")
	pre.To = []mailapi.Address{{Email: "dan@partner.test"}}
	d := h.createDraft(user1, pre)
	text := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "dan@partner.test"}}, Subject: "Plain", Text: "Just text"})

	stop := h.runScheduler()
	defer stop()
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "forward sent", func() bool { return len(h.core.Sent()) == 1 })
	h.send(text.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "text sent", func() bool { return len(h.core.Sent()) == 2 })

	var fwd, plain string
	for _, m := range h.core.Adapter.Messages() {
		if strings.Contains(string(m.Raw), "Subject: Fwd: Specs") {
			fwd = string(m.Raw)
		} else {
			plain = string(m.Raw)
		}
	}
	for _, want := range []string{"Content-Id: <logo2@client>", "multipart/related", "filename=spec.pdf", "Content-Disposition: attachment"} {
		if !strings.Contains(fwd, want) {
			t.Errorf("forward missing %q", want)
		}
	}
	if strings.Contains(fwd, "tracker.gif") || strings.Contains(fwd, "In-Reply-To") {
		t.Error("forward includes an unreferenced inline part or threading headers")
	}
	if h.core.Sent()[0].ForwardOfMessageID != "msg_fw" {
		t.Errorf("sent info: %+v", h.core.Sent()[0])
	}
	if strings.Contains(plain, "text/html") || strings.Contains(plain, "multipart") || !strings.Contains(plain, "Just text\r\n\r\n--=20\r\nAlice Smith") {
		t.Errorf("text-only message:\n%s", plain)
	}
}

// A draft that already carries a signature block gets no second one when it
// is sent, whichever marker wrote it: data-mc-signature (the Hub and current
// clients) or data-signature (older web clients). Text that merely mentions
// the attribute is not a marker.
func TestSendNeverAddsASecondSignature(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name, html string
		wantSig    bool
	}{
		{"current marker", `<p>Hello</p><div class="mc-signature" data-mc-signature="idn_work">Old sig</div>`, false},
		{"older marker", `<p>Hello</p><div data-signature="1">Old sig</div>`, false},
		{"older marker, no value, upper case", `<p>Hello</p><DIV DATA-SIGNATURE>Old sig</DIV>`, false},
		{"emptied by the user", `<p>Hello</p><div data-signature=""></div>`, false},
		{"removed (web composer)", `<p>Hello</p><span data-mc-signature="none"></span>`, false},
		{"web composer marker", `<p>Hello</p><div class="mc-signature" data-mc-signature="1" data-signature="1">Old sig</div>`, false},
		{"no marker", `<p>Hello</p>`, true},
		{"only the words", `<p>Hello, the data-signature attribute is old</p>`, true},
	}
	stop := h.runScheduler()
	defer stop()
	for i, c := range cases {
		d := h.createDraft(user1, mailapi.DraftInput{
			IdentityID: strp("idn_work"),
			To:         []mailapi.Address{{Email: "bob@partner.test"}},
			Subject:    fmt.Sprintf("Case %d", i),
			HTML:       c.html,
		})
		if code, _ := h.send(d.ID, map[string]any{"undoSeconds": 0}); code != 200 {
			t.Fatalf("%s: send answered %d", c.name, code)
		}
		waitFor(t, c.name, func() bool { return len(h.core.Sent()) == i+1 })
	}
	for i, c := range cases {
		var raw string
		for _, m := range h.core.Adapter.Messages() {
			if strings.Contains(string(m.Raw), fmt.Sprintf("Subject: Case %d\r\n", i)) {
				raw = string(m.Raw)
			}
		}
		if raw == "" {
			t.Fatalf("%s: not sent", c.name)
		}
		body := raw[strings.Index(raw, "\r\n\r\n"):]
		if got := strings.Contains(body, "Alice Smith"); got != c.wantSig {
			t.Errorf("%s: identity signature added = %v, want %v\n%s", c.name, got, c.wantSig, raw)
		}
		// Drafts are saved without a text part: the Hub derives a sensible
		// plain-text alternative from the HTML.
		text := body[strings.Index(body, "Content-Type: text/plain"):strings.Index(body, "Content-Type: text/html")]
		if !strings.Contains(text, "Hello") || strings.Contains(text, "<p>") {
			t.Errorf("%s: text alternative:\n%s", c.name, text)
		}
		seps := strings.Count(text, "--=20") + strings.Count(text, "\r\n--\r\n")
		switch {
		case c.wantSig && (seps != 1 || !strings.Contains(text, "Alice Smith")):
			t.Errorf("%s: want one separator and the signature in the text part:\n%s", c.name, text)
		case !c.wantSig && strings.Contains(c.html, "Old sig") && (seps != 1 || !strings.Contains(text, "Old sig")):
			t.Errorf("%s: want the draft's signature once in the text part:\n%s", c.name, text)
		case !c.wantSig && !strings.Contains(c.html, "Old sig") && seps != 0:
			t.Errorf("%s: separator without a signature:\n%s", c.name, text)
		}
	}
}

// POST /drafts/{id}/send with "draft" saves and sends in one round trip
// (D-031); a stale baseUpdatedAt answers 409 and sends nothing.
func TestSaveAndSendInOneRequest(t *testing.T) {
	h := newHarness(t)
	d := simpleDraft(h)
	stop := h.runScheduler()
	defer stop()
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "Final words", HTML: "<p>Last edit</p>", BaseUpdatedAt: d.UpdatedAt}
	if code, _ := h.send(d.ID, map[string]any{"undoSeconds": 0, "draft": in}); code != 200 {
		t.Fatalf("save and send: %d", code)
	}
	waitFor(t, "sent", func() bool { return len(h.core.Sent()) == 1 })
	raw := string(h.core.Adapter.Messages()[0].Raw)
	if !strings.Contains(raw, "Subject: Final words") || !strings.Contains(raw, "Last edit") {
		t.Fatalf("the saved edit was not what got sent:\n%s", raw)
	}

	d2 := simpleDraft(h)
	h.clock.Advance(time.Second)
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d2.ID, mailapi.DraftInput{IdentityID: strp("idn_work"), Subject: "Other device", HTML: "<p>x</p>"}, nil); c != 200 {
		t.Fatalf("other device save: %d", c)
	}
	in.BaseUpdatedAt = d2.UpdatedAt
	if code, _ := h.send(d2.ID, map[string]any{"undoSeconds": 0, "draft": in}); code != 409 {
		t.Fatalf("stale save and send: %d, want 409", code)
	}
	for _, it := range h.outbox() {
		if it.DraftID == d2.ID {
			t.Fatalf("queued after a refused save and send: %+v", it)
		}
	}
}

// A send that names the version it last saved (baseUpdatedAt) is refused
// with the newer draft when another screen saved since; without it, or with
// the current version, the draft is sent.
func TestSendHonoursBaseUpdatedAt(t *testing.T) {
	h := newHarness(t)
	d := simpleDraft(h)
	old := d.UpdatedAt
	h.clock.Advance(time.Second)
	var newer mailapi.Draft
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "Newer", HTML: "<p>newer</p>"}, &newer); c != 200 {
		t.Fatalf("save: %d", c)
	}
	var body map[string]any
	if c := h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"undoSeconds": 0, "baseUpdatedAt": old}, &body); c != 409 {
		t.Fatalf("send from an older screen: %d, want 409", c)
	}
	if !strings.Contains(fmt.Sprint(body), "Newer") {
		t.Errorf("the conflict carries the stored draft: %v", body)
	}
	for _, it := range h.outbox() {
		if it.DraftID == d.ID {
			t.Fatal("queued although refused")
		}
	}
	if c, _ := h.send(d.ID, map[string]any{"undoSeconds": 30, "baseUpdatedAt": newer.UpdatedAt}); c != 200 {
		t.Fatalf("send of the current version: %d", c)
	}
	d2 := simpleDraft(h)
	if c, _ := h.send(d2.ID, map[string]any{"undoSeconds": 30}); c != 200 {
		t.Fatalf("send without baseUpdatedAt: %d", c)
	}
}

// A zero-access user whose data is locked when the scheduler runs (the Hub
// restarted, no device has unlocked yet): the attachment can't be read, and
// the message waits for an unlock instead of failing.
func TestLockedAttachmentWaitsForUnlock(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_, up, _ := h.upload(user1, "a.txt", "text/plain", []byte("hello"), false)
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}},
		Subject: "File", AttachmentIDs: []string{up.ID}})

	dek, err := h.env.Deps.Vault.DataKey(ctx, user1)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := append([]byte{1}, bytes.Repeat([]byte{7}, 60)...)
	if err := h.env.Deps.Store.Tx(ctx, func(tx *store.Tx) error {
		return h.env.Deps.Vault.WrapWithAccount(ctx, tx, user1, wrapped, vault.KCV(dek))
	}); err != nil {
		t.Fatal(err)
	}
	restarted, err := vault.Open(h.env.Deps.Config.KeyFile, "", h.env.Deps.Store)
	if err != nil {
		t.Fatal(err)
	}
	h.env.Deps.Vault = restarted
	if !restarted.Locked(ctx, user1) {
		t.Fatal("not locked")
	}

	stop := h.runScheduler()
	defer stop()
	if c, _ := h.send(d.ID, map[string]any{"undoSeconds": 0}); c != 200 {
		t.Fatalf("send: %d", c)
	}
	waitFor(t, "retry scheduled", func() bool {
		it := h.outbox()
		return len(it) == 1 && it[0].Error != ""
	})
	if it := h.outbox()[0]; it.Status != "scheduled" || !strings.Contains(it.Error, "Waiting for one of your devices") {
		t.Errorf("locked: %+v", it)
	}
	if len(h.core.Notified()) != 0 {
		t.Error("notified while waiting for an unlock")
	}
}
