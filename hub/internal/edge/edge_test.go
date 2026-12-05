package edge

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEncodeDecode(t *testing.T) {
	h := CloudflareAccess("abc.access", "s3cr3t-0123")
	got, err := Decode(Encode(h))
	if err != nil || got["CF-Access-Client-Id"] != "abc.access" || got["CF-Access-Client-Secret"] != "s3cr3t-0123" {
		t.Fatalf("roundtrip: %v %v", got, err)
	}
	if Encode(nil) != "" || CloudflareAccess("", "") != nil {
		t.Fatal("empty headers must encode to nothing")
	}
	if h, err := Decode(""); h != nil || err != nil {
		t.Fatal("empty decode")
	}
	if strings.ContainsAny(Encode(h), "+/=") {
		t.Fatal("not URL-safe")
	}
	for _, bad := range []string{"%%%", "bm90LWpzb24", Encode(map[string]string{"Authorization": "x"})} {
		if _, err := Decode(bad); err == nil {
			t.Fatalf("Decode(%q) accepted", bad)
		}
	}
}

func TestValid(t *testing.T) {
	bad := []map[string]string{
		{"Cookie": "a"}, {"Host": "x"}, {"X-MC-Client": "web"}, {"Sec-WebSocket-Key": "x"},
		{"Bad Name": "x"}, {"X-A": ""}, {"X-A": "line\nbreak"}, {"": "x"},
		{"A": "1", "B": "2", "C": "3", "D": "4", "E": "5"},
	}
	for _, h := range bad {
		if Valid(h) == nil {
			t.Fatalf("Valid(%v) = nil", h)
		}
	}
	if err := Valid(CloudflareAccess("id", "secret")); err != nil {
		t.Fatal(err)
	}
}

func TestTransportAddsHeadersAndDetectsGateway(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Id") == "id" && r.Header.Get("CF-Access-Client-Secret") == "secret" {
			io.WriteString(w, `{"ok":true}`)
			return
		}
		http.Redirect(w, r, "https://team.cloudflareaccess.com/cdn-cgi/access/login/hub", http.StatusFound)
	}))
	defer gateway.Close()
	host := strings.TrimPrefix(gateway.URL, "http://")
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	ok := &http.Client{Transport: Transport(nil, host, CloudflareAccess("id", "secret")), CheckRedirect: noRedirect}
	res, err := ok.Get(gateway.URL + "/api/v1/info")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("with token: %v %v", res, err)
	}
	res.Body.Close()

	// Following redirects is the default: the gateway's login page must
	// never be mistaken for a Hub answer.
	none := &http.Client{Transport: Transport(nil, host, nil)}
	if _, err := none.Get(gateway.URL + "/api/v1/info"); err == nil || !strings.Contains(err.Error(), ErrBlocked.Error()) {
		t.Fatalf("without token: %v", err)
	}

	// Other hosts get neither the headers nor the check.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Secret") != "" {
			t.Error("gateway secret leaked to another host")
		}
		http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
	}))
	defer other.Close()
	res, err = (&http.Client{Transport: Transport(nil, host, CloudflareAccess("id", "secret")), CheckRedirect: noRedirect}).Get(other.URL + "/api/x")
	if err != nil || res.StatusCode != http.StatusFound {
		t.Fatalf("other host: %v %v", res, err)
	}
	res.Body.Close()
}
