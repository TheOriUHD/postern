package mail

import (
	"net/textproto"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/provider"
)

// RuleMessages and RecentMessageIDs (rules engine input) on the real store:
// stored headers come with the row, the body only through MessageContent,
// and a full header block decides header conditions the row lacks.
func TestRuleMessagesAndRecent(t *testing.T) {
	acct := imapAccount("me@example.com")
	now := time.Now().UTC()
	acct.Deliver("INBOX", msg("n1@x", "Weekly news", addr("News", "news@shop.test"), now.Add(-3*time.Hour), func(m *provider.Message) {
		m.Headers = textproto.MIMEHeader{"List-Id": {"<weekly.shop.test>"}}
		m.HasAttachments = true
	}))
	acct.Deliver("INBOX", msg("n2@x", "Re: lunch", addr("Ann", "ann@x.com"), now.Add(-2*time.Hour), replyTo("n0@x")))
	acct.Deliver("INBOX", msg("n3@x", "Invoice", addr("Bob", "bob@firma.de"), now.Add(-time.Hour)))
	acct.SetRaw("n3@x", []byte("From: Bob <bob@firma.de>\r\nSubject: Invoice\r\nMessage-ID: <n3@x>\r\nX-Spam-Flag: YES\r\n"+
		"Content-Type: text/plain\r\n\r\nPlease pay the invoice by Friday.\r\n"))
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)

	ids, err := e.s.RecentMessageIDs(e.ctx, userA, nil, 2)
	if err != nil || len(ids) != 2 || ids[0] != e.msgByHeader(userA, "n3@x").ID || ids[1] != e.msgByHeader(userA, "n2@x").ID {
		t.Fatalf("recent: %v %v", ids, err)
	}
	if ids, _ := e.s.RecentMessageIDs(e.ctx, userA, []string{"mbx_other"}, 10); len(ids) != 0 {
		t.Errorf("scoped recent: %v", ids)
	}
	all, _ := e.s.RecentMessageIDs(e.ctx, userA, []string{mbx.ID}, 10)
	rms, err := e.s.RuleMessages(e.ctx, userA, append(all, "msg_missing"))
	if err != nil || len(rms) != 3 {
		t.Fatalf("rule messages: %d %v", len(rms), err)
	}
	if other, _ := e.s.RuleMessages(e.ctx, userB, all); len(other) != 0 {
		t.Error("another user's messages returned")
	}
	by := map[string]*mailapi.RuleMessage{}
	for i := range rms {
		by[rms[i].Message.MessageIDHeader] = &rms[i]
	}
	news := by["n1@x"]
	if !news.InInbox || !news.HasAttachments || news.ReceivedAt == "" || len(news.Headers["List-Id"]) != 1 {
		t.Errorf("news: %+v", news)
	}
	compile := func(c mailapi.RuleCondition) *rulematch.Compiled {
		r := &mailapi.Rule{Mode: "live", Conditions: []mailapi.RuleCondition{c}}
		if err := rulematch.ValidateRule(r); err != nil {
			t.Fatal(err)
		}
		cr, _ := rulematch.Compile(r)
		return cr
	}
	if compile(mailapi.RuleCondition{Kind: mailapi.CondIsAutomated, Flag: true}).Eval(rulematch.NewInput(news, time.UTC)) != rulematch.True {
		t.Error("is_automated from stored headers")
	}
	if compile(mailapi.RuleCondition{Kind: mailapi.CondIsReply, Flag: true}).Eval(rulematch.NewInput(by["n2@x"], time.UTC)) != rulematch.True {
		t.Error("is_reply")
	}
	// Body and an unstored header: unknown until the content is loaded.
	inv := rulematch.NewInput(by["n3@x"], time.UTC)
	body := compile(mailapi.RuleCondition{Kind: mailapi.CondText, Part: "body", Op: "contains", Value: "friday"})
	spam := compile(mailapi.RuleCondition{Kind: mailapi.CondHeader, Name: "X-Spam-Flag", Op: "equals", Value: "yes"})
	if body.Eval(inv) != rulematch.Unknown || spam.Eval(inv) != rulematch.Unknown {
		t.Fatal("decided without the body")
	}
	c, err := e.s.MessageContent(e.ctx, userA, by["n3@x"].Message.ID)
	if err != nil {
		t.Fatal(err)
	}
	inv.SetBody(c)
	if body.Eval(inv) != rulematch.True || spam.Eval(inv) != rulematch.True {
		t.Errorf("with body: body=%v spam=%v headers=%v", body.Eval(inv), spam.Eval(inv), c.Headers)
	}
}
