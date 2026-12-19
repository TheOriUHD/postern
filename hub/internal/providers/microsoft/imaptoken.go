package microsoft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/providers/internal/restutil"
)

// IMAPTokenConfig configures IMAPTokenSource.
type IMAPTokenConfig struct {
	// TokenURL is the tenant's v2.0 token endpoint, e.g.
	// https://login.microsoftonline.com/common/oauth2/v2.0/token.
	TokenURL     string
	ClientID     string
	ClientSecret string // empty for public clients (device code flow)
	// RefreshToken is the mailbox's refresh token (the one Graph uses).
	RefreshToken string
	// Scopes asked for on every refresh (default IMAPScopes). Microsoft
	// issues one token per resource and picks one itself when the refresh
	// names no scope, so the Graph source passes the Graph scopes here too.
	Scopes []string
	// HTTPClient is used for token requests (nil = a default client).
	HTTPClient *http.Client
	// OnRefreshToken, if set, is called with the new refresh token whenever
	// Microsoft rotates it, so the caller can persist it. Calls are
	// serialized.
	OnRefreshToken func(refreshToken string)
}

// IMAPTokenSource returns a token source for Credentials.IMAPOAuth: it
// redeems the refresh token at TokenURL with scope IMAPScopes (Microsoft
// issues one token per resource, and golang.org/x/oauth2 sends no scope on
// refresh, which would yield a Graph token). Tokens are cached until shortly
// before they expire. Error responses come back as *oauth2.RetrieveError
// (invalid_grant / consent_required when the IMAP permission was never
// granted); network failures are plain errors.
func IMAPTokenSource(cfg IMAPTokenConfig) oauth2.TokenSource {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = restutil.NewHTTPClient()
	}
	return oauth2.ReuseTokenSource(nil, &imapRefresher{cfg: cfg, refresh: cfg.RefreshToken})
}

type imapRefresher struct {
	cfg     IMAPTokenConfig
	mu      sync.Mutex
	refresh string
}

func (r *imapRefresher) scopes() []string {
	if len(r.cfg.Scopes) > 0 {
		return r.cfg.Scopes
	}
	return IMAPScopes
}

type tokenResponse struct {
	AccessToken      string          `json:"access_token"`
	TokenType        string          `json:"token_type"`
	RefreshToken     string          `json:"refresh_token"`
	ExpiresIn        json.RawMessage `json:"expires_in"` // number (Entra ID) or string (some proxies)
	Scope            string          `json:"scope"`
	Error            string          `json:"error"`
	ErrorDescription string          `json:"error_description"`
}

func (r *imapRefresher) Token() (*oauth2.Token, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refresh == "" {
		return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant", ErrorDescription: "no refresh token"}
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {r.refresh},
		"client_id":     {r.cfg.ClientID},
		"scope":         {strings.Join(r.scopes(), " ")},
	}
	if r.cfg.ClientSecret != "" {
		form.Set("client_secret", r.cfg.ClientSecret)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := r.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("microsoft imap token: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("microsoft imap token: %w", err)
	}
	var tr tokenResponse
	jerr := json.Unmarshal(body, &tr)
	if resp.StatusCode < 200 || resp.StatusCode > 299 || tr.Error != "" {
		re := &oauth2.RetrieveError{Response: resp, ErrorCode: tr.Error, ErrorDescription: firstLine(tr.ErrorDescription)}
		if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
			re.Response = nil // an error object in a 200 is still a rejection
		}
		return nil, re
	}
	if jerr != nil {
		return nil, fmt.Errorf("microsoft imap token: decode response: %w", jerr)
	}
	if tr.AccessToken == "" {
		return nil, errors.New("microsoft imap token: response without access_token")
	}
	if tr.RefreshToken != "" && tr.RefreshToken != r.refresh {
		r.refresh = tr.RefreshToken
		if r.cfg.OnRefreshToken != nil {
			r.cfg.OnRefreshToken(tr.RefreshToken)
		}
	}
	tok := &oauth2.Token{AccessToken: tr.AccessToken, TokenType: tr.TokenType, RefreshToken: r.refresh}
	if secs := parseExpiresIn(tr.ExpiresIn); secs > 0 {
		tok.Expiry = time.Now().Add(time.Duration(secs) * time.Second)
	}
	if tr.Scope != "" {
		tok = tok.WithExtra(map[string]any{"scope": tr.Scope}) // the scopes the token has (Mailbox.extras)
	}
	return tok, nil
}

func parseExpiresIn(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var v int64
		if _, err := fmt.Sscan(s, &v); err == nil {
			return v
		}
	}
	return 0
}

// firstLine keeps the AADSTS code and summary of an error description
// (Entra appends trace and correlation IDs on further lines).
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
