package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pquerna/otp/totp"

	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/store"
)

func TestInfoAndSetup(t *testing.T) {
	h := newTestHub(t, nil)
	anon := h.client("web")

	var info HubInfo
	anon.call(200, "GET", "/api/v1/info", nil, &info)
	if !info.SetupRequired || info.Name != "Postern" || info.APIVersion != 1 {
		t.Fatalf("unexpected info before setup: %+v", info)
	}
	if !info.Auth.Passkeys || info.Auth.Registration != "invite" || info.Auth.OIDC != nil {
		t.Fatalf("auth info: %+v", info.Auth)
	}
	if info.WebPushPublicKey == nil || *info.WebPushPublicKey == "" {
		t.Fatal("expected a VAPID public key")
	}
	if !contains(info.Capabilities, "passkeys") || !contains(info.Capabilities, "webPush") || contains(info.Capabilities, "relayPush") {
		t.Fatalf("capabilities: %v", info.Capabilities)
	}

	if !contains(info.Capabilities, "sendWithDraft") {
		t.Fatalf("sendWithDraft missing: %v", info.Capabilities)
	}
	if info.MaxUploadBytes <= 0 {
		t.Fatalf("maxUploadBytes: %d", info.MaxUploadBytes)
	}

	// Login before setup tells the client to run setup.
	r := anon.raw("POST", "/api/v1/auth/login", map[string]any{"email": "a@b.c", "password": testPassword, "client": "web"}, nil)
	if r.StatusCode != 403 || r.errCode(t) != "setup_required" {
		t.Fatalf("login before setup: %d %s", r.StatusCode, r.body)
	}
	// Password too short.
	r = anon.raw("POST", "/api/v1/setup", map[string]any{"name": "A", "email": "a@example.com", "password": "short", "client": "web"}, nil)
	if r.StatusCode != 400 {
		t.Fatalf("short password: %d", r.StatusCode)
	}

	admin, res := h.setupAdmin()
	if res.User.Email != "ada@example.com" || res.User.Role != "admin" || res.Token != "" {
		t.Fatalf("setup result: %+v", res)
	}
	if !res.Device.Current || res.Device.Name != "Firefox on Linux" || res.Device.Platform != "Linux" || res.Device.Client != "web" {
		t.Fatalf("device: %+v", res.Device)
	}
	// Cookie attributes.
	var found bool
	for _, sc := range admin.raw("GET", "/api/v1/auth/session", nil, nil).Header.Values("Set-Cookie") {
		if strings.HasPrefix(sc, "mc_session=") {
			found = true
			if !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Lax") || !strings.Contains(sc, "Path=/") || strings.Contains(sc, "Secure") {
				t.Fatalf("cookie attributes: %s", sc)
			}
		}
	}
	if !found {
		t.Fatal("session endpoint should refresh the cookie")
	}

	// Setup is single-use.
	r = anon.raw("POST", "/api/v1/setup", map[string]any{"name": "B", "email": "b@example.com", "password": testPassword, "client": "web"}, nil)
	if r.StatusCode != 409 {
		t.Fatalf("second setup: %d", r.StatusCode)
	}
	anon.call(200, "GET", "/api/v1/info", nil, &info)
	if info.SetupRequired || info.Name != "Test Hub" {
		t.Fatalf("info after setup: %+v", info)
	}
	// The vault key was created with the user.
	var n int
	if err := h.st.R.QueryRow(`SELECT COUNT(*) FROM user_keys WHERE user_id = ?`, res.User.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("user key: %d %v", n, err)
	}
}

func TestLoginSessionsAndCSRF(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	// Cookie session.
	var si SessionInfo
	admin.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if si.User.ID != setup.User.ID || !si.Device.Current {
		t.Fatalf("session: %+v", si)
	}

	// CSRF: non-GET without X-MC-Client is rejected.
	r := admin.raw("POST", "/api/v1/auth/logout", nil, map[string]string{"X-MC-Client": ""})
	if r.StatusCode != 403 || r.errCode(t) != "csrf" {
		t.Fatalf("csrf: %d %s", r.StatusCode, r.body)
	}
	// Cross-origin request rejected.
	r = admin.raw("PATCH", "/api/v1/account", map[string]any{"name": "X"}, map[string]string{"Origin": "https://evil.example"})
	if r.StatusCode != 403 || r.errCode(t) != "csrf" {
		t.Fatalf("cross-origin: %d %s", r.StatusCode, r.body)
	}

	// Bearer session for a native client; email is case-insensitive.
	ios := h.client("ios")
	var res AuthResult
	ios.call(200, "POST", "/api/v1/auth/login", map[string]any{"email": "ADA@example.com", "password": testPassword, "client": "ios", "deviceName": "Ada's iPhone"}, &res)
	if res.Token == "" || res.Device.Name != "Ada's iPhone" || res.Device.Platform != "iOS" {
		t.Fatalf("ios login: %+v", res)
	}
	ios.token = res.Token
	ios.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if si.Device.ID != res.Device.ID {
		t.Fatalf("bearer session device: %+v", si.Device)
	}
	// Only the hash of the token is stored.
	var hash string
	if err := h.st.R.QueryRow(`SELECT token_hash FROM sessions WHERE device_id = ?`, res.Device.ID).Scan(&hash); err != nil || hash == res.Token || len(hash) != 64 {
		t.Fatalf("token hash: %q %v", hash, err)
	}

	// Wrong password.
	anon := h.client("web")
	r = anon.raw("POST", "/api/v1/auth/login", map[string]any{"email": "ada@example.com", "password": "wrong password!", "client": "web"}, nil)
	if r.StatusCode != 401 || r.errCode(t) != "unauthorized" {
		t.Fatalf("wrong password: %d %s", r.StatusCode, r.body)
	}
	// Garbage token → 401; stale cookie on the login endpoint is ignored.
	bad := h.client("android")
	bad.token = strings.Repeat("x", 43)
	if r := bad.raw("GET", "/api/v1/devices", nil, nil); r.StatusCode != 401 {
		t.Fatalf("bad token: %d", r.StatusCode)
	}
	if r := bad.raw("POST", "/api/v1/auth/login", map[string]any{"email": "ada@example.com", "password": testPassword, "client": "android"}, nil); r.StatusCode != 200 {
		t.Fatalf("login with stale token: %d %s", r.StatusCode, r.body)
	}

	// Device list shows all three devices; current is marked.
	var devs struct{ Devices []Device }
	admin.call(200, "GET", "/api/v1/devices", nil, &devs)
	if len(devs.Devices) != 3 {
		t.Fatalf("devices: %+v", devs)
	}
	cur := 0
	for _, d := range devs.Devices {
		if d.Current {
			cur++
			if d.ID != setup.Device.ID {
				t.Fatal("wrong current device")
			}
		}
	}
	if cur != 1 {
		t.Fatalf("current count %d", cur)
	}
	// Rename.
	var d Device
	admin.call(200, "PATCH", "/api/v1/devices/"+res.Device.ID, map[string]any{"name": "Work phone"}, &d)
	if d.Name != "Work phone" || d.Current {
		t.Fatalf("rename: %+v", d)
	}

	// Logout ends the session (cookie cleared, device removed).
	admin.call(204, "POST", "/api/v1/auth/logout", nil, nil)
	if r := admin.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("after logout: %d", r.StatusCode)
	}
	var events struct{ Events []SecurityEvent }
	ios.call(200, "GET", "/api/v1/account/security-events", nil, &events)
	kinds := map[string]bool{}
	for _, e := range events.Events {
		kinds[e.Kind] = true
		if e.Kind == "login_failed" && e.IP == "" {
			t.Fatalf("event without IP: %+v", e)
		}
	}
	for _, k := range []string{"login", "login_failed", "logout"} {
		if !kinds[k] {
			t.Fatalf("missing security event %s in %+v", k, events.Events)
		}
	}
}

func TestAccountLockout(t *testing.T) {
	h := newTestHub(t, nil)
	h.setupAdmin()
	c := h.client("web")
	for i := 0; i < 5; i++ {
		r := c.raw("POST", "/api/v1/auth/login", map[string]any{"email": "ada@example.com", "password": "nope nope nope", "client": "web"}, nil)
		if r.StatusCode != 401 {
			t.Fatalf("attempt %d: %d", i, r.StatusCode)
		}
	}
	r := c.raw("POST", "/api/v1/auth/login", map[string]any{"email": "ada@example.com", "password": testPassword, "client": "web"}, nil)
	if r.StatusCode != 429 || r.errCode(t) != "rate_limited" || r.Header.Get("Retry-After") == "" {
		t.Fatalf("lockout: %d %s", r.StatusCode, r.body)
	}
}

func TestTOTP(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()

	var setup TOTPSetup
	admin.call(200, "POST", "/api/v1/account/totp/setup", nil, &setup)
	if setup.Secret == "" || !strings.HasPrefix(setup.OtpauthURL, "otpauth://totp/") {
		t.Fatalf("setup: %+v", setup)
	}
	if r := admin.raw("POST", "/api/v1/account/totp/enable", map[string]any{"code": "000000"}, nil); r.StatusCode != 400 {
		t.Fatalf("wrong code: %d", r.StatusCode)
	}
	code, _ := totp.GenerateCode(setup.Secret, time.Now())
	var en struct{ RecoveryCodes []string }
	admin.call(200, "POST", "/api/v1/account/totp/enable", map[string]any{"code": code}, &en)
	if len(en.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes: %v", en.RecoveryCodes)
	}
	var si SessionInfo
	admin.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if !si.User.TOTPEnabled {
		t.Fatal("totpEnabled should be true")
	}

	login := func(extra map[string]any) resp {
		body := map[string]any{"email": "ada@example.com", "password": testPassword, "client": "web"}
		for k, v := range extra {
			body[k] = v
		}
		return h.client("web").raw("POST", "/api/v1/auth/login", body, nil)
	}
	if r := login(nil); r.StatusCode != 401 || r.errCode(t) != "totp_required" {
		t.Fatalf("expected totp_required, got %d %s", r.StatusCode, r.body)
	}
	// The enable code's time step was consumed; use the next step's code.
	next, _ := totp.GenerateCode(setup.Secret, time.Now().Add(30*time.Second))
	if r := login(map[string]any{"totp": next}); r.StatusCode != 200 {
		t.Fatalf("login with totp: %d %s", r.StatusCode, r.body)
	}
	// Replay of the same code fails.
	if r := login(map[string]any{"totp": next}); r.StatusCode != 401 {
		t.Fatalf("replayed totp: %d %s", r.StatusCode, r.body)
	}
	// Recovery code works once.
	rc := strings.ToUpper(en.RecoveryCodes[3])
	if r := login(map[string]any{"recoveryCode": rc}); r.StatusCode != 200 {
		t.Fatalf("recovery code: %d %s", r.StatusCode, r.body)
	}
	if r := login(map[string]any{"recoveryCode": rc}); r.StatusCode != 401 {
		t.Fatalf("reused recovery code: %d", r.StatusCode)
	}
	// Disable requires the password.
	if r := admin.raw("POST", "/api/v1/account/totp/disable", map[string]any{"password": "wrong password"}, nil); r.StatusCode != 403 {
		t.Fatalf("disable with wrong password: %d", r.StatusCode)
	}
	admin.call(204, "POST", "/api/v1/account/totp/disable", map[string]any{"password": testPassword}, nil)
	if r := login(nil); r.StatusCode != 200 {
		t.Fatalf("login after disable: %d", r.StatusCode)
	}
}

func TestPasskeyBegin(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	var reg PasskeyBeginResponse
	r := admin.call(200, "POST", "/api/v1/account/passkeys/register/begin", nil, nil)
	r.decode(t, &reg)
	var regOpts struct {
		Options struct {
			PublicKey struct {
				Challenge string `json:"challenge"`
				RP        struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"rp"`
				User struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"user"`
				PubKeyCredParams       []any `json:"pubKeyCredParams"`
				AuthenticatorSelection struct {
					ResidentKey string `json:"residentKey"`
				} `json:"authenticatorSelection"`
			} `json:"publicKey"`
		} `json:"options"`
	}
	r.decode(t, &regOpts)
	pk := regOpts.Options.PublicKey
	if reg.FlowID == "" || pk.Challenge == "" || pk.RP.ID != "localhost" || pk.RP.Name != "Test Hub" ||
		pk.User.Name != setup.User.Email || pk.User.ID == "" || len(pk.PubKeyCredParams) == 0 || pk.AuthenticatorSelection.ResidentKey != "required" {
		t.Fatalf("registration options: %s", r.body)
	}
	// Finishing with garbage fails cleanly and consumes the flow.
	if r := admin.raw("POST", "/api/v1/account/passkeys/register/finish", map[string]any{"flowId": reg.FlowID, "credential": map[string]any{"id": "x"}}, nil); r.StatusCode != 400 {
		t.Fatalf("bad finish: %d %s", r.StatusCode, r.body)
	}
	if r := admin.raw("POST", "/api/v1/account/passkeys/register/finish", map[string]any{"flowId": reg.FlowID, "credential": map[string]any{}}, nil); r.StatusCode != 400 {
		t.Fatalf("reused flow: %d", r.StatusCode)
	}

	anon := h.client("web")
	var login struct {
		FlowID  string `json:"flowId"`
		Options struct {
			PublicKey struct {
				Challenge        string `json:"challenge"`
				RPID             string `json:"rpId"`
				UserVerification string `json:"userVerification"`
				AllowCredentials []any  `json:"allowCredentials"`
			} `json:"publicKey"`
		} `json:"options"`
	}
	anon.call(200, "POST", "/api/v1/auth/passkeys/login/begin", map[string]any{"email": "ada@example.com"}, &login)
	if login.FlowID == "" || login.Options.PublicKey.Challenge == "" || login.Options.PublicKey.RPID != "localhost" || len(login.Options.PublicKey.AllowCredentials) != 0 {
		t.Fatalf("login options: %+v", login)
	}
	var list struct{ Passkeys []Passkey }
	r = admin.call(200, "GET", "/api/v1/account/passkeys", nil, &list)
	if string(r.body) != "{\"passkeys\":[]}\n" {
		t.Fatalf("empty passkey list must be []: %s", r.body)
	}

	// Over plain HTTP on a non-localhost name passkeys are unavailable.
	h.cfg.PublicURL = "http://mail.example.com"
	var info HubInfo
	anon.call(200, "GET", "/api/v1/info", nil, &info)
	if info.Auth.Passkeys || contains(info.Capabilities, "passkeys") {
		t.Fatalf("passkeys should be unavailable over http: %+v", info.Auth)
	}
	if r := anon.raw("POST", "/api/v1/auth/passkeys/login/begin", map[string]any{}, nil); r.StatusCode != 400 || r.errCode(t) != "not_configured" {
		t.Fatalf("begin over http: %d %s", r.StatusCode, r.body)
	}
}

func TestAppLoginPKCE(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	verifier := strings.Repeat("v3rifier-", 6) // 54 chars
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	body := map[string]any{"redirectUri": "postern://auth", "state": "xyz", "codeChallenge": challenge,
		"codeChallengeMethod": "S256", "client": "ios", "deviceName": "Ada's iPad"}

	// Only the app scheme is allowed (exp:// only in dev mode).
	bad := map[string]any{}
	for k, v := range body {
		bad[k] = v
	}
	bad["redirectUri"] = "https://evil.example/cb"
	if r := admin.raw("POST", "/api/v1/auth/app-code", bad, nil); r.StatusCode != 400 {
		t.Fatalf("evil redirect: %d", r.StatusCode)
	}
	bad["redirectUri"] = "exp://192.168.1.2:8081"
	if r := admin.raw("POST", "/api/v1/auth/app-code", bad, nil); r.StatusCode != 400 {
		t.Fatalf("exp redirect without dev: %d", r.StatusCode)
	}

	loc := admin.appLoginRedirect(body)
	u, err := url.Parse(loc)
	if err != nil || u.Scheme != "postern" || u.Query().Get("state") != "xyz" || u.Query().Get("code") == "" {
		t.Fatalf("redirect: %q", loc)
	}
	code := u.Query().Get("code")

	app := h.client("ios")
	if r := app.raw("POST", "/api/v1/auth/app-token", map[string]any{"code": code, "codeVerifier": strings.Repeat("w", 50)}, nil); r.StatusCode != 400 {
		t.Fatalf("wrong verifier: %d", r.StatusCode)
	}
	// The code is single-use: the failed attempt consumed it.
	if r := app.raw("POST", "/api/v1/auth/app-token", map[string]any{"code": code, "codeVerifier": verifier}, nil); r.StatusCode != 400 {
		t.Fatalf("consumed code: %d", r.StatusCode)
	}
	u, _ = url.Parse(admin.appLoginRedirect(body))
	var res AuthResult
	app.call(200, "POST", "/api/v1/auth/app-token", map[string]any{"code": u.Query().Get("code"), "codeVerifier": verifier}, &res)
	if res.Token == "" || res.User.ID != setup.User.ID || res.Device.Name != "Ada's iPad" || res.Device.Client != "ios" {
		t.Fatalf("app token: %+v", res)
	}
	app.token = res.Token
	app.call(200, "GET", "/api/v1/auth/session", nil, nil)
}

func TestPairing(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws := dialWS(t, h, admin.cookieHeader())
	defer ws.CloseNow()
	hello := readWS(t, ctx, ws)
	if hello["type"] != "hello" || hello["deviceId"] != setup.Device.ID {
		t.Fatalf("hello: %v", hello)
	}
	// The list sent on connect, before there is a request.
	if m := readWSType(t, ctx, ws, "pairing.open"); len(m["claimIds"].([]any)) != 0 {
		t.Fatalf("open requests on connect: %v", m)
	}

	var pc PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	if len(pc.Code) != 9 || !strings.HasSuffix(pc.URL, "/pair#"+pc.Code) ||
		!strings.HasPrefix(pc.QR, "postern://pair?hub="+url.QueryEscape(h.cfg.PublicURL)+"&code=") {
		t.Fatalf("pairing code: %+v", pc)
	}

	phone := h.client("android")
	if r := phone.raw("POST", "/api/v1/pairing/claim", map[string]any{"code": "AAAA-AAAA", "client": "android", "deviceName": "Pixel"}, nil); r.StatusCode != 404 {
		t.Fatalf("bad code: %d", r.StatusCode)
	}
	var claim PairingClaim
	phone.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": strings.ToLower(strings.ReplaceAll(pc.Code, "-", "")), "client": "android", "deviceName": "Pixel 9"}, &claim)
	if claim.ClaimID == "" || claim.PollToken == "" {
		t.Fatalf("claim: %+v", claim)
	}
	// Single use.
	if r := phone.raw("POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "android", "deviceName": "Pixel"}, nil); r.StatusCode != 404 {
		t.Fatalf("reused code: %d", r.StatusCode)
	}
	req := readWSType(t, ctx, ws, "pairing.request")
	if req["claimId"] != claim.ClaimID || req["deviceName"] != "Pixel 9" || req["client"] != "android" {
		t.Fatalf("pairing.request: %v", req)
	}

	poll := func(c *client, cl PairingClaim) PairingClaimStatus {
		var st PairingClaimStatus
		c.call(200, "GET", "/api/v1/pairing/claims/"+cl.ClaimID+"?pollToken="+url.QueryEscape(cl.PollToken), nil, &st)
		return st
	}
	if st := poll(phone, claim); st.Status != "pending" || st.Auth != nil {
		t.Fatalf("pending: %+v", st)
	}
	if r := phone.raw("GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken=wrong", nil, nil); r.StatusCode != 404 {
		t.Fatalf("wrong poll token: %d", r.StatusCode)
	}
	// Another user cannot approve.
	other, _ := h.createMember(admin, "bob@example.com", "web")
	if r := other.raw("POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil); r.StatusCode != 404 {
		t.Fatalf("foreign approve: %d", r.StatusCode)
	}
	// A device that connects now learns what is still open; one answer closes
	// the question on all of them.
	ws2 := dialWS(t, h, admin.cookieHeader())
	defer ws2.CloseNow()
	if m := readWSType(t, ctx, ws2, "pairing.open"); fmt.Sprint(m["claimIds"]) != fmt.Sprint([]any{claim.ClaimID}) {
		t.Fatalf("open requests on connect: %v", m)
	}
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
	for _, c := range []*websocket.Conn{ws, ws2} {
		if m := readWSType(t, ctx, c, "pairing.open"); len(m["claimIds"].([]any)) != 0 {
			t.Fatalf("open requests after the answer: %v", m)
		}
	}
	st := poll(phone, claim)
	if st.Status != "approved" || st.Auth == nil || st.Auth.Token == "" || st.Auth.Device.Name != "Pixel 9" || st.Auth.User.ID != setup.User.ID {
		t.Fatalf("approved: %+v", st)
	}
	phone.token = st.Auth.Token
	phone.call(200, "GET", "/api/v1/auth/session", nil, nil)
	if st := poll(phone, claim); st.Status != "expired" {
		t.Fatalf("second poll: %+v", st)
	}

	// A web claimant gets the cookie on the poll response; deny works.
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	browser := h.client("web")
	browser.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "web", "deviceName": ""}, &claim)
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
	st = poll(browser, claim)
	if st.Status != "approved" || st.Auth.Token != "" {
		t.Fatalf("web approval must not expose the token: %+v", st)
	}
	browser.call(200, "GET", "/api/v1/auth/session", nil, nil)

	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	third := h.client("ios")
	third.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "ios", "deviceName": "iPhone"}, &claim)
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/deny", nil, nil)
	if st := poll(third, claim); st.Status != "denied" {
		t.Fatalf("denied: %+v", st)
	}
	if r := admin.raw("POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil); r.StatusCode != 409 {
		t.Fatalf("approve after deny: %d", r.StatusCode)
	}
}

func TestInvitesAndRegistration(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	anon := h.client("web")

	var iv Invite
	admin.call(200, "POST", "/api/v1/admin/invites", map[string]any{"email": "Carol@Example.com", "role": "member"}, &iv)
	if iv.Code == "" || iv.URL != h.cfg.PublicURL+"/invite/"+iv.Code || iv.Email != "carol@example.com" {
		t.Fatalf("invite: %+v", iv)
	}
	var info struct {
		Valid   bool   `json:"valid"`
		Email   string `json:"email"`
		HubName string `json:"hubName"`
	}
	anon.call(200, "GET", "/api/v1/auth/invites/"+iv.Code, nil, &info)
	if !info.Valid || info.Email != "carol@example.com" || info.HubName != "Test Hub" {
		t.Fatalf("invite info: %+v", info)
	}
	anon.call(200, "GET", "/api/v1/auth/invites/nope", nil, &info)
	if info.Valid {
		t.Fatal("unknown invite must be invalid")
	}
	reg := map[string]any{"inviteCode": iv.Code, "name": "Carol", "email": "dave@example.com", "password": testPassword, "client": "android"}
	if r := anon.raw("POST", "/api/v1/auth/register", reg, nil); r.StatusCode != 403 {
		t.Fatalf("wrong email for invite: %d %s", r.StatusCode, r.body)
	}
	reg["email"] = "carol@example.com"
	var res AuthResult
	anon.call(200, "POST", "/api/v1/auth/register", reg, &res)
	if res.Token == "" || res.User.Role != "member" || res.User.Email != "carol@example.com" {
		t.Fatalf("register: %+v", res)
	}
	reg["email"] = "carol2@example.com"
	if r := anon.raw("POST", "/api/v1/auth/register", reg, nil); r.StatusCode != 403 {
		t.Fatalf("reused invite: %d", r.StatusCode)
	}
	var list struct{ Invites []Invite }
	admin.call(200, "GET", "/api/v1/admin/invites", nil, &list)
	if len(list.Invites) != 1 || list.Invites[0].UsedAt == "" {
		t.Fatalf("invite list: %+v", list)
	}
	admin.call(204, "DELETE", "/api/v1/admin/invites/"+iv.ID, nil, nil)

	// Closing registration.
	admin.call(200, "POST", "/api/v1/admin/invites", map[string]any{}, &iv)
	var hi HubInfo
	admin.call(200, "PATCH", "/api/v1/admin/settings", map[string]any{"registration": "closed", "hubName": "Family Mail"}, &hi)
	if hi.Auth.Registration != "closed" || hi.Name != "Family Mail" {
		t.Fatalf("admin settings: %+v", hi)
	}
	reg = map[string]any{"inviteCode": iv.Code, "name": "Eve", "email": "eve@example.com", "password": testPassword, "client": "web"}
	if r := anon.raw("POST", "/api/v1/auth/register", reg, nil); r.StatusCode != 403 {
		t.Fatalf("register while closed: %d", r.StatusCode)
	}
}

func TestSettingsAndChangeLog(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	var s Settings
	r := admin.call(200, "GET", "/api/v1/settings", nil, &s)
	if !reflect.DeepEqual(s.Account, DefaultAccountSettings()) || s.Device != DefaultDeviceSettings() {
		t.Fatalf("defaults: %s", r.body)
	}
	if !strings.Contains(string(r.body), `"customShortcuts":{}`) {
		t.Fatalf("customShortcuts must encode as {}: %s", r.body)
	}
	var boot map[string]json.RawMessage
	admin.call(200, "GET", "/api/v1/sync/bootstrap", nil, &boot)
	var cursor int64
	json.Unmarshal(boot["cursor"], &cursor)

	// Invalid enum.
	if r := admin.raw("PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"theme": "neon"}}, nil); r.StatusCode != 400 {
		t.Fatalf("invalid theme: %d", r.StatusCode)
	}
	if r := admin.raw("PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"undoSendSeconds": 7}}, nil); r.StatusCode != 400 {
		t.Fatalf("invalid undo: %d", r.StatusCode)
	}
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{
		"account": map[string]any{"theme": "dark", "undoSendSeconds": 30, "quietHours": map[string]any{"enabled": true}, "unknownKey": 1},
		"device":  map[string]any{"notifications": false, "cacheDays": 30},
	}, &s)
	if s.Account.Theme != "dark" || s.Account.UndoSendSeconds != 30 || !s.Account.QuietHours.Enabled || s.Account.QuietHours.Start != "22:00" ||
		s.Device.Notifications || s.Device.CacheDays != 30 || s.Account.Density != "comfortable" {
		t.Fatalf("patched: %+v", s)
	}
	// SettingsReader.
	var theme string
	if ok, err := h.p.AccountSetting(context.Background(), setup.User.ID, "theme", &theme); !ok || err != nil || theme != "dark" {
		t.Fatalf("AccountSetting theme: %v %v %q", ok, err, theme)
	}
	var mode string
	if ok, _ := h.p.AccountSetting(context.Background(), setup.User.ID, "notifyMode", &mode); !ok || mode != "all" {
		t.Fatalf("AccountSetting default: %q", mode)
	}
	if ok, _ := h.p.AccountSetting(context.Background(), setup.User.ID, "nope", &mode); ok {
		t.Fatal("unknown key must not be found")
	}

	var page ChangesPage
	admin.call(200, "GET", "/api/v1/sync/changes?cursor="+itoa(cursor), nil, &page)
	var gotAcct, gotDev bool
	for _, c := range page.Changes {
		switch {
		case c.Entity == "settings" && c.ID == "account":
			var a AccountSettings
			json.Unmarshal(c.Data, &a)
			gotAcct = a.Theme == "dark" && a.Language == "system"
		case c.Entity == "deviceSettings" && c.ID == setup.Device.ID:
			var d DeviceSettings
			json.Unmarshal(c.Data, &d)
			gotDev = !d.Notifications && d.Sound
		}
	}
	if !gotAcct || !gotDev || page.Cursor <= cursor {
		t.Fatalf("change log: %+v", page)
	}
	// Nothing new after the returned cursor.
	var empty ChangesPage
	r = admin.call(200, "GET", "/api/v1/sync/changes?cursor="+itoa(page.Cursor), nil, &empty)
	if len(empty.Changes) != 0 || !strings.Contains(string(r.body), `"changes":[]`) {
		t.Fatalf("expected empty changes array: %s", r.body)
	}
}

func TestBootstrapAndChanges(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()

	var boot map[string]json.RawMessage
	admin.call(200, "GET", "/api/v1/sync/bootstrap", nil, &boot)
	for _, k := range []string{"cursor", "serverTime", "hub", "user", "device", "settings", "mailboxes", "folders", "identities",
		"spaces", "tags", "rules", "splits", "templates", "drafts", "outbox"} {
		if _, ok := boot[k]; !ok {
			t.Fatalf("bootstrap misses %q: %v", k, boot)
		}
	}
	if string(boot["mailboxes"]) != "[]" {
		t.Fatalf("mailboxes must be []: %s", boot["mailboxes"])
	}
	var dev Device
	json.Unmarshal(boot["device"], &dev)
	if dev.ID != setup.Device.ID || !dev.Current {
		t.Fatalf("bootstrap device: %+v", dev)
	}
	var hub HubInfo
	json.Unmarshal(boot["hub"], &hub)
	if hub.Name != "Test Hub" || !hub.Auth.Passkeys {
		t.Fatalf("bootstrap hub: %+v", hub)
	}

	var page ChangesPage
	admin.call(200, "GET", "/api/v1/sync/changes?cursor=0", nil, &page)
	if len(page.Changes) == 0 {
		t.Fatal("expected changes since 0")
	}
	if r := admin.raw("GET", "/api/v1/sync/changes", nil, nil); r.StatusCode != 400 {
		t.Fatalf("missing cursor: %d", r.StatusCode)
	}
	// Expired cursor → 410 gone.
	err := h.st.Tx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO change_log_floor(user_id, seq) VALUES (?, 1000000)`, setup.User.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r := admin.raw("GET", "/api/v1/sync/changes?cursor=1", nil, nil)
	if r.StatusCode != 410 || r.errCode(t) != "gone" {
		t.Fatalf("expired cursor: %d %s", r.StatusCode, r.body)
	}
	_ = changelog.ErrCursorExpired
}

func TestWebSocket(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Cookie auth.
	ws := dialWS(t, h, admin.cookieHeader())
	defer ws.CloseNow()
	hello := readWS(t, ctx, ws)
	if hello["type"] != "hello" || hello["deviceId"] != setup.Device.ID || hello["serverTime"] == "" {
		t.Fatalf("hello: %v", hello)
	}
	cur := int64(hello["cursor"].(float64))

	// ping → pong.
	writeWS(t, ctx, ws, map[string]any{"type": "ping"})
	readWSType(t, ctx, ws, "pong")

	// A committed change produces a "changes" hint.
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"density": "compact"}}, nil)
	ch := readWSType(t, ctx, ws, "changes")
	if int64(ch["cursor"].(float64)) <= cur {
		t.Fatalf("changes hint cursor %v <= %d", ch["cursor"], cur)
	}

	// Notifications reach connected sessions.
	h.p.Notify(ctx, core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: "thr_1",
		From: core.Address{Name: "Grace", Email: "grace@example.com"}, Subject: "Lunch?", At: time.Now()})
	n := readWSType(t, ctx, ws, "notification")
	nn := n["notification"].(map[string]any)
	if nn["title"] != "Grace" || nn["threadId"] != "thr_1" || !strings.HasPrefix(nn["body"].(string), "Lunch?") || nn["kind"] != "mail" {
		t.Fatalf("notification: %v", n)
	}

	// Native client: token in the first message.
	_, ios := h.login("ada@example.com", "ios")
	nws := dialWS(t, h, "")
	defer nws.CloseNow()
	writeWS(t, ctx, nws, map[string]any{"type": "auth", "token": ios.Token})
	hello = readWS(t, ctx, nws)
	if hello["type"] != "hello" || hello["deviceId"] != ios.Device.ID {
		t.Fatalf("native hello: %v", hello)
	}
	// Bad token → error, then close.
	bad := dialWS(t, h, "")
	defer bad.CloseNow()
	writeWS(t, ctx, bad, map[string]any{"type": "auth", "token": strings.Repeat("z", 43)})
	if m := readWS(t, ctx, bad); m["type"] != "error" || m["code"] != "unauthorized" {
		t.Fatalf("bad token: %v", m)
	}
	if _, _, err := bad.Read(ctx); websocket.CloseStatus(err) != wsStatusAuth {
		t.Fatalf("expected close %d, got %v", wsStatusAuth, err)
	}

	// Revoking the native device kills its session and notifies its socket.
	admin.call(204, "DELETE", "/api/v1/devices/"+ios.Device.ID, nil, nil)
	readWSType(t, ctx, nws, "session.revoked")
	if _, _, err := nws.Read(ctx); websocket.CloseStatus(err) != wsStatusRevoked {
		t.Fatalf("expected close %d after revoke, got %v", wsStatusRevoked, err)
	}
	c := h.client("ios")
	c.token = ios.Token
	if r := c.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("revoked token still works: %d", r.StatusCode)
	}
	var events struct{ Events []SecurityEvent }
	admin.call(200, "GET", "/api/v1/account/security-events", nil, &events)
	if events.Events[0].Kind != "device_revoked" || events.Events[0].DeviceName != "Firefox on Linux" {
		t.Fatalf("revoke event: %+v", events.Events[0])
	}
	waitFor(t, "registry cleanup", func() bool { return !h.p.ws.deviceConnected(ios.Device.ID) })
}

func TestPushDelivery(t *testing.T) {
	h := newTestHub(t, func(c *config.Config) { c.Dev = true }) // dev: allow the loopback test endpoint
	admin, setup := h.setupAdmin()

	got := make(chan []byte, 4)
	up := newEchoServer(t, got)
	admin.call(204, "POST", "/api/v1/devices/current/push", map[string]any{"kind": "unifiedpush", "endpoint": up.URL + "/up"}, nil)
	var si SessionInfo
	admin.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if !si.Device.PushEnabled {
		t.Fatal("pushEnabled should be true")
	}
	if r := admin.raw("POST", "/api/v1/devices/current/push", map[string]any{"kind": "relay", "platform": "ios", "token": "abc"}, nil); r.StatusCode != 400 || r.errCode(t) != "not_configured" {
		t.Fatalf("relay without POSTERN_RELAY_URL: %d %s", r.StatusCode, r.body)
	}

	// Previews turned off: nothing about the mail leaves the Hub.
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"notifyPreviewOnMobile": false}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: "thr_9",
		From: core.Address{Name: "Grace", Email: "grace@example.com"}, Subject: "Secret subject"})
	var pl RelayPushPayload
	select {
	case b := <-got:
		json.Unmarshal(b, &pl)
	case <-time.After(5 * time.Second):
		t.Fatal("no unifiedpush delivery")
	}
	if pl.Type != "mail" || pl.Title != "New mail" || pl.Body != "" || pl.ThreadID != "thr_9" {
		t.Fatalf("payload without preview must be generic: %+v", pl)
	}
	// With previews enabled the sender and subject are included.
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"notifyPreviewOnMobile": true}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: "thr_9",
		From: core.Address{Name: "Grace", Email: "grace@example.com"}, Subject: "Secret subject"})
	select {
	case b := <-got:
		json.Unmarshal(b, &pl)
	case <-time.After(5 * time.Second):
		t.Fatal("no unifiedpush delivery")
	}
	if pl.Title != "Grace" || pl.Subtitle != "Secret subject" {
		t.Fatalf("preview payload: %+v", pl)
	}
	// Device setting notifications=false suppresses delivery.
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"device": map[string]any{"notifications": false}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Subject: "x"})
	select {
	case b := <-got:
		t.Fatalf("delivered despite notifications=false: %s", b)
	case <-time.After(300 * time.Millisecond):
	}
	admin.call(204, "DELETE", "/api/v1/devices/current/push", nil, nil)
}

func TestAccountDeletion(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	member, mres := h.createMember(admin, "bob@example.com", "web")

	// Profile update + export.
	var u User
	member.call(200, "PATCH", "/api/v1/account", map[string]any{"name": "Robert"}, &u)
	if u.Name != "Robert" {
		t.Fatalf("profile: %+v", u)
	}
	if r := member.raw("PATCH", "/api/v1/account", map[string]any{"email": "ada@example.com"}, nil); r.StatusCode != 409 {
		t.Fatalf("duplicate email: %d", r.StatusCode)
	}
	r := member.call(200, "GET", "/api/v1/account/export", nil, nil)
	if !strings.Contains(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export headers: %v", r.Header)
	}
	var exp map[string]json.RawMessage
	r.decode(t, &exp)
	if _, ok := exp["hub"]; ok {
		t.Fatal("export must not contain hub")
	}
	for _, k := range []string{"user", "devices", "settings", "securityEvents", "mailboxes"} {
		if _, ok := exp[k]; !ok {
			t.Fatalf("export misses %s", k)
		}
	}
	if strings.Contains(string(r.body), "password_hash") || strings.Contains(string(r.body), "argon2") {
		t.Fatal("export leaks credentials")
	}

	// Password change revokes other sessions.
	other, _ := h.login("bob@example.com", "android")
	if r := member.raw("POST", "/api/v1/account/password", map[string]any{"currentPassword": "wrong one!!", "newPassword": "another long password"}, nil); r.StatusCode != 403 {
		t.Fatalf("wrong current password: %d", r.StatusCode)
	}
	member.call(204, "POST", "/api/v1/account/password", map[string]any{"currentPassword": testPassword, "newPassword": "another long password"}, nil)
	if r := other.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("other session survived password change: %d", r.StatusCode)
	}
	member.call(200, "GET", "/api/v1/auth/session", nil, nil)

	// Admin endpoints are forbidden for members.
	for _, ep := range [][2]string{{"GET", "/api/v1/admin/status"}, {"GET", "/api/v1/admin/users"}, {"POST", "/api/v1/admin/invites"}, {"PATCH", "/api/v1/admin/settings"}} {
		if r := member.raw(ep[0], ep[1], map[string]any{}, nil); r.StatusCode != 403 || r.errCode(t) != "forbidden" {
			t.Fatalf("%s %s as member: %d", ep[0], ep[1], r.StatusCode)
		}
	}

	// Deletion requires the password and runs the hooks.
	if r := member.raw("DELETE", "/api/v1/account", map[string]any{"password": testPassword}, nil); r.StatusCode != 403 {
		t.Fatalf("delete with old password: %d", r.StatusCode)
	}
	member.call(204, "DELETE", "/api/v1/account", map[string]any{"password": "another long password"}, nil)
	h.mu.Lock()
	deleted := append([]string(nil), h.deleted...)
	h.mu.Unlock()
	if len(deleted) != 1 || deleted[0] != mres.User.ID {
		t.Fatalf("hooks: %v", deleted)
	}
	var n int
	for _, q := range []string{`SELECT COUNT(*) FROM users WHERE id = ?`, `SELECT COUNT(*) FROM user_keys WHERE user_id = ?`,
		`SELECT COUNT(*) FROM change_log WHERE user_id = ?`, `SELECT COUNT(*) FROM devices WHERE user_id = ?`,
		`SELECT COUNT(*) FROM security_events WHERE user_id = ?`} {
		if err := h.st.R.QueryRow(q, mres.User.ID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d %v", q, n, err)
		}
	}
	if r := member.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("deleted user's session: %d", r.StatusCode)
	}
}

func TestAdmin(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	member, mres := h.createMember(admin, "bob@example.com", "web")

	var st AdminStatus
	r := admin.call(200, "GET", "/api/v1/admin/status", nil, &st)
	if st.Users != 2 || st.DataDir != h.cfg.DataDir || st.DBSizeBytes == 0 || st.TLS || st.Relay.Configured || st.Warnings == nil {
		t.Fatalf("status: %s", r.body)
	}
	if !containsPrefix(st.Warnings, "No HTTPS public URL") && !containsPrefix(st.Warnings, "Scheduled backups are disabled") {
		t.Fatalf("warnings: %v", st.Warnings)
	}
	var users struct{ Users []AdminUser }
	admin.call(200, "GET", "/api/v1/admin/users", nil, &users)
	if len(users.Users) != 2 || users.Users[1].Email != "bob@example.com" || users.Users[1].LastSeenAt == "" {
		t.Fatalf("users: %+v", users)
	}
	// Last admin protection.
	if r := admin.raw("PATCH", "/api/v1/admin/users/"+setup.User.ID, map[string]any{"role": "member"}, nil); r.StatusCode != 409 {
		t.Fatalf("demote last admin: %d", r.StatusCode)
	}
	// Disable a member: their sessions end and they cannot sign in.
	var au AdminUser
	admin.call(200, "PATCH", "/api/v1/admin/users/"+mres.User.ID, map[string]any{"disabled": true}, &au)
	if !au.Disabled {
		t.Fatal("not disabled")
	}
	if r := member.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("disabled user's session: %d", r.StatusCode)
	}
	if r := h.client("web").raw("POST", "/api/v1/auth/login", map[string]any{"email": "bob@example.com", "password": testPassword, "client": "web"}, nil); r.StatusCode != 403 {
		t.Fatalf("disabled login: %d", r.StatusCode)
	}
	admin.call(200, "PATCH", "/api/v1/admin/users/"+mres.User.ID, map[string]any{"disabled": false, "role": "admin"}, &au)
	if au.Role != "admin" || au.Disabled {
		t.Fatalf("re-enable + promote: %+v", au)
	}
	// Password reset returns a temporary password that works.
	var rp struct{ TemporaryPassword string }
	admin.call(200, "POST", "/api/v1/admin/users/"+mres.User.ID+"/reset-password", nil, &rp)
	h.client("web").call(200, "POST", "/api/v1/auth/login", map[string]any{"email": "bob@example.com", "password": rp.TemporaryPassword, "client": "web"}, nil)
	// Admin delete runs the same deletion path.
	admin.call(204, "DELETE", "/api/v1/admin/users/"+mres.User.ID, nil, nil)
	if r := admin.raw("DELETE", "/api/v1/admin/users/"+mres.User.ID, nil, nil); r.StatusCode != 404 {
		t.Fatalf("delete twice: %d", r.StatusCode)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.deleted) != 1 {
		t.Fatalf("hooks: %v", h.deleted)
	}
}

func TestWebAppServing(t *testing.T) {
	h := newTestHub(t, nil)
	c := h.client("web")
	r := c.call(200, "GET", "/mail/inbox", nil, nil)
	if r.Header.Get("Content-Security-Policy") == "" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		r.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("SPA response headers: %v", r.Header)
	}
	if r := c.raw("GET", "/api/v1/does-not-exist", nil, nil); r.StatusCode != 404 || r.errCode(t) != "not_found" {
		t.Fatalf("unknown API path: %d %s", r.StatusCode, r.body)
	}
	if r := c.call(200, "GET", "/healthz", nil, nil); strings.TrimSpace(string(r.body)) != "ok" {
		t.Fatalf("healthz: %s", r.body)
	}
}

func TestBackgroundCleanup(t *testing.T) {
	h := newTestHub(t, nil)
	_, setup := h.setupAdmin()
	ctx := context.Background()
	past := store.FormatTime(time.Now().Add(-time.Hour))
	err := h.st.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE sessions SET expires_at = ?`, past); err != nil {
			return err
		}
		return putFlow(tx, "flw_old", flowPasskeyLogin, "", map[string]any{}, -time.Minute)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.p.cleanup(ctx)
	var n int
	h.st.R.QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, setup.User.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("expired sessions left: %d", n)
	}
	h.st.R.QueryRow(`SELECT COUNT(*) FROM auth_flows`).Scan(&n)
	if n != 0 {
		t.Fatalf("expired flows left: %d", n)
	}
	h.st.R.QueryRow(`SELECT COUNT(*) FROM devices WHERE user_id = ?`, setup.User.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("devices without sessions left: %d", n)
	}
	h.p.maybeCompact(ctx)
	if _, err := h.st.GetKV(ctx, kvLastCompaction); err != nil {
		t.Fatalf("compaction marker: %v", err)
	}
}

func TestLockPreventsSecondHub(t *testing.T) {
	h := newTestHub(t, nil)
	if _, err := lockDataDir(h.cfg.DataDir); err == nil {
		t.Fatal("expected the data dir to be locked")
	}
	if !dataDirLocked(h.cfg.DataDir) {
		t.Fatal("dataDirLocked should report true")
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[string]string{"/mail/inbox": "/mail/inbox", "//evil.com": "/", "https://evil.com": "/",
		"/\\evil": "/", "": "/", "/api/v1/x": "/", "relative": "/"} {
		if got := safeReturnTo(in); got != want {
			t.Errorf("safeReturnTo(%q) = %q, want %q", in, got, want)
		}
	}
	if normalizePairingCode("k7qf 2m9x") != "K7QF-2M9X" || normalizePairingCode("abc") != "" {
		t.Error("normalizePairingCode")
	}
	if !verifyPassword(mustHash(t, "hello world 123"), "hello world 123") || verifyPassword(mustHash(t, "a long password"), "another") {
		t.Error("password hashing")
	}
	l := newLimiter(2, time.Hour)
	var got []bool
	for i := 0; i < 4; i++ {
		got = append(got, l.allow("k"))
	}
	if !reflect.DeepEqual(got, []bool{true, true, false, false}) {
		t.Errorf("limiter burst: %v", got)
	}
	if defaultDeviceName("web", "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15") != "Safari on macOS" {
		t.Error("UA: safari")
	}
	if defaultDeviceName("web", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36 Edg/120.0") != "Edge on Windows" {
		t.Error("UA: edge")
	}
}

// ─── helpers ───

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func containsPrefix(list []string, prefix string) bool {
	for _, v := range list {
		if strings.HasPrefix(v, prefix) {
			return true
		}
	}
	return false
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func mustHash(t *testing.T, pw string) string {
	h, err := hashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func dialWS(t *testing.T, h *testHub, cookie string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hdr := http.Header{}
	if cookie != "" {
		hdr.Set("Cookie", cookie)
	}
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.ts.URL, "http")+"/api/v1/ws", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatalf("dial ws: %v (%v)", err, resp)
	}
	return c
}

func writeWS(t *testing.T, ctx context.Context, c *websocket.Conn, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("ws write: %v", err)
	}
}

func readWS(t *testing.T, ctx context.Context, c *websocket.Conn) map[string]any {
	t.Helper()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("ws json %s: %v", b, err)
	}
	return m
}

// readWSType skips messages until one of the given type arrives.
func readWSType(t *testing.T, ctx context.Context, c *websocket.Conn, typ string) map[string]any {
	t.Helper()
	for {
		m := readWS(t, ctx, c)
		if m["type"] == typ {
			return m
		}
	}
}

func TestRelayPush(t *testing.T) {
	type pushReq struct {
		auth string
		body struct {
			HubID    string         `json:"hubId"`
			Messages []relayMessage `json:"messages"`
		}
	}
	pushes := make(chan pushReq, 4)
	registrations := 0
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(200)
		case "/v1/register":
			registrations++
			json.NewEncoder(w).Encode(map[string]string{"hubId": "hub_1", "hubSecret": "relay-secret"})
		case "/v1/push":
			var pr pushReq
			pr.auth = r.Header.Get("Authorization")
			json.NewDecoder(r.Body).Decode(&pr.body)
			results := []relayResult{}
			for _, m := range pr.body.Messages {
				results = append(results, relayResult{Token: m.Token, OK: m.Token != "dead", Unregistered: m.Token == "dead"})
			}
			json.NewEncoder(w).Encode(map[string]any{"results": results})
			pushes <- pr
		}
	}))
	defer relay.Close()
	h := newTestHub(t, func(c *config.Config) { c.RelayURL = relay.URL })
	admin, setup := h.setupAdmin()
	phone, _ := h.login("ada@example.com", "ios")
	phone.call(204, "POST", "/api/v1/devices/current/push", map[string]any{"kind": "relay", "platform": "ios", "token": "dead"}, nil)

	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"notifyPreviewOnMobile": false}}, nil)
	badge := 3
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: "thr_5", MessageID: "msg_5",
		MessageIDHeader: "m5@example.com", From: core.Address{Name: "Grace", Email: "grace@example.com"}, Subject: "Private", Badge: &badge})
	var pr pushReq
	select {
	case pr = <-pushes:
	case <-time.After(5 * time.Second):
		t.Fatal("no relay push")
	}
	if pr.auth != "Bearer relay-secret" || pr.body.HubID != "hub_1" || len(pr.body.Messages) != 1 {
		t.Fatalf("relay request: %+v", pr)
	}
	m := pr.body.Messages[0]
	if m.Platform != "ios" || m.Payload.Type != "mail" || m.Payload.Title != "New mail" || m.Payload.Body != "" || m.Payload.ThreadID != "thr_5" || m.Priority != "high" ||
		m.Payload.MessageIDHeader != "m5@example.com" {
		t.Fatalf("relay message: %+v", m)
	}
	// One notification per message (a second one in the conversation doesn't replace it), and the badge.
	if m.CollapseKey != "msg_5" || m.Payload.Badge == nil || *m.Payload.Badge != 3 {
		t.Fatalf("collapse key %q, badge %v", m.CollapseKey, m.Payload.Badge)
	}
	// The relay reported the token as unregistered: the registration is removed.
	waitFor(t, "dead registration removal", func() bool {
		var n int
		h.st.R.QueryRow(`SELECT COUNT(*) FROM push_registrations`).Scan(&n)
		return n == 0
	})
	if registrations != 1 {
		t.Fatalf("registrations: %d", registrations)
	}
	if v, _ := h.st.GetKV(context.Background(), "secret:relay"); v == "" || strings.Contains(v, "relay-secret") {
		t.Fatalf("relay secret must be stored sealed: %q", v)
	}
	var st AdminStatus
	admin.call(200, "GET", "/api/v1/admin/status", nil, &st)
	if !st.Relay.Configured || !st.Relay.OK {
		t.Fatalf("relay status: %+v", st.Relay)
	}
	var info HubInfo
	admin.call(200, "GET", "/api/v1/info", nil, &info)
	if !contains(info.Capabilities, "relayPush") {
		t.Fatalf("capabilities: %v", info.Capabilities)
	}
}

// A Mac is pushed to through the relay as an APNs device, but only while
// Postern is quit: while it runs, its connection announces the mail.
func TestRelayPushMac(t *testing.T) {
	pushes := make(chan []relayMessage, 4)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(200)
		case "/v1/register":
			json.NewEncoder(w).Encode(map[string]string{"hubId": "hub_1", "hubSecret": "relay-secret"})
		case "/v1/push":
			var body struct{ Messages []relayMessage }
			json.NewDecoder(r.Body).Decode(&body)
			results := []relayResult{}
			for _, m := range body.Messages {
				results = append(results, relayResult{Token: m.Token, OK: true})
			}
			json.NewEncoder(w).Encode(map[string]any{"results": results})
			pushes <- body.Messages
		}
	}))
	defer relay.Close()
	h := newTestHub(t, func(c *config.Config) { c.RelayURL = relay.URL })
	_, setup := h.setupAdmin()
	mac, _ := h.login("ada@example.com", "desktop")
	mac.call(204, "POST", "/api/v1/devices/current/push", map[string]any{"kind": "relay", "platform": "macos", "token": "mac-token"}, nil)
	if r := mac.raw("POST", "/api/v1/devices/current/push", map[string]any{"kind": "relay", "platform": "windows", "token": "x"}, nil); r.StatusCode != 400 {
		t.Fatalf("unknown platform: %d", r.StatusCode)
	}
	notify := func(thread string) {
		h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: thread,
			From: core.Address{Email: "grace@example.com"}, Subject: "Hi"})
	}

	// Quit: the push goes out, as an APNs ("ios") device.
	notify("thr_1")
	select {
	case ms := <-pushes:
		if len(ms) != 1 || ms[0].Platform != "ios" || ms[0].Token != "mac-token" || ms[0].Payload.ThreadID != "thr_1" {
			t.Fatalf("relay messages: %+v", ms)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no relay push for the quit Mac")
	}

	// Running: the WebSocket gets it, the relay nothing.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws := dialWS(t, h, mac.cookieHeader())
	defer ws.CloseNow()
	readWSType(t, ctx, ws, "hello")
	notify("thr_2")
	readWSType(t, ctx, ws, "notification")
	select {
	case ms := <-pushes:
		t.Fatalf("pushed while the Mac app runs: %+v", ms)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestCollapseKey(t *testing.T) {
	mail := core.Notification{Kind: core.NotifyMail, ThreadID: "thr_1", MessageID: "msg_1"}
	if k := collapseKey(mail, toMailNotification(mail)); k != "msg_1" {
		t.Errorf("mail: %q", k)
	}
	snooze := core.Notification{ID: "ntf_1", Kind: core.NotifySnooze, ThreadID: "thr_1"}
	if k := collapseKey(snooze, toMailNotification(snooze)); k != "snooze:thr_1" {
		t.Errorf("snooze: %q", k)
	}
	summary := core.Notification{ID: "ntf_2", Kind: core.NotifyMail}
	if k := collapseKey(summary, toMailNotification(summary)); k != "ntf_2" {
		t.Errorf("summary: %q", k)
	}
}
