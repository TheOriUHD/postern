package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"postern/hub/internal/config"
)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// TestPlaceholder checks the behavior when no web build is available (dist
// holds only .keep), independent of whether this checkout has been built.
func TestPlaceholder(t *testing.T) {
	h := newHandler(fstest.MapFS{".keep": &fstest.MapFile{}}, nil)
	for _, p := range []string{"/", "/mail/inbox", "/settings/devices", "/invite/ABC"} {
		rec := get(t, h, p)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Content-Security-Policy") != CSP {
			t.Fatalf("%s: CSP %q", p, rec.Header().Get("Content-Security-Policy"))
		}
		if rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: cache %q", p, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), "Web app not built") {
			t.Fatalf("%s: unexpected body", p)
		}
	}
	if rec := get(t, h, "/.keep"); !strings.Contains(rec.Body.String(), "Web app not built") {
		t.Fatal("hidden files must not be served (expected the SPA fallback)")
	}
	rec := get(t, h, "/api/v1/nope")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Fatalf("api 404: %d %s", rec.Code, rec.Body.String())
	}
}

// TestEmbedded checks the real embedded copy: either the built web app or the
// placeholder, but always HTML with the strict CSP on app routes.
func TestEmbedded(t *testing.T) {
	h := Handler(&config.Config{}, nil)
	for _, p := range []string{"/", "/mail/inbox"} {
		rec := get(t, h, p)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Content-Security-Policy") != CSP {
			t.Fatalf("%s: CSP %q", p, rec.Header().Get("Content-Security-Policy"))
		}
		if !strings.Contains(strings.ToLower(rec.Body.String()), "<!doctype html>") {
			t.Fatalf("%s: not an HTML document", p)
		}
	}
}

func TestWebDir(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>app</title>"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "app-1234.js"), []byte("console.log(1)"), 0o644)
	os.WriteFile(filepath.Join(dir, "sw.js"), []byte("self.x=1"), 0o644)
	os.WriteFile(filepath.Join(dir, "manifest.webmanifest"), []byte("{}"), 0o644)
	h := Handler(&config.Config{WebDir: dir}, nil)

	rec := get(t, h, "/assets/app-1234.js")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") || rec.Header().Get("Content-Security-Policy") != "" {
		t.Fatalf("asset: %d %v", rec.Code, rec.Header())
	}
	if rec := get(t, h, "/assets/missing.js"); rec.Code != 404 {
		t.Fatalf("missing asset must 404, got %d", rec.Code)
	}
	if rec := get(t, h, "/sw.js"); rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js cache: %q", rec.Header().Get("Cache-Control"))
	}
	if rec := get(t, h, "/manifest.webmanifest"); rec.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest type: %q", rec.Header().Get("Content-Type"))
	}
	rec = get(t, h, "/mail/thread/thr_1")
	if rec.Code != 200 || rec.Body.String() != "<!doctype html><title>app</title>" || rec.Header().Get("Content-Security-Policy") != CSP {
		t.Fatalf("SPA fallback: %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(t, h, "/../../etc/passwd"); rec.Code != 200 || strings.Contains(rec.Body.String(), "root:") {
		t.Fatal("path traversal")
	}
}
