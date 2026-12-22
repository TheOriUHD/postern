package compose

import (
	"context"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

func TestSubjectPrefixes(t *testing.T) {
	cases := map[string]string{
		"Hello":                   "Re: Hello",
		"Re: Hello":               "Re: Hello",
		"RE: Re: re:Hello":        "Re: Hello",
		"AW: Re: Angebot":         "Re: Angebot",
		"Re[2]: Status":           "Re: Status",
		"RE : Réunion":            "Re: Réunion",
		"SV: Fwd: Plan":           "Re: Fwd: Plan",
		"":                        "Re:",
		"Regarding: the contract": "Re: Regarding: the contract",
	}
	for in, want := range cases {
		if got := ReplySubject(in); got != want {
			t.Errorf("ReplySubject(%q) = %q, want %q", in, got, want)
		}
	}
	fwd := map[string]string{
		"Hello":           "Fwd: Hello",
		"Fwd: Hello":      "Fwd: Hello",
		"WG: FW: Bericht": "Fwd: Bericht",
		"TR: Re: Devis":   "Fwd: Re: Devis",
		"Re: Hello":       "Fwd: Re: Hello",
	}
	for in, want := range fwd {
		if got := ForwardSubject(in); got != want {
			t.Errorf("ForwardSubject(%q) = %q, want %q", in, got, want)
		}
	}
}

func (h *harness) addMsg(id string, m mailapi.Message, html string, hdr textproto.MIMEHeader) {
	m.ID = id
	if m.ThreadID == "" {
		m.ThreadID = "thr_" + id
	}
	if m.MessageIDHeader == "" {
		m.MessageIDHeader = id + "@mail.test"
	}
	if m.Date == "" {
		m.Date = "2026-11-02T10:04:00.000Z"
	}
	if hdr == nil {
		hdr = textproto.MIMEHeader{}
	}
	h.core.AddMessage(user1, mailapi.Content{Message: m, HTML: html, Text: "plain " + id, Headers: hdr, MailboxEmail: h.mailboxEmail(m.MailboxID)})
}

func (h *harness) mailboxEmail(id string) string {
	e, _ := h.core.MailboxEmail(context.Background(), user1, id)
	return e
}

func (h *harness) prefill(mode, msgID string) mailapi.DraftInput {
	h.t.Helper()
	var in mailapi.DraftInput
	if c := h.do(user1, "POST", "/api/v1/compose/prefill", map[string]string{"mode": mode, "messageId": msgID}, &in); c != 200 {
		h.t.Fatalf("prefill %s %s: %d", mode, msgID, c)
	}
	return in
}

func emails(l []mailapi.Address) string {
	var s []string
	for _, a := range l {
		s = append(s, a.Email)
	}
	return strings.Join(s, ",")
}

func TestPrefillReply(t *testing.T) {
	h := newHarness(t)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Date", "Mon, 2 Nov 2026 11:04:00 +0100")
	h.addMsg("msg_1", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Name: "Carol Client", Email: "carol@client.test"},
		To:        []mailapi.Address{{Email: "alice@acme.test"}},
		Subject:   "AW: Re: Angebot",
	}, `<html><head><style>x{}</style></head><body><p>Can you send the <b>offer</b>?</p></body></html>`, hdr)

	in := h.prefill("reply", "msg_1")
	if in.Subject != "Re: Angebot" || emails(in.To) != "carol@client.test" || len(in.Cc) != 0 {
		t.Errorf("reply: subject=%q to=%v cc=%v", in.Subject, in.To, in.Cc)
	}
	if in.IdentityID == nil || *in.IdentityID != "idn_work" || in.InReplyToMessageID != "msg_1" || in.ReplyMode != "reply" {
		t.Errorf("reply meta: %+v", in)
	}
	for _, want := range []string{
		`On Mon, 2 Nov 2026 at 11:04, Carol Client &lt;carol@client.test&gt; wrote:`,
		`<blockquote type="cite"`,
		`<p>Can you send the <b>offer</b>?</p>`,
		`data-mc-signature="idn_work"><b>Alice Smith</b><br>ACME</div>`,
	} {
		if !strings.Contains(in.HTML, want) {
			t.Errorf("reply html missing %q:\n%s", want, in.HTML)
		}
	}
	if strings.Contains(in.HTML, "<style>") || strings.Contains(in.HTML, "<body") {
		t.Errorf("quoted html not reduced to the body:\n%s", in.HTML)
	}
	if strings.Index(in.HTML, "data-mc-signature") > strings.Index(in.HTML, "blockquote") {
		t.Error("signature should be above the quote")
	}
	if in.AttachmentIDs == nil || in.To == nil || in.Bcc == nil {
		t.Error("arrays must be non-nil")
	}

	// Reply-To aware.
	h.addMsg("msg_list", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Email: "carol@client.test"},
		ReplyTo:   []mailapi.Address{{Name: "Dev List", Email: "dev@lists.test"}},
		To:        []mailapi.Address{{Email: "dev@lists.test"}},
		Subject:   "Release",
	}, "", nil)
	if in := h.prefill("reply", "msg_list"); emails(in.To) != "dev@lists.test" {
		t.Errorf("reply-to: %v", in.To)
	}
	// Plain text original is escaped.
	if in := h.prefill("reply", "msg_list"); !strings.Contains(in.HTML, "plain msg_list") {
		t.Errorf("text quote: %s", in.HTML)
	}

	// Replying to our own sent message goes to its recipients from the same identity.
	h.addMsg("msg_own", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Email: "sales@acme.test"},
		To:        []mailapi.Address{{Email: "bob@partner.test"}},
		Subject:   "Offer",
	}, "<p>offer</p>", nil)
	in = h.prefill("reply", "msg_own")
	if emails(in.To) != "bob@partner.test" || *in.IdentityID != "idn_sales" {
		t.Errorf("own reply: to=%v ident=%v", in.To, *in.IdentityID)
	}

	// Unknown and foreign messages.
	if c := h.do(user2, "POST", "/api/v1/compose/prefill", map[string]string{"mode": "reply", "messageId": "msg_1"}, nil); c != 404 {
		t.Errorf("foreign prefill: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/compose/prefill", map[string]string{"mode": "bogus", "messageId": "msg_1"}, nil); c != 400 {
		t.Errorf("bad mode: %d", c)
	}
}

func TestPrefillReplyAllExcludesOwnAndDedupes(t *testing.T) {
	h := newHarness(t)
	h.addMsg("msg_all", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Name: "Carol", Email: "carol@client.test"},
		To: []mailapi.Address{
			{Email: "alice@acme.test"}, {Name: "Dave", Email: "dave@x.test"}, {Name: "Sales", Email: "SALES@acme.test"},
		},
		Cc: []mailapi.Address{
			{Email: "alice+news@acme.test"}, {Email: "Carol@Client.test"}, {Email: "erin@y.test"},
			{Email: "a.lice@gmail.com"}, {Email: "dave@x.test"},
		},
		Subject: "Planning",
	}, "<p>hi all</p>", nil)
	in := h.prefill("replyAll", "msg_all")
	if emails(in.To) != "carol@client.test,dave@x.test" || emails(in.Cc) != "erin@y.test" {
		t.Errorf("reply-all: to=%v cc=%v", emails(in.To), emails(in.Cc))
	}
	if *in.IdentityID != "idn_work" {
		t.Errorf("identity: %s", *in.IdentityID)
	}
}

func TestPrefillForward(t *testing.T) {
	h := newHarness(t)
	h.addMsg("msg_f", mailapi.Message{
		MailboxID:   "mbx_home",
		From:        mailapi.Address{Name: "Shop", Email: "orders@shop.test"},
		To:          []mailapi.Address{{Email: "alice+shopping@gmail.com"}},
		Subject:     "WG: Re: Your order",
		Attachments: []mailapi.Attachment{{ID: "att_inv", Filename: "invoice.pdf", ContentType: "application/pdf"}},
	}, "<p>Order <i>#42</i></p>", nil)
	in := h.prefill("forward", "msg_f")
	if in.Subject != "Fwd: Re: Your order" || len(in.To) != 0 || in.ForwardOfMessageID != "msg_f" || !in.IncludeOriginalAttachments {
		t.Errorf("forward: %+v", in)
	}
	if *in.IdentityID != "idn_home" { // plus-addressing
		t.Errorf("identity: %s", *in.IdentityID)
	}
	for _, want := range []string{"---------- Forwarded message ---------", "From: Shop &lt;orders@shop.test&gt;", "Subject: WG: Re: Your order", "<p>Order <i>#42</i></p>"} {
		if !strings.Contains(in.HTML, want) {
			t.Errorf("forward html missing %q:\n%s", want, in.HTML)
		}
	}
}

// The attribution line and the forward header follow the user's language and
// time zone, not the sender's (FEATURE-DEPTH bug 41).
func TestPrefillLocalised(t *testing.T) {
	h := newHarness(t)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Date", "Mon, 2 Nov 2026 11:04:00 +0100") // 10:04 UTC
	h.addMsg("msg_de", mailapi.Message{
		MailboxID: "mbx_work",
		From:      mailapi.Address{Name: "Carol Client", Email: "carol@client.test"},
		To:        []mailapi.Address{{Email: "alice@acme.test"}},
		Cc:        []mailapi.Address{{Email: "dan@client.test"}},
		Subject:   "Angebot",
	}, "<p>Hallo</p>", hdr)

	// "system": the browser's language and the device's zone.
	h.header = http.Header{"Accept-Language": {"de-DE,de;q=0.9,en;q=0.8"}, "X-Mc-Time-Zone": {"America/New_York"}}
	in := h.prefill("reply", "msg_de")
	if want := `Am Mo., 2. Nov. 2026 um 05:04 schrieb Carol Client &lt;carol@client.test&gt;:`; !strings.Contains(in.HTML, want) {
		t.Errorf("German reply missing %q:\n%s", want, in.HTML)
	}
	in = h.prefill("forward", "msg_de")
	for _, want := range []string{"---------- Weitergeleitete Nachricht ---------", "Von: Carol Client &lt;carol@client.test&gt;",
		"Datum: Mo., 2. Nov. 2026 um 05:04", "Betreff: Angebot", "An: alice@acme.test", "Cc: dan@client.test"} {
		if !strings.Contains(in.HTML, want) {
			t.Errorf("German forward missing %q:\n%s", want, in.HTML)
		}
	}

	// A US English device: US date style, 12-hour clock.
	h.header = http.Header{"Accept-Language": {"en-US"}, "X-Mc-Time-Zone": {"America/Los_Angeles"}}
	if in := h.prefill("reply", "msg_de"); !strings.Contains(in.HTML, "On Mon, Nov 2, 2026 at 2:04 AM, Carol Client") {
		t.Errorf("US reply:\n%s", in.HTML)
	}

	// The account's language wins over the device's; the 24-hour setting over the region.
	h.env.Settings.Set(user1, "language", "en")
	h.env.Settings.Set(user1, "timeFormat", "24h")
	h.header = http.Header{"Accept-Language": {"de-DE"}, "X-Mc-Time-Zone": {"Europe/Berlin"}}
	if in := h.prefill("reply", "msg_de"); !strings.Contains(in.HTML, "On Mon, 2 Nov 2026 at 11:04, Carol Client &lt;carol@client.test&gt; wrote:") {
		t.Errorf("English account:\n%s", in.HTML)
	}
	h.env.Settings.Set(user1, "language", "de")
	h.header = http.Header{"X-Mc-Time-Zone": {"Asia/Tokyo"}}
	if in := h.prefill("reply", "msg_de"); !strings.Contains(in.HTML, "Am Mo., 2. Nov. 2026 um 19:04 schrieb") {
		t.Errorf("German account, Tokyo:\n%s", in.HTML)
	}
	// A zone the Hub doesn't know is ignored: the date keeps its own zone.
	h.header = http.Header{"X-Mc-Time-Zone": {"Mars/Olympus"}}
	if in := h.prefill("reply", "msg_de"); !strings.Contains(in.HTML, "um 11:04 schrieb") {
		t.Errorf("unknown zone:\n%s", in.HTML)
	}
}

func TestSmartFrom(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	pickFor := func(m mailapi.Message, hdr textproto.MIMEHeader, recips ...mailapi.Address) string {
		id, err := PickIdentity(ctx, h.env.Deps.Store, h.core, user1, SmartFromInput{Original: &m, Headers: hdr, Recipients: recips})
		if err != nil || id == nil {
			t.Fatalf("pick: %v %v", id, err)
		}
		return id.ID
	}
	from := mailapi.Address{Email: "x@sender.test"}
	cases := []struct {
		name string
		msg  mailapi.Message
		hdr  textproto.MIMEHeader
		want string
	}{
		{"alias exact", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "Sales@ACME.test"}}}, nil, "idn_sales"},
		{"cc order", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "other@x.test"}}, Cc: []mailapi.Address{{Email: "alice@gmail.com"}}}, nil, "idn_home"},
		{"plus addressing", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "sales+leads@acme.test"}}}, nil, "idn_sales"},
		{"gmail dots", mailapi.Message{MailboxID: "mbx_home", From: from, To: []mailapi.Address{{Email: "A.Lice@googlemail.com"}}}, nil, "idn_home"},
		{"catch-all domain", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "info@acme.test"}}}, nil, "idn_work"},
		{"catch-all needs receiving mailbox", mailapi.Message{MailboxID: "mbx_home", From: from, To: []mailapi.Address{{Email: "info@acme.test"}}}, nil, "idn_home"},
		{"delivered-to header", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "list@lists.test"}}},
			textproto.MIMEHeader{"Delivered-To": {"sales@acme.test"}}, "idn_sales"},
		{"mailbox default", mailapi.Message{MailboxID: "mbx_work", From: from, To: []mailapi.Address{{Email: "list@lists.test"}}}, nil, "idn_work"},
	}
	for _, c := range cases {
		if got := pickFor(c.msg, c.hdr); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}

	// New mail: history beats defaults; domain history for non-public domains.
	suggest := func(body map[string]any) string {
		var out struct {
			IdentityID *string `json:"identityId"`
		}
		if c := h.do(user1, "POST", "/api/v1/compose/identity", body, &out); c != 200 || out.IdentityID == nil {
			t.Fatalf("suggest: %d %+v", c, out)
		}
		return *out.IdentityID
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "zed@partner.test"}}}); got != "idn_home" {
		t.Errorf("no history → first identity: %s", got)
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "zed@partner.test"}}, "mailboxId": "mbx_work"}); got != "idn_work" {
		t.Errorf("mailbox default: %s", got)
	}
	err := h.env.Deps.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := recordSentHistory(tx, user1, "idn_work", []mailapi.Address{{Email: "zed@partner.test"}}, t0); err != nil {
			return err
		}
		return recordSentHistory(tx, user1, "idn_sales", []mailapi.Address{{Email: "Zed@partner.test"}, {Email: "pal@gmail.com"}}, t0.Add(time.Hour))
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "zed@partner.test"}}, "mailboxId": "mbx_home"}); got != "idn_sales" {
		t.Errorf("history (most recent): %s", got)
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "newperson@partner.test"}}}); got != "idn_home" {
		t.Errorf("one mail to a domain is no habit: %s", got)
	}
	err = h.env.Deps.Store.Tx(ctx, func(tx *store.Tx) error {
		for i := range 2 {
			if err := recordSentHistory(tx, user1, "idn_sales", []mailapi.Address{{Email: "zed@partner.test"}}, t0.Add(time.Duration(i+2)*time.Hour)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "newperson@partner.test"}}}); got != "idn_sales" {
		t.Errorf("domain history: %s", got)
	}
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "stranger@gmail.com"}}}); got != "idn_home" {
		t.Errorf("public domain must not use domain history: %s", got)
	}
	// Removed identities are skipped.
	h.core.RemoveIdentity(user1, "idn_sales")
	if got := suggest(map[string]any{"to": []mailapi.Address{{Email: "zed@partner.test"}}}); got != "idn_work" {
		t.Errorf("deleted identity: %s", got)
	}
	// No identities → null.
	var out map[string]any
	h.do(user2, "POST", "/api/v1/compose/identity", map[string]any{"to": []mailapi.Address{}}, &out)
	if out["identityId"] != "idn_bob" {
		t.Errorf("bob: %v", out)
	}
}

func TestPrefillReplySignatureAndPlacement(t *testing.T) {
	h := newHarness(t)
	h.core.RemoveIdentity(user1, "idn_work")
	h.core.AddIdentity(user1, mailapi.Identity{ID: "idn_work", MailboxID: "mbx_work", Email: "alice@acme.test", Name: "Alice Smith", IsDefault: true, SortOrder: 2,
		Signatures:     []mailapi.Signature{{ID: "sig_long", Name: "Long", HTML: "<b>Alice Smith</b><br>ACME Inc."}, {ID: "sig_short", Name: "Short", HTML: "– A."}},
		SignatureNewID: "sig_long", SignatureReplyID: "sig_short", SignaturePlacement: mailapi.SignatureBelow})
	h.addMsg("msg_1", mailapi.Message{MailboxID: "mbx_work", From: mailapi.Address{Name: "Carol", Email: "carol@client.test"},
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Subject: "Angebot"}, `<p>Can you send the offer?</p>`, nil)
	d := h.prefill("reply", "msg_1")
	if strings.Contains(d.HTML, "ACME Inc.") || !strings.Contains(d.HTML, "– A.") {
		t.Errorf("reply signature not used:\n%s", d.HTML)
	}
	if strings.Index(d.HTML, "– A.") < strings.Index(d.HTML, "</blockquote>") {
		t.Errorf("signature not below the quote:\n%s", d.HTML)
	}
}
