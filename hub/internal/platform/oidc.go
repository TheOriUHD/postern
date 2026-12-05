package platform

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

const (
	oidcFlowTTL     = 10 * time.Minute
	oidcStateCookie = "mc_oidc"
	oidcCookiePath  = "/api/v1/auth/oidc"
)

type oidcProvider struct {
	provider *oidc.Provider
	fetched  time.Time
}

type oidcFlow struct {
	Nonce      string `json:"nonce"`
	Verifier   string `json:"verifier"`
	Client     string `json:"client"`
	ReturnTo   string `json:"returnTo"`
	DeviceName string `json:"deviceName"`
}

// provider discovers (and caches) the OIDC issuer configuration.
func (p *Platform) oidcProviderFor(ctx context.Context) (*oidc.Provider, error) {
	p.oidcMu.Lock()
	defer p.oidcMu.Unlock()
	if p.oidcProvider != nil && time.Since(p.oidcProvider.fetched) < 12*time.Hour {
		return p.oidcProvider.provider, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	prov, err := oidc.NewProvider(ctx, p.cfg.OIDC.Issuer)
	if err != nil {
		return nil, err
	}
	p.oidcProvider = &oidcProvider{provider: prov, fetched: time.Now()}
	return prov, nil
}

func (p *Platform) oauthConfig(r *http.Request, prov *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     p.cfg.OIDC.ClientID,
		ClientSecret: p.cfg.OIDC.ClientSecret,
		Endpoint:     prov.Endpoint(),
		RedirectURL:  p.baseURL(r) + "/api/v1/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}
}

// safeReturnTo accepts only same-site relative paths ("/mail/inbox").
func safeReturnTo(s string) string {
	if s == "" || len(s) > 1024 || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") ||
		strings.ContainsAny(s, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	if strings.HasPrefix(u.Path, "/api/") {
		return "/"
	}
	return s
}

// redirectLoginError sends the browser back to the sign-in page with a message.
func redirectLoginError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, "/login?error="+url.QueryEscape(msg), http.StatusFound)
}

func (p *Platform) handleOIDCStart(w http.ResponseWriter, r *http.Request) error {
	if !p.oidcConfigured() {
		return httpx.E(http.StatusNotFound, httpx.CodeNotConfigured, "Single sign-on is not configured on this Hub")
	}
	if err := p.limitIP(w, r, p.limits.publicIP, "oidc"); err != nil {
		return err
	}
	ctx := r.Context()
	q := r.URL.Query()
	client := q.Get("client")
	if client != core.ClientDesktop {
		client = core.ClientWeb // the callback always signs in a browser (mobile uses app-login)
	}
	prov, err := p.oidcProviderFor(ctx)
	if err != nil {
		p.log.Warn("oidc discovery failed", "issuer", p.cfg.OIDC.Issuer, "err", err)
		return httpx.E(http.StatusBadGateway, httpx.CodeProviderError, "The sign-in provider is unreachable")
	}
	state := ids.Token(24)
	flow := oidcFlow{
		Nonce:      ids.Token(16),
		Verifier:   oauth2.GenerateVerifier(),
		Client:     client,
		ReturnTo:   safeReturnTo(q.Get("returnTo")),
		DeviceName: q.Get("deviceName"),
	}
	if err := p.saveFlow(ctx, ids.Hash(state), flowOIDC, "", flow, oidcFlowTTL); err != nil {
		return internal(err)
	}
	// Bind the flow to this browser so a callback URL cannot be replayed
	// in someone else's browser (login CSRF).
	http.SetCookie(w, &http.Cookie{
		Name: oidcStateCookie, Value: state, Path: oidcCookiePath, MaxAge: int(oidcFlowTTL / time.Second),
		HttpOnly: true, Secure: p.secureRequest(r), SameSite: http.SameSiteLaxMode,
	})
	authURL := p.oauthConfig(r, prov).AuthCodeURL(state, oidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier))
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

type oidcClaims struct {
	Subject           string `json:"sub"`
	Email             string `json:"email"`
	EmailVerified     *bool  `json:"email_verified"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
}

func (p *Platform) handleOIDCCallback(w http.ResponseWriter, r *http.Request) error {
	if !p.oidcConfigured() {
		return httpx.E(http.StatusNotFound, httpx.CodeNotConfigured, "Single sign-on is not configured on this Hub")
	}
	ctx := r.Context()
	q := r.URL.Query()
	http.SetCookie(w, &http.Cookie{Name: oidcStateCookie, Value: "", Path: oidcCookiePath, MaxAge: -1,
		HttpOnly: true, Secure: p.secureRequest(r), SameSite: http.SameSiteLaxMode})
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		redirectLoginError(w, r, "Sign-in was cancelled: "+truncate(msg, 200))
		return nil
	}
	state := q.Get("state")
	c, err := r.Cookie(oidcStateCookie)
	if state == "" || err != nil || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		redirectLoginError(w, r, "This sign-in link is not valid in this browser. Please try again.")
		return nil
	}
	var flow oidcFlow
	if _, err := p.takeFlow(ctx, ids.Hash(state), flowOIDC, &flow); err != nil {
		redirectLoginError(w, r, "This sign-in attempt has expired. Please try again.")
		return nil
	}
	prov, err := p.oidcProviderFor(ctx)
	if err != nil {
		redirectLoginError(w, r, "The sign-in provider is unreachable.")
		return nil
	}
	xctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tok, err := p.oauthConfig(r, prov).Exchange(xctx, q.Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		p.log.Warn("oidc code exchange failed", "err", err)
		redirectLoginError(w, r, "Sign-in failed. Please try again.")
		return nil
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		redirectLoginError(w, r, "The sign-in provider did not return an ID token.")
		return nil
	}
	idt, err := prov.Verifier(&oidc.Config{ClientID: p.cfg.OIDC.ClientID}).Verify(xctx, rawID)
	if err != nil || subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(flow.Nonce)) != 1 {
		p.log.Warn("oidc id token rejected", "err", err)
		redirectLoginError(w, r, "Sign-in failed: the identity token could not be verified.")
		return nil
	}
	var cl oidcClaims
	if err := idt.Claims(&cl); err != nil || cl.Subject == "" {
		redirectLoginError(w, r, "Sign-in failed: the identity token is incomplete.")
		return nil
	}
	subject := p.cfg.OIDC.Issuer + "#" + cl.Subject
	userID, err := p.oidcUser(ctx, subject, cl)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			redirectLoginError(w, r, he.Message)
			return nil
		}
		return internal(err)
	}
	si := p.signInFrom(r, flow.Client, flow.DeviceName, "oidc")
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) { return userID, nil })
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			redirectLoginError(w, r, he.Message)
			return nil
		}
		return internal(err)
	}
	p.setSessionCookie(w, r, is.Token)
	http.Redirect(w, r, flow.ReturnTo, http.StatusFound)
	return nil
}

// oidcUser finds the account for an OIDC identity: by subject, then by
// verified email (linking it), then — if POSTERN_OIDC_AUTO_REGISTER — a new member.
func (p *Platform) oidcUser(ctx context.Context, subject string, cl oidcClaims) (string, error) {
	var userID string
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE oidc_subject = ?`, subject))
		if err == nil {
			if u.Disabled {
				return errDisabled
			}
			userID = u.ID
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		email := normalizeEmail(cl.Email)
		verified := cl.EmailVerified != nil && *cl.EmailVerified
		if email == "" || !validEmail(email) || !verified {
			return httpx.Forbidden("Your sign-in provider did not confirm a verified email address for this account.")
		}
		u, err = getUserByEmail(ctx, tx, email)
		if err == nil {
			if u.OIDCSubject.Valid && u.OIDCSubject.String != subject {
				return httpx.Forbidden("This account is linked to a different single sign-on identity.")
			}
			if u.Disabled {
				return errDisabled
			}
			// Linking by email lets whoever controls that address at the
			// identity provider into the account (HS-02): only when the
			// administrator allows it, and never right after the account's
			// sign-in email was changed.
			if !p.cfg.OIDC.LinkByEmail {
				return httpx.Forbidden("An account for " + email + " already exists on this Hub but is not linked to single sign-on. Sign in with your password or passkey instead, or ask the administrator to allow linking accounts by email.")
			}
			if recent, err := emailChangedSince(ctx, tx, u.ID, time.Now().Add(-oidcLinkEmailCooldown)); err != nil {
				return err
			} else if recent {
				return httpx.Forbidden("The sign-in email of this account was changed recently, so it can't be linked to single sign-on yet. Sign in with your password or passkey instead.")
			}
			if _, err := tx.Exec(`UPDATE users SET oidc_subject = ?, updated_at = ? WHERE id = ?`, subject, store.Now(), u.ID); err != nil {
				return err
			}
			userID = u.ID
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if !p.cfg.OIDC.AutoRegister {
			return httpx.Forbidden("There is no account for " + email + " on this Hub. Ask the administrator for an invite.")
		}
		n, err := countUsers(ctx, tx)
		if err != nil {
			return err
		}
		if n == 0 {
			return errSetupNeeded
		}
		name := strings.TrimSpace(cl.Name)
		if name == "" {
			name = strings.TrimSpace(cl.PreferredUsername)
		}
		if name == "" {
			name, _, _ = strings.Cut(email, "@")
		}
		nu, err := p.createUser(ctx, tx, newUser{Email: email, Name: truncate(name, 100), Role: core.RoleMember, OIDCSubject: subject})
		if err != nil {
			return err
		}
		userID = nu.ID
		return nil
	})
	return userID, err
}

// oidcLinkEmailCooldown: after a sign-in email change, SSO identities are not
// linked to the account by email for this long.
const oidcLinkEmailCooldown = 7 * 24 * time.Hour

// emailChangedSince reports whether the user's sign-in email changed after t.
func emailChangedSince(ctx context.Context, q queryer, userID string, t time.Time) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM security_events WHERE user_id = ? AND kind = 'email_changed' AND at > ?`,
		userID, store.FormatTime(t)).Scan(&n)
	return n > 0, err
}
