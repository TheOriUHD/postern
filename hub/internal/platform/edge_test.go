package platform

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/edge"
)

// With a Cloudflare Access service token configured, the Hub hands it to
// signed-in native apps only: pairing QR, app-login redirect, AuthResult.
func TestEdgeHeadersHandedToSignedInApps(t *testing.T) {
	want := edge.CloudflareAccess("abc.access", "cfast_secret")
	h := newTestHub(t, func(c *config.Config) { c.EdgeHeaders = want })
	admin, _ := h.setupAdmin()

	// Pairing QR (shown in the signed-in web app) carries the key; the typed URL does not.
	var pc PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	qr, err := url.Parse(pc.QR)
	if err != nil {
		t.Fatal(err)
	}
	got, err := edge.Decode(qr.Query().Get(edge.Param))
	if err != nil || got["CF-Access-Client-Secret"] != "cfast_secret" || strings.Contains(pc.URL, "edge") {
		t.Fatalf("pairing QR %q / URL %q: %v %v", pc.QR, pc.URL, got, err)
	}

	// Native claimant: AuthResult has the headers.
	phone := h.client("ios")
	var claim PairingClaim
	phone.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "ios", "deviceName": "iPhone"}, &claim)
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
	var st PairingClaimStatus
	phone.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &st)
	if st.Auth == nil || st.Auth.EdgeHeaders["CF-Access-Client-Id"] != "abc.access" {
		t.Fatalf("pairing AuthResult: %+v", st.Auth)
	}

	// App login: the redirect carries the key (the app needs it for the exchange) and so does the result.
	verifier := strings.Repeat("v3rifier-", 6)
	sum := sha256.Sum256([]byte(verifier))
	loc := admin.appLoginRedirect(map[string]any{"redirectUri": "postern://auth", "state": "s",
		"codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]), "codeChallengeMethod": "S256", "client": "desktop", "deviceName": "Mac"})
	u, _ := url.Parse(loc)
	if got, err := edge.Decode(u.Query().Get(edge.Param)); err != nil || got["CF-Access-Client-Secret"] != "cfast_secret" {
		t.Fatalf("app-login redirect %q: %v", loc, err)
	}
	var res AuthResult
	h.client("desktop").call(200, "POST", "/api/v1/auth/app-token", map[string]any{"code": u.Query().Get("code"), "codeVerifier": verifier}, &res)
	if res.Token == "" || res.EdgeHeaders["CF-Access-Client-Secret"] != "cfast_secret" {
		t.Fatalf("app-token AuthResult: %+v", res)
	}

	// Browsers (cookie sessions) never get it: they pass Access themselves.
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	browser := h.client("web")
	browser.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "web", "deviceName": ""}, &claim)
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil)
	var web PairingClaimStatus
	browser.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &web)
	if web.Auth == nil || web.Auth.EdgeHeaders != nil || web.Auth.Token != "" {
		t.Fatalf("web AuthResult must carry neither token nor gateway key: %+v", web.Auth)
	}
}

// Without a gateway configured nothing changes.
func TestNoEdgeHeadersByDefault(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	var pc PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	if strings.Contains(pc.QR, edge.Param+"=") {
		t.Fatalf("QR without gateway: %q", pc.QR)
	}
}
