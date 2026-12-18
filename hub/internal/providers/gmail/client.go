package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// apiURL builds an absolute URL for a users/me API path.
func (a *Adapter) apiURL(path string, q url.Values) string {
	u := a.baseURL + apiPrefix + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// newRequest creates an authorized request. The access token is fetched per
// request so refreshed tokens are picked up.
func (a *Adapter) newRequest(ctx context.Context, method, rawURL string, body io.Reader, contentType string) (*http.Request, error) {
	tok, err := restutil.AccessToken(a.ts)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, fmt.Errorf("gmail: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

// call performs a JSON call against a users/me path. in (if non-nil) is
// JSON-encoded as the body; out (if non-nil) receives the decoded response.
func (a *Adapter) call(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var (
		body io.Reader
		ct   string
	)
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("gmail: encode request: %w", err)
		}
		body = bytes.NewReader(b)
		ct = "application/json; charset=UTF-8"
	}
	return a.do(ctx, method, a.apiURL(path, q), path, body, ct, out, 0)
}

// do executes a request with a bounded timeout and maps errors. label is a
// short description used in error messages (never the full URL, which may
// carry search queries); it is also the path that prices the call.
//
// Every request first takes its quota units from the user's budget
// (quota.go). A rate-limit answer pauses the budget and the request is sent
// again (Google rejected it, so even a send is safe to repeat) until the
// pauses of this call exceed maxThrottleWait.
func (a *Adapter) do(ctx context.Context, method, rawURL, label string, body io.Reader, ct string, out any, timeout time.Duration) error {
	var payload []byte
	if body != nil {
		b, err := io.ReadAll(body)
		if err != nil {
			return fmt.Errorf("gmail: read request body: %w", err)
		}
		payload = b
	}
	return a.metered(ctx, unitCost(method, label), func() error {
		return restutil.RetryUnauthorized(a.ts, func() error {
			var r io.Reader
			if payload != nil {
				r = bytes.NewReader(payload)
			}
			return a.doOnce(ctx, method, rawURL, label, r, ct, out, timeout)
		})
	})
}

// priority is the budget priority of a call made with ctx: what the adapter
// set itself (Sync), else background when the engine marked ctx so, else
// interactive.
func (a *Adapter) priority(ctx context.Context) priority {
	if p, ok := ctx.Value(prioKey{}).(priority); ok {
		return p
	}
	if provider.IsBackground(ctx) {
		return prioBackground
	}
	return prioInteractive
}

// metered runs attempt under the user's budget, repeating it after
// rate-limit answers (see do).
func (a *Adapter) metered(ctx context.Context, cost int, attempt func() error) error {
	p := a.priority(ctx)
	limit := maxThrottleWaitBackground
	if p == prioInteractive {
		limit = maxThrottleWaitInteractive
	}
	var paused time.Duration
	for {
		release, err := a.quota.acquire(ctx, cost, p)
		if err != nil {
			return err
		}
		err = attempt()
		release()
		var rl *provider.RateLimitError
		if !errors.As(err, &rl) {
			if err == nil {
				a.quota.succeeded()
			}
			return err
		}
		if rl.RetryAfter >= time.Hour {
			return err // daily limit: nothing to wait for here
		}
		d := a.quota.throttled(rl.RetryAfter)
		paused += d
		if paused > limit {
			return &provider.RateLimitError{RetryAfter: d, Err: rl.Err}
		}
		a.log.Debug("gmail: rate limited; pausing", "for", d.Round(time.Millisecond))
	}
}

// doOnce sends one request.
func (a *Adapter) doOnce(ctx context.Context, method, rawURL, label string, body io.Reader, ct string, out any, timeout time.Duration) error {
	ctx, cancel := restutil.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := a.newRequest(ctx, method, rawURL, body, ct)
	if err != nil {
		return err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return transportError(method, label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return a.apiError(resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("gmail: %s %s: decode response: %w", method, label, err)
	}
	return nil
}

// transportError strips the URL from *url.Error (it may contain a search
// query) and keeps the error retryable.
func transportError(method, label string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("gmail: %s %s: %w", method, label, err)
}

func (a *Adapter) apiError(resp *http.Response) error {
	return mapAPIError(resp, restutil.ReadErrorBody(resp), a.now())
}

// googleError is the standard Google API error envelope.
type googleError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
		Errors  []struct {
			Domain  string `json:"domain"`
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"error"`
}

// mapAPIError converts a non-2xx Gmail response into the provider error
// taxonomy. body is the (bounded) error body.
func mapAPIError(resp *http.Response, body []byte, now time.Time) error {
	var ge googleError
	_ = json.Unmarshal(body, &ge)
	reason := ""
	for _, e := range ge.Error.Errors {
		if e.Reason != "" {
			reason = e.Reason
			break
		}
	}
	code := reason
	if code == "" {
		code = ge.Error.Status
	}
	herr := &restutil.HTTPError{Status: resp.StatusCode, Code: code, Message: truncate(ge.Error.Message, 200)}
	switch resp.StatusCode {
	case http.StatusForbidden, http.StatusTooManyRequests:
		switch reason {
		case "rateLimitExceeded", "userRateLimitExceeded", "quotaExceeded", "concurrentLimitExceeded", "limitExceeded":
			return &provider.RateLimitError{RetryAfter: retryAfter(resp.Header, now), Err: herr}
		case "dailyLimitExceeded":
			return &provider.RateLimitError{RetryAfter: time.Hour, Err: herr}
		}
		if resp.StatusCode == http.StatusForbidden {
			if ge.Error.Status == "RESOURCE_EXHAUSTED" {
				return &provider.RateLimitError{RetryAfter: retryAfter(resp.Header, now), Err: herr}
			}
			// insufficientPermissions, accessNotConfigured (API disabled in the
			// Cloud project), domainPolicy, ...: the user must fix the grant.
			return &provider.AuthError{Err: herr}
		}
	}
	return restutil.MapStatus(resp, herr, now)
}

// retryAfter is Google's Retry-After, or 0 when it sent none (Gmail usually
// doesn't for per-minute limits): the caller then backs off on its own,
// starting small, instead of a fixed guess.
func retryAfter(h http.Header, now time.Time) time.Duration {
	if strings.TrimSpace(h.Get("Retry-After")) == "" {
		return 0
	}
	return restutil.ParseRetryAfter(h, now, time.Second)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
