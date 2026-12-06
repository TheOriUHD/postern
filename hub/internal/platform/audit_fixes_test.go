package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/store"
)

// Tests for the fixes from the launch security audit.

func appCodeBody(t *testing.T, verifier string) map[string]any {
	t.Helper()
	sum := sha256.Sum256([]byte(verifier))
	return map[string]any{"redirectUri": "postern://auth", "state": "st", "codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]),
		"codeChallengeMethod": "S256", "client": "desktop", "deviceName": "Mac"}
}

func reauthDetails(t *testing.T, r resp) (code string, password bool) {
	t.Helper()
	var e struct {
		Error struct {
			Code    string          `json:"code"`
			Details map[string]bool `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.body, &e)
	return e.Error.Code, e.Error.Details["password"]
}

// HS-01: the app sign-in code reaches the app only through a browser
// navigation, never a response a page script can read.
func TestHS01AppCodeOnlyByNavigation(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	verifier := strings.Repeat("v3rifier-", 6)
	body := appCodeBody(t, verifier)

	var ap struct{ Ticket, Action, RedirectTo string }
	r := admin.call(200, "POST", "/api/v1/auth/app-code", body, &ap)
	if ap.RedirectTo != "" || strings.Contains(string(r.body), "postern://") {
		t.Fatalf("app-code must not return the redirect: %s", r.body)
	}
	// Not from fetch/XHR or frames, not cross-origin, not without Origin.
	for name, hdr := range map[string]map[string]string{
		"fetch":       {"Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
		"iframe":      {"Sec-Fetch-Dest": "iframe"},
		"cross-site":  {"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"},
		"no origin":   {"Origin": ""},
		"same-site":   {"Sec-Fetch-Site": "same-site"},
		"null origin": {"Origin": "null"},
	} {
		if fr := admin.form(ap.Action, url.Values{"ticket": {ap.Ticket}}, hdr); fr.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: %d %s", name, fr.StatusCode, fr.body)
		}
	}
	// Another browser session of the same user can't redeem the ticket.
	other, _ := h.login("ada@example.com", "web")
	if fr := other.form(ap.Action, url.Values{"ticket": {ap.Ticket}}, nil); fr.StatusCode != http.StatusBadRequest {
		t.Fatalf("other session: %d %s", fr.StatusCode, fr.body)
	}
	// The ticket is single use (the attempt above consumed it).
	if fr := admin.form(ap.Action, url.Values{"ticket": {ap.Ticket}}, nil); fr.StatusCode != http.StatusBadRequest {
		t.Fatalf("reused ticket: %d", fr.StatusCode)
	}

	// The real flow: redirect, exchange, trusted app session.
	u, _ := url.Parse(admin.appLoginRedirect(body))
	var res AuthResult
	h.client("desktop").call(200, "POST", "/api/v1/auth/app-token", map[string]any{"code": u.Query().Get("code"), "codeVerifier": verifier}, &res)
	if !h.sessionTrusted(res.Token) {
		t.Fatal("app session confirmed in the browser must be trusted")
	}

	// Bearer (app) sessions can't mint codes for other apps.
	app := h.client("desktop")
	app.token = res.Token
	if r := app.raw("POST", "/api/v1/auth/app-code", body, nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("bearer app-code: %d", r.StatusCode)
	}
}

// HS-01: a stale browser session must confirm with the password first.
func TestHS01AppCodeNeedsRecentSignIn(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	h.ageSessions()
	body := appCodeBody(t, strings.Repeat("v3rifier-", 6))
	r := admin.raw("POST", "/api/v1/auth/app-code", body, nil)
	if code, pw := reauthDetails(t, r); r.StatusCode != http.StatusForbidden || code != "reauth_required" || !pw {
		t.Fatalf("stale session: %d %s", r.StatusCode, r.body)
	}
	body["password"] = "wrong password!"
	if r := admin.raw("POST", "/api/v1/auth/app-code", body, nil); r.StatusCode != http.StatusForbidden || r.errCode(t) != "reauth_required" {
		t.Fatalf("wrong password: %d %s", r.StatusCode, r.body)
	}
	body["password"] = testPassword
	admin.appLoginRedirect(body)
	// The confirmation counts for the session for a while.
	delete(body, "password")
	admin.appLoginRedirect(body)
}

// HS-01: a browser may approve a native app only after proving it is the
// owner (recent sign-in or the password); such an app, and one approved by a
// trusted app, may read the vault.
func TestHS01PairingTrust(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	pair := func(approver *client, kind string) string {
		t.Helper()
		var pc PairingCode
		approver.call(200, "POST", "/api/v1/pairing", nil, &pc)
		dev := h.client(kind)
		var claim PairingClaim
		dev.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": kind, "deviceName": kind}, &claim)
		approver.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
		var st PairingClaimStatus
		dev.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &st)
		return st.Auth.Token
	}
	// Just signed in: the browser's approval is enough and the app is trusted.
	if fresh := pair(admin, "ios"); !h.sessionTrusted(fresh) {
		t.Fatal("device approved by a just-signed-in browser should be trusted")
	}
	// A stale browser session (a stolen cookie) can't approve an app without the password.
	h.ageSessions()
	{
		var pc PairingCode
		admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
		dev := h.client("ios")
		var claim PairingClaim
		dev.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "ios", "deviceName": "ios"}, &claim)
		path := "/api/v1/pairing/claims/" + claim.ClaimID + "/approve"
		if r := admin.raw("POST", path, nil, nil); r.StatusCode != http.StatusForbidden || r.errCode(t) != "reauth_required" {
			t.Fatalf("stale approval: %d %s", r.StatusCode, r.body)
		}
		if r := admin.raw("POST", path, map[string]any{"password": "wrong password!"}, nil); r.StatusCode != http.StatusForbidden {
			t.Fatalf("wrong password: %d %s", r.StatusCode, r.body)
		}
		admin.call(204, "POST", path, map[string]any{"password": testPassword}, nil)
		var st PairingClaimStatus
		dev.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &st)
		if !h.sessionTrusted(st.Auth.Token) {
			t.Fatal("device approved with the password should be trusted")
		}
	}
	phone, res := h.login("ada@example.com", "ios")
	if !h.sessionTrusted(res.Token) {
		t.Fatal("password sign-in must be trusted")
	}
	if fromPhone := pair(phone, "android"); !h.sessionTrusted(fromPhone) {
		t.Fatal("device approved by a trusted app should be trusted")
	}
}

// HS-02: changing the sign-in email needs the password or a recent sign-in.
func TestHS02EmailChangeNeedsReauth(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	// Just signed in: allowed.
	admin.call(200, "PATCH", "/api/v1/account", map[string]any{"email": "ada2@example.com"}, nil)
	h.ageSessions()
	r := admin.raw("PATCH", "/api/v1/account", map[string]any{"email": "ada3@example.com"}, nil)
	if code, pw := reauthDetails(t, r); r.StatusCode != http.StatusForbidden || code != "reauth_required" || !pw {
		t.Fatalf("stale session: %d %s", r.StatusCode, r.body)
	}
	if r := admin.raw("PATCH", "/api/v1/account", map[string]any{"email": "ada3@example.com", "currentPassword": "nope nope nope"}, nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong password: %d", r.StatusCode)
	}
	// Changing only the name needs nothing.
	admin.call(200, "PATCH", "/api/v1/account", map[string]any{"name": "Ada L.", "email": "ada2@example.com"}, nil)
	var u User
	admin.call(200, "PATCH", "/api/v1/account", map[string]any{"email": "ada3@example.com", "currentPassword": testPassword}, &u)
	if u.Email != "ada3@example.com" {
		t.Fatalf("email: %+v", u)
	}
	var n int
	_ = h.st.R.QueryRow(`SELECT COUNT(*) FROM security_events WHERE kind = 'email_changed'`).Scan(&n)
	if n != 2 {
		t.Fatalf("email_changed events: %d", n)
	}
}

// HS-02: setting a first password on an account without one needs a recent
// sign-in (or TOTP code): it signs out every other device.
func TestHS02FirstPasswordNeedsRecentSignIn(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	if err := h.st.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE users SET password_hash = NULL`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.ageSessions()
	r := admin.raw("POST", "/api/v1/account/password", map[string]any{"newPassword": "a brand new password"}, nil)
	if code, pw := reauthDetails(t, r); r.StatusCode != http.StatusForbidden || code != "reauth_required" || pw {
		t.Fatalf("stale session: %d %s", r.StatusCode, r.body)
	}
	if err := h.st.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET auth_at = ?`, store.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	admin.call(204, "POST", "/api/v1/account/password", map[string]any{"newPassword": "a brand new password"}, nil)
}

// HS-05: setup from anywhere but this machine needs the one-time code.
func TestHS05SetupCode(t *testing.T) {
	h := newTestHub(t, nil)
	code := readSetupCode(h.cfg)
	if len(normalizeSetupCode(code)) != 12 {
		t.Fatalf("setup code %q", code)
	}
	viaProxy := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	c := h.client("web")
	var info HubInfo
	r := c.raw("GET", "/api/v1/info", nil, viaProxy)
	r.decode(t, &info)
	if !info.SetupRequired || !info.SetupCodeRequired {
		t.Fatalf("info via proxy: %+v", info)
	}
	var local HubInfo
	c.call(200, "GET", "/api/v1/info", nil, &local)
	if local.SetupCodeRequired {
		t.Fatal("no code needed from this machine")
	}
	body := map[string]any{"name": "Mallory", "email": "m@example.com", "password": testPassword, "client": "web"}
	if r := c.raw("POST", "/api/v1/setup", body, viaProxy); r.StatusCode != http.StatusForbidden {
		t.Fatalf("setup without code: %d %s", r.StatusCode, r.body)
	}
	body["setupCode"] = "AAAA-BBBB-CCCC"
	if r := c.raw("POST", "/api/v1/setup", body, viaProxy); r.StatusCode != http.StatusForbidden {
		t.Fatalf("setup with wrong code: %d %s", r.StatusCode, r.body)
	}
	body["setupCode"] = strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if r := c.raw("POST", "/api/v1/setup", body, viaProxy); r.StatusCode != 200 {
		t.Fatalf("setup with code: %d %s", r.StatusCode, r.body)
	}
	if readSetupCode(h.cfg) != "" {
		t.Fatal("setup code must be deleted after setup")
	}
	out := mustCLI(t, h.cfg, "setup-code")
	if !strings.Contains(out, "already set up") {
		t.Fatalf("setup-code after setup: %q", out)
	}
}

func TestHS05SetupCodeCLIAndLocalCheck(t *testing.T) {
	cfg := testConfig(t.TempDir())
	out := strings.TrimSpace(mustCLI(t, cfg, "setup-code"))
	if out == "" || out != readSetupCode(cfg) {
		t.Fatalf("setup-code: %q", out)
	}
	if again := strings.TrimSpace(mustCLI(t, cfg, "setup-code")); again != out {
		t.Fatalf("setup-code is stable until used: %q vs %q", again, out)
	}
	p := &Platform{cfg: cfg}
	req := httptest.NewRequest("POST", "/api/v1/setup", nil)
	req.RemoteAddr = "192.0.2.7:5555"
	if p.setupFromThisMachine(req) {
		t.Fatal("remote peer")
	}
	req.RemoteAddr = "[::1]:5555"
	if !p.setupFromThisMachine(req) {
		t.Fatal("loopback peer")
	}
	req.Header.Set("CF-Connecting-IP", "198.51.100.1")
	if p.setupFromThisMachine(req) {
		t.Fatal("loopback proxy with forwarding headers")
	}
}

// A browser signed in with a code that a trusted app approved (the app's sign-in
// window: "Sign in with a code from another device") may confirm the app's sign-in
// right away, without the password: the approving app is the proof. A browser
// that an untrusted approval signed in, or one paired a while ago, still needs it.
func TestAppCodeAfterPairingByTrustedApp(t *testing.T) {
	h := newTestHub(t, nil)
	h.setupAdmin()
	pairBrowser := func(approver *client) *client {
		t.Helper()
		var pc PairingCode
		approver.call(200, "POST", "/api/v1/pairing", nil, &pc)
		browser := h.client("web")
		var claim PairingClaim
		browser.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "web", "deviceName": "Sign-in window"}, &claim)
		approver.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
		var st PairingClaimStatus
		browser.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &st)
		if st.Status != "approved" {
			t.Fatalf("pairing: %+v", st)
		}
		return browser
	}
	phone, _ := h.login("ada@example.com", "ios")
	h.ageSessions() // the phone signed in long ago; its approval still counts
	browser := pairBrowser(phone)
	browser.appLoginRedirect(appCodeBody(t, strings.Repeat("v3rifier-", 6)))

	// Paired a while ago: the password again.
	later := pairBrowser(phone)
	if err := h.st.Tx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET created_at = ?`, store.FormatTime(time.Now().Add(-2*reauthWindow)))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := later.raw("POST", "/api/v1/auth/app-code", appCodeBody(t, strings.Repeat("v3rifier-", 6)), nil); r.StatusCode != http.StatusForbidden || r.errCode(t) != "reauth_required" {
		t.Fatalf("old pairing: %d %s", r.StatusCode, r.body)
	}
}
