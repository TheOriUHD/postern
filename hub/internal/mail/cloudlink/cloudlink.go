// Package cloudlink puts a large mail attachment into the user's own cloud
// storage (OneDrive through Microsoft Graph, or Google Drive) and returns a
// view-only share link, so the composer can send a link instead of the file.
//
// Uploads are streamed in chunks: at most one chunk (about 10 MiB) is held in
// memory at a time and nothing is written to disk. Files up to MaxSize (2 GiB)
// are accepted. A failed or cancelled upload deletes its upload session on a
// best-effort basis.
package cloudlink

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
)

// Link is a share link to an uploaded file.
type Link struct {
	URL   string
	Scope string // "anyone" (anyone with the link) or "organization" (only people in the tenant)
}

// HTTPError is a non-2xx provider answer.
type HTTPError struct {
	Status        int
	Code, Message string
}

func (e *HTTPError) Error() string {
	s := fmt.Sprintf("cloudlink: HTTP %d", e.Status)
	if e.Code != "" {
		s += " " + e.Code
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// MaxSize is the largest file that can be uploaded.
const MaxSize = 2 << 30 // 2 GiB

// ErrTooLarge is returned for files larger than MaxSize.
var ErrTooLarge = errors.New("cloudlink: file larger than 2 GB")

// Tunables; tests make them small.
var (
	maxSize       int64 = MaxSize
	oneDriveChunk       = 32 * 320 << 10 // 10 MiB, a multiple of 320 KiB
	gdriveChunk         = 8 << 20        // 8 MiB, a multiple of 256 KiB
	chunkTimeout        = 2 * time.Minute
	jsonTimeout         = 30 * time.Second
	cancelTimeout       = 10 * time.Second
	retryDelay          = time.Second
	chunkRetries        = 3
)

const maxErrBody = 64 << 10

// httpError maps a provider error body (Graph {"error":{"code","message"}} or
// Google {"error":{"code","message","errors":[{"reason"}]}}) into *HTTPError.
func httpError(status int, body []byte) *HTTPError {
	e := &HTTPError{Status: status}
	var v struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &v) == nil && len(v.Error) > 0 {
		var o struct {
			Code    json.RawMessage `json:"code"`
			Message string          `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		}
		if json.Unmarshal(v.Error, &o) == nil {
			e.Message = o.Message
			if len(o.Errors) > 0 && o.Errors[0].Reason != "" {
				e.Code = o.Errors[0].Reason
			} else {
				var s string
				if json.Unmarshal(o.Code, &s) == nil {
					e.Code = s
				}
			}
		} else {
			var s string
			if json.Unmarshal(v.Error, &s) == nil {
				e.Code = s
			}
		}
	}
	if e.Message == "" {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg == "" || strings.HasPrefix(msg, "{") || strings.HasPrefix(msg, "<") {
			msg = http.StatusText(status)
		}
		e.Message = msg
	}
	return e
}

// doJSON sends a small JSON request (body may be nil) and decodes a 2xx answer
// into out (may be nil). It returns the response headers.
func doJSON(ctx context.Context, c *http.Client, method, u string, body any, hdr map[string]string, out any) (http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, jsonTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, httpError(resp.StatusCode, b)
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return nil, fmt.Errorf("cloudlink: bad answer from %s: %w", method, err)
		}
	}
	return resp.Header, nil
}

// chunkResult is the answer to a chunk PUT.
type chunkResult struct {
	status int
	header http.Header
	body   []byte
}

// putChunk PUTs one in-memory chunk, retrying on 5xx and network errors.
func putChunk(ctx context.Context, c *http.Client, u string, data []byte, contentRange string) (chunkResult, error) {
	var lastErr error
	for attempt := 0; attempt <= chunkRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return chunkResult{}, ctx.Err()
			case <-time.After(retryDelay * time.Duration(attempt)):
			}
		}
		res, err := putOnce(ctx, c, u, data, contentRange)
		if err != nil {
			if ctx.Err() != nil {
				return chunkResult{}, ctx.Err()
			}
			lastErr = err
			continue
		}
		if res.status >= 500 {
			lastErr = httpError(res.status, res.body)
			continue
		}
		return res, nil
	}
	return chunkResult{}, lastErr
}

func putOnce(ctx context.Context, c *http.Client, u string, data []byte, contentRange string) (chunkResult, error) {
	ctx, cancel := context.WithTimeout(ctx, chunkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(data))
	if err != nil {
		return chunkResult{}, err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Range", contentRange)
	resp, err := c.Do(req)
	if err != nil {
		return chunkResult{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
	if err != nil {
		return chunkResult{}, err
	}
	return chunkResult{status: resp.StatusCode, header: resp.Header, body: b}, nil
}

// cancelUpload deletes an upload session, best effort, with a fresh context so
// it also runs after the caller's context was cancelled.
func cancelUpload(c *http.Client, u string) {
	ctx, cancel := context.WithTimeout(context.Background(), cancelTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return
	}
	if resp, err := c.Do(req); err == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrBody))
		resp.Body.Close()
	}
}

// isLocalHost reports whether u points at the loopback host (tests).
func isLocalHost(u *url.URL) bool {
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func shortRead(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return errors.New("cloudlink: file ended before its announced size")
	}
	return fmt.Errorf("cloudlink: reading file: %w", err)
}

func cleanControl(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}
