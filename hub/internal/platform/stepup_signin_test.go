package platform

import (
	"net/url"
	"testing"
)

// What a stolen session alone must not be able to do: make a way in that
// outlives it.
func TestStolenSessionCantMakeAnotherWayIn(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	phone, _ := h.login("ada@example.com", "ios")
	h.ageSessions()
	for name, c := range map[string]*client{"browser": admin, "phone": phone} {
		for _, path := range []string{"/api/v1/account/passkeys/register/begin", "/api/v1/account/totp/setup"} {
			if r := c.raw("POST", path, nil, nil); r.StatusCode != 403 {
				t.Errorf("%s %s without the password: %d %s", name, path, r.StatusCode, r.body)
			}
			if r := c.raw("POST", path, map[string]any{"password": "not it at all"}, nil); r.StatusCode != 403 {
				t.Errorf("%s %s with a wrong password: %d", name, path, r.StatusCode)
			}
		}
	}
	admin.call(200, "POST", "/api/v1/account/passkeys/register/begin", map[string]any{"password": testPassword}, nil)
	h.ageSessions()
	phone.call(200, "POST", "/api/v1/account/totp/setup", map[string]any{"password": testPassword}, nil)
}

// A browser's cookie value sent as a bearer token is no sign-in: an app would
// not be asked for the password when it approves a device.
func TestBrowserCookieIsNoBearerToken(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	u, _ := url.Parse(h.ts.URL)
	cookie := ""
	for _, c := range admin.hc.Jar.Cookies(u) {
		if c.Name == sessionCookie {
			cookie = c.Value
		}
	}
	if cookie == "" {
		t.Fatal("no session cookie")
	}
	b := h.client("web")
	b.token = cookie
	if r := b.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Errorf("as a bearer token: %d", r.StatusCode)
	}
	admin.call(200, "GET", "/api/v1/auth/session", nil, nil)
}

func TestWatchReadsMailOnly(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	phone, phoneAuth := h.login("ada@example.com", "ios")
	watch, _ := connectWatch(t, h, phone)
	var code PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &code)
	var claim PairingClaim
	h.client("ios").call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": code.Code, "client": "ios"}, &claim)
	for _, x := range [][2]string{
		{"POST", "/api/v1/pairing"}, {"POST", "/api/v1/pairing/claims/" + claim.ClaimID + "/approve"},
		{"POST", "/api/v1/account/passkeys/register/begin"}, {"POST", "/api/v1/account/totp/setup"}, {"PATCH", "/api/v1/account"},
		{"POST", "/api/v1/auth/app-code"}, {"DELETE", "/api/v1/devices/" + phoneAuth.Device.ID}, {"GET", "/api/v1/admin/users"},
		{"POST", "/api/v1/mailboxes"}, {"POST", "/api/v1/rules"}, {"PATCH", "/api/v1/settings"}, {"PUT", "/api/v1/ai/config"},
		{"PUT", "/api/v1/alerts/channels"}, {"POST", "/api/v1/identities"}, {"GET", "/api/v1/account/export"},
	} {
		if r := watch.raw(x[0], x[1], map[string]any{}, nil); r.StatusCode != 403 && r.StatusCode != 401 {
			t.Errorf("%s %s: %d %s", x[0], x[1], r.StatusCode, r.body)
		}
	}
	watch.call(200, "GET", "/api/v1/auth/session", nil, nil)
	watch.call(200, "GET", "/api/v1/settings", nil, nil)
	watch.call(204, "POST", "/api/v1/auth/logout", nil, nil)
}
