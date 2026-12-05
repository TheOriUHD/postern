package compose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// A reply drafted on a device engine refers to a message the Hub may not
// have (watch mode): the captured reply headers are stored and used.
func TestReplyHeadersWithoutOriginal(t *testing.T) {
	h := newHarness(t)
	id := "idn_work"
	in := mailapi.DraftInput{IdentityID: &id, To: []mailapi.Address{{Email: "zoe@client.test"}}, Subject: "Re: Plan",
		HTML: "<p>ok</p>", AttachmentIDs: []string{}, ReplyMode: "reply", InReplyToMessageID: "msg_on_device_only",
		InReplyToHeader: "<orig@client.test>", ReferencesHeader: []string{"root@client.test", "<orig@client.test>"}}
	d := h.createDraft(user1, in)
	if d.InReplyToHeader != "orig@client.test" || len(d.ReferencesHeader) != 2 || d.InReplyToMessageID != "msg_on_device_only" {
		t.Fatalf("draft %+v", d)
	}
	// Without headers an unknown original is still an error.
	bad := in
	bad.InReplyToHeader, bad.ReferencesHeader = "", nil
	if code := h.do(user1, "POST", "/api/v1/drafts", bad, nil); code != 400 {
		t.Fatalf("unknown original without headers: %d", code)
	}
	stop := h.runScheduler()
	defer stop()
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })
	s := string(h.core.Adapter.Messages()[0].Raw)
	for _, want := range []string{"In-Reply-To: <orig@client.test>", "References: <root@client.test> <orig@client.test>"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
}

// Prefill returns the reply headers so device drafts carry them.
func TestPrefillFillsReplyHeaders(t *testing.T) {
	h := newHarness(t)
	h.addMsg("msg_o", mailapi.Message{MailboxID: "mbx_work", From: mailapi.Address{Email: "zoe@client.test"},
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Subject: "Plan", MessageIDHeader: "<o@client.test>",
		References: []string{"root@client.test"}}, "<p>hi</p>", nil)
	pre := h.prefill("reply", "msg_o")
	if pre.InReplyToHeader != "o@client.test" || strings.Join(pre.ReferencesHeader, " ") != "root@client.test o@client.test" {
		t.Fatalf("prefill headers %+v", pre)
	}
}

// fakeControl is a device engine's link to the Hub: it records uploads.
type fakeControl struct {
	uploads []string
	fail    bool
}

func (f *fakeControl) PutMarks(context.Context, []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	return nil, nil
}
func (f *fakeControl) PutSender(context.Context, mailapi.SenderUpdate) (mailapi.Sender, error) {
	return mailapi.Sender{}, nil
}
func (f *fakeControl) HubJSON(context.Context, string, string, any, any) error { return nil }
func (f *fakeControl) Upload(_ context.Context, filename, contentType string, r io.Reader) (mailapi.Upload, error) {
	if f.fail {
		return mailapi.Upload{}, errors.New("hub unreachable")
	}
	b, _ := io.ReadAll(r)
	f.uploads = append(f.uploads, filename)
	return mailapi.Upload{ID: fmt.Sprintf("upl_hub%04d", len(f.uploads)), Filename: filename, ContentType: contentType, Size: int64(len(b))}, nil
}

// Forwarding a message with attachments (D-018): opening the composer on a
// device never uploads anything; the files are copied to the Hub only when a
// scheduled send is handed over to it.
func TestForwardAttachmentsCopiedAtHandoff(t *testing.T) {
	h := newHarness(t)
	ctl := &fakeControl{}
	h.svc.SetClientMode(ctl)
	h.addMsg("msg_f", mailapi.Message{MailboxID: "mbx_work", From: mailapi.Address{Email: "zoe@client.test"},
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Subject: "Report", MessageIDHeader: "<f@client.test>",
		Attachments: []mailapi.Attachment{{ID: "att_big", Filename: "report.pdf", ContentType: "application/pdf", Size: 9}}}, "<p>see attached</p>", nil)
	h.core.AddAttachment(user1, "att_big", mailapi.AttachmentMeta{Filename: "report.pdf", ContentType: "application/pdf", Size: 9}, []byte("%PDF-data"))

	pre := h.prefill("forward", "msg_f")
	if !pre.IncludeOriginalAttachments || pre.ForwardOfMessageID != "msg_f" || len(pre.AttachmentIDs) != 0 {
		t.Fatalf("prefill %+v", pre)
	}
	if len(ctl.uploads) != 0 {
		t.Fatalf("prefill uploaded %v", ctl.uploads)
	}

	// The device schedules it for later and owns it until the Hub takes over.
	pre.To = []mailapi.Address{{Email: "bob@example.org"}}
	d := h.createDraft(user1, pre)
	sendAt := t0.Add(2 * time.Hour).Format(time.RFC3339)
	h.send(d.ID, map[string]any{"sendAt": sendAt})

	// The Hub can't be reached for the copy: the device keeps the send.
	ctl.fail = true
	if hs, err := h.svc.ClaimHandoffs(context.Background(), user1, time.Minute); err != nil || len(hs) != 0 {
		t.Fatalf("handoff without the files: %v %v", hs, err)
	}
	ctl.fail = false
	hs, err := h.svc.ClaimHandoffs(context.Background(), user1, time.Minute)
	if err != nil || len(hs) != 1 {
		t.Fatalf("handoff: %v %v", hs, err)
	}
	if len(ctl.uploads) != 1 || ctl.uploads[0] != "report.pdf" {
		t.Fatalf("uploads at handoff: %v", ctl.uploads)
	}
	if in := hs[0].Draft; in.IncludeOriginalAttachments || len(in.AttachmentIDs) != 1 || in.AttachmentIDs[0] != "upl_hub0001" {
		t.Fatalf("handed-over draft: %+v", in)
	}
}

// The Hub stores a forward whose original it does not have (the device that
// sends it does).
func TestHubKeepsForwardOfUnknownMessage(t *testing.T) {
	h := newHarness(t)
	id := "idn_work"
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: &id, To: []mailapi.Address{{Email: "bob@example.org"}}, Subject: "Fwd: Report",
		HTML: "<p>fyi</p>", AttachmentIDs: []string{}, ReplyMode: "forward", ForwardOfMessageID: "msg_on_device_only", IncludeOriginalAttachments: true})
	if d.ForwardOfMessageID != "msg_on_device_only" || !d.IncludeOriginalAttachments {
		t.Fatalf("draft %+v", d)
	}
}
