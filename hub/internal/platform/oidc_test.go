package platform

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/config"
)

// fakeIdP is a minimal OpenID Connect provider (discovery, JWKS, token).
type fakeIdP struct {
	t    *testing.T
	srv  *httptest.Server
	key  *rsa.PrivateKey
	mu   sync.Mutex
	code map[string]idpGrant
}

type idpGrant struct {
	nonce, challenge string
	claims           map[string]any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{t: t, key: k, code: map[string]idpGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/jwks", "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
			"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.mu.Lock()
		g, ok := f.code[r.Form.Get("code")]
		delete(f.code, r.Form.Get("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || b64(sum[:]) != g.challenge {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		claims := map[string]any{"iss": f.srv.URL, "aud": "hub", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "nonce": g.nonce}
		for k, v := range g.claims {
			claims[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "id_token": f.sign(claims)})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) sign(claims map[string]any) string {
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	pl, _ := json.Marshal(claims)
	signing := b64(hdr) + "." + b64(pl)
	h := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, h[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return signing + "." + b64(sig)
}

// signIn runs start → (IdP) → callback for c and returns the final response.
func (f *fakeIdP) signIn(t *testing.T, c *client, returnTo string, claims map[string]any) resp {
	t.Helper()
	r := c.raw("GET", "/api/v1/auth/oidc/start?client=web&returnTo="+url.QueryEscape(returnTo), nil, nil)
	if r.StatusCode != http.StatusFound {
		t.Fatalf("start: %d %s", r.StatusCode, r.body)
	}
	loc, _ := url.Parse(r.Header.Get("Location"))
	q := loc.Query()
	if !strings.HasPrefix(loc.String(), f.srv.URL+"/authorize") || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" ||
		q.Get("redirect_uri") != c.h.cfg.PublicURL+"/api/v1/auth/oidc/callback" {
		t.Fatalf("authorize URL: %s", loc)
	}
	code := "code-" + randomString(8)
	f.mu.Lock()
	f.code[code] = idpGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), claims: claims}
	f.mu.Unlock()
	return c.raw("GET", "/api/v1/auth/oidc/callback?code="+code+"&state="+url.QueryEscape(q.Get("state")), nil, nil)
}

func TestOIDC(t *testing.T) {
	idp := newFakeIdP(t)
	h := newTestHub(t, func(c *config.Config) {
		c.OIDC.Issuer, c.OIDC.ClientID, c.OIDC.ClientSecret, c.OIDC.Name = idp.srv.URL, "hub", "s3cret", "Authentik"
	})
	admin, setup := h.setupAdmin()
	var info HubInfo
	admin.call(200, "GET", "/api/v1/info", nil, &info)
	if info.Auth.OIDC == nil || info.Auth.OIDC.Name != "Authentik" || !contains(info.Capabilities, "oidc") {
		t.Fatalf("oidc info: %+v", info.Auth)
	}

	// An existing account is not linked by email unless the admin allows it (HS-02).
	r := idp.signIn(t, h.client("web"), "/mail/inbox", map[string]any{"sub": "u-1", "email": "ada@example.com", "email_verified": true})
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") {
		t.Fatalf("link without POSTERN_OIDC_LINK_BY_EMAIL: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	h.cfg.OIDC.LinkByEmail = true

	// Linking by verified email; returnTo is honored.
	b := h.client("web")
	r = idp.signIn(t, b, "/mail/inbox", map[string]any{"sub": "u-1", "email": "ada@example.com", "email_verified": true})
	if r.StatusCode != http.StatusFound || r.Header.Get("Location") != "/mail/inbox" {
		t.Fatalf("callback: %d %s %s", r.StatusCode, r.Header.Get("Location"), r.body)
	}
	var si SessionInfo
	b.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if si.User.ID != setup.User.ID {
		t.Fatalf("linked user: %+v", si.User)
	}
	// Subsequent sign-ins match by subject even if the email changed; absolute returnTo is dropped.
	b2 := h.client("web")
	r = idp.signIn(t, b2, "https://evil.example/", map[string]any{"sub": "u-1", "email": "other@example.com", "email_verified": true})
	if r.StatusCode != http.StatusFound || r.Header.Get("Location") != "/" {
		t.Fatalf("by subject: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	b2.call(200, "GET", "/api/v1/auth/session", nil, &si)

	// Unverified email is not linked.
	r = idp.signIn(t, h.client("web"), "/", map[string]any{"sub": "u-2", "email": "ada@example.com", "email_verified": false})
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") {
		t.Fatalf("unverified: %s", r.Header.Get("Location"))
	}
	// Unknown users are refused without auto-registration...
	r = idp.signIn(t, h.client("web"), "/", map[string]any{"sub": "u-3", "email": "new@example.com", "email_verified": true})
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") {
		t.Fatalf("unknown user: %s", r.Header.Get("Location"))
	}
	// ...and created with it.
	h.cfg.OIDC.AutoRegister = true
	nc := h.client("web")
	r = idp.signIn(t, nc, "/", map[string]any{"sub": "u-3", "email": "new@example.com", "email_verified": true, "name": "New Person"})
	if r.StatusCode != http.StatusFound || r.Header.Get("Location") != "/" {
		t.Fatalf("auto-register: %s", r.Header.Get("Location"))
	}
	nc.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if si.User.Email != "new@example.com" || si.User.Name != "New Person" || si.User.Role != "member" {
		t.Fatalf("auto-registered user: %+v", si.User)
	}

	// The callback only works in the browser that started the flow.
	start := h.client("web")
	rs := start.raw("GET", "/api/v1/auth/oidc/start?client=web", nil, nil)
	loc, _ := url.Parse(rs.Header.Get("Location"))
	r = h.client("web").raw("GET", "/api/v1/auth/oidc/callback?code=x&state="+url.QueryEscape(loc.Query().Get("state")), nil, nil)
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") {
		t.Fatalf("foreign browser: %s", r.Header.Get("Location"))
	}
}

// HS-02: an account whose sign-in email just changed is not linked to an SSO
// identity by that email, even with linking allowed.
func TestOIDCNoLinkAfterEmailChange(t *testing.T) {
	idp := newFakeIdP(t)
	h := newTestHub(t, func(c *config.Config) {
		c.OIDC.Issuer, c.OIDC.ClientID, c.OIDC.ClientSecret = idp.srv.URL, "hub", "s3cret"
		c.OIDC.LinkByEmail = true
	})
	admin, _ := h.setupAdmin()
	admin.call(200, "PATCH", "/api/v1/account", map[string]any{"email": "attacker@idp.example", "currentPassword": testPassword}, nil)
	r := idp.signIn(t, h.client("web"), "/", map[string]any{"sub": "evil", "email": "attacker@idp.example", "email_verified": true})
	if !strings.HasPrefix(r.Header.Get("Location"), "/login?error=") || !strings.Contains(r.Header.Get("Location"), "changed+recently") {
		t.Fatalf("link after email change: %s", r.Header.Get("Location"))
	}
}
