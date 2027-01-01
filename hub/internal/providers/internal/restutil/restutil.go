// Package restutil holds small helpers shared by the REST-based provider
// adapters (Gmail API, Microsoft Graph, JMAP) and autodiscovery: a default
// HTTP client, OAuth token retrieval with error mapping, Retry-After parsing
// and mapping of HTTP status codes to provider error types.
//
// Nothing here logs request or response bodies; callers must not either.
package restutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// DefaultTimeout bounds a single API request when the caller's context has no
// earlier deadline.
const DefaultTimeout = 60 * time.Second

// MaxErrorBody limits how much of an error response is read (for the error
// message; never logged with credentials).
const MaxErrorBody = 4 << 10

// NewHTTPClient returns an *http.Client with sane timeouts for API traffic.
func NewHTTPClient() *http.Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           provider.Dialer(15*time.Second, 30*time.Second).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 45 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Minute}
}

// ClientOr returns c, or a default client when c is nil.
func ClientOr(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return NewHTTPClient()
}

// AccessToken fetches a token from ts and maps failures: an OAuth error
// response from the token endpoint (invalid_grant, revoked consent, ...)
// becomes *provider.AuthError; network problems stay retryable.
func AccessToken(ts oauth2.TokenSource) (string, error) {
	if ts == nil {
		return "", &provider.AuthError{Err: errors.New("no OAuth token source configured")}
	}
	tok, err := ts.Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) {
			if re.Response != nil && re.Response.StatusCode >= 500 {
				return "", fmt.Errorf("token endpoint: %w", err)
			}
			code := re.ErrorCode
			if code == "" {
				code = "token refresh rejected"
			}
			return "", &provider.AuthError{Err: errors.New("oauth: " + code)}
		}
		return "", fmt.Errorf("oauth token: %w", err)
	}
	if tok == nil || tok.AccessToken == "" {
		return "", &provider.AuthError{Err: errors.New("oauth: empty access token")}
	}
	return tok.AccessToken, nil
}

// ParseRetryAfter reads a Retry-After header (delta-seconds or HTTP date).
// It returns def when the header is missing or invalid and clamps the result
// to [1s, 1h].
func ParseRetryAfter(h http.Header, now time.Time, def time.Duration) time.Duration {
	d := def
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if secs, err := strconv.Atoi(v); err == nil {
			d = time.Duration(secs) * time.Second
		} else if t, err := http.ParseTime(v); err == nil {
			d = t.Sub(now)
		}
	}
	if d < time.Second {
		d = time.Second
	}
	if d > time.Hour {
		d = time.Hour
	}
	return d
}

// HTTPError is a non-2xx API response. Message is a short, provider-supplied
// error description (never the request body).
type HTTPError struct {
	Status  int
	Code    string // provider error code/reason if parsed by the caller
	Message string
}

func (e *HTTPError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "http %d", e.Status)
	if e.Code != "" {
		b.WriteString(" ")
		b.WriteString(e.Code)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	return b.String()
}

// Refusal is the provider's own answer, for text shown to a person.
func (e *HTTPError) Refusal() (status int, message string) { return e.Status, e.Message }

// ReadErrorBody reads at most MaxErrorBody bytes of resp.Body.
func ReadErrorBody(resp *http.Response) []byte {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBody))
	return b
}

// MapStatus converts an HTTP error into the provider error taxonomy:
//
//	401                → *provider.AuthError
//	404, 410           → *provider.PermanentError
//	429, 503           → *provider.RateLimitError (Retry-After honoured)
//	other 4xx          → *provider.PermanentError
//	5xx / others       → plain (retryable) error
//
// Callers with provider-specific semantics (e.g. Gmail 403 rateLimitExceeded)
// should handle those cases before calling MapStatus.
func MapStatus(resp *http.Response, herr *HTTPError, now time.Time) error {
	switch {
	case herr.Status == http.StatusUnauthorized:
		return &provider.AuthError{Err: herr}
	case herr.Status == http.StatusTooManyRequests || herr.Status == http.StatusServiceUnavailable:
		var h http.Header
		if resp != nil {
			h = resp.Header
		}
		return &provider.RateLimitError{RetryAfter: ParseRetryAfter(h, now, 30*time.Second), Err: herr}
	case herr.Status == http.StatusNotFound || herr.Status == http.StatusGone:
		return &provider.PermanentError{Err: herr}
	case herr.Status == http.StatusRequestTimeout:
		return herr
	case herr.Status >= 400 && herr.Status < 500:
		return &provider.PermanentError{Err: herr}
	default:
		return herr
	}
}

// WithTimeout derives a context bounded by DefaultTimeout unless ctx already
// has an earlier deadline.
func WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		d = DefaultTimeout
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < d {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// IsStatus reports whether err wraps an *HTTPError with the given status.
func IsStatus(err error, status int) bool {
	var h *HTTPError
	return errors.As(err, &h) && h.Status == status
}

// Unauthorized reports whether err is the provider's HTTP 401.
func Unauthorized(err error) bool {
	var h *HTTPError
	return errors.As(err, &h) && h.Status == http.StatusUnauthorized
}

// RetryUnauthorized runs call, and once more after a 401 with a fresh access
// token (when ts can drop its cached one). Only a second 401 means the
// sign-in itself is no longer accepted.
func RetryUnauthorized(ts oauth2.TokenSource, call func() error) error {
	err := call()
	if err == nil || !Unauthorized(err) {
		return err
	}
	inv, ok := ts.(provider.TokenInvalidator)
	if !ok {
		return err
	}
	inv.InvalidateToken()
	return call()
}
