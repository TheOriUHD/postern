package store

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileURIHasOneEmptyAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	got := fileURI(path, url.Values{"mode": {"rwc"}})
	if !strings.HasPrefix(got, "file:///") || strings.HasPrefix(got, "file:////") {
		t.Fatalf("fileURI(%q) = %q, want file:///<path>", path, got)
	}
	if !strings.HasSuffix(got, "?mode=rwc") {
		t.Fatalf("fileURI lost its query: %q", got)
	}
}
