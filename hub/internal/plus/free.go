package plus

import (
	"context"
	"net/http"
	"time"
)

// Billing off (POSTERN_PLUS_BILLING=off, the default): Postern+ is free and
// invite-only. The billing code stays for later but is out of reach.

var errBillingOff = apiErr(404, "billing_off", "Postern+ is free right now: there is nothing to pay or manage.")

type noBilling struct{}

func (noBilling) Name() string                                       { return "off" }
func (noBilling) Customer(context.Context, *account) (string, error) { return "", errBillingOff }
func (noBilling) CheckoutSubscribe(context.Context, string, *subscription, string, string, string, time.Time) (string, error) {
	return "", errBillingOff
}
func (noBilling) CheckoutPaymentMethod(context.Context, string, *subscription) (string, error) {
	return "", errBillingOff
}
func (noBilling) ChangePlan(context.Context, string, string, string) error { return nil }
func (noBilling) Cancel(context.Context, string) error                     { return nil }
func (noBilling) CancelNow(context.Context, string) error                  { return nil }
func (noBilling) Resume(context.Context, string) error                     { return nil }
func (noBilling) Tick(context.Context)                                     {}

// paid refuses a billing endpoint while billing is off.
func (s *Service) paid(next http.Handler) http.Handler {
	if !s.cfg.Free() {
		return next
	}
	return s.wrap(func(http.ResponseWriter, *http.Request) error { return errBillingOff })
}

// liftBilling ends every trial, grace and read-only period left over from a
// run with billing, and marks all Hubs so they hear about it.
func (s *Service) liftBilling(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET status = 'active', trial_ends_at = NULL, period_ends_at = NULL, grace_ends_at = NULL,
		read_only_ends_at = NULL, cancel_at_period_end = 0, updated_at = ? WHERE status IN ('trial', 'past_due', 'canceled', 'read_only')`, ts(s.now())); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO kv(key, value) SELECT 'plan-dirty:' || id, '1' FROM hubs WHERE status <> 'deleted'`)
	return err
}
