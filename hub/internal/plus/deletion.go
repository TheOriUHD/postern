package plus

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// ─── data export ───

func (s *Service) exportPath(id string) string {
	return filepath.Join(s.cfg.DataDir, "exports", id+".bin")
}

func (s *Service) hExportCreate(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	_, c, err := s.hubOf(ctx, p.acct)
	if err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exports WHERE account_id = ? AND (status = 'building' OR created_at > ?)`,
		p.acct.ID, ts(s.now().Add(-24*time.Hour))).Scan(&n); err != nil {
		return err
	}
	if n >= 5 {
		return apiErr(429, "rate_limited", "You've made several exports today. Use one of them, or try again tomorrow.")
	}
	var enc struct{ Locked, Enabled bool }
	if err := c.do(ctx, "GET", "/hosted/v1/users/"+p.acct.HubUserID.String+"/encryption", nil, &enc); err != nil {
		return hubUnavailable(err)
	}
	if enc.Locked {
		return apiErr(423, "locked", "Your Hub is locked. Unlock it with your encryption password first.")
	}
	id := newID("exp")
	now := s.now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO exports(id, account_id, status, created_at, expires_at) VALUES (?, ?, 'building', ?, ?)`,
		id, p.acct.ID, ts(now), ts(now.AddDate(0, 0, exportDays))); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "export_requested", "", s.clientIP(r))
	hubUser := p.acct.HubUserID.String
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Minute)
		defer cancel()
		size, err := s.buildExport(ctx, c, hubUser, id)
		if err != nil {
			s.log.Warn("export failed", "export", id, "err", err)
			_, _ = s.db.ExecContext(context.Background(), `UPDATE exports SET status = 'failed', error = ? WHERE id = ?`, err.Error(), id)
			return
		}
		_, _ = s.db.ExecContext(context.Background(), `UPDATE exports SET status = 'ready', size = ? WHERE id = ?`, size, id)
	}()
	return writeJSON(w, http.StatusAccepted, map[string]string{"id": id, "status": "building"})
}

// maxExportSize caps what is kept of the Hub's export stream.
var maxExportSize int64 = 2 << 30

func (s *Service) buildExport(ctx context.Context, c *hubClient, hubUser, id string) (int64, error) {
	resp, err := c.raw(ctx, "POST", "/hosted/v1/users/"+hubUser+"/export", nil, nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if err := os.MkdirAll(filepath.Dir(s.exportPath(id)), 0o700); err != nil {
		return 0, err
	}
	tmp := s.exportPath(id) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxExportSize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxExportSize {
		err = fmt.Errorf("export too large (over %d bytes)", maxExportSize)
	}
	if err == nil && resp.ContentLength >= 0 && n != resp.ContentLength {
		err = fmt.Errorf("export incomplete: got %d of %d bytes", n, resp.ContentLength)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return n, os.Rename(tmp, s.exportPath(id))
}

func (s *Service) hExports(w http.ResponseWriter, r *http.Request, p *principal) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, status, created_at, expires_at, size FROM exports WHERE account_id = ? ORDER BY created_at DESC LIMIT 20`, p.acct.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type exp struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		CreatedAt string `json:"createdAt"`
		ExpiresAt string `json:"expiresAt"`
		Size      int64  `json:"size"`
	}
	out := []exp{}
	for rows.Next() {
		var e exp
		if err := rows.Scan(&e.ID, &e.Status, &e.CreatedAt, &e.ExpiresAt, &e.Size); err != nil {
			return err
		}
		out = append(out, e)
	}
	return ok(w, out)
}

func (s *Service) hExportDownload(w http.ResponseWriter, r *http.Request, p *principal) error {
	var status, exp string
	id := r.PathValue("id")
	if err := s.db.QueryRowContext(r.Context(), `SELECT status, expires_at FROM exports WHERE id = ? AND account_id = ?`, id, p.acct.ID).Scan(&status, &exp); err != nil {
		return apiErr(404, "not_found", "That export doesn't exist.")
	}
	if status != "ready" || s.now().After(parseTS(exp)) {
		return apiErr(410, "gone", "This export isn't available any more. Make a new one.")
	}
	f, err := os.Open(s.exportPath(id))
	if err != nil {
		return apiErr(410, "gone", "This export isn't available any more. Make a new one.")
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="postern-export.bin"`)
	_, err = io.Copy(w, f)
	return err
}

func (s *Service) expireExports(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM exports WHERE status IN ('ready', 'failed') AND expires_at <= ?`, ts(s.now()))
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
		_ = os.Remove(s.exportPath(id))
		_, _ = s.db.ExecContext(ctx, `UPDATE exports SET status = 'expired' WHERE id = ?`, id)
	}
}

// ─── deleting an account ───

func (s *Service) hAccountDelete(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct {
		stepUpReq
		Confirm string `json:"confirm"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	if req.Password == "" {
		e := apiErr(403, "reauth_required", "Enter your password to delete your account.")
		e.Details = map[string]bool{"password": true}
		return e
	}
	if err := s.stepUp(ctx, r, p, req.Password, ""); err != nil {
		return err
	}
	if normalizeEmail(req.Confirm) != p.acct.Email {
		return apiErr(400, "invalid_request", "Type your email address to confirm.")
	}
	deletesAt, err := s.deleteAccount(ctx, p.acct, "self", s.clientIP(r))
	if err != nil {
		return err
	}
	s.clearCookies(w)
	return writeJSON(w, http.StatusAccepted, map[string]string{"deletesAt": deletesAt})
}

// hHubDeleteAccount: a user deleted their account in an app (App Store
// 5.1.1(v)); the Hub already confirmed it's them.
func (s *Service) hHubDeleteAccount(w http.ResponseWriter, r *http.Request, h *hubRow) error {
	ctx := r.Context()
	var req struct {
		HubUserID string `json:"hubUserId"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	a, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE hub_id = ? AND hub_user_id = ? AND closed_at IS NULL`, h.ID, req.HubUserID))
	if err != nil {
		return apiErr(404, "not_found", "No Postern+ account uses this Hub user.")
	}
	deletesAt, err := s.deleteAccount(ctx, a, "app", "")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusAccepted, map[string]string{"deletesAt": deletesAt, "manageUrl": s.cfg.URL + "/deleted"})
}

// deleteAccount closes an account. An owner's Hub, subscription and every
// family member's access end too; a member only leaves.
func (s *Service) deleteAccount(ctx context.Context, a *account, actor, ip string) (string, error) {
	now := s.now()
	deletesAt := ts(now.AddDate(0, 0, backupDays))
	email, lang, name := a.Email, a.Lang, a.Name
	if a.HubID.Valid && a.isOwner() {
		hubID := a.HubID.String
		if sub, err := s.subscriptionForHub(ctx, hubID); err == nil {
			if sub.ProviderSubID.Valid && sub.Status != "read_only" && sub.Status != "deleted" {
				if err := s.billing.CancelNow(ctx, sub.ProviderSubID.String); err != nil {
					s.log.Error("canceling at the provider failed", "subscription", sub.ID, "err", err)
				}
			}
			_, _ = s.db.ExecContext(ctx, `UPDATE subscriptions SET status = 'deleted', cancel_at_period_end = 0, updated_at = ? WHERE id = ?`, ts(now), sub.ID)
		}
		s.retireHub(ctx, hubID, a.ID, "family_owner_deleted")
	} else if a.HubID.Valid {
		if err := s.removeFromHub(ctx, a); err != nil {
			return "", err
		}
		if h, err := s.getHub(ctx, a.HubID.String); err == nil {
			s.audit(ctx, h.OwnerAccountID, "system", "family_left", a.Email+" deleted their account", "")
		}
	}
	err := s.db.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM sessions WHERE account_id = ?`, `DELETE FROM passkeys WHERE account_id = ?`, `DELETE FROM recovery_codes WHERE account_id = ?`,
			`DELETE FROM flows WHERE account_id = ?`, `DELETE FROM audit WHERE account_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, a.ID); err != nil {
				return err
			}
		}
		// Invoices stay (tax law) with the billing name and address they were
		// issued to; the account row keeps no personal data.
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET email = ?, name = '', password_hash = '', totp_secret = NULL, totp_pending = NULL,
			pending_email = NULL, hub_id = NULL, hub_user_id = NULL, hub_role = NULL, encryption_set_at = NULL, closed_at = ?, updated_at = ? WHERE id = ?`,
			"deleted+"+a.ID+"@invalid", ts(now), ts(now), a.ID)
		return err
	})
	if err != nil {
		return "", err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM exports WHERE account_id = ?`, a.ID)
	if err == nil {
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			_ = os.Remove(s.exportPath(id))
		}
		_, _ = s.db.ExecContext(ctx, `DELETE FROM exports WHERE account_id = ?`, a.ID)
	}
	s.audit(ctx, "", actor, "account_deleted", a.ID, ip)
	s.send(ctx, email, lang, "account_deleted", map[string]string{"Name": name, "Date": deletesAt})
	return deletesAt, nil
}

// retireHub detaches everyone from a Hub, tells the family members, and
// stops and deletes the Hub in the background.
func (s *Service) retireHub(ctx context.Context, hubID, ownerID, memberNotice string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE family_invites SET revoked_at = ? WHERE hub_id = ? AND accepted_at IS NULL AND revoked_at IS NULL`, ts(s.now()), hubID)
	rows, err := s.db.QueryContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE hub_id = ? AND closed_at IS NULL`, hubID)
	if err == nil {
		var members []*account
		for rows.Next() {
			if m, err := scanAccount(rows); err == nil {
				members = append(members, m)
			}
		}
		rows.Close()
		var ownerName string
		_ = s.db.QueryRowContext(ctx, `SELECT name FROM accounts WHERE id = ?`, ownerID).Scan(&ownerName)
		for _, m := range members {
			_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET hub_id = NULL, hub_user_id = NULL, hub_role = NULL, encryption_set_at = NULL, updated_at = ? WHERE id = ?`,
				ts(s.now()), m.ID)
			if m.ID != ownerID && memberNotice != "" {
				s.audit(ctx, m.ID, "system", "family_removed", "the family's Hub was deleted", "")
				s.send(ctx, m.Email, m.Lang, memberNotice, map[string]string{"Name": ownerName, "Link": s.cfg.URL + "/plan"})
			}
		}
	}
	s.setHubStatus(ctx, hubID, "deleting", "")
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		// Let a Hub that asked for this get its answer out first.
		select {
		case <-time.After(2 * time.Second):
		case <-s.ctx.Done():
			return
		}
		if err := s.destroyHub(s.ctx, hubID); err != nil {
			s.log.Error("deleting a Hub failed; the scheduler retries", "hub", hubID, "err", err)
		}
	}()
}

func (s *Service) destroyHub(ctx context.Context, hubID string) error {
	h, err := s.getHub(ctx, hubID)
	if err != nil {
		return err
	}
	if h.Status == "deleted" {
		return nil
	}
	if err := s.prov.Destroy(ctx, h); err != nil {
		return fmt.Errorf("destroy: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE hubs SET status = 'deleted', deleted_at = ?, updated_at = ?, port = NULL WHERE id = ?`, ts(s.now()), ts(s.now()), hubID)
	s.hubMu.Lock()
	delete(s.hubClients, hubID)
	s.hubMu.Unlock()
	forgetWebmailHub(hubID)
	s.log.Info("hub deleted", "hub", hubID)
	return err
}

// endReadOnly deletes a Hub whose read-only time is over. The owner keeps a
// Postern+ account without a Hub (they can start again).
func (s *Service) endReadOnly(ctx context.Context, sub *subscription) {
	if _, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET status = 'deleted', updated_at = ? WHERE id = ?`, ts(s.now()), sub.ID); err != nil {
		return
	}
	owner, _ := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ?`, sub.AccountID))
	s.audit(ctx, sub.AccountID, "system", "hub_deleted", "read-only time ended", "")
	s.retireHub(ctx, sub.HubID, sub.AccountID, "family_hub_deleted")
	if owner != nil && !owner.ClosedAt.Valid {
		s.sendBilling(ctx, owner, "hub_deleted", map[string]string{"Link": s.cfg.URL + "/plan"})
	}
}
