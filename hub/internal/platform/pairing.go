package platform

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/edge"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
	"postern/hub/internal/zakeys"
)

const (
	pairingCodeTTL  = 5 * time.Minute
	pairingClaimTTL = 5 * time.Minute
	idPairingClaim  = "pcl"
)

// PairingCode is the protocol PairingCode.
type PairingCode struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expiresAt"`
	URL       string `json:"url"`
	QR        string `json:"qr"`
}

// PairingClaim is the protocol PairingClaim.
type PairingClaim struct {
	ClaimID   string `json:"claimId"`
	PollToken string `json:"pollToken"`
	ExpiresAt string `json:"expiresAt"`
}

// PairingClaimStatus is the protocol PairingClaimStatus.
type PairingClaimStatus struct {
	Status string      `json:"status"`
	Auth   *AuthResult `json:"auth,omitempty"`
	// SealedAccountKey: the approving device sealed the account key to the
	// public key this device claimed with (ZERO-ACCESS.md). Base64.
	SealedAccountKey string `json:"sealedAccountKey,omitempty"`
}

// normalizePairingCode uppercases and re-inserts the dash: "k7qf2m9x" → "K7QF-2M9X".
func normalizePairingCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	c := b.String()
	if len(c) != 8 {
		return ""
	}
	return c[:4] + "-" + c[4:]
}

func pairingCodeHash(code string) string { return ids.Hash("pairing:" + code) }

func (p *Platform) handlePairingCreate(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	code := ids.HumanCode()
	now := time.Now()
	exp := now.Add(pairingCodeTTL)
	err := p.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO pairing_codes(code_hash, user_id, device_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			pairingCodeHash(code), pr.UserID, pr.DeviceID, store.FormatTime(now), store.FormatTime(exp))
		return err
	})
	if err != nil {
		return internal(err)
	}
	base := p.baseURL(r)
	qr := version.AppScheme + "://pair?hub=" + url.QueryEscape(base) + "&code=" + code
	// The QR code is shown only to a signed-in user; the app needs the
	// gateway token to reach the Hub at all (internal/edge).
	if e := edge.Encode(p.cfg.EdgeHeaders); e != "" {
		qr += "&" + edge.Param + "=" + e
	}
	return httpx.OK(w, PairingCode{
		Code:      code,
		ExpiresAt: store.FormatTime(exp),
		URL:       base + "/pair#" + code,
		QR:        qr,
	})
}

var errBadPairingCode = httpx.E(http.StatusNotFound, httpx.CodeNotFound, "This pairing code is invalid or has expired")

func (p *Platform) handlePairingClaim(w http.ResponseWriter, r *http.Request) error {
	if err := p.limitIP(w, r, p.limits.pairingIP, "pairing"); err != nil {
		return err
	}
	var req struct {
		Code       string `json:"code"`
		Client     string `json:"client"`
		DeviceName string `json:"deviceName"`
		// PublicKey: this device's P-256 key (base64), so the approving device can
		// pass it the account key and its pushes can be sealed.
		PublicKey string `json:"publicKey"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	var publicKey []byte
	if req.PublicKey != "" {
		raw, err := base64.StdEncoding.DecodeString(req.PublicKey)
		if err == nil {
			_, err = zakeys.ParsePublicKey(raw)
		}
		if err != nil {
			return httpx.BadRequest("publicKey must be an uncompressed P-256 public key (base64)")
		}
		publicKey = raw
	}
	code := normalizePairingCode(req.Code)
	if code == "" {
		return errBadPairingCode
	}
	ctx := r.Context()
	now := time.Now()
	claim := PairingClaim{ClaimID: ids.New(idPairingClaim), PollToken: ids.Token(32), ExpiresAt: store.FormatTime(now.Add(pairingClaimTTL))}
	devName := cleanDeviceName(req.DeviceName, req.Client, r.UserAgent())
	var userID string
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var expires string
		err := tx.QueryRowContext(ctx, `SELECT user_id, expires_at FROM pairing_codes WHERE code_hash = ? AND used_at IS NULL`,
			pairingCodeHash(code)).Scan(&userID, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return errBadPairingCode
		}
		if err != nil {
			return err
		}
		if exp, _ := store.ParseTime(expires); now.After(exp) {
			return errBadPairingCode
		}
		// Single use: a code can be claimed once.
		if _, err := tx.Exec(`UPDATE pairing_codes SET used_at = ? WHERE code_hash = ?`, store.FormatTime(now), pairingCodeHash(code)); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO pairing_claims(id, user_id, poll_token_hash, client, device_name, user_agent, ip, status, created_at, expires_at, public_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)`, claim.ClaimID, userID, ids.Hash(claim.PollToken), req.Client, devName,
			truncate(r.UserAgent(), 400), p.clientIP(r), store.FormatTime(now), claim.ExpiresAt, publicKey)
		return err
	})
	if err != nil {
		return err
	}
	req2 := wsPairingRequest{Type: "pairing.request", ClaimID: claim.ClaimID, DeviceName: devName,
		Client: req.Client, ExpiresAt: claim.ExpiresAt, Code: code}
	if publicKey != nil {
		req2.PublicKey = base64.StdEncoding.EncodeToString(publicKey)
	}
	p.pairingMu.Lock() // after any list read before this request existed
	p.ws.sendUser(userID, req2, nil)
	p.pairingMu.Unlock()
	return httpx.OK(w, claim)
}

type claimRow struct {
	UserID, PollHash, Client, DeviceName, UserAgent, IP, Status, Expires string
	ApproverTrusted                                                      bool
	PublicKey, SealedAccountKey                                          []byte
}

func getClaim(ctx context.Context, q queryer, id string) (*claimRow, error) {
	var c claimRow
	err := q.QueryRowContext(ctx, `SELECT user_id, poll_token_hash, client, device_name, user_agent, ip, status, expires_at, approver_trusted, public_key, sealed_account_key
		FROM pairing_claims WHERE id = ?`, id).Scan(&c.UserID, &c.PollHash, &c.Client, &c.DeviceName, &c.UserAgent, &c.IP, &c.Status, &c.Expires, &c.ApproverTrusted,
		&c.PublicKey, &c.SealedAccountKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return &c, err
}

func (c *claimRow) expired() bool {
	exp, _ := store.ParseTime(c.Expires)
	return time.Now().After(exp)
}

// handlePairingPoll is not rate limited: clients poll every 2 s and the
// 256-bit poll token cannot be guessed.
func (p *Platform) handlePairingPoll(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("claimId")
	token := r.URL.Query().Get("pollToken")
	c, err := getClaim(ctx, p.d.Store.R, id)
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(ids.Hash(token)), []byte(c.PollHash)) != 1 {
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return internal(err)
		}
		return httpx.NotFound("Pairing request")
	}
	switch {
	case c.Status == "completed":
		return httpx.OK(w, PairingClaimStatus{Status: "expired"})
	case c.Status == "denied":
		return httpx.OK(w, PairingClaimStatus{Status: "denied"})
	case c.expired():
		return httpx.OK(w, PairingClaimStatus{Status: "expired"})
	case c.Status == "pending":
		return httpx.OK(w, PairingClaimStatus{Status: "pending"})
	}
	// Approved: create the device + session exactly once.
	// No credential was shown on the new device: it gets no recent sign-in,
	// and may read the credentials vault only when a trusted app (not a
	// browser session, HS-01) approved it.
	si := signInReq{Client: c.Client, DeviceName: c.DeviceName, Method: "pairing", Event: "device_paired", UserAgent: c.UserAgent, IP: p.clientIP(r),
		Trusted: c.ApproverTrusted}
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		res, err := tx.Exec(`UPDATE pairing_claims SET status = 'completed' WHERE id = ? AND status = 'approved'`, id)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", httpx.NotFound("Pairing request")
		}
		return c.UserID, nil
	})
	if err != nil {
		return err
	}
	res := is.Result
	status := PairingClaimStatus{Status: "approved", Auth: &res}
	if c.PublicKey != nil {
		// The new device's key: its pushes are sealed from now on.
		err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE devices SET public_key = ? WHERE id = ?`, c.PublicKey, res.Device.ID)
			return err
		})
		if err != nil {
			p.log.Warn("pairing: store device key", "err", err)
		}
		if c.SealedAccountKey != nil {
			status.SealedAccountKey = base64.StdEncoding.EncodeToString(c.SealedAccountKey)
		}
	}
	if usesCookie(c.Client) {
		p.setSessionCookie(w, r, is.Token)
	} else {
		res.Token, res.EdgeHeaders = is.Token, p.cfg.EdgeHeaders
	}
	return httpx.OK(w, status)
}

func (p *Platform) decideClaim(w http.ResponseWriter, r *http.Request, status string) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	id := r.PathValue("claimId")
	// A browser approving a native app (which reads the credentials vault to
	// fetch mail itself) must prove it is the owner: the password, a TOTP
	// code, or a sign-in on this session within reauthWindow. The app is then
	// trusted like one signed in through the browser. Without this a stolen
	// web session could pair its own "phone" and read the vault.
	browserConfirmed := false
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
		// SealedAccountKey: the account key sealed to the new device's public key
		// (base64, ZERO-ACCESS.md). The Hub only passes it on.
		SealedAccountKey string `json:"sealedAccountKey"`
	}
	if status == "approved" && r.ContentLength != 0 {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in)
	}
	var sealedKey []byte
	if in.SealedAccountKey != "" {
		if !validSealedAccountKey(in.SealedAccountKey) {
			return httpx.BadRequest("sealedAccountKey is not a sealed account key")
		}
		sealedKey, _ = base64.StdEncoding.DecodeString(in.SealedAccountKey)
	}
	if status == "approved" && pr.ViaCookie {
		c, err := getClaim(ctx, p.d.Store.R, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && c.UserID != pr.UserID) {
			return httpx.NotFound("Pairing request")
		}
		if err != nil {
			return err
		}
		if !usesCookie(c.Client) {
			u, err := getUser(ctx, p.d.Store.R, pr.UserID)
			if err != nil {
				return err
			}
			if err := p.confirmIdentity(ctx, w, pr, u, in.Password, in.Code); err != nil {
				return err
			}
			browserConfirmed = pr.Trusted
		}
	}
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		c, err := getClaim(ctx, tx, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && c.UserID != pr.UserID) {
			return httpx.NotFound("Pairing request")
		}
		if err != nil {
			return err
		}
		if c.Status != "pending" {
			return httpx.Conflict("This pairing request was already answered", nil)
		}
		if c.expired() {
			return httpx.E(http.StatusGone, httpx.CodeGone, "This pairing request has expired")
		}
		if sealedKey != nil && c.PublicKey == nil {
			return httpx.BadRequest("This device didn't send a key to seal the account key to")
		}
		_, err = tx.Exec(`UPDATE pairing_claims SET status = ?, approver_trusted = ?, sealed_account_key = ? WHERE id = ?`, status,
			boolInt(status == "approved" && pr.Trusted && (!pr.ViaCookie || browserConfirmed)), sealedKey, id)
		return err
	})
	if err != nil {
		return err
	}
	p.sendOpenPairings(ctx, pr.UserID, func(m wsPairingOpen) { p.ws.sendUser(pr.UserID, m, nil) })
	return httpx.NoContent(w)
}

// sendOpenPairings reads the open requests and sends them as one step. Otherwise a
// list read just before a request was made or answered could go out after the
// news of it: a device would drop the new request, or keep asking about an
// answered one.
func (p *Platform) sendOpenPairings(ctx context.Context, userID string, send func(wsPairingOpen)) {
	p.pairingMu.Lock()
	defer p.pairingMu.Unlock()
	if ids, err := p.openPairings(ctx, userID); err == nil {
		send(wsPairingOpen{Type: "pairing.open", ClaimIDs: ids})
	}
}

// openPairings returns the user's pairing requests that wait for an answer.
func (p *Platform) openPairings(ctx context.Context, userID string) ([]string, error) {
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT id FROM pairing_claims WHERE user_id = ? AND status = 'pending' AND expires_at > ?`, userID, store.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (p *Platform) handlePairingApprove(w http.ResponseWriter, r *http.Request) error {
	return p.decideClaim(w, r, "approved")
}

func (p *Platform) handlePairingDeny(w http.ResponseWriter, r *http.Request) error {
	return p.decideClaim(w, r, "denied")
}
