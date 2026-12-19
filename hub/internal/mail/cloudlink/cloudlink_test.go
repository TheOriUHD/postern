package cloudlink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

func init() {
	oneDriveChunk = 320 << 10
	gdriveChunk = 256 << 10
	retryDelay = 0
}

type authRT struct{ base http.RoundTripper }

func (a authRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer secret")
	return a.base.RoundTrip(r)
}

func clients(srv *httptest.Server) (hc, plain *http.Client) {
	return &http.Client{Transport: authRT{srv.Client().Transport}}, srv.Client()
}

func data(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

type calls struct {
	mu    sync.Mutex
	lines []string
}

func (l *calls) add(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}

func (l *calls) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// fakeOneDrive serves createUploadSession, the upload URL and createLink.
func fakeOneDrive(t *testing.T, size int, anonymousForbidden bool, lg *calls) (*httptest.Server, *bytes.Buffer) {
	got := &bytes.Buffer{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, ":/createUploadSession"):
			if auth == "" {
				t.Error("createUploadSession without token")
			}
			lg.add("session %s", r.URL.EscapedPath())
			var body struct {
				Item map[string]string `json:"item"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if body.Item["@microsoft.graph.conflictBehavior"] != "rename" {
				t.Errorf("conflictBehavior = %q", body.Item["@microsoft.graph.conflictBehavior"])
			}
			lg.add("name %s", body.Item["name"])
			fmt.Fprintf(w, `{"uploadUrl":%q}`, srv.URL+"/upload/abc")
		case r.URL.Path == "/upload/abc" && r.Method == "PUT":
			if auth != "" {
				t.Error("token sent to the upload URL")
			}
			lg.add("put %s len=%d", r.Header.Get("Content-Range"), r.ContentLength)
			n, _ := io.Copy(got, r.Body)
			if got.Len() < size {
				w.WriteHeader(202)
				fmt.Fprintf(w, `{"nextExpectedRanges":["%d-"]}`, got.Len())
				return
			}
			_ = n
			w.WriteHeader(201)
			fmt.Fprint(w, `{"id":"ITEM1"}`)
		case r.URL.Path == "/upload/abc" && r.Method == "DELETE":
			lg.add("delete")
			w.WriteHeader(204)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/drive/items/ITEM1/createLink"):
			if auth == "" {
				t.Error("createLink without token")
			}
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			lg.add("link %s", body["scope"])
			if body["scope"] == "anonymous" && anonymousForbidden {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"error":{"code":"accessDenied","message":"no anonymous links"}}`)
				return
			}
			fmt.Fprintf(w, `{"link":{"webUrl":"https://1drv.ms/%s"}}`, body["scope"])
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func TestOneDriveMultiChunk(t *testing.T) {
	size := 320<<10*2 + 1000
	lg := &calls{}
	srv, got := fakeOneDrive(t, size, false, lg)
	hc, plain := clients(srv)
	in := data(size)
	link, err := OneDrive(context.Background(), hc, plain, srv.URL+"/v1.0", "/me", "a/b:c?.pdf", int64(size), bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if link != (Link{URL: "https://1drv.ms/anonymous", Scope: "anyone"}) {
		t.Fatalf("link = %+v", link)
	}
	if !bytes.Equal(got.Bytes(), in) {
		t.Fatal("uploaded bytes differ")
	}
	want := strings.Join([]string{
		"session /v1.0/me/drive/root:/Postern%20attachments/ab_c_.pdf:/createUploadSession",
		"name ab_c_.pdf",
		"put bytes 0-327679/656360 len=327680",
		"put bytes 327680-655359/656360 len=327680",
		"put bytes 655360-656359/656360 len=1000",
		"link anonymous",
	}, "\n")
	if lg.all() != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", lg.all(), want)
	}
}

func TestOneDriveOrganizationFallback(t *testing.T) {
	lg := &calls{}
	srv, _ := fakeOneDrive(t, 10, true, lg)
	hc, plain := clients(srv)
	link, err := OneDrive(context.Background(), hc, plain, srv.URL, "/users/a@b.c", "x.txt", 10, bytes.NewReader(data(10)))
	if err != nil {
		t.Fatal(err)
	}
	if link != (Link{URL: "https://1drv.ms/organization", Scope: "organization"}) {
		t.Fatalf("link = %+v", link)
	}
	if !strings.Contains(lg.all(), "link anonymous\nlink organization") {
		t.Fatal(lg.all())
	}
}

func TestOneDriveShortReadCancels(t *testing.T) {
	lg := &calls{}
	srv, _ := fakeOneDrive(t, 320<<10*3, false, lg)
	hc, plain := clients(srv)
	_, err := OneDrive(context.Background(), hc, plain, srv.URL, "/me", "x", 320<<10*3, bytes.NewReader(data(320<<10+5)))
	if err == nil || !strings.Contains(err.Error(), "ended before") {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasSuffix(lg.all(), "delete") {
		t.Fatal(lg.all())
	}
}

func TestOneDriveRewindRefused(t *testing.T) {
	var deleted bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "createUploadSession"):
			fmt.Fprintf(w, `{"uploadUrl":%q}`, srv.URL+"/up")
		case r.Method == "PUT":
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(202)
			fmt.Fprint(w, `{"nextExpectedRanges":["0-"]}`)
		case r.Method == "DELETE":
			deleted = true
		}
	}))
	defer srv.Close()
	hc, plain := clients(srv)
	_, err := OneDrive(context.Background(), hc, plain, srv.URL, "/me", "x", 320<<10*2, bytes.NewReader(data(320<<10*2)))
	if err == nil || !strings.Contains(err.Error(), "rewound") || !deleted {
		t.Fatalf("err = %v deleted = %v", err, deleted)
	}
}

func TestOneDriveTooLargeAndBadUploadURL(t *testing.T) {
	_, err := OneDrive(context.Background(), nil, nil, "http://unused", "/me", "x", MaxSize+1, nil)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			return
		}
		fmt.Fprint(w, `{"uploadUrl":"http://evil.example/up"}`)
	}))
	defer srv.Close()
	hc, plain := clients(srv)
	plain.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	_, err = OneDrive(context.Background(), hc, plain, srv.URL, "/me", "x", 3, strings.NewReader("abc"))
	if err == nil || !strings.Contains(err.Error(), "upload URL") {
		t.Fatal(err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOneDriveName(t *testing.T) {
	for in, want := range map[string]string{
		"":               "file",
		"  ":             "file",
		"a\x00b\nc.txt":  "abc.txt",
		`d\e/f.txt`:      "def.txt",
		`x:*?"<>|#%.zip`: "x_________.zip",
		"report. ":       "report",
		"Grüße 2026.pdf": "Grüße 2026.pdf",
	} {
		if got := oneDriveName(in); got != want {
			t.Errorf("oneDriveName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHTTPErrorMapping(t *testing.T) {
	e := httpError(403, []byte(`{"error":{"code":403,"message":"nope","errors":[{"reason":"insufficientPermissions"}]}}`))
	if e.Code != "insufficientPermissions" || e.Message != "nope" {
		t.Fatalf("%+v", e)
	}
	e = httpError(404, []byte(`{"error":{"code":"itemNotFound","message":"gone"}}`))
	if e.Code != "itemNotFound" || e.Message != "gone" {
		t.Fatalf("%+v", e)
	}
}

// fakeGoogle serves the resumable upload, permissions and file GET.
type fakeGoogle struct {
	t        *testing.T
	srv      *httptest.Server
	lg       calls
	got      bytes.Buffer
	foreign  string // Location to hand out instead of our own
	noLink   bool
	failOnce bool
	badRange bool
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	f := &fakeGoogle{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGoogle) serve(w http.ResponseWriter, r *http.Request) {
	t := f.t
	if r.Header.Get("Authorization") == "" {
		t.Errorf("%s %s without token", r.Method, r.URL)
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
		if r.URL.Query().Get("uploadType") != "resumable" {
			t.Error("not resumable")
		}
		var meta map[string]string
		json.NewDecoder(r.Body).Decode(&meta)
		f.lg.add("init %s %s %s len=%q", meta["name"], meta["mimeType"], r.Header.Get("X-Upload-Content-Type"), r.Header.Get("X-Upload-Content-Length"))
		loc := f.srv.URL + "/upload/drive/v3/files?uploadType=resumable&upload_id=S1"
		if f.foreign != "" {
			loc = f.foreign
		}
		w.Header().Set("Location", loc)
	case r.Method == "PUT" && r.URL.Query().Get("upload_id") == "S1":
		cr := r.Header.Get("Content-Range")
		f.lg.add("put %s", cr)
		if f.failOnce {
			f.failOnce = false
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(503)
			return
		}
		io.Copy(&f.got, r.Body)
		if strings.HasSuffix(cr, "/*") {
			n := f.got.Len()
			if f.badRange {
				n -= 10
			}
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
			w.WriteHeader(308)
			return
		}
		var total int
		fmt.Sscanf(cr[strings.LastIndex(cr, "/")+1:], "%d", &total)
		if f.got.Len() < total {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", f.got.Len()-1))
			w.WriteHeader(308)
			return
		}
		if f.noLink {
			fmt.Fprint(w, `{"id":"F1"}`)
			return
		}
		fmt.Fprint(w, `{"id":"F1","webViewLink":"https://drive.google.com/file/d/F1/view"}`)
	case r.Method == "DELETE":
		f.lg.add("delete")
		w.WriteHeader(499)
	case r.Method == "POST" && r.URL.Path == "/drive/v3/files/F1/permissions":
		var p map[string]string
		json.NewDecoder(r.Body).Decode(&p)
		f.lg.add("permission %s %s", p["role"], p["type"])
		fmt.Fprint(w, `{"id":"anyoneWithLink"}`)
	case r.Method == "GET" && r.URL.Path == "/drive/v3/files/F1":
		f.lg.add("get %s", r.URL.Query().Get("fields"))
		fmt.Fprint(w, `{"webViewLink":"https://drive.google.com/file/d/F1/view?got"}`)
	default:
		t.Errorf("unexpected %s %s", r.Method, r.URL)
		w.WriteHeader(404)
	}
}

func (f *fakeGoogle) run(name, ct string, size int64, r io.Reader) (Link, error) {
	hc, _ := clients(f.srv)
	return GoogleDrive(context.Background(), hc, f.srv.URL, f.srv.URL, name, ct, size, r)
}

func TestGoogleKnownSize(t *testing.T) {
	f := newFakeGoogle(t)
	f.failOnce = true
	size := 256<<10*2 + 7
	in := data(size)
	link, err := f.run("q.pdf", "application/pdf", int64(size), bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if link != (Link{URL: "https://drive.google.com/file/d/F1/view", Scope: "anyone"}) {
		t.Fatalf("%+v", link)
	}
	if !bytes.Equal(f.got.Bytes(), in) {
		t.Fatal("bytes differ")
	}
	want := strings.Join([]string{
		`init q.pdf application/pdf application/pdf len="524295"`,
		"put bytes 0-262143/524295", // 503, retried
		"put bytes 0-262143/524295",
		"put bytes 262144-524287/524295",
		"put bytes 524288-524294/524295",
		"permission reader anyone",
	}, "\n")
	if f.lg.all() != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", f.lg.all(), want)
	}
}

func TestGoogleUnknownSize(t *testing.T) {
	f := newFakeGoogle(t)
	f.noLink = true
	size := 256<<10*2 + 3
	in := data(size)
	// OneByteReader makes sure short reads are handled.
	link, err := f.run("", "", -1, iotest.OneByteReader(bytes.NewReader(in)))
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://drive.google.com/file/d/F1/view?got" {
		t.Fatalf("%+v", link)
	}
	if !bytes.Equal(f.got.Bytes(), in) {
		t.Fatal("bytes differ")
	}
	want := strings.Join([]string{
		`init file application/octet-stream application/octet-stream len=""`,
		"put bytes 0-262143/*",
		"put bytes 262144-524287/*",
		"put bytes 524288-524290/524291",
		"permission reader anyone",
		"get webViewLink",
	}, "\n")
	if f.lg.all() != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", f.lg.all(), want)
	}
}

func TestGoogleUnknownSizeExactMultiple(t *testing.T) {
	f := newFakeGoogle(t)
	in := data(256 << 10 * 2)
	if _, err := f.run("x", "", -1, bytes.NewReader(in)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.lg.all(), "put bytes 0-262143/*\nput bytes 262144-524287/524288\n") {
		t.Fatal(f.lg.all())
	}
}

func TestGoogleEmptyFile(t *testing.T) {
	for _, size := range []int64{0, -1} {
		f := newFakeGoogle(t)
		if _, err := f.run("e", "text/plain", size, strings.NewReader("")); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(f.lg.all(), "put bytes */0\npermission reader anyone") {
			t.Fatal(f.lg.all())
		}
	}
}

func TestGoogleBadRange(t *testing.T) {
	f := newFakeGoogle(t)
	f.badRange = true
	_, err := f.run("x", "", -1, bytes.NewReader(data(256<<10*2)))
	if err == nil || !strings.Contains(err.Error(), "rewound") {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.lg.all(), "delete") {
		t.Fatal(f.lg.all())
	}
}

func TestGoogleForeignSession(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("token leaked to foreign host: %s %s", r.Method, r.URL)
	}))
	defer other.Close()
	f := newFakeGoogle(t)
	f.foreign = other.URL + "/upload?upload_id=S1"
	_, err := f.run("x", "", 3, strings.NewReader("abc"))
	if err == nil || !strings.Contains(err.Error(), "another host") {
		t.Fatal(err)
	}
}

func TestGoogleTooLarge(t *testing.T) {
	if _, err := GoogleDrive(context.Background(), nil, "", "", "x", "", MaxSize+1, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	old := maxSize
	maxSize = 256<<10 + 10
	defer func() { maxSize = old }()
	f := newFakeGoogle(t)
	_, err := f.run("x", "", -1, bytes.NewReader(data(256<<10*3)))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.lg.all(), "delete") {
		t.Fatal(f.lg.all())
	}
}
