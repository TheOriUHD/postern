package pcontacts

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const vcard3 = "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Müller\\, Hans\r\nN:Müller;Hans;;;\r\n" +
	"item1.EMAIL;TYPE=INTERNET,WORK;TYPE=pref:Hans.Mueller@exa\r\n mple.de\r\n" +
	"TEL;TYPE=CELL:+49 170 1\r\nTEL;TYPE=WORK,VOICE:+49 30\r\n\t 2\r\nORG:Firma GmbH;Vertrieb\r\nTITLE:Leiter\\, Vertrieb\r\n" +
	"ADR;TYPE=WORK:;;Hauptstr. 1\\nHinterhaus;Berlin;;10115;Germany\r\nBDAY:19900402\r\nNOTE:a\\nb\r\nEND:VCARD\r\n"

const vcard4 = "BEGIN:VCARD\nVERSION:4.0\nN:Doe;Jane;;;\nEMAIL;TYPE=home:jane@doe.example\n" +
	"TEL;VALUE=uri;TYPE=\"voice,work\":tel:+49-30-123\nBDAY:--0402\nEND:VCARD\n"

const vcardNoMail = "BEGIN:VCARD\nVERSION:4.0\nFN:Nobody\nEND:VCARD\n"

func multistatus(responses ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">` +
		strings.Join(responses, "") + `</d:multistatus>`
}

func davResp(href, props string) string {
	return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop>` + props +
		`</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// davFake is a small CardDAV server. Requests may carry X-Orig-Host (set by
// routeRT) so discovery tests can pretend to be several hosts.
type davFake struct {
	t           *testing.T
	reportFails bool
	mu          sync.Mutex
	hits        map[string]int
}

func (f *davFake) hit(h string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[h]
}

func (f *davFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.Header.Get("X-Orig-Host")
	f.mu.Lock()
	if f.hits == nil {
		f.hits = map[string]int{}
	}
	f.hits[host]++
	f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "user" || p != "secret" {
		w.WriteHeader(401)
		return
	}
	body, _ := io.ReadAll(r.Body)
	depth := r.Header.Get("Depth")
	ms := func(s string) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = w.Write([]byte(s))
	}
	switch {
	case r.URL.Path == "/.well-known/carddav":
		switch host {
		case "example.com":
			http.Redirect(w, r, "https://dav.example.com/", http.StatusMovedPermanently)
		case "foreign.test":
			http.Redirect(w, r, "https://evil.example/", http.StatusMovedPermanently)
		case "plain.test":
			http.Redirect(w, r, "http://dav.plain.test/", http.StatusMovedPermanently)
		default:
			http.Redirect(w, r, "/", http.StatusMovedPermanently)
		}
	case r.Method == "PROPFIND" && r.URL.Path == "/" && depth == "0":
		ms(multistatus(davResp("/", `<d:current-user-principal><d:href>/principals/user/</d:href></d:current-user-principal><d:resourcetype><d:collection/></d:resourcetype>`)))
	case r.Method == "PROPFIND" && r.URL.Path == "/principals/user/" && depth == "0":
		ms(multistatus(davResp("/principals/user/", `<card:addressbook-home-set><d:href>/dav/user/</d:href></card:addressbook-home-set>`)))
	case r.Method == "PROPFIND" && r.URL.Path == "/dav/user/" && depth == "1":
		ms(multistatus(
			davResp("/dav/user/", `<d:resourcetype><d:collection/></d:resourcetype>`),
			davResp("book/", `<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>`),
			davResp("/dav/user/cal/", `<d:resourcetype><d:collection/></d:resourcetype>`),
		))
	case r.Method == "REPORT" && r.URL.Path == "/dav/user/book/":
		multiget := strings.Contains(string(body), "addressbook-multiget")
		if f.reportFails && !multiget {
			w.WriteHeader(501)
			return
		}
		all := map[string]string{"/dav/user/book/a.vcf": vcard3, "/dav/user/book/b%20c.vcf": vcard4, "/dav/user/book/n.vcf": vcardNoMail}
		var rs []string
		for _, h := range []string{"/dav/user/book/a.vcf", "/dav/user/book/b%20c.vcf", "/dav/user/book/n.vcf"} {
			if multiget && !strings.Contains(string(body), h) {
				continue
			}
			rs = append(rs, davResp(h, `<d:getetag>"1"</d:getetag><card:address-data>`+esc(all[h])+`</card:address-data>`))
		}
		ms(multistatus(rs...))
	case r.Method == "PROPFIND" && r.URL.Path == "/dav/user/book/" && depth == "1":
		ms(multistatus(
			davResp("/dav/user/book/", `<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>`),
			davResp("/dav/user/book/a.vcf", `<d:getcontenttype>text/vcard</d:getcontenttype><d:resourcetype/>`),
			davResp("/dav/user/book/b%20c.vcf", `<d:getetag>"2"</d:getetag><d:resourcetype/>`),
			davResp("/dav/user/book/n.vcf", `<d:resourcetype/>`),
		))
	default:
		f.t.Errorf("unexpected %s %s depth=%s", r.Method, r.URL.Path, depth)
		w.WriteHeader(404)
	}
}

var wantDAVCards = []Card{
	{RemoteID: "/dav/user/book/a.vcf", Name: "Müller, Hans", Emails: []string{"hans.mueller@example.de"},
		Phones:  []Labeled{{"mobile", "+49 170 1"}, {"work", "+49 30 2"}},
		Company: "Firma GmbH", JobTitle: "Leiter, Vertrieb",
		Addresses: []Labeled{{"work", "Hauptstr. 1, Hinterhaus, 10115 Berlin, Germany"}},
		Birthday:  "1990-04-02"},
	{RemoteID: "/dav/user/book/b%20c.vcf", Name: "Jane Doe", Emails: []string{"jane@doe.example"},
		Phones: []Labeled{{"work", "+49-30-123"}}, Birthday: "--04-02"},
}

func TestCardDAVWalkFromRoot(t *testing.T) {
	for _, fails := range []bool{false, true} {
		f := &davFake{t: t, reportFails: fails}
		srv := httptest.NewServer(f)
		res, err := CardDAV(context.Background(), srv.Client(), srv.URL, "user", "secret", "")
		srv.Close()
		if err != nil {
			t.Fatalf("reportFails=%v: %v", fails, err)
		}
		if !res.Full || !reflect.DeepEqual(res.Cards, wantDAVCards) {
			t.Fatalf("reportFails=%v:\n got %+v\nwant %+v", fails, res.Cards, wantDAVCards)
		}
	}
}

func TestCardDAVWrongPassword(t *testing.T) {
	srv := httptest.NewServer(&davFake{t: t})
	defer srv.Close()
	_, err := CardDAV(context.Background(), srv.Client(), srv.URL, "user", "wrong", "")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 401 {
		t.Fatalf("got %v", err)
	}
}

func TestCardDAVRefusesForeignHref(t *testing.T) {
	var evilHit bool
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { evilHit = true }))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(207)
		_, _ = w.Write([]byte(multistatus(davResp("/", `<d:current-user-principal><d:href>`+evil.URL+`/p/</d:href></d:current-user-principal>`))))
	}))
	defer srv.Close()
	_, err := CardDAV(context.Background(), srv.Client(), srv.URL, "user", "secret", "")
	if !errors.Is(err, errRefusedHost) || evilHit {
		t.Fatalf("err=%v evilHit=%v", err, evilHit)
	}
}

func TestParseVCardBirthdays(t *testing.T) {
	for in, want := range map[string]string{
		"BDAY:19900402":                          "1990-04-02",
		"BDAY:1990-04-02":                        "1990-04-02",
		"BDAY:--0402":                            "--04-02",
		"BDAY:--04-02":                           "--04-02",
		"BDAY;VALUE=date:19900402T000000Z":       "1990-04-02",
		"BDAY;X-APPLE-OMIT-YEAR=1604:1604-04-02": "--04-02",
		"BDAY;VALUE=text:circa 1800":             "",
	} {
		c, ok := parseVCard("BEGIN:VCARD\nVERSION:4.0\nEMAIL:a@b.c\n" + in + "\nEND:VCARD")
		if !ok || c.Birthday != want {
			t.Errorf("%s: got %q want %q", in, c.Birthday, want)
		}
	}
}

// routeRT sends every request to target over plain http, remembering the
// host the client meant in X-Orig-Host. It lets https discovery run against
// an httptest server without weakening the https-only production rule.
type routeRT struct{ target string }

func (rt routeRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.Header.Set("X-Orig-Host", req.URL.Hostname())
	r2.URL.Scheme = "http"
	r2.URL.Host = rt.target
	r2.Host = ""
	return http.DefaultTransport.RoundTrip(r2)
}

type fakeResolver map[string][]*net.SRV

func (f fakeResolver) LookupSRV(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
	if s, ok := f["_"+service+"._"+proto+"."+name]; ok {
		return "", s, nil
	}
	return "", nil, errors.New("no such host")
}

func TestDiscoverCardDAV(t *testing.T) {
	f := &davFake{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	hc := &http.Client{Transport: routeRT{target: strings.TrimPrefix(srv.URL, "http://")}}
	res := fakeResolver{"_carddavs._tcp.srvdomain.org": {
		{Target: "evil.example.", Port: 443}, // outside the trusted names: skipped
		{Target: "dav.srvdomain.org.", Port: 8443},
	}}
	ctx := context.Background()
	for _, tc := range []struct {
		name, email, imap, want string
		wantErr                 error
	}{
		{"well-known redirect", "me@example.com", "imap.example.com", "https://dav.example.com/", nil},
		{"srv", "me@srvdomain.org", "", "https://dav.srvdomain.org:8443/", nil},
		{"known host", "me@icloud.com", "imap.mail.me.com", "https://contacts.icloud.com/", nil},
		{"foreign redirect", "me@foreign.test", "", "", ErrNoAddressBook},
		{"plain http redirect", "me@plain.test", "", "", ErrNoAddressBook},
	} {
		got, err := DiscoverCardDAV(ctx, hc, res, tc.email, tc.imap, "user", "secret")
		if got != tc.want || !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: got %q, %v; want %q, %v", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
	if n := f.hit("evil.example"); n != 0 {
		t.Errorf("evil.example contacted %d times", n)
	}
	if n := f.hit("dav.plain.test"); n != 0 {
		t.Errorf("plain-http host contacted %d times", n)
	}
	// The discovered URL works with CardDAV (same routing).
	out, err := CardDAV(ctx, hc, "https://dav.example.com/", "user", "secret", "")
	if err != nil || len(out.Cards) != 2 {
		t.Fatalf("CardDAV on discovered URL: %v %+v", err, out)
	}
	if _, err := DiscoverCardDAV(ctx, hc, res, "me@example.com", "", "user", "bad"); err == nil {
		t.Error("wrong password: want error")
	} else if he := (*HTTPError)(nil); !errors.As(err, &he) || he.Status != 401 {
		t.Errorf("wrong password: got %v", err)
	}
}

func TestRegistrable(t *testing.T) {
	for in, want := range map[string]string{
		"imap.example.com":   "example.com",
		"example.com":        "example.com",
		"mail.example.co.uk": "example.co.uk",
		"a.b.example.com.au": "example.com.au",
		"mail.example.de":    "example.de",
		"127.0.0.1":          "127.0.0.1",
	} {
		if got := registrable(in); got != want {
			t.Errorf("registrable(%q) = %q, want %q", in, got, want)
		}
	}
}
