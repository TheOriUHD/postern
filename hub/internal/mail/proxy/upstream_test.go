package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type failRT struct{}

func (failRT) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no direct fetch")
}

func TestUpstream(t *testing.T) {
	s := NewSigner([]byte("k"))
	h := New(s, Options{Transport: failRT{}})
	png := []byte("\x89PNG\r\n\x1a\n0000000000000")
	calls := 0
	h.SetUpstream(func(_ context.Context, remote string) ([]byte, string, bool) {
		calls++
		switch remote {
		case "https://img.example/a.png":
			return png, "image/png", true
		case "https://img.example/gone.png":
			return nil, "", true
		}
		return nil, "", false
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", s.URL("https://img.example/a.png"), nil))
	if rec.Code != 200 || rec.Body.String() != string(png) {
		t.Fatalf("via upstream: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", s.URL("https://img.example/gone.png"), nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("upstream failure fell through: %d", rec.Code)
	}
	// Not used by the upstream: fetched directly (which fails here).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", s.URL("https://img.example/other.png"), nil))
	if rec.Code != http.StatusBadGateway || calls != 3 {
		t.Fatalf("direct: %d, calls %d", rec.Code, calls)
	}
	// ServeRemote never asks the upstream and needs no signature.
	rec = httptest.NewRecorder()
	h.ServeRemote(rec, httptest.NewRequest("GET", "/api/v1/proxy/remote?url=https%3A%2F%2Fimg.example%2Fb.png", nil))
	if rec.Code != http.StatusBadGateway || calls != 3 {
		t.Fatalf("remote: %d, calls %d", rec.Code, calls)
	}
	rec = httptest.NewRecorder()
	h.ServeRemote(rec, httptest.NewRequest("GET", "/api/v1/proxy/remote?url=http%3A%2F%2F127.0.0.1%2Fx.png", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("SSRF: %d", rec.Code)
	}
}
