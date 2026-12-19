package plus

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"
)

// fakeBilling is a complete stand-in for a merchant-of-record provider: its
// own customers, subscriptions, hosted checkout, renewals with retries,
// invoices and signed webhooks. It charges nothing. Swap it for a real
// provider by implementing Billing; the service side stays the same.
type fakeBilling struct{ s *Service }

func newFakeBilling(s *Service) *fakeBilling { return &fakeBilling{s: s} }

func (f *fakeBilling) Name() string { return "fake" }

// Test cards (any future expiry, any CVC).
const (
	cardOK           = "4242424242424242"
	cardDeclined     = "4000000000000002"
	cardInsufficient = "4000000000009995"
	cardFailsLater   = "4000000000000341"
)

var testCards = []map[string]string{
	{"number": cardOK, "label": "Succeeds"},
	{"number": cardDeclined, "label": "Declined"},
	{"number": cardInsufficient, "label": "Insufficient funds"},
	{"number": cardFailsLater, "label": "Succeeds now, renewals fail"},
}

func (f *fakeBilling) Customer(ctx context.Context, a *account) (string, error) {
	id := newID("cus")
	_, err := f.s.db.ExecContext(ctx, `INSERT INTO fake_customers(id, email, name, created_at) VALUES (?, ?, ?, ?)`, id, a.Email, a.Name, ts(f.s.now()))
	return id, err
}

func (f *fakeBilling) CheckoutSubscribe(ctx context.Context, customer string, sub *subscription, plan, period, coupon string, anchor time.Time) (string, error) {
	id := newID("chk")
	now := f.s.now()
	var a any
	if !anchor.IsZero() {
		a = ts(anchor)
	}
	_, err := f.s.db.ExecContext(ctx, `INSERT INTO fake_checkouts(id, mode, customer_id, reference, plan, period, coupon, anchor, status, return_url, created_at, expires_at)
		VALUES (?, 'subscribe', ?, ?, ?, ?, ?, ?, 'open', '/billing?checkout=success', ?, ?)`, id, customer, sub.ID, plan, period, nullStr(coupon), a, ts(now), ts(now.Add(24*time.Hour)))
	return "/checkout/" + id, err
}

func (f *fakeBilling) CheckoutPaymentMethod(ctx context.Context, customer string, sub *subscription) (string, error) {
	id := newID("chk")
	now := f.s.now()
	_, err := f.s.db.ExecContext(ctx, `INSERT INTO fake_checkouts(id, mode, customer_id, reference, subscription_id, plan, period, coupon, status, return_url, created_at, expires_at)
		VALUES (?, 'update', ?, ?, ?, ?, ?, ?, 'open', '/billing?payment=updated', ?, ?)`, id, customer, sub.ID, sub.ProviderSubID.String, sub.Plan, sub.Period,
		sub.Coupon, ts(now), ts(now.Add(24*time.Hour)))
	return "/checkout/" + id, err
}

type fakeSub struct {
	ID, CustomerID, Reference, Plan, Period, Status string
	Coupon                                          sql.NullString
	PeriodStart, PeriodEnd                          string
	CancelAtPeriodEnd                               bool
	FailedAttempts                                  int
	NextRetryAt                                     sql.NullString
}

func (f *fakeBilling) getSub(ctx context.Context, id string) (*fakeSub, error) {
	var x fakeSub
	var cancel int
	err := f.s.db.QueryRowContext(ctx, `SELECT id, customer_id, reference, plan, period, status, coupon, period_start, period_end, cancel_at_period_end,
		failed_attempts, next_retry_at FROM fake_subscriptions WHERE id = ?`, id).Scan(&x.ID, &x.CustomerID, &x.Reference, &x.Plan, &x.Period, &x.Status,
		&x.Coupon, &x.PeriodStart, &x.PeriodEnd, &cancel, &x.FailedAttempts, &x.NextRetryAt)
	x.CancelAtPeriodEnd = cancel != 0
	return &x, err
}

func (x *fakeSub) event() *EventSubscription {
	return &EventSubscription{ID: x.ID, Reference: x.Reference, Customer: x.CustomerID, Plan: x.Plan, Period: x.Period, Status: x.Status,
		CurrentPeriodEnd: x.PeriodEnd, CancelAtPeriodEnd: x.CancelAtPeriodEnd, Coupon: x.Coupon.String}
}

func addPeriod(t time.Time, period string) time.Time {
	if period == "year" {
		return t.AddDate(1, 0, 0)
	}
	return t.AddDate(0, 1, 0)
}

func (f *fakeBilling) ChangePlan(ctx context.Context, id, plan, period string) error {
	if _, err := f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET plan = ?, period = ?, updated_at = ? WHERE id = ?`, plan, period, ts(f.s.now()), id); err != nil {
		return err
	}
	return f.emitSub(ctx, id, "subscription.updated")
}

func (f *fakeBilling) Cancel(ctx context.Context, id string) error {
	if _, err := f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET cancel_at_period_end = 1, updated_at = ? WHERE id = ?`, ts(f.s.now()), id); err != nil {
		return err
	}
	return f.emitSub(ctx, id, "subscription.updated")
}

func (f *fakeBilling) CancelNow(ctx context.Context, id string) error {
	if _, err := f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET status = 'canceled', updated_at = ? WHERE id = ?`, ts(f.s.now()), id); err != nil {
		return err
	}
	return f.emitSub(ctx, id, "subscription.canceled")
}

func (f *fakeBilling) Resume(ctx context.Context, id string) error {
	if _, err := f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET cancel_at_period_end = 0, updated_at = ? WHERE id = ? AND status <> 'canceled'`, ts(f.s.now()), id); err != nil {
		return err
	}
	return f.emitSub(ctx, id, "subscription.updated")
}

func (f *fakeBilling) emitSub(ctx context.Context, id, typ string) error {
	x, err := f.getSub(ctx, id)
	if err != nil {
		return err
	}
	f.enqueue(ctx, typ, EventData{Subscription: x.event()})
	f.deliver(ctx)
	return nil
}

// ─── hosted checkout ───

type fakeCheckout struct {
	ID, Mode, CustomerID, Reference, Status, ReturnURL, ExpiresAt string
	SubscriptionID, Plan, Period, Coupon, Anchor                  sql.NullString
}

func (f *fakeBilling) getCheckout(ctx context.Context, id string) (*fakeCheckout, error) {
	var c fakeCheckout
	err := f.s.db.QueryRowContext(ctx, `SELECT id, mode, customer_id, reference, status, return_url, expires_at, subscription_id, plan, period, coupon, anchor
		FROM fake_checkouts WHERE id = ?`, id).Scan(&c.ID, &c.Mode, &c.CustomerID, &c.Reference, &c.Status, &c.ReturnURL, &c.ExpiresAt,
		&c.SubscriptionID, &c.Plan, &c.Period, &c.Coupon, &c.Anchor)
	if err != nil {
		return nil, apiErr(404, "not_found", "This checkout doesn't exist.")
	}
	if c.Status == "open" && f.s.now().After(parseTS(c.ExpiresAt)) {
		c.Status = "expired"
	}
	return &c, nil
}

func (s *Service) hCheckoutGet(w http.ResponseWriter, r *http.Request) error {
	f, isFake := s.billing.(*fakeBilling)
	if !isFake {
		return apiErr(404, "not_found", "Not found")
	}
	c, err := f.getCheckout(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	var email string
	_ = s.db.QueryRowContext(r.Context(), `SELECT email FROM fake_customers WHERE id = ?`, c.CustomerID).Scan(&email)
	pl, _ := planByID(c.Plan.String)
	sub, disc, total := price(c.Plan.String, c.Period.String, c.Coupon.String)
	out := map[string]any{"id": c.ID, "mode": c.Mode, "email": email, "plan": c.Plan.String, "period": c.Period.String, "planName": pl.Name,
		"subtotal": sub, "discount": disc, "total": total, "currency": pl.Currency, "couponCode": nil, "status": c.Status,
		"returnUrl": c.ReturnURL, "testCards": testCards}
	if c.Coupon.Valid {
		out["couponCode"] = c.Coupon.String
	}
	if c.Anchor.Valid {
		out["firstChargeAt"] = c.Anchor.String
	}
	return ok(w, out)
}

type cardInput struct {
	CardNumber string `json:"cardNumber"`
	ExpMonth   int    `json:"expMonth"`
	ExpYear    int    `json:"expYear"`
	CVC        string `json:"cvc"`
	Name       string `json:"name"`
}

func luhn(n string) bool {
	sum, alt := 0, false
	for i := len(n) - 1; i >= 0; i-- {
		d := int(n[i] - '0')
		if alt {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func cardBrand(n string) string {
	switch {
	case strings.HasPrefix(n, "4"):
		return "visa"
	case strings.HasPrefix(n, "34"), strings.HasPrefix(n, "37"):
		return "amex"
	case len(n) >= 2 && n[0] == '5' && n[1] >= '1' && n[1] <= '5', len(n) >= 2 && n[0] == '2' && n[1] >= '2' && n[1] <= '7':
		return "mastercard"
	}
	return "card"
}

func (f *fakeBilling) checkCard(c *cardInput) (string, error) {
	num := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if r == ' ' || r == '-' {
			return -1
		}
		return 'x'
	}, c.CardNumber)
	invalid := func(msg string) error { return apiErr(402, "card_invalid", msg) }
	if len(num) < 13 || len(num) > 19 || strings.Contains(num, "x") || !luhn(num) {
		return "", invalid("That card number isn't valid.")
	}
	now := f.s.now()
	y := c.ExpYear
	if y < 100 {
		y += 2000
	}
	if c.ExpMonth < 1 || c.ExpMonth > 12 || y < now.Year() || (y == now.Year() && c.ExpMonth < int(now.Month())) || y > now.Year()+25 {
		return "", invalid("That expiry date isn't valid.")
	}
	c.ExpYear = y
	if n := len(c.CVC); n < 3 || n > 4 || strings.Trim(c.CVC, "0123456789") != "" {
		return "", invalid("That security code isn't valid.")
	}
	switch num {
	case cardDeclined:
		return "", apiErr(402, "card_declined", "Your card was declined.")
	case cardInsufficient:
		return "", apiErr(402, "insufficient_funds", "Your card has insufficient funds.")
	}
	return num, nil
}

func (s *Service) hCheckoutPay(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	f, isFake := s.billing.(*fakeBilling)
	if !isFake {
		return apiErr(404, "not_found", "Not found")
	}
	if err := s.limit(s.limits.signin, "ip:"+s.clientIP(r)); err != nil {
		return err
	}
	c, err := f.getCheckout(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	if c.Status != "open" {
		return apiErr(410, "gone", "This checkout has ended. Start again from your account.")
	}
	var card cardInput
	if err := decode(r, &card); err != nil {
		return err
	}
	_, _, total := price(c.Plan.String, c.Period.String, c.Coupon.String)
	hasCard := strings.TrimSpace(card.CardNumber) != ""
	if !hasCard && (c.Mode == "update" || total > 0) {
		return apiErr(402, "card_invalid", "Enter a card.")
	}
	var num string
	if hasCard {
		if num, err = f.checkCard(&card); err != nil {
			return err
		}
	}
	res, err := s.db.ExecContext(ctx, `UPDATE fake_checkouts SET status = 'complete' WHERE id = ? AND status = 'open'`, c.ID)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(410, "gone", "This checkout has ended.")
	}
	now := s.now()
	var pm *PaymentMethod
	if hasCard {
		pm = &PaymentMethod{Brand: cardBrand(num), Last4: num[len(num)-4:], ExpMonth: card.ExpMonth, ExpYear: card.ExpYear}
		if _, err := s.db.ExecContext(ctx, `UPDATE fake_customers SET card_brand = ?, card_last4 = ?, card_exp_month = ?, card_exp_year = ?, card_fails_later = ? WHERE id = ?`,
			pm.Brand, pm.Last4, pm.ExpMonth, pm.ExpYear, num == cardFailsLater, c.CustomerID); err != nil {
			return err
		}
	}
	switch c.Mode {
	case "subscribe":
		id := newID("fsub")
		start := now
		end := addPeriod(now, c.Period.String)
		charge := true
		if c.Anchor.Valid && parseTS(c.Anchor.String).After(now) {
			end, charge = parseTS(c.Anchor.String), false
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO fake_subscriptions(id, customer_id, reference, plan, period, coupon, status, period_start, period_end, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`, id, c.CustomerID, c.Reference, c.Plan.String, c.Period.String, c.Coupon, ts(start), ts(end), ts(now), ts(now)); err != nil {
			return err
		}
		x, err := f.getSub(ctx, id)
		if err != nil {
			return err
		}
		f.enqueue(ctx, "subscription.created", EventData{Subscription: x.event()})
		if pm != nil {
			f.enqueue(ctx, "payment_method.updated", EventData{Subscription: x.event(), PaymentMethod: pm})
		}
		if charge {
			f.enqueue(ctx, "invoice.paid", EventData{Invoice: f.invoice(x, start, end, "paid")})
		}
	case "update":
		x, err := f.getSub(ctx, c.SubscriptionID.String)
		if err != nil {
			return err
		}
		f.enqueue(ctx, "payment_method.updated", EventData{Subscription: x.event(), PaymentMethod: pm})
		if x.Status == "past_due" {
			f.renew(ctx, x, true) // retry the open charge with the new card
		}
	}
	f.deliver(ctx)
	return ok(w, map[string]string{"status": "succeeded", "returnUrl": c.ReturnURL})
}

func (f *fakeBilling) invoice(x *fakeSub, start, end time.Time, status string) *EventInvoice {
	sub, disc, total := price(x.Plan, x.Period, x.Coupon.String)
	pl, _ := planByID(x.Plan)
	per := "monthly"
	if x.Period == "year" {
		per = "yearly"
	}
	return &EventInvoice{ID: "fin_" + x.ID + "_" + strconv.FormatInt(start.UnixMilli(), 36), Subscription: x.ID, Reference: x.Reference,
		Description: pl.Name + " (" + per + ")", PeriodStart: ts(start), PeriodEnd: ts(end), Subtotal: sub, Discount: disc,
		Tax: total - (total*100+59)/119, Total: total, Currency: pl.Currency, Status: status}
}

// renew charges the next period of x (or retries the open one).
func (f *fakeBilling) renew(ctx context.Context, x *fakeSub, retry bool) {
	now := f.s.now()
	start := parseTS(x.PeriodEnd)
	if retry && x.Status == "past_due" {
		start = parseTS(x.PeriodEnd)
	}
	end := addPeriod(start, x.Period)
	var last4 sql.NullString
	var failsLater bool
	_ = f.s.db.QueryRowContext(ctx, `SELECT card_last4, card_fails_later FROM fake_customers WHERE id = ?`, x.CustomerID).Scan(&last4, &failsLater)
	_, _, total := price(x.Plan, x.Period, x.Coupon.String)
	if total > 0 && (!last4.Valid || failsLater) {
		x.FailedAttempts++
		first := x.Status != "past_due"
		x.Status = "past_due"
		if x.FailedAttempts >= 4 {
			x.Status = "canceled"
		}
		_, _ = f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET status = ?, failed_attempts = ?, next_retry_at = ?, updated_at = ? WHERE id = ?`,
			x.Status, x.FailedAttempts, ts(now.Add(48*time.Hour)), ts(now), x.ID)
		f.enqueue(ctx, "invoice.payment_failed", EventData{Invoice: f.invoice(x, start, end, "failed")})
		switch {
		case x.Status == "canceled":
			f.enqueue(ctx, "subscription.canceled", EventData{Subscription: x.event()})
		case first:
			f.enqueue(ctx, "subscription.past_due", EventData{Subscription: x.event()})
		}
		return
	}
	x.Status, x.FailedAttempts, x.PeriodStart, x.PeriodEnd = "active", 0, ts(start), ts(end)
	_, _ = f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET status = 'active', failed_attempts = 0, next_retry_at = NULL, period_start = ?, period_end = ?, updated_at = ? WHERE id = ?`,
		ts(start), ts(end), ts(now), x.ID)
	f.enqueue(ctx, "invoice.paid", EventData{Invoice: f.invoice(x, start, end, "paid")})
	f.enqueue(ctx, "subscription.updated", EventData{Subscription: x.event()})
}

// Tick renews what is due, ends what was canceled and delivers webhooks.
func (f *fakeBilling) Tick(ctx context.Context) {
	now := ts(f.s.now())
	rows, err := f.s.db.QueryContext(ctx, `SELECT id FROM fake_subscriptions WHERE status IN ('active', 'past_due')
		AND ((status = 'active' AND period_end <= ?) OR (status = 'past_due' AND next_retry_at <= ?))`, now, now)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		x, err := f.getSub(ctx, id)
		if err != nil {
			continue
		}
		if x.CancelAtPeriodEnd && x.Status == "active" {
			_, _ = f.s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET status = 'canceled', updated_at = ? WHERE id = ?`, now, id)
			x.Status = "canceled"
			f.enqueue(ctx, "subscription.canceled", EventData{Subscription: x.event()})
			continue
		}
		f.renew(ctx, x, x.Status == "past_due")
	}
	f.deliver(ctx)
}

// ─── webhooks out ───

func (f *fakeBilling) enqueue(ctx context.Context, typ string, data EventData) {
	ev := Event{ID: newID("evt"), Type: typ, Created: f.s.now().Unix(), Data: data}
	b, _ := json.Marshal(ev)
	now := ts(f.s.now())
	if _, err := f.s.db.ExecContext(ctx, `INSERT INTO fake_outbox(id, body, next_at, created_at) VALUES (?, ?, ?, ?)`, ev.ID, string(b), now, now); err != nil {
		f.s.log.Error("fake billing: queueing a webhook failed", "err", err)
	}
}

// deliver posts due webhooks: over HTTP to POSTERN_PLUS_WEBHOOK_URL, or
// straight into the service's handler when it's not set.
func (f *fakeBilling) deliver(ctx context.Context) {
	now := f.s.now()
	rows, err := f.s.db.QueryContext(ctx, `SELECT id, body, attempts FROM fake_outbox WHERE delivered_at IS NULL AND next_at <= ? ORDER BY created_at, rowid LIMIT 50`, ts(now))
	if err != nil {
		return
	}
	type item struct {
		id, body string
		attempts int
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.body, &it.attempts) == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	for _, it := range items {
		code := f.post(ctx, []byte(it.body))
		if code >= 200 && code < 300 {
			_, _ = f.s.db.ExecContext(ctx, `UPDATE fake_outbox SET delivered_at = ?, attempts = attempts + 1 WHERE id = ?`, ts(f.s.now()), it.id)
			continue
		}
		backoff := time.Duration(1<<min(it.attempts, 10)) * time.Minute
		_, _ = f.s.db.ExecContext(ctx, `UPDATE fake_outbox SET attempts = attempts + 1, next_at = ? WHERE id = ?`, ts(f.s.now().Add(backoff)), it.id)
		f.s.log.Warn("fake billing: webhook not accepted", "event", it.id, "status", code)
	}
	_, _ = f.s.db.ExecContext(ctx, `DELETE FROM fake_outbox WHERE delivered_at IS NOT NULL AND delivered_at < ?`, ts(now.AddDate(0, 0, -30)))
}

func (f *fakeBilling) post(ctx context.Context, body []byte) int {
	sig := signWebhook(f.s.cfg.WebhookSecret, f.s.now().Unix(), body)
	if u := f.s.cfg.WebhookURL; u != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		if err != nil {
			return 0
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Postern-Signature", sig)
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			f.s.log.Warn("fake billing: webhook delivery failed", "err", err)
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/webhooks/billing", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Postern-Signature", sig)
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	if rec.Code >= 300 {
		f.s.log.Warn("fake billing: webhook rejected", "status", rec.Code, "body", strings.TrimSpace(rec.Body.String()))
	}
	return rec.Code
}

// devClock moves a subscription's clock to now (development only).
func (s *Service) devClock(ctx context.Context, subID, event string) error {
	sub, err := s.subscriptionByID(ctx, subID)
	if err != nil {
		return apiErr(404, "not_found", "Unknown subscription")
	}
	now := ts(s.now().Add(-time.Second))
	switch event {
	case "trial_end":
		_, err = s.db.ExecContext(ctx, `UPDATE subscriptions SET trial_ends_at = ? WHERE id = ? AND status = 'trial'`, now, sub.ID)
		if err == nil && sub.ProviderSubID.Valid {
			_, err = s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET period_end = ? WHERE id = ?`, now, sub.ProviderSubID.String)
		}
	case "renewal", "period_end":
		if !sub.ProviderSubID.Valid {
			return apiErr(409, "conflict", "This subscription has no provider subscription yet.")
		}
		_, err = s.db.ExecContext(ctx, `UPDATE fake_subscriptions SET period_end = ?, next_retry_at = CASE WHEN status = 'past_due' THEN ? ELSE next_retry_at END WHERE id = ?`,
			now, now, sub.ProviderSubID.String)
	case "grace_end":
		_, err = s.db.ExecContext(ctx, `UPDATE subscriptions SET grace_ends_at = ? WHERE id = ? AND status = 'past_due'`, now, sub.ID)
	case "read_only_end":
		_, err = s.db.ExecContext(ctx, `UPDATE subscriptions SET read_only_ends_at = ? WHERE id = ? AND status = 'read_only'`, now, sub.ID)
	default:
		return apiErr(400, "invalid_request", fmt.Sprintf("Unknown event %q", event))
	}
	if err != nil {
		return err
	}
	s.billing.Tick(ctx)
	s.lifecycle(ctx)
	return nil
}
