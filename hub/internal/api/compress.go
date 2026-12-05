package api

import (
	"bufio"
	"compress/gzip"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Response compression (gzip) for text responses: API JSON, the web app's
// scripts and styles. A 200-thread list is about 150 KB of JSON and a fifth
// of that compressed; on a phone link that is the difference between one
// round trip and several.
//
// It is switched on by the Hub (Server.Compress). The engine inside the
// desktop and mobile apps serves loopback only, where compressing costs CPU
// on both ends and saves nothing.

// compressMin is the smallest body worth compressing.
const compressMin = 1024

var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return zw
}}

// Compress switches response compression on or off.
func (s *Server) Compress(on bool) {
	s.mu.Lock()
	s.compressOn = on
	s.mu.Unlock()
}

func (s *Server) compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		on := s.compressOn
		s.mu.Unlock()
		// Not for upgrades (WebSocket), partial content or clients that did
		// not ask for it.
		if !on || r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" ||
			!acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &compressWriter{ResponseWriter: w}
		defer cw.finish()
		next.ServeHTTP(cw, r)
	})
}

func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := strings.TrimSpace(params)
		return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
	}
	return false
}

// compressible reports content types that shrink (text). Images, PDFs,
// archives and downloads are left alone.
func compressible(ctype string) bool {
	ctype, _, _ = strings.Cut(strings.ToLower(ctype), ";")
	ctype = strings.TrimSpace(ctype)
	switch {
	case strings.HasPrefix(ctype, "text/"):
		return true
	case strings.HasSuffix(ctype, "+json"), strings.HasSuffix(ctype, "+xml"):
		return true
	}
	switch ctype {
	case "application/json", "application/javascript", "application/xml", "image/svg+xml":
		return true
	}
	return false
}

// compressWriter buffers the start of a response to decide (content type,
// size) whether to gzip it, then streams.
type compressWriter struct {
	http.ResponseWriter
	status  int
	buf     []byte
	decided bool
	zw      *gzip.Writer
	hijack  bool
}

func (c *compressWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *compressWriter) WriteHeader(status int) {
	if c.decided || c.status != 0 {
		return
	}
	c.status = status
	h := c.Header()
	// Nothing to compress: no body, already encoded, or not text.
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified || status == http.StatusPartialContent ||
		h.Get("Content-Encoding") != "" || !compressible(h.Get("Content-Type")) {
		c.passThrough()
	}
}

func (c *compressWriter) passThrough() {
	c.decided = true
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.ResponseWriter.WriteHeader(c.status)
}

func (c *compressWriter) startGzip() {
	c.decided = true
	h := c.Header()
	h.Del("Content-Length")
	h.Del("Accept-Ranges")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	c.ResponseWriter.WriteHeader(c.status)
	c.zw = gzipWriters.Get().(*gzip.Writer)
	c.zw.Reset(c.ResponseWriter)
}

func (c *compressWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.WriteHeader(http.StatusOK)
	}
	if c.zw != nil {
		return c.zw.Write(p)
	}
	if c.decided {
		return c.ResponseWriter.Write(p)
	}
	c.buf = append(c.buf, p...)
	if len(c.buf) < compressMin {
		return len(p), nil
	}
	c.startGzip()
	buf := c.buf
	c.buf = nil
	if _, err := c.zw.Write(buf); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush sends what there is (a handler that flushes wants it on the wire).
func (c *compressWriter) Flush() {
	if !c.decided {
		if c.status == 0 {
			c.status = http.StatusOK
		}
		if len(c.buf) > 0 && compressible(c.Header().Get("Content-Type")) && c.Header().Get("Content-Encoding") == "" {
			c.startGzip()
			buf := c.buf
			c.buf = nil
			_, _ = c.zw.Write(buf)
		} else {
			c.passThrough()
			if len(c.buf) > 0 {
				_, _ = c.ResponseWriter.Write(c.buf)
				c.buf = nil
			}
		}
	}
	if c.zw != nil {
		_ = c.zw.Flush()
	}
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *compressWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := c.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("api: connection cannot be hijacked")
	}
	c.decided, c.hijack = true, true
	return hj.Hijack()
}

// finish writes a short buffered body uncompressed, or ends the gzip stream.
func (c *compressWriter) finish() {
	if c.hijack {
		return
	}
	if c.zw != nil {
		_ = c.zw.Close()
		c.zw.Reset(nil)
		gzipWriters.Put(c.zw)
		c.zw = nil
		return
	}
	if c.decided {
		return
	}
	if c.status == 0 {
		if len(c.buf) == 0 {
			return // the handler wrote nothing: net/http answers 200 with no body
		}
		c.status = http.StatusOK
	}
	c.passThrough()
	if len(c.buf) > 0 {
		_, _ = c.ResponseWriter.Write(c.buf)
	}
}
