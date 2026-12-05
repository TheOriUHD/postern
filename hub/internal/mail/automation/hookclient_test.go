package automation

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestHookPolicy(t *testing.T) {
	strict, lan := hookPolicy{}, hookPolicy{allowLAN: true}
	for _, c := range []struct {
		ip            string
		strict, inLAN bool
	}{
		{"8.8.8.8", true, true},
		{"2606:4700::1111", true, true},
		{"127.0.0.1", false, false},
		{"::1", false, false},
		{"169.254.169.254", false, false}, // cloud metadata
		{"fe80::1", false, false},
		{"0.0.0.0", false, false},
		{"224.0.0.1", false, false},
		{"10.1.2.3", false, true},
		{"172.16.0.9", false, true},
		{"192.168.1.10", false, true},
		{"100.64.0.1", false, true},
		{"fd00::5", false, true},
		{"::ffff:10.0.0.1", false, true},
		{"::ffff:127.0.0.1", false, false},
	} {
		ip := netip.MustParseAddr(c.ip)
		if got := strict.allowed(ip); got != c.strict {
			t.Errorf("%s strict: %v", c.ip, got)
		}
		if got := lan.allowed(ip); got != c.inLAN {
			t.Errorf("%s with LAN: %v", c.ip, got)
		}
	}
}

func TestCheckHookURL(t *testing.T) {
	strict, lan := hookPolicy{}, hookPolicy{allowLAN: true}
	for _, c := range []struct {
		url           string
		strict, inLAN bool
	}{
		{"https://hooks.example.com/x", true, true},
		{"http://hooks.example.com:8080/x", true, true},
		{"ftp://hooks.example.com/x", false, false},
		{"https://user:pw@hooks.example.com/x", false, false},
		{"http://localhost:9000/", false, false},
		{"http://api.localhost/", false, false},
		{"http://127.0.0.1/", false, false},
		{"http://[::1]:80/", false, false},
		{"http://169.254.169.254/latest/meta-data", false, false},
		{"http://192.168.1.5/hook", false, true},
		{"http://nas.local/hook", false, true},
		{"http://nas/hook", false, true},
		{"http://svc.internal/hook", false, true},
		{"https:///nohost", false, false},
	} {
		if got := checkHookURL(c.url, strict) == nil; got != c.strict {
			t.Errorf("%s strict: %v", c.url, got)
		}
		if got := checkHookURL(c.url, lan) == nil; got != c.inLAN {
			t.Errorf("%s with LAN: %v", c.url, got)
		}
	}
}

// Every connection is checked, also the one a redirect leads to.
func TestHookClientChecksRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metadata":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
		case "/v6":
			http.Redirect(w, r, "http://[::1]:9/x", http.StatusTemporaryRedirect)
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	loopback := netip.MustParseAddr("127.0.0.1")
	c := newHookClient(func(ip netip.Addr) bool { return ip == loopback }, 5*time.Second)
	resp, err := c.Post(srv.URL+"/ok", "application/json", nil)
	if err != nil || resp.StatusCode != 204 {
		t.Fatalf("allowed address: %v", err)
	}
	resp.Body.Close()
	for _, p := range []string{"/metadata", "/v6"} {
		_, err := c.Post(srv.URL+p, "application/json", nil)
		if !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: redirect not blocked: %v", p, err)
		}
	}
	// The production client refuses the loopback test server outright.
	strict := newHookClient(hookPolicy{}.allowed, 5*time.Second)
	if _, err := strict.Post(srv.URL+"/ok", "application/json", nil); !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("loopback reached: %v", err)
	}
}

func TestNoReplyAddresses(t *testing.T) {
	for addr, want := range map[string]bool{
		"noreply@shop.test": true, "no-reply@shop.test": true, "no_reply@x.de": true, "do-not-reply@x.de": true, "donotreply@x.de": true,
		"mailer-daemon@x.de": true, "MAILER-DAEMON@x.de": true, "postmaster@x.de": true, "bounces+123@x.de": true, "news-bounces@x.de": true,
		"list-request@x.de": true, "owner-list@x.de": true, "info.noreply@x.de": true, "": true, "nobody": true,
		"ann@shop.test": false, "noreen@x.de": false, "replyall@x.de": false, "bounceback.fan@x.de": false, "requester@x.de": false,
	} {
		if got := isNoReplyAddress(addr); got != want {
			t.Errorf("%q: %v", addr, got)
		}
	}
}
