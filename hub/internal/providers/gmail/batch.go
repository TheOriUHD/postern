package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

type partResult struct {
	msg *apiMessage
	err error
	// retryAfter is set only when the part carried an explicit Retry-After
	// header (rate-limited parts usually don't; the budget then backs off on
	// its own).
	retryAfter time.Duration
}

// errPartsLimited: a batch went through but some of its parts were
// rate-limited (not a success for the budget's back-off).
var errPartsLimited = errors.New("gmail: batch parts rate limited")

// getMetadata fetches format=metadata for ids through the batch endpoint.
// It returns the messages found and the ids that no longer exist (404).
// Each batch takes its units from the budget first; rate-limited parts pause
// the budget and are fetched again, other failed parts are retried a few
// times with back-off.
func (a *Adapter) getMetadata(ctx context.Context, ids []string) (map[string]*apiMessage, map[string]bool, error) {
	found := make(map[string]*apiMessage, len(ids))
	missing := make(map[string]bool)
	pending := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			pending = append(pending, id)
		}
	}
	limit := maxThrottleWaitBackground
	if a.priority(ctx) == prioInteractive {
		limit = maxThrottleWaitInteractive
	}
	cost := unitCost(http.MethodGet, "/messages/id")
	var paused time.Duration
	for attempt := 0; len(pending) > 0; {
		var (
			retry    []string
			retryErr error
			limited  bool
			wait     time.Duration
		)
		for start := 0; start < len(pending); start += batchGetChunk {
			chunk := pending[start:min(start+batchGetChunk, len(pending))]
			var results []partResult
			err := a.metered(ctx, cost*len(chunk), func() error {
				var err error
				if results, err = a.batchGet(ctx, chunk); err != nil {
					return err
				}
				for _, r := range results {
					if isRateLimited(r.err) {
						return errPartsLimited
					}
				}
				return nil
			})
			if err != nil && !errors.Is(err, errPartsLimited) {
				return nil, nil, err
			}
			for i, r := range results {
				id := chunk[i]
				switch {
				case r.err == nil:
					found[id] = r.msg
				case restutil.IsStatus(r.err, http.StatusNotFound):
					missing[id] = true
				case provider.IsAuthError(r.err):
					return nil, nil, r.err
				case provider.IsPermanent(r.err):
					// e.g. 400 invalid id: nothing to fetch, treat as gone.
					a.log.Debug("gmail: skipping message", "id", id, "err", r.err)
					missing[id] = true
				default:
					if ra, ok := provider.RetryAfter(r.err); ok && ra >= time.Hour {
						return nil, nil, r.err // daily limit
					}
					retry = append(retry, id)
					retryErr = r.err
					if isRateLimited(r.err) {
						limited = true
						wait = max(wait, r.retryAfter)
					}
				}
			}
		}
		if len(retry) == 0 {
			break
		}
		if limited {
			// The next metered call waits out the pause.
			d := a.quota.throttled(wait)
			if paused += d; paused > limit {
				return nil, nil, &provider.RateLimitError{RetryAfter: d, Err: retryErr}
			}
		} else {
			if attempt >= maxBatchRetries {
				return nil, nil, retryErr
			}
			if err := a.sleep(ctx, time.Second<<attempt); err != nil {
				return nil, nil, err
			}
			attempt++
		}
		pending = retry
	}
	return found, missing, nil
}

func isRateLimited(err error) bool {
	_, ok := provider.RetryAfter(err)
	return ok
}

// batchGet sends one batch request with a messages.get call per id and
// returns one result per id (same order).
func (a *Adapter) batchGet(ctx context.Context, ids []string) ([]partResult, error) {
	var out []partResult
	err := restutil.RetryUnauthorized(a.ts, func() error {
		var err error
		out, err = a.batchGetOnce(ctx, ids)
		return err
	})
	return out, err
}

func (a *Adapter) batchGetOnce(ctx context.Context, ids []string) ([]partResult, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	q := metadataQuery().Encode()
	for i, id := range ids {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Type", "application/http")
		h.Set("Content-ID", "<item"+strconv.Itoa(i)+">")
		pw, err := w.CreatePart(h)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(pw, "GET %s/messages/%s?%s HTTP/1.1\r\n\r\n", apiPrefix, url.PathEscape(id), q)
	}
	if err := w.Close(); err != nil {
		return nil, err
	}

	ctx, cancel := restutil.WithTimeout(ctx, 0)
	defer cancel()
	req, err := a.newRequest(ctx, http.MethodPost, a.baseURL+batchPath, &buf, "multipart/mixed; boundary="+w.Boundary())
	if err != nil {
		return nil, err
	}
	req.Header.Del("Accept") // the response is multipart/mixed
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, transportError(http.MethodPost, batchPath, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, a.apiError(resp)
	}
	mt, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mt, "multipart/") || params["boundary"] == "" {
		return nil, fmt.Errorf("gmail: unexpected batch response content type %q", resp.Header.Get("Content-Type"))
	}

	results := make([]partResult, len(ids))
	got := make([]bool, len(ids))
	mr := multipart.NewReader(resp.Body, params["boundary"])
	for ordinal := 0; ; ordinal++ {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("gmail: read batch response: %w", err)
		}
		idx := contentIndex(part.Header.Get("Content-ID"), ordinal)
		inner, err := http.ReadResponse(bufio.NewReader(part), nil)
		if err != nil {
			return nil, fmt.Errorf("gmail: malformed batch part: %w", err)
		}
		body, rerr := io.ReadAll(io.LimitReader(inner.Body, 32<<20))
		inner.Body.Close()
		if idx < 0 || idx >= len(ids) || got[idx] {
			continue
		}
		got[idx] = true
		if rerr != nil {
			results[idx] = partResult{err: fmt.Errorf("gmail: read batch part: %w", rerr)}
			continue
		}
		if inner.StatusCode < 200 || inner.StatusCode > 299 {
			if len(body) > restutil.MaxErrorBody {
				body = body[:restutil.MaxErrorBody]
			}
			pr := partResult{err: mapAPIError(inner, body, a.now())}
			if inner.Header.Get("Retry-After") != "" {
				pr.retryAfter = restutil.ParseRetryAfter(inner.Header, a.now(), time.Second)
			}
			results[idx] = pr
			continue
		}
		var m apiMessage
		if err := json.Unmarshal(body, &m); err != nil {
			results[idx] = partResult{err: fmt.Errorf("gmail: decode batch part: %w", err)}
			continue
		}
		if m.ID == "" {
			m.ID = ids[idx]
		}
		results[idx] = partResult{msg: &m}
	}
	for i := range results {
		if !got[i] {
			results[i] = partResult{err: errors.New("gmail: batch response is missing an item")}
		}
	}
	return results, nil
}

// contentIndex parses "<response-item12>" → 12; falls back to the part's
// position when the header is missing or unparsable.
func contentIndex(cid string, ordinal int) int {
	cid = strings.Trim(strings.TrimSpace(cid), "<>")
	if i := strings.LastIndex(cid, "item"); i >= 0 {
		if n, err := strconv.Atoi(cid[i+len("item"):]); err == nil {
			return n
		}
	}
	return ordinal
}
