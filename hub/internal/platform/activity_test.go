package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/core"
)

func TestWebActivity(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	ctx := context.Background()
	var _ core.ActivityReader = h.p
	last := func(userID string) time.Time {
		t.Helper()
		v, err := h.p.LastWebActivity(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !last(setup.User.ID).IsZero() {
		t.Fatal("setup is not web app use")
	}

	// A desktop/mobile sign-in through the browser (app-login) uses a cookie
	// session for auth endpoints only: not web app use.
	web, _ := h.login("ada@example.com", "web")
	web.call(200, "GET", "/api/v1/auth/session", nil, nil)
	web.call(200, "GET", "/api/v1/info", nil, nil)
	web.call(200, "GET", "/api/v1/settings", nil, nil)
	verifier := strings.Repeat("v3rifier-", 6)
	sum := sha256.Sum256([]byte(verifier))
	web.call(200, "POST", "/api/v1/auth/app-code", map[string]any{"redirectUri": "postern://auth", "state": "s",
		"codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]), "codeChallengeMethod": "S256", "client": "ios", "deviceName": "Phone"}, nil)
	web.call(204, "POST", "/api/v1/auth/logout", nil, nil)
	if !last(setup.User.ID).IsZero() {
		t.Fatal("app-login flow counted as web app use")
	}

	// Phone and desktop apps (their own bearer tokens) never count.
	member, mres := h.createMember(admin, "kid@example.com", "ios")
	member.call(200, "GET", "/api/v1/sync/bootstrap", nil, nil)
	if !last(mres.User.ID).IsZero() {
		t.Fatal("bearer session counted as web app use")
	}
	// Their watch does: it reads its mail from the Hub.
	watch, _ := connectWatch(t, h, member)
	if !last(mres.User.ID).IsZero() {
		t.Fatal("connecting a watch counted before it read mail")
	}
	watch.call(200, "GET", "/api/v1/sync/bootstrap", nil, nil)
	if last(mres.User.ID).IsZero() {
		t.Fatal("watch use not recorded")
	}

	// The web app's bootstrap does.
	before := time.Now().Add(-time.Second)
	admin.call(200, "GET", "/api/v1/sync/bootstrap", nil, nil)
	got := last(setup.User.ID)
	if got.Before(before) {
		t.Fatalf("bootstrap not recorded: %v", got)
	}
	// Persisted (read back after a restart).
	waitFor(t, "persisted web activity", func() bool {
		var v string
		_ = h.st.R.QueryRow(`SELECT last_web_at FROM user_web_activity WHERE user_id = ?`, setup.User.ID).Scan(&v)
		return v != ""
	})
	h.p.activityMu.Lock()
	h.p.webSeen, h.p.webPersisted = map[string]time.Time{}, map[string]time.Time{}
	h.p.activityMu.Unlock()
	if v := last(setup.User.ID); v.Sub(got).Abs() > time.Second {
		t.Fatalf("after restart: %v vs %v", v, got)
	}

	for path, want := range map[string]bool{"/api/v1/sync/changes": true, "/api/v1/threads": true, "/api/v1/threads/thr_1": true,
		"/api/v1/ws": true, "/api/v1/counts": true, "/api/v1/auth/session": false, "/api/v1/info": false, "/api/v1/settings": false,
		"/api/v1/threadsx": false, "/": false, "/api/v1/auth/app-code": false} {
		if isWebAppUse(path) != want {
			t.Errorf("isWebAppUse(%q) = %v", path, !want)
		}
	}
}

func TestHubMailCopySettingAndVaultEvent(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	var s Settings
	admin.call(200, "GET", "/api/v1/settings", nil, &s)
	if s.Account.HubMailCopy != "auto" {
		t.Fatalf("default hubMailCopy %q", s.Account.HubMailCopy)
	}
	if r := admin.raw("PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"hubMailCopy": "never"}}, nil); r.StatusCode != 400 {
		t.Fatalf("invalid hubMailCopy: %d", r.StatusCode)
	}
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"hubMailCopy": "always"}}, &s)
	var v string
	if _, err := h.p.AccountSetting(context.Background(), setup.User.ID, "hubMailCopy", &v); err != nil || v != "always" || s.Account.HubMailCopy != "always" {
		t.Fatalf("hubMailCopy %q %v", v, err)
	}

	h.p.RecordSecurityEvent(context.Background(), nil, setup.User.ID, "vault_access", "2 mailboxes")
	events, err := listEvents(context.Background(), h.st.R, setup.User.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		found = found || e.Kind == "vault_access" && e.Detail == "2 mailboxes"
	}
	if !found {
		t.Fatalf("vault_access event not recorded: %+v", events)
	}
}

// Direct-mode apps resolve a tapped push by Message-ID (their thread IDs
// differ from the Hub's), so the header is sent even without previews.
func TestPushPayloadsCarryMessageIDHeader(t *testing.T) {
	n := core.Notification{Kind: core.NotifyMail, ThreadID: "thr_1", MessageIDHeader: "abc@x",
		From: core.Address{Name: "Grace", Email: "g@x"}, Subject: "Secret"}
	mn := toMailNotification(n)
	if mn.MessageIDHeader != "abc@x" {
		t.Fatalf("MailNotification %+v", mn)
	}
	for _, preview := range []bool{false, true} {
		pl := mobilePayload(n, mn, preview)
		if pl.MessageIDHeader != "abc@x" || pl.ThreadID != "thr_1" {
			t.Fatalf("preview=%v: %+v", preview, pl)
		}
		if !preview && (pl.Body != "" || strings.Contains(pl.Title, "Grace")) {
			t.Fatalf("no preview leaks: %+v", pl)
		}
	}
}

func TestTimeZoneSetting(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	var s Settings
	admin.call(200, "GET", "/api/v1/settings", nil, &s)
	if s.Account.TimeZone != "" {
		t.Fatalf("default timeZone %q", s.Account.TimeZone)
	}
	for _, bad := range []any{"Mars/Olympus", "Local", 3} {
		if r := admin.raw("PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"timeZone": bad}}, nil); r.StatusCode != 400 {
			t.Fatalf("invalid timeZone %v: %d", bad, r.StatusCode)
		}
	}
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"timeZone": "Europe/Berlin"}}, &s)
	var v string
	if _, err := h.p.AccountSetting(context.Background(), setup.User.ID, "timeZone", &v); err != nil || v != "Europe/Berlin" || s.Account.TimeZone != "Europe/Berlin" {
		t.Fatalf("timeZone %q %v", v, err)
	}
}
