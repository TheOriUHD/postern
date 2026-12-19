package plus

import (
	"context"
	"testing"
	"time"
)

// Billing off (the default): invite-only, free, nothing ever ends.
func TestFreeInviteOnly(t *testing.T) {
	if hubBin == "" {
		t.Skip("POSTERN_PLUS_SKIP_FLOW is set")
	}
	cfg := testConfig(t, freePort(t))
	cfg.Billing = "off"
	e := startEnv(t, cfg)
	ctx := context.Background()
	start := func(email, code string) resp {
		return e.api(newBrowser(t), "POST", "/api/signup/start", map[string]string{"email": email, "betaCode": code})
	}

	e.want(start("no@example.com", ""), 403, "no code")
	e.want(start("no@example.com", "WRONG-CODE-1"), 403, "wrong code")
	// The env code, revoked, stays revoked.
	if err := e.s.RevokeBetaCode(ctx, "test-code"); err != nil {
		t.Fatal(err)
	}
	e.want(start("no@example.com", "TEST-CODE"), 403, "revoked code")
	if _, err := e.s.AddBetaCode(ctx, "short", "", 1, nil); err == nil {
		t.Fatal("a guessable code was accepted")
	}
	one, err := e.s.AddBetaCode(ctx, "", "", 1, nil)
	if err != nil || len(one.Code) != 14 {
		t.Fatalf("code: %+v %v", one, err)
	}
	if _, err := e.s.AddBetaCode(ctx, "TEST-CODE", "", 2, nil); err != nil {
		t.Fatal(err)
	}

	b := newBrowser(t)
	e.signup(b, "free@example.com", "Free", "")
	r := e.api(b, "POST", "/api/hub", map[string]string{})
	e.want(r, 202, "create hub without a plan")
	sess := e.waitHub(b)
	if sub := sess.Subscription; sub == nil || sub.Status != "active" || sub.TrialEndsAt != nil || sub.PaymentMethod != nil {
		t.Fatalf("subscription: %+v", sess.Subscription)
	}
	if hp, err := e.s.planFor(ctx, sess.Hub.ID); err != nil || !hp.Free {
		t.Fatalf("hub plan: %+v %v", hp, err)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/subscription"}, {"POST", "/api/subscription/checkout"}, {"POST", "/api/subscription/cancel"},
		{"POST", "/api/billing/payment-method"}, {"GET", "/api/billing/invoices"}, {"GET", "/api/checkout/chk_x"},
		{"POST", "/api/checkout/chk_x/pay"}, {"POST", "/webhooks/billing"},
	} {
		if r := e.api(b, c.method, c.path, nil); r.code != 404 || r.errCode() != "billing_off" {
			t.Errorf("%s %s: %d %s", c.method, c.path, r.code, r.body)
		}
	}

	// A leftover expired trial: not limited, not deleted, lifted at the next start.
	past := ts(time.Now().AddDate(-1, 0, 0))
	if _, err := e.s.db.ExecContext(ctx, `UPDATE subscriptions SET status = 'trial', trial_ends_at = ?`, past); err != nil {
		t.Fatal(err)
	}
	e.s.lifecycle(ctx)
	var status string
	_ = e.s.db.QueryRowContext(ctx, `SELECT status FROM subscriptions`).Scan(&status)
	if status != "trial" {
		t.Fatalf("the lifecycle ran: %s", status)
	}
	if err := e.s.liftBilling(ctx); err != nil {
		t.Fatal(err)
	}
	_ = e.s.db.QueryRowContext(ctx, `SELECT status FROM subscriptions`).Scan(&status)
	if status != "active" {
		t.Fatalf("after lifting: %s", status)
	}

	// A code revoked between the emailed code and the account: no account.
	late := newBrowser(t)
	r = e.api(late, "POST", "/api/signup/start", map[string]string{"email": "late@example.com", "betaCode": "TEST-CODE"})
	e.want(r, 200, "start")
	var st struct{ SignupID string }
	r.decode(t, &st)
	r = e.api(late, "POST", "/api/signup/verify", map[string]string{"signupId": st.SignupID, "code": codeIn(e.waitMail("late@example.com", "signup_code"))})
	e.want(r, 200, "verify")
	var v struct{ SignupToken string }
	r.decode(t, &v)
	if err := e.s.RevokeBetaCode(ctx, "TEST-CODE"); err != nil {
		t.Fatal(err)
	}
	e.want(e.api(late, "POST", "/api/signup/complete", map[string]string{"signupToken": v.SignupToken, "name": "Late", "password": "correct horse battery"}), 403, "revoked meanwhile")
	if _, err := getAccountByEmail(ctx, e.s.db, "late@example.com"); err == nil {
		t.Fatal("an account was created without a code")
	}
}

func TestBillingConfig(t *testing.T) {
	for _, c := range []struct {
		env, billing, url string
		free, ok          bool
	}{
		{"production", "", "https://plus.example.com", true, true},
		{"production", "fake", "https://plus.example.com", true, true},
		{"staging", "fake", "https://plus.example.com", false, true},
		{"development", "", "http://localhost:1", true, true},
		{"development", "", "https://plus.example.com", true, false},
		{"production", "stripe", "https://plus.example.com", false, false},
	} {
		cfg := &Config{Env: c.env, Billing: c.billing, URL: c.url, DataDir: t.TempDir(), Provisioner: "local", Mailer: "smtp", SMTPHost: "h"}
		err := cfg.finalize()
		if (err == nil) != c.ok || (c.ok && cfg.Free() != c.free) {
			t.Errorf("%+v: %v, free %v", c, err, cfg.Free())
		}
	}
}
