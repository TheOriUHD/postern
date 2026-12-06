package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/store"
)

const companionsPath = "/api/v1/devices/current/companions"

// connectWatch creates a watch companion from the phone and returns a client using its token.
func connectWatch(t *testing.T, h *testHub, phone *client) (*client, AuthResult) {
	t.Helper()
	var res AuthResult
	phone.call(201, "POST", companionsPath, map[string]any{"client": "watchos", "deviceName": "Apple Watch"}, &res)
	w := h.client("watchos")
	w.token = res.Token
	return w, res
}

func TestCompanionCreate(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	phone, phoneAuth := h.login("ada@example.com", "ios")

	// Only an app session may ask: no session, a browser session, a watch for an Android phone.
	if r := h.client("ios").raw("POST", companionsPath, map[string]any{"client": "watchos"}, nil); r.StatusCode != 401 {
		t.Fatalf("anonymous: %d %s", r.StatusCode, r.body)
	}
	if r := admin.raw("POST", companionsPath, map[string]any{"client": "watchos"}, nil); r.StatusCode != 403 {
		t.Fatalf("browser session: %d %s", r.StatusCode, r.body)
	}
	android, _ := h.login("ada@example.com", "android")
	if r := android.raw("POST", companionsPath, map[string]any{"client": "watchos"}, nil); r.StatusCode != 400 {
		t.Fatalf("watch through android: %d %s", r.StatusCode, r.body)
	}
	if r := phone.raw("POST", companionsPath, map[string]any{"client": "ios"}, nil); r.StatusCode != 400 {
		t.Fatalf("non-companion kind: %d %s", r.StatusCode, r.body)
	}

	// Other devices hear nothing about it: no pairing.request, no prompt.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws := dialWS(t, h, admin.cookieHeader())
	defer ws.CloseNow()
	readWSType(t, ctx, ws, "hello")

	watch, res := connectWatch(t, h, phone)
	if res.Token == "" || res.Device.Client != "watchos" || res.Device.Name != "Apple Watch" || res.Device.Platform != "watchOS" ||
		res.Device.ParentID != phoneAuth.Device.ID || res.User.Email != "ada@example.com" {
		t.Fatalf("companion: %+v", res)
	}
	watch.call(200, "GET", "/api/v1/auth/session", nil, nil)

	quiet, stop := context.WithTimeout(ctx, 700*time.Millisecond)
	defer stop()
	for {
		_, b, err := ws.Read(quiet)
		if err != nil {
			break // nothing more within the window
		}
		if strings.Contains(string(b), `"pairing.request"`) {
			t.Fatalf("companion announced to other devices: %s", b)
		}
	}

	// Never trusted for the credentials vault, no credential proof.
	if h.sessionTrusted(res.Token) {
		t.Fatal("companion session is trusted")
	}
	var authAt *string
	if err := h.st.R.QueryRow(`SELECT auth_at FROM sessions WHERE device_id = ?`, res.Device.ID).Scan(&authAt); err != nil || authAt != nil {
		t.Fatalf("companion auth_at: %v %v", authAt, err)
	}

	// A watch can't add watches.
	if r := watch.raw("POST", companionsPath, map[string]any{"client": "watchos"}, nil); r.StatusCode != 403 {
		t.Fatalf("companion of a companion: %d %s", r.StatusCode, r.body)
	}

	// The device list shows it with its phone; the security log says who connected it.
	var list struct{ Devices []Device }
	admin.call(200, "GET", "/api/v1/devices", nil, &list)
	found := false
	for _, d := range list.Devices {
		if d.ID == res.Device.ID {
			found = d.ParentID == phoneAuth.Device.ID && d.Client == "watchos"
		}
	}
	if !found {
		t.Fatalf("device list: %+v", list.Devices)
	}
	var ev struct{ Events []SecurityEvent }
	admin.call(200, "GET", "/api/v1/account/security-events", nil, &ev)
	if len(ev.Events) == 0 || ev.Events[0].Kind != "device_paired" || ev.Events[0].DeviceName != "Apple Watch" ||
		ev.Events[0].Detail != "Apple Watch connected by "+phoneAuth.Device.Name {
		t.Fatalf("security event: %+v", ev.Events)
	}
}

func TestCompanionEndsWithParent(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()

	// Revoked from another device.
	phone, phoneAuth := h.login("ada@example.com", "ios")
	watch, res := connectWatch(t, h, phone)
	admin.call(204, "DELETE", "/api/v1/devices/"+phoneAuth.Device.ID, nil, nil)
	if r := watch.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("watch after its phone was revoked: %d", r.StatusCode)
	}
	if n := h.countDevices(res.Device.ID); n != 0 {
		t.Fatal("watch device left behind")
	}

	// The phone signs out.
	phone, _ = h.login("ada@example.com", "ios")
	watch, res = connectWatch(t, h, phone)
	phone.call(204, "POST", "/api/v1/auth/logout", nil, nil)
	if r := watch.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("watch after its phone signed out: %d", r.StatusCode)
	}
	if n := h.countDevices(res.Device.ID); n != 0 {
		t.Fatal("watch device left behind after logout")
	}

	// The phone's session expires: the watch stops at once, and the cleanup removes it.
	phone, phoneAuth = h.login("ada@example.com", "ios")
	watch, res = connectWatch(t, h, phone)
	if err := h.st.Tx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET expires_at = ? WHERE device_id = ?`, store.FormatTime(time.Now().Add(-time.Minute)), phoneAuth.Device.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := watch.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("watch after its phone's session expired: %d", r.StatusCode)
	}
	h.p.cleanup(context.Background())
	if h.countDevices(res.Device.ID) != 0 || h.countDevices(phoneAuth.Device.ID) != 0 {
		t.Fatal("cleanup kept the expired phone or its watch")
	}

	// A password change on the phone keeps the phone's own watch.
	phone, _ = h.login("ada@example.com", "ios")
	watch, _ = connectWatch(t, h, phone)
	phone.call(204, "POST", "/api/v1/account/password", map[string]any{"currentPassword": testPassword, "newPassword": testPassword + "!"}, nil)
	watch.call(200, "GET", "/api/v1/auth/session", nil, nil)
	if r := admin.raw("GET", "/api/v1/auth/session", nil, nil); r.StatusCode != 401 {
		t.Fatalf("other devices stay signed in after a password change: %d", r.StatusCode)
	}
}

func TestCompanionRateLimit(t *testing.T) {
	saved := limitCompanion
	limitCompanion = limitSpec{2, time.Hour}
	t.Cleanup(func() { limitCompanion = saved })
	h := newTestHub(t, nil)
	h.setupAdmin()
	phone, _ := h.login("ada@example.com", "ios")
	connectWatch(t, h, phone)
	connectWatch(t, h, phone)
	r := phone.raw("POST", companionsPath, map[string]any{"client": "watchos"}, nil)
	if r.StatusCode != 429 || r.Header.Get("Retry-After") == "" {
		t.Fatalf("third companion within the limit: %d %s", r.StatusCode, r.body)
	}
}

func (h *testHub) countDevices(id string) int {
	h.t.Helper()
	var n int
	if err := h.st.R.QueryRow(`SELECT COUNT(*) FROM devices WHERE id = ?`, id).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}
