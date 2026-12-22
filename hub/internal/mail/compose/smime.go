package compose

// S/MIME certificates (docs/dev/SMIME.md). A person uploads a .p12 once, on any device; the
// Hub keeps it sealed, and every device engine caches a copy the way it caches mailbox
// sign-ins, so whichever side sends the message can sign it.

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/api"
	hubcore "postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/compose/smimesign"
	"postern/hub/internal/store"
)

const (
	aadSMIME     = "smime:" // + certificate id
	maxP12Bytes  = 256 << 10
	smimeSyncFor = 5 * time.Second
	smimeEvery   = 10 * time.Minute
)

// SMIMECertificate is protocol SmimeCertificate.
type SMIMECertificate struct {
	ID            string   `json:"id"`
	Emails        []string `json:"emails"`
	Name          string   `json:"name"`
	Issuer        string   `json:"issuer"`
	NotBefore     string   `json:"notBefore"`
	NotAfter      string   `json:"notAfter"`
	Expired       bool     `json:"expired"`
	SignByDefault bool     `json:"signByDefault"`
	Fingerprint   string   `json:"fingerprint"`
}

// smimeSecret is one entry of GET /vault/smime.
type smimeSecret struct {
	SMIMECertificate
	smimesign.Identity
}

func (s *Service) smimeRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/smime", api.Authed, s.handleListSMIME)
	srv.Handle("POST /api/v1/smime", api.Authed, s.handleAddSMIME)
	srv.Handle("PATCH /api/v1/smime/{id}", api.Authed, s.handleUpdateSMIME)
	srv.Handle("DELETE /api/v1/smime/{id}", api.Authed, s.handleDeleteSMIME)
	srv.Handle("GET /api/v1/vault/smime", api.Authed, s.handleSMIMEVault)
}

func (s *Service) listSMIME(ctx context.Context, userID string) ([]SMIMECertificate, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, emails, name, issuer, not_before, not_after, sign_by_default, fingerprint
		FROM smime_certs WHERE user_id = ? ORDER BY not_after DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SMIMECertificate{}
	for rows.Next() {
		var c SMIMECertificate
		var emails string
		if err := rows.Scan(&c.ID, &emails, &c.Name, &c.Issuer, &c.NotBefore, &c.NotAfter, &c.SignByDefault, &c.Fingerprint); err != nil {
			return nil, err
		}
		c.Emails = strings.Fields(emails)
		if t, err := store.ParseTime(c.NotAfter); err == nil {
			c.Expired = s.clock.Now().After(t)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) sealSMIME(ctx context.Context, userID, id string, identity *smimesign.Identity) ([]byte, error) {
	plain, err := json.Marshal(identity)
	if err != nil {
		return nil, err
	}
	if s.client() {
		return s.d.Vault.SealHub(plain, aadSMIME+id)
	}
	return s.d.Vault.Seal(ctx, userID, plain, aadSMIME+id)
}

func (s *Service) openSMIME(ctx context.Context, userID, id string) (*smimesign.Identity, error) {
	var sealed []byte
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT sealed FROM smime_certs WHERE id = ? AND user_id = ?`, id, userID).Scan(&sealed); err != nil {
		return nil, err
	}
	var plain []byte
	var err error
	if s.client() {
		plain, err = s.d.Vault.OpenHub(sealed, aadSMIME+id)
	} else {
		plain, err = s.d.Vault.Open(ctx, userID, sealed, aadSMIME+id)
	}
	if err != nil {
		return nil, err
	}
	var identity smimesign.Identity
	return &identity, json.Unmarshal(plain, &identity)
}

func (s *Service) putSMIME(ctx context.Context, userID string, c SMIMECertificate, identity *smimesign.Identity) error {
	sealed, err := s.sealSMIME(ctx, userID, c.ID, identity)
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO smime_certs(id, user_id, emails, name, issuer, not_before, not_after, fingerprint, sign_by_default, sealed, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.ID, userID, strings.Join(c.Emails, " "), c.Name, c.Issuer, c.NotBefore, c.NotAfter, c.Fingerprint, c.SignByDefault, sealed, store.Now())
		return err
	})
}

func (s *Service) handleListSMIME(w http.ResponseWriter, r *http.Request) error {
	userID := httpx.MustPrincipal(r).UserID
	if s.client() {
		if err := s.syncSMIME(r.Context(), userID); err != nil {
			s.log.Debug("certificate sync", "err", err) // the Hub is away: the copy answers
		}
	}
	list, err := s.listSMIME(r.Context(), userID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"certificates": list})
}

func (s *Service) handleAddSMIME(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		Data     string `json:"data"` // the .p12, base64
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(data) == 0 || len(data) > maxP12Bytes {
		return httpx.BadRequest("%s", i18n.T(s.requestLang(r, p.UserID), smimesign.ErrFile.Error()))
	}
	identity, info, err := smimesign.Load(data, in.Password, s.clock.Now())
	if err != nil {
		return httpx.BadRequest("%s", i18n.Translate(s.requestLang(r, p.UserID), err.Error()))
	}
	c := SMIMECertificate{
		ID: ids.New("smime"), Emails: info.Emails, Name: info.Name, Issuer: info.Issuer,
		NotBefore: store.FormatTime(info.NotBefore), NotAfter: store.FormatTime(info.NotAfter),
		Fingerprint: info.Fingerprint, SignByDefault: true,
	}
	// A renewal replaces the certificate it renews: one per address is what people expect.
	old, err := s.listSMIME(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	for _, o := range old {
		for _, e := range o.Emails {
			if containsEmail(c.Emails, e) {
				if err := s.removeSMIME(r.Context(), p.UserID, o.ID); err != nil {
					return httpx.Internal(err)
				}
				break
			}
		}
	}
	if err := s.putSMIME(r.Context(), p.UserID, c, identity); err != nil {
		return httpx.Internal(err)
	}
	s.smimeEvent(r, p.UserID, "smime_added", strings.Join(c.Emails, ", "))
	return httpx.OK(w, map[string]any{"certificate": c})
}

func (s *Service) handleUpdateSMIME(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		SignByDefault *bool `json:"signByDefault"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	if in.SignByDefault != nil {
		if err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE smime_certs SET sign_by_default = ?, updated_at = ? WHERE id = ? AND user_id = ?`, *in.SignByDefault, store.Now(), id, p.UserID)
			return err
		}); err != nil {
			return httpx.Internal(err)
		}
	}
	list, err := s.listSMIME(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return httpx.OK(w, map[string]any{"certificate": c})
		}
	}
	return httpx.NotFound("Certificate")
}

func (s *Service) removeSMIME(ctx context.Context, userID, id string) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM smime_certs WHERE id = ? AND user_id = ?`, id, userID)
		return err
	})
}

func (s *Service) handleDeleteSMIME(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	if err := s.removeSMIME(r.Context(), p.UserID, r.PathValue("id")); err != nil {
		return httpx.Internal(err)
	}
	s.smimeEvent(r, p.UserID, "smime_removed", "")
	return httpx.OK(w, map[string]any{})
}

// handleSMIMEVault hands the private keys to the person's own apps, under the same rule as
// mailbox sign-ins: an app session that was signed in with a credential, never a browser.
func (s *Service) handleSMIMEVault(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	if p.ViaCookie || (p.Client != hubcore.ClientDesktop && p.Client != hubcore.ClientIOS && p.Client != hubcore.ClientAndroid) {
		return httpx.Forbidden("Certificates are only available to the desktop and mobile apps.")
	}
	if !p.Trusted {
		return httpx.E(http.StatusForbidden, httpx.CodeReauthRequired,
			"Sign in on this device with your password, passkey or single sign-on to sign mail here.")
	}
	list, err := s.listSMIME(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	out := []smimeSecret{}
	for _, c := range list {
		identity, err := s.openSMIME(r.Context(), p.UserID, c.ID)
		if err != nil {
			return httpx.Internal(err)
		}
		out = append(out, smimeSecret{c, *identity})
	}
	if len(out) > 0 {
		s.smimeEvent(r, p.UserID, "vault_access", "S/MIME certificates")
	}
	return httpx.OK(w, map[string]any{"certificates": out})
}

func (s *Service) requestLang(r *http.Request, userID string) i18n.Lang {
	locale, _ := i18n.ForUser(r.Context(), s.d.Settings, s.d.Store.R, userID, i18n.FromRequest(r))
	return locale.Lang
}

func (s *Service) smimeEvent(r *http.Request, userID, kind, detail string) {
	if rec, ok := s.d.Auth.(interface {
		RecordSecurityEvent(context.Context, *http.Request, string, string, string)
	}); ok {
		rec.RecordSecurityEvent(r.Context(), r, userID, kind, detail)
	}
}

// syncSMIME brings a device's cache in line with the Hub. The keys are only fetched when a
// certificate is new here. Without the Hub the cache stays as it is.
func (s *Service) syncSMIME(ctx context.Context, userID string) error {
	ctx, cancel := context.WithTimeout(ctx, smimeSyncFor)
	defer cancel()
	var remote struct {
		Certificates []SMIMECertificate `json:"certificates"`
	}
	if err := s.control.HubJSON(ctx, http.MethodGet, "/api/v1/smime", nil, &remote); err != nil {
		return err
	}
	local, err := s.listSMIME(ctx, userID)
	if err != nil {
		return err
	}
	have := map[string]SMIMECertificate{}
	for _, c := range local {
		have[c.ID] = c
	}
	missing := false
	for _, c := range remote.Certificates {
		old, ok := have[c.ID]
		delete(have, c.ID)
		if !ok {
			missing = true
		} else if old.SignByDefault != c.SignByDefault {
			if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
				_, err := tx.Exec(`UPDATE smime_certs SET sign_by_default = ? WHERE id = ?`, c.SignByDefault, c.ID)
				return err
			}); err != nil {
				return err
			}
		}
	}
	for id := range have { // removed or replaced on the Hub
		if err := s.removeSMIME(ctx, userID, id); err != nil {
			return err
		}
	}
	if !missing {
		return nil
	}
	var secrets struct {
		Certificates []smimeSecret `json:"certificates"`
	}
	if err := s.control.HubJSON(ctx, http.MethodGet, "/api/v1/vault/smime", nil, &secrets); err != nil {
		return err
	}
	for _, c := range secrets.Certificates {
		if err := s.putSMIME(ctx, userID, c.SMIMECertificate, &c.Identity); err != nil {
			return err
		}
	}
	return nil
}

// keepSMIME fetches certificates ahead of need, so a device can sign while the Hub is away.
func (s *Service) keepSMIME(ctx context.Context) {
	wait := 15 * time.Second // the engine signs in to the Hub first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = smimeEvery
		rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id FROM users`)
		if err != nil {
			continue
		}
		var users []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				users = append(users, id)
			}
		}
		rows.Close()
		for _, id := range users {
			if err := s.syncSMIME(ctx, id); err != nil {
				s.log.Debug("certificate sync", "err", err)
			}
		}
	}
}

// signMessage signs raw when the draft asks for it, or, when the draft doesn't say, when the
// sender's certificate signs by default. It never sends unsigned what was meant to be signed,
// except with an expired certificate that the draft didn't ask for.
func (s *Service) signMessage(ctx context.Context, userID, from string, want *bool, raw []byte) ([]byte, error) {
	if want != nil && !*want {
		return raw, nil
	}
	var syncErr error
	if s.client() {
		syncErr = s.syncSMIME(ctx, userID) // the cache serves when the Hub is away
	}
	list, err := s.listSMIME(ctx, userID)
	if err != nil {
		return nil, err
	}
	var cert *SMIMECertificate
	for i := range list {
		if containsEmail(list[i].Emails, from) {
			cert = &list[i]
			break
		}
	}
	explicit := want != nil
	locale, _ := i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, userID, i18n.Device{})
	fail := func(format string, args ...any) error { return permanentf("%s", i18n.T(locale.Lang, format, args...)) }
	switch {
	case cert == nil:
		if !explicit {
			return raw, nil
		}
		if syncErr != nil {
			return nil, fail("This device doesn't have your certificate yet. Connect to your Hub once, or turn signing off for this message.")
		}
		return nil, fail("There is no certificate for %s. Add one in Settings, or turn signing off for this message.", from)
	case !explicit && (!cert.SignByDefault || cert.Expired):
		return raw, nil
	case cert.Expired:
		return nil, fail("Your certificate for %s has expired. Add the new one in Settings, or turn signing off for this message.", from)
	}
	identity, err := s.openSMIME(ctx, userID, cert.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail("Your certificate changed while this was being sent. Send it again.")
	}
	if err != nil {
		return nil, err
	}
	return smimesign.Sign(raw, identity, "")
}

func containsEmail(list []string, email string) bool {
	for _, e := range list {
		if strings.EqualFold(e, email) {
			return true
		}
	}
	return false
}
