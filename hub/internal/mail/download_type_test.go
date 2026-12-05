package mail

import "testing"

// A downloaded attachment must never be servable as same-origin script or a
// document: the web app's policy is script-src 'self', so an attachment with
// a sender-chosen "text/javascript" type would otherwise be trusted code.
func TestDownloadContentType(t *testing.T) {
	blocked := []string{
		"text/javascript", "application/javascript; charset=utf-8", "application/x-javascript", "text/ecmascript",
		"text/jscript", "text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "text/css",
		"application/wasm", "multipart/related", "message/rfc822", "", "nonsense", "text/plain\r\nX: y",
	}
	for _, ct := range blocked {
		if got := downloadContentType(ct); got != "application/octet-stream" {
			t.Errorf("downloadContentType(%q) = %q, want application/octet-stream", ct, got)
		}
	}
	for _, ct := range []string{"application/zip", "text/plain", "application/pdf", "image/png", "text/csv; charset=utf-8"} {
		if got := downloadContentType(ct); got != ct {
			t.Errorf("downloadContentType(%q) = %q, want it kept", ct, got)
		}
	}
}
