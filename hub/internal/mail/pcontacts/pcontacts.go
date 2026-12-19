// Package pcontacts reads provider address books, read-only, and normalizes
// them into Cards a mail app can use for autocomplete and sender details.
//
// Four sources are supported:
//
//   - Google People API (Google): connections plus "other contacts" (people
//     Gmail saved automatically). Incremental through sync tokens; the opaque
//     Cursor carries both tokens. An expired token restarts with a full read.
//   - Microsoft Graph (Microsoft): the contacts folder of /me or /users/{id},
//     read fully every time. @odata.nextLink is only followed when it stays on
//     the origin of base, so the OAuth token never leaves Graph.
//   - CardDAV (CardDAV, DiscoverCardDAV): RFC 6352 discovery walk
//     (current-user-principal → addressbook-home-set → address books), then an
//     addressbook-query REPORT (falling back to PROPFIND + addressbook-multiget).
//     vCard 3.0 and 4.0 are parsed by this package.
//   - JMAP for Contacts (JMAP): ContactCard/get on the session's contacts
//     account, JSContact (RFC 9553) mapping.
//
// The caller supplies an *http.Client that already authenticates (Google,
// Microsoft) or passes credentials (CardDAV: username/password as Basic auth;
// JMAP: an Authorization header value). Every request gets a 60 s timeout
// unless ctx ends earlier, and bodies are size-limited (Google/Graph pages
// 20 MiB, CardDAV and JMAP responses 50 MiB, at most 20000 cards). Non-2xx
// answers become *HTTPError; 401/403 mean "access not granted", 429 means
// "retry later".
//
// Only cards with at least one email address are returned: a mail app has no
// use for the rest. In an incremental Google result a card that lost its last
// address is reported in Deleted.
//
// # CardDAV credential rule
//
// The CardDAV password is sent only where it is expected:
//
//   - CardDAV(url, …) sends it to the scheme and host of url, and follows
//     hrefs and redirects only to the same scheme and host, or — over https
//     only — to another host under the same registrable domain (iCloud keeps
//     address books on pNN-contacts.icloud.com behind contacts.icloud.com).
//   - DiscoverCardDAV only ever uses https, and only talks to the known
//     provider hosts (iCloud, Fastmail, Yahoo) or to hosts equal to, or below,
//     the registrable domain of the email address or of the IMAP host. SRV
//     targets and redirect targets outside that rule are skipped without
//     contacting them. The "registrable domain" is approximated as the last
//     two labels of the name, or the last three when the name ends in a
//     two-letter country code under a generic second level (co.uk, com.au,
//     …). This is a deliberate simplification without the public suffix list:
//     on shared hosting suffixes (e.g. a domain under a hosting provider's
//     zone) it trusts siblings under the same zone.
package pcontacts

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
	"strings"
	"time"
)

// Labeled is a phone number or a one-line postal address with its label
// ("work", "mobile", "home"...; "" when none).
type Labeled struct{ Label, Value string }

// Card is one address-book entry, normalized.
type Card struct {
	RemoteID  string    // provider id (Google resourceName, Graph id, CardDAV href, JMAP id); unique per mailbox
	Name      string    // display name ("" if none)
	Emails    []string  // lowercase, trimmed, deduped, order kept, only values containing "@"
	Phones    []Labeled // phone numbers
	Company   string    // organization
	JobTitle  string    // job title
	Addresses []Labeled // one line each, components joined with ", "
	Birthday  string    // "1990-04-02", or "--04-02" when the year is unknown; "" otherwise
	WebURL    string    // Google only: "https://contacts.google.com/person/<id>"
	Other     bool      // Google "other contacts" (auto-saved people)
}

// Result of one sync call.
type Result struct {
	Full    bool     // Cards is the complete address book: the caller replaces everything it stored
	Cards   []Card   // when !Full: added or changed cards
	Deleted []string // when !Full: RemoteIDs removed
	Cursor  string   // opaque; pass back next time ("" = start over)
}

// HTTPError is a non-2xx answer. Status 401/403 mean "no access".
type HTTPError struct {
	Status        int
	Code, Message string
}

func (e *HTTPError) Error() string {
	s := fmt.Sprintf("pcontacts: HTTP %d", e.Status)
	if e.Code != "" {
		s += " " + e.Code
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// ErrNoAddressBook means CardDAV/JMAP found no address book.
var ErrNoAddressBook = errors.New("pcontacts: no address book found")

// Resolver looks up SRV records; *net.Resolver satisfies it.
type Resolver interface {
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

const (
	requestTimeout = 60 * time.Second
	pageLimit      = 20 << 20
	davLimit       = 50 << 20
	maxCards       = 20000
)

// fetch performs req with the per-request timeout and returns the status and
// (size-limited) body. It does not interpret the status.
func fetch(ctx context.Context, hc *http.Client, req *http.Request, limit int64) (int, http.Header, []byte, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := hc.Do(req.WithContext(ctx))
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return 0, nil, nil, err
	}
	if int64(len(body)) > limit {
		return 0, nil, nil, fmt.Errorf("pcontacts: response from %s larger than %d bytes", req.URL.Host, limit)
	}
	return resp.StatusCode, resp.Header, body, nil
}

func ok(status int) bool { return status >= 200 && status <= 299 }

// httpError builds an *HTTPError, parsing Google/Graph JSON error bodies.
func httpError(status int, body []byte) *HTTPError {
	e := &HTTPError{Status: status}
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && len(env.Error) > 0 {
		var obj struct {
			Code    json.RawMessage `json:"code"`
			Message string          `json:"message"`
			Status  string          `json:"status"`
		}
		var str string
		if json.Unmarshal(env.Error, &obj) == nil {
			e.Message = obj.Message
			switch {
			case obj.Status != "":
				e.Code = obj.Status
			case len(obj.Code) > 0:
				var c string
				if json.Unmarshal(obj.Code, &c) == nil {
					e.Code = c
				} else {
					e.Code = string(obj.Code)
				}
			}
		} else if json.Unmarshal(env.Error, &str) == nil {
			e.Code = str // OAuth-style {"error":"invalid_grant"}
		}
	}
	if e.Message == "" && e.Code == "" {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if !strings.HasPrefix(msg, "<") {
			e.Message = msg
		}
	}
	return e
}

func getJSON(ctx context.Context, hc *http.Client, u string, hdr http.Header, out any) error {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	status, _, body, err := fetch(ctx, hc, req, pageLimit)
	if err != nil {
		return err
	}
	if !ok(status) {
		return httpError(status, body)
	}
	return json.Unmarshal(body, out)
}

func postJSON(ctx context.Context, hc *http.Client, u string, hdr http.Header, in, out any, limit int64) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	status, _, body, err := fetch(ctx, hc, req, limit)
	if err != nil {
		return err
	}
	if !ok(status) {
		return httpError(status, body)
	}
	return json.Unmarshal(body, out)
}

// cleanEmails lowercases, trims, dedupes and drops values without "@".
func cleanEmails(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		e = strings.TrimPrefix(e, "mailto:")
		if !strings.Contains(e, "@") || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

// joinNonEmpty joins trimmed non-empty parts with sep.
func joinNonEmpty(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}

// oneLine turns a multi-line value into "a, b, c".
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return joinNonEmpty(", ", strings.Split(s, "\n")...)
}

// addLabeled appends a non-empty value.
func addLabeled(list []Labeled, label, value string) []Labeled {
	value = strings.TrimSpace(value)
	if value == "" {
		return list
	}
	return append(list, Labeled{Label: strings.ToLower(strings.TrimSpace(label)), Value: value})
}

// dateString formats year/month/day; year 0 means unknown.
func dateString(y, m, d int) string {
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return ""
	}
	if y <= 0 {
		return fmt.Sprintf("--%02d-%02d", m, d)
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}

// normDate normalizes "1990-04-02", "19900402", "--0402", "--04-02",
// "1990-04-02T00:00:00Z" and similar; "" if not a date.
func normDate(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "--") {
		rest := strings.ReplaceAll(strings.TrimPrefix(s, "--"), "-", "")
		if len(rest) == 4 && digits(rest) {
			return dateString(0, atoi(rest[:2]), atoi(rest[2:]))
		}
		return ""
	}
	if i := strings.IndexByte(s, 'T'); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "-", "")
	if len(s) != 8 || !digits(s) {
		return ""
	}
	y := atoi(s[:4])
	if y == 1604 || y <= 1 { // Apple/Microsoft placeholders for "no year"
		y = 0
	}
	return dateString(y, atoi(s[4:6]), atoi(s[6:]))
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

// sameOrigin reports whether a and b share scheme and host (incl. port).
func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
