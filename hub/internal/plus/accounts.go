package plus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"postern/hub/internal/httpx"
)

// ─── accounts ───

type account struct {
	ID, Email, Name, Lang, PasswordHash string
	TOTPSecret, TOTPPending             []byte
	TOTPLastStep                        int64
	WebAuthnID                          []byte
	Operator                            bool
	SuspendedAt, SuspendReason          sql.NullString
	PendingEmail                        sql.NullString
	HubID, HubUserID, HubRole           sql.NullString
	EncryptionSetAt, BillingCustomerID  sql.NullString
	ClosedAt, LastSeenAt                sql.NullString
	CreatedAt                           string
}

const accountCols = `id, email, name, lang, password_hash, totp_secret, totp_pending, totp_last_step, webauthn_id, operator,
	suspended_at, suspend_reason, pending_email, hub_id, hub_user_id, hub_role, encryption_set_at, billing_customer_id,
	closed_at, last_seen_at, created_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanAccount(sc rowScanner) (*account, error) {
	var a account
	var op int
	err := sc.Scan(&a.ID, &a.Email, &a.Name, &a.Lang, &a.PasswordHash, &a.TOTPSecret, &a.TOTPPending, &a.TOTPLastStep, &a.WebAuthnID, &op,
		&a.SuspendedAt, &a.SuspendReason, &a.PendingEmail, &a.HubID, &a.HubUserID, &a.HubRole, &a.EncryptionSetAt, &a.BillingCustomerID,
		&a.ClosedAt, &a.LastSeenAt, &a.CreatedAt)
	if err != nil {
		return nil, err
	}
	a.Operator = op != 0
	return &a, nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getAccount(ctx context.Context, q querier, id string) (*account, error) {
	return scanAccount(q.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ? AND closed_at IS NULL`, id))
}

func getAccountByEmail(ctx context.Context, q querier, email string) (*account, error) {
	return scanAccount(q.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE email = ? AND closed_at IS NULL`, email))
}

func (a *account) totpOn() bool { return len(a.TOTPSecret) > 0 }
func (a *account) isOwner() bool {
	return a.HubRole.String == "owner"
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func checkEmail(raw string) (string, error) {
	e := normalizeEmail(raw)
	if e == "" || len(e) > 254 || strings.ContainsAny(e, " \t\r\n<>") {
		return "", apiErr(400, "invalid_request", "Enter a valid email address.")
	}
	a, err := mail.ParseAddress(e)
	at := strings.LastIndexByte(e, '@')
	if err != nil || a.Name != "" || !strings.EqualFold(a.Address, e) || at <= 0 || at == len(e)-1 || !strings.Contains(e[at:], ".") {
		return "", apiErr(400, "invalid_request", "Enter a valid email address.")
	}
	return e, nil
}

func checkName(raw string) (string, error) {
	n := strings.TrimSpace(raw)
	if n == "" {
		return "", apiErr(400, "invalid_request", "Enter your name.")
	}
	if utf8.RuneCountInString(n) > 100 {
		return "", apiErr(400, "invalid_request", "That name is too long (100 characters at most).")
	}
	return n, nil
}

func checkLang(l string) string {
	if strings.HasPrefix(strings.ToLower(l), "de") {
		return "de"
	}
	return "en"
}

// requestLang is the language from ?lang=, the body, or Accept-Language.
func requestLang(r *http.Request, given string) string {
	if given != "" {
		return checkLang(given)
	}
	if l := r.URL.Query().Get("lang"); l != "" {
		return checkLang(l)
	}
	al := strings.ToLower(r.Header.Get("Accept-Language"))
	if strings.HasPrefix(al, "de") {
		return "de"
	}
	return "en"
}

// ─── flows ───

func (s *Service) putFlow(ctx context.Context, kind, tok, accountID, email string, data any, ttl time.Duration) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	now := s.now()
	_, err = s.db.ExecContext(ctx, `INSERT INTO flows(id, kind, account_id, email, data, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hashToken(tok), kind, nullStr(accountID), nullStr(email), string(b), ts(now.Add(ttl)), ts(now))
	return err
}

type flowRow struct {
	AccountID, Email string
	Attempts         int
	Data             string
}

var errFlowGone = apiErr(410, "gone", "This step has expired. Start again.")

// getFlow loads a live flow (without using it up).
func (s *Service) getFlow(ctx context.Context, kind, tok string, dst any) (*flowRow, error) {
	var f flowRow
	var acct, email sql.NullString
	var exp string
	err := s.db.QueryRowContext(ctx, `SELECT account_id, email, attempts, data, expires_at FROM flows WHERE id = ? AND kind = ?`, hashToken(tok), kind).
		Scan(&acct, &email, &f.Attempts, &f.Data, &exp)
	if errors.Is(err, sql.ErrNoRows) || err == nil && s.now().After(parseTS(exp)) {
		return nil, errFlowGone
	}
	if err != nil {
		return nil, err
	}
	f.AccountID, f.Email = acct.String, email.String
	if dst != nil {
		if err := json.Unmarshal([]byte(f.Data), dst); err != nil {
			return nil, err
		}
	}
	return &f, nil
}

// takeFlow loads and deletes a flow (single use).
func (s *Service) takeFlow(ctx context.Context, kind, tok string, dst any) (*flowRow, error) {
	f, err := s.getFlow(ctx, kind, tok, dst)
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM flows WHERE id = ? AND kind = ?`, hashToken(tok), kind)
	if err != nil {
		return nil, err
	}
	if rowsAffected(res) == 0 {
		return nil, errFlowGone
	}
	return f, nil
}

func (s *Service) updateFlow(ctx context.Context, tok string, data any) error {
	b, _ := json.Marshal(data)
	_, err := s.db.ExecContext(ctx, `UPDATE flows SET data = ? WHERE id = ?`, string(b), hashToken(tok))
	return err
}

// failFlowAttempt counts a wrong code; after 5 the flow is gone.
func (s *Service) failFlowAttempt(ctx context.Context, tok string, attempts int) error {
	attempts++
	if attempts >= 5 {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM flows WHERE id = ?`, hashToken(tok))
		return apiErr(410, "gone", "Too many wrong codes. Start again to get a new one.")
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE flows SET attempts = ? WHERE id = ?`, attempts, hashToken(tok))
	e := apiErr(400, "code_invalid", "That code isn't right. Check the email and try again.")
	e.Details = map[string]int{"attemptsLeft": 5 - attempts}
	return e
}

// ─── sessions ───

const (
	sessionCookie = "plus_session"
	hintCookie    = "postern_plus"
	sessionTTL    = 30 * 24 * time.Hour
	stepUpWindow  = 10 * time.Minute
)

type principal struct {
	acct      *account
	sessionID string
	authAt    time.Time
	amr       string
}

type ctxKey struct{}

func (s *Service) sessionFrom(r *http.Request) (*principal, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, errUnauthorized
	}
	var id, acctID, authAt, amr, exp, last string
	err = s.db.QueryRowContext(r.Context(), `SELECT id, account_id, auth_at, amr, expires_at, last_seen_at FROM sessions WHERE token_hash = ?`, hashToken(c.Value)).
		Scan(&id, &acctID, &authAt, &amr, &exp, &last)
	if err != nil || s.now().After(parseTS(exp)) {
		return nil, errUnauthorized
	}
	a, err := getAccount(r.Context(), s.db, acctID)
	if err != nil {
		return nil, errUnauthorized
	}
	if a.SuspendedAt.Valid {
		return nil, apiErr(403, "suspended", "This account is suspended. Write to plus@posternmail.app.")
	}
	if now := s.now(); now.Sub(parseTS(last)) > 5*time.Minute {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE id = ?`, ts(now), ts(now.Add(sessionTTL)), id)
		_, _ = s.db.ExecContext(r.Context(), `UPDATE accounts SET last_seen_at = ? WHERE id = ?`, ts(now), a.ID)
	}
	return &principal{acct: a, sessionID: id, authAt: parseTS(authAt), amr: amr}, nil
}

// authed wraps a handler that needs a signed-in account.
func (s *Service) authed(h func(w http.ResponseWriter, r *http.Request, p *principal) error) http.Handler {
	return s.wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.sessionFrom(r)
		if err != nil {
			if errors.Is(err, errUnauthorized) {
				s.clearCookies(w)
			}
			return err
		}
		return h(w, r, p)
	})
}

func deviceLabel(ua string) string {
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	os := ""
	switch {
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		os = "iOS"
	case strings.Contains(ua, "Mac OS X"):
		os = "macOS"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	if os == "" {
		return browser
	}
	return browser + " on " + os
}

// startSession signs the browser in.
func (s *Service) startSession(ctx context.Context, w http.ResponseWriter, r *http.Request, a *account, amr string) error {
	tok := token(32)
	now := s.now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO sessions(id, account_id, token_hash, device, ip, amr, auth_at, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, newID("ses"), a.ID, hashToken(tok), deviceLabel(r.UserAgent()), s.clientIP(r), amr,
		ts(now), ts(now), ts(now), ts(now.Add(sessionTTL))); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET last_seen_at = ? WHERE id = ?`, ts(now), a.ID)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true, Secure: s.cfg.Secure(),
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL / time.Second)})
	s.setHint(w)
	s.audit(ctx, a.ID, "self", "signin", amr+", "+deviceLabel(r.UserAgent()), s.clientIP(r))
	return nil
}

// setHint sets the website's non-secret "signed in" cookie.
func (s *Service) setHint(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: hintCookie, Value: "1", Path: "/", Domain: s.cfg.CookieDomain, Secure: s.cfg.Secure(),
		SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
}

func (s *Service) clearCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.cfg.Secure(), SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: hintCookie, Value: "", Path: "/", Domain: s.cfg.CookieDomain, Secure: s.cfg.Secure(), SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// stepUp checks a sensitive action: the password (or a TOTP code), or a
// sign-in on this session within stepUpWindow.
func (s *Service) stepUp(ctx context.Context, r *http.Request, p *principal, password, code string) error {
	if err := s.limit(s.limits.signinAcct, "acct:"+p.acct.ID); err != nil {
		return err
	}
	if password != "" {
		if !verifyPassword(p.acct.PasswordHash, password) {
			e := apiErr(403, httpx.CodeReauthRequired, "That password isn't right.")
			e.Details = map[string]bool{"password": true}
			return e
		}
		s.markAuth(ctx, p)
		return nil
	}
	if code != "" && p.acct.totpOn() {
		if okCode, err := s.checkTOTP(ctx, p.acct, code); err != nil {
			return err
		} else if !okCode {
			e := apiErr(403, httpx.CodeReauthRequired, "That code isn't right.")
			e.Details = map[string]bool{"password": true}
			return e
		}
		s.markAuth(ctx, p)
		return nil
	}
	if !p.authAt.IsZero() && s.now().Sub(p.authAt) < stepUpWindow {
		return nil
	}
	e := apiErr(403, httpx.CodeReauthRequired, "Enter your password to confirm.")
	e.Details = map[string]bool{"password": true}
	return e
}

func (s *Service) markAuth(ctx context.Context, p *principal) {
	p.authAt = s.now()
	_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET auth_at = ? WHERE id = ?`, ts(p.authAt), p.sessionID)
}

// ─── the session answer ───

// AccountJSON is Session.account.
type AccountJSON struct {
	ID                string  `json:"id"`
	Email             string  `json:"email"`
	Name              string  `json:"name"`
	Lang              string  `json:"lang"`
	CreatedAt         string  `json:"createdAt"`
	Operator          bool    `json:"operator"`
	TOTPEnabled       bool    `json:"totpEnabled"`
	PasskeyCount      int     `json:"passkeyCount"`
	RecoveryCodesLeft int     `json:"recoveryCodesLeft"`
	PendingEmail      *string `json:"pendingEmail"`
}

// HubJSON is Session.hub.
type HubJSON struct {
	ID            string `json:"id"`
	URL           string `json:"url"`
	Status        string `json:"status"`
	Role          string `json:"role"`
	EncryptionSet bool   `json:"encryptionSet"`
	HubUserID     string `json:"hubUserId,omitempty"`
}

// SessionJSON is GET /api/session.
type SessionJSON struct {
	Account      AccountJSON       `json:"account"`
	Hub          *HubJSON          `json:"hub"`
	Subscription *SubscriptionJSON `json:"subscription"`
	Needs        []string          `json:"needs"`
	Recommend2FA bool              `json:"recommend2fa"`
}

func (s *Service) accountJSON(ctx context.Context, a *account) (AccountJSON, error) {
	j := AccountJSON{ID: a.ID, Email: a.Email, Name: a.Name, Lang: a.Lang, CreatedAt: a.CreatedAt, Operator: a.Operator,
		TOTPEnabled: a.totpOn(), PendingEmail: nullTS(a.PendingEmail)}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys WHERE account_id = ?`, a.ID).Scan(&j.PasskeyCount); err != nil {
		return j, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recovery_codes WHERE account_id = ? AND used_at IS NULL`, a.ID).Scan(&j.RecoveryCodesLeft); err != nil {
		return j, err
	}
	return j, nil
}

func (s *Service) sessionJSON(ctx context.Context, a *account) (*SessionJSON, error) {
	aj, err := s.accountJSON(ctx, a)
	if err != nil {
		return nil, err
	}
	out := &SessionJSON{Account: aj, Needs: []string{}, Recommend2FA: !aj.TOTPEnabled && aj.PasskeyCount == 0}
	if !a.HubID.Valid {
		out.Needs = append(out.Needs, "plan")
		return out, nil
	}
	h, err := s.getHub(ctx, a.HubID.String)
	if err != nil {
		return nil, err
	}
	out.Hub = &HubJSON{ID: h.ID, URL: s.prov.PublicURL(h), Status: h.Status, Role: a.HubRole.String,
		EncryptionSet: a.EncryptionSetAt.Valid, HubUserID: a.HubUserID.String}
	if sub, err := s.subscriptionForHub(ctx, h.ID); err == nil {
		sj, err := s.subscriptionJSON(ctx, sub, a)
		if err != nil {
			return nil, err
		}
		out.Subscription = sj
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if h.Status == "provisioning" || !a.HubUserID.Valid {
		out.Needs = append(out.Needs, "hub")
	}
	if !a.EncryptionSetAt.Valid {
		out.Needs = append(out.Needs, "encryption")
	}
	return out, nil
}

func (s *Service) writeSession(w http.ResponseWriter, ctx context.Context, a *account, status int) error {
	sj, err := s.sessionJSON(ctx, a)
	if err != nil {
		return err
	}
	return writeJSON(w, status, sj)
}

func (s *Service) hSession(w http.ResponseWriter, r *http.Request, p *principal) error {
	s.setHint(w)
	return s.writeSession(w, r.Context(), p.acct, 200)
}

// ─── sign-up ───

type signupFlow struct {
	Email       string `json:"email"`
	Lang        string `json:"lang"`
	CodeHash    string `json:"codeHash"`
	BetaCode    string `json:"betaCode,omitempty"`
	InviteToken string `json:"inviteToken,omitempty"`
	Exists      bool   `json:"exists,omitempty"`
	LastSent    string `json:"lastSent"`
}

func (s *Service) hSignupStart(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct {
		Email, Lang, BetaCode, InviteToken, TurnstileToken string
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	ip := s.clientIP(r)
	if err := s.limit(s.limits.signup, "ip:"+ip); err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	if err := s.verifyTurnstile(ctx, req.TurnstileToken, ip); err != nil {
		return err
	}
	lang := requestLang(r, req.Lang)
	f := signupFlow{Email: email, Lang: lang}
	if req.InviteToken != "" {
		inv, err := s.inviteByToken(ctx, req.InviteToken)
		if err != nil || inv.Email != email {
			return apiErr(403, "forbidden", "This invite is for another email address, or it has expired.")
		}
		f.InviteToken = req.InviteToken
	} else {
		code := normalizeCode(req.BetaCode)
		if !s.betaCodeUsable(ctx, code) {
			return apiErr(403, "beta_code_invalid", "That access code isn't valid.")
		}
		f.BetaCode = code
	}
	if err := s.limit(s.limits.mail, "mail:"+email); err != nil {
		return err
	}
	if _, err := getAccountByEmail(ctx, s.db, email); err == nil {
		f.Exists = true
	}
	code := sixDigits()
	f.CodeHash = hashToken(code)
	f.LastSent = ts(s.now())
	id := token(24)
	if err := s.putFlow(ctx, "signup", id, "", email, f, 15*time.Minute); err != nil {
		return err
	}
	if f.Exists {
		s.send(ctx, email, lang, "account_exists", map[string]string{"Link": s.cfg.URL + "/signin"})
	} else {
		s.send(ctx, email, lang, "signup_code", map[string]string{"Code": code,
			"Link": s.cfg.URL + "/verify?signup=" + id + "&code=" + code})
	}
	return ok(w, map[string]string{"signupId": id, "expiresAt": ts(s.now().Add(15 * time.Minute))})
}

func (s *Service) hSignupResend(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ SignupID string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f signupFlow
	if _, err := s.getFlow(ctx, "signup", req.SignupID, &f); err != nil {
		return err
	}
	if s.now().Sub(parseTS(f.LastSent)) < time.Minute {
		e := apiErr(429, httpx.CodeRateLimited, "Wait a minute before asking for another code.")
		e.Details = map[string]int{"retryAfter": 60}
		return e
	}
	if err := s.limit(s.limits.mail, "mail:"+f.Email); err != nil {
		return err
	}
	code := sixDigits()
	f.CodeHash, f.LastSent = hashToken(code), ts(s.now())
	if err := s.updateFlow(ctx, req.SignupID, f); err != nil {
		return err
	}
	if f.Exists {
		s.send(ctx, f.Email, f.Lang, "account_exists", map[string]string{"Link": s.cfg.URL + "/signin"})
	} else {
		s.send(ctx, f.Email, f.Lang, "signup_code", map[string]string{"Code": code, "Link": s.cfg.URL + "/verify?signup=" + req.SignupID + "&code=" + code})
	}
	return ok(w, map[string]any{})
}

func (s *Service) hSignupVerify(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ SignupID, Code string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f signupFlow
	fr, err := s.getFlow(ctx, "signup", req.SignupID, &f)
	if err != nil {
		return err
	}
	code := strings.ReplaceAll(strings.TrimSpace(req.Code), " ", "")
	if f.Exists || !constEq(hashToken(code), f.CodeHash) {
		return s.failFlowAttempt(ctx, req.SignupID, fr.Attempts)
	}
	if _, err := s.takeFlow(ctx, "signup", req.SignupID, nil); err != nil {
		return err
	}
	tok := token(24)
	if err := s.putFlow(ctx, "signup_ok", tok, "", f.Email, f, time.Hour); err != nil {
		return err
	}
	return ok(w, map[string]string{"signupToken": tok})
}

func (s *Service) hSignupComplete(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ SignupToken, Name, Password string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f signupFlow
	if _, err := s.getFlow(ctx, "signup_ok", req.SignupToken, &f); err != nil {
		return err
	}
	// No account without an access code or an invite for this very address.
	if f.BetaCode == "" && f.InviteToken == "" {
		return errFlowGone
	}
	name, err := checkName(req.Name)
	if err != nil {
		return err
	}
	if err := checkPassword(req.Password); err != nil {
		return err
	}
	if strings.EqualFold(req.Password, f.Email) {
		return apiErr(400, "password_weak", "Don't use your email address as your password.")
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return err
	}
	if _, err := s.takeFlow(ctx, "signup_ok", req.SignupToken, nil); err != nil {
		return err
	}
	now := ts(s.now())
	id := newID("acc")
	err = s.db.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO accounts(id, email, name, lang, password_hash, webauthn_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, f.Email, name, f.Lang, hash, randomBytes(32), now, now); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return apiErr(409, "email_taken", "There's already an account with this email address. Sign in instead.")
			}
			return err
		}
		// Checked again here: the code may have been used up or revoked, the invite withdrawn.
		if f.InviteToken != "" {
			res, err := tx.ExecContext(ctx, `UPDATE accounts SET via_invite = 1 WHERE id = ? AND EXISTS (SELECT 1 FROM family_invites
				WHERE token_hash = ? AND email = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?)`, id, hashToken(f.InviteToken), f.Email, now)
			if err != nil {
				return err
			}
			if rowsAffected(res) == 0 {
				return apiErr(403, "forbidden", "This invite has expired or was withdrawn. Ask for a new one.")
			}
		} else {
			res, err := tx.ExecContext(ctx, `UPDATE beta_codes SET uses = uses + 1 WHERE code = ? AND uses < max_uses AND (expires_at IS NULL OR expires_at > ?)`, f.BetaCode, now)
			if err != nil {
				return err
			}
			if rowsAffected(res) == 0 {
				return apiErr(403, "beta_code_invalid", "That access code can't be used any more.")
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, id)
	if err != nil {
		return err
	}
	s.audit(ctx, id, "self", "signup", f.BetaCode, s.clientIP(r))
	if f.InviteToken != "" {
		if err := s.joinFamily(ctx, a, f.InviteToken, s.clientIP(r)); err != nil {
			s.log.Warn("join family at sign-up failed", "account", id, "err", err)
		}
		a, _ = getAccount(ctx, s.db, id)
	}
	if err := s.startSession(ctx, w, r, a, "pwd"); err != nil {
		return err
	}
	s.send(ctx, a.Email, a.Lang, "welcome", map[string]string{"Name": a.Name, "Link": s.cfg.URL + "/"})
	return s.writeSession(w, ctx, a, 200)
}

// ─── sign-in ───

type mfaFlow struct {
	AccountID string `json:"accountId"`
	Next      string `json:"next,omitempty"`
}

func (s *Service) mfaMethods(ctx context.Context, a *account) []string {
	var m []string
	if a.totpOn() {
		m = append(m, "totp", "recovery")
	}
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys WHERE account_id = ?`, a.ID).Scan(&n)
	if n > 0 {
		m = append(m, "passkey")
	}
	return m
}

var errBadCredentials = apiErr(401, "unauthorized", "Incorrect email or password.")

func (s *Service) hSignin(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ Email, Password string }
	if err := decode(r, &req); err != nil {
		return err
	}
	ip := s.clientIP(r)
	if err := s.limit(s.limits.signin, "ip:"+ip); err != nil {
		return err
	}
	email := normalizeEmail(req.Email)
	if email == "" || req.Password == "" || len(req.Password) > 1024 {
		return errBadCredentials
	}
	if err := s.limit(s.limits.signinAcct, "email:"+email); err != nil {
		return err
	}
	a, err := getAccountByEmail(ctx, s.db, email)
	if err != nil {
		burnPasswordCheck(req.Password)
		return errBadCredentials
	}
	if !verifyPassword(a.PasswordHash, req.Password) {
		s.audit(ctx, a.ID, "self", "signin_failed", "wrong password", ip)
		return errBadCredentials
	}
	if a.SuspendedAt.Valid {
		return apiErr(403, "suspended", "This account is suspended. Write to plus@posternmail.app.")
	}
	if methods := s.mfaMethods(ctx, a); len(methods) > 0 {
		tok := token(24)
		if err := s.putFlow(ctx, "mfa", tok, a.ID, "", mfaFlow{AccountID: a.ID}, 10*time.Minute); err != nil {
			return err
		}
		return ok(w, map[string]any{"mfa": map[string]any{"token": tok, "methods": methods}})
	}
	if err := s.startSession(ctx, w, r, a, "pwd"); err != nil {
		return err
	}
	return s.writeSession(w, ctx, a, 200)
}

func (s *Service) hSigninMFA(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ Token, TOTP, RecoveryCode string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f mfaFlow
	fr, err := s.getFlow(ctx, "mfa", req.Token, &f)
	if err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, f.AccountID)
	if err != nil {
		return errFlowGone
	}
	if err := s.limit(s.limits.codes, "mfa:"+a.ID); err != nil {
		return err
	}
	amr := "pwd otp"
	switch {
	case req.TOTP != "" && a.totpOn():
		good, err := s.checkTOTP(ctx, a, req.TOTP)
		if err != nil {
			return err
		}
		if !good {
			s.audit(ctx, a.ID, "self", "signin_failed", "wrong authenticator code", s.clientIP(r))
			return s.failFlowAttempt(ctx, req.Token, fr.Attempts)
		}
	case req.RecoveryCode != "":
		used, err := s.useRecoveryCode(ctx, a.ID, req.RecoveryCode)
		if err != nil {
			return err
		}
		if !used {
			s.audit(ctx, a.ID, "self", "signin_failed", "wrong recovery code", s.clientIP(r))
			return s.failFlowAttempt(ctx, req.Token, fr.Attempts)
		}
		amr = "pwd recovery"
	default:
		return apiErr(400, "invalid_request", "Enter the code from your authenticator app or a recovery code.")
	}
	if _, err := s.takeFlow(ctx, "mfa", req.Token, nil); err != nil {
		return err
	}
	if err := s.startSession(ctx, w, r, a, amr); err != nil {
		return err
	}
	return s.writeSession(w, ctx, a, 200)
}

func (s *Service) hSignout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		var acct string
		_ = s.db.QueryRowContext(r.Context(), `SELECT account_id FROM sessions WHERE token_hash = ?`, hashToken(c.Value)).Scan(&acct)
		_, _ = s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = ?`, hashToken(c.Value))
		if acct != "" {
			s.audit(r.Context(), acct, "self", "signout", "", s.clientIP(r))
		}
	}
	s.clearCookies(w)
	return noContent(w)
}

// ─── password reset ───

type resetFlow struct {
	AccountID string `json:"accountId"`
	CodeHash  string `json:"codeHash"`
}

func (s *Service) hPasswordForgot(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ Email string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.limit(s.limits.signup, "ip:"+s.clientIP(r)); err != nil {
		return err
	}
	email := normalizeEmail(req.Email)
	id := token(24)
	a, err := getAccountByEmail(ctx, s.db, email)
	if err == nil && s.limit(s.limits.mail, "mail:"+email) == nil {
		code := sixDigits()
		if err := s.putFlow(ctx, "reset", id, a.ID, email, resetFlow{AccountID: a.ID, CodeHash: hashToken(code)}, 30*time.Minute); err != nil {
			return err
		}
		s.send(ctx, a.Email, a.Lang, "reset_code", map[string]string{"Code": code})
	}
	return ok(w, map[string]string{"resetId": id})
}

func (s *Service) hPasswordReset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct{ ResetID, Code, Password string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f resetFlow
	fr, err := s.getFlow(ctx, "reset", req.ResetID, &f)
	if err != nil {
		return apiErr(400, "code_invalid", "That code isn't right, or it has expired. Ask for a new one.")
	}
	if !constEq(hashToken(strings.TrimSpace(req.Code)), f.CodeHash) {
		return s.failFlowAttempt(ctx, req.ResetID, fr.Attempts)
	}
	if err := checkPassword(req.Password); err != nil {
		return err
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return err
	}
	if _, err := s.takeFlow(ctx, "reset", req.ResetID, nil); err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, f.AccountID)
	if err != nil {
		return errFlowGone
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, ts(s.now()), a.ID); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ?`, a.ID)
	s.audit(ctx, a.ID, "self", "password_reset", "", s.clientIP(r))
	s.send(ctx, a.Email, a.Lang, "password_changed", nil)
	return ok(w, map[string]any{})
}

// ─── account ───

func (s *Service) hAccount(w http.ResponseWriter, r *http.Request, p *principal) error {
	aj, err := s.accountJSON(r.Context(), p.acct)
	if err != nil {
		return err
	}
	ev, err := s.auditFor(r.Context(), p.acct.ID, 20)
	if err != nil {
		return err
	}
	return ok(w, struct {
		AccountJSON
		SecurityEvents []AuditEntry `json:"securityEvents"`
	}{aj, ev})
}

func (s *Service) hAccountPatch(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct {
		Name *string `json:"name"`
		Lang *string `json:"lang"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	a := p.acct
	if req.Name != nil {
		n, err := checkName(*req.Name)
		if err != nil {
			return err
		}
		a.Name = n
	}
	if req.Lang != nil {
		a.Lang = checkLang(*req.Lang)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET name = ?, lang = ?, updated_at = ? WHERE id = ?`, a.Name, a.Lang, ts(s.now()), a.ID); err != nil {
		return err
	}
	if req.Name != nil && a.HubID.Valid && a.HubUserID.Valid {
		if c, err := s.hubClientFor(ctx, a.HubID.String); err == nil {
			if err := c.do(ctx, "PATCH", "/hosted/v1/users/"+a.HubUserID.String, map[string]string{"name": a.Name}, nil); err != nil {
				s.log.Warn("rename on the Hub failed", "account", a.ID, "err", err)
			}
		}
	}
	aj, err := s.accountJSON(ctx, a)
	if err != nil {
		return err
	}
	return ok(w, aj)
}

func (s *Service) hChangePassword(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Password, NewPassword string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if req.Password == "" {
		e := apiErr(403, httpx.CodeReauthRequired, "Enter your current password.")
		e.Details = map[string]bool{"password": true}
		return e
	}
	if err := s.stepUp(ctx, r, p, req.Password, ""); err != nil {
		return err
	}
	if err := checkPassword(req.NewPassword); err != nil {
		return err
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, ts(s.now()), p.acct.ID); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ? AND id <> ?`, p.acct.ID, p.sessionID)
	s.audit(ctx, p.acct.ID, "self", "password_changed", "", s.clientIP(r))
	s.send(ctx, p.acct.Email, p.acct.Lang, "password_changed", nil)
	return ok(w, map[string]any{})
}

type emailChangeFlow struct {
	Email    string `json:"email"`
	CodeHash string `json:"codeHash"`
}

func (s *Service) hEmailChange(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Password, Email string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.stepUp(ctx, r, p, req.Password, ""); err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	if email == p.acct.Email {
		return apiErr(400, "invalid_request", "That's already your email address.")
	}
	if _, err := getAccountByEmail(ctx, s.db, email); err == nil {
		return apiErr(409, "email_taken", "Another account uses that email address.")
	}
	if err := s.limit(s.limits.mail, "mail:"+email); err != nil {
		return err
	}
	code := sixDigits()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM flows WHERE kind = 'email' AND account_id = ?`, p.acct.ID)
	if err := s.putFlow(ctx, "email", "email:"+p.acct.ID, p.acct.ID, email, emailChangeFlow{Email: email, CodeHash: hashToken(code)}, time.Hour); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET pending_email = ? WHERE id = ?`, email, p.acct.ID); err != nil {
		return err
	}
	s.send(ctx, email, p.acct.Lang, "email_code", map[string]string{"Code": code})
	return ok(w, map[string]string{"pendingEmail": email})
}

func (s *Service) hEmailConfirm(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Code string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f emailChangeFlow
	fr, err := s.getFlow(ctx, "email", "email:"+p.acct.ID, &f)
	if err != nil {
		return err
	}
	if !constEq(hashToken(strings.TrimSpace(req.Code)), f.CodeHash) {
		return s.failFlowAttempt(ctx, "email:"+p.acct.ID, fr.Attempts)
	}
	old := p.acct.Email
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET email = ?, pending_email = NULL, updated_at = ? WHERE id = ?`, f.Email, ts(s.now()), p.acct.ID); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return apiErr(409, "email_taken", "Another account uses that email address.")
		}
		return err
	}
	_, _ = s.takeFlow(ctx, "email", "email:"+p.acct.ID, nil)
	if p.acct.HubID.Valid && p.acct.HubUserID.Valid {
		if c, err := s.hubClientFor(ctx, p.acct.HubID.String); err == nil {
			if err := c.do(ctx, "PATCH", "/hosted/v1/users/"+p.acct.HubUserID.String, map[string]string{"email": f.Email}, nil); err != nil {
				s.log.Warn("email change on the Hub failed", "account", p.acct.ID, "err", err)
			}
		}
	}
	s.audit(ctx, p.acct.ID, "self", "email_changed", old+" → "+f.Email, s.clientIP(r))
	s.send(ctx, old, p.acct.Lang, "email_changed", map[string]string{"Email": f.Email})
	a, err := getAccount(ctx, s.db, p.acct.ID)
	if err != nil {
		return err
	}
	aj, err := s.accountJSON(ctx, a)
	if err != nil {
		return err
	}
	return ok(w, aj)
}

// SessionInfo is one row of GET /api/account/sessions.
type SessionInfo struct {
	ID         string `json:"id"`
	Current    bool   `json:"current"`
	Device     string `json:"device"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"createdAt"`
	LastSeenAt string `json:"lastSeenAt"`
}

func (s *Service) hSessions(w http.ResponseWriter, r *http.Request, p *principal) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, device, ip, created_at, last_seen_at FROM sessions WHERE account_id = ? AND expires_at > ? ORDER BY last_seen_at DESC`, p.acct.ID, ts(s.now()))
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []SessionInfo{}
	for rows.Next() {
		var si SessionInfo
		if err := rows.Scan(&si.ID, &si.Device, &si.IP, &si.CreatedAt, &si.LastSeenAt); err != nil {
			return err
		}
		si.Current = si.ID == p.sessionID
		out = append(out, si)
	}
	return ok(w, out)
}

func (s *Service) hSessionDelete(w http.ResponseWriter, r *http.Request, p *principal) error {
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE id = ? AND account_id = ?`, r.PathValue("id"), p.acct.ID)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(404, "not_found", "That session doesn't exist.")
	}
	if r.PathValue("id") == p.sessionID {
		s.clearCookies(w)
	}
	s.audit(r.Context(), p.acct.ID, "self", "sessions_revoked", "1 session", s.clientIP(r))
	return noContent(w)
}

func (s *Service) hSignoutEverywhere(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct {
		Password    string
		TOTP        string
		Code        string
		IncludeApps *bool
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.stepUp(ctx, r, p, req.Password, firstOf(req.TOTP, req.Code)); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE account_id = ? AND id <> ?`, p.acct.ID, p.sessionID)
	if err != nil {
		return err
	}
	detail := "portal: " + itoa(rowsAffected(res))
	if (req.IncludeApps == nil || *req.IncludeApps) && p.acct.HubID.Valid && p.acct.HubUserID.Valid {
		c, err := s.hubClientFor(ctx, p.acct.HubID.String)
		if err != nil {
			return err
		}
		var out struct{ Sessions int }
		if err := c.do(ctx, "POST", "/hosted/v1/users/"+p.acct.HubUserID.String+"/revoke-sessions", nil, &out); err != nil {
			return hubUnavailable(err)
		}
		detail += ", Hub: " + itoa(int64(out.Sessions))
	}
	s.audit(ctx, p.acct.ID, "self", "sessions_revoked", detail, s.clientIP(r))
	return ok(w, map[string]any{})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
