package mail

import (
	"net/textproto"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

func authHeader(v string) func(*provider.Message) {
	return func(m *provider.Message) {
		m.Headers = textproto.MIMEHeader{"Authentication-Results": {v}}
	}
}

func TestRemoteImagesForEstablishedSenders(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	pass := authHeader(`mx.example.com; dkim=pass header.i=@amazon.de header.s=x; spf=pass smtp.mailfrom=bounces.amazon.de; dmarc=pass (p=QUARANTINE) header.from=amazon.de`)
	// amazon.de: verified, 4 messages over 10 days from different addresses.
	acct.Deliver("INBOX", msg("a1@x", "Order", addr("Amazon", "bestellbestaetigung@amazon.de"), now.Add(-10*24*time.Hour), pass))
	acct.Deliver("INBOX", msg("a2@x", "Shipped", addr("Amazon", "versandbestaetigung@amazon.de"), now.Add(-6*24*time.Hour), pass))
	acct.Deliver("INBOX", msg("a3@x", "Review", addr("Amazon", "customer-reviews@amazon.de"), now.Add(-2*24*time.Hour), pass))
	acct.Deliver("INBOX", msg("a4@x", "New", addr("Amazon", "order-update@amazon.de"), now.Add(-time.Hour), pass))
	// Same domain but no verification (forgeable).
	acct.Deliver("INBOX", msg("a5@x", "Unsigned", addr("Amazon", "order-update@amazon.de"), now.Add(-30*time.Minute)))
	// A verified newcomer: one message only.
	acct.Deliver("INBOX", msg("n1@x", "Hello", addr("New", "hi@newshop.example"), now.Add(-time.Hour),
		authHeader(`mx.example.com; dmarc=pass header.from=newshop.example`)))
	// Unknown person on Gmail, verified by Gmail, several messages.
	for i, d := range []time.Duration{240, 120, 1} {
		acct.Deliver("INBOX", msg("g"+string(rune('1'+i))+"@x", "Hi", addr("Stranger", "stranger123@gmail.com"), now.Add(-d*time.Hour),
			authHeader(`mx.example.com; dkim=pass header.i=@gmail.com; dmarc=pass header.from=gmail.com`)))
	}
	// A forged-looking authentication line added below the provider's (ignored).
	acct.Deliver("INBOX", msg("f1@x", "Forged", addr("Shop", "deals@amazon.de"), now.Add(-time.Hour), func(m *provider.Message) {
		m.Headers = textproto.MIMEHeader{"Authentication-Results": {`mx.example.com; dmarc=fail header.from=amazon.de`, `evil; dmarc=pass header.from=amazon.de`}}
	}))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)

	allowed := func(id string) bool {
		t.Helper()
		m := e.msgByHeader(userA, id)
		return e.s.remoteAllowed(e.ctx, userA, m, "")
	}
	for id, want := range map[string]bool{
		"a4@x": true,  // established and verified
		"a5@x": false, // not verified
		"n1@x": false, // verified but new
		"g3@x": false, // public mail service
		"f1@x": false, // provider says DMARC failed
	} {
		if got := allowed(id); got != want {
			t.Errorf("%s: allowed %v, want %v", id, got, want)
		}
	}

	// Spam never loads, even from an established sender.
	m := e.msgByHeader(userA, "a4@x")
	m.InSpam = true
	if e.s.remoteAllowed(e.ctx, userA, m, "") {
		t.Error("spam loaded images")
	}
	// Nor with a lookalike warning.
	m = e.msgByHeader(userA, "a4@x")
	m.Warnings = []mailapi.SecurityWarning{{Kind: phish.KindLookalikeDomain}}
	if e.s.remoteAllowed(e.ctx, userA, m, "") {
		t.Error("lookalike loaded images")
	}

	// Allowing the domain covers the newcomer's whole domain; gmail.com can't be allowed.
	resp, b := e.do("POST", "/api/v1/senders", userA, map[string]any{"email": "@newshop.example", "allowImages": true})
	if resp.StatusCode != 200 {
		t.Fatalf("allow domain: %d %s", resp.StatusCode, b)
	}
	if !allowed("n1@x") {
		t.Error("allowed domain still blocked")
	}
	if resp, _ := e.do("POST", "/api/v1/senders", userA, map[string]any{"email": "@gmail.com", "allowImages": true}); resp.StatusCode != 400 {
		t.Errorf("allowing gmail.com: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/v1/senders", userA, map[string]any{"email": "@newshop.example", "vip": true}); resp.StatusCode != 400 {
		t.Errorf("VIP for a domain: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/v1/senders", userA, map[string]any{"email": "@gmx.at", "allowImages": true}); resp.StatusCode != 400 {
		t.Errorf("allowing gmx.at: %d", resp.StatusCode)
	}
	// An entry for a public mail service saved before the Hub refused them is ignored.
	err := e.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_senders(user_id, email, id, allow_images, updated_at) VALUES (?, ?, ?, 1, ?)`,
			userA, "@gmail.com", "snd_legacy_gmail", store.FormatTime(now))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if allowed("g3@x") {
		t.Error("an old @gmail.com entry loaded a stranger's images")
	}
}

func TestAuthenticatedDomain(t *testing.T) {
	for _, tc := range []struct {
		v    string
		reg  string
		want bool
	}{
		{`mx.google.com; dkim=pass header.i=@amazon.de header.s=a; dmarc=pass (p=QUARANTINE) header.from=amazon.de`, "amazon.de", true},
		{`mx.microsoft.com 1; spf=pass smtp.mailfrom=gmail.com; dkim=pass (signature was verified) header.d=gmail.com;dmarc=pass action=none header.from=gmail.com`, "gmail.com", true},
		{`mx.google.com; dkim=pass header.i=@email.openai.com; dmarc=pass header.from=email.openai.com`, "openai.com", true},
		{`mx.google.com; dkim=pass header.i=@sendgrid.net; spf=pass; dmarc=none`, "shop.de", false},
		{`mx.google.com; dmarc=fail header.from=amazon.de`, "amazon.de", false},
	} {
		h := textproto.MIMEHeader{"Authentication-Results": {tc.v}}
		if got := phish.AuthenticatedDomain(h, tc.reg); got != tc.want {
			t.Errorf("%q for %s: %v", tc.v, tc.reg, got)
		}
	}
}

// Mail from one of the user's own addresses that lands in another mailbox's
// inbox is new mail there; in the sender's Sent folder it is not.
func TestNewMailBetweenOwnMailboxes(t *testing.T) {
	now := time.Now().UTC()
	inbox := &msgRow{Outgoing: true, InInbox: true}
	sent := &msgRow{Outgoing: true, InSent: true}
	if !isNewMail(inbox, now, now, now) {
		t.Error("a message from an own address in an inbox must count as new mail")
	}
	if isNewMail(sent, now, now, now) {
		t.Error("the copy in Sent is not new mail")
	}
	prefs := userPrefs{NotifyMode: "all"}
	if !notifyDecision(inbox, &threadRow{}, "", prefs, contactFlags{}, mailapi.RuleOutcome{}, now) {
		t.Error("inbox copy must notify")
	}
	if notifyDecision(sent, &threadRow{}, "", prefs, contactFlags{}, mailapi.RuleOutcome{}, now) {
		t.Error("sent copy must not notify")
	}
}

func TestSiteIconOnlyForCompanySites(t *testing.T) {
	for site, want := range map[string]bool{
		"amazon.de": true, "amazon.co.uk": true, "github.com": true,
		"gmail.com": false, "gmx.at": false, // public mail services
		"news.amazon.de": false, // not the registrable domain
		"localhost":      false, "127.0.0.1": false, "a.b/c": false, "": false, "evil.com?x=1": false,
	} {
		if got := validIconSite(site); got != want {
			t.Errorf("%q: %v, want %v", site, got, want)
		}
	}
	e := newTestEnv(t, imapAccount("me@example.com"))
	if resp, _ := e.do("GET", "/api/v1/proxy/site-icon?site=gmail.com", userA, nil); resp.StatusCode != 400 {
		t.Errorf("gmail.com: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/api/v1/proxy/site-icon?site=amazon.de", "", nil); resp.StatusCode != 401 {
		t.Errorf("without a session: %d", resp.StatusCode)
	}
}
