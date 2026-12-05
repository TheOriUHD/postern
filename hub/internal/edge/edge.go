// Package edge handles the credentials of an access gateway in front of the
// Hub, such as a Cloudflare Access service token: request headers that every
// native app and device engine sends on each request to the Hub, so the Hub's
// public address answers nobody without them (browsers sign in to the
// gateway themselves).
//
// The Hub hands the headers only to clients that already got past the
// gateway and signed in: in the pairing QR code (shown in the signed-in web
// app), in the app-login redirect and in every AuthResult. They are a second
// lock, never a replacement for the Hub's own sign-in.
package edge

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Param is the query parameter that carries Encode(headers) in pairing and
// app-login URLs.
const Param = "edge"

const (
	maxHeaders  = 4
	maxNameLen  = 64
	maxValueLen = 1024
)

// reserved headers are set by the apps themselves and never by a gateway token.
var reserved = map[string]bool{
	"authorization": true, "cookie": true, "host": true, "x-mc-client": true,
	"content-type": true, "content-length": true, "connection": true, "upgrade": true,
	"transfer-encoding": true, "te": true, "origin": true, "user-agent": true, "accept": true,
}

// Valid reports whether h is an acceptable set of gateway headers.
func Valid(h map[string]string) error {
	if len(h) > maxHeaders {
		return fmt.Errorf("at most %d gateway headers", maxHeaders)
	}
	for k, v := range h {
		if k == "" || len(k) > maxNameLen {
			return fmt.Errorf("gateway header name %q is empty or too long", k)
		}
		for _, c := range k {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return fmt.Errorf("gateway header name %q may only contain letters, digits and dashes", k)
			}
		}
		lk := strings.ToLower(k)
		if reserved[lk] || strings.HasPrefix(lk, "sec-") || strings.HasPrefix(lk, "proxy-") {
			return fmt.Errorf("%s cannot be a gateway header", k)
		}
		if v == "" || len(v) > maxValueLen {
			return fmt.Errorf("gateway header %s has an empty or too long value", k)
		}
		for _, c := range v {
			if c < 0x20 || c > 0x7e {
				return fmt.Errorf("gateway header %s has a non-printable value", k)
			}
		}
	}
	return nil
}

// Encode returns base64url(JSON(h)) without padding ("" for no headers).
func Encode(h map[string]string) string {
	if len(h) == 0 {
		return ""
	}
	b, _ := json.Marshal(h)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Decode parses and validates Encode's output.
func Decode(s string) (map[string]string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("gateway headers are not valid base64url")
	}
	var h map[string]string
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, errors.New("gateway headers are not a JSON object of strings")
	}
	if err := Valid(h); err != nil {
		return nil, err
	}
	return h, nil
}

// CloudflareAccess returns the service-token headers for Cloudflare Access.
func CloudflareAccess(clientID, clientSecret string) map[string]string {
	if clientID == "" && clientSecret == "" {
		return nil
	}
	return map[string]string{"CF-Access-Client-Id": clientID, "CF-Access-Client-Secret": clientSecret}
}

// ErrBlocked means the gateway in front of the Hub turned the request away
// (it redirected to its sign-in page): the device's gateway token is missing,
// expired or revoked.
var ErrBlocked = errors.New("the access gateway in front of your Hub (Cloudflare Access) turned this device away; pair it again to get a fresh access token")

// Transport adds h to every request for hubHost and turns a gateway's
// redirect to its sign-in page (another host) into ErrBlocked, so callers see
// "Hub unreachable" instead of an HTML page. base nil = http.DefaultTransport.
func Transport(base http.RoundTripper, hubHost string, h map[string]string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &transport{base: base, host: strings.ToLower(hubHost), headers: h}
}

type transport struct {
	base    http.RoundTripper
	host    string
	headers map[string]string
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	forHub := strings.EqualFold(req.URL.Host, t.host)
	if forHub && len(t.headers) > 0 {
		req = req.Clone(req.Context())
		for k, v := range t.headers {
			req.Header.Set(k, v)
		}
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil || !forHub {
		return resp, err
	}
	if Blocked(req.URL, resp) {
		resp.Body.Close()
		return nil, ErrBlocked
	}
	return resp, nil
}

// Blocked reports whether resp (to a request for u) is an access gateway's
// redirect to its sign-in page rather than an answer from the Hub. The Hub
// itself never redirects API or WebSocket requests to another host.
func Blocked(u *url.URL, resp *http.Response) bool {
	if resp.StatusCode < 300 || resp.StatusCode > 399 || !strings.HasPrefix(u.Path, "/api/") {
		return false
	}
	loc, err := u.Parse(resp.Header.Get("Location"))
	if err != nil || loc.Host == "" {
		return false
	}
	return !strings.EqualFold(loc.Host, u.Host) || strings.HasPrefix(loc.Path, "/cdn-cgi/access/")
}
