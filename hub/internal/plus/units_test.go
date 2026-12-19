package plus

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/httpx"
)

func TestWebhookSignature(t *testing.T) {
	body := []byte(`{"id":"evt_1"}`)
	now := time.Unix(1_800_000_000, 0)
	sig := signWebhook("secret", now.Unix(), body)
	if !verifyWebhook("secret", sig, body, now.Add(time.Minute)) {
		t.Fatal("valid signature rejected")
	}
	if verifyWebhook("secret", sig, body, now.Add(6*time.Minute)) {
		t.Fatal("stale signature accepted")
	}
	if verifyWebhook("other", sig, body, now) {
		t.Fatal("wrong secret accepted")
	}
	if verifyWebhook("secret", sig, []byte(`{"id":"evt_2"}`), now) {
		t.Fatal("tampered body accepted")
	}
	if verifyWebhook("secret", "", body, now) || verifyWebhook("secret", "t=abc,v1=00", body, now) {
		t.Fatal("garbage accepted")
	}
}

func TestCards(t *testing.T) {
	for _, n := range []string{cardOK, cardDeclined, cardInsufficient, cardFailsLater, "5555555555554444", "378282246310005"} {
		if !luhn(n) {
			t.Errorf("%s should pass Luhn", n)
		}
	}
	if luhn("4242424242424241") {
		t.Error("bad Luhn accepted")
	}
	for n, want := range map[string]string{cardOK: "visa", "5555555555554444": "mastercard", "2223003122003222": "mastercard", "378282246310005": "amex", "6011111111111117": "card"} {
		if got := cardBrand(n); got != want {
			t.Errorf("brand %s: %s, want %s", n, got, want)
		}
	}
	f := &fakeBilling{s: &Service{now: time.Now}}
	next := time.Now().Year() + 1
	cases := []struct {
		c    cardInput
		code string
	}{
		{cardInput{CardNumber: "4242 4242 4242 4242", ExpMonth: 1, ExpYear: next, CVC: "123"}, ""},
		{cardInput{CardNumber: "4242-4242-4242-4242", ExpMonth: 1, ExpYear: next % 100, CVC: "1234"}, ""},
		{cardInput{CardNumber: "4242424242424242", ExpMonth: 13, ExpYear: next, CVC: "123"}, "card_invalid"},
		{cardInput{CardNumber: "4242424242424242", ExpMonth: 1, ExpYear: 2001, CVC: "123"}, "card_invalid"},
		{cardInput{CardNumber: "4242424242424242", ExpMonth: 1, ExpYear: next, CVC: "12"}, "card_invalid"},
		{cardInput{CardNumber: "42424242x4242424", ExpMonth: 1, ExpYear: next, CVC: "123"}, "card_invalid"},
		{cardInput{CardNumber: cardDeclined, ExpMonth: 1, ExpYear: next, CVC: "123"}, "card_declined"},
		{cardInput{CardNumber: cardInsufficient, ExpMonth: 1, ExpYear: next, CVC: "123"}, "insufficient_funds"},
	}
	for _, c := range cases {
		_, err := f.checkCard(&c.c)
		if got := errCode(err); got != c.code {
			t.Errorf("%+v: %q, want %q", c.c, got, c.code)
		}
	}
}

func errCode(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestPrices(t *testing.T) {
	if s, d, tot := price("plus", "month", ""); s != 400 || d != 0 || tot != 400 {
		t.Fatal(s, d, tot)
	}
	if s, d, tot := price("family", "year", "BETA"); s != 8000 || d != 8000 || tot != 0 {
		t.Fatal(s, d, tot)
	}
	f := &fakeBilling{}
	x := &fakeSub{ID: "fsub_1", Plan: "plus", Period: "month"}
	inv := f.invoice(x, time.Now(), time.Now(), "paid")
	if inv.Total != 400 || inv.Tax != 64 { // 19 % included: 400 - 336
		t.Fatalf("invoice: %+v", inv)
	}
}

func TestEmailTemplates(t *testing.T) {
	s := &Service{cfg: &Config{FromNoReply: "no-reply@posternmail.app", FromBilling: "billing@posternmail.app", ReplyTo: "plus@posternmail.app"}}
	data := map[string]string{"Code": "123456", "Link": "https://plus.posternmail.app/x", "Name": "Alex", "Email": "a@example.com",
		"Date": "2027-01-18T10:00:00.000Z", "Plan": "Postern+", "Period": "year", "Number": "PP-2027-000001", "Amount": "€4.00", "Reason": "test"}
	for kind, langs := range mailTexts {
		if _, ok := langs["de"]; !ok {
			t.Errorf("%s has no German text", kind)
		}
		for _, lang := range []string{"en", "de"} {
			m, err := s.render("a@example.com", lang, kind, data)
			if err != nil {
				t.Fatalf("%s/%s: %v", kind, lang, err)
			}
			for _, part := range []string{m.Subject, m.Text, m.HTML} {
				if strings.Contains(part, "{{") || strings.Contains(part, "<no value>") || strings.Contains(part, "[[") {
					t.Errorf("%s/%s: unfilled template: %q", kind, lang, part)
				}
			}
			if billingKinds[kind] != (m.From == "billing@posternmail.app") {
				t.Errorf("%s: from %s", kind, m.From)
			}
			if m.ReplyTo != "plus@posternmail.app" {
				t.Errorf("%s: reply-to %s", kind, m.ReplyTo)
			}
			if strings.Contains(m.Text, "2027-01-18T") {
				t.Errorf("%s/%s: raw date", kind, lang)
			}
		}
	}
	m, _ := s.render("a@example.com", "de", "subscribed", data)
	if !strings.Contains(m.Text, "18.01.2027") || !strings.Contains(m.Text, "jährlich") {
		t.Errorf("German date and period: %s", m.Text)
	}
	m, _ = s.render("a@example.com", "en", "signup_code", data)
	if !strings.Contains(m.HTML, "123456") || !strings.Contains(m.HTML, `href="https://plus.posternmail.app/x"`) {
		t.Errorf("html: %s", m.HTML)
	}
	m, _ = s.render("a@example.com", "en", "welcome", map[string]string{"Name": "<script>", "Link": "https://x"})
	if strings.Contains(m.HTML, "<script>") {
		t.Error("the name isn't escaped in HTML")
	}
	mime, err := buildMIME(m, time.Now())
	if err != nil || !bytes.Contains(mime, []byte("multipart/alternative")) || !bytes.Contains(mime, []byte("Reply-To: plus@posternmail.app")) {
		t.Errorf("mime: %v\n%s", err, mime)
	}
}

func TestInvoicePDF(t *testing.T) {
	s := &Service{cfg: &Config{Billing: "fake"}}
	i := &Invoice{Number: "PP-2027-000001", IssuedAt: "2027-01-18T10:00:00Z", PeriodStart: "2027-01-18T10:00:00Z", PeriodEnd: "2027-02-18T10:00:00Z",
		Description: "Postern+ Family (monthly)", Subtotal: 800, Discount: 800, Total: 0, Currency: "EUR", Status: "paid", billName: "Jürgen (Test)", billEmail: "j@example.com"}
	pdf := invoicePDF(s.invoiceView(i, "de"))
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	if !bytes.Contains(pdf, []byte("J\xfcrgen \\(Test\\)")) || !bytes.Contains(pdf, []byte("0,00 \x80")) {
		t.Fatalf("text encoding: %q", pdf)
	}
	if !bytes.Contains(pdf, []byte("Testrechnung")) {
		t.Fatal("the test note is missing")
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(2, time.Minute)
	now := time.Now()
	if l.take("a", now) != 0 || l.take("a", now) != 0 {
		t.Fatal("burst refused")
	}
	if l.take("a", now) == 0 {
		t.Fatal("third take allowed")
	}
	if l.take("b", now) != 0 {
		t.Fatal("keys aren't separate")
	}
	if l.take("a", now.Add(61*time.Second)) != 0 {
		t.Fatal("no refill")
	}
}

func TestConfigChecks(t *testing.T) {
	base := func() *Config {
		return &Config{Env: "production", URL: "https://plus.example.com", DataDir: t.TempDir(), Provisioner: "systemd", Mailer: "cloudflare",
			CFAccountID: "a", CFToken: "t", Billing: "fake"}
	}
	if err := base().finalize(); err != nil {
		t.Fatal(err)
	}
	for name, mod := range map[string]func(*Config){
		"http in production":  func(c *Config) { c.URL = "http://plus.example.com" },
		"log mailer in prod":  func(c *Config) { c.Mailer = "log" },
		"cloudflare no token": func(c *Config) { c.CFToken = "" },
		"smtp no host":        func(c *Config) { c.Mailer = "smtp" },
		"unknown provisioner": func(c *Config) { c.Provisioner = "docker" },
		"half turnstile":      func(c *Config) { c.TurnstileSiteKey = "x" },
		"unknown env":         func(c *Config) { c.Env = "prod" },
	} {
		c := base()
		mod(c)
		if c.finalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestLifecycle: OIDC edge cases, the trial ending, read-only ending,
// suspension, in-app deletion and Caddy's on-demand TLS check.
func TestLifecycle(t *testing.T) {
	if hubBin == "" {
		t.Skip("POSTERN_PLUS_SKIP_FLOW is set")
	}
	cfg := testConfig(t, freePort(t))
	e := startEnv(t, cfg)
	b := newBrowser(t)
	e.signup(b, "sam@example.com", "Sam", "")
	e.want(e.api(b, "POST", "/api/hub", map[string]string{"plan": "plus", "period": "month"}), 202, "hub")
	sess := e.waitHub(b)
	hubID := sess.Hub.ID
	ek := e.setupEncryption(b, sess.Hub.HubUserID)
	e.unlock(b, ek.dek)

	// OIDC: only the Hub's own callback, PKCE required, prompt=none without a session.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cb := sess.Hub.URL + "/api/v1/auth/oidc/callback"
	authz := func(c *http.Client, q url.Values) *http.Response {
		res, err := c.Get(e.base + "/oauth/authorize?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	good := url.Values{"client_id": {hubID}, "redirect_uri": {cb}, "response_type": {"code"}, "scope": {"openid email"}, "state": {"s"},
		"code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}}
	if res := authz(noFollow, good); res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "/signin?next=") {
		t.Fatalf("no session: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	q := url.Values{}
	for k, v := range good {
		q[k] = v
	}
	q.Set("prompt", "none")
	if res := authz(noFollow, q); !strings.Contains(res.Header.Get("Location"), "error=login_required") {
		t.Fatalf("prompt=none: %s", res.Header.Get("Location"))
	}
	q.Del("prompt")
	q.Set("redirect_uri", "https://evil.example/cb")
	if res := authz(noFollow, q); res.StatusCode != 400 {
		t.Fatalf("foreign redirect_uri: %d", res.StatusCode)
	}
	q.Set("redirect_uri", cb)
	q.Del("code_challenge")
	if res := authz(noFollow, q); !strings.Contains(res.Header.Get("Location"), "error=invalid_request") {
		t.Fatalf("no PKCE: %s", res.Header.Get("Location"))
	}
	res, _ := http.PostForm(e.base+"/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {hubID}, "client_secret": {"wrong"}, "code": {"x"}})
	if res.StatusCode != 401 {
		t.Fatalf("token with a wrong secret: %d", res.StatusCode)
	}
	res.Body.Close()

	// Caddy's ask endpoint.
	for domain, want := range map[string]int{hubID + ".hub.example.test": 200, "aaaaaaaaaa.hub.example.test": 404, hubID + ".evil.test": 404} {
		res, _ := http.Get(e.base + "/internal/caddy/ask?domain=" + domain)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("ask %s: %d, want %d", domain, res.StatusCode, want)
		}
	}

	// Suspension: sign-in blocked, the Hub stops; resuming starts it again.
	ops := newBrowser(t)
	e.signup(ops, "op@example.com", "Op", "")
	if err := e.s.SetOperator(context.Background(), "op@example.com", true); err != nil {
		t.Fatal(err)
	}
	e.want(e.api(ops, "POST", "/api/ops/customers/"+sess.Account.ID+"/suspend", map[string]string{"reason": "testing"}), 200, "suspend")
	e.want(e.api(b, "GET", "/api/session", nil), 401, "suspended session")
	r := e.api(newBrowser(t), "POST", "/api/signin", map[string]string{"email": "sam@example.com", "password": "correct horse battery"})
	if r.code != 403 || r.errCode() != "suspended" {
		t.Fatalf("suspended sign-in: %d %s", r.code, r.body)
	}
	if h := mustHub(t, e, hubID); h.Status != "stopped" {
		t.Fatalf("suspended hub: %s", h.Status)
	}
	e.waitMail("sam@example.com", "suspended")
	e.want(e.api(ops, "POST", "/api/ops/customers/"+sess.Account.ID+"/resume", nil), 200, "resume")
	if h := mustHub(t, e, hubID); h.Status != "running" {
		t.Fatalf("resumed hub: %s", h.Status)
	}
	b = newBrowser(t)
	e.want(e.api(b, "POST", "/api/signin", map[string]string{"email": "sam@example.com", "password": "correct horse battery"}), 200, "sign-in again")
	e.unlock(b, ek.dek)

	// The trial ends: read-only, then the Hub is deleted; Sam keeps the account.
	e.want(e.api(ops, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": sess.Subscription.ID, "event": "trial_end"}), 200, "trial end")
	if s := e.sub(b); s.Status != "read_only" {
		t.Fatalf("after the trial: %+v", s)
	}
	e.waitMail("sam@example.com", "trial_ended")
	e.want(e.api(ops, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": sess.Subscription.ID, "event": "read_only_end"}), 200, "read-only end")
	waitFor(t, "the Hub to be deleted", func() bool { return mustHub(t, e, hubID).Status == "deleted" })
	e.waitMail("sam@example.com", "hub_deleted")
	r = e.api(b, "GET", "/api/session", nil)
	var after SessionJSON
	r.decode(t, &after)
	if after.Hub != nil || len(after.Needs) == 0 || after.Needs[0] != "plan" {
		t.Fatalf("after deletion: %s", r.body)
	}
	if res, _ := http.Get(e.base + "/internal/caddy/ask?domain=" + hubID + ".hub.example.test"); res.StatusCode != 404 {
		t.Fatalf("ask for a deleted hub: %d", res.StatusCode)
	}

	// Starting again makes a new Hub; deleting the account from the app works.
	e.want(e.api(b, "POST", "/api/hub", map[string]string{"plan": "plus", "period": "year"}), 202, "new hub")
	sess = e.waitHub(b)
	secret, _ := e.s.hubSecret(mustHub(t, e, sess.Hub.ID))
	req, _ := http.NewRequest("POST", e.base+"/internal/v1/hubs/"+sess.Hub.ID+"/delete-account", strings.NewReader(`{"hubUserId":"`+sess.Hub.HubUserID+`"}`))
	req.Header.Set("Authorization", "Bearer wrong")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 401 {
		t.Fatalf("delete-account with a wrong secret: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("POST", e.base+"/internal/v1/hubs/"+sess.Hub.ID+"/delete-account", strings.NewReader(`{"hubUserId":"`+sess.Hub.HubUserID+`"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 202 {
		t.Fatalf("delete-account from the app: %v %d", err, res.StatusCode)
	}
	e.waitMail("sam@example.com", "account_deleted")
	e.want(e.api(b, "GET", "/api/session", nil), 401, "session after in-app deletion")
	waitFor(t, "the second Hub to be deleted", func() bool { return mustHub(t, e, sess.Hub.ID).Status == "deleted" })
}
