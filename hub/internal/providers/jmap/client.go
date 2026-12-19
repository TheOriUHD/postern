package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Capability URNs.
const (
	capCore       = "urn:ietf:params:jmap:core"
	capMail       = "urn:ietf:params:jmap:mail"
	capSubmission = "urn:ietf:params:jmap:submission"
)

var (
	usingMail   = []string{capCore, capMail}
	usingSubmit = []string{capCore, capMail, capSubmission}
)

// Size limits for responses we read into memory.
const (
	maxSessionBody  = 1 << 20   // 1 MiB
	maxAPIBody      = 128 << 20 // 128 MiB (large Email/get pages)
	maxRawMessage   = 256 << 20 // 256 MiB
	maxUploadResult = 64 << 10
)

// Defaults when the server does not advertise core limits.
const (
	defaultMaxObjectsInGet   = 500
	defaultMaxObjectsInSet   = 500
	defaultMaxCallsInRequest = 16
)

// session is the parsed JMAP Session resource (RFC 8620 §2).
type session struct {
	APIURL         string
	DownloadURL    string
	UploadURL      string
	EventSourceURL string
	State          string

	MailAccount       string // primary account for urn:ietf:params:jmap:mail
	SubmissionAccount string // primary account for submission ("" if unsupported)
	VacationAccount   string // account for urn:ietf:params:jmap:vacationresponse ("" if unsupported; vacation.go)
	SieveAccount      string // account for urn:ietf:params:jmap:sieve ("" if unsupported; vacation.go)
	ReadOnly          bool

	MaxObjectsInGet   int
	MaxObjectsInSet   int
	MaxCallsInRequest int
	MaxSizeUpload     int64
}

type sessionJSON struct {
	Capabilities map[string]json.RawMessage `json:"capabilities"`
	Accounts     map[string]struct {
		Name                string                     `json:"name"`
		IsPersonal          bool                       `json:"isPersonal"`
		IsReadOnly          bool                       `json:"isReadOnly"`
		AccountCapabilities map[string]json.RawMessage `json:"accountCapabilities"`
	} `json:"accounts"`
	PrimaryAccounts map[string]string `json:"primaryAccounts"`
	Username        string            `json:"username"`
	APIURL          string            `json:"apiUrl"`
	DownloadURL     string            `json:"downloadUrl"`
	UploadURL       string            `json:"uploadUrl"`
	EventSourceURL  string            `json:"eventSourceUrl"`
	State           string            `json:"state"`
}

type coreCapabilities struct {
	MaxSizeUpload     int64 `json:"maxSizeUpload"`
	MaxCallsInRequest int   `json:"maxCallsInRequest"`
	MaxObjectsInGet   int   `json:"maxObjectsInGet"`
	MaxObjectsInSet   int   `json:"maxObjectsInSet"`
}

// getSession returns the cached session, fetching it when missing, marked
// stale, or when force is set. Safe for concurrent use (Watch).
func (a *Adapter) getSession(ctx context.Context, force bool) (*session, error) {
	a.sessMu.Lock()
	s, stale := a.sess, a.sessStale
	a.sessMu.Unlock()
	if s != nil && !stale && !force {
		return s, nil
	}
	ns, err := a.fetchSession(ctx)
	if err != nil {
		return nil, err
	}
	a.sessMu.Lock()
	a.sess, a.sessStale = ns, false
	a.sessMu.Unlock()
	return ns, nil
}

// invalidateSession forces a re-fetch before the next request.
func (a *Adapter) invalidateSession() {
	a.sessMu.Lock()
	a.sessStale = true
	a.sessMu.Unlock()
}

func (a *Adapter) noteSessionState(state string) {
	if state == "" {
		return
	}
	a.sessMu.Lock()
	// Refresh once per announced state, so a server whose session resource
	// lags behind its API responses does not cause a re-fetch per request.
	if a.sess != nil && a.sess.State != state && a.staleFor != state {
		a.sessStale = true
		a.staleFor = state
	}
	a.sessMu.Unlock()
}

func (a *Adapter) fetchSession(ctx context.Context) (*session, error) {
	ctx, cancel := restutil.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.sessionURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if err := a.authorize(req); err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jmap: session: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, a.httpError(resp)
	}
	var sj sessionJSON
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSessionBody)).Decode(&sj); err != nil {
		return nil, fmt.Errorf("jmap: decode session: %w", err)
	}
	// Resolve relative URLs against the final (post-redirect) session URL.
	base := a.sessionURL
	if resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL
	}
	return a.parseSession(&sj, base)
}

func (a *Adapter) parseSession(sj *sessionJSON, base *url.URL) (*session, error) {
	if _, ok := sj.Capabilities[capMail]; !ok {
		return nil, &provider.PermanentError{Err: errors.New("jmap: server does not support urn:ietf:params:jmap:mail")}
	}
	s := &session{
		State:             sj.State,
		MaxObjectsInGet:   defaultMaxObjectsInGet,
		MaxObjectsInSet:   defaultMaxObjectsInSet,
		MaxCallsInRequest: defaultMaxCallsInRequest,
	}
	if raw, ok := sj.Capabilities[capCore]; ok {
		var cc coreCapabilities
		if json.Unmarshal(raw, &cc) == nil {
			if cc.MaxObjectsInGet > 0 {
				s.MaxObjectsInGet = cc.MaxObjectsInGet
			}
			if cc.MaxObjectsInSet > 0 {
				s.MaxObjectsInSet = cc.MaxObjectsInSet
			}
			if cc.MaxCallsInRequest > 0 {
				s.MaxCallsInRequest = cc.MaxCallsInRequest
			}
			s.MaxSizeUpload = cc.MaxSizeUpload
		}
	}

	s.MailAccount = sj.PrimaryAccounts[capMail]
	if s.MailAccount == "" {
		// Fall back to the first (sorted) account with the mail capability.
		ids := make([]string, 0, len(sj.Accounts))
		for id, acc := range sj.Accounts {
			if _, ok := acc.AccountCapabilities[capMail]; ok {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		if len(ids) > 0 {
			s.MailAccount = ids[0]
		}
	}
	if s.MailAccount == "" {
		return nil, &provider.AuthError{Err: errors.New("jmap: credentials grant access to no mail account")}
	}
	if acc, ok := sj.Accounts[s.MailAccount]; ok {
		s.ReadOnly = acc.IsReadOnly
	}
	if _, ok := sj.Capabilities[capSubmission]; ok {
		s.SubmissionAccount = sj.PrimaryAccounts[capSubmission]
		if s.SubmissionAccount == "" {
			s.SubmissionAccount = s.MailAccount
		}
	}
	s.VacationAccount = extraAccount(sj, capVacation, s.MailAccount)
	s.SieveAccount = extraAccount(sj, capSieve, s.MailAccount)

	var err error
	if s.APIURL, err = a.resolveURL(base, sj.APIURL, true); err != nil {
		return nil, fmt.Errorf("jmap: apiUrl: %w", err)
	}
	if s.DownloadURL, err = a.resolveURL(base, sj.DownloadURL, false); err != nil {
		return nil, fmt.Errorf("jmap: downloadUrl: %w", err)
	}
	if s.UploadURL, err = a.resolveURL(base, sj.UploadURL, false); err != nil {
		return nil, fmt.Errorf("jmap: uploadUrl: %w", err)
	}
	if s.EventSourceURL, err = a.resolveURL(base, sj.EventSourceURL, false); err != nil {
		return nil, fmt.Errorf("jmap: eventSourceUrl: %w", err)
	}
	return s, nil
}

// resolveURL resolves a (possibly relative, possibly templated) URL from the
// session against base and enforces https unless the server is on loopback.
// Template braces are left untouched.
func (a *Adapter) resolveURL(base *url.URL, raw string, required bool) (string, error) {
	if raw == "" {
		if required {
			return "", errors.New("missing")
		}
		return "", nil
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		raw = base.Scheme + "://" + base.Host + raw
	}
	// Parse a copy with template expressions neutralised to validate it.
	u, err := url.Parse(templateExpr.ReplaceAllString(raw, "x"))
	if err != nil {
		return "", err
	}
	if !u.IsAbs() || u.Host == "" {
		return "", fmt.Errorf("not an absolute URL")
	}
	if err := checkScheme(u); err != nil {
		return "", err
	}
	return raw, nil
}

// checkScheme allows https everywhere and plain http only for loopback
// hosts (local test servers), so bearer tokens never travel in clear text.
func checkScheme(u *url.URL) error {
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("refusing plain http to %s (https required)", u.Hostname())
	default:
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
}

func isLoopbackHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// authorize adds credentials: JMAP API token, OAuth access token, or Basic.
func (a *Adapter) authorize(req *http.Request) error {
	c := a.cfg.Creds
	switch {
	case c.Token != "":
		req.Header.Set("Authorization", "Bearer "+c.Token)
	case c.OAuth != nil:
		tok, err := restutil.AccessToken(c.OAuth)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	case c.Password != "":
		user := c.Username
		if user == "" {
			user = a.cfg.Email
		}
		req.SetBasicAuth(user, c.Password)
	default:
		return &provider.AuthError{Err: errors.New("jmap: no credentials configured")}
	}
	return nil
}

// problem is an RFC 7807 problem-details response (request-level JMAP error).
type problem struct {
	Type   string `json:"type"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Limit  string `json:"limit"`
}

// httpError maps a non-success HTTP response to the provider error taxonomy.
func (a *Adapter) httpError(resp *http.Response) error {
	body := restutil.ReadErrorBody(resp)
	herr := &restutil.HTTPError{Status: resp.StatusCode}
	var p problem
	if json.Unmarshal(body, &p) == nil && p.Type != "" {
		herr.Code = strings.TrimPrefix(p.Type, "urn:ietf:params:jmap:error:")
		herr.Message = truncate(p.Detail, 200)
		if p.Limit != "" {
			herr.Message = strings.TrimSpace(herr.Message + " (limit " + p.Limit + ")")
		}
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &provider.AuthError{Err: herr}
	}
	if herr.Code == "limit" && (p.Limit == "maxConcurrentRequests" || p.Limit == "maxConcurrentUpload") {
		return &provider.RateLimitError{RetryAfter: restutil.ParseRetryAfter(resp.Header, a.now(), 5*time.Second), Err: herr}
	}
	return restutil.MapStatus(resp, herr, a.now())
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// invocation is one method call: [name, arguments, callId].
type invocation struct {
	Name string
	Args any
	ID   string
}

func (i invocation) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{i.Name, i.Args, i.ID})
}

// methodResponse is one method response: [name, arguments, callId].
type methodResponse struct {
	Name string
	Args json.RawMessage
	ID   string
}

func (r *methodResponse) UnmarshalJSON(b []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil {
		return err
	}
	if len(parts) != 3 {
		return fmt.Errorf("jmap: invocation has %d elements", len(parts))
	}
	if err := json.Unmarshal(parts[0], &r.Name); err != nil {
		return err
	}
	if err := json.Unmarshal(parts[2], &r.ID); err != nil {
		return err
	}
	r.Args = parts[1]
	return nil
}

type apiRequest struct {
	Using       []string     `json:"using"`
	MethodCalls []invocation `json:"methodCalls"`
}

type apiResponse struct {
	MethodResponses []methodResponse  `json:"methodResponses"`
	SessionState    string            `json:"sessionState"`
	CreatedIDs      map[string]string `json:"createdIds,omitempty"`
}

type responses []methodResponse

// get decodes the response named name for call id into out. A JMAP method
// error is returned mapped to the provider taxonomy (wrapping *MethodError,
// so errors.As still finds it).
func (rs responses) get(id, name string, out any) error {
	for _, r := range rs {
		if r.ID != id {
			continue
		}
		if r.Name == "error" {
			me := &MethodError{}
			if err := json.Unmarshal(r.Args, me); err != nil {
				return fmt.Errorf("jmap: decode error response: %w", err)
			}
			return mapMethodError(me)
		}
		if r.Name == name {
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(r.Args, out); err != nil {
				return fmt.Errorf("jmap: decode %s: %w", name, err)
			}
			return nil
		}
	}
	return fmt.Errorf("jmap: response for %s (call %s) missing", name, id)
}

// MethodError is a JMAP method-level error (RFC 8620 §3.6.2).
type MethodError struct {
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

func (e *MethodError) Error() string {
	if e.Description != "" {
		return "jmap: " + e.Type + ": " + truncate(e.Description, 200)
	}
	return "jmap: " + e.Type
}

func mapMethodError(me *MethodError) error {
	switch me.Type {
	case "serverUnavailable", "serverFail", "serverPartialFail":
		return fmt.Errorf("jmap: temporary server error: %w", me)
	case "accountNotFound", "accountNotSupportedByMethod", "accountReadOnly", "forbidden":
		return &provider.AuthError{Err: me}
	case "rateLimit", "tooManyRequests":
		return &provider.RateLimitError{RetryAfter: 30 * time.Second, Err: me}
	case "cannotCalculateChanges", "anchorNotFound", "stateMismatch":
		return me // handled by callers
	default:
		return &provider.PermanentError{Err: me}
	}
}

func isMethodError(err error, typ string) bool {
	var me *MethodError
	return errors.As(err, &me) && me.Type == typ
}

// call performs one JMAP API request.
func (a *Adapter) call(ctx context.Context, using []string, calls ...invocation) (responses, error) {
	rs, err := a.callOnce(ctx, using, calls)
	if err != nil {
		return nil, err
	}
	// accountNotFound usually means the session is outdated: refresh once.
	for _, r := range rs {
		if r.Name == "error" && bytes.Contains(r.Args, []byte(`"accountNotFound"`)) {
			a.invalidateSession()
			return a.callOnce(ctx, using, calls)
		}
	}
	return rs, nil
}

func (a *Adapter) callOnce(ctx context.Context, using []string, calls []invocation) (responses, error) {
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return nil, err
	}
	// Fill in the accountId placeholders now that the session is known (on a
	// copy, so a retry after a session refresh substitutes again).
	resolved := make([]invocation, len(calls))
	for i, c := range calls {
		if m, ok := c.Args.(obj); ok {
			switch m["accountId"] {
			case accountPlaceholder, submissionPlaceholder:
				cp := make(obj, len(m))
				for k, v := range m {
					cp[k] = v
				}
				if m["accountId"] == accountPlaceholder {
					cp["accountId"] = sess.MailAccount
				} else {
					cp["accountId"] = sess.SubmissionAccount
				}
				c.Args = cp
			}
		}
		resolved[i] = c
	}
	body, err := json.Marshal(apiRequest{Using: using, MethodCalls: resolved})
	if err != nil {
		return nil, err
	}
	ctx, cancel := restutil.WithTimeout(ctx, 0)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sess.APIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if err := a.authorize(req); err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jmap: api: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusNotFound {
			// Endpoint URLs may have moved; refresh the session next time.
			a.invalidateSession()
		}
		return nil, a.httpError(resp)
	}
	var ar apiResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIBody)).Decode(&ar); err != nil {
		return nil, fmt.Errorf("jmap: decode api response: %w", err)
	}
	a.noteSessionState(ar.SessionState)
	return ar.MethodResponses, nil
}

// obj is a JSON object used for method arguments.
type obj = map[string]any

// Placeholders replaced by the session's account ids in callOnce.
const (
	accountPlaceholder    = "\x00mail-account"
	submissionPlaceholder = "\x00submission-account"
)

// ref builds a result reference (RFC 8620 §3.7).
func ref(callID, name, path string) obj {
	return obj{"resultOf": callID, "name": name, "path": path}
}

var templateExpr = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// expandTemplate expands a level-1 URI template (RFC 6570), as used by the
// session's downloadUrl/uploadUrl/eventSourceUrl.
func expandTemplate(tmpl string, vars map[string]string) string {
	return templateExpr.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := m[1 : len(m)-1]
		return uriEscape(vars[name])
	})
}

// uriEscape percent-encodes everything except RFC 3986 unreserved characters.
func uriEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// patchKey escapes a JSON Pointer segment for PatchObject paths.
func patchKey(prefix, segment string) string {
	segment = strings.ReplaceAll(segment, "~", "~0")
	segment = strings.ReplaceAll(segment, "/", "~1")
	return prefix + "/" + segment
}
