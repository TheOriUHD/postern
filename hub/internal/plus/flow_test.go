package plus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"postern/hub/internal/hostedauth"
	"postern/hub/internal/platform"
	"postern/hub/internal/zakeys"
)

// The whole Postern+ flow against real Hub processes (local provisioner):
// sign-up → Hub → encryption password → unlock → OIDC sign-in on the Hub →
// app sign-in through the browser → checkout → renewals → family → export →
// failed payments → read-only → account deletion.

var hubBin string

func TestMain(m *testing.M) {
	code := func() int {
		if os.Getenv("POSTERN_PLUS_SKIP_FLOW") == "" {
			dir, err := os.MkdirTemp("", "plus-hub-bin-")
			if err != nil {
				panic(err)
			}
			defer os.RemoveAll(dir)
			hubBin = filepath.Join(dir, "postern-hub")
			cmd := exec.Command("go", "build", "-o", hubBin, "postern/hub/cmd/hub")
			cmd.Env = append(os.Environ(), "GOWORK=off")
			if out, err := cmd.CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "building the Hub failed: %v\n%s", err, out)
				return 1
			}
		}
		return m.Run()
	}()
	os.Exit(code)
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type tenv struct {
	t    *testing.T
	s    *Service
	mail *LogMailer
	base string
}

func testConfig(t *testing.T, port int) *Config {
	dir := t.TempDir()
	cfg := &Config{
		Env: "development", Listen: fmt.Sprintf("127.0.0.1:%d", port), URL: fmt.Sprintf("http://localhost:%d", port),
		DataDir: filepath.Join(dir, "plus"), LogLevel: "warn", HubDomain: "hub.example.test", SiteURL: "https://posternmail.app",
		Provisioner: "local", HubBin: hubBin, HubsDir: filepath.Join(dir, "hubs"), LocalPorts: [2]int{port + 1, port + 40},
		LocalHost: "127.0.0.1", HubRelayURL: "", Mailer: "log", FromNoReply: "no-reply@posternmail.app", FromBilling: "billing@posternmail.app",
		ReplyTo: "plus@posternmail.app", Billing: "fake", BetaCodes: []string{"TEST-CODE"}, Downloads: map[string]string{}, Legal: map[string]string{},
		GoogleClientID: "test-google-client", GoogleSecret: "test-google-secret",
	}
	if err := cfg.finalize(); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func startEnv(t *testing.T, cfg *Config) *tenv {
	t.Helper()
	mail := NewLogMailer(nil)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	s, err := New(context.Background(), cfg, Options{Mailer: mail, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		_ = s.Close()
	})
	e := &tenv{t: t, s: s, mail: mail, base: cfg.URL}
	for i := 0; i < 100; i++ {
		if resp, err := http.Get(cfg.URL + "/healthz"); err == nil {
			resp.Body.Close()
			return e
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the service didn't start")
	return nil
}

// browser is a cookie-keeping client.
type browser struct {
	t *testing.T
	c *http.Client
}

func newBrowser(t *testing.T) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, c: &http.Client{Jar: jar, Timeout: 60 * time.Second}}
}

type resp struct {
	code int
	body []byte
	hdr  http.Header
}

func (r resp) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
}

func (r resp) errCode() string {
	var e struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(r.body, &e)
	return e.Error.Code
}

func (b *browser) do(method, u string, body any, hdr map[string]string) resp {
	b.t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		b.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, u, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return resp{code: res.StatusCode, body: data, hdr: res.Header}
}

func (e *tenv) api(b *browser, method, path string, body any) resp {
	e.t.Helper()
	return b.do(method, e.base+path, body, map[string]string{"X-Postern-Plus": "1"})
}

func (e *tenv) want(r resp, code int, what string) {
	e.t.Helper()
	if r.code != code {
		e.t.Fatalf("%s: %d %s (want %d)", what, r.code, r.body, code)
	}
}

// code waits for an email of that kind to that address and returns it.
func (e *tenv) waitMail(to, kind string) Message {
	e.t.Helper()
	for i := 0; i < 200; i++ {
		sent := e.mail.Sent()
		for j := len(sent) - 1; j >= 0; j-- {
			if sent[j].To == to && sent[j].Kind == kind {
				return sent[j]
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	e.t.Fatalf("no %s email to %s", kind, to)
	return Message{}
}

func codeIn(m Message) string {
	for _, f := range strings.Fields(m.Text) {
		if len(f) == 6 && strings.Trim(f, "0123456789") == "" {
			return f
		}
	}
	return ""
}

func (e *tenv) signup(b *browser, email, name, invite string) SessionJSON {
	e.t.Helper()
	body := map[string]any{"email": email, "lang": "en"}
	if invite != "" {
		body["inviteToken"] = invite
	} else {
		body["betaCode"] = "TEST-CODE"
	}
	r := e.api(b, "POST", "/api/signup/start", body)
	e.want(r, 200, "signup start")
	var st struct{ SignupID string }
	r.decode(e.t, &st)
	code := codeIn(e.waitMail(email, "signup_code"))
	r = e.api(b, "POST", "/api/signup/verify", map[string]string{"signupId": st.SignupID, "code": "000000"})
	if code != "000000" {
		e.want(r, 400, "wrong code")
	}
	r = e.api(b, "POST", "/api/signup/verify", map[string]string{"signupId": st.SignupID, "code": code})
	e.want(r, 200, "signup verify")
	var v struct{ SignupToken string }
	r.decode(e.t, &v)
	r = e.api(b, "POST", "/api/signup/complete", map[string]string{"signupToken": v.SignupToken, "name": name, "password": "short"})
	e.want(r, 400, "weak password")
	r = e.api(b, "POST", "/api/signup/complete", map[string]string{"signupToken": v.SignupToken, "name": name, "password": "correct horse battery"})
	e.want(r, 200, "signup complete")
	var sess SessionJSON
	r.decode(e.t, &sess)
	return sess
}

func (e *tenv) waitHub(b *browser) SessionJSON {
	e.t.Helper()
	var sess SessionJSON
	for i := 0; i < 600; i++ {
		r := e.api(b, "GET", "/api/session", nil)
		e.want(r, 200, "session")
		sess = SessionJSON{}
		r.decode(e.t, &sess)
		if sess.Hub != nil && sess.Hub.Status == "running" && sess.Hub.HubUserID != "" {
			return sess
		}
		if sess.Hub != nil && sess.Hub.Status == "failed" {
			h, _ := e.s.getHub(context.Background(), sess.Hub.ID)
			e.t.Fatalf("provisioning failed: %s", h.Error.String)
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.t.Fatalf("the Hub didn't start: %+v", sess.Hub)
	return sess
}

type encKeys struct {
	keys zakeys.Keys
	k    []byte
	rec  []byte
	dek  []byte
}

func (e *tenv) setupEncryption(b *browser, hubUserID string) encKeys {
	e.t.Helper()
	prm := zakeys.Params{Salt: zakeys.Random(16), T: zakeys.MinT, M: zakeys.MinM, P: 1}
	ek := encKeys{keys: zakeys.Derive("my encryption password", prm), k: zakeys.Random(32), rec: zakeys.Random(32), dek: zakeys.Random(32)}
	b64 := base64.StdEncoding.EncodeToString
	body := map[string]any{
		"authKey":          ek.keys.AuthKey,
		"kdf":              platform.KDF{Kdf: "argon2id", Salt: b64(prm.Salt), T: int(prm.T), M: int(prm.M), P: int(prm.P)},
		"wrappedK":         b64(zakeys.Seal(ek.keys.PwKey, ek.k, zakeys.AADAccountKey(hubUserID))),
		"wrappedKRecovery": b64(zakeys.Seal(ek.rec, ek.k, zakeys.AADAccountKeyRecovery(hubUserID))),
		"recoveryAuth":     zakeys.RecoveryAuth(ek.rec),
		"wrappedDek":       b64(zakeys.Seal(ek.k, ek.dek, zakeys.AADDataKey(hubUserID))),
		"kcv":              b64(zakeys.KCV(ek.dek)),
	}
	e.want(e.api(b, "POST", "/api/encryption/setup", body), 200, "encryption setup")
	e.want(e.api(b, "POST", "/api/encryption/setup", body), 409, "encryption setup twice")
	return ek
}

func (e *tenv) unlock(b *browser, dek []byte) {
	e.t.Helper()
	r := e.api(b, "GET", "/api/encryption/unlock-key", nil)
	e.want(r, 200, "unlock key")
	var k struct{ PublicKey string }
	r.decode(e.t, &k)
	raw, _ := base64.StdEncoding.DecodeString(k.PublicKey)
	pub, err := zakeys.ParsePublicKey(raw)
	if err != nil {
		e.t.Fatal(err)
	}
	box, _ := zakeys.SealTo(pub, dek, hostedauth.UnlockPurpose)
	e.want(e.api(b, "POST", "/api/encryption/unlock", map[string]string{"sealedKey": base64.StdEncoding.EncodeToString(box)}), 200, "unlock")
}

func (e *tenv) hubCall(b *browser, hubURL, method, path string, body any) resp {
	e.t.Helper()
	return b.do(method, hubURL+path, body, map[string]string{"X-MC-Client": "web"})
}

func (e *tenv) sub(b *browser) SubscriptionJSON {
	e.t.Helper()
	r := e.api(b, "GET", "/api/subscription", nil)
	e.want(r, 200, "subscription")
	var s SubscriptionJSON
	r.decode(e.t, &s)
	return s
}

func (e *tenv) pay(b *browser, checkoutURL string, card map[string]any) resp {
	e.t.Helper()
	id := strings.TrimPrefix(checkoutURL, "/checkout/")
	r := e.api(b, "GET", "/api/checkout/"+id, nil)
	e.want(r, 200, "checkout")
	return e.api(b, "POST", "/api/checkout/"+id+"/pay", card)
}

func card(n string) map[string]any {
	return map[string]any{"cardNumber": n, "expMonth": 12, "expYear": time.Now().Year() + 3, "cvc": "123", "name": "Olive Owner"}
}

func TestPlusFlow(t *testing.T) {
	if hubBin == "" {
		t.Skip("POSTERN_PLUS_SKIP_FLOW is set")
	}
	port := freePort(t)
	cfg := testConfig(t, port)
	e := startEnv(t, cfg)
	owner := newBrowser(t)

	// Config and sign-up.
	r := e.api(owner, "GET", "/api/config", nil)
	e.want(r, 200, "config")
	e.want(e.api(owner, "GET", "/api/session", nil), 401, "session before sign-in")
	e.want(owner.do("POST", e.base+"/api/signup/start", map[string]string{"email": "x@example.com"}, nil), 403, "csrf header missing")
	sess := e.signup(owner, "olive@example.com", "Olive", "")
	if len(sess.Needs) != 1 || sess.Needs[0] != "plan" || !sess.Recommend2FA {
		t.Fatalf("after sign-up: %+v", sess)
	}
	e.waitMail("olive@example.com", "welcome")
	// The same address again: the "you have an account" mail, the same answer.
	other := newBrowser(t)
	e.want(e.api(other, "POST", "/api/signup/start", map[string]string{"email": "olive@example.com", "betaCode": "test-code"}), 200, "signup again")
	e.waitMail("olive@example.com", "account_exists")

	// A plan starts the trial and the Hub.
	r = e.api(owner, "POST", "/api/hub", map[string]string{"plan": "family", "period": "month"})
	e.want(r, 202, "create hub")
	sess = e.waitHub(owner)
	hubURL := sess.Hub.URL
	if sess.Subscription == nil || sess.Subscription.Status != "trial" || sess.Subscription.TrialEndsAt == nil {
		t.Fatalf("subscription: %+v", sess.Subscription)
	}
	e.want(e.api(owner, "POST", "/api/hub", map[string]string{"plan": "plus", "period": "month"}), 409, "second hub")

	// Encryption password and unlock.
	ek := e.setupEncryption(owner, sess.Hub.HubUserID)
	e.unlock(owner, ek.dek)
	r = e.api(owner, "GET", "/api/encryption", nil)
	e.want(r, 200, "encryption")
	var enc struct {
		Set, Locked bool
		HubUserID   string
	}
	r.decode(t, &enc)
	if !enc.Set || enc.Locked || enc.HubUserID != sess.Hub.HubUserID {
		t.Fatalf("encryption state: %+v", enc)
	}

	// The web app: OIDC through the service (the portal session signs in).
	r = e.api(owner, "GET", "/api/app/webapp", nil)
	e.want(r, 200, "webapp url")
	var wa struct{ URL string }
	r.decode(t, &wa)
	r = owner.do("GET", wa.URL, nil, nil)
	if r.code >= 500 {
		t.Fatalf("oidc sign-in: %d %s", r.code, r.body)
	}
	r = e.hubCall(owner, hubURL, "GET", "/api/v1/plus", nil)
	e.want(r, 200, "hub /plus after OIDC")
	var pi platform.PlusInfo
	r.decode(t, &pi)
	if !pi.Hosted || pi.Role != "owner" || pi.Status != "trial" || pi.Plan != "family" {
		t.Fatalf("plus info: %+v", pi)
	}

	// App sign-in through the browser ends at the Hub's app-login page.
	verifier := token(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	dev := zakeys.NewDeviceKey()
	r = e.api(owner, "POST", "/api/app/connect", map[string]string{"client": "ios", "device": "Olive's iPhone", "redirectUri": "postern://plus-callback",
		"codeChallenge": challenge, "publicKey": base64.StdEncoding.EncodeToString(dev.PublicKey().Bytes()), "state": "st4te"})
	e.want(r, 200, "app connect")
	var ac struct{ URL string }
	r.decode(t, &ac)
	noFollow := &http.Client{Jar: owner.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	loc := ac.URL
	var landed string
	for i := 0; i < 6 && loc != ""; i++ {
		res, err := noFollow.Get(loc)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		next := res.Header.Get("Location")
		if next == "" {
			break
		}
		u, _ := url.Parse(loc)
		nu, _ := u.Parse(next)
		loc = nu.String()
		if strings.Contains(loc, "/app-login?") {
			landed = loc
			break
		}
	}
	if landed == "" {
		t.Fatalf("app connect didn't reach /app-login (last %s)", loc)
	}
	lu, _ := url.Parse(landed)
	q := lu.Query()
	if q.Get("client") != "ios" || q.Get("code_challenge") != challenge || q.Get("device_key") == "" || q.Get("redirect_uri") != "postern://plus-callback" {
		t.Fatalf("app-login query: %v", q)
	}
	r = e.hubCall(owner, hubURL, "POST", "/api/v1/auth/app-code", map[string]string{"redirectUri": q.Get("redirect_uri"), "state": q.Get("state"),
		"codeChallenge": challenge, "codeChallengeMethod": "S256", "client": "ios", "deviceName": q.Get("device_name"), "password": ek.keys.AuthKey})
	e.want(r, 200, "app code")
	var tk struct{ Ticket, Action string }
	r.decode(t, &tk)
	req, _ := http.NewRequest("POST", hubURL+tk.Action, strings.NewReader(url.Values{"ticket": {tk.Ticket}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-MC-Client", "web")
	res, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cb, _ := url.Parse(res.Header.Get("Location"))
	if cb.Scheme != "postern" || cb.Query().Get("code") == "" || cb.Query().Get("state") != "st4te" || cb.Query().Get("hub") != hubURL {
		t.Fatalf("app callback: %s", res.Header.Get("Location"))
	}

	// The central Google redirect goes to the Hub with the same query.
	secret, _ := e.s.hubSecret(mustHub(t, e, sess.Hub.ID))
	state := hostedauth.OAuthState(sess.Hub.ID, secret)
	res, err = noFollow.Get(e.base + "/oauth/google/callback?code=abc&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if want := hubURL + "/api/v1/oauth/callback/google?code=abc&state=" + url.QueryEscape(state); res.Header.Get("Location") != want {
		t.Fatalf("google relay: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = noFollow.Get(e.base + "/oauth/google/callback?code=abc&state=" + sess.Hub.ID + ".forged.mac")
	if res.StatusCode != 400 {
		t.Fatalf("forged state: %d", res.StatusCode)
	}

	// Checkout during the trial: the card is saved, the first charge is at the trial's end.
	r = e.api(owner, "POST", "/api/subscription/checkout", map[string]string{"plan": "family", "period": "month"})
	e.want(r, 200, "checkout")
	var co struct{ URL string }
	r.decode(t, &co)
	e.want(e.pay(owner, co.URL, card("4242424242424241")), 402, "invalid card number")
	r = e.pay(owner, co.URL, card(cardDeclined))
	if r.code != 402 || r.errCode() != "card_declined" {
		t.Fatalf("declined: %d %s", r.code, r.body)
	}
	r = e.pay(owner, co.URL, card(cardInsufficient))
	if r.code != 402 || r.errCode() != "insufficient_funds" {
		t.Fatalf("insufficient: %d %s", r.code, r.body)
	}
	e.want(e.pay(owner, co.URL, card(cardOK)), 200, "pay")
	e.want(e.pay(owner, co.URL, card(cardOK)), 410, "pay twice")
	s := e.sub(owner)
	if s.Status != "active" || s.PaymentMethod == nil || s.PaymentMethod.Last4 != "4242" || s.NextCharge == nil || s.NextCharge.Amount != 800 {
		t.Fatalf("after checkout: %+v", s)
	}
	e.waitMail("olive@example.com", "subscribed")
	// The renewal at the trial's end charges the card.
	e.want(e.api(owner, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": s.ID, "event": "renewal"}), 403, "dev clock without operator")
	if err := e.s.SetOperator(context.Background(), "olive@example.com", true); err != nil {
		t.Fatal(err)
	}
	e.want(e.api(owner, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": s.ID, "event": "renewal"}), 200, "renewal")
	r = e.api(owner, "GET", "/api/billing/invoices", nil)
	var invs []Invoice
	r.decode(t, &invs)
	if len(invs) != 1 || invs[0].Status != "paid" || invs[0].Total != 800 || !strings.HasPrefix(invs[0].Number, "PP-") {
		t.Fatalf("invoices: %s", r.body)
	}
	e.waitMail("olive@example.com", "invoice")
	r = e.api(owner, "GET", invs[0].PDFURL, nil)
	if r.code != 200 || !bytes.HasPrefix(r.body, []byte("%PDF-1.4")) || !bytes.Contains(r.body, []byte("%%EOF")) {
		t.Fatalf("pdf: %d %q", r.code, r.body[:min(len(r.body), 40)])
	}
	r = e.api(owner, "GET", invs[0].HTMLURL, nil)
	if r.code != 200 || !bytes.Contains(r.body, []byte(invs[0].Number)) {
		t.Fatalf("invoice html: %d", r.code)
	}

	// Family: invite, a new account joins through the invite.
	r = e.api(owner, "POST", "/api/family/invites", map[string]string{"email": "kim@example.com"})
	e.want(r, 201, "invite")
	link := e.waitMail("kim@example.com", "family_invite")
	inviteTok := ""
	for _, f := range strings.Fields(link.Text) {
		if i := strings.Index(f, "token="); i >= 0 {
			inviteTok = f[i+len("token="):]
		}
	}
	r = e.api(newBrowser(t), "GET", "/api/family/invite?token="+url.QueryEscape(inviteTok), nil)
	var info struct {
		Valid     bool
		OwnerName string
	}
	r.decode(t, &info)
	if !info.Valid || info.OwnerName != "Olive" {
		t.Fatalf("invite info: %s", r.body)
	}
	kim := newBrowser(t)
	ks := e.signup(kim, "kim@example.com", "Kim", inviteTok)
	if ks.Hub == nil || ks.Hub.Role != "member" || ks.Hub.HubUserID == "" || ks.Hub.ID != sess.Hub.ID {
		t.Fatalf("member session: %+v", ks.Hub)
	}
	e.waitMail("olive@example.com", "family_joined")
	e.want(e.api(kim, "POST", "/api/subscription/checkout", map[string]string{"plan": "plus", "period": "month"}), 403, "member checkout")
	e.want(e.api(owner, "POST", "/api/subscription/change", map[string]string{"plan": "plus", "period": "month"}), 409, "family → plus with two people")
	r = e.api(owner, "GET", "/api/family", nil)
	var fam struct {
		Seats   int
		Members []struct{ AccountID, Role string }
	}
	r.decode(t, &fam)
	if fam.Seats != 6 || len(fam.Members) != 2 {
		t.Fatalf("family: %s", r.body)
	}
	// Kim leaves; the Hub user goes with them.
	e.want(e.api(kim, "POST", "/api/family/leave", map[string]string{"password": "wrong password!"}), 403, "leave with a wrong password")
	e.want(e.api(kim, "POST", "/api/family/leave", map[string]string{"password": "correct horse battery"}), 204, "leave")
	e.waitMail("olive@example.com", "family_left")

	// Export: built by the Hub, encrypted with a key from the data key.
	r = e.api(owner, "POST", "/api/data/exports", nil)
	e.want(r, 202, "export")
	var ex struct{ ID string }
	r.decode(t, &ex)
	for i := 0; ; i++ {
		r = e.api(owner, "GET", "/api/data/exports", nil)
		var list []struct{ ID, Status string }
		r.decode(t, &list)
		if len(list) > 0 && list[0].Status == "ready" {
			break
		}
		if i > 200 || (len(list) > 0 && list[0].Status == "failed") {
			t.Fatalf("export: %s", r.body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	r = e.api(owner, "GET", "/api/data/exports/"+ex.ID+"/download", nil)
	e.want(r, 200, "export download")
	key, _ := platform.ExportKey(ek.dek)
	plain, err := zakeys.Open(key, r.body, "export:"+sess.Hub.HubUserID)
	if err != nil || !json.Valid(plain) {
		t.Fatalf("export doesn't decrypt: %v", err)
	}

	// 2FA: TOTP on, then sign-in needs it.
	r = e.api(owner, "POST", "/api/account/totp/setup", nil)
	var tot struct{ Secret, URI string }
	r.decode(t, &tot)
	code := totpNow(t, tot.Secret, e.s.now())
	r = e.api(owner, "POST", "/api/account/totp/enable", map[string]string{"code": code})
	e.want(r, 200, "totp enable")
	var rc struct{ RecoveryCodes []string }
	r.decode(t, &rc)
	if len(rc.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes: %v", rc)
	}
	b2 := newBrowser(t)
	r = e.api(b2, "POST", "/api/signin", map[string]string{"email": "olive@example.com", "password": "correct horse battery"})
	var mfa struct {
		MFA struct {
			Token   string
			Methods []string
		} `json:"mfa"`
	}
	r.decode(t, &mfa)
	if mfa.MFA.Token == "" {
		t.Fatalf("sign-in without the second factor: %s", r.body)
	}
	e.want(e.api(b2, "POST", "/api/signin/mfa", map[string]string{"token": mfa.MFA.Token, "recoveryCode": "zzzz-zzzz"}), 400, "wrong recovery code")
	e.want(e.api(b2, "POST", "/api/signin/mfa", map[string]string{"token": mfa.MFA.Token, "recoveryCode": rc.RecoveryCodes[0]}), 200, "recovery code")
	e.want(e.api(b2, "GET", "/api/session", nil), 200, "second browser signed in")

	// A renewal that fails: past_due, grace, read-only on the Hub.
	r = e.api(owner, "POST", "/api/billing/payment-method", nil)
	e.want(r, 200, "payment method page")
	r.decode(t, &co)
	e.want(e.pay(owner, co.URL, card(cardFailsLater)), 200, "new card")
	if s = e.sub(owner); s.PaymentMethod == nil || s.PaymentMethod.Last4 != "0341" {
		t.Fatalf("card not updated: %+v", s.PaymentMethod)
	}
	e.want(e.api(owner, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": s.ID, "event": "renewal"}), 200, "failing renewal")
	if s = e.sub(owner); s.Status != "past_due" || s.GraceEndsAt == nil {
		t.Fatalf("after a failed renewal: %+v", s)
	}
	e.waitMail("olive@example.com", "payment_failed")
	e.want(e.api(owner, "POST", "/api/ops/dev/clock", map[string]string{"subscriptionId": s.ID, "event": "grace_end"}), 200, "grace end")
	if s = e.sub(owner); s.Status != "read_only" || s.ReadOnlyEndsAt == nil {
		t.Fatalf("after grace: %+v", s)
	}
	waitFor(t, "the Hub to become read-only", func() bool {
		r := e.hubCall(owner, hubURL, "GET", "/api/v1/plus", nil)
		var pi platform.PlusInfo
		_ = json.Unmarshal(r.body, &pi)
		return pi.Status == "read_only"
	})
	if r := e.hubCall(owner, hubURL, "POST", "/api/v1/mailboxes", map[string]any{"email": "x@example.com"}); r.code != 403 {
		t.Fatalf("write on a read-only Hub: %d %s", r.code, r.body)
	}
	// Subscribing again ends read-only.
	r = e.api(owner, "POST", "/api/subscription/checkout", map[string]string{"plan": "plus", "period": "year"})
	e.want(r, 200, "checkout again")
	r.decode(t, &co)
	e.want(e.pay(owner, co.URL, card(cardOK)), 200, "pay again")
	if s = e.sub(owner); s.Status != "active" || s.Plan != "plus" || s.Period != "year" || s.ReadOnlyEndsAt != nil {
		t.Fatalf("after subscribing again: %+v", s)
	}
	waitFor(t, "the Hub to work again", func() bool {
		r := e.hubCall(owner, hubURL, "GET", "/api/v1/plus", nil)
		var pi platform.PlusInfo
		_ = json.Unmarshal(r.body, &pi)
		return pi.Status == "active" && pi.Plan == "plus"
	})
	r = e.api(owner, "GET", "/api/billing/invoices", nil)
	r.decode(t, &invs)
	if len(invs) != 3 || invs[0].Total != 4000 || invs[0].Status != "paid" || invs[1].Status != "failed" {
		t.Fatalf("invoices after the year: %s", r.body)
	}

	// Ops: the customer list sees Olive, without mail data.
	r = e.api(owner, "GET", "/api/ops/customers?q=olive", nil)
	e.want(r, 200, "ops customers")
	var oc struct{ Items []OpsCustomer }
	r.decode(t, &oc)
	if len(oc.Items) != 1 || oc.Items[0].SubscriptionID == nil || *oc.Items[0].Status != "active" {
		t.Fatalf("ops customers: %s", r.body)
	}

	// Deleting the account: the Hub stops and its folder goes away.
	e.want(e.api(owner, "POST", "/api/account/delete", map[string]string{"password": "correct horse battery", "confirm": "someone@example.com"}), 400, "delete with the wrong email")
	r = e.api(owner, "POST", "/api/account/delete", map[string]string{"password": "correct horse battery", "confirm": "olive@example.com"})
	e.want(r, 202, "delete")
	e.waitMail("olive@example.com", "account_deleted")
	e.want(e.api(owner, "GET", "/api/session", nil), 401, "session after deletion")
	e.want(e.api(newBrowser(t), "POST", "/api/signin", map[string]string{"email": "olive@example.com", "password": "correct horse battery"}), 401, "sign-in after deletion")
	waitFor(t, "the Hub folder to be removed", func() bool {
		_, err := os.Stat(filepath.Join(cfg.HubsDir, sess.Hub.ID))
		return os.IsNotExist(err)
	})
	if h := mustHub(t, e, sess.Hub.ID); h.Status != "deleted" {
		t.Fatalf("hub status after deletion: %s", h.Status)
	}
	// Kim keeps an account without a Hub.
	r = e.api(kim, "GET", "/api/session", nil)
	e.want(r, 200, "kim's session")
	var kimSess SessionJSON
	r.decode(t, &kimSess)
	if kimSess.Hub != nil || len(kimSess.Needs) != 1 || kimSess.Needs[0] != "plan" {
		t.Fatalf("kim after leaving: %+v", kimSess)
	}
}

func totpNow(t *testing.T, secret string, now time.Time) string {
	t.Helper()
	c, err := totp.GenerateCodeCustom(secret, now, totpOpts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustHub(t *testing.T, e *tenv, id string) *hubRow {
	h, err := e.s.getHub(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
