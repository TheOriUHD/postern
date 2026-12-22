package plus

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/hostedauth"
)

// ─── plans ───

// Plan is a plan the portal sells.
type Plan struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	People    int            `json:"people"`
	Mailboxes int            `json:"mailboxes"`
	StorageGB int            `json:"storageGb"`
	Prices    map[string]int `json:"prices"` // cents, VAT included
	Currency  string         `json:"currency"`
}

var plans = []Plan{
	{ID: "plus", Name: "Postern+", People: 1, Mailboxes: 15, StorageGB: 15, Prices: map[string]int{"month": 400, "year": 4000}, Currency: "EUR"},
	{ID: "family", Name: "Postern+ Family", People: 6, Mailboxes: 40, StorageGB: 60, Prices: map[string]int{"month": 800, "year": 8000}, Currency: "EUR"},
}

const (
	trialDays     = 30
	graceDays     = 7
	readOnlyDays  = 14
	inviteDays    = 7
	exportDays    = 7
	backupDays    = 30
	familyMaxSeat = 6
)

func planByID(id string) (Plan, bool) {
	for _, p := range plans {
		if p.ID == id {
			return p, true
		}
	}
	return Plan{}, false
}

func checkPlan(plan, period string) (Plan, error) {
	p, found := planByID(plan)
	if !found {
		return p, apiErr(400, "invalid_request", "Choose the Postern+ or the Family plan.")
	}
	if period != "month" && period != "year" {
		return p, apiErr(400, "invalid_request", "Choose monthly or yearly.")
	}
	return p, nil
}

func (s *Service) hConfig(w http.ResponseWriter, r *http.Request) error {
	shown, days := plans, trialDays
	if s.cfg.Free() { // limits only, nothing to buy
		shown, days = append([]Plan(nil), plans...), 0
		for i := range shown {
			shown[i].Prices = map[string]int{}
		}
	}
	out := map[string]any{
		"env": s.cfg.Env, "beta": s.cfg.Beta, "passkeys": s.wa != nil, "plans": shown, "trialDays": days, "billing": !s.cfg.Free(),
		"webAppHint": "Your Hub's web app", "downloads": s.cfg.Downloads, "siteUrl": s.cfg.SiteURL,
		"legal": s.cfg.Legal, "fakeBilling": s.cfg.Billing == "fake",
	}
	if s.cfg.TurnstileSiteKey != "" {
		out["turnstileSiteKey"] = s.cfg.TurnstileSiteKey
	}
	if s.cfg.WebmailURL != "" {
		out["webmailUrl"] = s.cfg.WebmailURL
	}
	return ok(w, out)
}

// ─── hubs ───

type hubRow struct {
	ID, OwnerAccountID, Status string
	Secret                     []byte
	Port                       sql.NullInt64
	Error, Version             sql.NullString
	Users, Mailboxes           int
	StorageBytes               int64
	IndexLocked, HealthOK      bool
	HealthError, CheckedAt     sql.NullString
	CreatedAt                  string
}

const hubCols = `id, owner_account_id, status, secret, port, error, version, users, mailboxes, storage_bytes, index_locked, health_ok, health_error, checked_at, created_at`

func scanHub(sc rowScanner) (*hubRow, error) {
	var h hubRow
	var il, hok int
	if err := sc.Scan(&h.ID, &h.OwnerAccountID, &h.Status, &h.Secret, &h.Port, &h.Error, &h.Version, &h.Users, &h.Mailboxes, &h.StorageBytes,
		&il, &hok, &h.HealthError, &h.CheckedAt, &h.CreatedAt); err != nil {
		return nil, err
	}
	h.IndexLocked, h.HealthOK = il != 0, hok != 0
	return &h, nil
}

func (s *Service) getHub(ctx context.Context, id string) (*hubRow, error) {
	if id == "" {
		return nil, sql.ErrNoRows
	}
	return scanHub(s.db.QueryRowContext(ctx, `SELECT `+hubCols+` FROM hubs WHERE id = ?`, id))
}

func (s *Service) hubSecret(h *hubRow) (string, error) {
	b, err := s.keys.open(h.Secret, "hub-secret:"+h.ID)
	return string(b), err
}

func (s *Service) setHubStatus(ctx context.Context, id, status, errMsg string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE hubs SET status = ?, error = ?, updated_at = ? WHERE id = ?`, status, nullStr(errMsg), ts(s.now()), id)
	if status != "running" {
		s.hubMu.Lock()
		delete(s.hubClients, id)
		s.hubMu.Unlock()
		forgetWebmailHub(id)
	}
}

// hubClient talks to a Hub's /hosted/v1 API with its shared secret.
type hubClient struct {
	base   string
	secret string
	http   *http.Client
}

// hubError is an error answer from a Hub.
type hubError struct {
	Status  int
	Code    string
	Message string
}

func (e *hubError) Error() string {
	return fmt.Sprintf("hub answered %d %s: %s", e.Status, e.Code, e.Message)
}

func (s *Service) hubClientFor(ctx context.Context, id string) (*hubClient, error) {
	s.hubMu.Lock()
	c := s.hubClients[id]
	s.hubMu.Unlock()
	if c != nil {
		return c, nil
	}
	h, err := s.getHub(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.newHubClient(h)
}

func (s *Service) newHubClient(h *hubRow) (*hubClient, error) {
	secret, err := s.hubSecret(h)
	if err != nil {
		return nil, err
	}
	base, rt := s.prov.Transport(h)
	c := &hubClient{base: base, secret: secret, http: &http.Client{Transport: rt, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	s.hubMu.Lock()
	s.hubClients[h.ID] = c
	s.hubMu.Unlock()
	return c, nil
}

func (c *hubClient) raw(ctx context.Context, method, path string, body any, hdr map[string]string) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(path, "/hosted/") {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	req.Header.Set("User-Agent", "postern-plus")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		he := &hubError{Status: resp.StatusCode}
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil {
			he.Code, he.Message = e.Error.Code, e.Error.Message
		}
		return nil, he
	}
	return resp, nil
}

func (c *hubClient) do(ctx context.Context, method, path string, body, out any) error {
	return c.doH(ctx, method, path, body, out, nil)
}

func (c *hubClient) doH(ctx context.Context, method, path string, body, out any, hdr map[string]string) error {
	resp, err := c.raw(ctx, method, path, body, hdr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// hubUnavailable turns a Hub error into an answer for the portal: the Hub's
// own 4xx answers pass through, anything else is 503 hub_unavailable.
func hubUnavailable(err error) error {
	var he *hubError
	if errors.As(err, &he) && he.Status < 500 && he.Code != "" {
		if he.Status == http.StatusLocked {
			return apiErr(423, "locked", "Your Hub is locked. Unlock it with your encryption password first.")
		}
		e := apiErr(he.Status, he.Code, he.Message)
		return e
	}
	return apiErr(503, "hub_unavailable", "Your Hub isn't reachable right now. Try again in a minute.")
}

// ─── creating a Hub (choosing a plan) ───

func (s *Service) hCreateHub(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Plan, Period string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if s.cfg.Free() {
		// Nothing to choose: every new Hub is a one-person Hub.
		req.Plan, req.Period = "plus", "month"
	}
	if _, err := checkPlan(req.Plan, req.Period); err != nil {
		return err
	}
	a := p.acct
	if a.HubID.Valid {
		h, err := s.getHub(ctx, a.HubID.String)
		if err == nil && h.Status == "failed" && a.HubRole.String == "owner" {
			s.goProvision(h.ID, a.ID)
			return s.writeSession(w, ctx, a, http.StatusAccepted)
		}
		return apiErr(409, "conflict", "You already have a Hub.")
	}
	if s.cfg.Free() {
		// Accounts made from a family invite never had an access code, so no Hub of their own.
		var viaInvite bool
		if err := s.db.QueryRowContext(ctx, `SELECT via_invite FROM accounts WHERE id = ?`, a.ID).Scan(&viaInvite); err != nil {
			return err
		}
		if viaInvite {
			return apiErr(403, "access_code_required", "Your account came from a family invite. To get your own Hub, delete it and sign up with an access code.")
		}
	}
	secret := token(32)
	id := newHubID()
	sealed, err := s.keys.seal([]byte(secret), "hub-secret:"+id)
	if err != nil {
		return err
	}
	now := s.now()
	subID := newID("sub")
	status, trialEnd := "trial", any(ts(now.AddDate(0, 0, trialDays)))
	if s.cfg.Free() {
		status, trialEnd = "active", nil
	}
	err = s.db.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE accounts SET hub_id = ?, hub_role = 'owner', updated_at = ? WHERE id = ? AND hub_id IS NULL`, id, ts(now), a.ID)
		if err != nil {
			return err
		}
		if rowsAffected(res) == 0 {
			return apiErr(409, "conflict", "You already have a Hub.")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO hubs(id, owner_account_id, status, secret, created_at, updated_at) VALUES (?, ?, 'provisioning', ?, ?, ?)`,
			id, a.ID, sealed, ts(now), ts(now)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO subscriptions(id, account_id, hub_id, plan, period, status, trial_ends_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, subID, a.ID, id, req.Plan, req.Period, status, trialEnd, ts(now), ts(now))
		return err
	})
	if err != nil {
		return err
	}
	s.audit(ctx, a.ID, "self", "plan_changed", status+" "+req.Plan+"/"+req.Period, s.clientIP(r))
	s.goProvision(id, a.ID)
	a, err = getAccount(ctx, s.db, a.ID)
	if err != nil {
		return err
	}
	return s.writeSession(w, ctx, a, http.StatusAccepted)
}

func (s *Service) goProvision(hubID, ownerID string) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
		defer cancel()
		if err := s.provision(ctx, hubID, ownerID); err != nil {
			s.log.Error("provisioning failed", "hub", hubID, "err", err)
			s.setHubStatus(context.Background(), hubID, "failed", err.Error())
		}
	}()
}

// provision creates and starts the Hub, creates the owner's user on it and
// pushes the plan. It is safe to run again after a failure.
func (s *Service) provision(ctx context.Context, hubID, ownerID string) error {
	s.setHubStatus(ctx, hubID, "provisioning", "")
	h, err := s.getHub(ctx, hubID)
	if err != nil {
		return err
	}
	secret, err := s.hubSecret(h)
	if err != nil {
		return err
	}
	if err := s.prov.Create(ctx, h, secret); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if h, err = s.getHub(ctx, hubID); err != nil { // the port may be new
		return err
	}
	c, err := s.newHubClient(h)
	if err != nil {
		return err
	}
	if err := s.waitHub(ctx, c); err != nil {
		return err
	}
	if err := s.pushPlan(ctx, hubID); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	owner, err := getAccount(ctx, s.db, ownerID)
	if err != nil {
		return err
	}
	if !owner.HubUserID.Valid {
		if err := s.createHubUser(ctx, c, owner); err != nil {
			return fmt.Errorf("owner: %w", err)
		}
		if err := s.pushPlan(ctx, hubID); err != nil { // with the owner's user id
			return fmt.Errorf("plan: %w", err)
		}
	}
	s.setHubStatus(ctx, hubID, "running", "")
	s.log.Info("hub ready", "hub", hubID)
	return nil
}

func (s *Service) waitHub(ctx context.Context, c *hubClient) error {
	var last error
	for i := 0; i < 120; i++ {
		var st struct{ OK bool }
		if last = c.do(ctx, "GET", "/hosted/v1/status", nil, &st); last == nil && st.OK {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the Hub didn't start: %w", last)
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("the Hub didn't start: %w", last)
}

func (s *Service) createHubUser(ctx context.Context, c *hubClient, a *account) error {
	var out struct{ ID string }
	if err := c.do(ctx, "POST", "/hosted/v1/users", map[string]string{"email": a.Email, "name": a.Name, "subject": a.ID}, &out); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET hub_user_id = ?, updated_at = ? WHERE id = ?`, out.ID, ts(s.now()), a.ID)
	return err
}

// hubPlan is what the Hub enforces (platform.HostedPlan).
type hubPlan struct {
	Plan         string `json:"plan"`
	Status       string `json:"status"`
	TrialEndsAt  string `json:"trialEndsAt,omitempty"`
	PeriodEndsAt string `json:"periodEndsAt,omitempty"`
	Limits       struct {
		Users        int   `json:"users"`
		Mailboxes    int   `json:"mailboxes"`
		StorageBytes int64 `json:"storageBytes"`
	} `json:"limits"`
	OwnerUserID string `json:"ownerUserId,omitempty"`
	Free        bool   `json:"free,omitempty"` // billing is off: apps show no plan
}

// planFor is what a Hub should enforce. A suspended owner makes the Hub
// read-only too.
func (s *Service) planFor(ctx context.Context, hubID string) (*hubPlan, error) {
	sub, err := s.subscriptionForHub(ctx, hubID)
	if err != nil {
		return nil, err
	}
	pl, _ := planByID(sub.Plan)
	hp := &hubPlan{Plan: sub.Plan, Status: hubPlanStatus(sub.Status), Free: s.cfg.Free()}
	if owner, err := getAccount(ctx, s.db, sub.AccountID); err == nil {
		hp.OwnerUserID = owner.HubUserID.String
		if owner.SuspendedAt.Valid {
			hp.Status = "read_only"
		}
	}
	if sub.TrialEndsAt.Valid {
		hp.TrialEndsAt = sub.TrialEndsAt.String
	}
	if sub.PeriodEndsAt.Valid {
		hp.PeriodEndsAt = sub.PeriodEndsAt.String
	}
	hp.Limits.Users, hp.Limits.Mailboxes, hp.Limits.StorageBytes = pl.People, pl.Mailboxes, int64(pl.StorageGB)*1_000_000_000
	return hp, nil
}

// pushPlan sends the plan to the Hub.
func (s *Service) pushPlan(ctx context.Context, hubID string) error {
	hp, err := s.planFor(ctx, hubID)
	if err != nil {
		return err
	}
	c, err := s.hubClientFor(ctx, hubID)
	if err != nil {
		return err
	}
	return c.do(ctx, "PUT", "/hosted/v1/plan", hp, nil)
}

// pushPlanSoon pushes the plan in the background (logged on failure; the
// health check pushes again).
func (s *Service) pushPlanSoon(hubID string) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
		defer cancel()
		if err := s.pushPlan(ctx, hubID); err != nil {
			s.log.Warn("pushing the plan failed", "hub", hubID, "err", err)
			_, _ = s.db.ExecContext(context.Background(), `INSERT INTO kv(key, value) VALUES(?, '1') ON CONFLICT(key) DO NOTHING`, "plan-dirty:"+hubID)
		}
	}()
}

// ─── encryption relay ───

func (s *Service) hubOf(ctx context.Context, a *account) (*hubRow, *hubClient, error) {
	if !a.HubID.Valid || !a.HubUserID.Valid {
		return nil, nil, errNoHub
	}
	h, err := s.getHub(ctx, a.HubID.String)
	if err != nil {
		return nil, nil, errNoHub
	}
	if h.Status != "running" {
		return nil, nil, apiErr(503, "hub_unavailable", "Your Hub isn't running right now. Try again in a minute.")
	}
	c, err := s.hubClientFor(ctx, h.ID)
	return h, c, err
}

func (s *Service) hEncryption(w http.ResponseWriter, r *http.Request, p *principal) error {
	_, c, err := s.hubOf(r.Context(), p.acct)
	if err != nil {
		return err
	}
	var e struct {
		Enabled          bool            `json:"enabled"`
		Locked           bool            `json:"locked"`
		KDF              json.RawMessage `json:"kdf,omitempty"`
		WrappedK         string          `json:"wrappedK,omitempty"`
		WrappedKRecovery string          `json:"wrappedKRecovery,omitempty"`
		WrappedDEK       string          `json:"wrappedDek,omitempty"`
		UserID           string          `json:"userId"`
	}
	if err := c.do(r.Context(), "GET", "/hosted/v1/users/"+p.acct.HubUserID.String+"/encryption", nil, &e); err != nil {
		return hubUnavailable(err)
	}
	out := map[string]any{"set": e.Enabled, "locked": e.Locked, "hubUserId": e.UserID}
	if e.Enabled {
		out["kdf"], out["wrappedK"], out["wrappedKRecovery"], out["wrappedDek"] = e.KDF, e.WrappedK, e.WrappedKRecovery, e.WrappedDEK
	}
	if e.Enabled != p.acct.EncryptionSetAt.Valid {
		s.markEncryption(r.Context(), p.acct.ID, e.Enabled)
	}
	return ok(w, out)
}

func (s *Service) markEncryption(ctx context.Context, accountID string, set bool) {
	if set {
		_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET encryption_set_at = COALESCE(encryption_set_at, ?) WHERE id = ?`, ts(s.now()), accountID)
	} else {
		_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET encryption_set_at = NULL WHERE id = ?`, accountID)
	}
}

func (s *Service) hEncryptionSetup(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var body map[string]any
	if err := decode(r, &body); err != nil {
		return err
	}
	_, c, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	if err := c.do(ctx, "POST", "/hosted/v1/users/"+p.acct.HubUserID.String+"/encryption", body, nil); err != nil {
		var he *hubError
		if errors.As(err, &he) && he.Status == http.StatusConflict {
			return apiErr(409, "conflict", "Your encryption password is already set.")
		}
		return hubUnavailable(err)
	}
	s.markEncryption(ctx, p.acct.ID, true)
	s.audit(ctx, p.acct.ID, "self", "encryption_set", "", s.clientIP(r))
	return ok(w, map[string]bool{"encryptionSet": true})
}

func (s *Service) hEncryptionPassword(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var body map[string]any
	if err := decode(r, &body); err != nil {
		return err
	}
	_, c, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	if err := c.do(ctx, "POST", "/hosted/v1/users/"+p.acct.HubUserID.String+"/encryption/password", body, nil); err != nil {
		var he *hubError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			e := apiErr(403, "reauth_required", "That encryption password isn't right.")
			e.Details = map[string]bool{"password": true}
			return e
		}
		return hubUnavailable(err)
	}
	s.audit(ctx, p.acct.ID, "self", "encryption_password_changed", "", s.clientIP(r))
	s.send(ctx, p.acct.Email, p.acct.Lang, "encryption_changed", nil)
	return ok(w, map[string]any{})
}

// The recovery-key flow uses the Hub's own endpoints (as an app would).
func (s *Service) hEncryptionRecoverBegin(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ RecoveryAuth string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.limit(s.limits.codes, "recover:"+p.acct.ID); err != nil {
		return err
	}
	_, c, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	var out map[string]any
	if err := c.doH(ctx, "POST", "/api/v1/auth/recover/begin", map[string]string{"email": p.acct.Email, "recoveryAuth": req.RecoveryAuth}, &out,
		map[string]string{"X-MC-Client": "web"}); err != nil {
		var he *hubError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return apiErr(403, "forbidden", "That recovery key doesn't match.")
		}
		return hubUnavailable(err)
	}
	return ok(w, out)
}

func (s *Service) hEncryptionRecoverFinish(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var body map[string]any
	if err := decode(r, &body); err != nil {
		return err
	}
	_, c, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	if err := c.doH(ctx, "POST", "/api/v1/auth/recover/finish", body, nil, map[string]string{"X-MC-Client": "web"}); err != nil {
		return hubUnavailable(err)
	}
	s.audit(ctx, p.acct.ID, "self", "encryption_recovered", "", s.clientIP(r))
	s.send(ctx, p.acct.Email, p.acct.Lang, "encryption_changed", nil)
	return ok(w, map[string]any{})
}

func (s *Service) hUnlockKey(w http.ResponseWriter, r *http.Request, p *principal) error {
	_, c, err := s.hubOf(r.Context(), p.acct)
	if err != nil {
		return err
	}
	var out struct {
		PublicKey string `json:"publicKey"`
	}
	if err := c.do(r.Context(), "GET", "/hosted/v1/unlock-key", nil, &out); err != nil {
		return hubUnavailable(err)
	}
	return ok(w, out)
}

func (s *Service) hUnlock(w http.ResponseWriter, r *http.Request, p *principal) error {
	var req struct {
		SealedKey string `json:"sealedKey"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	_, c, err := s.hubOf(r.Context(), p.acct)
	if err != nil {
		return err
	}
	if err := c.do(r.Context(), "POST", "/hosted/v1/users/"+p.acct.HubUserID.String+"/unlock", req, nil); err != nil {
		return hubUnavailable(err)
	}
	return ok(w, map[string]bool{"locked": false})
}

// ─── apps and the web app ───

var appClients = map[string]string{"ios": "ios", "android": "android", "mac": "desktop", "windows": "desktop", "desktop": "desktop", "web": "desktop"}

func (s *Service) hAppConnect(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct {
		Client, Device, RedirectURI, CodeChallenge, PublicKey, State string
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	client, found := appClients[req.Client]
	if !found {
		return apiErr(400, "invalid_request", "Unknown app.")
	}
	if !strings.HasPrefix(req.RedirectURI, "postern://") || len(req.RedirectURI) > 512 || strings.ContainsAny(req.RedirectURI, " <>\"\r\n") {
		return apiErr(400, "invalid_request", "The app sent a wrong return address.")
	}
	if n := len(req.CodeChallenge); n < 43 || n > 128 || strings.Trim(req.CodeChallenge, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return apiErr(400, "invalid_request", "The app sent a wrong code challenge.")
	}
	if len(req.State) > 512 || len(req.Device) > 200 {
		return apiErr(400, "invalid_request", "The request is too long.")
	}
	q := url.Values{"redirect_uri": {req.RedirectURI}, "state": {req.State}, "code_challenge": {req.CodeChallenge}, "client": {client}}
	if req.Device != "" {
		q.Set("device_name", req.Device)
	}
	if req.PublicKey != "" {
		k, err := decodeB64Any(req.PublicKey)
		if err != nil || len(k) != 65 || k[0] != 4 {
			return apiErr(400, "invalid_request", "The app sent a wrong device key.")
		}
		q.Set("device_key", base64.RawURLEncoding.EncodeToString(k))
	}
	h, _, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	if !p.acct.EncryptionSetAt.Valid {
		return apiErr(409, "conflict", "Set your encryption password first.")
	}
	s.audit(ctx, p.acct.ID, "self", "app_connect", req.Client+": "+req.Device, s.clientIP(r))
	start := s.prov.PublicURL(h) + "/api/v1/auth/oidc/start?" + url.Values{"returnTo": {"/app-login?" + q.Encode()}}.Encode()
	return ok(w, map[string]string{"url": start})
}

func decodeB64Any(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(s, "="))
	return base64.RawStdEncoding.DecodeString(s)
}

func (s *Service) hWebApp(w http.ResponseWriter, r *http.Request, p *principal) error {
	h, _, err := s.hubOf(r.Context(), p.acct)
	if err != nil {
		return err
	}
	if s.cfg.WebmailURL != "" {
		return ok(w, map[string]string{"url": s.cfg.URL + "/webmail"})
	}
	return ok(w, map[string]string{"url": s.prov.PublicURL(h) + "/api/v1/auth/oidc/start?returnTo=%2F"})
}

// ─── central OAuth redirects for mailboxes ───

func (s *Service) oauthRelay(provider string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state := r.URL.Query().Get("state")
		hubID, found := hostedauth.HubFromOAuthState(state)
		var h *hubRow
		var err error
		if found {
			h, err = s.getHub(r.Context(), hubID)
		}
		if !found || err != nil || h.Status == "deleted" {
			s.errorPage(w, r, 400, "Postern+", "This sign-in link doesn't belong to a Postern+ Hub. Start adding the mailbox again in the app.")
			return
		}
		secret, err := s.hubSecret(h)
		if err != nil || !hostedauth.VerifyOAuthState(state, secret) {
			s.errorPage(w, r, 400, "Postern+", "This sign-in link doesn't belong to a Postern+ Hub. Start adding the mailbox again in the app.")
			return
		}
		http.Redirect(w, r, s.prov.PublicURL(h)+"/api/v1/oauth/callback/"+provider+"?"+r.URL.RawQuery, http.StatusFound)
	}
}

// ─── endpoints for Caddy and the Hubs ───

func (s *Service) hCaddyAsk(w http.ResponseWriter, r *http.Request) {
	if !loopback(r) {
		http.NotFound(w, r)
		return
	}
	host := strings.ToLower(r.URL.Query().Get("domain"))
	id, rest, found := strings.Cut(host, ".")
	if !found || rest != strings.ToLower(s.cfg.HubDomain) {
		http.NotFound(w, r)
		return
	}
	h, err := s.getHub(r.Context(), id)
	if err != nil || h.Status == "deleted" {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// hubAuthed checks a Hub's bearer secret for /internal/v1/hubs/{id}/…
func (s *Service) hubAuthed(h func(w http.ResponseWriter, r *http.Request, hub *hubRow) error) http.Handler {
	return s.wrap(func(w http.ResponseWriter, r *http.Request) error {
		hub, err := s.getHub(r.Context(), r.PathValue("id"))
		if err != nil || hub.Status == "deleted" {
			return apiErr(401, "unauthorized", "Unknown Hub")
		}
		secret, err := s.hubSecret(hub)
		if err != nil || !hostedauth.Bearer(r, secret) {
			return apiErr(401, "unauthorized", "Unknown Hub")
		}
		return h(w, r, hub)
	})
}

func (s *Service) hHubUsage(w http.ResponseWriter, r *http.Request, h *hubRow) error {
	var st hubStatus
	if err := decode(r, &st); err != nil {
		return err
	}
	s.recordHealth(r.Context(), h.ID, &st, nil)
	return noContent(w)
}

// hubStatus is the Hub's GET /hosted/v1/status (platform.HostedStatus).
type hubStatus struct {
	OK           bool     `json:"ok"`
	Version      string   `json:"version"`
	Users        int      `json:"users"`
	Mailboxes    int      `json:"mailboxes"`
	StorageBytes int64    `json:"storageBytes"`
	IndexLocked  bool     `json:"indexLocked"`
	LockedUsers  []string `json:"lockedUsers"`
	Plan         struct {
		Status string `json:"status"`
	} `json:"plan"`
}

func (s *Service) recordHealth(ctx context.Context, hubID string, st *hubStatus, err error) {
	now := ts(s.now())
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE hubs SET health_ok = 0, health_error = ?, checked_at = ? WHERE id = ?`, err.Error(), now, hubID)
		return
	}
	q := `UPDATE hubs SET health_ok = 1, health_error = NULL, checked_at = ?, version = ?, users = ?, index_locked = ?, storage_bytes = ?`
	args := []any{now, st.Version, st.Users, st.IndexLocked, st.StorageBytes}
	if st.Mailboxes >= 0 { // -1 while the index is locked: keep the last count
		q += `, mailboxes = ?`
		args = append(args, st.Mailboxes)
	}
	_, _ = s.db.ExecContext(ctx, q+` WHERE id = ?`, append(args, hubID)...)
}

// checkHubs asks every running Hub for its status, pushes plans that
// didn't arrive, and restarts Hubs that don't answer (systemd restarts
// crashed ones by itself; this catches hung ones).
func (s *Service) checkHubs(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM hubs WHERE status = 'running'`)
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
		c, err := s.hubClientFor(ctx, id)
		if err != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var st hubStatus
		err = c.do(cctx, "GET", "/hosted/v1/status", nil, &st)
		cancel()
		s.recordHealth(ctx, id, &st, err)
		if err != nil {
			s.log.Warn("hub health check failed", "hub", id, "err", err)
			continue
		}
		dirty, _ := s.db.getKV(ctx, "plan-dirty:"+id)
		want, perr := s.planFor(ctx, id)
		if dirty != "" || (perr == nil && want.Status != st.Plan.Status) {
			if err := s.pushPlan(ctx, id); err == nil {
				_, _ = s.db.ExecContext(ctx, `DELETE FROM kv WHERE key = ?`, "plan-dirty:"+id)
			}
		}
	}
}

func hubPlanStatus(sub string) string {
	if sub == "deleted" {
		return "read_only"
	}
	return sub
}
