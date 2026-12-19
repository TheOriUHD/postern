package pcontacts

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	nsDAV     = "DAV:"
	nsCardDAV = "urn:ietf:params:xml:ns:carddav"
)

// davClient talks WebDAV with Basic auth, following redirects itself so the
// method survives and every hop is checked with allow before credentials go out.
type davClient struct {
	hc         *http.Client
	user, pass string
	allow      func(*url.URL) bool
}

var errRefusedHost = errors.New("pcontacts: refusing to send credentials to this URL")

func newDAV(hc *http.Client, user, pass string, allow func(*url.URL) bool) *davClient {
	if hc == nil {
		hc = http.DefaultClient
	}
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &davClient{hc: &c, user: user, pass: pass, allow: allow}
}

// do sends method to u and returns the final URL (after redirects), status and body.
func (d *davClient) do(ctx context.Context, method string, u *url.URL, depth, body string) (*url.URL, int, []byte, error) {
	for hop := 0; hop <= 5; hop++ {
		if !d.allow(u) {
			return u, 0, nil, fmt.Errorf("%w: %s://%s", errRefusedHost, u.Scheme, u.Host)
		}
		var rd *bytes.Reader
		if body != "" {
			rd = bytes.NewReader([]byte(body))
		}
		var req *http.Request
		var err error
		if rd != nil {
			req, err = http.NewRequest(method, u.String(), rd)
		} else {
			req, err = http.NewRequest(method, u.String(), nil)
		}
		if err != nil {
			return u, 0, nil, err
		}
		if body != "" {
			req.Header.Set("Content-Type", `application/xml; charset="utf-8"`)
		}
		if depth != "" {
			req.Header.Set("Depth", depth)
		}
		if d.user != "" || d.pass != "" {
			req.SetBasicAuth(d.user, d.pass)
		}
		status, hdr, b, err := fetch(ctx, d.hc, req, davLimit)
		if err != nil {
			return u, 0, nil, err
		}
		switch status {
		case 301, 302, 303, 307, 308:
			loc := hdr.Get("Location")
			if loc == "" {
				return u, status, b, httpError(status, b)
			}
			next, err := u.Parse(loc)
			if err != nil {
				return u, 0, nil, err
			}
			u = next
			continue
		}
		return u, status, b, nil
	}
	return u, 0, nil, errors.New("pcontacts: too many redirects")
}

type davHrefs struct {
	Href []string `xml:"DAV: href"`
}

type davProp struct {
	CurrentUserPrincipal *davHrefs `xml:"DAV: current-user-principal"`
	HomeSet              *davHrefs `xml:"urn:ietf:params:xml:ns:carddav addressbook-home-set"`
	ResourceType         *struct {
		AddressBook *struct{} `xml:"urn:ietf:params:xml:ns:carddav addressbook"`
		Collection  *struct{} `xml:"DAV: collection"`
	} `xml:"DAV: resourcetype"`
	ContentType string `xml:"DAV: getcontenttype"`
	AddressData string `xml:"urn:ietf:params:xml:ns:carddav address-data"`
}

type davResponse struct {
	Href     string `xml:"DAV: href"`
	Propstat []struct {
		Prop   davProp `xml:"DAV: prop"`
		Status string  `xml:"DAV: status"`
	} `xml:"DAV: propstat"`
}

// prop merges the successful propstats of a response.
func (r *davResponse) prop() davProp {
	var out davProp
	for _, ps := range r.Propstat {
		if ps.Status != "" && !strings.Contains(ps.Status, " 2") {
			continue
		}
		p := ps.Prop
		if p.CurrentUserPrincipal != nil && len(p.CurrentUserPrincipal.Href) > 0 {
			out.CurrentUserPrincipal = p.CurrentUserPrincipal
		}
		if p.HomeSet != nil && len(p.HomeSet.Href) > 0 {
			out.HomeSet = p.HomeSet
		}
		if p.ResourceType != nil {
			out.ResourceType = p.ResourceType
		}
		if p.ContentType != "" {
			out.ContentType = p.ContentType
		}
		if p.AddressData != "" {
			out.AddressData = p.AddressData
		}
	}
	return out
}

func (p davProp) isAddressBook() bool {
	return p.ResourceType != nil && p.ResourceType.AddressBook != nil
}

// multistatus runs a DAV request expecting 207 and returns the final URL and responses.
func (d *davClient) multistatus(ctx context.Context, method string, u *url.URL, depth, body string) (*url.URL, []davResponse, error) {
	final, status, b, err := d.do(ctx, method, u, depth, body)
	if err != nil {
		return final, nil, err
	}
	if !ok(status) {
		return final, nil, httpError(status, b)
	}
	var ms struct {
		Responses []davResponse `xml:"DAV: response"`
	}
	if err := xml.Unmarshal(b, &ms); err != nil {
		return final, nil, fmt.Errorf("pcontacts: bad multistatus from %s: %w", final.Host, err)
	}
	return final, ms.Responses, nil
}

const (
	propfindStart = `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:current-user-principal/><C:addressbook-home-set/><D:resourcetype/></D:prop></D:propfind>`
	propfindHome  = `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><C:addressbook-home-set/></D:prop></D:propfind>`
	propfindType  = `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:"><D:prop><D:resourcetype/></D:prop></D:propfind>`
	propfindList  = `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:"><D:prop><D:getetag/><D:getcontenttype/><D:resourcetype/></D:prop></D:propfind>`
	reportQuery   = `<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop></C:addressbook-query>`
)

// findAddressBooks runs the RFC 6352 walk from start. It returns the URL the
// first request ended on (after redirects) and the address-book URLs.
func (d *davClient) findAddressBooks(ctx context.Context, start *url.URL) (*url.URL, []*url.URL, error) {
	final, rs, err := d.multistatus(ctx, "PROPFIND", start, "0", propfindStart)
	if err != nil {
		return final, nil, err
	}
	var p davProp
	if len(rs) > 0 {
		p = rs[0].prop()
	}
	if p.isAddressBook() {
		return final, []*url.URL{final}, nil
	}
	home := final
	if p.HomeSet != nil {
		if h, err := final.Parse(strings.TrimSpace(p.HomeSet.Href[0])); err == nil {
			home = h
		}
	} else if p.CurrentUserPrincipal != nil {
		principal, err := final.Parse(strings.TrimSpace(p.CurrentUserPrincipal.Href[0]))
		if err != nil {
			return final, nil, err
		}
		pu, prs, err := d.multistatus(ctx, "PROPFIND", principal, "0", propfindHome)
		if err != nil {
			return final, nil, err
		}
		for i := range prs {
			if hp := prs[i].prop(); hp.HomeSet != nil {
				if h, err := pu.Parse(strings.TrimSpace(hp.HomeSet.Href[0])); err == nil {
					home = h
				}
				break
			}
		}
	}
	hu, hrs, err := d.multistatus(ctx, "PROPFIND", home, "1", propfindType)
	if err != nil {
		return final, nil, err
	}
	var books []*url.URL
	seen := map[string]bool{}
	for i := range hrs {
		if !hrs[i].prop().isAddressBook() {
			continue
		}
		bu, err := hu.Parse(strings.TrimSpace(hrs[i].Href))
		if err != nil || seen[bu.String()] || !d.allow(bu) {
			continue
		}
		seen[bu.String()] = true
		books = append(books, bu)
	}
	if len(books) == 0 {
		return final, nil, ErrNoAddressBook
	}
	return final, books, nil
}

// CardDAV reads every address book reachable from url (server root,
// principal, home set or address book) with Basic auth. Credentials are only
// sent to url's scheme and host (or, over https, to hosts under the same
// registrable domain). The result is always Full.
func CardDAV(ctx context.Context, hc *http.Client, rawURL, username, password, cursor string) (Result, error) {
	_ = cursor
	start, err := url.Parse(rawURL)
	if err != nil || start.Host == "" || (start.Scheme != "https" && start.Scheme != "http") {
		return Result{}, fmt.Errorf("pcontacts: bad CardDAV URL %q", rawURL)
	}
	if start.Path == "" {
		start.Path = "/"
	}
	allow := func(u *url.URL) bool {
		if sameOrigin(u, start) {
			return true
		}
		return start.Scheme == "https" && u.Scheme == "https" &&
			registrable(u.Hostname()) == registrable(start.Hostname())
	}
	d := newDAV(hc, username, password, allow)
	_, books, err := d.findAddressBooks(ctx, start)
	if err != nil {
		return Result{}, err
	}
	res := Result{Full: true}
	seen := map[string]bool{}
	for _, b := range books {
		cards, err := d.readBook(ctx, b)
		if err != nil {
			return Result{}, err
		}
		for _, c := range cards {
			if seen[c.RemoteID] || len(c.Emails) == 0 {
				continue
			}
			seen[c.RemoteID] = true
			res.Cards = append(res.Cards, c)
			if len(res.Cards) >= maxCards {
				return res, nil
			}
		}
	}
	return res, nil
}

// readBook fetches all vCards of one address book.
func (d *davClient) readBook(ctx context.Context, book *url.URL) ([]Card, error) {
	var cards []Card
	var missing []string
	fu, rs, err := d.multistatus(ctx, "REPORT", book, "1", reportQuery)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403 || he.Status == 429) {
			return nil, err
		}
		// Fallback: list the resources, then multiget.
		var lu *url.URL
		lu, rs, err = d.multistatus(ctx, "PROPFIND", book, "1", propfindList)
		if err != nil {
			return nil, err
		}
		for i := range rs {
			p := rs[i].prop()
			h := strings.TrimSpace(rs[i].Href)
			if p.ResourceType != nil && (p.ResourceType.Collection != nil || p.ResourceType.AddressBook != nil) {
				continue
			}
			if strings.HasSuffix(strings.ToLower(h), ".vcf") || strings.Contains(strings.ToLower(p.ContentType), "vcard") {
				if ru, err := lu.Parse(h); err == nil && ru.EscapedPath() != lu.EscapedPath() {
					missing = append(missing, ru.EscapedPath())
				}
			}
		}
		rs = nil
		fu = lu
	}
	for i := range rs {
		ru, err := fu.Parse(strings.TrimSpace(rs[i].Href))
		if err != nil || ru.EscapedPath() == fu.EscapedPath() {
			continue
		}
		p := rs[i].prop()
		if p.AddressData == "" {
			if p.ResourceType == nil {
				missing = append(missing, ru.EscapedPath())
			}
			continue
		}
		if c, okCard := parseVCard(p.AddressData); okCard {
			c.RemoteID = ru.EscapedPath()
			cards = append(cards, c)
		}
	}
	for len(missing) > 0 && len(cards) < maxCards {
		n := min(100, len(missing))
		batch := missing[:n]
		missing = missing[n:]
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>`)
		for _, h := range batch {
			b.WriteString("<D:href>")
			_ = xml.EscapeText(&b, []byte(h))
			b.WriteString("</D:href>")
		}
		b.WriteString(`</C:addressbook-multiget>`)
		mu, mrs, err := d.multistatus(ctx, "REPORT", book, "1", b.String())
		if err != nil {
			return nil, err
		}
		for i := range mrs {
			p := mrs[i].prop()
			ru, err := mu.Parse(strings.TrimSpace(mrs[i].Href))
			if err != nil || p.AddressData == "" {
				continue
			}
			if c, okCard := parseVCard(p.AddressData); okCard {
				c.RemoteID = ru.EscapedPath()
				cards = append(cards, c)
			}
		}
	}
	return cards, nil
}
