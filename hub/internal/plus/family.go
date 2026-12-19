package plus

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type invite struct {
	ID, HubID, Email, InvitedBy, CreatedAt, ExpiresAt string
}

func (s *Service) inviteByToken(ctx context.Context, tok string) (*invite, error) {
	var i invite
	var exp string
	err := s.db.QueryRowContext(ctx, `SELECT id, hub_id, email, invited_by, created_at, expires_at FROM family_invites
		WHERE token_hash = ? AND accepted_at IS NULL AND revoked_at IS NULL`, hashToken(tok)).Scan(&i.ID, &i.HubID, &i.Email, &i.InvitedBy, &i.CreatedAt, &exp)
	if err != nil {
		return nil, err
	}
	i.ExpiresAt = exp
	if s.now().After(parseTS(exp)) {
		return nil, sql.ErrNoRows
	}
	return &i, nil
}

func (s *Service) familyOwner(ctx context.Context, p *principal) (*subscription, error) {
	sub, err := s.ownerSub(ctx, p)
	if err != nil {
		return nil, err
	}
	if sub.Plan != "family" {
		return nil, apiErr(409, "conflict", "Family members need the Family plan.")
	}
	return sub, nil
}

func (s *Service) seatsUsed(ctx context.Context, hubID string) (members, invites int, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE hub_id = ? AND closed_at IS NULL`, hubID).Scan(&members); err != nil {
		return
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM family_invites WHERE hub_id = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?`,
		hubID, ts(s.now())).Scan(&invites)
	return
}

func (s *Service) hFamily(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	if !p.acct.HubID.Valid {
		return errNoHub
	}
	hubID := p.acct.HubID.String
	sub, err := s.subscriptionForHub(ctx, hubID)
	if err != nil {
		return errNoHub
	}
	pl, _ := planByID(sub.Plan)
	type member struct {
		AccountID string `json:"accountId"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		Role      string `json:"role"`
		JoinedAt  string `json:"joinedAt"`
	}
	type inv struct {
		ID        string `json:"id"`
		Email     string `json:"email"`
		CreatedAt string `json:"createdAt"`
		ExpiresAt string `json:"expiresAt"`
	}
	out := struct {
		Seats   int      `json:"seats"`
		Members []member `json:"members"`
		Invites []inv    `json:"invites"`
	}{Seats: pl.People, Members: []member{}, Invites: []inv{}}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.name, a.email, a.hub_role, COALESCE((SELECT MIN(at) FROM audit WHERE account_id = a.id AND action IN ('family_joined')), a.created_at)
		FROM accounts a WHERE a.hub_id = ? AND a.closed_at IS NULL ORDER BY a.hub_role DESC, a.name`, hubID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.AccountID, &m.Name, &m.Email, &m.Role, &m.JoinedAt); err != nil {
			rows.Close()
			return err
		}
		out.Members = append(out.Members, m)
	}
	rows.Close()
	if p.acct.isOwner() {
		rows, err := s.db.QueryContext(ctx, `SELECT id, email, created_at, expires_at FROM family_invites WHERE hub_id = ? AND accepted_at IS NULL
			AND revoked_at IS NULL AND expires_at > ? ORDER BY created_at`, hubID, ts(s.now()))
		if err != nil {
			return err
		}
		for rows.Next() {
			var i inv
			if err := rows.Scan(&i.ID, &i.Email, &i.CreatedAt, &i.ExpiresAt); err != nil {
				rows.Close()
				return err
			}
			out.Invites = append(out.Invites, i)
		}
		rows.Close()
	}
	return ok(w, out)
}

func (s *Service) hFamilyInvite(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Email string }
	if err := decode(r, &req); err != nil {
		return err
	}
	sub, err := s.familyOwner(ctx, p)
	if err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	if email == p.acct.Email {
		return apiErr(400, "invalid_request", "You're already on this plan.")
	}
	if other, err := getAccountByEmail(ctx, s.db, email); err == nil && other.HubID.Valid {
		if other.HubID.String == sub.HubID {
			return apiErr(409, "conflict", "This person is already in your family.")
		}
		return apiErr(409, "conflict", "This person already has a Postern+ plan. They need to delete their own Hub before they can join yours.")
	}
	members, invites, err := s.seatsUsed(ctx, sub.HubID)
	if err != nil {
		return err
	}
	if members+invites >= familyMaxSeat {
		return apiErr(409, "no_seats_left", "All 6 places are taken. Remove someone or withdraw an invite first.")
	}
	if err := s.limit(s.limits.mail, "mail:"+email); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE family_invites SET revoked_at = ? WHERE hub_id = ? AND email = ? AND accepted_at IS NULL AND revoked_at IS NULL`, ts(s.now()), sub.HubID, email)
	tok := token(24)
	now := s.now()
	i := invite{ID: newID("inv"), HubID: sub.HubID, Email: email, InvitedBy: p.acct.ID, CreatedAt: ts(now), ExpiresAt: ts(now.AddDate(0, 0, inviteDays))}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO family_invites(id, hub_id, email, token_hash, invited_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		i.ID, i.HubID, i.Email, hashToken(tok), i.InvitedBy, i.CreatedAt, i.ExpiresAt); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "family_invited", email, s.clientIP(r))
	lang := p.acct.Lang
	if other, err := getAccountByEmail(ctx, s.db, email); err == nil {
		lang = other.Lang
	}
	s.send(ctx, email, lang, "family_invite", map[string]string{"Name": p.acct.Name, "Link": s.cfg.URL + "/family/join?token=" + tok})
	return writeJSON(w, http.StatusCreated, map[string]string{"id": i.ID, "email": i.Email, "createdAt": i.CreatedAt, "expiresAt": i.ExpiresAt})
}

func (s *Service) hFamilyInviteDelete(w http.ResponseWriter, r *http.Request, p *principal) error {
	sub, err := s.familyOwner(r.Context(), p)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(r.Context(), `UPDATE family_invites SET revoked_at = ? WHERE id = ? AND hub_id = ? AND accepted_at IS NULL AND revoked_at IS NULL`,
		ts(s.now()), r.PathValue("id"), sub.HubID)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(404, "not_found", "That invite doesn't exist.")
	}
	return noContent(w)
}

func (s *Service) hInviteInfo(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := s.limit(s.limits.public, "ip:"+s.clientIP(r)); err != nil {
		return err
	}
	i, err := s.inviteByToken(ctx, r.URL.Query().Get("token"))
	if err != nil {
		return ok(w, map[string]any{"valid": false, "ownerName": "", "email": "", "accountExists": false})
	}
	var owner string
	_ = s.db.QueryRowContext(ctx, `SELECT name FROM accounts WHERE id = ?`, i.InvitedBy).Scan(&owner)
	_, exists := getAccountByEmail(ctx, s.db, i.Email)
	return ok(w, map[string]any{"valid": true, "ownerName": owner, "email": i.Email, "accountExists": exists == nil})
}

func (s *Service) hInviteAccept(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Token string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.joinFamily(ctx, p.acct, req.Token, s.clientIP(r)); err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, p.acct.ID)
	if err != nil {
		return err
	}
	return s.writeSession(w, ctx, a, 200)
}

// joinFamily puts the account on the inviter's Hub.
func (s *Service) joinFamily(ctx context.Context, a *account, tok, ip string) error {
	i, err := s.inviteByToken(ctx, tok)
	if err != nil {
		return apiErr(410, "gone", "This invite has expired or was withdrawn. Ask for a new one.")
	}
	if i.Email != a.Email {
		return apiErr(403, "forbidden", "This invite is for "+i.Email+". Sign in with that address.")
	}
	if a.HubID.Valid {
		return apiErr(409, "conflict", "You already have a Postern+ Hub. Delete it first to join a family.")
	}
	sub, err := s.subscriptionForHub(ctx, i.HubID)
	if err != nil || sub.Plan != "family" || sub.Status == "read_only" || sub.Status == "deleted" {
		return apiErr(409, "conflict", "This family plan isn't active any more.")
	}
	members, _, err := s.seatsUsed(ctx, i.HubID)
	if err != nil {
		return err
	}
	if members >= familyMaxSeat {
		return apiErr(409, "no_seats_left", "This family plan is full.")
	}
	h, err := s.getHub(ctx, i.HubID)
	if err != nil || h.Status != "running" {
		return apiErr(503, "hub_unavailable", "The family's Hub isn't running right now. Try again in a minute.")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET hub_id = ?, hub_role = 'member', updated_at = ? WHERE id = ? AND hub_id IS NULL`, i.HubID, ts(s.now()), a.ID)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(409, "conflict", "You already have a Postern+ Hub.")
	}
	c, err := s.hubClientFor(ctx, i.HubID)
	if err == nil {
		err = s.createHubUser(ctx, c, a)
	}
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE accounts SET hub_id = NULL, hub_role = NULL, hub_user_id = NULL WHERE id = ?`, a.ID)
		var he *hubError
		if errors.As(err, &he) && he.Status == http.StatusLocked {
			return apiErr(423, "locked", "The family's Hub is locked. Ask the owner to open Postern once, then try again.")
		}
		return hubUnavailable(err)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE family_invites SET accepted_at = ? WHERE id = ?`, ts(s.now()), i.ID)
	s.audit(ctx, a.ID, "self", "family_joined", i.HubID, ip)
	s.audit(ctx, i.InvitedBy, "system", "family_joined", a.Email, "")
	if owner, err := getAccount(ctx, s.db, i.InvitedBy); err == nil {
		s.send(ctx, owner.Email, owner.Lang, "family_joined", map[string]string{"Name": a.Name, "Email": a.Email})
	}
	return nil
}

// removeFromHub deletes the account's user (and data) on its Hub and
// detaches the account.
func (s *Service) removeFromHub(ctx context.Context, a *account) error {
	if a.HubID.Valid && a.HubUserID.Valid {
		c, err := s.hubClientFor(ctx, a.HubID.String)
		if err != nil {
			return err
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.do(cctx, "DELETE", "/hosted/v1/users/"+a.HubUserID.String, nil, nil); err != nil {
			var he *hubError
			if !(errors.As(err, &he) && he.Status == http.StatusNotFound) {
				return hubUnavailable(err)
			}
		}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET hub_id = NULL, hub_user_id = NULL, hub_role = NULL, encryption_set_at = NULL, updated_at = ? WHERE id = ?`,
		ts(s.now()), a.ID)
	return err
}

func (s *Service) hFamilyRemove(w http.ResponseWriter, r *http.Request, p *principal) error {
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
	m, err := getAccount(ctx, s.db, r.PathValue("accountId"))
	if err != nil || m.HubID.String != sub.HubID || m.ID == p.acct.ID {
		return apiErr(404, "not_found", "That person isn't in your family.")
	}
	if err := s.removeFromHub(ctx, m); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "family_removed", m.Email, s.clientIP(r))
	s.audit(ctx, m.ID, "operator:"+p.acct.ID, "family_removed", "removed by "+p.acct.Email, "")
	s.send(ctx, m.Email, m.Lang, "family_removed", map[string]string{"Name": p.acct.Name, "Link": s.cfg.URL + "/plan"})
	return noContent(w)
}

func (s *Service) hFamilyLeave(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req stepUpReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.stepUp(ctx, r, p, req.Password, req.code()); err != nil {
		return err
	}
	if !p.acct.HubID.Valid || p.acct.isOwner() {
		return apiErr(409, "conflict", "Only family members can leave. As the owner, cancel the plan or delete your account instead.")
	}
	hubID := p.acct.HubID.String
	if err := s.removeFromHub(ctx, p.acct); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "family_left", hubID, s.clientIP(r))
	if h, err := s.getHub(ctx, hubID); err == nil {
		if owner, err := getAccount(ctx, s.db, h.OwnerAccountID); err == nil {
			s.audit(ctx, owner.ID, "system", "family_left", p.acct.Email, "")
			s.send(ctx, owner.Email, owner.Lang, "family_left", map[string]string{"Name": p.acct.Name, "Email": p.acct.Email})
		}
	}
	return noContent(w)
}
