package webui

import (
	"strings"
	"testing"
	"testing/fstest"
)

// The web app draws sanitised mail in its own page (inside a shadow root) and
// relies on this policy as the last line: no inline script, no inline event
// handlers, no plugins, no framing. The app checks at run time that inline
// handlers are blocked and falls back to the sandboxed frame otherwise
// (apps/web/src/features/mail/mailHtml.ts pageBlocksInlineScript); this test
// keeps the policy from loosening. See
// docs/dev/mail-rendering-security.md.
func TestCSPBlocksInlineScript(t *testing.T) {
	dirs := map[string]string{}
	for _, d := range strings.Split(CSP, ";") {
		f := strings.Fields(d)
		if len(f) == 0 {
			continue
		}
		dirs[f[0]] = strings.Join(f[1:], " ")
	}
	if got := dirs["script-src"]; got != "'self' 'wasm-unsafe-eval'" {
		t.Errorf("script-src = %q, want exactly 'self' 'wasm-unsafe-eval' (WebAssembly for Argon2, nothing else)", got)
	}
	for _, d := range []string{"script-src-attr", "script-src-elem"} {
		if v, ok := dirs[d]; ok && strings.Contains(v, "unsafe") {
			t.Errorf("%s loosens script: %q", d, v)
		}
	}
	if strings.Contains(strings.ReplaceAll(CSP, "'wasm-unsafe-eval'", ""), "unsafe-eval") || strings.Contains(CSP, "strict-dynamic") || strings.Contains(CSP, "unsafe-hashes") {
		t.Errorf("CSP loosens script: %s", CSP)
	}
	want := map[string]string{"object-src": "'none'", "frame-ancestors": "'none'", "base-uri": "'self'", "form-action": "'self' postern: mailclient: exp:", "default-src": "'self'"}
	for k, v := range want {
		if dirs[k] != v {
			t.Errorf("%s = %q, want %q", k, dirs[k], v)
		}
	}
	// Images only from the app itself (the engine's proxy and attachments) and inline data.
	if dirs["img-src"] != "'self' data: blob:" {
		t.Errorf("img-src = %q", dirs["img-src"])
	}
	// Every HTML route, including the SPA fallback that a service worker caches, carries it.
	h := newHandler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>x</title>")}}, nil)
	for _, p := range []string{"/", "/index.html", "/mail/inbox/thr_1", "/settings"} {
		if got := get(t, h, p).Header().Get("Content-Security-Policy"); got != CSP {
			t.Errorf("%s: CSP %q", p, got)
		}
	}
}
