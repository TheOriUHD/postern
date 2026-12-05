package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"postern/hub/internal/config"
)

// FormPost paths take top-level form posts without X-MC-Client, but only
// same-origin ones; every other path still needs the header.
func TestCSRFFormPost(t *testing.T) {
	srv := New(&config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	ok := func(w http.ResponseWriter, r *http.Request) error { w.WriteHeader(204); return nil }
	srv.Handle("POST /api/v1/form", Public, ok)
	srv.Handle("POST /api/v1/json", Public, ok)
	srv.FormPost("/api/v1/form")
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	post := func(path string, hdr map[string]string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, hs.URL+path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	cases := []struct {
		path string
		hdr  map[string]string
		want int
	}{
		{"/api/v1/form", map[string]string{"Origin": hs.URL, "Sec-Fetch-Site": "same-origin"}, 204},
		{"/api/v1/form", map[string]string{"Origin": hs.URL}, 204},
		{"/api/v1/form", nil, 403},
		{"/api/v1/form", map[string]string{"Origin": "null"}, 403},
		{"/api/v1/form", map[string]string{"Origin": "https://evil.example"}, 403},
		{"/api/v1/form", map[string]string{"Origin": hs.URL, "Sec-Fetch-Site": "cross-site"}, 403},
		{"/api/v1/form", map[string]string{"X-MC-Client": "web", "Origin": "https://evil.example"}, 403},
		{"/api/v1/json", map[string]string{"Origin": hs.URL}, 403},
		{"/api/v1/json", map[string]string{"Origin": hs.URL, "X-MC-Client": "web"}, 204},
	}
	for i, c := range cases {
		if got := post(c.path, c.hdr); got != c.want {
			t.Errorf("case %d %s %v: %d, want %d", i, c.path, c.hdr, got, c.want)
		}
	}
}
