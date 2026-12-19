package plus

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/version"
)

// The operator console. Operators see accounts, plans, Hub health and the
// audit log; never mail data (the service has none to show).

func (s *Service) ops(h func(w http.ResponseWriter, r *http.Request, p *principal) error) http.Handler {
	return s.authed(func(w http.ResponseWriter, r *http.Request, p *principal) error {
		if !p.acct.Operator {
			return apiErr(403, "forbidden", "This page is for Postern+ operators.")
		}
		if !s.cfg.Dev() && !p.acct.totpOn() {
			var n int
			_ = s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM passkeys WHERE account_id = ?`, p.acct.ID).Scan(&n)
			if n == 0 {
				return apiErr(403, "operator_2fa_required", "Turn on two-factor authentication to use the operator console.")
			}
		}
		return h(w, r, p)
	})
}

// OpsCustomer is one customer in the console.
type OpsCustomer struct {
	AccountID      string  `json:"accountId"`
	Email          string  `json:"email"`
	Name           string  `json:"name"`
	CreatedAt      string  `json:"createdAt"`
	Plan           *string `json:"plan"`
	Period         *string `json:"period"`
	Status         *string `json:"status"`
	HubID          *string `json:"hubId"`
	HubStatus      *string `json:"hubStatus"`
	SubscriptionID *string `json:"subscriptionId"`
	Role           string  `json:"role,omitempty"`
	Members        int     `json:"members"`
	Mailboxes      int     `json:"mailboxes"`
	StorageBytes   int64   `json:"storageBytes"`
	LastSeenAt     *string `json:"lastSeenAt"`
	Suspended      bool    `json:"suspended"`
	SuspendReason  string  `json:"suspendReason,omitempty"`
}

const opsCustomerQuery = `SELECT a.id, a.email, a.name, a.created_at, a.last_seen_at, a.suspended_at IS NOT NULL, COALESCE(a.suspend_reason, ''),
	COALESCE(a.hub_role, ''), h.id, h.status, COALESCE(h.mailboxes, 0), COALESCE(h.storage_bytes, 0),
	(SELECT COUNT(*) FROM accounts m WHERE m.hub_id = a.hub_id AND m.closed_at IS NULL),
	s.id, s.plan, s.period, s.status
	FROM accounts a
	LEFT JOIN hubs h ON h.id = a.hub_id
	LEFT JOIN subscriptions s ON s.id = (SELECT id FROM subscriptions WHERE hub_id = a.hub_id ORDER BY created_at DESC LIMIT 1)
	WHERE a.closed_at IS NULL`

func scanOpsCustomer(sc rowScanner) (*OpsCustomer, error) {
	var c OpsCustomer
	var last, hubID, hubStatus, subID, plan, period, status sql.NullString
	if err := sc.Scan(&c.AccountID, &c.Email, &c.Name, &c.CreatedAt, &last, &c.Suspended, &c.SuspendReason, &c.Role, &hubID, &hubStatus,
		&c.Mailboxes, &c.StorageBytes, &c.Members, &subID, &plan, &period, &status); err != nil {
		return nil, err
	}
	c.LastSeenAt, c.HubID, c.HubStatus, c.SubscriptionID = nullTS(last), nullTS(hubID), nullTS(hubStatus), nullTS(subID)
	c.Plan, c.Period, c.Status = nullTS(plan), nullTS(period), nullTS(status)
	return &c, nil
}

func (s *Service) opsCustomer(ctx context.Context, id string) (*OpsCustomer, error) {
	c, err := scanOpsCustomer(s.db.QueryRowContext(ctx, opsCustomerQuery+` AND a.id = ?`, id))
	if err != nil {
		return nil, apiErr(404, "not_found", "No such customer.")
	}
	return c, nil
}

func (s *Service) hOpsOverview(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	out := map[string]any{"version": version.Version}
	var customers, betaCodes int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE closed_at IS NULL`).Scan(&customers)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM beta_codes WHERE uses < max_uses AND (expires_at IS NULL OR expires_at > ?)`, ts(s.now())).Scan(&betaCodes)
	out["customers"], out["betaCodes"] = customers, betaCodes
	hubs := map[string]int{"running": 0, "stopped": 0, "failed": 0}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM hubs WHERE status IN ('running', 'stopped', 'failed') GROUP BY status`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var st string
		var n int
		if rows.Scan(&st, &n) == nil {
			hubs[st] = n
		}
	}
	rows.Close()
	out["hubs"] = hubs
	counts := map[string]int{}
	rows, err = s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM subscriptions GROUP BY status`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var st string
		var n int
		if rows.Scan(&st, &n) == nil {
			counts[st] = n
		}
	}
	rows.Close()
	out["trials"], out["active"], out["pastDue"], out["readOnly"] = counts["trial"], counts["active"]+counts["canceled"], counts["past_due"], counts["read_only"]
	return ok(w, out)
}

func (s *Service) hOpsCustomers(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	q := r.URL.Query()
	query := opsCustomerQuery
	var args []any
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		query += ` AND (a.email LIKE ? ESCAPE '\' OR a.name LIKE ? ESCAPE '\' OR a.id = ? OR a.hub_id = ?)`
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v) + "%"
		args = append(args, like, like, v, v)
	}
	switch st := q.Get("status"); st {
	case "":
	case "none":
		query += ` AND s.id IS NULL`
	case "suspended":
		query += ` AND a.suspended_at IS NOT NULL`
	default:
		query += ` AND s.status = ?`
		args = append(args, st)
	}
	if c := q.Get("cursor"); c != "" {
		at, id, _ := strings.Cut(c, "|")
		query += ` AND (a.created_at < ? OR (a.created_at = ? AND a.id < ?))`
		args = append(args, at, at, id)
	}
	query += ` ORDER BY a.created_at DESC, a.id DESC LIMIT 51`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []*OpsCustomer{}
	for rows.Next() {
		c, err := scanOpsCustomer(rows)
		if err != nil {
			return err
		}
		items = append(items, c)
	}
	var next *string
	if len(items) > 50 {
		items = items[:50]
		last := items[49]
		n := last.CreatedAt + "|" + last.AccountID
		next = &n
	}
	return ok(w, map[string]any{"items": items, "next": next})
}

func (s *Service) hOpsCustomer(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	c, err := s.opsCustomer(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	audit, err := s.auditFor(ctx, c.AccountID, 50)
	if err != nil {
		return err
	}
	invoices, err := s.invoicesFor(ctx, c.AccountID)
	if err != nil {
		return err
	}
	type member struct {
		AccountID string `json:"accountId"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		Role      string `json:"role"`
		JoinedAt  string `json:"joinedAt"`
	}
	members := []member{}
	if c.HubID != nil {
		rows, err := s.db.QueryContext(ctx, `SELECT id, name, email, COALESCE(hub_role, ''), created_at FROM accounts WHERE hub_id = ? AND closed_at IS NULL ORDER BY hub_role DESC, name`, *c.HubID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m member
			if rows.Scan(&m.AccountID, &m.Name, &m.Email, &m.Role, &m.JoinedAt) == nil {
				members = append(members, m)
			}
		}
		rows.Close()
	}
	return ok(w, struct {
		*OpsCustomer
		Audit    []AuditEntry `json:"audit"`
		Invoices []Invoice    `json:"invoices"`
		Members  []member     `json:"members"`
	}{c, audit, invoices, members})
}

func (s *Service) hOpsSuspend(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Reason string }
	if err := decode(r, &req); err != nil {
		return err
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return apiErr(400, "invalid_request", "Give a reason; the customer sees it.")
	}
	a, err := getAccount(ctx, s.db, r.PathValue("id"))
	if err != nil {
		return apiErr(404, "not_found", "No such customer.")
	}
	if a.ID == p.acct.ID {
		return apiErr(409, "conflict", "You can't suspend yourself.")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET suspended_at = ?, suspend_reason = ? WHERE id = ?`, ts(s.now()), reason, a.ID); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ?`, a.ID)
	if a.HubID.Valid && a.isOwner() {
		if err := s.pushPlan(ctx, a.HubID.String); err != nil {
			s.log.Warn("read-only for a suspended account failed", "hub", a.HubID.String, "err", err)
		}
		if h, err := s.getHub(ctx, a.HubID.String); err == nil && h.Status == "running" {
			if err := s.prov.Stop(ctx, h); err != nil {
				s.log.Warn("stopping a suspended Hub failed", "hub", h.ID, "err", err)
			} else {
				s.setHubStatus(ctx, h.ID, "stopped", "suspended")
			}
		}
	} else if a.HubID.Valid && a.HubUserID.Valid {
		if c, err := s.hubClientFor(ctx, a.HubID.String); err == nil {
			_ = c.do(ctx, "PATCH", "/hosted/v1/users/"+a.HubUserID.String, map[string]bool{"disabled": true}, nil)
		}
	}
	s.audit(ctx, a.ID, "operator:"+p.acct.ID, "suspended", reason, s.clientIP(r))
	s.send(ctx, a.Email, a.Lang, "suspended", map[string]string{"Reason": reason})
	c, err := s.opsCustomer(ctx, a.ID)
	if err != nil {
		return err
	}
	return ok(w, c)
}

func (s *Service) hOpsResume(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	a, err := getAccount(ctx, s.db, r.PathValue("id"))
	if err != nil {
		return apiErr(404, "not_found", "No such customer.")
	}
	if !a.SuspendedAt.Valid {
		return apiErr(409, "conflict", "This account isn't suspended.")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET suspended_at = NULL, suspend_reason = NULL WHERE id = ?`, a.ID); err != nil {
		return err
	}
	if a.HubID.Valid && a.isOwner() {
		if h, err := s.getHub(ctx, a.HubID.String); err == nil && h.Status == "stopped" {
			if err := s.prov.Restart(ctx, h); err != nil {
				return err
			}
			c, err := s.newHubClient(h)
			if err == nil {
				err = s.waitHub(ctx, c)
			}
			if err != nil {
				s.setHubStatus(ctx, h.ID, "failed", err.Error())
				return apiErr(503, "hub_unavailable", "The Hub didn't start: "+err.Error())
			}
			s.setHubStatus(ctx, h.ID, "running", "")
		}
		s.pushPlanSoon(a.HubID.String)
	} else if a.HubID.Valid && a.HubUserID.Valid {
		if c, err := s.hubClientFor(ctx, a.HubID.String); err == nil {
			_ = c.do(ctx, "PATCH", "/hosted/v1/users/"+a.HubUserID.String, map[string]bool{"disabled": false}, nil)
		}
	}
	s.audit(ctx, a.ID, "operator:"+p.acct.ID, "resumed", "", s.clientIP(r))
	s.send(ctx, a.Email, a.Lang, "unsuspended", nil)
	c, err := s.opsCustomer(ctx, a.ID)
	if err != nil {
		return err
	}
	return ok(w, c)
}

func (s *Service) hOpsPlan(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct {
		Plan, Period, Status, TrialEndsAt *string
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, r.PathValue("id"))
	if err != nil || !a.HubID.Valid {
		return apiErr(404, "not_found", "This customer has no plan.")
	}
	sub, err := s.subscriptionForHub(ctx, a.HubID.String)
	if err != nil {
		return apiErr(404, "not_found", "This customer has no plan.")
	}
	plan, period, status := sub.Plan, sub.Period, sub.Status
	if req.Plan != nil {
		plan = *req.Plan
	}
	if req.Period != nil {
		period = *req.Period
	}
	if _, err := checkPlan(plan, period); err != nil {
		return err
	}
	if err := s.checkFamilyFits(ctx, sub, plan); err != nil {
		return err
	}
	trial := sub.TrialEndsAt
	if req.TrialEndsAt != nil {
		t, err := time.Parse(time.RFC3339, *req.TrialEndsAt)
		if err != nil {
			return apiErr(400, "invalid_request", "trialEndsAt must be an RFC 3339 time.")
		}
		trial = sql.NullString{String: ts(t), Valid: true}
		if status == "read_only" && t.After(s.now()) && !sub.ProviderSubID.Valid {
			status = "trial"
		}
	}
	if req.Status != nil {
		switch *req.Status {
		case "trial", "active", "read_only":
			status = *req.Status
		default:
			return apiErr(400, "invalid_request", "Status can be trial, active (a free plan) or read_only.")
		}
	}
	var ro sql.NullString
	if status == "read_only" {
		ro = sub.ReadOnlyEndsAt
		if !ro.Valid {
			ro = sql.NullString{String: ts(s.now().AddDate(0, 0, readOnlyDays)), Valid: true}
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET plan = ?, period = ?, status = ?, trial_ends_at = ?, read_only_ends_at = ?, grace_ends_at = NULL, updated_at = ? WHERE id = ?`,
		plan, period, status, trial, ro, ts(s.now()), sub.ID); err != nil {
		return err
	}
	if sub.ProviderSubID.Valid && (plan != sub.Plan || period != sub.Period) {
		if err := s.billing.ChangePlan(ctx, sub.ProviderSubID.String, plan, period); err != nil {
			return err
		}
	}
	s.audit(ctx, a.ID, "operator:"+p.acct.ID, "plan_changed", plan+"/"+period+" "+status, s.clientIP(r))
	s.pushPlanSoon(sub.HubID)
	c, err := s.opsCustomer(ctx, a.ID)
	if err != nil {
		return err
	}
	return ok(w, c)
}

func (s *Service) hOpsResend(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	a, err := getAccount(ctx, s.db, r.PathValue("id"))
	if err != nil {
		return apiErr(404, "not_found", "No such customer.")
	}
	if !a.PendingEmail.Valid {
		return apiErr(409, "conflict", "Nothing to resend: this account has no unconfirmed email address.")
	}
	code := sixDigits()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM flows WHERE kind = 'email' AND account_id = ?`, a.ID)
	if err := s.putFlow(ctx, "email", "email:"+a.ID, a.ID, a.PendingEmail.String, emailChangeFlow{Email: a.PendingEmail.String, CodeHash: hashToken(code)}, time.Hour); err != nil {
		return err
	}
	s.send(ctx, a.PendingEmail.String, a.Lang, "email_code", map[string]string{"Code": code})
	s.audit(ctx, a.ID, "operator:"+p.acct.ID, "verification_resent", a.PendingEmail.String, s.clientIP(r))
	return ok(w, map[string]any{})
}

func (s *Service) hOpsHubs(w http.ResponseWriter, r *http.Request, p *principal) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT h.id, COALESCE(a.email, ''), h.status, h.health_ok, COALESCE(h.version, ''), h.users, h.mailboxes, h.storage_bytes,
		h.index_locked, h.checked_at, COALESCE(h.health_error, h.error, '') FROM hubs h LEFT JOIN accounts a ON a.id = h.owner_account_id
		WHERE h.status <> 'deleted' ORDER BY h.created_at DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type health struct {
		OK           bool   `json:"ok"`
		Version      string `json:"version"`
		Users        int    `json:"users"`
		Mailboxes    int    `json:"mailboxes"`
		StorageBytes int64  `json:"storageBytes"`
		IndexLocked  bool   `json:"indexLocked"`
		CheckedAt    string `json:"checkedAt"`
		Error        string `json:"error,omitempty"`
	}
	type hub struct {
		ID         string  `json:"id"`
		OwnerEmail string  `json:"ownerEmail"`
		Status     string  `json:"status"`
		URL        string  `json:"url"`
		Health     *health `json:"health"`
	}
	out := []hub{}
	for rows.Next() {
		var x hub
		var hl health
		var checked sql.NullString
		if err := rows.Scan(&x.ID, &x.OwnerEmail, &x.Status, &hl.OK, &hl.Version, &hl.Users, &hl.Mailboxes, &hl.StorageBytes, &hl.IndexLocked, &checked, &hl.Error); err != nil {
			return err
		}
		if checked.Valid {
			hl.CheckedAt = checked.String
			x.Health = &hl
		}
		if h, err := s.getHub(r.Context(), x.ID); err == nil {
			x.URL = s.prov.PublicURL(h)
		}
		out = append(out, x)
	}
	return ok(w, out)
}

func (s *Service) hOpsRestart(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	h, err := s.getHub(ctx, r.PathValue("id"))
	if err != nil || h.Status == "deleted" || h.Status == "deleting" {
		return apiErr(404, "not_found", "No such Hub.")
	}
	if h.Status == "failed" || h.Status == "provisioning" {
		s.goProvision(h.ID, h.OwnerAccountID)
	} else {
		if err := s.prov.Restart(ctx, h); err != nil {
			return err
		}
		c, err := s.newHubClient(h)
		if err == nil {
			err = s.waitHub(ctx, c)
		}
		if err != nil {
			s.setHubStatus(ctx, h.ID, "failed", err.Error())
			return apiErr(503, "hub_unavailable", "The Hub didn't come back: "+err.Error())
		}
		s.setHubStatus(ctx, h.ID, "running", "")
		s.pushPlanSoon(h.ID)
	}
	s.audit(ctx, h.OwnerAccountID, "operator:"+p.acct.ID, "hub_restarted", h.ID, s.clientIP(r))
	return ok(w, map[string]any{})
}

// BetaCode is a sign-up code for the beta.
type BetaCode struct {
	Code      string  `json:"code"`
	Note      string  `json:"note"`
	MaxUses   int     `json:"maxUses"`
	Uses      int     `json:"uses"`
	CreatedAt string  `json:"createdAt"`
	ExpiresAt *string `json:"expiresAt"`
}

func (s *Service) betaCodeUsable(ctx context.Context, code string) bool {
	if code == "" {
		return false
	}
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM beta_codes WHERE code = ? AND uses < max_uses AND (expires_at IS NULL OR expires_at > ?)`, code, ts(s.now())).Scan(&n)
	return n > 0
}

// AddBetaCode creates a beta code (also used by the CLI).
func (s *Service) AddBetaCode(ctx context.Context, code, note string, maxUses int, expires *time.Time) (*BetaCode, error) {
	code = normalizeCode(code)
	if code == "" {
		code = accessCode()
	}
	if len(code) < 8 || len(code) > 40 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		return nil, apiErr(400, "invalid_request", "A code has 8–40 letters, digits, - or _.")
	}
	if maxUses < 1 {
		maxUses = 1
	}
	b := &BetaCode{Code: code, Note: strings.TrimSpace(note), MaxUses: maxUses, CreatedAt: ts(s.now())}
	var exp any
	if expires != nil {
		e := ts(*expires)
		b.ExpiresAt, exp = &e, e
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO beta_codes(code, note, max_uses, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`, b.Code, b.Note, b.MaxUses, b.CreatedAt, exp); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "PRIMARY") {
			return nil, apiErr(409, "conflict", "That code exists already.")
		}
		return nil, err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM kv WHERE key = ?`, "revoked-code:"+b.Code)
	return b, nil
}

// BetaCodes lists all sign-up codes, newest first.
func (s *Service) BetaCodes(ctx context.Context) ([]BetaCode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code, note, max_uses, uses, created_at, expires_at FROM beta_codes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BetaCode{}
	for rows.Next() {
		var b BetaCode
		var exp sql.NullString
		if err := rows.Scan(&b.Code, &b.Note, &b.MaxUses, &b.Uses, &b.CreatedAt, &exp); err != nil {
			return nil, err
		}
		b.ExpiresAt = nullTS(exp)
		out = append(out, b)
	}
	return out, rows.Err()
}

// RevokeBetaCode removes a code for good: one listed in POSTERN_PLUS_BETA_CODES
// doesn't come back at the next start. Accounts made with it stay.
func (s *Service) RevokeBetaCode(ctx context.Context, code string) error {
	code = normalizeCode(code)
	res, err := s.db.ExecContext(ctx, `DELETE FROM beta_codes WHERE code = ?`, code)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(404, "not_found", "No such code.")
	}
	return s.db.setKV(ctx, "revoked-code:"+code, "1")
}

func (s *Service) hOpsBetaCodes(w http.ResponseWriter, r *http.Request, p *principal) error {
	out, err := s.BetaCodes(r.Context())
	if err != nil {
		return err
	}
	return ok(w, out)
}

func (s *Service) hOpsBetaCodeAdd(w http.ResponseWriter, r *http.Request, p *principal) error {
	var req struct {
		Code      string  `json:"code"`
		Note      string  `json:"note"`
		MaxUses   int     `json:"maxUses"`
		ExpiresAt *string `json:"expiresAt"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	var exp *time.Time
	if req.ExpiresAt != nil && *req.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			if t, err = time.Parse("2006-01-02", *req.ExpiresAt); err != nil {
				return apiErr(400, "invalid_request", "expiresAt must be a date.")
			}
		}
		exp = &t
	}
	b, err := s.AddBetaCode(r.Context(), req.Code, req.Note, req.MaxUses, exp)
	if err != nil {
		return err
	}
	s.audit(r.Context(), p.acct.ID, "operator:"+p.acct.ID, "beta_code_added", b.Code, s.clientIP(r))
	return writeJSON(w, http.StatusCreated, b)
}

func (s *Service) hOpsBetaCodeDelete(w http.ResponseWriter, r *http.Request, p *principal) error {
	code := normalizeCode(r.PathValue("code"))
	if err := s.RevokeBetaCode(r.Context(), code); err != nil {
		return err
	}
	s.audit(r.Context(), p.acct.ID, "operator:"+p.acct.ID, "beta_code_revoked", code, s.clientIP(r))
	return noContent(w)
}

func (s *Service) hOpsAudit(w http.ResponseWriter, r *http.Request, p *principal) error {
	q := `SELECT x.id, x.at, x.action, x.detail, x.ip, x.actor, COALESCE(a.email, '') FROM audit x LEFT JOIN accounts a ON a.id = x.account_id`
	var args []any
	if c := r.URL.Query().Get("cursor"); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil {
			return apiErr(400, "invalid_request", "bad cursor")
		}
		q += ` WHERE x.id < ?`
		args = append(args, n)
	}
	rows, err := s.db.QueryContext(r.Context(), q+` ORDER BY x.id DESC LIMIT 101`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Action, &e.Detail, &e.IP, &e.Actor, &e.AccountEmail); err != nil {
			return err
		}
		items = append(items, e)
	}
	var next *string
	if len(items) > 100 {
		items = items[:100]
		n := strconv.FormatInt(items[99].ID, 10)
		next = &n
	}
	return ok(w, map[string]any{"items": items, "next": next})
}

func (s *Service) hOpsDevClock(w http.ResponseWriter, r *http.Request, p *principal) error {
	if !s.cfg.Dev() {
		return apiErr(404, "not_found", "Not found")
	}
	var req struct{ SubscriptionID, Event string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.devClock(r.Context(), req.SubscriptionID, req.Event); err != nil {
		return err
	}
	return s.writeSub(w, r.Context(), req.SubscriptionID, nil)
}

// SetOperator marks an account as an operator (CLI).
func (s *Service) SetOperator(ctx context.Context, email string, on bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET operator = ? WHERE email = ? AND closed_at IS NULL`, on, normalizeEmail(email))
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(404, "not_found", "No account with that email address. Sign up first.")
	}
	s.audit(ctx, "", "cli", "operator", email+" "+strconv.FormatBool(on), "")
	return nil
}
