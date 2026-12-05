package mail

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
)

// TestMicrosoftIMAPDoorbellCredentials: the device-code request asks for the
// IMAP scope too, the stored token stays a Graph token, Microsoft adapters
// get Creds.IMAPOAuth, which refreshes with the IMAP scope and persists a
// rotated refresh token without touching the stored Graph access token.
func TestMicrosoftIMAPDoorbellCredentials(t *testing.T) {
	acct := imapAccount("me@outlook.com")
	e := newTestEnv(t, acct)

	var mu sync.Mutex
	forms := map[string][]string{} // grant/endpoint → scopes requested
	var refreshTokens []string
	mux := http.NewServeMux()
	mux.HandleFunc("/devicecode", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		forms["devicecode"] = append(forms["devicecode"], r.PostForm.Get("scope"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dc", "user_code": "ABCD", "verification_uri": "https://microsoft.com/devicelogin",
			"expires_in": 60, "interval": 1})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g := r.PostForm.Get("grant_type")
		mu.Lock()
		forms[g] = append(forms[g], r.PostForm.Get("scope"))
		if g == "refresh_token" {
			refreshTokens = append(refreshTokens, r.PostForm.Get("refresh_token"))
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case g == "urn:ietf:params:oauth:grant-type:device_code":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "graph-at", "refresh_token": "rt-1", "expires_in": 3600, "token_type": "Bearer"})
		case g == "refresh_token" && strings.Contains(r.PostForm.Get("scope"), microsoft.IMAPScope):
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "imap-at", "refresh_token": "rt-2", "expires_in": 3600, "token_type": "Bearer"})
		default:
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_request"}`))
		}
	})
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"userPrincipalName": "me@outlook.com"})
	})
	fo := httptest.NewServer(mux)
	t.Cleanup(fo.Close)
	e.s.oauthEP.Microsoft = func(string) oauth2.Endpoint {
		return oauth2.Endpoint{DeviceAuthURL: fo.URL + "/devicecode", TokenURL: fo.URL + "/token"}
	}
	e.s.oauthEP.GraphMeURL = fo.URL + "/me"
	e.d.Config.Microsoft.ClientID = "ms-client"

	var cmu sync.Mutex
	var built []provider.Config
	inner := e.s.providers[provider.KindMicrosoft]
	e.s.providers[provider.KindMicrosoft] = func(cfg provider.Config) (provider.Adapter, error) {
		cmu.Lock()
		built = append(built, cfg)
		cmu.Unlock()
		return inner(cfg)
	}

	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/device/start", userA, map[string]string{"provider": "microsoft"})
	var start DeviceFlowStart
	if resp.StatusCode != 200 || json.Unmarshal(b, &start) != nil {
		t.Fatalf("device start: %d %s", resp.StatusCode, b)
	}
	var st DeviceFlowStatus
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		e.getJSON("/api/v1/mailboxes/oauth/device/"+start.FlowID, userA, &st)
		if st.Status != "pending" {
			break
		}
	}
	if st.Status != "complete" || st.Mailbox == nil {
		t.Fatalf("device status %+v", st)
	}

	mu.Lock()
	dc, redeem := forms["devicecode"], forms["urn:ietf:params:oauth:grant-type:device_code"]
	mu.Unlock()
	if len(dc) != 1 || !strings.Contains(dc[0], microsoft.IMAPScope) || !strings.Contains(dc[0], "https://graph.microsoft.com/Mail.ReadWrite") ||
		!strings.Contains(dc[0], "offline_access") {
		t.Fatalf("device code scopes %q", dc)
	}
	if len(redeem) == 0 || strings.Contains(redeem[0], microsoft.IMAPScope) {
		t.Fatalf("device token redemption must stay Graph-only: %q", redeem)
	}

	m, err := e.s.loadMailbox(e.ctx, e.s.d.Store.R, userA, st.Mailbox.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.s.buildAdapter(e.ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	cmu.Lock()
	cfg := built[len(built)-1]
	cmu.Unlock()
	if cfg.Creds.OAuth == nil || cfg.Creds.IMAPOAuth == nil {
		t.Fatalf("microsoft adapter creds: OAuth=%v IMAPOAuth=%v", cfg.Creds.OAuth != nil, cfg.Creds.IMAPOAuth != nil)
	}
	tok, err := cfg.Creds.IMAPOAuth.Token()
	if err != nil || tok.AccessToken != "imap-at" {
		t.Fatalf("imap token %+v %v", tok, err)
	}
	mu.Lock()
	rs := forms["refresh_token"]
	rts := append([]string(nil), refreshTokens...)
	mu.Unlock()
	if len(rs) != 1 || rs[0] != strings.Join(microsoft.IMAPScopes, " ") || rts[0] != "rt-1" {
		t.Fatalf("imap refresh scope %q with refresh token %q", rs, rts)
	}
	creds, err := e.s.loadCreds(e.ctx, userA, m.ID)
	if err != nil || creds.OAuth == nil || creds.OAuth.RefreshToken != "rt-2" || creds.OAuth.AccessToken != "graph-at" {
		t.Fatalf("rotated refresh token not persisted (or Graph token clobbered): %+v %v", creds.OAuth, err)
	}

	// A stale rotation (the stored token moved on meanwhile) is not written.
	if err := e.s.persistRotatedRefreshToken(e.ctx, userA, m.ID, "rt-1", "rt-old"); err != nil {
		t.Fatal(err)
	}
	if creds, _ := e.s.loadCreds(e.ctx, userA, m.ID); creds.OAuth.RefreshToken != "rt-2" {
		t.Fatalf("stale rotation overwrote the stored refresh token: %q", creds.OAuth.RefreshToken)
	}
}

func TestIMAPOAuthOnlyForMicrosoft(t *testing.T) {
	acct := gmailAccount("someone@gmail.com")
	e := newTestEnv(t, acct)
	m := &mailboxRow{ID: "mbx", UserID: userA, Provider: string(provider.KindGmail)}
	if ts := e.s.microsoftIMAPTokenSource(e.ctx, m, &oauth2.Token{RefreshToken: "rt"}); ts != nil {
		t.Fatal("IMAP token source without a Microsoft app")
	}
	e.d.Config.Microsoft.ClientID = "ms-client"
	if ts := e.s.microsoftIMAPTokenSource(e.ctx, m, &oauth2.Token{AccessToken: "x"}); ts != nil {
		t.Fatal("IMAP token source without a refresh token")
	}
}
