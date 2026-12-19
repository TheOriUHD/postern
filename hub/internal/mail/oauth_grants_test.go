package mail

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// grantOAuth is a token endpoint whose answers list chosen scopes.
type grantOAuth struct {
	*httptest.Server
	mu        sync.Mutex
	scope     string // "scope" of the next token answer ("" = none listed)
	lastScope string // scope the Hub asked the token endpoint for
	email     string
	refreshes int
}

func newGrantOAuth(t *testing.T, email string) *grantOAuth {
	f := &grantOAuth{email: email}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.lastScope = r.Form.Get("scope")
		if r.Form.Get("grant_type") == "refresh_token" {
			f.refreshes++
		}
		w.Header().Set("Content-Type", "application/json")
		out := map[string]any{"access_token": "at-1", "refresh_token": "rt-1", "expires_in": 3600, "token_type": "Bearer", "id_token": idToken(f.email)}
		if f.scope != "" {
			out["scope"] = f.scope
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"userPrincipalName": f.email})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *grantOAuth) set(scope string) {
	f.mu.Lock()
	f.scope = scope
	f.mu.Unlock()
}

func (f *grantOAuth) asked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastScope
}

// oauthRound starts a flow and completes its callback; it returns the
// authorization URL's query and the redirect.
func oauthRound(t *testing.T, e *testEnv, cb string, body map[string]any) (url.Values, string) {
	t.Helper()
	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, body)
	if resp.StatusCode != 200 {
		t.Fatalf("start %v: %d %s", body, resp.StatusCode, b)
	}
	var out struct{ AuthURL string }
	_ = json.Unmarshal(b, &out)
	u, _ := url.Parse(out.AuthURL)
	q := u.Query()
	resp, _ = e.do("GET", cb+"?state="+url.QueryEscape(q.Get("state"))+"&code=good", userA, nil)
	return q, resp.Header.Get("Location")
}

func TestGoogleCalendarGrant(t *testing.T) {
	e := newTestEnv(t, gmailAccount("user@gmail.com"))
	fo := newGrantOAuth(t, "user@gmail.com")
	e.s.oauthEP.Google = oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token"}
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "cid", "csecret"

	fo.set("https://mail.google.com/ openid email")
	_, loc := oauthRound(t, e, googleCallbackPath, map[string]any{"provider": "gmail"})
	id := strings.TrimPrefix(loc, "/settings/mailboxes?mailboxAdded=")
	m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, id)
	if err != nil {
		t.Fatalf("%s: %v", loc, err)
	}
	if api := m.api(); api.Calendar != "available" || api.MailSettings != "available" || len(m.Grants) != 0 {
		t.Fatalf("new mailbox: %+v %v", api, m.Grants)
	}

	if resp, _ := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]any{"provider": "gmail", "mailboxId": id, "grants": []string{"contacts"}}); resp.StatusCode != 400 {
		t.Errorf("unknown grant: %d", resp.StatusCode)
	}
	fo.set("https://mail.google.com/ openid email https://www.googleapis.com/auth/calendar.events")
	q, loc := oauthRound(t, e, googleCallbackPath, map[string]any{"provider": "gmail", "mailboxId": id, "grants": []string{"calendar"}})
	if !strings.Contains(q.Get("scope"), "https://www.googleapis.com/auth/calendar.events") || q.Get("include_granted_scopes") != "true" ||
		strings.Contains(q.Get("scope"), "gmail.settings") {
		t.Fatalf("auth params: %v", q)
	}
	if !strings.Contains(loc, "mailboxAdded="+id) {
		t.Fatalf("re-consent: %s", loc)
	}
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, id)
	if api := m.api(); api.Calendar != "connected" || api.MailSettings != "available" {
		t.Fatalf("after calendar grant: %+v", api)
	}
	if !e.s.HasMailboxGrant(e.ctx, userA, id, provider.GrantCalendar) || e.s.HasMailboxGrant(e.ctx, userA, id, provider.GrantMailSettings) {
		t.Error("HasMailboxGrant")
	}

	// Asking for mailbox settings keeps the calendar (asked for again).
	fo.set("https://mail.google.com/ https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/gmail.settings.basic")
	q, _ = oauthRound(t, e, googleCallbackPath, map[string]any{"provider": "gmail", "mailboxId": id, "grants": []string{"mailSettings"}})
	if !strings.Contains(q.Get("scope"), "calendar.events") || !strings.Contains(q.Get("scope"), "gmail.settings.basic") {
		t.Fatalf("scopes: %q", q.Get("scope"))
	}
	grants, possible, _ := e.s.MailboxGrants(e.ctx, userA, id)
	if !possible || strings.Join(grants, ",") != "calendar,mailSettings" {
		t.Fatalf("grants: %v %v", grants, possible)
	}
	// A reconnect whose token lost the calendar scope drops that grant.
	fo.set("https://mail.google.com/ https://www.googleapis.com/auth/gmail.settings.basic")
	oauthRound(t, e, googleCallbackPath, map[string]any{"provider": "gmail", "mailboxId": id})
	grants, _, _ = e.s.MailboxGrants(e.ctx, userA, id)
	if strings.Join(grants, ",") != "mailSettings" {
		t.Fatalf("grants after reconnect: %v", grants)
	}
}

func TestMicrosoftCalendarGrantScopes(t *testing.T) {
	e := newTestEnv(t, imapAccount("me@outlook.com"))
	fo := newGrantOAuth(t, "me@outlook.com")
	e.s.oauthEP.Microsoft = func(string) oauth2.Endpoint {
		return oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token", DeviceAuthURL: fo.URL + "/devicecode"}
	}
	e.s.oauthEP.GraphMeURL = fo.URL + "/me"
	e.d.Config.Microsoft.ClientID = "ms-client"

	_, loc := oauthRound(t, e, microsoftCallbackPath, map[string]any{"provider": "microsoft"})
	id := strings.TrimPrefix(loc, "/settings/mailboxes?mailboxAdded=")
	if strings.Contains(fo.asked(), "Calendars") {
		t.Fatalf("no grant asked, got %q", fo.asked())
	}
	// Graph lists short scope names.
	fo.set("Mail.ReadWrite Mail.Send User.Read Calendars.ReadWrite")
	q, _ := oauthRound(t, e, microsoftCallbackPath, map[string]any{"provider": "microsoft", "mailboxId": id, "grants": []string{"calendar"}})
	if s := q.Get("scope"); !strings.Contains(s, "https://graph.microsoft.com/Calendars.ReadWrite") || !strings.Contains(s, "IMAP.AccessAsUser.All") {
		t.Fatalf("consent scope %q", s)
	}
	if s := fo.asked(); !strings.Contains(s, "Calendars.ReadWrite") || strings.Contains(s, "IMAP") {
		t.Fatalf("redemption scope %q", s)
	}
	m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, id)
	if err != nil || m.api().Calendar != "connected" || m.api().MailSettings != "available" {
		t.Fatalf("mailbox %+v %v", m, err)
	}
	// The mailbox's token refresh asks for its granted extras too.
	creds, _ := e.s.loadCreds(e.ctx, userA, id)
	creds.OAuth.Expiry = time.Now().Add(-time.Hour)
	ts, err := e.s.tokenSource(e.ctx, m, creds.OAuth)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Token(); err != nil {
		t.Fatal(err)
	}
	if s := fo.asked(); !strings.Contains(s, "https://graph.microsoft.com/Calendars.ReadWrite") || !strings.Contains(s, "Mail.ReadWrite") {
		t.Fatalf("refresh scope %q", s)
	}
	// IMAP mailboxes have neither.
	if api := (&mailboxRow{Provider: "imap"}).api(); api.Calendar != "" || api.MailSettings != "" {
		t.Errorf("imap: %+v", api)
	}
}

func TestTokenGrants(t *testing.T) {
	tok := (&oauth2.Token{AccessToken: "x"}).WithExtra(map[string]any{"scope": "openid https://www.googleapis.com/auth/calendar.events"})
	if g := tokenGrants(provider.KindGmail, tok, []string{"mailSettings", "calendar", "calendar", "bogus"}); strings.Join(g, ",") != "calendar" {
		t.Errorf("google: %v", g)
	}
	none := &oauth2.Token{AccessToken: "x"} // no scope list: what was asked for counts
	if g := tokenGrants(provider.KindMicrosoft, none, []string{"calendar"}); strings.Join(g, ",") != "calendar" {
		t.Errorf("no list: %v", g)
	}
	if s := strings.Join(microsoftScopesFor([]string{"mailSettings"}), " "); !strings.HasSuffix(s, "https://graph.microsoft.com/MailboxSettings.ReadWrite") {
		t.Errorf("ms scopes: %s", s)
	}
	if g := grantsOfScopes(provider.KindMicrosoft, microsoftScopesFor([]string{"calendar"})); strings.Join(g, ",") != "calendar" {
		t.Errorf("grantsOfScopes: %v", g)
	}
}
