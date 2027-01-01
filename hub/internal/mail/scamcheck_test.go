package mail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
)

// scamAccount has a genuine and a fake "DHL" mail.
func scamEnv(t *testing.T) (*testEnv, *mailboxRow) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	e.sync(mb.ID)
	at := e.clock.now().Add(-time.Minute)
	acc.Deliver("INBOX", msg("fake@x", "Ihr Paket", addr("DHL Paket", "info@dhl.paket-status.x7kqz2.top"), at))
	acc.Deliver("INBOX", msg("real@x", "Sendung", addr("DHL Paket", "noreply@dhl.de"), at))
	e.sync(mb.ID)
	return e, mb
}

func (e *testEnv) byRisk(t *testing.T) (fake, real mailapi.ThreadSummary) {
	t.Helper()
	for _, th := range e.threads(userA, "inbox") {
		if strings.HasSuffix(th.LastFrom.Email, ".top") {
			fake = th
		} else {
			real = th
		}
	}
	return
}

func TestScamRiskAndMarkSafe(t *testing.T) {
	e, _ := scamEnv(t)
	fake, real := e.byRisk(t)
	if fake.Risk != phish.RiskDangerous || real.Risk != "" {
		t.Fatalf("risk: fake %q, real %q", fake.Risk, real.Risk)
	}
	m := e.detail(userA, fake.ID).Messages[0]
	if m.Risk != phish.RiskDangerous || m.SenderDomain != "x7kqz2.top" || len(m.Warnings) < 2 {
		t.Fatalf("message: %s", jsonOf(m))
	}
	var page ThreadPage
	if e.getJSON("/api/v1/threads?view=inbox&unit=message", userA, &page); len(page.Threads) != 2 {
		t.Fatalf("message list: %+v", page.Threads)
	}
	for _, r := range page.Threads {
		if want := map[bool]string{true: phish.RiskDangerous}[r.ID == fake.ID]; r.Risk != want {
			t.Errorf("message row %s: %q", r.LastFrom.Email, r.Risk)
		}
	}
	safe := func(id string, v bool) {
		seq := e.head()
		e.mustOK(e.exec(userA, mailapi.Command{ID: id, Type: "thread.markSafe", ThreadIDs: []string{fake.ID}, Safe: &v}))
		seen := false
		for _, c := range e.changesSince(userA, seq) {
			seen = seen || c.Entity == entMessage && c.ID == m.ID
		}
		if !seen {
			t.Errorf("%s: an open message isn't told", id)
		}
	}
	safe("s1", true)
	if fake, _ = e.byRisk(t); fake.Risk != "" {
		t.Errorf("still %q after marking safe", fake.Risk)
	}
	if d := e.detail(userA, fake.ID).Messages[0]; d.Risk != "" || !d.MarkedSafe || len(d.Warnings) == 0 {
		t.Errorf("marked safe: %s", jsonOf(d))
	}
	safe("s2", false)
	if fake, _ = e.byRisk(t); fake.Risk != phish.RiskDangerous {
		t.Errorf("undo: %q", fake.Risk)
	}
	if r := e.exec(userA, mailapi.Command{ID: "s3", Type: "thread.markSafe", ThreadIDs: []string{fake.ID}}); r[0].OK {
		t.Error("a command without safe accepted")
	}
}

func TestScamRecheckRecentMail(t *testing.T) {
	e, _ := scamEnv(t)
	// As an older version stored it.
	old := `[{"kind":"first_time_sender","message":"first"}]`
	if _, err := e.d.Store.W.Exec(`UPDATE mail_messages SET warnings = ?`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Store.W.Exec(`UPDATE mail_threads SET risk = ''`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.recheckRecentMail(e.ctx, userA); err != nil {
		t.Fatal(err)
	}
	fake, real := e.byRisk(t)
	if fake.Risk != phish.RiskDangerous || real.Risk != "" {
		t.Fatalf("risk: fake %q, real %q", fake.Risk, real.Risk)
	}
	seq := e.head()
	if err := e.s.recheckRecentMail(e.ctx, userA); err != nil || e.head() != seq {
		t.Errorf("runs again: %v", err)
	}
}

// A link that imitates a company raises the risk once the body is there, also
// for a message nobody opened.
func TestScamLinkInBody(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	e.sync(mb.ID)
	raw := []byte("From: Office <a@some.org>\r\nTo: me@work.com\r\nMessage-ID: <l@x>\r\nSubject: Login\r\nContent-Type: text/html\r\n\r\n" +
		`<p><a href="https://paypal.com.secure-check.top/x">Log in</a></p>`)
	acc.Deliver("INBOX", msg("l@x", "Login", addr("Office", "a@some.org"), e.clock.now().Add(-time.Minute), func(m *provider.Message) { m.Raw = raw }))
	e.sync(mb.ID)
	e.storeBodies("l@x")
	if th := e.threads(userA, "inbox")[0]; th.Risk != phish.RiskSuspicious {
		t.Fatalf("risk %q: %s", th.Risk, jsonOf(e.detail(userA, th.ID).Messages[0].Warnings))
	}
}

func TestAIScreening(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	var calls, status atomic.Int32
	answer := atomic.Value{}
	answer.Store(`{"score": 92, "verdict": "legit", "reason": "Die Adresse passt nicht."}`)
	var prompt atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		prompt.Store(string(b))
		if s := status.Load(); s != 0 {
			w.WriteHeader(int(s))
			return
		}
		if strings.Contains(string(b), `"max_tokens"`) { // like OpenAI's newer models
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer.Load()}}}})
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = e.s.automation.Run(ctx) }()
	defer func() { cancel(); <-done }()
	// An AI server on this machine is for the Hub's admin.
	if _, err := e.d.Store.W.Exec(`INSERT INTO users(id, email, name, role, webauthn_id, created_at, updated_at)
		VALUES (?, 'me@work.test', 'Me', 'admin', x'01', '', '')`, userA); err != nil {
		t.Fatal(err)
	}
	if res, b := e.do("PUT", "/api/v1/ai/config", userA, map[string]any{"provider": "openai-compatible", "baseUrl": srv.URL, "model": "m", "apiKey": "k"}); res.StatusCode != 200 {
		t.Fatalf("config: %s", b)
	}
	mb := e.addMailbox(userA, acc)
	e.sync(mb.ID)
	deliver := func(id, from string) *msgRow {
		t.Helper()
		acc.Deliver("INBOX", msg(id, "Hello "+id, addr("Someone", from), e.clock.now().Add(-time.Second)))
		e.sync(mb.ID)
		m := e.msgByHeader(userA, id)
		return m
	}
	checked := func(m *msgRow) *mailapi.AICheck {
		for range 100 {
			if got, err := e.s.Message(e.ctx, userA, m.ID); err == nil && got.AICheck != nil {
				return got.AICheck
			}
			time.Sleep(20 * time.Millisecond)
		}
		return nil
	}
	// Off by default, also with the AI buttons on.
	e.settings.set(userA, "aiEnabled", true)
	deliver("m1@x", "a@one.org")
	deliver("m2@x", "a@two.org")
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("mail went to the AI provider without being asked")
	}
	e.settings.set(userA, "aiScreening", "spam")
	m3 := deliver("m3@x", "a@three.org")
	c := checked(m3)
	if c == nil || c.Verdict != phish.RiskDangerous || c.Score != 92 || c.Reason != "Die Adresse passt nicht." {
		t.Fatalf("check: %+v", c)
	}
	if p := prompt.Load().(string); !strings.Contains(p, "three.org") || !strings.Contains(p, "max_completion_tokens") {
		t.Errorf("prompt: %s", p)
	}
	for range 100 {
		if len(e.threads(userA, "spam")) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sp := e.threads(userA, "spam"); len(sp) != 1 || sp[0].Risk != phish.RiskDangerous {
		t.Fatalf("not moved to Spam: %+v", sp)
	}
	// "rate" leaves it in the inbox; "legit" takes no warning away.
	e.settings.set(userA, "aiScreening", "rate")
	answer.Store("```json\n{\"score\": 3, \"verdict\": \"legit\", \"reason\": \"ok\"}\n```")
	acc.Deliver("INBOX", msg("m4@x", "Paket", addr("DHL", "x@x7kqz2.top"), e.clock.now().Add(-time.Second)))
	e.sync(mb.ID)
	m4 := e.msgByHeader(userA, "m4@x")
	if c := checked(m4); c == nil || c.Verdict != "legit" {
		t.Fatalf("check: %+v", c)
	}
	if got, _ := e.s.Message(e.ctx, userA, m4.ID); got.Risk != phish.RiskDangerous {
		t.Errorf("an AI answer cleared a warning: %q", got.Risk)
	}
	// Asked for by hand; an answer that isn't one is an error, not a rating.
	m1 := e.msgByHeader(userA, "m1@x")
	if res, b := e.do("POST", "/api/v1/ai/check", userA, map[string]any{"messageId": m1.ID}); res.StatusCode != 200 || !strings.Contains(string(b), `"score":3`) {
		t.Errorf("by hand: %d %s", res.StatusCode, b)
	}
	answer.Store("I think it is fine.")
	if res, _ := e.do("POST", "/api/v1/ai/check", userA, map[string]any{"messageId": m1.ID}); res.StatusCode != 502 {
		t.Errorf("nonsense answer: %d", res.StatusCode)
	}
	// A refused key pauses the automatic checks.
	status.Store(401)
	deliver("m5@x", "a@five.org")
	time.Sleep(200 * time.Millisecond)
	before := calls.Load()
	deliver("m6@x", "a@six.org")
	time.Sleep(200 * time.Millisecond)
	if calls.Load() != before {
		t.Error("keeps asking with a refused key")
	}
}
