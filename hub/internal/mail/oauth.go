package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"

	"postern/hub/internal/hostedauth"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// OAuth: Google and Microsoft use the browser redirect flow with PKCE (state
// bound to the user, stored server-side, 10 minutes). Microsoft is a public
// client (no secret; redirect URI registered under "Mobile and desktop
// applications"). The Microsoft device code flow stays as a fallback for Hubs
// without HTTPS; tenants with security defaults block it (AADSTS530035). Tokens are stored vault-sealed with the mailbox
// credentials and refreshed tokens are re-sealed by persistingSource.

const (
	googleCallbackPath    = "/api/v1/oauth/callback/google"
	microsoftCallbackPath = "/api/v1/oauth/callback/microsoft"
	defaultReturnTo       = "/settings/mailboxes"
	oauthFlowTTL          = 10 * time.Minute
)

var (
	googleScopes    = []string{"https://mail.google.com/", "openid", "email"}
	microsoftScopes = []string{"offline_access", "https://graph.microsoft.com/Mail.ReadWrite",
		"https://graph.microsoft.com/Mail.Send", "https://graph.microsoft.com/User.Read"}
)

type oauthEndpoints struct {
	Google          oauth2.Endpoint
	Microsoft       func(tenant string) oauth2.Endpoint
	GmailProfileURL string
	GraphMeURL      string
	// API bases for the extras ("" = the provider's; tests point them at fakes).
	PeopleBase, GraphBase, GmailBase, DriveUploadBase, DriveBase string
}

func defaultOAuthEndpoints() oauthEndpoints {
	return oauthEndpoints{
		Google:          endpoints.Google,
		Microsoft:       endpoints.AzureAD,
		GmailProfileURL: "https://gmail.googleapis.com/gmail/v1/users/me/profile",
		GraphMeURL:      microsoft.GraphMeURL,
	}
}

func (s *Service) oauthCtx(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.httpClient)
}

// ─── provider app configuration ───

type googleApp struct{ clientID, secret, source string }

func (s *Service) googleApp(ctx context.Context) googleApp {
	cfg := s.d.Config
	if cfg != nil && cfg.Google.ClientID != "" {
		return googleApp{cfg.Google.ClientID, cfg.Google.ClientSecret, "env"}
	}
	id, err := s.d.Store.GetKV(ctx, "providers:google_client_id")
	if err != nil || id == "" {
		return googleApp{source: "none"}
	}
	g := googleApp{clientID: id, source: "admin"}
	if v, err := s.d.Store.GetKV(ctx, "secret:google_client_secret"); err == nil {
		if b, err := base64.StdEncoding.DecodeString(v); err == nil {
			if pt, err := s.d.Vault.OpenHub(b, "google_client_secret"); err == nil {
				g.secret = string(pt)
			}
		}
	}
	return g
}

type microsoftApp struct{ clientID, secret, tenant, source string }

func (s *Service) microsoftApp(ctx context.Context) microsoftApp {
	cfg := s.d.Config
	if cfg != nil && cfg.Microsoft.ClientID != "" {
		t := cfg.Microsoft.Tenant
		if t == "" {
			t = "common"
		}
		return microsoftApp{cfg.Microsoft.ClientID, cfg.Microsoft.ClientSecret, t, "env"}
	}
	id, err := s.d.Store.GetKV(ctx, "providers:microsoft_client_id")
	if err != nil || id == "" {
		return microsoftApp{tenant: "common", source: "none"}
	}
	t, _ := s.d.Store.GetKV(ctx, "providers:microsoft_tenant")
	if t == "" {
		t = "common"
	}
	return microsoftApp{id, "", t, "admin"}
}

func (s *Service) microsoftConfigured(ctx context.Context) bool {
	return s.microsoftApp(ctx).clientID != ""
}

// redirectOK: Google only accepts https redirect URIs (or loopback).
func redirectOK(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// redirectBase is where Google and Microsoft send the browser back: the Hub,
// or on a hosted Hub the service's central redirect.
func (s *Service) redirectBase(r *http.Request) string {
	if h := s.d.Config.Hosted; h.Enabled {
		return h.OAuthRedirectBase
	}
	return httpx.BaseURL(r, s.d.Config)
}

func (s *Service) googleOAuthUsable(r *http.Request) bool {
	g := s.googleApp(r.Context())
	return g.clientID != "" && g.secret != "" && redirectOK(s.redirectBase(r))
}

func (s *Service) googleConfig(ctx context.Context, redirect string) (*oauth2.Config, error) {
	g := s.googleApp(ctx)
	if g.clientID == "" || g.secret == "" {
		return nil, httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured,
			"Google sign-in isn't set up on this Hub. An administrator can add a Google OAuth client in Settings → Providers.")
	}
	return &oauth2.Config{ClientID: g.clientID, ClientSecret: g.secret, Endpoint: s.oauthEP.Google, RedirectURL: redirect, Scopes: googleScopes}, nil
}

// microsoftOAuthUsable: the redirect flow needs an https (or loopback) address.
func (s *Service) microsoftOAuthUsable(r *http.Request) bool {
	return s.microsoftConfigured(r.Context()) && redirectOK(s.redirectBase(r))
}

func (s *Service) microsoftConfig(ctx context.Context) (*oauth2.Config, error) {
	m := s.microsoftApp(ctx)
	if m.clientID == "" {
		return nil, httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured,
			"Microsoft sign-in isn't set up on this Hub. An administrator can add a Microsoft client ID in Settings → Providers.")
	}
	return &oauth2.Config{ClientID: m.clientID, ClientSecret: m.secret, Endpoint: s.oauthEP.Microsoft(m.tenant), Scopes: microsoftScopes}, nil
}

// ─── token persistence ───

type persistingSource struct {
	s                 *Service
	userID, mailboxID string
	base              oauth2.TokenSource
	// remake builds base afresh from a refresh token, without a cached
	// access token (InvalidateToken).
	remake  func(refreshToken string) oauth2.TokenSource
	mu      sync.Mutex
	last    string
	refresh string
}

// InvalidateToken drops the cached access token: the provider rejected it
// before it expired. The next Token refreshes.
func (p *persistingSource) InvalidateToken() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.remake != nil && p.refresh != "" {
		p.base = p.remake(p.refresh)
	}
}

func (p *persistingSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, err := p.base.Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && (re.ErrorCode == "invalid_grant" || re.Response != nil && re.Response.StatusCode == http.StatusUnauthorized) {
			return nil, &provider.AuthError{Err: err}
		}
		return nil, err
	}
	if t.RefreshToken != "" {
		p.refresh = t.RefreshToken
	}
	if t.AccessToken != p.last {
		p.last = t.AccessToken
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := p.s.persistToken(ctx, p.userID, p.mailboxID, t); err != nil {
			p.s.log.Warn("persist refreshed token", "mailbox", p.mailboxID, "err", err)
		}
	}
	return t, nil
}

func (s *Service) tokenSource(ctx context.Context, m *mailboxRow, tok *oauth2.Token) (oauth2.TokenSource, error) {
	var (
		base   oauth2.TokenSource
		remake func(string) oauth2.TokenSource
	)
	switch provider.Kind(m.Provider) {
	case provider.KindMicrosoft:
		oc, err := s.microsoftConfig(ctx)
		if err != nil {
			return nil, &provider.AuthError{Err: err}
		}
		// Refresh with the Graph scopes named: x/oauth2 sends none, and then
		// Microsoft may return a token for the IMAP resource (same consent),
		// which Graph rejects ("Invalid audience"). No cached access token:
		// a stored one may be such a wrong-audience token (Hubs before 0.5.6).
		// Granted extras are named too, or Graph refuses their calls; a
		// withdrawn extra falls back to the mail scopes (extras.go).
		scopes := microsoftScopesFor(m.Grants)
		userID, mailboxID := m.UserID, m.ID
		mk := func(rt string, sc []string) oauth2.TokenSource {
			return oauth2.ReuseTokenSource(nil, microsoft.IMAPTokenSource(microsoft.IMAPTokenConfig{
				TokenURL: oc.Endpoint.TokenURL, ClientID: oc.ClientID, ClientSecret: oc.ClientSecret, RefreshToken: rt,
				HTTPClient: s.httpClient, Scopes: sc,
			}))
		}
		remake = func(rt string) oauth2.TokenSource {
			if len(scopes) == len(microsoftScopes) {
				return mk(rt, microsoftScopes)
			}
			return &fallbackSource{primary: mk(rt, scopes), fallback: mk(rt, microsoftScopes), onFallback: func() {
				s.log.Warn("Microsoft no longer allows an extra; using the mail access only", "mailbox", mailboxID)
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				s.dropGrants(ctx, userID, mailboxID)
			}}
		}
		base = remake(tok.RefreshToken)
	default:
		oc, err := s.googleConfig(ctx, "")
		if err != nil {
			return nil, &provider.AuthError{Err: err}
		}
		octx := s.oauthCtx(context.Background())
		remake = func(rt string) oauth2.TokenSource { return oc.TokenSource(octx, &oauth2.Token{RefreshToken: rt}) }
		base = oc.TokenSource(octx, tok)
	}
	return &persistingSource{s: s, userID: m.UserID, mailboxID: m.ID, base: base, remake: remake,
		last: tok.AccessToken, refresh: tok.RefreshToken}, nil
}

// ─── flows ───

type flowData struct {
	Verifier    string `json:"verifier,omitempty"`
	ReturnTo    string `json:"returnTo,omitempty"`
	MailboxID   string `json:"mailboxId,omitempty"`
	RedirectURI string `json:"redirectUri,omitempty"`
	// Origin: the alias (Postern+ webmail) the flow started on; the callback, which arrives on
	// the Hub's own address, sends the browser back there.
	Origin string                     `json:"origin,omitempty"`
	Device *oauth2.DeviceAuthResponse `json:"device,omitempty"`
	// Grants: extra permissions this flow asks for (grants.go); with a
	// mailbox, its earlier grants are asked for again too.
	Grants []string `json:"grants,omitempty"`
}

type flowRow struct {
	id, userID, kind, status, mailboxID, message string
	expires                                      time.Time
	data                                         flowData
}

func (s *Service) loadFlow(ctx context.Context, where string, args ...any) (*flowRow, error) {
	var f flowRow
	var blob []byte
	var exp string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT id, user_id, kind, status, mailbox_id, message, expires_at, data FROM mail_oauth_flows WHERE `+where, args...).
		Scan(&f.id, &f.userID, &f.kind, &f.status, &f.mailboxID, &f.message, &exp, &blob)
	if err != nil {
		return nil, err
	}
	f.expires, _ = store.ParseTime(exp)
	if len(blob) > 0 {
		if err := s.d.Vault.OpenJSON(ctx, f.userID, blob, "oauth-flow:"+f.id, &f.data); err != nil {
			return nil, err
		}
	}
	return &f, nil
}

func (s *Service) setFlowStatus(ctx context.Context, id, status, mailboxID, message string) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_oauth_flows SET status = ?, mailbox_id = ?, message = ? WHERE id = ?`, status, mailboxID, message, id)
		return err
	})
}

func (s *Service) insertFlow(ctx context.Context, userID, kind, stateHash string, data flowData, expires time.Time) (string, error) {
	id := ids.New(ids.Flow)
	sealed, err := s.d.Vault.SealJSON(ctx, userID, data, "oauth-flow:"+id)
	if err != nil {
		return "", err
	}
	return id, s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_oauth_flows(id, user_id, kind, state_hash, data, expires_at, created_at) VALUES (?,?,?,?,?,?,?)`,
			id, userID, kind, stateHash, sealed, store.FormatTime(expires), store.Now())
		return err
	})
}

// cleanReturnTo only allows paths within the web app (no open redirects).
func cleanReturnTo(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") ||
		strings.ContainsAny(p, "\r\n\\") || strings.HasPrefix(p, "/api/") {
		return defaultReturnTo
	}
	return p
}

func withQuery(path, key, value string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + url.QueryEscape(key) + "=" + url.QueryEscape(value)
}

func (s *Service) hOAuthStart(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req OAuthStartRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	base := httpx.BaseURL(r, s.d.Config)
	var (
		oc       *oauth2.Config
		err      error
		kind     provider.Kind
		flowKind string
		opts     []oauth2.AuthCodeOption
	)
	switch req.Provider {
	case "gmail":
		if hosted := s.d.Config.Hosted; hosted.Enabled {
			// Google needs fixed redirect URIs: hosted Hubs share the
			// service's, which forwards to the Hub the state names.
			oc, err = s.googleConfig(ctx, hosted.OAuthRedirectBase+"/oauth/google/callback")
			kind, flowKind = provider.KindGmail, "google"
			opts = []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.ApprovalForce}
			break
		}
		if !redirectOK(base) {
			return httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured,
				"Google sign-in needs the Hub to be reachable over HTTPS (or on localhost). Use an app password with IMAP instead, or set up HTTPS.")
		}
		oc, err = s.googleConfig(ctx, base+googleCallbackPath)
		kind, flowKind = provider.KindGmail, "google"
		opts = []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.ApprovalForce}
	case "microsoft":
		if hosted := s.d.Config.Hosted; hosted.Enabled {
			oc, err = s.microsoftConfig(ctx)
			if oc != nil {
				oc.RedirectURL = hosted.OAuthRedirectBase + "/oauth/microsoft/callback"
			}
			kind, flowKind = provider.KindMicrosoft, "microsoft_web"
			opts = []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("scope", strings.Join(microsoftConsentScopes(), " ")),
				oauth2.SetAuthURLParam("prompt", "select_account")}
			break
		}
		if !redirectOK(base) {
			return httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured,
				"Microsoft sign-in in the browser needs the Hub to be reachable over HTTPS (or on localhost). Use the sign-in with a code instead.")
		}
		oc, err = s.microsoftConfig(ctx)
		if oc != nil {
			oc.RedirectURL = base + microsoftCallbackPath
		}
		kind, flowKind = provider.KindMicrosoft, "microsoft_web"
		// Consent also covers the IMAP doorbell scope; the code redemption
		// asks for the Graph scopes only (one resource per token).
		opts = []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("scope", strings.Join(microsoftConsentScopes(), " ")),
			oauth2.SetAuthURLParam("prompt", "select_account")}
	default:
		return httpx.BadRequest(`provider must be "gmail" or "microsoft"`)
	}
	if err != nil {
		return err
	}
	for _, g := range req.Grants {
		if len(cleanGrants([]string{g})) == 0 {
			return httpx.BadRequest("Unknown grant %q.", g)
		}
	}
	grants := cleanGrants(req.Grants)
	if req.MailboxID != "" {
		m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, req.MailboxID)
		if err != nil || m.Provider != string(kind) || m.SharedVia != "" {
			return httpx.NotFound("Mailbox")
		}
		// Re-consent keeps the mailbox's other grants.
		grants = cleanGrants(append(grants, m.Grants...))
		if kind == provider.KindGmail {
			// Incremental authorization: the new token covers what was
			// granted before plus what is asked now.
			opts = append(opts, oauth2.SetAuthURLParam("include_granted_scopes", "true"))
		}
	}
	if extra := grantExtraScopes(kind, grants); len(extra) > 0 {
		if kind == provider.KindMicrosoft {
			// Replaces the consent scope list set above (later options win).
			opts = append(opts, oauth2.SetAuthURLParam("scope", strings.Join(append(microsoftConsentScopes(), extra...), " ")))
		} else {
			oc.Scopes = append(append([]string(nil), oc.Scopes...), extra...)
		}
	}
	state := ids.Token(32)
	if hosted := s.d.Config.Hosted; hosted.Enabled {
		state = hostedauth.OAuthState(hosted.ID, hosted.Secret)
	}
	verifier := oauth2.GenerateVerifier()
	data := flowData{Verifier: verifier, ReturnTo: cleanReturnTo(req.ReturnTo), MailboxID: req.MailboxID, RedirectURI: oc.RedirectURL, Grants: grants}
	if a := httpx.AliasHost(r, s.d.Config); a != "" {
		data.Origin = httpx.Scheme(r, s.d.Config.TrustProxy) + "://" + a
	}
	if _, err := s.insertFlow(ctx, p.UserID, flowKind, ids.Hash(state), data, s.nowUTC().Add(oauthFlowTTL)); err != nil {
		return err
	}
	opts = append(opts, oauth2.S256ChallengeOption(verifier))
	if h := lower(req.LoginHint); h != "" {
		opts = append(opts, oauth2.SetAuthURLParam("login_hint", h))
	}
	return httpx.OK(w, map[string]string{"authUrl": oc.AuthCodeURL(state, opts...)})
}

func (s *Service) hOAuthCallback(w http.ResponseWriter, r *http.Request) {
	s.oauthCallback(w, r, "google")
}

func (s *Service) hOAuthCallbackMicrosoft(w http.ResponseWriter, r *http.Request) {
	s.oauthCallback(w, r, "microsoft_web")
}

func (s *Service) oauthCallback(w http.ResponseWriter, r *http.Request, flowKind string) {
	ctx := r.Context()
	q := r.URL.Query()
	name := "Google"
	if flowKind == "microsoft_web" {
		name = "Microsoft"
	}
	fail := func(returnTo, msg string) {
		http.Redirect(w, r, withQuery(returnTo, "mailboxError", httpx.Localize(r, msg)), http.StatusFound)
	}
	state := q.Get("state")
	if state == "" {
		fail(defaultReturnTo, "The sign-in response was incomplete. Please try again.")
		return
	}
	f, err := s.loadFlow(ctx, `state_hash = ? AND kind = ?`, ids.Hash(state), flowKind)
	if err != nil {
		fail(defaultReturnTo, "This sign-in link has expired. Please try again.")
		return
	}
	returnTo := f.data.Origin + cleanReturnTo(f.data.ReturnTo)
	// Started on an alias (Postern+ webmail.posternmail.app): the browser is signed in there, not
	// on the Hub's own address, where the sign-in service sends it back. Hand the answer over to
	// the alias before using the flow up.
	if f.data.Origin != "" && httpx.AliasHost(r, s.d.Config) == "" && httpx.PrincipalFrom(ctx) == nil {
		if u, err := url.Parse(f.data.Origin); err == nil && u.Host != "" && slices.Contains(s.d.Config.PublicAliases, strings.ToLower(u.Host)) {
			http.Redirect(w, r, f.data.Origin+r.URL.Path+"?"+r.URL.RawQuery, http.StatusFound)
			return
		}
	}
	if f.status != "pending" || s.nowUTC().After(f.expires) {
		fail(returnTo, "This sign-in link has expired. Please try again.")
		return
	}
	// One-time use.
	if err := s.setFlowStatus(ctx, f.id, "used", "", ""); err != nil {
		fail(returnTo, "Something went wrong. Please try again.")
		return
	}
	if p := httpx.PrincipalFrom(ctx); p == nil || p.UserID != f.userID {
		fail(returnTo, "Sign in to the Hub with the account that started adding the mailbox, then try again.")
		return
	}
	if e := q.Get("error"); e != "" {
		msg := name + " sign-in was cancelled."
		if e != "access_denied" {
			msg = name + " sign-in failed: " + truncate(e, 80)
			if d := q.Get("error_description"); d != "" {
				msg += " (" + truncate(d, 160) + ")"
			}
		}
		s.log.Warn("oauth callback error", "provider", name, "error", e, "description", truncate(q.Get("error_description"), 300))
		fail(returnTo, msg)
		return
	}
	var (
		oc    *oauth2.Config
		kind  provider.Kind
		xopts = []oauth2.AuthCodeOption{oauth2.VerifierOption(f.data.Verifier)}
	)
	if flowKind == "microsoft_web" {
		oc, err = s.microsoftConfig(ctx)
		if oc != nil {
			oc.RedirectURL = f.data.RedirectURI
		}
		kind = provider.KindMicrosoft
		xopts = append(xopts, oauth2.SetAuthURLParam("scope", strings.Join(microsoftScopesFor(f.data.Grants), " ")))
	} else {
		oc, err = s.googleConfig(ctx, f.data.RedirectURI)
		kind = provider.KindGmail
	}
	if err != nil {
		fail(returnTo, name+" sign-in isn't configured on this Hub.")
		return
	}
	xctx, cancel := context.WithTimeout(s.oauthCtx(ctx), 30*time.Second)
	defer cancel()
	tok, err := oc.Exchange(xctx, q.Get("code"), xopts...)
	if err != nil {
		s.log.Warn("oauth token exchange", "provider", name, "err", err)
		fail(returnTo, name+" rejected the sign-in. Check the app registration and try again.")
		return
	}
	if kind == provider.KindGmail && !grantsScope(tok, "https://mail.google.com/") {
		// Google's consent page lets the person untick the mail permission; IMAP then refuses
		// the token with a plain "invalid credentials".
		s.log.Warn("oauth: Google granted no mail access", "scope", truncate(fmt.Sprint(tok.Extra("scope")), 300))
		fail(returnTo, "Google didn't give Postern access to your mail. Try again, and on Google's page tick the box that lets Postern read, send and delete your email.")
		return
	}
	var email string
	if kind == provider.KindMicrosoft {
		email, err = microsoft.MailboxAddress(xctx, s.httpClient, tok, s.oauthEP.GraphMeURL)
		if err != nil || email == "" {
			fail(returnTo, "Couldn't read the mailbox address of this Microsoft account.")
			return
		}
	} else {
		email = emailFromIDToken(tok)
		if email == "" {
			email, err = s.fetchEmail(xctx, tok, s.oauthEP.GmailProfileURL, "emailAddress")
			if err != nil || email == "" {
				fail(returnTo, "Couldn't read the Gmail address of this account.")
				return
			}
		}
	}
	m, err := s.connectOAuth(ctx, r, f.userID, kind, email, f.data.MailboxID, tok, "", "", f.data.Grants)
	if err != nil {
		var he *httpx.Error
		msg := "Couldn't add the mailbox."
		if errors.As(err, &he) {
			msg = he.Message
			if he.Code == httpx.CodeAuthFailed {
				// Not a password problem: the mail server refused the token the sign-in gave us.
				msg = "Signed in with " + name + ", but the mail server didn't accept it. Try adding the mailbox again."
			}
		}
		s.log.Warn("oauth: connecting the mailbox failed", "provider", name, "err", err)
		fail(returnTo, msg)
		return
	}
	http.Redirect(w, r, withQuery(returnTo, "mailboxAdded", m.ID), http.StatusFound)
}

// grantsScope: the token response lists the scope (space-separated); without the list, assume
// what was asked for was granted.
func grantsScope(tok *oauth2.Token, want string) bool {
	granted, ok := tok.Extra("scope").(string)
	if !ok || granted == "" {
		return true
	}
	for _, sc := range strings.Fields(granted) {
		if sc == want {
			return true
		}
	}
	return false
}

// emailFromIDToken reads the email claim of the ID token returned by the
// token endpoint (received directly over TLS, so the signature need not be
// re-verified).
func emailFromIDToken(tok *oauth2.Token) string {
	raw, _ := tok.Extra("id_token").(string)
	parts := strings.Split(raw, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"`
	}
	if json.Unmarshal(b, &claims) != nil {
		return ""
	}
	if v, ok := claims.EmailVerified.(bool); ok && !v {
		return ""
	}
	return lower(claims.Email)
}

// fetchEmail GETs a profile document with the token and reads field(s).
func (s *Service) fetchEmail(ctx context.Context, tok *oauth2.Token, u string, fields ...string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	tok.SetAuthHeader(req)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("profile: HTTP %d", resp.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&doc); err != nil {
		return "", err
	}
	for _, f := range fields {
		if v, ok := doc[f].(string); ok && strings.Contains(v, "@") {
			return lower(v), nil
		}
	}
	return "", nil
}

// connectOAuthMailbox creates the mailbox for an OAuth account or
// re-authenticates the existing one.
func (s *Service) connectOAuthMailbox(ctx context.Context, r *http.Request, userID string, kind provider.Kind, email, mailboxID string, tok *oauth2.Token) (*mailboxRow, error) {
	return s.connectOAuth(ctx, r, userID, kind, email, mailboxID, tok, "", "", nil)
}

// connectOAuthMailboxWithIDs is connectOAuthMailbox for a new mailbox with
// client-generated ids (a device added it offline).
func (s *Service) connectOAuthMailboxWithIDs(ctx context.Context, r *http.Request, userID string, kind provider.Kind, email string, tok *oauth2.Token, newID, identityID string) (*mailboxRow, error) {
	if newID != "" {
		if m, err := s.loadMailbox(ctx, s.d.Store.R, userID, newID); err == nil {
			return m, nil // repeated create
		}
	}
	return s.connectOAuth(ctx, r, userID, kind, email, "", tok, newID, identityID, nil)
}

// grants: the extra permissions the sign-in asked for; the mailbox records
// those the token lists (an existing mailbox's earlier grants count as asked
// for, so a reconnect keeps them while the token still has their scopes).
func (s *Service) connectOAuth(ctx context.Context, r *http.Request, userID string, kind provider.Kind, email, mailboxID string, tok *oauth2.Token, newID, identityID string, grants []string) (*mailboxRow, error) {
	var existing *mailboxRow
	if mailboxID != "" {
		m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
		if err != nil {
			return nil, httpx.NotFound("Mailbox")
		}
		if !strings.EqualFold(m.Email, email) {
			return nil, httpx.BadRequest("You signed in as %s, but this mailbox is %s.", email, m.Email)
		}
		existing = m
	} else {
		var id string
		if err := s.d.Store.R.QueryRowContext(ctx, `SELECT id FROM mail_mailboxes WHERE user_id = ? AND lower(email) = ? AND provider = ?`,
			userID, email, string(kind)).Scan(&id); err == nil {
			existing, _ = s.loadMailbox(ctx, s.d.Store.R, userID, id)
		}
	}
	if existing != nil {
		creds, err := s.loadCreds(ctx, userID, existing.ID)
		if err != nil {
			return nil, err
		}
		if tok.RefreshToken == "" && creds.OAuth != nil {
			tok.RefreshToken = creds.OAuth.RefreshToken
		}
		creds.OAuth = tok
		if grantsPossible(kind) {
			// Before the credentials: saving them wakes the worker, whose
			// new adapter then asks for the right scopes.
			if err := s.setMailboxGrants(ctx, existing, tokenGrants(kind, tok, append(grants, existing.Grants...))); err != nil {
				return nil, err
			}
		}
		if err := s.saveCredentials(ctx, existing, existing.Config, creds); err != nil {
			return nil, err
		}
		if existing.hasGrant(provider.GrantContacts) {
			s.kickContactSync(existing.ID)
		}
		s.wakeShared(ctx, existing)
		return existing, nil
	}
	if tok.RefreshToken == "" {
		return nil, httpx.BadRequest("The provider didn't grant offline access. Remove the app's access in your account settings and try again.")
	}
	caps := defaultCaps(kind)
	if _, ok := s.providers[kind]; ok {
		ts := oauth2.StaticTokenSource(tok)
		c, err := s.checkConnection(ctx, provider.Config{Kind: kind, Email: email, Creds: provider.Credentials{OAuth: ts}, Logger: s.log, Now: s.now})
		if err != nil {
			return nil, connectError(err, provider.Config{}, "")
		}
		caps = c
	}
	m, err := s.createMailbox(ctx, userID, newMailbox{ID: newID, IdentityID: identityID, Kind: kind, Email: email, Creds: mailboxCreds{OAuth: tok}, Caps: caps})
	if err != nil {
		return nil, err
	}
	if g := tokenGrants(kind, tok, grants); len(g) > 0 && grantsPossible(kind) {
		if err := s.setMailboxGrants(ctx, m, g); err != nil {
			return nil, err
		}
	}
	if m.hasGrant(provider.GrantContacts) {
		s.kickContactSync(m.ID)
	}
	s.securityEvent(ctx, r, userID, "mailbox_added", email)
	return m, nil
}

// ─── Microsoft device code flow ───

func (s *Service) hDeviceStart(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req DeviceFlowStartRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Provider != "microsoft" {
		return httpx.BadRequest(`provider must be "microsoft"`)
	}
	ctx := r.Context()
	oc, err := s.microsoftConfig(ctx)
	if err != nil {
		return err
	}
	var grants []string
	if req.MailboxID != "" {
		m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, req.MailboxID)
		if err != nil || m.Provider != string(provider.KindMicrosoft) || m.SharedVia != "" {
			return httpx.NotFound("Mailbox")
		}
		grants = m.Grants // a reconnect keeps the mailbox's calendar / settings grants
	}
	oc.Scopes = microsoftScopesFor(grants)
	dctx, cancel := context.WithTimeout(s.oauthCtx(ctx), 30*time.Second)
	defer cancel()
	// Consent also covers the IMAP doorbell scope; the token redemption keeps
	// oc.Scopes (Graph only, so the first access token is a Graph token).
	da, err := oc.DeviceAuth(dctx, oauth2.SetAuthURLParam("scope", strings.Join(append(microsoftConsentScopes(), grantExtraScopes(provider.KindMicrosoft, grants)...), " ")))
	if err != nil {
		return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
			Message: "Microsoft didn't start the sign-in. Check the client ID and tenant.", Err: err}
	}
	if da.Expiry.IsZero() {
		da.Expiry = s.nowUTC().Add(15 * time.Minute)
	}
	if da.Interval <= 0 {
		da.Interval = 5
	}
	flowID, err := s.insertFlow(ctx, p.UserID, "microsoft", "", flowData{MailboxID: req.MailboxID, Device: da, Grants: grants}, da.Expiry)
	if err != nil {
		return err
	}
	s.mu.Lock()
	runCtx := s.runCtx
	s.mu.Unlock()
	if runCtx == nil {
		runCtx = context.Background()
	}
	go s.pollDeviceFlow(runCtx, r.Clone(context.Background()), flowID, p.UserID, oc, da, req.MailboxID)
	verify := da.VerificationURI
	if verify == "" {
		verify = da.VerificationURIComplete
	}
	return httpx.OK(w, DeviceFlowStart{FlowID: flowID, UserCode: da.UserCode, VerificationURI: verify,
		ExpiresAt: store.FormatTime(da.Expiry), Interval: int(da.Interval)})
}

func (s *Service) pollDeviceFlow(ctx context.Context, r *http.Request, flowID, userID string, oc *oauth2.Config, da *oauth2.DeviceAuthResponse, mailboxID string) {
	ctx, cancel := context.WithDeadline(ctx, da.Expiry)
	defer cancel()
	tok, err := oc.DeviceAccessToken(s.oauthCtx(ctx), da)
	if err != nil {
		status, msg := "error", "Microsoft sign-in failed."
		var re *oauth2.RetrieveError
		switch {
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &re) && re.ErrorCode == "expired_token"):
			status, msg = "expired", "The code expired. Start again."
		case errors.As(err, &re) && re.ErrorCode == "access_denied":
			msg = "Sign-in was declined."
		case errors.Is(err, context.Canceled):
			status, msg = "expired", "The Hub restarted during sign-in. Start again."
		}
		_ = s.setFlowStatus(context.Background(), flowID, status, "", msg)
		return
	}
	bg, cancel2 := context.WithTimeout(context.Background(), time.Minute)
	defer cancel2()
	email, err := microsoft.MailboxAddress(bg, s.httpClient, tok, s.oauthEP.GraphMeURL)
	if err != nil || email == "" {
		_ = s.setFlowStatus(bg, flowID, "error", "", "Couldn't read the mailbox address of this Microsoft account.")
		return
	}
	m, err := s.connectOAuth(bg, r, userID, provider.KindMicrosoft, email, mailboxID, tok, "", "", grantsOfScopes(provider.KindMicrosoft, oc.Scopes))
	if err != nil {
		msg := "Couldn't add the mailbox."
		var he *httpx.Error
		if errors.As(err, &he) {
			msg = he.Message
		}
		_ = s.setFlowStatus(bg, flowID, "error", "", msg)
		return
	}
	_ = s.setFlowStatus(bg, flowID, "complete", m.ID, "")
}

func (s *Service) hDeviceStatus(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	f, err := s.loadFlow(r.Context(), `id = ? AND user_id = ? AND kind = 'microsoft'`, r.PathValue("flowId"), p.UserID)
	if err != nil {
		return httpx.NotFound("Sign-in")
	}
	out := DeviceFlowStatus{Status: f.status, Message: f.message}
	switch f.status {
	case "pending":
		if s.nowUTC().After(f.expires) {
			out.Status, out.Message = "expired", "The code expired. Start again."
		}
	case "complete":
		if m, err := s.loadMailbox(r.Context(), s.d.Store.R, p.UserID, f.mailboxID); err == nil {
			api := s.localMailbox(r.Context(), p.UserID, m.api())
			out.Mailbox = &api
		}
	case "expired", "error":
	default:
		out.Status = "error"
	}
	out.Message = httpx.Localize(r, out.Message)
	return httpx.OK(w, out)
}

// ─── admin: provider apps ───

func (s *Service) providerApps(r *http.Request) ProviderApps {
	ctx := r.Context()
	g := s.googleApp(ctx)
	m := s.microsoftApp(ctx)
	return ProviderApps{
		Google: GoogleApp{ClientID: g.clientID, HasSecret: g.secret != "", Source: g.source,
			RedirectURI: httpx.BaseURL(r, s.d.Config) + googleCallbackPath},
		Microsoft: MicrosoftApp{ClientID: m.clientID, Tenant: m.tenant, Source: m.source},
	}
}

func (s *Service) hGetProviders(w http.ResponseWriter, r *http.Request) error {
	return httpx.OK(w, s.providerApps(r))
}

func (s *Service) hPutGoogle(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	id := strings.TrimSpace(in.ClientID)
	secret := strings.TrimSpace(in.ClientSecret)
	if id != "" && secret == "" && s.googleApp(r.Context()).secret == "" {
		return httpx.BadRequest("clientSecret is required")
	}
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if id == "" {
			for _, k := range []string{"providers:google_client_id", "secret:google_client_secret"} {
				if _, err := tx.Exec(`DELETE FROM kv WHERE key = ?`, k); err != nil {
					return err
				}
			}
			return nil
		}
		if err := store.SetKV(tx, "providers:google_client_id", id); err != nil {
			return err
		}
		if secret != "" {
			sealed, err := s.d.Vault.SealHub([]byte(secret), "google_client_secret")
			if err != nil {
				return err
			}
			return store.SetKV(tx, "secret:google_client_secret", base64.StdEncoding.EncodeToString(sealed))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, s.providerApps(r))
}

func (s *Service) hPutMicrosoft(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ClientID string `json:"clientId"`
		Tenant   string `json:"tenant"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	id, tenant := strings.TrimSpace(in.ClientID), strings.TrimSpace(in.Tenant)
	if tenant != "" && strings.ContainsAny(tenant, "/?#: ") {
		return httpx.BadRequest("Invalid tenant")
	}
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if id == "" {
			for _, k := range []string{"providers:microsoft_client_id", "providers:microsoft_tenant"} {
				if _, err := tx.Exec(`DELETE FROM kv WHERE key = ?`, k); err != nil {
					return err
				}
			}
			return nil
		}
		if tenant == "" {
			tenant = "common"
		}
		if err := store.SetKV(tx, "providers:microsoft_client_id", id); err != nil {
			return err
		}
		return store.SetKV(tx, "providers:microsoft_tenant", tenant)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, s.providerApps(r))
}
