package compose

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// queue sends a message at once and returns its outbox item's getter.
func (h *harness) queue(identity string) func() mailapi.OutboxItem {
	h.t.Helper()
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp(identity), To: []mailapi.Address{{Email: "ada@b.test"}}, Bcc: []mailapi.Address{{Email: "secret@b.test"}}, Subject: "once", HTML: "<p>x</p>"})
	if code := h.do(user1, "POST", "/api/v1/drafts/"+d.ID+"/send", map[string]any{"undoSeconds": 0}, nil); code != 200 {
		h.t.Fatal(code)
	}
	return func() mailapi.OutboxItem {
		for _, it := range h.outbox() {
			if it.DraftID == d.ID {
				return it
			}
		}
		return mailapi.OutboxItem{}
	}
}

func lostAnswer() error {
	return provider.MaybeSent(fmt.Errorf("gmail: POST /messages/send: %w", io.EOF))
}

func TestSend_LostAnswer_FoundInSent_IsNotSentAgain(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	ad.Caps_.ServerSavesSent = true
	ad.SendErrs = []error{lostAnswer()}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "waiting for the check", func() bool { return item().Status == "scheduled" && item().Error == inDoubtText })
	// An impatient "Send now" checks too; it doesn't send.
	h.settle()
	if code := h.do(user1, "POST", "/api/v1/outbox/"+item().ID+"/send-now", nil, nil); code != 200 {
		t.Fatal(code)
	}
	waitFor(t, "asked the Sent folder", func() bool { h.settle(); return ad.Finds > 0 })
	ad.SetFound(provider.SentMatch{Ref: provider.MessageRef{RemoteID: "m1"}})
	h.clock.Advance(inDoubtGrace)
	waitFor(t, "recorded as sent", func() bool { return item().Status == "sent" })
	if n := ad.SentCount(); n != 1 {
		t.Fatalf("handed to the provider %d times", n)
	}
	if sent := h.core.Sent(); len(sent) != 1 || sent[0].Subject != "once" {
		t.Fatalf("OnSent: %+v", sent)
	}
}

func TestSend_LostAnswer_NotInSent_GoesOutOnceMore(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	ad.Caps_.ServerSavesSent = true
	ad.SendErrs = []error{lostAnswer()}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "waiting for the check", func() bool { return item().Error == inDoubtText })
	for _, d := range []time.Duration{21 * time.Second, 41 * time.Second, 121 * time.Second} {
		h.settle()
		h.clock.Advance(d)
		h.settle()
		if n := ad.SentCount(); n != 1 {
			t.Fatalf("sent again before the provider had time to file it (%d)", n)
		}
	}
	h.clock.Advance(inDoubtGrace)
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
	if n := ad.SentCount(); n != 2 {
		t.Fatalf("sends: %d", n)
	}
}

func TestSend_LostAnswer_NothingCanProveIt_AsksThePerson(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter // plain SMTP: nobody files sent mail
	ad.SendErrs = []error{&provider.PermanentError{Err: lostAnswer()}}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "failed", func() bool { return item().Status == "failed" })
	if it := item(); !it.MaybeSent || !strings.Contains(it.Error, "may already have been delivered") {
		t.Fatalf("item: %+v", it)
	}
	if n := h.core.Notified(); len(n) != 1 {
		t.Fatalf("notifications: %+v", n)
	}
	// Their own decision sends it.
	h.settle()
	h.do(user1, "POST", "/api/v1/outbox/"+item().ID+"/send-now", nil, nil)
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
	if item().MaybeSent {
		t.Error("still marked")
	}
}

func TestSend_FailedBeforeHandover_IsRetried(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	ad.Caps_.ServerSavesSent = true
	ad.SendErrs = []error{fmt.Errorf("gmail: %w", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")})}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "retry planned", func() bool { return item().Status == "scheduled" && item().Error != "" })
	if e := item().Error; e != "Your mail server can't be reached right now." {
		t.Errorf("reason: %q", e)
	}
	h.settle()
	h.clock.Advance(time.Minute + time.Second)
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
}

func TestSend_SentCopy_RefusedIsStoredLater(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	ad.CopyErr = errors.New("imap: NO try later")
	ad.ImportErrs = []error{errors.New("still busy")}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
	for _, d := range sentCopyRetries[:2] {
		h.settle()
		h.clock.Advance(d + time.Second)
	}
	waitFor(t, "copy", func() bool { return len(ad.Copies()) == 1 })
	c := ad.Copies()[0]
	if c.Folder != "Sent" || !strings.HasPrefix(string(c.Raw), "Bcc: <secret@b.test>\r\n") {
		t.Fatalf("copy in %q: %.80s", c.Folder, c.Raw)
	}
	if strings.Contains(string(ad.Messages()[0].Raw), "secret@b.test") {
		t.Fatal("the message sent names the Bcc recipient")
	}
	if ad.SentCount() != 1 || len(h.core.Notified()) != 0 {
		t.Fatalf("sends %d, notifications %v", ad.SentCount(), h.core.Notified())
	}
}

func TestSend_NoSentFolder_OneIsMade(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	defer h.runScheduler()()
	item := h.queue("idn_home") // this mailbox has no Sent folder
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
	h.settle()
	h.clock.Advance(sentCopyRetries[0] + time.Second)
	waitFor(t, "copy", func() bool { return len(ad.Copies()) == 1 })
	if len(ad.Created) != 1 || ad.Copies()[0].Folder != "Sent" {
		t.Fatalf("created %v, stored in %q", ad.Created, ad.Copies()[0].Folder)
	}
}

func TestSend_SentCopy_NeverStored_SaysSo(t *testing.T) {
	h := newHarness(t)
	ad := h.core.Adapter
	ad.CopyErr = errors.New("imap: NO over quota")
	for range sentCopyRetries {
		ad.ImportErrs = append(ad.ImportErrs, ad.CopyErr)
	}
	defer h.runScheduler()()
	item := h.queue("idn_work")
	waitFor(t, "sent", func() bool { return item().Status == "sent" })
	for _, d := range sentCopyRetries {
		h.settle()
		h.clock.Advance(d + time.Second)
	}
	waitFor(t, "notice", func() bool { return len(h.core.Notified()) == 1 })
	if n := h.core.Notified()[0]; n.Title != copyMissingTitle || n.Snippet != copyMissingText {
		t.Fatalf("%+v", n)
	}
	if item().Status != "sent" {
		t.Fatal("the message is not shown as sent")
	}
}

func TestFailureText(t *testing.T) {
	smtpErr := func(code int, enh smtp.EnhancedCode, msg string) error {
		return provider.NotSent(&provider.PermanentError{Err: fmt.Errorf("smtp: %w", &smtp.SMTPError{Code: code, EnhancedCode: enh, Message: msg})})
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{provider.NotSent(&provider.PermanentError{Err: fmt.Errorf("smtp: %w", &provider.RecipientError{Address: "typo@b.test",
			Err: &smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "User unknown"}})}),
			"The mail server doesn't accept typo@b.test (User unknown). Nothing was sent to anyone. Correct the address and send again."},
		{smtpErr(552, smtp.EnhancedCode{5, 3, 4}, "Message size exceeds fixed limit"), "This message is too large for your mail provider. Remove attachments or send them as links, then send again."},
		{smtpErr(552, smtp.EnhancedCode{5, 2, 2}, "Mailbox full, over quota"), "Your mailbox is full, so your mail provider doesn't send anything. Free up space and send again."},
		{smtpErr(554, smtp.EnhancedCode{5, 7, 1}, "5.7.1 Message rejected as spam. https://help.test/x"), "Your mail provider refused this message as suspicious (Message rejected as spam)."},
		{smtpErr(554, smtp.EnhancedCode{}, "Transaction failed"), "Your mail provider refused this message: Transaction failed"},
		{&provider.PermanentError{Err: errors.New("jmap: account has no sending identity")}, "Your mail provider refused this message."},
		{&provider.RateLimitError{Err: errors.New("http 429")}, "Your mail provider limits how much you can send right now."},
		{errors.New("read tcp 10.0.0.1:993: weird"), "Your mail provider can't take this message right now."},
	} {
		if got := failureText(c.err); got != c.want {
			t.Errorf("%v\n got %q\nwant %q", c.err, got, c.want)
		}
	}
}
