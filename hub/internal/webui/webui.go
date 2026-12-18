// Package webui serves the web app (a single-page app) from the copy embedded
// at build time, or from POSTERN_WEB_DIR when set.
//
// OWNER: platform subsystem. scripts/build-hub.sh copies apps/web/dist into
// ./dist before `go build`. ./dist only ever holds build output (plus a
// tracked .keep so go:embed always finds the directory); when it has no
// index.html, the separately embedded placeholder.html is served instead.
package webui

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/httpx"
)

//go:embed all:dist
var embedded embed.FS

// placeholder is served for app routes when no web build is available.
//
//go:embed placeholder.html
var placeholder []byte

// CSP is the Content-Security-Policy sent with every HTML response.
// form-action also covers where a form post redirects to: the app sign-in
// page posts to the Hub, which answers with a redirect to the app's
// postern:// (legacy mailclient://, Expo Go exp:// in dev mode) URI.
// 'wasm-unsafe-eval' lets the page compile WebAssembly (Argon2 for the
// encryption password, docs/dev/ZERO-ACCESS.md); it does not allow eval() or
// any script from elsewhere.
const CSP = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"font-src 'self' data:; connect-src 'self'; frame-src 'self' blob: data:; worker-src 'self'; manifest-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self' postern: mailclient: exp:; frame-ancestors 'none'"

// Handler returns the web-app handler: static files with SPA fallback to
// index.html for every non-/api/ GET. Unknown /api/ paths get a JSON 404.
func Handler(cfg *config.Config, log *slog.Logger) http.Handler {
	var files fs.FS
	if cfg != nil && cfg.WebDir != "" {
		files = os.DirFS(cfg.WebDir)
	} else {
		sub, err := fs.Sub(embedded, "dist")
		if err != nil {
			panic(err)
		}
		files = sub
	}
	return newHandler(files, log)
}

func newHandler(files fs.FS, log *slog.Logger) *handler {
	return &handler{files: files, log: log, started: time.Now()}
}

type handler struct {
	files   fs.FS
	log     *slog.Logger
	started time.Time
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		httpx.WriteError(w, r, h.log, httpx.NotFound("Endpoint"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if f, mod, ok := h.open(name); ok {
		h.serve(w, r, name, f, mod)
		return
	}
	// Missing hashed assets must 404 (serving HTML for a .js file breaks loading).
	if strings.HasPrefix(name, "assets/") {
		http.NotFound(w, r)
		return
	}
	f, mod, ok := h.open("index.html")
	if !ok {
		// No web build embedded or in POSTERN_WEB_DIR: explain how to get one.
		f, mod = placeholder, h.started
	}
	h.serve(w, r, "index.html", f, mod)
}

// open returns a regular, non-hidden file and its modification time
// (embedded files have none; the process start time is used instead).
func (h *handler) open(name string) ([]byte, time.Time, bool) {
	if !fs.ValidPath(name) {
		return nil, time.Time{}, false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return nil, time.Time{}, false
		}
	}
	st, err := fs.Stat(h.files, name)
	if err != nil || !st.Mode().IsRegular() {
		return nil, time.Time{}, false
	}
	b, err := fs.ReadFile(h.files, name)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && h.log != nil {
			h.log.Warn("web app file", "name", name, "err", err)
		}
		return nil, time.Time{}, false
	}
	mod := st.ModTime()
	if mod.IsZero() {
		mod = h.started
	}
	return b, mod, true
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request, name string, body []byte, mod time.Time) {
	hd := w.Header()
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = http.DetectContentType(body)
	}
	switch path.Ext(name) {
	case ".webmanifest":
		ctype = "application/manifest+json"
	case ".js", ".mjs":
		ctype = "text/javascript; charset=utf-8"
	}
	hd.Set("Content-Type", ctype)
	switch {
	case strings.HasPrefix(name, "assets/"):
		hd.Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == "index.html" || name == "sw.js" || strings.HasSuffix(name, ".html"):
		hd.Set("Cache-Control", "no-cache")
	default:
		hd.Set("Cache-Control", "public, max-age=3600")
	}
	if strings.HasPrefix(ctype, "text/html") {
		hd.Set("Content-Security-Policy", CSP)
	}
	if name == "sw.js" {
		hd.Set("Service-Worker-Allowed", "/")
	}
	http.ServeContent(w, r, name, mod, bytes.NewReader(body))
}
