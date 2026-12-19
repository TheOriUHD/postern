package plus

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/config"
)

// The OIDC provider: hosted Hubs sign their users in here (authorization code
// flow with PKCE). Only Hubs this service created are clients; the client id
// is the Hub id and the secret is derived from the Hub's shared secret
// (config.HostedOIDCSecret), so the Hub needs no extra configuration.

type signer struct {
	key *rsa.PrivateKey
	kid string
}

func (s *Service) loadSigner(ctx context.Context) (*signer, error) {
	raw, err := s.db.getKV(ctx, "oidc:signing-key")
	if err != nil {
		return nil, err
	}
	var der []byte
	if raw != "" {
		sealed, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, err
		}
		if der, err = s.keys.open(sealed, "oidc-signing-key"); err != nil {
			return nil, fmt.Errorf("plus: the OIDC signing key doesn't open with plus.key: %w", err)
		}
	} else {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, err
		}
		der = x509.MarshalPKCS1PrivateKey(k)
		sealed, err := s.keys.seal(der, "oidc-signing-key")
		if err != nil {
			return nil, err
		}
		if err := s.db.setKV(ctx, "oidc:signing-key", base64.StdEncoding.EncodeToString(sealed)); err != nil {
			return nil, err
		}
	}
	k, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil {
		return nil, err
	}
	pub := x509.MarshalPKCS1PublicKey(&k.PublicKey)
	h := sha256.Sum256(pub)
	return &signer{key: k, kid: base64.RawURLEncoding.EncodeToString(h[:12])}, nil
}

func (g *signer) sign(claims any) (string, error) {
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": g.kid})
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	in := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, g.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (g *signer) jwk() map[string]string {
	return map[string]string{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": g.kid,
		"n": base64.RawURLEncoding.EncodeToString(g.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(g.key.E)).Bytes()),
	}
}

func (s *Service) hDiscovery(w http.ResponseWriter, r *http.Request) error {
	iss := s.cfg.URL
	w.Header().Set("Cache-Control", "public, max-age=3600")
	return ok(w, map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                iss + "/oauth/authorize",
		"token_endpoint":                        iss + "/oauth/token",
		"userinfo_endpoint":                     iss + "/oauth/userinfo",
		"jwks_uri":                              iss + "/oauth/jwks",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "email", "profile"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported":                      []string{"sub", "email", "email_verified", "name", "amr", "auth_time", "nonce", "postern_role"},
	})
}

func (s *Service) hJWKS(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "public, max-age=3600")
	return ok(w, map[string]any{"keys": []any{s.oidc.jwk()}})
}

type oidcCode struct {
	AccountID     string `json:"accountId"`
	ClientID      string `json:"clientId"`
	RedirectURI   string `json:"redirectUri"`
	Nonce         string `json:"nonce"`
	CodeChallenge string `json:"codeChallenge"`
	AuthTime      int64  `json:"authTime"`
	AMR           string `json:"amr"`
}

var errPage = template.Must(template.New("e").Parse(`<!doctype html><html lang="{{.Lang}}"><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>Postern+</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:15vh auto;padding:0 1.5rem;color:#1c1c1e}
@media(prefers-color-scheme:dark){body{background:#111;color:#eee}a{color:#F5C518}}h1{font-size:1.3rem}</style>
<h1>{{.Title}}</h1><p>{{.Body}}</p><p><a href="{{.Link}}">{{.LinkText}}</a></p></html>`))

func (s *Service) errorPage(w http.ResponseWriter, r *http.Request, status int, title, body string) {
	lang := requestLang(r, "")
	link := "Go to your Postern+ account"
	if lang == "de" {
		link = "Zu deinem Postern+-Konto"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = errPage.Execute(w, map[string]string{"Lang": lang, "Title": title, "Body": body, "Link": s.cfg.URL + "/", "LinkText": link})
}

func redirectWith(w http.ResponseWriter, r *http.Request, target string, params url.Values) {
	u, _ := url.Parse(target)
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (s *Service) hAuthorize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	de := requestLang(r, "") == "de"
	msg := func(en, ge string) string {
		if de {
			return ge
		}
		return en
	}
	clientID := q.Get("client_id")
	h, err := s.getHub(ctx, clientID)
	if err != nil || h.Status == "deleted" || h.Status == "deleting" {
		s.errorPage(w, r, 400, msg("Unknown Hub", "Unbekannter Hub"), msg("This Hub doesn't exist (any more).", "Diesen Hub gibt es nicht (mehr)."))
		return
	}
	redirectURI := q.Get("redirect_uri")
	if redirectURI != s.prov.PublicURL(h)+"/api/v1/auth/oidc/callback" &&
		(s.cfg.WebmailURL == "" || redirectURI != s.cfg.WebmailURL+"/api/v1/auth/oidc/callback") {
		s.errorPage(w, r, 400, msg("Sign-in failed", "Anmeldung fehlgeschlagen"), msg("The Hub sent a wrong return address.", "Der Hub hat eine falsche Rücksprungadresse geschickt."))
		return
	}
	state := q.Get("state")
	fail := func(code, desc string) {
		redirectWith(w, r, redirectURI, url.Values{"error": {code}, "error_description": {desc}, "state": {state}})
	}
	if q.Get("response_type") != "code" {
		fail("unsupported_response_type", "only response_type=code")
		return
	}
	if !strings.Contains(" "+q.Get("scope")+" ", " openid ") {
		fail("invalid_scope", "openid is required")
		return
	}
	challenge := q.Get("code_challenge")
	if q.Get("code_challenge_method") != "S256" || len(challenge) < 43 || len(challenge) > 128 {
		fail("invalid_request", "PKCE with S256 is required")
		return
	}
	p, err := s.sessionFrom(r)
	if err != nil {
		if q.Get("prompt") == "none" {
			fail("login_required", "not signed in")
			return
		}
		http.Redirect(w, r, "/signin?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	a := p.acct
	if !a.HubID.Valid || a.HubID.String != h.ID || !a.HubUserID.Valid {
		s.errorPage(w, r, 403, msg("Not your Hub", "Nicht dein Hub"),
			msg("You're signed in to Postern+ as "+a.Email+", which has no access to this Hub. Sign out and sign in with the right account.",
				"Du bist bei Postern+ als "+a.Email+" angemeldet. Dieses Konto hat keinen Zugang zu diesem Hub. Melde dich ab und mit dem richtigen Konto an."))
		return
	}
	if !a.EncryptionSetAt.Valid {
		http.Redirect(w, r, "/encryption?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	if sub, err := s.subscriptionForHub(ctx, h.ID); err == nil && sub.Status == "deleted" {
		s.errorPage(w, r, 403, msg("Plan ended", "Abo beendet"), msg("This Hub's plan has ended.", "Das Abo dieses Hubs ist beendet."))
		return
	}
	if mx := q.Get("max_age"); mx == "0" && s.now().Sub(p.authAt) > time.Minute {
		http.Redirect(w, r, "/signin?reauth=1&next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	code := token(32)
	if err := s.putFlow(ctx, "oidc_code", code, a.ID, "", oidcCode{AccountID: a.ID, ClientID: h.ID, RedirectURI: redirectURI,
		Nonce: q.Get("nonce"), CodeChallenge: challenge, AuthTime: p.authAt.Unix(), AMR: p.amr}, 60*time.Second); err != nil {
		s.errorPage(w, r, 500, "Postern+", msg("Something went wrong on our side.", "Bei uns ist etwas schiefgelaufen."))
		return
	}
	redirectWith(w, r, redirectURI, url.Values{"code": {code}, "state": {state}})
}

func oauthErr(w http.ResponseWriter, status int, code, desc string) error {
	w.Header().Set("Cache-Control", "no-store")
	return writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

// clientAuth checks the Hub's client credentials.
func (s *Service) clientAuth(r *http.Request) (*hubRow, error) {
	id, secret, okBasic := r.BasicAuth()
	if okBasic {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	h, err := s.getHub(r.Context(), id)
	if err != nil || h.Status == "deleted" {
		return nil, errors.New("unknown client")
	}
	hs, err := s.hubSecret(h)
	if err != nil {
		return nil, err
	}
	if !constEq(secret, config.HostedOIDCSecret(hs)) {
		return nil, errors.New("bad secret")
	}
	return h, nil
}

func (s *Service) hToken(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return oauthErr(w, 400, "invalid_request", "bad form")
	}
	h, err := s.clientAuth(r)
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Basic realm="postern-plus"`)
		return oauthErr(w, 401, "invalid_client", "client authentication failed")
	}
	if r.PostForm.Get("grant_type") != "authorization_code" {
		return oauthErr(w, 400, "unsupported_grant_type", "only authorization_code")
	}
	var c oidcCode
	if _, err := s.takeFlow(ctx, "oidc_code", r.PostForm.Get("code"), &c); err != nil {
		return oauthErr(w, 400, "invalid_grant", "the code is unknown, used or expired")
	}
	if c.ClientID != h.ID || c.RedirectURI != r.PostForm.Get("redirect_uri") {
		return oauthErr(w, 400, "invalid_grant", "the code belongs to another client or redirect_uri")
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !constEq(base64.RawURLEncoding.EncodeToString(sum[:]), c.CodeChallenge) {
		return oauthErr(w, 400, "invalid_grant", "code_verifier doesn't match")
	}
	a, err := getAccount(ctx, s.db, c.AccountID)
	if err != nil || a.SuspendedAt.Valid || a.HubID.String != h.ID {
		return oauthErr(w, 400, "invalid_grant", "the account can't use this Hub")
	}
	now := s.now()
	amr := strings.Fields(c.AMR)
	if len(amr) == 0 {
		amr = []string{"pwd"}
	}
	claims := map[string]any{
		"iss": s.cfg.URL, "sub": a.ID, "aud": h.ID, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"auth_time": c.AuthTime, "email": a.Email, "email_verified": true, "name": a.Name, "amr": amr,
		"postern_role": a.HubRole.String,
	}
	if c.Nonce != "" {
		claims["nonce"] = c.Nonce
	}
	idt, err := s.oidc.sign(claims)
	if err != nil {
		return err
	}
	at := token(32)
	if err := s.putFlow(ctx, "oidc_at", at, a.ID, "", map[string]string{"accountId": a.ID, "clientId": h.ID}, 5*time.Minute); err != nil {
		return err
	}
	w.Header().Set("Pragma", "no-cache")
	return ok(w, map[string]any{"access_token": at, "token_type": "Bearer", "expires_in": 300, "id_token": idt, "scope": "openid email profile"})
}

func (s *Service) hUserinfo(w http.ResponseWriter, r *http.Request) error {
	tok, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		return oauthErr(w, 401, "invalid_token", "missing bearer token")
	}
	var at struct{ AccountID string }
	if _, err := s.getFlow(r.Context(), "oidc_at", strings.TrimSpace(tok), &at); err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		return oauthErr(w, 401, "invalid_token", "unknown or expired token")
	}
	a, err := getAccount(r.Context(), s.db, at.AccountID)
	if err != nil {
		return oauthErr(w, 401, "invalid_token", "account gone")
	}
	return ok(w, map[string]any{"sub": a.ID, "email": a.Email, "email_verified": true, "name": a.Name})
}
