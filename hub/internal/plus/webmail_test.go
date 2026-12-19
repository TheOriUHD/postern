package plus

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/platform"
)

func TestWebmailNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "/",
		"/":                      "/",
		"/mail/inbox?q=a":        "/mail/inbox?q=a",
		"//evil.example":         "/",
		"/\\evil.example":        "/",
		"https://evil.example/":  "/",
		"/api/v1/auth/logout":    "/",
		"/_postern/enter?t=x":    "/",
		"mail":                   "/",
		"/mail\r\nSet-Cookie: x": "/",
	} {
		if got := webmailNext(in); got != want {
			t.Errorf("webmailNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// The web app at one address: portal sign-in → webmail host → the account's Hub, signed in.
func TestWebmail(t *testing.T) {
	if hubBin == "" {
		t.Skip("POSTERN_PLUS_SKIP_FLOW is set")
	}
	port := freePort(t)
	cfg := testConfig(t, port)
	cfg.WebmailURL = fmt.Sprintf("http://webmail.test:%d", port)
	if err := cfg.finalize(); err != nil {
		t.Fatal(err)
	}
	e := startEnv(t, cfg)

	// A browser that reaches webmail.test at the service.
	newWebBrowser := func() *browser {
		jar, _ := cookiejar.New(nil)
		d := &net.Dialer{Timeout: 5 * time.Second}
		tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.HasPrefix(addr, "webmail.test:") {
				addr = "127.0.0.1:" + strings.TrimPrefix(addr, "webmail.test:")
			}
			return d.DialContext(ctx, network, addr)
		}}
		return &browser{t: t, c: &http.Client{Jar: jar, Timeout: 60 * time.Second, Transport: tr}}
	}
	owner := newWebBrowser()
	e.signup(owner, "wendy@example.com", "Wendy", "")
	e.want(e.api(owner, "POST", "/api/hub", map[string]string{"plan": "plus", "period": "month"}), 202, "create hub")
	sess := e.waitHub(owner)
	ek := e.setupEncryption(owner, sess.Hub.HubUserID)
	e.unlock(owner, ek.dek)

	// The portal hands out the webmail address.
	r := e.api(owner, "GET", "/api/app/webapp", nil)
	e.want(r, 200, "webapp url")
	var wa struct{ URL string }
	r.decode(t, &wa)
	if wa.URL != cfg.URL+"/webmail" {
		t.Fatalf("webapp url %q", wa.URL)
	}
	var conf struct {
		WebmailURL string `json:"webmailUrl"`
	}
	e.api(owner, "GET", "/api/config", nil).decode(t, &conf)
	if conf.WebmailURL != cfg.WebmailURL {
		t.Fatalf("config webmailUrl %q", conf.WebmailURL)
	}

	// Before entering: the API says 401, pages go to the portal.
	e.want(owner.do("GET", cfg.WebmailURL+"/api/v1/plus", nil, map[string]string{"X-MC-Client": "web"}), 401, "webmail api without route")
	noFollow := &http.Client{Jar: owner.c.Jar, Transport: owner.c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Get(cfg.WebmailURL + "/mail/inbox")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if loc := res.Header.Get("Location"); res.StatusCode != 302 || loc != cfg.URL+"/webmail?next=%2Fmail%2Finbox" {
		t.Fatalf("webmail without route: %d %q", res.StatusCode, loc)
	}

	// The web app's own files load without a route (service worker script fetches carry no cookie).
	e.want(newWebBrowser().do("GET", cfg.WebmailURL+"/sw.js", nil, nil), 200, "sw.js without route")
	e.want(newWebBrowser().do("GET", cfg.WebmailURL+"/manifest.webmanifest", nil, nil), 200, "manifest without route")

	// Following the address signs in through the portal session and lands on the Hub.
	r = owner.do("GET", cfg.WebmailURL+"/settings", nil, nil)
	if r.code >= 400 {
		t.Fatalf("entering webmail: %d %s", r.code, r.body)
	}
	r = e.hubCall(owner, cfg.WebmailURL, "GET", "/api/v1/plus", nil)
	e.want(r, 200, "webmail /plus after sign-in")
	var pi platform.PlusInfo
	r.decode(t, &pi)
	if !pi.Hosted || pi.Role != "owner" {
		t.Fatalf("plus info via webmail: %+v", pi)
	}
	// The Hub sees the webmail address as its own (sign-in, links, passkeys).
	r = e.hubCall(owner, cfg.WebmailURL, "GET", "/api/v1/hub", nil)
	if r.code == 200 && strings.Contains(string(r.body), `"publicUrl"`) && !strings.Contains(string(r.body), "webmail.test") {
		t.Fatalf("hub info via webmail doesn't name the webmail address: %s", r.body)
	}
	// The routing cookie stays with the service.
	u, _ := url.Parse(cfg.WebmailURL)
	var routed bool
	for _, c := range owner.c.Jar.Cookies(u) {
		routed = routed || c.Name == webmailCookie
	}
	if !routed {
		t.Fatal("no routing cookie on the webmail host")
	}

	// Adding Gmail from webmail: Google's answer comes back (through the service) to the Hub's own
	// address, where this browser isn't signed in; the Hub hands it to webmail, which is.
	r = owner.do("POST", cfg.WebmailURL+"/api/v1/mailboxes/oauth/start", map[string]string{"provider": "gmail", "returnTo": "/settings/mail"},
		map[string]string{"X-MC-Client": "web", "Origin": cfg.WebmailURL})
	e.want(r, 200, "oauth start on webmail")
	var st struct {
		AuthURL string `json:"authUrl"`
	}
	r.decode(t, &st)
	au, _ := url.Parse(st.AuthURL)
	state := au.Query().Get("state")
	if state == "" {
		t.Fatalf("no state in %s", st.AuthURL)
	}
	res, err = noFollow.Get(sess.Hub.URL + "/api/v1/oauth/callback/google?state=" + url.QueryEscape(state) + "&error=access_denied")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back := res.Header.Get("Location")
	if res.StatusCode != 302 || !strings.HasPrefix(back, cfg.WebmailURL+"/api/v1/oauth/callback/google?") {
		t.Fatalf("callback on the Hub's address: %d %q", res.StatusCode, back)
	}
	res, err = noFollow.Get(back)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	// Signed in there: the Hub got as far as Google's answer (cancelled here), back on webmail.
	if loc := res.Header.Get("Location"); res.StatusCode != 302 || !strings.HasPrefix(loc, cfg.WebmailURL+"/settings/mail?mailboxError=") || !strings.Contains(loc, "cancelled") {
		t.Fatalf("callback on webmail: %d %q", res.StatusCode, loc)
	}

	// A ticket works once.
	res, err = noFollow.Get(cfg.URL + "/webmail?next=%2Fmail")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	enter := res.Header.Get("Location")
	if res.StatusCode != 302 || !strings.HasPrefix(enter, cfg.WebmailURL+webmailEnterPath+"?t=") {
		t.Fatalf("portal /webmail: %d %q", res.StatusCode, enter)
	}
	stranger := newWebBrowser()
	sres, err := (&http.Client{Jar: stranger.c.Jar, Transport: stranger.c.Transport, CheckRedirect: noFollow.CheckRedirect}).Get(enter)
	if err != nil {
		t.Fatal(err)
	}
	sres.Body.Close()
	if loc := sres.Header.Get("Location"); !strings.HasPrefix(loc, "/api/v1/auth/oidc/start") {
		t.Fatalf("first use of a ticket: %d %q", sres.StatusCode, loc)
	}
	sres, err = (&http.Client{Jar: newWebBrowser().c.Jar, Transport: stranger.c.Transport, CheckRedirect: noFollow.CheckRedirect}).Get(enter)
	if err != nil {
		t.Fatal(err)
	}
	sres.Body.Close()
	if loc := sres.Header.Get("Location"); !strings.HasPrefix(loc, cfg.URL+"/webmail") {
		t.Fatalf("second use of a ticket: %d %q", sres.StatusCode, loc)
	}
	// The stranger has a route but no Hub session: the Hub's OIDC sends them to the portal sign-in.
	r = e.hubCall(stranger, cfg.WebmailURL, "GET", "/api/v1/plus", nil)
	if r.code == 200 {
		t.Fatalf("a route alone signed a browser in: %s", r.body)
	}

	// A forged routing cookie goes nowhere.
	forged := newWebBrowser()
	forged.c.Jar.SetCookies(u, []*http.Cookie{{Name: webmailCookie, Value: "eA.00"}})
	e.want(forged.do("GET", cfg.WebmailURL+"/api/v1/plus", nil, nil), 401, "forged route")
}
