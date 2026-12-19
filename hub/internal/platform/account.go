package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

func (p *Platform) handleUpdateAccount(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Name  *string `json:"name"`
		Email *string `json:"email"`
		// Changing the sign-in email needs the current password (or TOTP
		// code for accounts without one), or a sign-in on this session in
		// the last few minutes (HS-02).
		CurrentPassword string `json:"currentPassword"`
		Code            string `json:"code"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	var name, email string
	var err error
	if req.Name != nil {
		if name, err = checkName(*req.Name); err != nil {
			return err
		}
	}
	if req.Email != nil {
		if email, err = checkEmail(*req.Email); err != nil {
			return err
		}
	}
	if email != "" {
		cur, err := getUser(ctx, p.d.Store.R, pr.UserID)
		if err != nil {
			return internal(err)
		}
		if email == cur.Email {
			email = ""
		} else if err := p.confirmIdentity(ctx, w, pr, cur, req.CurrentPassword, req.Code); err != nil {
			return err
		}
	}
	devName := p.eventDeviceName(ctx, pr)
	var out User
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		u, err := getUser(ctx, tx, pr.UserID)
		if err != nil {
			return err
		}
		if name != "" && name != u.Name {
			if _, err := tx.Exec(`UPDATE users SET name = ?, updated_at = ? WHERE id = ?`, name, store.Now(), u.ID); err != nil {
				return err
			}
		}
		if email != "" && email != u.Email {
			if other, err := getUserByEmail(ctx, tx, email); err == nil && other.ID != u.ID {
				return httpx.Conflict("Another account already uses this email address", nil)
			}
			if _, err := tx.Exec(`UPDATE users SET email = ?, updated_at = ? WHERE id = ?`, email, store.Now(), u.ID); err != nil {
				return err
			}
			if err := p.recordEvent(tx, u.ID, "email_changed", devName, p.clientIP(r), truncate(u.Email+" → "+email, 300)); err != nil {
				return err
			}
		}
		if err := p.emitUser(ctx, tx, u.ID); err != nil {
			return err
		}
		u, err = getUser(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		out, err = userJSON(ctx, tx, u)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (p *Platform) handleChangePassword(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
		Code            string `json:"code"` // TOTP, for setting a first password on an account without one
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkPassword(req.NewPassword); err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if za, err := zeroAccessUser(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if za {
		return errUseEncryptionPassword
	}
	// Changing a password needs the current one. Setting a first password
	// (passkey- or SSO-only account) needs a TOTP code or a recent sign-in
	// on this session (HS-02): it signs out every other device.
	if err := p.reauthenticate(ctx, w, pr, u, req.CurrentPassword, req.Code); err != nil {
		return err
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		return internal(err)
	}
	devName := p.eventDeviceName(ctx, pr)
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, store.Now(), u.ID); err != nil {
			return err
		}
		var err error
		if revoked, err = p.revokeOtherDevicesTx(ctx, tx, u.ID, pr.DeviceID); err != nil {
			return err
		}
		return p.recordEvent(tx, u.ID, "password_changed", devName, p.clientIP(r), fmt.Sprintf("signed out %d other device(s)", len(revoked)))
	})
	if err != nil {
		return err
	}
	for _, d := range revoked {
		p.ws.revokeDevice(d)
	}
	return httpx.NoContent(w)
}

// revokeOtherDevicesTx signs out every device of the user except keep ("" =
// all), deleting the device rows, and returns the revoked device ids.
func (p *Platform) revokeOtherDevicesTx(ctx context.Context, tx *store.Tx, userID, keep string) ([]string, error) {
	// The kept device's own companions (its watch) stay with it.
	rows, err := tx.QueryContext(ctx, `SELECT id FROM devices WHERE user_id = ? AND id <> ? AND (parent_device_id IS NULL OR parent_device_id <> ?)`, userID, keep, keep)
	if err != nil {
		return nil, err
	}
	var devs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		devs = append(devs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range devs {
		if _, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, id); err != nil {
			return nil, err
		}
		if err := p.d.Changes.Delete(tx, userID, "device", id); err != nil {
			return nil, err
		}
		if err := p.d.Changes.Delete(tx, userID, "deviceSettings", id); err != nil {
			return nil, err
		}
	}
	return devs, nil
}

// ─── export ───

func (p *Platform) handleExport(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := withRequest(r.Context(), r)
	body, err := p.buildExport(ctx, pr)
	if err != nil {
		return internal(err)
	}
	p.recordEventNow(ctx, pr.UserID, "export", p.eventDeviceName(ctx, pr), p.clientIP(r), "")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="postern-export-%s.json"`, time.Now().UTC().Format("20060102")))
	_, _ = w.Write(body)
	return nil
}

// buildExport assembles the account export of pr's user (JSON, one trailing newline).
func (p *Platform) buildExport(ctx context.Context, pr *core.Principal) ([]byte, error) {
	q := p.d.Store.R
	u, err := getUser(ctx, q, pr.UserID)
	if err != nil {
		return nil, err
	}
	uj, err := userJSON(ctx, q, u)
	if err != nil {
		return nil, err
	}
	devRows, err := listDevices(ctx, q, pr.UserID)
	if err != nil {
		return nil, err
	}
	type devExport struct {
		Device
		Settings DeviceSettings `json:"settings"`
	}
	devices := make([]devExport, 0, len(devRows))
	for _, d := range devRows {
		devices = append(devices, devExport{Device: d.json(pr.DeviceID), Settings: mergeOverrides(DefaultDeviceSettings(), parseOverrides(d.Settings))})
	}
	passkeys, err := listPasskeys(ctx, q, pr.UserID)
	if err != nil {
		return nil, err
	}
	events, err := listEvents(ctx, q, pr.UserID, 1000)
	if err != nil {
		return nil, err
	}
	acct, err := p.accountSettings(ctx, pr.UserID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	fillBootstrapArrays(out)
	if p.srv != nil {
		skip := []string{"hub", "device"}
		if pr.DeviceID == "" {
			skip = append(skip, "settings") // an export for the service: no device
		}
		boot, err := p.srv.BootstrapWithout(ctx, pr, skip...)
		if err != nil {
			return nil, err
		}
		for k, v := range boot {
			if k == "hub" || k == "device" {
				continue
			}
			out[k] = v
		}
	}
	out["format"] = "mailclient-account-export"
	out["formatVersion"] = 1
	out["exportedAt"] = store.Now()
	out["hubName"] = p.hubName(ctx)
	out["hubVersion"] = version.Version
	out["user"] = uj
	out["devices"] = devices
	out["passkeys"] = passkeys
	out["securityEvents"] = events
	out["accountSettings"] = acct
	if _, ok := out["settings"]; !ok {
		out["settings"] = map[string]any{"account": acct}
	}
	body, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// ─── deletion ───

type deleteAccountRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (p *Platform) handleDeleteAccount(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req deleteAccountRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if err := p.reauthenticate(ctx, w, pr, u, req.Password, req.Code); err != nil {
		return err
	}
	if err := p.deleteUser(ctx, u.ID); err != nil {
		return err
	}
	p.clearSessionCookie(w, r)
	return httpx.NoContent(w)
}

var errLastAdmin = httpx.Conflict("This is the only administrator. Make another user an administrator first.", nil)

// checkNotLastAdmin refuses to remove the last active admin while other users exist.
func checkNotLastAdmin(ctx context.Context, q queryer, u *userRow) error {
	if u.Role != core.RoleAdmin {
		return nil
	}
	admins, err := countAdmins(ctx, q)
	if err != nil {
		return err
	}
	users, err := countUsers(ctx, q)
	if err != nil {
		return err
	}
	if admins <= 1 && users > 1 {
		return errLastAdmin
	}
	return nil
}

// deleteUser deletes a user and all of their data: other subsystems' hooks
// first, then the vault key (crypto-shredding), the change log and every
// platform row (ON DELETE CASCADE).
func (p *Platform) deleteUser(ctx context.Context, userID string) error {
	u, err := getUser(ctx, p.d.Store.R, userID)
	if err != nil {
		return notFoundIfMissing(err, "User")
	}
	// Disabled and delete-requested users are not counted as active admins,
	// so removing them never strands the Hub without an administrator.
	if !u.Disabled {
		if err := checkNotLastAdmin(ctx, p.d.Store.R, u); err != nil {
			return err
		}
	}
	// Stop the user's sessions first so nothing new is written while hooks run.
	var sessions []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		sessions, err = revokeSessionsTx(ctx, tx, `user_id = ?`, userID)
		return err
	})
	if err != nil {
		return err
	}
	p.kickSessions(sessions)
	p.ws.revokeUser(userID)
	if err := p.d.Hooks.UserDeleted(ctx, userID); err != nil {
		return fmt.Errorf("delete user data: %w", err)
	}
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.d.Vault.DeleteUserKey(tx, userID); err != nil {
			return err
		}
		if err := p.d.Changes.DeleteUser(tx, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM auth_flows WHERE user_id = ?`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM users WHERE id = ?`, userID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.invalidateSettings(userID)
	p.log.Info("user deleted", "user", userID)
	return nil
}

// processDeletionRequests finishes deletions requested with `hub admin delete-user`.
func (p *Platform) processDeletionRequests(ctx context.Context) {
	if !p.d.Store.MailOpen() {
		return // deleting a user deletes their mail too: wait for the unlock
	}
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT id FROM users WHERE delete_requested = 1`)
	if err != nil {
		return
	}
	var idsToDelete []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			idsToDelete = append(idsToDelete, id)
		}
	}
	rows.Close()
	for _, id := range idsToDelete {
		if err := p.deleteUser(ctx, id); err != nil && !errors.Is(err, context.Canceled) {
			p.log.Warn("scheduled user deletion failed", "user", id, "err", err)
		}
	}
}
