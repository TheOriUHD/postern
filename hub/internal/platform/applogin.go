package platform

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/edge"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
	"postern/hub/internal/zakeys"
)

const (
	appCodeTTL     = 2 * time.Minute
	appApprovalTTL = 2 * time.Minute

	// AppCodeRedirectPath is the form-POST target that answers with the
	// redirect carrying the one-time code (registered as a form post with
	// the API server's CSRF check).
	AppCodeRedirectPath = "/api/v1/auth/app-code/redirect"
)

type appCodeFlow struct {
	RedirectURI   string `json:"redirectUri"`
	CodeChallenge string `json:"codeChallenge"`
	Client        string `json:"client"`
	DeviceName    string `json:"deviceName"`
	// AuthAt: the approving session's last credential proof, inherited by
	// the app's session.
	AuthAt string `json:"authAt,omitempty"`
	// PublicKey: the app's P-256 device key (base64); SealedAccountKey: the
	// account key the page sealed to it (zero-access, ZERO-ACCESS.md).
	PublicKey        string `json:"publicKey,omitempty"`
	SealedAccountKey string `json:"sealedAccountKey,omitempty"`
}

// appApproval is a confirmed "Allow and open the app": redeemed once by the
// form post to AppCodeRedirectPath from the same browser session.
type appApproval struct {
	Flow      appCodeFlow `json:"flow"`
	State     string      `json:"state"`
	SessionID string      `json:"sessionId"`
}

// allowedAppRedirect accepts postern://… and the legacy mailclient://… (and
// exp://… in dev mode).
func (p *Platform) allowedAppRedirect(raw string) bool {
	if len(raw) > 512 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case version.AppScheme, version.LegacyAppScheme:
		return true
	case "exp":
		return p.cfg.Dev
	}
	return false
}

func validPKCEValue(s string) bool {
	if len(s) < 43 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~') {
			return false
		}
	}
	return true
}

// handleAppCode (authed, browser session): the signed-in web app confirms
// that the native app which opened it in the system browser may sign in.
//
// The one-time code is never returned to the page (HS-01): a script in the
// page could otherwise redeem it with its own PKCE verifier and read the
// credentials vault. This call only checks the request and the user's
// identity (a sign-in within reauthWindow, or the password / TOTP code in the
// body) and returns a single-use approval ticket. The page then submits the
// ticket in a top-level form post to AppCodeRedirectPath, which answers with
// a redirect to the app's postern:// URI carrying the code; a script can't
// read that redirect.
func (p *Platform) handleAppCode(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	if !pr.ViaCookie {
		return httpx.Forbidden("App sign-in is confirmed in the browser.")
	}
	var req struct {
		RedirectURI         string `json:"redirectUri"`
		State               string `json:"state"`
		CodeChallenge       string `json:"codeChallenge"`
		CodeChallengeMethod string `json:"codeChallengeMethod"`
		Client              string `json:"client"`
		DeviceName          string `json:"deviceName"`
		Password            string `json:"password"`
		Code                string `json:"code"`
		PublicKey           string `json:"publicKey"`
		SealedAccountKey    string `json:"sealedAccountKey"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkDeviceKeys(req.PublicKey, req.SealedAccountKey); err != nil {
		return err
	}
	if !p.allowedAppRedirect(req.RedirectURI) {
		return httpx.BadRequest("redirectUri must use the %s:// scheme", version.AppScheme)
	}
	if req.CodeChallengeMethod != "S256" {
		return httpx.BadRequest("codeChallengeMethod must be S256")
	}
	if !validPKCEValue(req.CodeChallenge) {
		return httpx.BadRequest("codeChallenge must be base64url(SHA-256(verifier))")
	}
	if len(req.State) > 512 {
		return httpx.BadRequest("state is too long")
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	if req.Client == core.ClientWeb {
		return httpx.BadRequest("client must be a native app (ios, android or desktop)")
	}
	ctx := r.Context()
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	// The app gets a session that may read the credentials vault: a stolen
	// or long-lived browser session alone must not be enough. One exception:
	// this browser was signed in moments ago with a code that a trusted app
	// approved (pairing). That approval is the proof; the same app could have
	// paired the native app directly, so asking for the password again here
	// would only be a second, pointless step.
	if !justPairedByTrustedApp(pr) {
		if err := p.confirmIdentity(ctx, w, pr, u, req.Password, req.Code); err != nil {
			return err
		}
	}
	ticket := ids.Token(32)
	ap := appApproval{
		Flow: appCodeFlow{RedirectURI: req.RedirectURI, CodeChallenge: req.CodeChallenge, Client: req.Client,
			DeviceName: req.DeviceName, AuthAt: store.FormatTime(pr.AuthAt), PublicKey: req.PublicKey, SealedAccountKey: req.SealedAccountKey},
		State:     req.State,
		SessionID: pr.SessionID,
	}
	if err := p.saveFlow(ctx, ids.Hash(ticket), flowAppApproval, pr.UserID, ap, appApprovalTTL); err != nil {
		return internal(err)
	}
	return httpx.OK(w, map[string]string{"ticket": ticket, "action": AppCodeRedirectPath})
}

// handleAppCodeRedirect (authed, form post from the app-login page): redeems
// the approval ticket and redirects the browser to the app with the code.
func (p *Platform) handleAppCodeRedirect(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	if !pr.ViaCookie {
		return httpx.Forbidden("App sign-in is confirmed in the browser.")
	}
	// Only a top-level navigation may receive the code (never fetch/XHR or a frame).
	if m := r.Header.Get("Sec-Fetch-Mode"); m != "" && m != "navigate" {
		return httpx.Forbidden("Open this page in the browser.")
	}
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "document" {
		return httpx.Forbidden("Open this page in the browser.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		return httpx.BadRequest("invalid form")
	}
	ticket := r.PostForm.Get("ticket")
	ctx := r.Context()
	var ap appApproval
	userID, err := p.takeFlow(ctx, ids.Hash(ticket), flowAppApproval, &ap)
	if err != nil || userID != pr.UserID || ap.SessionID != pr.SessionID || !p.allowedAppRedirect(ap.Flow.RedirectURI) {
		return httpx.E(http.StatusBadRequest, httpx.CodeInvalidRequest, "This sign-in request has expired. Start signing in again from the app.")
	}
	code := ids.Token(32)
	if err := p.saveFlow(ctx, ids.Hash(code), flowAppCode, pr.UserID, ap.Flow, appCodeTTL); err != nil {
		return internal(err)
	}
	u, _ := url.Parse(ap.Flow.RedirectURI)
	qv := u.Query()
	qv.Set("code", code)
	qv.Set("state", ap.State)
	// The app needs the gateway token to exchange the code (it has no
	// browser cookie for the gateway). Only an app that the signed-in user
	// just allowed receives this redirect.
	if e := edge.Encode(p.cfg.EdgeHeaders); e != "" {
		qv.Set(edge.Param, e)
	}
	// Postern+: the app started in the portal and doesn't know its Hub yet.
	if p.hostedOn() {
		qv.Set("hub", p.cfg.PublicURL)
	}
	u.RawQuery = qv.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
	return nil
}

// handleAppToken (public): the native app exchanges code + PKCE verifier for
// a bearer session.
func (p *Platform) handleAppToken(w http.ResponseWriter, r *http.Request) error {
	if err := p.limitIP(w, r, p.limits.publicIP, "app-token"); err != nil {
		return err
	}
	var req struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"codeVerifier"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Code == "" || !validPKCEValue(req.CodeVerifier) {
		return httpx.BadRequest("code and codeVerifier are required")
	}
	ctx := r.Context()
	invalid := httpx.E(http.StatusBadRequest, httpx.CodeInvalidRequest, "This sign-in code is invalid or has expired. Please sign in again.")
	var flow appCodeFlow
	userID, err := p.takeFlow(ctx, ids.Hash(req.Code), flowAppCode, &flow)
	if err != nil {
		return invalid
	}
	sum := sha256.Sum256([]byte(req.CodeVerifier))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(flow.CodeChallenge)) != 1 {
		return invalid
	}
	// The user confirmed in the browser with a recent credential (see
	// handleAppCode): the app may read the vault, and inherits that proof's
	// time (not a new one).
	si := p.signInFrom(r, flow.Client, flow.DeviceName, "app sign-in")
	si.AuthAt, _ = store.ParseTime(flow.AuthAt)
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) { return userID, nil })
	if err != nil {
		return err
	}
	// The native app has no cookie jar shared with the browser: always return the token.
	res := is.Result
	res.Token, res.EdgeHeaders = is.Token, p.cfg.EdgeHeaders
	if raw, err := base64.StdEncoding.DecodeString(flow.PublicKey); err == nil && len(raw) > 0 {
		// The app's device key: its pushes are sealed from now on.
		err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE devices SET public_key = ? WHERE id = ?`, raw, res.Device.ID)
			return err
		})
		if err != nil {
			p.log.Warn("app sign-in: store device key", "err", err)
		}
		res.SealedAccountKey = flow.SealedAccountKey
	}
	return httpx.OK(w, res)
}

// checkDeviceKeys validates an optional device public key and an optional
// account key sealed to it (both base64).
func checkDeviceKeys(publicKey, sealedAccountKey string) error {
	if publicKey == "" {
		if sealedAccountKey != "" {
			return httpx.BadRequest("sealedAccountKey needs publicKey")
		}
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(publicKey)
	if err == nil {
		_, err = zakeys.ParsePublicKey(raw)
	}
	if err != nil {
		return httpx.BadRequest("publicKey must be an uncompressed P-256 public key (base64)")
	}
	if sealedAccountKey != "" && !validSealedAccountKey(sealedAccountKey) {
		return httpx.BadRequest("sealedAccountKey is not a sealed account key")
	}
	return nil
}

// validSealedAccountKey: base64 of a sealed box holding a 32-byte key.
func validSealedAccountKey(s string) bool {
	raw, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(raw) == 1+65+12+32+16 && raw[0] == 1
}

// justPairedByTrustedApp: a session created within reauthWindow by a pairing a
// trusted app approved. Such sessions are trusted but carry no credential proof
// (AuthAt is zero), which every other trusted session has.
func justPairedByTrustedApp(pr *core.Principal) bool {
	return pr != nil && pr.Trusted && pr.AuthAt.IsZero() && !pr.CreatedAt.IsZero() && time.Since(pr.CreatedAt) < reauthWindow
}
