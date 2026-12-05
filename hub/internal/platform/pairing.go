package platform

import (
	"context"
	"crypto/subtle"
	"database/sql"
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
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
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
		_, err = tx.Exec(`INSERT INTO pairing_claims(id, user_id, poll_token_hash, client, device_name, user_agent, ip, status, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`, claim.ClaimID, userID, ids.Hash(claim.PollToken), req.Client, devName,
			truncate(r.UserAgent(), 400), p.clientIP(r), store.FormatTime(now), claim.ExpiresAt)
		return err
	})
	if err != nil {
		return err
	}
	p.ws.sendUser(userID, wsPairingRequest{Type: "pairing.request", ClaimID: claim.ClaimID, DeviceName: devName,
		Client: req.Client, ExpiresAt: claim.ExpiresAt, Code: code}, nil)
	return httpx.OK(w, claim)
}

type claimRow struct {
	UserID, PollHash, Client, DeviceName, UserAgent, IP, Status, Expires string
	ApproverTrusted                                                      bool
}

func getClaim(ctx context.Context, q queryer, id string) (*claimRow, error) {
	var c claimRow
	err := q.QueryRowContext(ctx, `SELECT user_id, poll_token_hash, client, device_name, user_agent, ip, status, expires_at, approver_trusted
		FROM pairing_claims WHERE id = ?`, id).Scan(&c.UserID, &c.PollHash, &c.Client, &c.DeviceName, &c.UserAgent, &c.IP, &c.Status, &c.Expires, &c.ApproverTrusted)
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
	if usesCookie(c.Client) {
		p.setSessionCookie(w, r, is.Token)
	} else {
		res.Token, res.EdgeHeaders = is.Token, p.cfg.EdgeHeaders
	}
	return httpx.OK(w, PairingClaimStatus{Status: "approved", Auth: &res})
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
	if status == "approved" && pr.ViaCookie {
		var in struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if r.ContentLength != 0 {
			_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		}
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
		_, err = tx.Exec(`UPDATE pairing_claims SET status = ?, approver_trusted = ? WHERE id = ?`, status,
			boolInt(status == "approved" && pr.Trusted && (!pr.ViaCookie || browserConfirmed)), id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

func (p *Platform) handlePairingApprove(w http.ResponseWriter, r *http.Request) error {
	return p.decideClaim(w, r, "approved")
}

func (p *Platform) handlePairingDeny(w http.ResponseWriter, r *http.Request) error {
	return p.decideClaim(w, r, "denied")
}
