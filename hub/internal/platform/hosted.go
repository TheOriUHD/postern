package platform

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/hostedauth"
	"postern/hub/internal/httpx"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
	"postern/hub/internal/version"
	"postern/hub/internal/zakeys"
)

// Hosted mode (POSTERN_HOSTED=1, docs/dev/plus/ARCHITECTURE.md): the Hub of
// one Postern+ customer or family. The Postern+ service provisions it, signs
// its users in (OIDC), tells it the plan and asks it for exports. Everything
// Hub-wide (admin settings, users, invites, sign-in methods) is managed in
// the portal, so those routes answer 403 here.

const (
	kvHostedPlan = "hosted:plan"
	// CodeReadOnly: the plan ended; the Hub only reads (see HostedPlan).
	CodeReadOnly = "read_only"
	// CodePlanLimit: the plan's limit for mailboxes or storage is reached.
	CodePlanLimit = "plan_limit"
)

// HostedLimits are a plan's limits; 0 = no limit.
type HostedLimits struct {
	Users        int   `json:"users"`
	Mailboxes    int   `json:"mailboxes"`
	StorageBytes int64 `json:"storageBytes"`
}

// HostedPlan is what the service tells the Hub about the subscription.
type HostedPlan struct {
	Plan         string       `json:"plan"`           // plus | family
	Free         bool         `json:"free,omitempty"` // nothing is sold: apps show no plan
	Status       string       `json:"status"`         // trial | active | past_due | canceled | read_only
	TrialEndsAt  string       `json:"trialEndsAt,omitempty"`
	PeriodEndsAt string       `json:"periodEndsAt,omitempty"`
	Limits       HostedLimits `json:"limits"`
	OwnerUserID  string       `json:"ownerUserId,omitempty"`
	UpdatedAt    string       `json:"updatedAt,omitempty"`
}

type hostedState struct {
	mu        sync.RWMutex
	plan      HostedPlan
	loaded    bool
	usage     int64     // bytes in the data folder
	usageAt   time.Time // when usage was measured
	unlockKey *ecdh.PrivateKey
	client    *http.Client
}

func (p *Platform) hostedOn() bool { return p.cfg != nil && p.cfg.Hosted.Enabled }

// initHosted prepares hosted mode (called from newPlatform).
func (p *Platform) initHosted() {
	if !p.hostedOn() {
		return
	}
	p.hosted = &hostedState{unlockKey: zakeys.NewDeviceKey(), client: &http.Client{Timeout: 20 * time.Second}}
	p.d.Hosted = hostedPolicy{p}
	// Mailbox settings come from customers: never let them reach this
	// machine's own services or the provider's network.
	allowPrivate := p.cfg.Hosted.AllowPrivateMail
	provider.DialControl = func(network, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return errBlockedAddress
		}
		if allowPrivate && (ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate()) {
			return nil
		}
		if blockedIP(ip, false) {
			return errBlockedAddress
		}
		return nil
	}
}

// hostedPlan returns the stored plan (cached).
func (p *Platform) hostedPlan(ctx context.Context) HostedPlan {
	h := p.hosted
	h.mu.RLock()
	if h.loaded {
		pl := h.plan
		h.mu.RUnlock()
		return pl
	}
	h.mu.RUnlock()
	var pl HostedPlan
	if v, err := p.d.Store.GetKV(ctx, kvHostedPlan); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &pl)
	}
	if pl.Status == "" {
		pl.Status = "trial"
	}
	h.mu.Lock()
	h.plan, h.loaded = pl, true
	h.mu.Unlock()
	return pl
}

// hostedUsage is the data folder's size, measured at most every 10 minutes.
func (p *Platform) hostedUsage() int64 {
	h := p.hosted
	h.mu.RLock()
	u, at := h.usage, h.usageAt
	h.mu.RUnlock()
	if !at.IsZero() && time.Since(at) < 10*time.Minute {
		return u
	}
	u = dirSize(p.cfg.DataDir)
	h.mu.Lock()
	h.usage, h.usageAt = u, time.Now()
	h.mu.Unlock()
	return u
}

// hostedPolicy implements core.HostedPolicy for the mail subsystem.
type hostedPolicy struct{ p *Platform }

func (hp hostedPolicy) ReadOnly() bool {
	return hp.p.hostedPlan(context.Background()).Status == "read_only"
}

func (hp hostedPolicy) AllowMailbox(ctx context.Context, total int) error {
	pl := hp.p.hostedPlan(ctx)
	if pl.Status == "read_only" {
		return errHostedReadOnly
	}
	if pl.Limits.Mailboxes > 0 && total >= pl.Limits.Mailboxes {
		return httpx.E(http.StatusForbidden, CodePlanLimit,
			fmt.Sprintf("Your Hub has room for %d mailboxes, and they're all in use. Remove one first.", pl.Limits.Mailboxes))
	}
	if pl.Limits.StorageBytes > 0 && hp.p.hostedUsage() >= pl.Limits.StorageBytes {
		return httpx.E(http.StatusForbidden, CodePlanLimit, "Your Hub's storage is full. Remove a mailbox to make room.")
	}
	return nil
}

var _ core.HostedPolicy = hostedPolicy{}

var errHostedReadOnly = httpx.E(http.StatusForbidden, CodeReadOnly,
	"Your Hub is read-only: you can read and export your mail, but not sync or send. See your Postern+ account.")

func errManagedInPortal(what string) error {
	return httpx.E(http.StatusForbidden, httpx.CodeForbidden, what+" is managed in your Postern+ account.")
}

// hostedGate refuses what a hosted Hub doesn't offer: the routes the portal
// manages, and changes while the plan is read-only.
func (p *Platform) hostedGate(r *http.Request) error {
	path, m := r.URL.Path, r.Method
	if !strings.HasPrefix(path, "/api/") {
		return nil
	}
	switch {
	case path == "/api/v1/setup",
		path == "/api/v1/auth/login",
		path == "/api/v1/auth/register",
		strings.HasPrefix(path, "/api/v1/auth/passkeys/"),
		strings.HasPrefix(path, "/api/v1/auth/invites/"):
		return errManagedInPortal("Signing in")
	case strings.HasPrefix(path, "/api/v1/admin/"):
		return errManagedInPortal("This Hub")
	case path == "/api/v1/account" && (m == http.MethodPatch || m == http.MethodDelete):
		return errManagedInPortal("Your account")
	case path == "/api/v1/account/password",
		strings.HasPrefix(path, "/api/v1/account/totp/"),
		strings.HasPrefix(path, "/api/v1/account/passkeys/register/"),
		strings.HasPrefix(path, "/api/v1/account/passkeys/") && m == http.MethodDelete:
		return errManagedInPortal("Signing in")
	case path == "/api/v1/account/encryption" && m == http.MethodDelete:
		return httpx.E(http.StatusForbidden, httpx.CodeForbidden, "Postern+ always keeps your mail encrypted with your encryption password.")
	}
	if isSafeMethod(m) || p.hostedPlan(r.Context()).Status != "read_only" {
		return nil
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/auth/"),
		strings.HasPrefix(path, "/api/v1/account/"),
		strings.HasPrefix(path, "/api/v1/devices"),
		strings.HasPrefix(path, "/api/v1/pairing"),
		strings.HasPrefix(path, "/api/v1/plus/"),
		path == "/api/v1/settings":
		return nil
	}
	return errHostedReadOnly
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func (p *Platform) hostedRoutes(register func(pattern string, h httpx.HandlerFunc), authed func(pattern string, h httpx.HandlerFunc)) {
	authed("GET /api/v1/plus", p.handlePlusInfo)
	authed("POST /api/v1/plus/delete-account", p.handlePlusDeleteAccount)

	register("GET /hosted/v1/status", p.hostedStatus)
	register("PUT /hosted/v1/plan", p.hostedSetPlan)
	register("POST /hosted/v1/users", p.hostedCreateUser)
	register("PATCH /hosted/v1/users/{id}", p.hostedUpdateUser)
	register("DELETE /hosted/v1/users/{id}", p.hostedDeleteUser)
	register("POST /hosted/v1/users/{id}/revoke-sessions", p.hostedRevokeSessions)
	register("GET /hosted/v1/users/{id}/encryption", p.hostedGetEncryption)
	register("POST /hosted/v1/users/{id}/encryption", p.hostedSetupEncryption)
	register("POST /hosted/v1/users/{id}/encryption/password", p.hostedChangeEncryptionPassword)
	register("GET /hosted/v1/unlock-key", p.hostedUnlockKey)
	register("POST /hosted/v1/users/{id}/unlock", p.hostedUnlock)
	register("POST /hosted/v1/users/{id}/export", p.hostedExport)
}

// hostedService wraps a /hosted/v1 handler with the service's bearer check.
func (p *Platform) hostedService(h httpx.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostedauth.Bearer(r, p.cfg.Hosted.Secret) {
			httpx.WriteError(w, r, p.log, httpx.Unauthorized("Not the Postern+ service"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if err := h(w, r); err != nil {
			httpx.WriteError(w, r, p.log, err)
		}
	})
}

// ─── for the apps ───

// PlusInfo is GET /api/v1/plus.
type PlusInfo struct {
	Hosted       bool   `json:"hosted"`
	PortalURL    string `json:"portalUrl"`
	Plan         string `json:"plan"`
	Free         bool   `json:"free,omitempty"`
	Status       string `json:"status"`
	TrialEndsAt  string `json:"trialEndsAt,omitempty"`
	PeriodEndsAt string `json:"periodEndsAt,omitempty"`
	Role         string `json:"role"`
}

func (p *Platform) handlePlusInfo(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	pl := p.hostedPlan(r.Context())
	role := "member"
	if pl.OwnerUserID == pr.UserID {
		role = "owner"
	}
	plan := pl.Plan
	if plan == "" {
		plan = "plus"
	}
	return httpx.OK(w, PlusInfo{Hosted: true, PortalURL: p.cfg.Hosted.PlusURL, Free: pl.Free, Plan: plan, Status: pl.Status,
		TrialEndsAt: pl.TrialEndsAt, PeriodEndsAt: pl.PeriodEndsAt, Role: role})
}

// handlePlusDeleteAccount: in-app account deletion (App Store 5.1.1(v)). The
// owner deletes the whole Postern+ account, a family member only themselves.
// The service does the work; it stops this Hub afterwards for an owner.
func (p *Platform) handlePlusDeleteAccount(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req deleteAccountRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if err := p.confirmIdentity(ctx, w, pr, u, req.Password, req.Code); err != nil {
		return err
	}
	var res struct {
		DeletesAt string `json:"deletesAt"`
		ManageURL string `json:"manageUrl"`
	}
	if err := p.callService(ctx, "/internal/v1/hubs/"+p.cfg.Hosted.ID+"/delete-account", map[string]string{"hubUserId": u.ID}, &res); err != nil {
		p.log.Warn("hosted: delete-account call failed", "err", err)
		return httpx.E(http.StatusBadGateway, httpx.CodeProviderError, "Postern+ couldn't be reached. Try again in a moment, or delete your account in your Postern+ account.")
	}
	if res.ManageURL == "" {
		res.ManageURL = p.cfg.Hosted.PlusURL + "/delete"
	}
	p.recordEventNow(ctx, u.ID, "deletion_requested", p.eventDeviceName(ctx, pr), p.clientIP(r), "")
	httpx.WriteJSON(w, http.StatusAccepted, res)
	return nil
}

// callService posts JSON to the Postern+ service with the Hub's secret.
func (p *Platform) callService(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.Hosted.InternalURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.cfg.Hosted.Secret)
	req.Header.Set("User-Agent", "postern-hub/"+version.Version)
	resp, err := p.hosted.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("service answered %d: %s", resp.StatusCode, truncate(string(data), 200))
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// reportUsage tells the service how big the Hub is (every 15 minutes).
func (p *Platform) reportUsage(ctx context.Context) {
	st := p.hostedStatusValue(ctx)
	if err := p.callService(ctx, "/internal/v1/hubs/"+p.cfg.Hosted.ID+"/usage", st, nil); err != nil {
		p.log.Debug("hosted: usage report failed", "err", err)
	}
}

// ─── the service's API ───

// HostedStatus is GET /hosted/v1/status.
type HostedStatus struct {
	OK           bool       `json:"ok"`
	Version      string     `json:"version"`
	StartedAt    string     `json:"startedAt"`
	Users        int        `json:"users"`
	Mailboxes    int        `json:"mailboxes"` // -1 while the mail index is locked
	StorageBytes int64      `json:"storageBytes"`
	IndexLocked  bool       `json:"indexLocked"`
	LockedUsers  []string   `json:"lockedUsers"`
	Plan         HostedPlan `json:"plan"`
}

func (p *Platform) hostedStatusValue(ctx context.Context) HostedStatus {
	st := HostedStatus{OK: true, Version: version.Version, StartedAt: store.FormatTime(p.d.StartedAt), Mailboxes: -1,
		IndexLocked: !p.d.Store.MailOpen(), Plan: p.hostedPlan(ctx), StorageBytes: p.hostedUsage(), LockedUsers: []string{}}
	st.Users, _ = countUsers(ctx, p.d.Store.R)
	if p.d.Store.MailOpen() {
		var n int
		if err := p.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_mailboxes`).Scan(&n); err == nil {
			st.Mailboxes = n
		}
	}
	if rows, err := p.d.Store.R.QueryContext(ctx, `SELECT id FROM users`); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil && p.d.Vault.Locked(ctx, id) {
				st.LockedUsers = append(st.LockedUsers, id)
			}
		}
		rows.Close()
	}
	return st
}

func (p *Platform) hostedStatus(w http.ResponseWriter, r *http.Request) error {
	return httpx.OK(w, p.hostedStatusValue(r.Context()))
}

var validPlanStatus = map[string]bool{"trial": true, "active": true, "past_due": true, "canceled": true, "read_only": true}

func (p *Platform) hostedSetPlan(w http.ResponseWriter, r *http.Request) error {
	var pl HostedPlan
	if err := httpx.DecodeJSON(r, &pl); err != nil {
		return err
	}
	if pl.Plan != "plus" && pl.Plan != "family" {
		return httpx.BadRequest("plan must be plus or family")
	}
	if !validPlanStatus[pl.Status] {
		return httpx.BadRequest("unknown status %q", pl.Status)
	}
	if pl.Limits.Users < 0 || pl.Limits.Mailboxes < 0 || pl.Limits.StorageBytes < 0 {
		return httpx.BadRequest("limits must not be negative")
	}
	pl.UpdatedAt = store.Now()
	b, _ := json.Marshal(pl)
	if err := p.d.Store.Tx(r.Context(), func(tx *store.Tx) error { return store.SetKV(tx, kvHostedPlan, string(b)) }); err != nil {
		return internal(err)
	}
	prev := p.hostedPlan(r.Context())
	p.hosted.mu.Lock()
	p.hosted.plan, p.hosted.loaded = pl, true
	p.hosted.mu.Unlock()
	if prev.Status != pl.Status {
		p.log.Info("hosted: plan status changed", "from", prev.Status, "to", pl.Status)
	}
	return httpx.OK(w, pl)
}

type hostedUserRequest struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Subject string `json:"subject"` // the account id at the service (OIDC sub)
}

func (p *Platform) hostedCreateUser(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req hostedUserRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	name, err := checkName(req.Name)
	if err != nil {
		return err
	}
	if req.Subject == "" || len(req.Subject) > 100 {
		return httpx.BadRequest("subject is required")
	}
	if !p.d.Store.MailOpen() {
		return httpx.ErrIndexLocked
	}
	pl := p.hostedPlan(ctx)
	subject := p.cfg.OIDC.Issuer + "#" + req.Subject
	var out *userRow
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE oidc_subject = ?`, subject)); err == nil {
			out = u // already there: the call is retried
			return nil
		}
		n, err := countUsers(ctx, tx)
		if err != nil {
			return err
		}
		if pl.Limits.Users > 0 && n >= pl.Limits.Users {
			return httpx.E(http.StatusConflict, CodePlanLimit, "This plan has no room for another person.")
		}
		out, err = p.createUser(ctx, tx, newUser{Email: email, Name: name, Role: core.RoleMember, OIDCSubject: subject})
		return err
	})
	if err != nil {
		return err
	}
	p.log.Info("hosted: user created", "user", out.ID)
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": out.ID})
	return nil
}

func (p *Platform) hostedUser(r *http.Request) (*userRow, error) {
	u, err := getUser(r.Context(), p.d.Store.R, r.PathValue("id"))
	if err != nil {
		return nil, notFoundIfMissing(err, "User")
	}
	return u, nil
}

func (p *Platform) hostedUpdateUser(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	var req struct {
		Email    *string `json:"email"`
		Name     *string `json:"name"`
		Disabled *bool   `json:"disabled"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		now := store.Now()
		if req.Email != nil {
			e, err := checkEmail(*req.Email)
			if err != nil {
				return err
			}
			if e != u.Email {
				if _, err := tx.Exec(`UPDATE users SET email = ?, updated_at = ? WHERE id = ?`, e, now, u.ID); err != nil {
					if strings.Contains(err.Error(), "UNIQUE") {
						return httpx.Conflict("Another account on this Hub uses that address", nil)
					}
					return err
				}
				if err := p.recordEvent(tx, u.ID, "email_changed", "Postern+", "", ""); err != nil {
					return err
				}
			}
		}
		if req.Name != nil {
			n, err := checkName(*req.Name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE users SET name = ?, updated_at = ? WHERE id = ?`, n, now, u.ID); err != nil {
				return err
			}
		}
		if req.Disabled != nil {
			if _, err := tx.Exec(`UPDATE users SET disabled = ?, updated_at = ? WHERE id = ?`, boolInt(*req.Disabled), now, u.ID); err != nil {
				return err
			}
			if *req.Disabled {
				var err error
				if revoked, err = revokeSessionsTx(ctx, tx, `user_id = ?`, u.ID); err != nil {
					return err
				}
			}
		}
		if p.d.Store.MailOpen() {
			return p.emitUser(ctx, tx, u.ID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.kickSessions(revoked)
	return httpx.NoContent(w)
}

func (p *Platform) hostedDeleteUser(w http.ResponseWriter, r *http.Request) error {
	if !p.d.Store.MailOpen() {
		return httpx.ErrIndexLocked
	}
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	if err := p.deleteUser(r.Context(), u.ID); err != nil {
		return err
	}
	return httpx.NoContent(w)
}

func (p *Platform) hostedRevokeSessions(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	var sessions []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		sessions, err = revokeSessionsTx(ctx, tx, `user_id = ?`, u.ID)
		if err != nil {
			return err
		}
		return p.recordEvent(tx, u.ID, "signed_out_everywhere", "Postern+", "", signedOutDetail(len(sessions)))
	})
	if err != nil {
		return internal(err)
	}
	p.kickSessions(sessions)
	p.ws.revokeUser(u.ID)
	return httpx.OK(w, map[string]int{"sessions": len(sessions)})
}

// hostedEncryption is Encryption plus the Hub user id (the portal wraps keys
// with additional data that names it).
type hostedEncryption struct {
	Encryption
	UserID string `json:"userId"`
}

func (p *Platform) hostedGetEncryption(w http.ResponseWriter, r *http.Request) error {
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	st, err := p.encryptionState(r.Context(), u.ID)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, hostedEncryption{Encryption: st, UserID: u.ID})
}

// hostedSetupEncryption sets the encryption password of a new hosted user.
// The portal made everything in the browser, the data key included: this user
// has nothing sealed yet, so the Hub adopts the new key instead of rotating.
func (p *Platform) hostedSetupEncryption(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	var req enableRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if e, err := getEncryption(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if e != nil {
		return errZeroAccessOn
	}
	salt, err := checkKDF(req.KDF)
	if err != nil {
		return err
	}
	wk, err := wrapped("wrappedK", req.WrappedK)
	if err != nil {
		return err
	}
	wkr, err := wrapped("wrappedKRecovery", req.WrappedKRecovery)
	if err != nil {
		return err
	}
	wdek, err := wrapped("wrappedDek", req.WrappedDEK)
	if err != nil {
		return err
	}
	kcv, err := unb64("kcv", req.KCV, 32)
	if err != nil {
		return err
	}
	if len(req.AuthKey) < 40 || len(req.RecoveryAuth) < 40 {
		return httpx.BadRequest("authKey and recoveryAuth are required")
	}
	if p.d.Store.MailOpen() {
		var n int
		if err := p.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_mailboxes WHERE user_id = ?`, u.ID).Scan(&n); err != nil {
			return internal(err)
		}
		if n > 0 {
			return httpx.Conflict("This account already has mailboxes; set the encryption password in the app instead.", nil)
		}
	}
	authHash, err := hashPassword(req.AuthKey)
	if err != nil {
		return internal(err)
	}
	recHash, err := hashPassword(req.RecoveryAuth)
	if err != nil {
		return internal(err)
	}
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.d.Vault.AdoptAccountKey(tx, u.ID, wdek, kcv); err != nil {
			return httpx.BadRequest("%v", err)
		}
		now := store.Now()
		if _, err := tx.Exec(`INSERT INTO user_encryption(user_id, kdf, salt, kdf_t, kdf_m, kdf_p, wrapped_k, wrapped_k_recovery,
			recovery_auth_hash, created_at, updated_at) VALUES (?, 'argon2id', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, salt, req.KDF.T, req.KDF.M, req.KDF.P, wk, wkr, recHash, now, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, authHash, now, u.ID); err != nil {
			return err
		}
		var err error
		if revoked, err = revokeSessionsTx(ctx, tx, `user_id = ?`, u.ID); err != nil {
			return err
		}
		if p.d.Store.MailOpen() {
			if err := p.emitUser(ctx, tx, u.ID); err != nil {
				return err
			}
		}
		return p.recordEvent(tx, u.ID, "encryption_enabled", "Postern+", "", "")
	})
	if err != nil {
		return err
	}
	p.kickSessions(revoked)
	p.log.Info("hosted: encryption password set", "user", u.ID)
	return p.writeEncryption(w, ctx, u.ID)
}

func (p *Platform) hostedChangeEncryptionPassword(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	var req struct {
		CurrentAuthKey string `json:"currentAuthKey"`
		AuthKey        string `json:"authKey"`
		KDF            KDF    `json:"kdf"`
		WrappedK       string `json:"wrappedK"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	salt, err := checkKDF(req.KDF)
	if err != nil {
		return err
	}
	wk, err := wrapped("wrappedK", req.WrappedK)
	if err != nil {
		return err
	}
	if len(req.AuthKey) < 40 {
		return httpx.BadRequest("authKey is required")
	}
	if e, err := getEncryption(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if e == nil {
		return errNotZeroAccess
	}
	key := "acct:" + u.Email
	if p.limits.account.blocked(key) {
		return rateLimited(w, p.limits.account.retryAfter(key))
	}
	if !u.hasPassword() || !verifyPassword(u.PasswordHash.String, req.CurrentAuthKey) {
		p.limits.account.fail(key)
		return errIncorrectPassword
	}
	return p.setEncryptionPassword(w, r, u.ID, "", req.AuthKey, req.KDF, salt, wk, "password_changed")
}

func (p *Platform) hostedUnlockKey(w http.ResponseWriter, r *http.Request) error {
	return httpx.OK(w, map[string]string{"publicKey": encB64(p.hosted.unlockKey.PublicKey().Bytes())})
}

// hostedUnlock opens a data key the portal sealed to this process's unlock
// key (the service only relays the box) and unlocks the user.
func (p *Platform) hostedUnlock(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	var req struct {
		SealedKey string `json:"sealedKey"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	box, err := base64.StdEncoding.DecodeString(req.SealedKey)
	if err != nil {
		return httpx.BadRequest("sealedKey is not base64")
	}
	key, err := zakeys.OpenSealed(p.hosted.unlockKey, box, hostedauth.UnlockPurpose)
	if err != nil || len(key) != 32 {
		return httpx.E(http.StatusBadRequest, httpx.CodeInvalidRequest, "The key wasn't sealed for this Hub. Fetch the unlock key again.")
	}
	if err := p.d.Vault.Unlock(ctx, u.ID, key); err != nil {
		if errors.Is(err, vault.ErrDecrypt) {
			return httpx.E(http.StatusForbidden, httpx.CodeForbidden, "That key doesn't unlock this account.")
		}
		return internal(err)
	}
	p.log.Info("user data unlocked", "user", u.ID, "via", "Postern+")
	return httpx.OK(w, map[string]bool{"locked": false})
}

// hostedExport builds the user's account export (as GET /api/v1/account/export)
// and encrypts it with a key derived from their data key, so the service
// stores and serves only ciphertext; the portal decrypts it in the browser.
func (p *Platform) hostedExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, err := p.hostedUser(r)
	if err != nil {
		return err
	}
	dek, err := p.d.Vault.DataKey(ctx, u.ID)
	if err != nil {
		return err // locked: 423
	}
	if !p.d.Store.MailOpen() {
		return httpx.ErrIndexLocked
	}
	body, err := p.buildExport(ctx, &core.Principal{UserID: u.ID, Role: u.Role, Client: core.ClientWeb})
	if err != nil {
		return internal(err)
	}
	key, err := ExportKey(dek)
	if err != nil {
		return internal(err)
	}
	sealed := zakeys.Seal(key, body, "export:"+u.ID)
	p.recordEventNow(ctx, u.ID, "export", "Postern+", "", "")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(sealed)
	return nil
}

// ExportKey derives the key of an encrypted hosted export from the data key.
func ExportKey(dek []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, dek, nil, hostedauth.ExportInfo, 32)
}
