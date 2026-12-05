package api

import (
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/httpx"
)

func TestCompressAndRevalidate(t *testing.T) {
	srv := New(&config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	big := map[string]any{"threads": strings.Repeat("conversation ", 400)}
	srv.Handle("GET /api/v1/big", Public, func(w http.ResponseWriter, r *http.Request) error { return httpx.OKRevalidated(w, r, big) })
	srv.Handle("GET /api/v1/small", Public, func(w http.ResponseWriter, r *http.Request) error {
		return httpx.OK(w, map[string]bool{"ok": true})
	})
	srv.HandleHTTP("GET /api/v1/image", Public, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte(strings.Repeat("\x89PNG", 1000)))
	}))
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	get := func(path string, hdr ...string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, hs.URL+path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		// A bare transport: no transparent decompression.
		resp, err := (&http.Transport{DisableCompression: true}).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// Off by default (the device engine serves loopback).
	resp, plain := get("/api/v1/big", "Accept-Encoding", "gzip")
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("compressed although compression is off")
	}
	srv.Compress(true)

	resp, body := get("/api/v1/big", "Accept-Encoding", "gzip, br")
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Fatalf("headers: %v", resp.Header)
	}
	zr, err := gzip.NewReader(strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	unzipped, _ := io.ReadAll(zr)
	if string(unzipped) != string(plain) {
		t.Fatal("decompressed body differs")
	}
	if len(body)*4 > len(plain) {
		t.Fatalf("compressed %d of %d bytes: not worth it", len(body), len(plain))
	}
	// Small, binary and not-asked-for responses are left alone.
	if resp, b := get("/api/v1/small", "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "" || !strings.Contains(string(b), `"ok":true`) {
		t.Fatalf("small response: %v %q", resp.Header, b)
	}
	if resp, _ := get("/api/v1/image", "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("images must not be compressed")
	}
	if resp, b := get("/api/v1/big"); resp.Header.Get("Content-Encoding") != "" || string(b) != string(plain) {
		t.Fatal("client without gzip must get the plain body")
	}

	// Conditional request: the unchanged response is a 304 without a body.
	etag := resp.Header.Get("ETag")
	if etag == "" || resp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("ETag %q, Cache-Control %q", etag, resp.Header.Get("Cache-Control"))
	}
	resp, body = get("/api/v1/big", "Accept-Encoding", "gzip", "If-None-Match", etag)
	if resp.StatusCode != http.StatusNotModified || len(body) != 0 {
		t.Fatalf("revalidation: %d with %d bytes", resp.StatusCode, len(body))
	}
	big["threads"] = "changed"
	if resp, _ = get("/api/v1/big", "If-None-Match", etag); resp.StatusCode != http.StatusOK {
		t.Fatalf("changed content: %d", resp.StatusCode)
	}
}
