package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
)

// Sentinel causes carried in (*httpx.Error).Err for Hub call failures, so
// callers can use errors.Is while handlers still get a protocol error.
var (
	// ErrHubUnreachable: the Hub could not be reached (network, DNS, TLS,
	// timeouts, or a gateway in front of it answering 502/503/504).
	ErrHubUnreachable = errors.New("clientmode: hub unreachable")
	// ErrHubUnauthorized: the Hub rejected the device token (401).
	ErrHubUnauthorized = errors.New("clientmode: hub token rejected")
)

// errUnreachable is the protocol error for an unreachable Hub (proxy and
// control-plane writes).
func errUnreachable(cause error) *httpx.Error {
	return &httpx.Error{Status: http.StatusServiceUnavailable, Code: httpx.CodeProviderError,
		Message: "Your Hub is unreachable", Err: errors.Join(ErrHubUnreachable, cause)}
}

func isUnreachable(err error) bool  { return errors.Is(err, ErrHubUnreachable) }
func isUnauthorized(err error) bool { return errors.Is(err, ErrHubUnauthorized) }

// hubClient calls the Hub API with the device's bearer token.
type hubClient struct {
	base  *url.URL // Hub base URL (scheme, host, optional path prefix)
	token string
	http  *http.Client // no overall timeout (streaming proxy); JSON calls use ctx deadlines
	ua    string
	// onUnauthorized is called (asynchronously) whenever the Hub answers 401
	// to an authenticated call; the engine then verifies the session.
	onUnauthorized func()
	// onLocked is called (asynchronously) when the Hub answers 423 "locked"
	// (zero-access: the user's data waits for a device to unlock it).
	onLocked func()
}

const hubCallTimeout = 30 * time.Second

func newHubTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

// urlFor joins the Hub base with an absolute API path (which may carry a query).
func (h *hubClient) urlFor(p string) string {
	return strings.TrimRight(h.base.String(), "/") + p
}

func (h *hubClient) newRequest(ctx context.Context, method, p string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.urlFor(p), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("X-MC-Client", "engine")
	req.Header.Set("Accept", "application/json")
	if h.ua != "" {
		req.Header.Set("User-Agent", h.ua)
	}
	return req, nil
}

// do sends req and converts transport failures and error responses into
// *httpx.Error values. On success the caller owns resp.Body.
func (h *hubClient) do(req *http.Request) (*http.Response, error) {
	resp, err := h.http.Do(req)
	if err != nil {
		if ctxErr := req.Context().Err(); ctxErr != nil && errors.Is(ctxErr, context.Canceled) {
			return nil, ctxErr
		}
		return nil, errUnreachable(err)
	}
	if resp.StatusCode < 400 {
		return resp, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return nil, h.errorFrom(resp, b)
}

func (h *hubClient) errorFrom(resp *http.Response, body []byte) *httpx.Error {
	var eb struct {
		Error *struct {
			Code    string          `json:"code"`
			Message string          `json:"message"`
			Details json.RawMessage `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &eb)
	if eb.Error == nil || eb.Error.Code == "" {
		if gatewayStatus(resp.StatusCode) {
			return errUnreachable(fmt.Errorf("hub gateway answered %d", resp.StatusCode))
		}
		code := httpx.CodeInternal
		if resp.StatusCode == http.StatusUnauthorized {
			code = httpx.CodeUnauthorized
		}
		e := &httpx.Error{Status: resp.StatusCode, Code: code, Message: fmt.Sprintf("Hub error (%d)", resp.StatusCode)}
		if resp.StatusCode == http.StatusUnauthorized {
			e.Err = ErrHubUnauthorized
			h.unauthorized()
		}
		return e
	}
	e := &httpx.Error{Status: resp.StatusCode, Code: eb.Error.Code, Message: eb.Error.Message}
	if eb.Error.Code == httpx.CodeLocked && h.onLocked != nil {
		go h.onLocked()
	}
	if len(eb.Error.Details) > 0 && string(eb.Error.Details) != "null" {
		e.Details = eb.Error.Details
	}
	if resp.StatusCode == http.StatusUnauthorized && eb.Error.Code == httpx.CodeUnauthorized {
		e.Err = ErrHubUnauthorized
		h.unauthorized()
	}
	return e
}

func (h *hubClient) unauthorized() {
	if h.onUnauthorized != nil {
		go h.onUnauthorized()
	}
}

// doJSON calls the Hub with an optional JSON body and decodes the JSON
// response into out (nil = discard).
func (h *hubClient) doJSON(ctx context.Context, method, p string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, hubCallTimeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := h.newRequest(ctx, method, p, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode hub response %s %s: %w", method, p, err)
	}
	return nil
}

// ─── typed Hub calls ───

// hubUser / hubDevice keep the protocol JSON verbatim plus the fields the
// engine needs.
type sessionInfo struct {
	User   json.RawMessage `json:"user"`
	Device json.RawMessage `json:"device"`
}

type sessionIDs struct {
	UserID   string
	Role     string
	DeviceID string
	Client   string
}

func (s sessionInfo) ids() (sessionIDs, error) {
	var u struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	}
	var d struct {
		ID     string `json:"id"`
		Client string `json:"client"`
	}
	if err := json.Unmarshal(s.User, &u); err != nil || u.ID == "" {
		return sessionIDs{}, fmt.Errorf("hub session: missing user")
	}
	if err := json.Unmarshal(s.Device, &d); err != nil || d.ID == "" {
		return sessionIDs{}, fmt.Errorf("hub session: missing device")
	}
	return sessionIDs{UserID: u.ID, Role: u.Role, DeviceID: d.ID, Client: d.Client}, nil
}

func (h *hubClient) session(ctx context.Context) (sessionInfo, error) {
	var si sessionInfo
	err := h.doJSON(ctx, http.MethodGet, "/api/v1/auth/session", nil, &si)
	return si, err
}

// hubChange is one Hub change-feed entry.
type hubChange struct {
	Seq    int64           `json:"seq"`
	Entity string          `json:"entity"`
	Op     string          `json:"op"`
	ID     string          `json:"id"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type changesPage struct {
	Cursor  int64       `json:"cursor"`
	Changes []hubChange `json:"changes"`
	HasMore bool        `json:"hasMore"`
}

func (h *hubClient) changes(ctx context.Context, cursor int64) (changesPage, error) {
	var p changesPage
	err := h.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/sync/changes?cursor=%d&limit=1000", cursor), nil, &p)
	return p, err
}

func (h *hubClient) bootstrap(ctx context.Context) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	err := h.doJSON(ctx, http.MethodGet, "/api/v1/sync/bootstrap", nil, &m)
	return m, err
}

func (h *hubClient) info(ctx context.Context) (json.RawMessage, error) {
	var m json.RawMessage
	err := h.doJSON(ctx, http.MethodGet, "/api/v1/info", nil, &m)
	return m, err
}

func (h *hubClient) vault(ctx context.Context) ([]vaultMailbox, error) {
	var out struct {
		Mailboxes []vaultMailbox `json:"mailboxes"`
	}
	err := h.doJSON(ctx, http.MethodGet, "/api/v1/vault/mailboxes", nil, &out)
	return out.Mailboxes, err
}

// ─── mailapi.ControlPlane ───

var _ mailapi.ControlPlane = (*Engine)(nil)

// markUpdateJSON encodes a MarkUpdate with protocol semantics: absent field =
// unchanged, null clears snoozedUntil / followUpAt (mailapi uses a pointer
// to "" for "clear").
func markUpdateJSON(u mailapi.MarkUpdate) map[string]any {
	m := map[string]any{"messageIdHeaders": nonNil(u.MessageIDHeaders)}
	if u.Pinned != nil {
		m["pinned"] = *u.Pinned
	}
	if u.Muted != nil {
		m["muted"] = *u.Muted
	}
	if u.Screened != nil {
		m["screened"] = *u.Screened
	}
	if u.NotifyReplies != nil {
		m["notifyReplies"] = *u.NotifyReplies
	}
	for k, v := range map[string]*string{"snoozedUntil": u.SnoozedUntil, "followUpAt": u.FollowUpAt} {
		if v == nil {
			continue
		}
		if *v == "" {
			m[k] = nil
		} else {
			m[k] = *v
		}
	}
	return m
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return make([]T, 0)
	}
	return s
}

// PutMarks implements mailapi.ControlPlane (POST {hub}/api/v1/marks).
func (e *Engine) PutMarks(ctx context.Context, updates []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	body := struct {
		Updates []map[string]any `json:"updates"`
	}{Updates: make([]map[string]any, 0, len(updates))}
	for _, u := range updates {
		body.Updates = append(body.Updates, markUpdateJSON(u))
	}
	var out struct {
		Marks []mailapi.Mark `json:"marks"`
	}
	if e.writeBehindNow() {
		return nil, e.queueControl(ctx, "/api/v1/marks", "marks", body)
	}
	wctx, cancel := context.WithTimeout(ctx, controlWait)
	defer cancel()
	if err := e.hub.doJSON(wctx, http.MethodPost, "/api/v1/marks", body, &out); err != nil {
		if isUnreachable(err) || slowHub(ctx, wctx) {
			return nil, e.queueControl(ctx, "/api/v1/marks", "marks", body)
		}
		return nil, err
	}
	e.kickPull()
	return nonNil(out.Marks), nil
}

// controlWait is how long a command that writes Hub-owned state (snooze, pin,
// mute, follow-up, sender decisions) waits for the Hub's answer. The command
// queue of the app is serial: while one such command waits, every archive
// and mark-read behind it stays pending. Past this the write goes behind
// (applied locally at once, sent in order by the replay loop), exactly as
// when the Hub is away. These writes set a state, so one that also reached
// the Hub late and is then replayed changes nothing.
const controlWait = 1500 * time.Millisecond

// slowHub reports that the call was given up after controlWait (and not
// because the caller went away).
func slowHub(ctx, wctx context.Context) bool {
	return ctx.Err() == nil && errors.Is(wctx.Err(), context.DeadlineExceeded)
}

// queueControl queues a Hub write made by mail-core (marks, senders) while
// the Hub is away; mail-core applies it locally on mailapi.ErrQueued.
func (e *Engine) queueControl(ctx context.Context, path, entity string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPost, Path: path, Body: b, Entity: entity}); err != nil {
		return err
	}
	return mailapi.ErrQueued
}

// PutSender implements mailapi.ControlPlane (POST {hub}/api/v1/senders).
func (e *Engine) PutSender(ctx context.Context, update mailapi.SenderUpdate) (mailapi.Sender, error) {
	var out mailapi.Sender
	if e.writeBehindNow() {
		return mailapi.Sender{}, e.queueControl(ctx, "/api/v1/senders", "senders", update)
	}
	wctx, cancel := context.WithTimeout(ctx, controlWait)
	defer cancel()
	if err := e.hub.doJSON(wctx, http.MethodPost, "/api/v1/senders", update, &out); err != nil {
		if isUnreachable(err) || slowHub(ctx, wctx) {
			return mailapi.Sender{}, e.queueControl(ctx, "/api/v1/senders", "senders", update)
		}
		return mailapi.Sender{}, err
	}
	e.kickPull()
	return out, nil
}

// Upload implements mailapi.ControlPlane: a multipart POST {hub}/api/v1/uploads
// (field "file"), streamed.
func (e *Engine) Upload(ctx context.Context, filename, contentType string, r io.Reader) (mailapi.Upload, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		hdr := textproto.MIMEHeader{}
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, quoteEscaper.Replace(filename)))
		hdr.Set("Content-Type", contentType)
		part, err := mw.CreatePart(hdr)
		if err == nil {
			_, err = io.Copy(part, r)
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	// Uploads can be large: no short deadline, only the caller's context.
	req, err := e.hub.newRequest(ctx, http.MethodPost, "/api/v1/uploads", pr)
	if err != nil {
		pr.CloseWithError(err)
		return mailapi.Upload{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := e.hub.do(req)
	if err != nil {
		pr.CloseWithError(err)
		return mailapi.Upload{}, err
	}
	defer resp.Body.Close()
	var out mailapi.Upload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return mailapi.Upload{}, fmt.Errorf("decode upload response: %w", err)
	}
	return out, nil
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"", "\r", "", "\n", "")

// HubJSON implements mailapi.ControlPlane: any Hub API call with the device token.
func (e *Engine) HubJSON(ctx context.Context, method, path string, body, out any) error {
	if !strings.HasPrefix(path, "/api/") {
		return fmt.Errorf("clientmode: HubJSON path must start with /api/, got %q", path)
	}
	err := e.hub.doJSON(ctx, method, path, body, out)
	if err == nil && method != http.MethodGet && method != http.MethodHead {
		e.kickPull()
	}
	return err
}
