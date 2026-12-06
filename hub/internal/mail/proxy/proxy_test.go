package proxy

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func get(h http.Handler, s *Signer, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", s.URL(remote), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSigner(t *testing.T) {
	s := NewSigner([]byte("k1"))
	remote := "https://cdn.example.com/a.png?x=1&y=2"
	u, err := url.Parse(s.URL(remote))
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != Path || u.Query().Get("url") != remote {
		t.Fatalf("url: %s", s.URL(remote))
	}
	sig := u.Query().Get("sig")
	if !s.Valid(remote, sig) {
		t.Fatal("valid signature rejected")
	}
	if s.Valid(remote+"x", sig) || s.Valid("https://cdn.example.com/b.png", sig) {
		t.Fatal("tampered url accepted")
	}
	if NewSigner([]byte("k2")).Valid(remote, sig) {
		t.Fatal("other key accepted")
	}
	if s.Valid(remote, "") || s.Valid(remote, "!!!") || s.Valid(remote, base64.RawURLEncoding.EncodeToString([]byte("short"))) {
		t.Fatal("garbage signature accepted")
	}
}

func TestBadRequests(t *testing.T) {
	s := NewSigner([]byte("k"))
	h := New(s, Options{})
	cases := []struct {
		target string
		status int
	}{
		{Path, 400},
		{Path + "?url=https%3A%2F%2Fx.example%2Fa.png", 400},
		{Path + "?url=https%3A%2F%2Fx.example%2Fa.png&sig=bad", 403},
		{s.URL("ftp://x.example/a.png"), 400},
		{s.URL("javascript:alert(1)"), 400},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", c.target, nil))
		if rec.Code != c.status {
			t.Errorf("%s: status %d want %d", c.target, rec.Code, c.status)
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: no error body", c.target)
		}
	}
	// Tampered: signature of a different URL.
	sigA := mustQuery(t, s.URL("https://x.example/a.png")).Get("sig")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", Path+"?url="+url.QueryEscape("https://x.example/b.png")+"&sig="+sigA, nil))
	if rec.Code != 403 {
		t.Errorf("tampered: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", s.URL("https://x.example/a.png"), nil))
	if rec.Code != 405 {
		t.Errorf("post: %d", rec.Code)
	}
}

func mustQuery(t *testing.T, s string) url.Values {
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestSSRFRefused(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	s := NewSigner([]byte("k"))
	h := New(s, Options{})
	for _, target := range []string{
		"http://127.0.0.1:" + port + "/x.png",
		"http://[::1]:" + port + "/x.png",
		"http://10.1.2.3/x.png",
		"http://169.254.169.254/latest/meta-data/",
		"http://192.168.1.1/x.png",
		"http://172.16.0.5/x.png",
		"http://100.64.0.1/x.png",
		"http://0.0.0.0:" + port + "/x.png",
		"http://[::ffff:127.0.0.1]:" + port + "/x.png",
		"http://[fd00::1]/x.png",
		"http://localhost:" + port + "/x.png",
		"http://2130706433:" + port + "/x.png", // decimal 127.0.0.1 (Go does not parse it; must not reach loopback)
	} {
		rec := get(h, s, target)
		if rec.Code == 200 {
			t.Errorf("%s: fetched (status %d)", target, rec.Code)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("private server was contacted %d times", hits.Load())
	}
	// The dial-time guard (DNS resolution) also refuses loopback for names
	// that pass the early literal check.
	u, _ := url.Parse("http://localhost:" + port + "/x.png")
	if e, status, _, _ := h.fetch(context.Background(), u); e != nil || status != 403 {
		t.Fatalf("dial guard: entry=%v status=%d", e != nil, status)
	}
	if hits.Load() != 0 {
		t.Fatal("dial guard leaked")
	}
}

func TestRedirectToPrivateRefused(t *testing.T) {
	var privateHits atomic.Int32
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateHits.Add(1)
		w.Write(pngBytes(t))
	}))
	defer private.Close()
	target := ""
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer public.Close()
	pubPort, _ := strconv.Atoi(public.URL[strings.LastIndex(public.URL, ":")+1:])

	s := NewSigner([]byte("k"))
	h := New(s, Options{})
	// Treat only the "public" test server as public.
	h.allowAddr = func(ip netip.Addr, port int) bool {
		return (ip.IsLoopback() && port == pubPort) || PublicAddr(ip)
	}
	for _, target = range []string{private.URL + "/x.png", "http://169.254.169.254/latest", "http://10.0.0.1/x.png"} {
		rec := get(h, s, public.URL+"/start.png")
		if rec.Code != 403 {
			t.Errorf("redirect to %s: status %d", target, rec.Code)
		}
	}
	if privateHits.Load() != 0 {
		t.Fatal("private server contacted via redirect")
	}
}

func TestFetchServeAndCache(t *testing.T) {
	img := pngBytes(t)
	var hits atomic.Int32
	var gotCookie, gotReferer, gotUA, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotCookie, gotReferer, gotUA, gotAccept = r.Header.Get("Cookie"), r.Header.Get("Referer"), r.Header.Get("User-Agent"), r.Header.Get("Accept")
		switch r.URL.Path {
		case "/redirect.png":
			http.Redirect(w, r, "/a.png", http.StatusFound)
			return
		case "/a.png":
			http.SetCookie(w, &http.Cookie{Name: "track", Value: "1"})
			w.Header().Set("Content-Type", "text/html") // lies; we sniff
			w.Write(img)
		case "/page.html":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("<html><script>alert(1)</script></html>"))
		case "/x.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
		case "/big.png":
			w.Write(append(img, make([]byte, 2048)...))
		case "/404.png":
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := NewSigner([]byte("k"))
	h := New(s, Options{AllowPrivate: true, MaxBytes: 1024})

	req := httptest.NewRequest("GET", s.URL(srv.URL+"/redirect.png"), nil)
	req.Header.Set("Cookie", "mc_session=secret")
	req.Header.Set("Referer", "https://hub.example/mail/inbox")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatalf("fetch: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("content-type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Errorf("cache-control %q", cc)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("security headers: %v", rec.Header())
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("upstream cookie forwarded")
	}
	// The apps show mail in documents without an origin of their own (the phone's web view at
	// about:blank, the web app's sandboxed frame): "same-origin" made WebKit refuse every image.
	if corp := rec.Header().Get("Cross-Origin-Resource-Policy"); corp != "cross-origin" {
		t.Errorf("Cross-Origin-Resource-Policy %q, want cross-origin", corp)
	}
	if gotCookie != "" || gotReferer != "" {
		t.Errorf("leaked cookie=%q referer=%q", gotCookie, gotReferer)
	}
	if gotUA != "Postern-ImageProxy/1.0" || gotAccept != "image/*" {
		t.Errorf("ua=%q accept=%q", gotUA, gotAccept)
	}
	before := hits.Load()
	for i := 0; i < 3; i++ {
		if rec := get(h, s, srv.URL+"/redirect.png"); rec.Code != 200 {
			t.Fatalf("cached: %d", rec.Code)
		}
	}
	if hits.Load() != before {
		t.Errorf("cache miss: upstream called %d more times", hits.Load()-before)
	}

	for path, want := range map[string]int{"/page.html": 502, "/x.svg": 502, "/big.png": 413, "/404.png": 502} {
		if rec := get(h, s, srv.URL+path); rec.Code != want {
			t.Errorf("%s: %d want %d (%s)", path, rec.Code, want, rec.Body.String())
		}
	}

	// HEAD has no body.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("HEAD", s.URL(srv.URL+"/a.png"), nil))
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("head: %d len=%d", rec.Code, rec.Body.Len())
	}
}

func TestLRUEviction(t *testing.T) {
	c := newLRU(2, 1000)
	c.put(&entry{key: "a", body: []byte("1")})
	c.put(&entry{key: "b", body: []byte("2")})
	c.get("a")
	c.put(&entry{key: "c", body: []byte("3")})
	if _, ok := c.get("b"); ok {
		t.Error("b should be evicted")
	}
	if _, ok := c.get("a"); !ok {
		t.Error("a should stay")
	}
	c.put(&entry{key: "huge", body: make([]byte, 600)})
	if _, ok := c.get("huge"); ok {
		t.Error("oversized entry cached")
	}
}

func TestPublicAddr(t *testing.T) {
	for s, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.0.0.1": false, "::1": false,
		"169.254.169.254": false, "fe80::1": false, "100.100.1.1": false, "::ffff:192.168.0.1": false,
		"0.0.0.0": false, "224.0.0.1": false, "fd12::1": false,
	} {
		if got := PublicAddr(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: %v want %v", s, got, want)
		}
	}
}

func TestUserBoundURLs(t *testing.T) {
	s := NewSigner([]byte("key"))
	now := time.Unix(1_800_000_000, 0)
	remote := "https://cdn.example.com/a.png"
	u, err := url.Parse(s.UserURL(remote, "usr_1", now.Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if user, ok := s.CheckUser(q, now); !ok || user != "usr_1" {
		t.Fatalf("valid url rejected: %v", q)
	}
	if _, ok := s.CheckUser(q, now.Add(2*time.Hour)); ok {
		t.Fatal("expired url accepted")
	}
	for _, mut := range []func(url.Values){
		func(v url.Values) { v.Set("u", "usr_2") },
		func(v url.Values) { v.Set("exp", "9999999999") },
		func(v url.Values) { v.Set("url", remote+"x") },
		func(v url.Values) { v.Set("sig", "AAAA") },
	} {
		c := url.Values{}
		for k, vs := range q {
			c[k] = append([]string(nil), vs...)
		}
		mut(c)
		if _, ok := s.CheckUser(c, now); ok {
			t.Fatalf("tampered url accepted: %v", c)
		}
	}
	// The legacy signature can't be replayed as a user-bound one.
	legacy := mustQuery(t, s.URL(remote))
	legacy.Set("u", "usr_1")
	legacy.Set("exp", "9999999999")
	if _, ok := s.CheckUser(legacy, now); ok {
		t.Fatal("legacy signature accepted as user-bound")
	}
	// The handler enforces expiry.
	h := New(s, Options{Now: func() time.Time { return now.Add(2 * time.Hour) }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", u.String(), nil))
	if rec.Code != 403 {
		t.Fatalf("expired: %d", rec.Code)
	}
}
