package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/hostedauth"
	"postern/hub/internal/provider"
	"postern/hub/internal/zakeys"
)

const hostedSecret = "test-secret-0123456789abcdefghijklmnopqrstuvwxyz"

// fakePlus stands in for the Postern+ service's internal endpoints.
type fakePlus struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls map[string][]string
}

func newFakePlus(t *testing.T) *fakePlus {
	f := &fakePlus{calls: map[string][]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostedauth.Bearer(r, hostedSecret) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls[r.URL.Path] = append(f.calls[r.URL.Path], string(b))
		f.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/delete-account") {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"deletesAt":"2027-01-18T00:00:00Z","manageUrl":"https://plus.example/delete"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePlus) got(path string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls[path]...)
}

func newHostedHub(t *testing.T, idp *fakeIdP, plus *fakePlus) *testHub {
	t.Cleanup(func() { provider.DialControl = nil })
	return newTestHub(t, func(c *config.Config) {
		c.Hosted = config.Hosted{Enabled: true, ID: "abcdefgh23", Secret: hostedSecret, PlusURL: "https://plus.example",
			InternalURL: plus.srv.URL, OAuthRedirectBase: "https://plus.example"}
		c.ZeroAccess, c.IndexLock = true, true
		c.OIDC.Issuer, c.OIDC.ClientID, c.OIDC.ClientSecret, c.OIDC.Name = idp.srv.URL, "hub", "s3cret", "Postern+"
	})
}

// service calls the Hub's /hosted/v1 API as the Postern+ service.
func service(h *testHub, method, path string, body any) resp {
	c := h.client("web")
	return c.raw(method, path, body, map[string]string{"Authorization": "Bearer " + hostedSecret, "X-MC-Client": ""})
}

func TestHostedMode(t *testing.T) {
	idp := newFakeIdP(t)
	plus := newFakePlus(t)
	h := newHostedHub(t, idp, plus)
	ctx := context.Background()

	// Info: hosted, no setup, no password sign-in.
	var info HubInfo
	h.client("web").call(200, "GET", "/api/v1/info", nil, &info)
	if !info.Hosted || info.PlusPortal != "https://plus.example" || info.SetupRequired || info.Auth.Password || info.Auth.OIDC == nil ||
		!contains(info.Capabilities, "plus") || contains(info.Capabilities, "invites") {
		t.Fatalf("info: %+v", info)
	}

	// The service API needs the secret.
	if r := h.client("web").raw("GET", "/hosted/v1/status", nil, map[string]string{"Authorization": "Bearer nope"}); r.StatusCode != 401 {
		t.Fatalf("status without the secret: %d", r.StatusCode)
	}

	// Create the owner (idempotent) and set the plan.
	var created struct{ ID string }
	r := service(h, "POST", "/hosted/v1/users", map[string]any{"email": "Owner@Example.com", "name": "Olive", "subject": "acc_owner"})
	if r.StatusCode != 201 {
		t.Fatalf("create user: %d %s", r.StatusCode, r.body)
	}
	r.decode(t, &created)
	var again struct{ ID string }
	service(h, "POST", "/hosted/v1/users", map[string]any{"email": "owner@example.com", "name": "Olive", "subject": "acc_owner"}).decode(t, &again)
	if again.ID != created.ID {
		t.Fatalf("retried create: %s vs %s", again.ID, created.ID)
	}
	if r := service(h, "PUT", "/hosted/v1/plan", HostedPlan{Plan: "plus", Status: "trial", TrialEndsAt: "2027-01-18T00:00:00Z",
		Limits: HostedLimits{Users: 1, Mailboxes: 2}, OwnerUserID: created.ID}); r.StatusCode != 200 {
		t.Fatalf("plan: %d %s", r.StatusCode, r.body)
	}
	if r := service(h, "POST", "/hosted/v1/users", map[string]any{"email": "kid@example.com", "name": "Kid", "subject": "acc_kid"}); r.StatusCode != 409 {
		t.Fatalf("a second person on a one-person plan: %d %s", r.StatusCode, r.body)
	}

	// The encryption password, made the way the portal makes it.
	const encPassword = "a long encryption password"
	prm := zakeys.Params{Salt: zakeys.Random(16), T: zakeys.MinT, M: zakeys.MinM, P: 1}
	keys := zakeys.Derive(encPassword, prm)
	k, rec, dek := zakeys.Random(32), zakeys.Random(32), zakeys.Random(32)
	setup := map[string]any{
		"authKey":          keys.AuthKey,
		"kdf":              KDF{Kdf: "argon2id", Salt: encB64(prm.Salt), T: int(prm.T), M: int(prm.M), P: int(prm.P)},
		"wrappedK":         encB64(zakeys.Seal(keys.PwKey, k, zakeys.AADAccountKey(created.ID))),
		"wrappedKRecovery": encB64(zakeys.Seal(rec, k, zakeys.AADAccountKeyRecovery(created.ID))),
		"recoveryAuth":     zakeys.RecoveryAuth(rec),
		"wrappedDek":       encB64(zakeys.Seal(k, dek, zakeys.AADDataKey(created.ID))),
		"kcv":              encB64(zakeys.KCV(dek)),
	}
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/encryption", setup); r.StatusCode != 200 {
		t.Fatalf("encryption setup: %d %s", r.StatusCode, r.body)
	}
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/encryption", setup); r.StatusCode != 409 {
		t.Fatalf("second setup: %d", r.StatusCode)
	}
	if !h.d.Vault.Locked(ctx, created.ID) {
		t.Fatal("the user must be locked after setup")
	}
	var enc hostedEncryption
	service(h, "GET", "/hosted/v1/users/"+created.ID+"/encryption", nil).decode(t, &enc)
	if !enc.Enabled || enc.UserID != created.ID || enc.WrappedDEK == "" {
		t.Fatalf("encryption state: %+v", enc)
	}

	// Export needs the key: locked → 423.
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/export", nil); r.StatusCode != http.StatusLocked {
		t.Fatalf("export while locked: %d %s", r.StatusCode, r.body)
	}

	// Unlock through a box sealed to the Hub's unlock key.
	var uk struct{ PublicKey string }
	service(h, "GET", "/hosted/v1/unlock-key", nil).decode(t, &uk)
	raw, _ := base64.StdEncoding.DecodeString(uk.PublicKey)
	pub, err := zakeys.ParsePublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	wrong, _ := zakeys.SealTo(pub, zakeys.Random(32), hostedauth.UnlockPurpose)
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/unlock", map[string]string{"sealedKey": encB64(wrong)}); r.StatusCode != 403 {
		t.Fatalf("unlock with a wrong key: %d %s", r.StatusCode, r.body)
	}
	box, _ := zakeys.SealTo(pub, dek, hostedauth.UnlockPurpose)
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/unlock", map[string]string{"sealedKey": encB64(box)}); r.StatusCode != 200 {
		t.Fatalf("unlock: %d %s", r.StatusCode, r.body)
	}
	if h.d.Vault.Locked(ctx, created.ID) {
		t.Fatal("still locked")
	}

	// Encrypted export: only the data key opens it.
	r = service(h, "POST", "/hosted/v1/users/"+created.ID+"/export", nil)
	if r.StatusCode != 200 {
		t.Fatalf("export: %d %s", r.StatusCode, r.body)
	}
	ek, _ := ExportKey(dek)
	plain, err := zakeys.Open(ek, r.body, "export:"+created.ID)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	var exp map[string]any
	if err := json.Unmarshal(plain, &exp); err != nil || exp["format"] != "mailclient-account-export" {
		t.Fatalf("export content: %v %s", err, plain[:min(200, len(plain))])
	}

	// Sign in through OIDC as the owner.
	b := h.client("web")
	r = idp.signIn(t, b, "/mail/inbox", map[string]any{"sub": "acc_owner", "email": "owner@example.com", "email_verified": true, "name": "Olive"})
	if r.StatusCode != http.StatusFound || r.Header.Get("Location") != "/mail/inbox" {
		t.Fatalf("oidc: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	// An identity the service didn't provision gets nothing.
	r = idp.signIn(t, h.client("web"), "/", map[string]any{"sub": "acc_stranger", "email": "x@example.com", "email_verified": true})
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") {
		t.Fatalf("stranger: %s", r.Header.Get("Location"))
	}

	var pi PlusInfo
	b.call(200, "GET", "/api/v1/plus", nil, &pi)
	if !pi.Hosted || pi.Role != "owner" || pi.Status != "trial" || pi.Plan != "plus" || pi.PortalURL != "https://plus.example" {
		t.Fatalf("plus info: %+v", pi)
	}

	// Routes the portal manages are closed.
	for _, rt := range [][2]string{{"POST", "/api/v1/auth/login"}, {"POST", "/api/v1/setup"}, {"GET", "/api/v1/admin/users"},
		{"POST", "/api/v1/account/password"}, {"POST", "/api/v1/account/totp/setup"}, {"DELETE", "/api/v1/account/encryption"}, {"DELETE", "/api/v1/account"}} {
		if r := b.raw(rt[0], rt[1], map[string]any{}, nil); r.StatusCode != 403 {
			t.Fatalf("%s %s: %d %s", rt[0], rt[1], r.StatusCode, r.body)
		}
	}

	// App sign-in from the portal: the redirect names the Hub.
	verifier := randomString(48)
	sum := sha256.Sum256([]byte(verifier))
	loc := b.appLoginRedirect(map[string]any{"redirectUri": "postern://plus-callback", "state": "st-1",
		"codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]), "codeChallengeMethod": "S256", "client": "ios", "deviceName": "iPhone"})
	u, _ := url.Parse(loc)
	if u.Scheme != "postern" || u.Query().Get("hub") != h.cfg.PublicURL || u.Query().Get("state") != "st-1" || u.Query().Get("code") == "" {
		t.Fatalf("app redirect: %s", loc)
	}

	// Read-only: changes wait, reading and the account still work.
	service(h, "PUT", "/hosted/v1/plan", HostedPlan{Plan: "plus", Status: "read_only", OwnerUserID: created.ID})
	if r := b.raw("POST", "/api/v1/mailboxes", map[string]any{}, nil); r.StatusCode != 403 || r.errCode(t) != CodeReadOnly {
		t.Fatalf("read-only write: %d %s", r.StatusCode, r.body)
	}
	if !h.d.Hosted.ReadOnly() {
		t.Fatal("policy should be read-only")
	}
	b.call(200, "GET", "/api/v1/plus", nil, &pi)
	if pi.Status != "read_only" {
		t.Fatalf("status: %s", pi.Status)
	}
	service(h, "PUT", "/hosted/v1/plan", HostedPlan{Plan: "plus", Status: "active", OwnerUserID: created.ID, Limits: HostedLimits{Mailboxes: 2}})
	if err := h.d.Hosted.AllowMailbox(ctx, 1); err != nil {
		t.Fatalf("mailbox 2 of 2: %v", err)
	}
	if err := h.d.Hosted.AllowMailbox(ctx, 2); err == nil {
		t.Fatal("mailbox 3 of 2 allowed")
	}

	// Status for the service.
	var st HostedStatus
	service(h, "GET", "/hosted/v1/status", nil).decode(t, &st)
	if !st.OK || st.Users != 1 || st.Plan.Status != "active" {
		t.Fatalf("status: %+v", st)
	}

	// Changing the encryption password needs the current one.
	keys2 := zakeys.Derive("another encryption password", prm)
	change := map[string]any{"currentAuthKey": "wrong-wrong-wrong-wrong-wrong-wrong-wrong-wrong", "authKey": keys2.AuthKey,
		"kdf": setup["kdf"], "wrappedK": encB64(zakeys.Seal(keys2.PwKey, k, zakeys.AADAccountKey(created.ID)))}
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/encryption/password", change); r.StatusCode != 403 {
		t.Fatalf("wrong current key: %d %s", r.StatusCode, r.body)
	}
	change["currentAuthKey"] = keys.AuthKey
	if r := service(h, "POST", "/hosted/v1/users/"+created.ID+"/encryption/password", change); r.StatusCode != 204 {
		t.Fatalf("change: %d %s", r.StatusCode, r.body)
	}

	// In-app deletion goes to the service (a fresh browser sign-in is the proof).
	b2 := h.client("web")
	idp.signIn(t, b2, "/", map[string]any{"sub": "acc_owner", "email": "owner@example.com", "email_verified": true})
	var del struct{ DeletesAt, ManageURL string }
	r = b2.call(202, "POST", "/api/v1/plus/delete-account", map[string]any{}, &del)
	if del.DeletesAt == "" || del.ManageURL == "" {
		t.Fatalf("delete-account: %s", r.body)
	}
	if calls := plus.got("/internal/v1/hubs/abcdefgh23/delete-account"); len(calls) != 1 || !strings.Contains(calls[0], created.ID) {
		t.Fatalf("service calls: %v", calls)
	}

	// Sign out everywhere, then delete the user.
	service(h, "POST", "/hosted/v1/users/"+created.ID+"/revoke-sessions", nil)
	if r := b2.raw("GET", "/api/v1/plus", nil, nil); r.StatusCode != 401 {
		t.Fatalf("session after revoke: %d", r.StatusCode)
	}
	if r := service(h, "DELETE", "/hosted/v1/users/"+created.ID, nil); r.StatusCode != 204 {
		t.Fatalf("delete user: %d %s", r.StatusCode, r.body)
	}
}

func TestHostedOAuthState(t *testing.T) {
	s := hostedauth.OAuthState("abcdefgh23", hostedSecret)
	id, ok := hostedauth.HubFromOAuthState(s)
	if !ok || id != "abcdefgh23" || !hostedauth.VerifyOAuthState(s, hostedSecret) || hostedauth.VerifyOAuthState(s, "other") {
		t.Fatalf("state %q", s)
	}
	if hostedauth.VerifyOAuthState(strings.Replace(s, "abcdefgh23", "zzzzzzzz22", 1), hostedSecret) {
		t.Fatal("state for another Hub verified")
	}
}

func TestSelfHostedHasNoPlus(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	if r := admin.raw("GET", "/api/v1/plus", nil, nil); r.StatusCode != 404 {
		t.Fatalf("/api/v1/plus on a self-hosted Hub: %d", r.StatusCode)
	}
	if r := admin.raw("GET", "/hosted/v1/status", nil, map[string]string{"Authorization": "Bearer " + hostedSecret}); r.StatusCode == 200 && strings.Contains(string(r.body), "plan") {
		t.Fatalf("/hosted/v1 on a self-hosted Hub: %s", r.body)
	}
}

func TestHostedMailDialGuard(t *testing.T) {
	idp := newFakeIdP(t)
	plus := newFakePlus(t)
	newHostedHub(t, idp, plus)
	if provider.DialControl == nil {
		t.Fatal("a hosted Hub has no dial guard")
	}
	for addr, blocked := range map[string]bool{
		"127.0.0.1:993": true, "[::1]:993": true, "10.0.0.5:993": true, "192.168.1.2:587": true,
		"169.254.169.254:80": true, "100.100.1.1:993": true, "0.0.0.0:25": true,
		"142.250.0.1:993": false, "[2a00:1450::1]:993": false,
	} {
		err := provider.DialControl("tcp", addr, nil)
		if (err != nil) != blocked {
			t.Errorf("%s: %v, want blocked=%v", addr, err, blocked)
		}
	}
}
