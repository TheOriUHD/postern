package plus

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemdProvisioner(t *testing.T) {
	root := t.TempDir()
	cfg := &Config{Env: "production", URL: "https://plus.example.com", Listen: "127.0.0.1:8790", HubDomain: "hub.example.com",
		HubEnvDir: filepath.Join(root, "env"), SocketDir: "/run/postern-hubs", HubRelayURL: "https://relay.example"}
	var calls []string
	p := newSystemd(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.run = func(_ context.Context, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	h := &hubRow{ID: "abcdefgh23"}
	if err := p.Create(context.Background(), h, "s3cret"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ";") != "restart postern-hub@abcdefgh23.service" {
		t.Fatalf("systemctl calls: %v", calls)
	}
	env, err := os.ReadFile(filepath.Join(cfg.HubEnvDir, "abcdefgh23.env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"POSTERN_HOSTED=1", "POSTERN_HOSTED_ID=abcdefgh23", "POSTERN_HOSTED_SECRET=s3cret",
		"POSTERN_LISTEN=unix:/run/postern-hubs/abcdefgh23/hub.sock", "POSTERN_PUBLIC_URL=https://abcdefgh23.hub.example.com",
		"POSTERN_PLUS_INTERNAL_URL=http://127.0.0.1:8790", "POSTERN_TRUST_PROXY=true",
		"POSTERN_DATA_DIR=/var/lib/postern-hubs/abcdefgh23",
		"POSTERN_KEY_FILE=/var/lib/postern-hub-keys/abcdefgh23/hub.key",
	} {
		if !strings.Contains(string(env), want+"\n") {
			t.Errorf("env file lacks %s:\n%s", want, env)
		}
	}
	if strings.Contains(string(env), "ALLOW_PRIVATE_MAIL") {
		t.Error("production Hubs must not reach private mail servers")
	}
	if fi, _ := os.Stat(filepath.Join(cfg.HubEnvDir, "abcdefgh23.env")); fi.Mode().Perm() != 0o640 {
		t.Errorf("env file mode %v", fi.Mode())
	}
	base, tr := p.Transport(h)
	if base != "http://hub" || tr == nil {
		t.Fatal("transport")
	}
	calls = nil
	if err := p.Destroy(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.HubEnvDir, "abcdefgh23.env")); !os.IsNotExist(err) {
		t.Error("env file left behind")
	}
	if strings.Join(calls, ";") != "stop postern-hub@abcdefgh23.service;clean --what=state --what=runtime --what=fdstore postern-hub@abcdefgh23.service" {
		t.Fatalf("destroy calls: %v", calls)
	}
}
