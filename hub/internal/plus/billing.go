package plus

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Billing is a payment provider shaped like a merchant of record (Paddle,
// Lemon Squeezy, Stripe with Tax): it hosts checkout and the payment-method
// page, owns the cards, charges renewals and tells the service what happened
// through signed webhooks. The service keeps its own copy of the state and
// never sees card numbers.
type Billing interface {
	Name() string
	// Customer returns the provider's customer for an account, creating it.
	Customer(ctx context.Context, a *account) (string, error)
	// CheckoutSubscribe returns the URL of a hosted checkout for a new
	// subscription. anchor is the first charge (the trial's end; zero = now).
	CheckoutSubscribe(ctx context.Context, customer string, sub *subscription, plan, period, coupon string, anchor time.Time) (string, error)
	// CheckoutPaymentMethod returns the URL of the hosted page that replaces the card.
	CheckoutPaymentMethod(ctx context.Context, customer string, sub *subscription) (string, error)
	ChangePlan(ctx context.Context, providerSub, plan, period string) error
	Cancel(ctx context.Context, providerSub string) error // at the end of the period
	CancelNow(ctx context.Context, providerSub string) error
	Resume(ctx context.Context, providerSub string) error
	// Tick runs the provider's own clock (renewals, retries) — a real
	// provider does this on its side; the fake one runs in the service.
	Tick(ctx context.Context)
}

// ─── subscriptions ───

type subscription struct {
	ID, AccountID, HubID, Plan, Period, Status string
	TrialEndsAt, PeriodEndsAt, GraceEndsAt     sql.NullString
	ReadOnlyEndsAt, ProviderSubID, Coupon      sql.NullString
	CancelAtPeriodEnd                          bool
	PMBrand, PMLast4                           sql.NullString
	PMExpMonth, PMExpYear                      sql.NullInt64
	CreatedAt                                  string
}

const subCols = `id, account_id, hub_id, plan, period, status, trial_ends_at, period_ends_at, grace_ends_at, read_only_ends_at,
	provider_subscription_id, coupon, cancel_at_period_end, pm_brand, pm_last4, pm_exp_month, pm_exp_year, created_at`

func scanSub(sc rowScanner) (*subscription, error) {
	var s subscription
	var cancel int
	if err := sc.Scan(&s.ID, &s.AccountID, &s.HubID, &s.Plan, &s.Period, &s.Status, &s.TrialEndsAt, &s.PeriodEndsAt, &s.GraceEndsAt,
		&s.ReadOnlyEndsAt, &s.ProviderSubID, &s.Coupon, &cancel, &s.PMBrand, &s.PMLast4, &s.PMExpMonth, &s.PMExpYear, &s.CreatedAt); err != nil {
		return nil, err
	}
	s.CancelAtPeriodEnd = cancel != 0
	return &s, nil
}

func (s *Service) subscriptionForHub(ctx context.Context, hubID string) (*subscription, error) {
	return scanSub(s.db.QueryRowContext(ctx, `SELECT `+subCols+` FROM subscriptions WHERE hub_id = ? ORDER BY created_at DESC LIMIT 1`, hubID))
}

func (s *Service) subscriptionByID(ctx context.Context, id string) (*subscription, error) {
	return scanSub(s.db.QueryRowContext(ctx, `SELECT `+subCols+` FROM subscriptions WHERE id = ?`, id))
}

// SubscriptionJSON is the portal's Subscription.
type SubscriptionJSON struct {
	ID                string         `json:"id"`
	Plan              string         `json:"plan"`
	Period            string         `json:"period"`
	Status            string         `json:"status"`
	TrialEndsAt       *string        `json:"trialEndsAt"`
	PeriodEndsAt      *string        `json:"periodEndsAt"`
	CancelAtPeriodEnd bool           `json:"cancelAtPeriodEnd"`
	GraceEndsAt       *string        `json:"graceEndsAt"`
	ReadOnlyEndsAt    *string        `json:"readOnlyEndsAt"`
	PaymentMethod     *PaymentMethod `json:"paymentMethod"`
	Coupon            *Coupon        `json:"coupon"`
	NextCharge        *NextCharge    `json:"nextCharge"`
	Members           int            `json:"members"`
	Seats             int            `json:"seats"`
	Usage             struct {
		Mailboxes    int   `json:"mailboxes"`
		StorageBytes int64 `json:"storageBytes"`
	} `json:"usage"`
}

// PaymentMethod is the card on file (brand and last four digits only).
type PaymentMethod struct {
	Brand    string `json:"brand"`
	Last4    string `json:"last4"`
	ExpMonth int    `json:"expMonth"`
	ExpYear  int    `json:"expYear"`
}

// Coupon is a discount on the subscription.
type Coupon struct {
	Code       string `json:"code"`
	PercentOff int    `json:"percentOff"`
}

// NextCharge is the next renewal.
type NextCharge struct {
	At       string `json:"at"`
	Amount   int    `json:"amount"`
	Currency string `json:"currency"`
}

var coupons = map[string]int{"BETA": 100}

func price(plan, period, coupon string) (subtotal, discount, total int) {
	p, _ := planByID(plan)
	subtotal = p.Prices[period]
	discount = subtotal * coupons[coupon] / 100
	return subtotal, discount, subtotal - discount
}

func (s *Service) subscriptionJSON(ctx context.Context, sub *subscription, viewer *account) (*SubscriptionJSON, error) {
	pl, _ := planByID(sub.Plan)
	j := &SubscriptionJSON{ID: sub.ID, Plan: sub.Plan, Period: sub.Period, Status: sub.Status, TrialEndsAt: nullTS(sub.TrialEndsAt),
		PeriodEndsAt: nullTS(sub.PeriodEndsAt), CancelAtPeriodEnd: sub.CancelAtPeriodEnd, GraceEndsAt: nullTS(sub.GraceEndsAt),
		ReadOnlyEndsAt: nullTS(sub.ReadOnlyEndsAt), Seats: pl.People}
	if sub.Status != "trial" {
		j.TrialEndsAt = nil
	}
	owner := viewer == nil || viewer.ID == sub.AccountID
	if owner && sub.PMLast4.Valid {
		j.PaymentMethod = &PaymentMethod{Brand: sub.PMBrand.String, Last4: sub.PMLast4.String, ExpMonth: int(sub.PMExpMonth.Int64), ExpYear: int(sub.PMExpYear.Int64)}
	}
	if sub.Coupon.Valid && coupons[sub.Coupon.String] > 0 {
		j.Coupon = &Coupon{Code: sub.Coupon.String, PercentOff: coupons[sub.Coupon.String]}
	}
	if owner && sub.ProviderSubID.Valid && !sub.CancelAtPeriodEnd && (sub.Status == "active" || sub.Status == "past_due") && sub.PeriodEndsAt.Valid {
		_, _, total := price(sub.Plan, sub.Period, sub.Coupon.String)
		j.NextCharge = &NextCharge{At: sub.PeriodEndsAt.String, Amount: total, Currency: pl.Currency}
	}
	if s.cfg.Free() {
		j.PaymentMethod, j.Coupon, j.NextCharge = nil, nil, nil
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE hub_id = ? AND closed_at IS NULL`, sub.HubID).Scan(&j.Members); err != nil {
		return nil, err
	}
	_ = s.db.QueryRowContext(ctx, `SELECT mailboxes, storage_bytes FROM hubs WHERE id = ?`, sub.HubID).Scan(&j.Usage.Mailboxes, &j.Usage.StorageBytes)
	return j, nil
}

func (s *Service) ownerSub(ctx context.Context, p *principal) (*subscription, error) {
	if !p.acct.HubID.Valid {
		return nil, errNoHub
	}
	if !p.acct.isOwner() {
		return nil, errNotOwner
	}
	sub, err := s.subscriptionForHub(ctx, p.acct.HubID.String)
	if err != nil {
		return nil, errNoHub
	}
	return sub, nil
}

func (s *Service) writeSub(w http.ResponseWriter, ctx context.Context, subID string, viewer *account) error {
	sub, err := s.subscriptionByID(ctx, subID)
	if err != nil {
		return err
	}
	j, err := s.subscriptionJSON(ctx, sub, viewer)
	if err != nil {
		return err
	}
	return ok(w, j)
}

func (s *Service) hSubscription(w http.ResponseWriter, r *http.Request, p *principal) error {
	if !p.acct.HubID.Valid {
		return apiErr(404, "not_found", "You have no plan yet.")
	}
	sub, err := s.subscriptionForHub(r.Context(), p.acct.HubID.String)
	if err != nil {
		return apiErr(404, "not_found", "You have no plan yet.")
	}
	return s.writeSub(w, r.Context(), sub.ID, p.acct)
}

func (s *Service) customerFor(ctx context.Context, a *account) (string, error) {
	if a.BillingCustomerID.Valid {
		return a.BillingCustomerID.String, nil
	}
	c, err := s.billing.Customer(ctx, a)
	if err != nil {
		return "", err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE accounts SET billing_customer_id = ? WHERE id = ?`, c, a.ID)
	return c, err
}

func (s *Service) hCheckout(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Plan, Period string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if _, err := checkPlan(req.Plan, req.Period); err != nil {
		return err
	}
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return err
	}
	if sub.ProviderSubID.Valid && sub.Status != "read_only" && sub.Status != "deleted" {
		return apiErr(409, "conflict", "You're already subscribed. Change the plan instead.")
	}
	if err := s.checkFamilyFits(ctx, sub, req.Plan); err != nil {
		return err
	}
	cust, err := s.customerFor(ctx, p.acct)
	if err != nil {
		return err
	}
	coupon := ""
	if s.cfg.Beta {
		coupon = "BETA"
	}
	var anchor time.Time
	if sub.Status == "trial" && sub.TrialEndsAt.Valid && parseTS(sub.TrialEndsAt.String).After(s.now()) {
		anchor = parseTS(sub.TrialEndsAt.String)
	}
	u, err := s.billing.CheckoutSubscribe(ctx, cust, sub, req.Plan, req.Period, coupon, anchor)
	if err != nil {
		return err
	}
	return ok(w, map[string]string{"url": u})
}

func (s *Service) checkFamilyFits(ctx context.Context, sub *subscription, plan string) error {
	pl, _ := planByID(plan)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE hub_id = ? AND closed_at IS NULL`, sub.HubID).Scan(&n); err != nil {
		return err
	}
	if n > pl.People {
		return apiErr(409, "too_many_members", fmt.Sprintf("%d people use this Hub. Remove family members first.", n))
	}
	return nil
}

func (s *Service) hChangePlan(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Plan, Period string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if _, err := checkPlan(req.Plan, req.Period); err != nil {
		return err
	}
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return err
	}
	if sub.Plan == req.Plan && sub.Period == req.Period {
		return s.writeSub(w, ctx, sub.ID, p.acct)
	}
	if err := s.checkFamilyFits(ctx, sub, req.Plan); err != nil {
		return err
	}
	switch {
	case sub.Status == "trial":
		// No payment yet: just switch what the trial is for.
	case sub.ProviderSubID.Valid && (sub.Status == "active" || sub.Status == "past_due" || sub.Status == "canceled"):
		if err := s.billing.ChangePlan(ctx, sub.ProviderSubID.String, req.Plan, req.Period); err != nil {
			return err
		}
	default:
		return apiErr(409, "conflict", "Subscribe again to choose a plan.")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET plan = ?, period = ?, updated_at = ? WHERE id = ?`, req.Plan, req.Period, ts(s.now()), sub.ID); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "plan_changed", sub.Plan+"/"+sub.Period+" → "+req.Plan+"/"+req.Period, s.clientIP(r))
	s.pushPlanSoon(sub.HubID)
	pl, _ := planByID(req.Plan)
	s.sendBilling(ctx, p.acct, "plan_changed", map[string]string{"Plan": pl.Name, "Period": req.Period})
	return s.writeSub(w, ctx, sub.ID, p.acct)
}

func (s *Service) hCancel(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req stepUpReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.stepUp(ctx, r, p, req.Password, req.code()); err != nil {
		return err
	}
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return err
	}
	now := s.now()
	switch {
	case sub.Status == "trial" && !sub.ProviderSubID.Valid:
		if err := s.toReadOnly(ctx, sub, "trial canceled", "read_only"); err != nil {
			return err
		}
	case sub.ProviderSubID.Valid && (sub.Status == "active" || sub.Status == "past_due"):
		if err := s.billing.Cancel(ctx, sub.ProviderSubID.String); err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET cancel_at_period_end = 1, status = CASE WHEN status = 'active' THEN 'canceled' ELSE status END, updated_at = ? WHERE id = ?`,
			ts(now), sub.ID); err != nil {
			return err
		}
		s.pushPlanSoon(sub.HubID)
	default:
		return apiErr(409, "conflict", "There's nothing to cancel.")
	}
	s.audit(ctx, p.acct.ID, "self", "subscription_canceled", "", s.clientIP(r))
	sub, _ = s.subscriptionByID(ctx, sub.ID)
	end := firstOf(sub.PeriodEndsAt.String, sub.ReadOnlyEndsAt.String)
	s.sendBilling(ctx, p.acct, "subscription_canceled", map[string]string{"Date": end})
	return s.writeSub(w, ctx, sub.ID, p.acct)
}

func (s *Service) hResume(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return err
	}
	if !sub.ProviderSubID.Valid || !sub.CancelAtPeriodEnd {
		return apiErr(409, "conflict", "Your plan isn't canceled.")
	}
	if err := s.billing.Resume(ctx, sub.ProviderSubID.String); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET cancel_at_period_end = 0, status = CASE WHEN status = 'canceled' THEN 'active' ELSE status END, updated_at = ? WHERE id = ?`,
		ts(s.now()), sub.ID); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "subscription_resumed", "", s.clientIP(r))
	s.pushPlanSoon(sub.HubID)
	return s.writeSub(w, ctx, sub.ID, p.acct)
}

func (s *Service) hPaymentMethod(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return err
	}
	if !sub.ProviderSubID.Valid {
		return apiErr(409, "conflict", "Subscribe first; you'll add a card at checkout.")
	}
	cust, err := s.customerFor(ctx, p.acct)
	if err != nil {
		return err
	}
	u, err := s.billing.CheckoutPaymentMethod(ctx, cust, sub)
	if err != nil {
		return err
	}
	return ok(w, map[string]string{"url": u})
}

// toReadOnly ends access: the Hub keeps the data for readOnlyDays.
func (s *Service) toReadOnly(ctx context.Context, sub *subscription, why, tmpl string) error {
	now := s.now()
	end := now.AddDate(0, 0, readOnlyDays)
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET status = 'read_only', read_only_ends_at = ?, grace_ends_at = NULL, cancel_at_period_end = 0, updated_at = ? WHERE id = ?`,
		ts(end), ts(now), sub.ID); err != nil {
		return err
	}
	s.audit(ctx, sub.AccountID, "system", "read_only", why, "")
	s.pushPlanSoon(sub.HubID)
	if a, err := getAccount(ctx, s.db, sub.AccountID); err == nil {
		s.sendBilling(ctx, a, tmpl, map[string]string{"Date": ts(end), "Link": s.cfg.URL + "/plan"})
	}
	return nil
}

// ─── webhooks ───

const webhookTolerance = 5 * time.Minute

func (s *Service) ensureWebhookSecret(ctx context.Context) error {
	if s.cfg.WebhookSecret != "" {
		return nil
	}
	v, err := s.db.getKV(ctx, "billing:webhook-secret")
	if err != nil {
		return err
	}
	if v == "" {
		v = token(32)
		if err := s.db.setKV(ctx, "billing:webhook-secret", v); err != nil {
			return err
		}
	}
	s.cfg.WebhookSecret = v
	return nil
}

func signWebhook(secret string, t int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "%d.", t)
	m.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", t, hex.EncodeToString(m.Sum(nil)))
}

func verifyWebhook(secret, header string, body []byte, now time.Time) bool {
	var t int64
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			t, _ = strconv.ParseInt(v, 10, 64)
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if t == 0 || now.Sub(time.Unix(t, 0)).Abs() > webhookTolerance {
		return false
	}
	want := signWebhook(secret, t, body)
	_, want, _ = strings.Cut(want, ",v1=")
	for _, sig := range sigs {
		if hmac.Equal([]byte(sig), []byte(want)) {
			return true
		}
	}
	return false
}

// Event is a provider webhook.
type Event struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"`
	Created int64     `json:"created"`
	Data    EventData `json:"data"`
}

// EventData carries the objects an event is about.
type EventData struct {
	Subscription  *EventSubscription `json:"subscription,omitempty"`
	PaymentMethod *PaymentMethod     `json:"paymentMethod,omitempty"`
	Invoice       *EventInvoice      `json:"invoice,omitempty"`
}

// EventSubscription is the provider's subscription.
type EventSubscription struct {
	ID                string `json:"id"`
	Reference         string `json:"reference"` // our subscription id
	Customer          string `json:"customer"`
	Plan              string `json:"plan"`
	Period            string `json:"period"`
	Status            string `json:"status"` // active | past_due | canceled
	CurrentPeriodEnd  string `json:"currentPeriodEnd"`
	CancelAtPeriodEnd bool   `json:"cancelAtPeriodEnd"`
	Coupon            string `json:"coupon,omitempty"`
}

// EventInvoice is a charge (or a failed attempt).
type EventInvoice struct {
	ID           string `json:"id"`
	Subscription string `json:"subscription"`
	Reference    string `json:"reference"`
	Description  string `json:"description"`
	PeriodStart  string `json:"periodStart"`
	PeriodEnd    string `json:"periodEnd"`
	Subtotal     int    `json:"subtotal"`
	Discount     int    `json:"discount"`
	Tax          int    `json:"tax"`
	Total        int    `json:"total"`
	Currency     string `json:"currency"`
	Status       string `json:"status"` // paid | failed | refunded
}

func (s *Service) hWebhook(w http.ResponseWriter, r *http.Request) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return apiErr(400, "invalid_request", "unreadable body")
	}
	if !verifyWebhook(s.cfg.WebhookSecret, r.Header.Get("Postern-Signature"), body, s.now()) {
		return apiErr(400, "invalid_request", "bad or stale signature")
	}
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" {
		return apiErr(400, "invalid_request", "bad event")
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT OR IGNORE INTO webhook_events(id, type, received_at) VALUES (?, ?, ?)`, ev.ID, ev.Type, ts(s.now()))
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return ok(w, map[string]bool{"duplicate": true})
	}
	if err := s.applyEvent(r.Context(), &ev); err != nil {
		_, _ = s.db.ExecContext(r.Context(), `DELETE FROM webhook_events WHERE id = ?`, ev.ID) // let the provider retry
		s.log.Error("webhook failed", "event", ev.ID, "type", ev.Type, "err", err)
		return err
	}
	return ok(w, map[string]bool{"received": true})
}

func (s *Service) subForEvent(ctx context.Context, ref, providerSub string) (*subscription, error) {
	if ref != "" {
		if sub, err := s.subscriptionByID(ctx, ref); err == nil {
			return sub, nil
		}
	}
	return scanSub(s.db.QueryRowContext(ctx, `SELECT `+subCols+` FROM subscriptions WHERE provider_subscription_id = ?`, providerSub))
}

func (s *Service) applyEvent(ctx context.Context, ev *Event) error {
	now := s.now()
	switch ev.Type {
	case "subscription.created", "subscription.updated", "subscription.past_due", "subscription.canceled":
		es := ev.Data.Subscription
		if es == nil {
			return errors.New("event without subscription")
		}
		sub, err := s.subForEvent(ctx, es.Reference, es.ID)
		if err != nil {
			return fmt.Errorf("unknown subscription %s/%s", es.Reference, es.ID)
		}
		if sub.Status == "deleted" {
			return nil
		}
		status := sub.Status
		grace := sub.GraceEndsAt
		roEnd := sub.ReadOnlyEndsAt
		switch es.Status {
		case "active":
			status, grace, roEnd = "active", sql.NullString{}, sql.NullString{}
			if es.CancelAtPeriodEnd {
				status = "canceled"
			}
		case "past_due":
			status = "past_due"
			if !grace.Valid {
				grace = sql.NullString{String: ts(now.AddDate(0, 0, graceDays)), Valid: true}
			}
		case "canceled":
			if sub.Status != "read_only" {
				status = "read_only"
				roEnd = sql.NullString{String: ts(now.AddDate(0, 0, readOnlyDays)), Valid: true}
			}
			grace = sql.NullString{}
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET provider_subscription_id = ?, plan = ?, period = ?, status = ?, period_ends_at = ?,
			cancel_at_period_end = ?, grace_ends_at = ?, read_only_ends_at = ?, coupon = ?, updated_at = ? WHERE id = ?`,
			es.ID, es.Plan, es.Period, status, nullStr(es.CurrentPeriodEnd), es.CancelAtPeriodEnd, grace, roEnd, nullStr(es.Coupon), ts(now), sub.ID); err != nil {
			return err
		}
		s.pushPlanSoon(sub.HubID)
		owner, err := getAccount(ctx, s.db, sub.AccountID)
		if err != nil {
			return nil
		}
		switch {
		case ev.Type == "subscription.created":
			s.audit(ctx, owner.ID, "system", "plan_changed", "subscribed "+es.Plan+"/"+es.Period, "")
			pl, _ := planByID(es.Plan)
			s.sendBilling(ctx, owner, "subscribed", map[string]string{"Plan": pl.Name, "Period": es.Period, "Date": es.CurrentPeriodEnd})
		case status == "past_due" && sub.Status != "past_due":
			s.sendBilling(ctx, owner, "payment_failed", map[string]string{"Date": grace.String, "Link": s.cfg.URL + "/billing"})
		case status == "read_only" && sub.Status != "read_only":
			s.audit(ctx, owner.ID, "system", "read_only", "subscription ended", "")
			s.sendBilling(ctx, owner, "read_only", map[string]string{"Date": roEnd.String, "Link": s.cfg.URL + "/plan"})
		}
	case "payment_method.updated":
		pm, es := ev.Data.PaymentMethod, ev.Data.Subscription
		if pm == nil || es == nil {
			return errors.New("event without payment method")
		}
		sub, err := s.subForEvent(ctx, es.Reference, es.ID)
		if err != nil {
			return fmt.Errorf("unknown subscription %s", es.ID)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET pm_brand = ?, pm_last4 = ?, pm_exp_month = ?, pm_exp_year = ?, updated_at = ? WHERE id = ?`,
			pm.Brand, pm.Last4, pm.ExpMonth, pm.ExpYear, ts(now), sub.ID); err != nil {
			return err
		}
		s.audit(ctx, sub.AccountID, "system", "payment_method_updated", pm.Brand+" ····"+pm.Last4, "")
	case "invoice.paid", "invoice.payment_failed", "refund.created":
		inv := ev.Data.Invoice
		if inv == nil {
			return errors.New("event without invoice")
		}
		sub, err := s.subForEvent(ctx, inv.Reference, inv.Subscription)
		if err != nil {
			return fmt.Errorf("unknown subscription %s", inv.Subscription)
		}
		return s.recordInvoice(ctx, sub, inv, ev.Type)
	default:
		s.log.Info("webhook ignored", "type", ev.Type)
	}
	return nil
}
