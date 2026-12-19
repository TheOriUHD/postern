package store

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFileURIHasOneEmptyAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	got := fileURI(path, url.Values{"mode": {"rwc"}})
	want := "file:///"
	if runtime.GOOS == "windows" {
		want = "file:" + filepath.VolumeName(path) // file:C:/...
	}
	if !strings.HasPrefix(got, want) || strings.HasPrefix(got, "file:////") || strings.HasPrefix(got, "file:/C:") {
		t.Fatalf("fileURI(%q) = %q, want prefix %q", path, got, want)
	}
	if !strings.HasSuffix(got, "?mode=rwc") {
		t.Fatalf("fileURI lost its query: %q", got)
	}
}
