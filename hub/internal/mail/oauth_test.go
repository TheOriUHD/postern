package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

type fakeOAuth struct {
	*httptest.Server
	tokenCalls   atomic.Int32
	pending      atomic.Int32 // device flow: number of authorization_pending answers left
	lastVerifier atomic.Value
	lastScope    atomic.Value
	email        string
}

func idToken(email string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(`{"email":"`+email+`","email_verified":true}`)) + ".sig"
}

func newFakeOAuth(t *testing.T, email string) *fakeOAuth {
	f := &fakeOAuth{email: email}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.tokenCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") == "nomail" {
				// The person unticked the mail permission on Google's consent page.
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-x", "refresh_token": "rt-x", "expires_in": 3600,
					"token_type": "Bearer", "id_token": idToken(f.email), "scope": "openid https://www.googleapis.com/auth/userinfo.email"})
				return
			}
			if r.Form.Get("code") != "good" || r.Form.Get("code_verifier") == "" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			f.lastVerifier.Store(r.Form.Get("code_verifier"))
			f.lastScope.Store(r.Form.Get("scope"))
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-1", "refresh_token": "rt-1", "expires_in": 3600,
				"token_type": "Bearer", "id_token": idToken(f.email)})
		case "refresh_token":
			f.lastScope.Store(r.Form.Get("scope"))
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-refreshed", "expires_in": 3600, "token_type": "Bearer"})
		case "urn:ietf:params:oauth:grant-type:device_code":
			if f.pending.Add(-1) >= 0 {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ms-at", "refresh_token": "ms-rt", "expires_in": 3600, "token_type": "Bearer"})
		default:
			w.WriteHeader(400)
		}
	})
	mux.HandleFunc("/devicecode", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dc", "user_code": "ABCD-EFGH",
			"verification_uri": "https://microsoft.com/devicelogin", "expires_in": 60, "interval": 1})
	})
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Authorization"); a != "Bearer ms-at" && a != "Bearer at-1" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"mail": nil, "userPrincipalName": "Me@Outlook.com"})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func TestGoogleOAuthFlow(t *testing.T) {
	acct := gmailAccount("user@gmail.com")
	e := newTestEnv(t, acct)
	fo := newFakeOAuth(t, "user@gmail.com")
	e.s.oauthEP.Google = oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token"}
	e.s.oauthEP.GmailProfileURL = fo.URL + "/profile"

	// Not configured yet.
	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "gmail"})
	if resp.StatusCode != 400 || !strings.Contains(string(b), "not_configured") {
		t.Fatalf("unconfigured: %d %s", resp.StatusCode, b)
	}
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "cid", "csecret"

	start := func() url.Values {
		resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "gmail", "returnTo": "/settings/mailboxes", "loginHint": "user@gmail.com"})
		if resp.StatusCode != 200 {
			t.Fatalf("start: %d %s", resp.StatusCode, b)
		}
		var out struct{ AuthURL string }
		_ = json.Unmarshal(b, &out)
		u, err := url.Parse(out.AuthURL)
		if err != nil || !strings.HasPrefix(out.AuthURL, fo.URL+"/auth") {
			t.Fatalf("authUrl %s", out.AuthURL)
		}
		return u.Query()
	}
	q := start()
	for k, want := range map[string]string{"access_type": "offline", "prompt": "consent", "code_challenge_method": "S256",
		"client_id": "cid", "redirect_uri": e.http.URL + googleCallbackPath, "login_hint": "user@gmail.com"} {
		if q.Get(k) != want {
			t.Fatalf("%s = %q want %q", k, q.Get(k), want)
		}
	}
	if !strings.Contains(q.Get("scope"), "https://mail.google.com/") || q.Get("state") == "" || q.Get("code_challenge") == "" {
		t.Fatalf("auth params %v", q)
	}
	callback := func(user string, state, code string) *http.Response {
		resp, _ := e.do("GET", googleCallbackPath+"?state="+url.QueryEscape(state)+"&code="+code, user, nil)
		return resp
	}
	// Another user can't complete someone else's flow.
	resp = callback(userB, q.Get("state"), "good")
	if resp.StatusCode != 302 || !strings.Contains(resp.Header.Get("Location"), "mailboxError=") {
		t.Fatalf("cross-user callback: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	// A consumed state can't be replayed.
	if resp = callback(userA, q.Get("state"), "good"); !strings.Contains(resp.Header.Get("Location"), "mailboxError=") {
		t.Fatal("replayed state accepted")
	}
	// Mail access unticked at Google: say so, instead of a refused IMAP sign-in.
	q = start()
	resp = callback(userA, q.Get("state"), "nomail")
	if l := resp.Header.Get("Location"); !strings.Contains(l, "mailboxError=Google+didn%27t+give+Postern+access+to+your+mail") {
		t.Fatalf("no mail scope: %s", l)
	}
	q = start()
	resp = callback(userA, q.Get("state"), "good")
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 302 || !strings.HasPrefix(loc, "/settings/mailboxes?mailboxAdded=mbx_") {
		t.Fatalf("callback: %d %s", resp.StatusCode, loc)
	}
	if v, _ := fo.lastVerifier.Load().(string); v == "" {
		t.Fatal("PKCE verifier not sent")
	}
	id := strings.TrimPrefix(loc, "/settings/mailboxes?mailboxAdded=")
	m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, id)
	if err != nil || m.Provider != "gmail" || m.Email != "user@gmail.com" || m.ProviderLabel != "Gmail" {
		t.Fatalf("mailbox %+v %v", m, err)
	}
	creds, _ := e.s.loadCreds(e.ctx, userA, id)
	if creds.OAuth == nil || creds.OAuth.RefreshToken != "rt-1" {
		t.Fatalf("creds %+v", creds)
	}
	// Re-auth of the same account updates the existing mailbox.
	q = start()
	resp = callback(userA, q.Get("state"), "good")
	if !strings.Contains(resp.Header.Get("Location"), "mailboxAdded="+id) {
		t.Fatalf("re-auth: %s", resp.Header.Get("Location"))
	}
	// Expired flows are refused; open redirects are neutralised.
	resp, b = e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "gmail", "returnTo": "//evil.example/x"})
	var out struct{ AuthURL string }
	_ = json.Unmarshal(b, &out)
	u, _ := url.Parse(out.AuthURL)
	e.clock.advance(11 * time.Minute)
	resp = callback(userA, u.Query().Get("state"), "good")
	if l := resp.Header.Get("Location"); !strings.HasPrefix(l, "/settings/mailboxes?mailboxError=") {
		t.Fatalf("expired/open redirect: %s", l)
	}

	// Refreshed tokens are re-sealed.
	creds.OAuth.Expiry = time.Now().Add(-time.Hour)
	ts, err := e.s.tokenSource(e.ctx, m, creds.OAuth)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.Token()
	if err != nil || tok.AccessToken != "at-refreshed" {
		t.Fatalf("refresh: %+v %v", tok, err)
	}
	creds2, _ := e.s.loadCreds(e.ctx, userA, id)
	if creds2.OAuth.AccessToken != "at-refreshed" || creds2.OAuth.RefreshToken != "rt-1" {
		t.Fatalf("refreshed token not persisted: %+v", creds2.OAuth)
	}
}

func TestMicrosoftDeviceFlow(t *testing.T) {
	acct := imapAccount("me@outlook.com")
	e := newTestEnv(t, acct)
	fo := newFakeOAuth(t, "")
	fo.pending.Store(1)
	e.s.oauthEP.Microsoft = func(tenant string) oauth2.Endpoint {
		return oauth2.Endpoint{DeviceAuthURL: fo.URL + "/devicecode", TokenURL: fo.URL + "/token"}
	}
	e.s.oauthEP.GraphMeURL = fo.URL + "/me"
	if resp, _ := e.do("POST", "/api/v1/mailboxes/oauth/device/start", userA, map[string]string{"provider": "microsoft"}); resp.StatusCode != 400 {
		t.Fatal("unconfigured device flow")
	}
	e.d.Config.Microsoft.ClientID = "ms-client"
	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/device/start", userA, map[string]string{"provider": "microsoft"})
	var start DeviceFlowStart
	if resp.StatusCode != 200 || json.Unmarshal(b, &start) != nil || start.UserCode != "ABCD-EFGH" || start.Interval != 1 {
		t.Fatalf("device start: %d %s", resp.StatusCode, b)
	}
	if code := e.getJSON("/api/v1/mailboxes/oauth/device/"+start.FlowID, userB, nil); code != 404 {
		t.Fatal("other user sees the flow")
	}
	var st DeviceFlowStatus
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		e.getJSON("/api/v1/mailboxes/oauth/device/"+start.FlowID, userA, &st)
		if st.Status != "pending" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st.Status != "complete" || st.Mailbox == nil || st.Mailbox.Email != "me@outlook.com" || st.Mailbox.Provider != "microsoft" || st.Mailbox.ProviderLabel != "Outlook" {
		t.Fatalf("device status: %+v", st)
	}
	creds, _ := e.s.loadCreds(context.Background(), userA, st.Mailbox.ID)
	if creds.OAuth == nil || creds.OAuth.RefreshToken != "ms-rt" {
		t.Fatalf("creds %+v", creds)
	}
}

func TestMicrosoftRedirectFlow(t *testing.T) {
	acct := imapAccount("me@outlook.com")
	e := newTestEnv(t, acct)
	fo := newFakeOAuth(t, "")
	e.s.oauthEP.Microsoft = func(tenant string) oauth2.Endpoint {
		return oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token", DeviceAuthURL: fo.URL + "/devicecode"}
	}
	e.s.oauthEP.GraphMeURL = fo.URL + "/me"
	if resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "microsoft"}); resp.StatusCode != 400 || !strings.Contains(string(b), "not_configured") {
		t.Fatalf("unconfigured: %d %s", resp.StatusCode, b)
	}
	e.d.Config.Microsoft.ClientID = "ms-client"

	// Discovery offers the browser sign-in first, the code as fallback.
	e.s.discover = func(ctx context.Context, email string) (provider.DiscoverResult, error) {
		return provider.DiscoverResult{Email: email, Kind: provider.KindMicrosoft, Label: "Outlook",
			AuthMethods: []provider.AuthMethod{provider.AuthOAuthDevice}}, nil
	}
	var dr DiscoverResult
	if resp, b := e.do("POST", "/api/v1/mailboxes/discover", userA, map[string]string{"email": "me@outlook.com"}); resp.StatusCode != 200 || json.Unmarshal(b, &dr) != nil {
		t.Fatalf("discover: %d %s", resp.StatusCode, b)
	}
	if len(dr.AuthMethods) < 2 || dr.AuthMethods[0] != "oauth" || dr.AuthMethods[1] != "oauth_device" {
		t.Fatalf("auth methods %v", dr.AuthMethods)
	}

	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "microsoft", "loginHint": "me@outlook.com"})
	var out struct{ AuthURL string }
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil {
		t.Fatalf("start: %d %s", resp.StatusCode, b)
	}
	u, _ := url.Parse(out.AuthURL)
	q := u.Query()
	if q.Get("redirect_uri") != e.http.URL+microsoftCallbackPath || q.Get("client_id") != "ms-client" || q.Get("code_challenge_method") != "S256" ||
		!strings.Contains(q.Get("scope"), "IMAP.AccessAsUser.All") || !strings.Contains(q.Get("scope"), "Mail.ReadWrite") {
		t.Fatalf("auth params %v", q)
	}
	// A Google callback can't finish a Microsoft flow.
	if resp, _ := e.do("GET", googleCallbackPath+"?state="+url.QueryEscape(q.Get("state"))+"&code=good", userA, nil); !strings.Contains(resp.Header.Get("Location"), "mailboxError=") {
		t.Fatal("cross-provider callback accepted")
	}
	_, b = e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "microsoft"})
	_ = json.Unmarshal(b, &out)
	u, _ = url.Parse(out.AuthURL)
	resp, _ = e.do("GET", microsoftCallbackPath+"?state="+url.QueryEscape(u.Query().Get("state"))+"&code=good", userA, nil)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 302 || !strings.HasPrefix(loc, "/settings/mailboxes?mailboxAdded=mbx_") {
		t.Fatalf("callback: %d %s", resp.StatusCode, loc)
	}
	if sc, _ := fo.lastScope.Load().(string); strings.Contains(sc, "IMAP") || !strings.Contains(sc, "graph.microsoft.com/Mail.ReadWrite") {
		t.Fatalf("redemption scope %q", sc)
	}
	m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, strings.TrimPrefix(loc, "/settings/mailboxes?mailboxAdded="))
	if err != nil || m.Provider != "microsoft" || m.Email != "me@outlook.com" {
		t.Fatalf("mailbox %+v %v", m, err)
	}
	// Errors from Microsoft come back to the app with the description.
	_, b = e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]string{"provider": "microsoft"})
	_ = json.Unmarshal(b, &out)
	u, _ = url.Parse(out.AuthURL)
	resp, _ = e.do("GET", microsoftCallbackPath+"?state="+url.QueryEscape(u.Query().Get("state"))+"&error=invalid_request&error_description=AADSTS50011", userA, nil)
	if l := resp.Header.Get("Location"); !strings.Contains(l, "mailboxError=") || !strings.Contains(l, "AADSTS50011") {
		t.Fatalf("error callback: %s", l)
	}
}

func TestReturnToAndRedirectChecks(t *testing.T) {
	for in, want := range map[string]string{"": defaultReturnTo, "/mail/inbox": "/mail/inbox", "//evil": defaultReturnTo,
		"https://evil": defaultReturnTo, "/\\evil": defaultReturnTo, "/api/v1/x": defaultReturnTo} {
		if got := cleanReturnTo(in); got != want {
			t.Errorf("cleanReturnTo(%q) = %q", in, got)
		}
	}
	for base, ok := range map[string]bool{"https://hub.example": true, "http://localhost:8080": true, "http://127.0.0.1:1": true,
		"http://hub.lan": false, "http://192.168.1.5": false} {
		if redirectOK(base) != ok {
			t.Errorf("redirectOK(%s)", base)
		}
	}
}
