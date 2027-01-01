package microsoft

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// preferImmutable makes Graph return immutable item IDs.
const preferImmutable = `IdType="ImmutableId"`

// preferHeader joins Prefer values (RFC 7240 allows a comma-separated list).
func preferHeader(extra ...string) string {
	parts := []string{preferImmutable}
	for _, e := range extra {
		if e != "" {
			parts = append(parts, e)
		}
	}
	return strings.Join(parts, ", ")
}

// resolve turns a relative API path ("/me/...") or an absolute next/delta
// link into a full URL. Absolute links must point at the configured Graph
// origin so a tampered state can never send the bearer token elsewhere.
func (a *Adapter) resolve(p string) (string, error) {
	if strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "http://") {
		if p != a.origin && !strings.HasPrefix(p, a.origin+"/") {
			return "", &provider.PermanentError{Err: errors.New("microsoft: refusing link outside the Graph endpoint")}
		}
		return p, nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return a.base + a.userPath(p), nil
}

// userPath points "/me..." paths at the adapter's mailbox (Config.GraphUser);
// "/~me..." always means the signed-in user's own mailbox.
func (a *Adapter) userPath(p string) string {
	switch {
	case strings.HasPrefix(p, "/~me"):
		return "/" + p[2:]
	case a.root != "" && a.root != "/me" && (p == "/me" || strings.HasPrefix(p, "/me/") || strings.HasPrefix(p, "/me?")):
		return a.root + p[3:]
	}
	return p
}

// request performs one API call and returns the (size-limited) response
// body. Non-2xx responses are mapped to provider error types.
func (a *Adapter) request(ctx context.Context, method, p string, body []byte, contentType string, limit int64, prefer ...string) ([]byte, http.Header, error) {
	var (
		data []byte
		hdr  http.Header
	)
	err := restutil.RetryUnauthorized(a.cfg.Creds.OAuth, func() error {
		var err error
		data, hdr, err = a.requestOnce(ctx, method, p, body, contentType, limit, prefer...)
		return err
	})
	return data, hdr, err
}

func (a *Adapter) requestOnce(ctx context.Context, method, p string, body []byte, contentType string, limit int64, prefer ...string) ([]byte, http.Header, error) {
	u, err := a.resolve(p)
	if err != nil {
		return nil, nil, err
	}
	token, err := restutil.AccessToken(a.cfg.Creds.OAuth)
	if err != nil {
		return nil, nil, err
	}
	timeout := requestTimeout
	if limit > 64<<20 {
		timeout = 5 * time.Minute // large raw downloads
	}
	ctx, cancel := restutil.WithTimeout(ctx, timeout)
	defer cancel()

	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Prefer", preferHeader(prefer...))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return nil, nil, fmt.Errorf("microsoft: %s request: %w", method, ctx.Err())
		}
		return nil, nil, fmt.Errorf("microsoft: %s request failed: %w", method, scrubURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.Header, mapError(resp.StatusCode, resp.Header, restutil.ReadErrorBody(resp), a.now())
	}
	if limit <= 0 {
		limit = 64 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.Header, fmt.Errorf("microsoft: reading response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, resp.Header, &provider.PermanentError{Err: fmt.Errorf("microsoft: response larger than %d bytes: %w", limit, errResponseTooLarge)}
	}
	return data, resp.Header, nil
}

var errResponseTooLarge = errors.New("response too large")

// scrubURLError drops the URL (which may carry delta tokens) from net/url
// errors so they can be logged safely.
func scrubURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func (a *Adapter) getJSON(ctx context.Context, p string, out any, prefer ...string) error {
	data, _, err := a.request(ctx, http.MethodGet, p, nil, "", 0, prefer...)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("microsoft: decoding response: %w", err)
	}
	return nil
}

func (a *Adapter) sendJSON(ctx context.Context, method, p string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	data, _, err := a.request(ctx, method, p, body, "application/json", 0)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("microsoft: decoding response: %w", err)
	}
	return nil
}

// graphErrorBody is Graph's error envelope.
type graphErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Codes on 403 that mean throttling rather than missing permissions.
func isThrottleCode(code string) bool {
	c := strings.ToLower(code)
	return strings.Contains(c, "throttl") || strings.Contains(c, "concurrency") ||
		c == "activitylimitreached" || c == "toomanyrequests"
}

// Codes on 403 that are permanent but unrelated to credentials.
var permanent403 = map[string]bool{
	"errorcannotdeleteobject":       true,
	"errorquotaexceeded":            true,
	"errorsendasdenied":             true,
	"errormessagesizeexceeded":      true,
	"errormessagesubmissionblocked": true,
	"errorsubmissionquotaexceeded":  true,
	"errorrecipientlimitexceeded":   true,
}

// mapError converts a Graph error response into the provider taxonomy.
func mapError(status int, h http.Header, body []byte, now time.Time) error {
	var eb graphErrorBody
	_ = json.Unmarshal(body, &eb)
	msg := eb.Error.Message
	if len(msg) > 200 {
		msg = msg[:200]
	}
	herr := &restutil.HTTPError{Status: status, Code: eb.Error.Code, Message: msg}
	resp := &http.Response{StatusCode: status, Header: h}
	if h == nil {
		resp.Header = http.Header{}
	}
	switch status {
	case http.StatusForbidden:
		switch {
		case isThrottleCode(herr.Code):
			return &provider.RateLimitError{RetryAfter: restutil.ParseRetryAfter(resp.Header, now, 60*time.Second), Err: herr}
		case permanent403[strings.ToLower(herr.Code)]:
			return &provider.PermanentError{Err: herr}
		default:
			return &provider.AuthError{Err: herr}
		}
	case http.StatusInsufficientStorage:
		return &provider.PermanentError{Err: herr}
	case http.StatusGatewayTimeout, http.StatusBadGateway, http.StatusInternalServerError:
		return herr
	}
	return restutil.MapStatus(resp, herr, now)
}

// errCode returns the Graph error code wrapped in err, if any.
func errCode(err error) (int, string) {
	var h *restutil.HTTPError
	if errors.As(err, &h) {
		return h.Status, h.Code
	}
	return 0, ""
}

// isNotFound reports whether err is a Graph "item not found".
func isNotFound(err error) bool {
	st, code := errCode(err)
	return st == http.StatusNotFound || strings.EqualFold(code, "ErrorItemNotFound")
}

// isSyncReset reports whether err means the delta token is no longer valid.
func isSyncReset(err error) bool {
	st, code := errCode(err)
	if st == http.StatusGone {
		return true
	}
	switch strings.ToLower(code) {
	case "syncstatenotfound", "syncstateinvalid", "resyncrequired", "errorinvalidsyncstatedata", "errorinvalidsyncstate":
		return true
	}
	return false
}

// --- JSON $batch ---------------------------------------------------------

type batchRequest struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

type batchResponse struct {
	ID      string            `json:"id"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

// batchResult is the outcome of one request inside a $batch.
type batchResult struct {
	Status int
	Body   json.RawMessage
	Err    error // mapped provider error for non-2xx
}

// newBatchRequest builds a $batch item for a relative path ("/me/...").
func newBatchRequest(method, p string, body any) batchRequest {
	h := map[string]string{"Prefer": preferImmutable}
	if body != nil {
		h["Content-Type"] = "application/json"
	}
	return batchRequest{Method: method, URL: p, Headers: h, Body: body}
}

// batch runs requests through POST /$batch in chunks of batchLimit and
// returns one result per request, in order. Inner 429/503 responses with a
// short Retry-After are retried a couple of times; longer ones are returned
// as RateLimitError results. An error is returned only when a whole batch
// call fails.
func (a *Adapter) batch(ctx context.Context, reqs []batchRequest) ([]batchResult, error) {
	results := make([]batchResult, len(reqs))
	pending := make([]int, len(reqs))
	for i := range reqs {
		pending[i] = i
	}
	for attempt := 0; len(pending) > 0; attempt++ {
		var retry []int
		var wait time.Duration
		for start := 0; start < len(pending); start += batchLimit {
			end := start + batchLimit
			if end > len(pending) {
				end = len(pending)
			}
			chunk := pending[start:end]
			items := make([]batchRequest, len(chunk))
			for j, idx := range chunk {
				items[j] = reqs[idx]
				items[j].ID = strconv.Itoa(idx)
				items[j].URL = a.userPath(items[j].URL)
			}
			body, err := json.Marshal(map[string]any{"requests": items})
			if err != nil {
				return nil, err
			}
			data, _, err := a.request(ctx, http.MethodPost, "/$batch", body, "application/json", 0)
			if err != nil {
				return nil, err
			}
			var out struct {
				Responses []batchResponse `json:"responses"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, fmt.Errorf("microsoft: decoding $batch response: %w", err)
			}
			seen := make(map[int]bool, len(chunk))
			for _, r := range out.Responses {
				idx, err := strconv.Atoi(r.ID)
				if err != nil || idx < 0 || idx >= len(reqs) {
					continue
				}
				seen[idx] = true
				res := batchResult{Status: r.Status, Body: r.Body}
				if r.Status < 200 || r.Status > 299 {
					h := http.Header{}
					for k, v := range r.Headers {
						h.Set(k, v)
					}
					res.Err = mapError(r.Status, h, r.Body, a.now())
					if d, ok := provider.RetryAfter(res.Err); ok && attempt < 2 && d <= 2*time.Second {
						retry = append(retry, idx)
						if d > wait {
							wait = d
						}
					}
				}
				results[idx] = res
			}
			for _, idx := range chunk {
				if !seen[idx] {
					results[idx] = batchResult{Err: errors.New("microsoft: $batch response missing an item")}
				}
			}
		}
		if len(retry) == 0 {
			break
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
		pending = retry
	}
	return results, nil
}
