package plus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBuildExportTooLarge(t *testing.T) {
	old := maxExportSize
	maxExportSize = 16
	t.Cleanup(func() { maxExportSize = old })
	body := strings.Repeat("x", 32)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	defer hub.Close()
	s := &Service{cfg: &Config{DataDir: t.TempDir()}}
	c := &hubClient{base: hub.URL, secret: "x", http: hub.Client()}
	n, err := s.buildExport(context.Background(), c, "u1", "exp_big")
	if err == nil {
		t.Fatalf("truncated export accepted with size %d", n)
	}
	if _, err := os.Stat(s.exportPath("exp_big")); !os.IsNotExist(err) {
		t.Fatalf("truncated export kept: %v", err)
	}
	if _, err := os.Stat(s.exportPath("exp_big") + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file kept: %v", err)
	}

	maxExportSize = 32
	n, err = s.buildExport(context.Background(), c, "u1", "exp_ok")
	if err != nil || n != 32 {
		t.Fatalf("export at the limit: %d, %v", n, err)
	}
}
