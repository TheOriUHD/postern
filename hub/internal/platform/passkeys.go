package platform

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

const passkeyFlowTTL = 5 * time.Minute

// Passkey is the protocol Passkey.
type Passkey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

// PasskeyBeginResponse is the protocol PasskeyBeginResponse; Options is the
// library's {publicKey: …} JSON form.
type PasskeyBeginResponse struct {
	FlowID  string `json:"flowId"`
	Options any    `json:"options"`
}

func passkeyAAD(passkeyID string) string { return "passkey:" + passkeyID }

// waUser adapts a user to webauthn.User.
type waUser struct {
	u     *userRow
	creds []webauthn.Credential
	ids   []string // passkey row id per credential
}

func (w *waUser) WebAuthnID() []byte                         { return w.u.WebAuthnID }
func (w *waUser) WebAuthnName() string                       { return w.u.Email }
func (w *waUser) WebAuthnDisplayName() string                { return w.u.Name }
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (w *waUser) rowID(credID []byte) string {
	for i, c := range w.creds {
		if bytes.Equal(c.ID, credID) {
			return w.ids[i]
		}
	}
	return ""
}

func (p *Platform) loadWAUser(ctx context.Context, u *userRow) (*waUser, error) {
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT id, credential FROM passkeys WHERE user_id = ? ORDER BY created_at`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	wu := &waUser{u: u}
	for rows.Next() {
		var id string
		var sealed []byte
		if err := rows.Scan(&id, &sealed); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if err := p.d.Vault.OpenAuthJSON(ctx, u.ID, sealed, passkeyAAD(id), &c); err != nil {
			p.log.Warn("unreadable passkey", "passkey", id, "err", err)
			continue
		}
		wu.creds = append(wu.creds, c)
		wu.ids = append(wu.ids, id)
	}
	return wu, rows.Err()
}

var errPasskeysUnavailable = httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured,
	"Passkeys need a secure connection: open the Hub over HTTPS (set POSTERN_PUBLIC_URL) or via localhost.")

// webauthnFor builds the relying party for the request: RP ID is the host of
// POSTERN_PUBLIC_URL (or of the request), the origin its scheme://host[:port].
func (p *Platform) webauthnFor(ctx context.Context, r *http.Request) (*webauthn.WebAuthn, error) {
	if !p.passkeysAvailable(r) {
		return nil, errPasskeysUnavailable
	}
	u, err := url.Parse(p.baseURL(r))
	if err != nil || u.Host == "" {
		return nil, errPasskeysUnavailable
	}
	return webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: p.hubName(ctx),
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
	})
}

func passkeyFailed(err error) error {
	msg := "Passkey verification failed"
	var pe *protocol.Error
	if errors.As(err, &pe) && pe.Details != "" {
		msg += ": " + pe.Details
	}
	return &httpx.Error{Status: http.StatusBadRequest, Code: httpx.CodeInvalidRequest, Message: msg, Err: err}
}

// ─── registration (authed) ───

func (p *Platform) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	wa, err := p.webauthnFor(ctx, r)
	if err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	// A passkey signs in by itself, also after the password was changed and this
	// device removed: adding one needs the same proof as changing the password.
	if err := p.confirmFromBody(w, r, pr, u); err != nil {
		return err
	}
	wu, err := p.loadWAUser(ctx, u)
	if err != nil {
		return internal(err)
	}
	rk := true
	creation, session, err := wa.BeginRegistration(wu,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			RequireResidentKey: &rk,
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   protocol.VerificationPreferred,
		}),
		webauthn.WithExclusions(webauthn.Credentials(wu.creds).CredentialDescriptors()),
	)
	if err != nil {
		return internal(err)
	}
	flowID := ids.New(ids.Flow)
	if err := p.saveFlow(ctx, flowID, flowPasskeyRegister, u.ID, session, passkeyFlowTTL); err != nil {
		return internal(err)
	}
	return httpx.OK(w, PasskeyBeginResponse{FlowID: flowID, Options: creation})
}

func (p *Platform) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		FlowID     string          `json:"flowId"`
		Credential json.RawMessage `json:"credential"`
		Name       string          `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	wa, err := p.webauthnFor(ctx, r)
	if err != nil {
		return err
	}
	var session webauthn.SessionData
	owner, err := p.takeFlow(ctx, req.FlowID, flowPasskeyRegister, &session)
	if err != nil {
		return err
	}
	if owner != pr.UserID {
		return errFlowExpired
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
	if err != nil {
		return passkeyFailed(err)
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	wu, err := p.loadWAUser(ctx, u)
	if err != nil {
		return internal(err)
	}
	cred, err := wa.CreateCredential(wu, session, parsed)
	if err != nil {
		return passkeyFailed(err)
	}
	devName := p.eventDeviceName(ctx, pr)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = devName
	}
	if name == "" {
		name = "Passkey"
	}
	name = truncate(name, 80)
	id := ids.New(ids.Passkey)
	sealed, err := p.d.Vault.SealAuthJSON(u.ID, cred, passkeyAAD(id))
	if err != nil {
		return internal(err)
	}
	now := store.Now()
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`INSERT INTO passkeys(id, user_id, credential_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, u.ID, cred.ID, name, sealed, now); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return httpx.Conflict("This passkey is already registered", nil)
			}
			return err
		}
		if err := p.recordEvent(tx, u.ID, "passkey_added", devName, p.clientIP(r), name); err != nil {
			return err
		}
		return p.emitUser(ctx, tx, u.ID)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, Passkey{ID: id, Name: name, CreatedAt: now})
}

func (p *Platform) handlePasskeyList(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	list, err := listPasskeys(r.Context(), p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, map[string]any{"passkeys": list})
}

func listPasskeys(ctx context.Context, q queryer, userID string) ([]Passkey, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, created_at, last_used_at FROM passkeys WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Passkey, 0)
	for rows.Next() {
		var pk Passkey
		var used sql.NullString
		if err := rows.Scan(&pk.ID, &pk.Name, &pk.CreatedAt, &used); err != nil {
			return nil, err
		}
		pk.LastUsedAt = used.String
		out = append(out, pk)
	}
	return out, rows.Err()
}

func (p *Platform) handlePasskeyDelete(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	id := r.PathValue("id")
	devName := p.eventDeviceName(ctx, pr)
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var name string
		err := tx.QueryRowContext(ctx, `SELECT name FROM passkeys WHERE id = ? AND user_id = ?`, id, pr.UserID).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.NotFound("Passkey")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM passkeys WHERE id = ? AND user_id = ?`, id, pr.UserID); err != nil {
			return err
		}
		if err := p.recordEvent(tx, pr.UserID, "passkey_removed", devName, p.clientIP(r), name); err != nil {
			return err
		}
		return p.emitUser(ctx, tx, pr.UserID)
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// ─── sign-in (public, discoverable credentials) ───

func (p *Platform) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := p.limitIP(w, r, p.limits.publicIP, "passkey"); err != nil {
		return err
	}
	// The body ({email?}) is optional and intentionally not used: always
	// offering a discoverable ceremony avoids revealing which accounts exist.
	wa, err := p.webauthnFor(ctx, r)
	if err != nil {
		return err
	}
	assertion, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return internal(err)
	}
	flowID := ids.New(ids.Flow)
	if err := p.saveFlow(ctx, flowID, flowPasskeyLogin, "", session, passkeyFlowTTL); err != nil {
		return internal(err)
	}
	return httpx.OK(w, PasskeyBeginResponse{FlowID: flowID, Options: assertion})
}

func (p *Platform) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var req struct {
		FlowID     string          `json:"flowId"`
		Credential json.RawMessage `json:"credential"`
		Client     string          `json:"client"`
		DeviceName string          `json:"deviceName"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	if err := p.limitIP(w, r, p.limits.loginIP, "login"); err != nil {
		return err
	}
	wa, err := p.webauthnFor(ctx, r)
	if err != nil {
		return err
	}
	var session webauthn.SessionData
	if _, err := p.takeFlow(ctx, req.FlowID, flowPasskeyLogin, &session); err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		return passkeyFailed(err)
	}
	var found *waUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := scanUser(p.d.Store.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE webauthn_id = ?`, userHandle))
		if err != nil {
			return nil, errors.New("unknown passkey")
		}
		wu, err := p.loadWAUser(ctx, u)
		if err != nil {
			return nil, err
		}
		found = wu
		return wu, nil
	}
	_, cred, err := wa.ValidatePasskeyLogin(handler, session, parsed)
	if err != nil {
		return httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "This passkey is not registered on this Hub")
	}
	if found == nil {
		return httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "This passkey is not registered on this Hub")
	}
	if cred.Authenticator.CloneWarning {
		p.recordEventNow(ctx, found.u.ID, "login_failed", cleanDeviceName(req.DeviceName, req.Client, r.UserAgent()),
			p.clientIP(r), "passkey signature counter went backwards (possible cloned authenticator)")
		return httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "This passkey could not be verified. Remove it and register it again.")
	}
	if found.u.Disabled {
		return errDisabled
	}
	pkID := found.rowID(cred.ID)
	sealed, err := p.d.Vault.SealAuthJSON(found.u.ID, cred, passkeyAAD(pkID))
	if err != nil {
		return internal(err)
	}
	si := p.signInFrom(r, req.Client, req.DeviceName, "passkey")
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		_, err := tx.Exec(`UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ? AND user_id = ?`,
			sealed, store.Now(), pkID, found.u.ID)
		return found.u.ID, err
	})
	if err != nil {
		return err
	}
	return p.writeAuth(w, r, req.Client, is, http.StatusOK)
}
