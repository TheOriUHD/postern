package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// runCLI runs a CLI command and returns its stdout.
func runCLI(t *testing.T, cfg *config.Config, cmd string, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	oldOut, oldErr, oldIn := cliOut, cliErr, cliIn
	cliOut, cliErr, cliIn = &out, &errb, strings.NewReader("")
	defer func() { cliOut, cliErr, cliIn = oldOut, oldErr, oldIn }()
	err := CLI(context.Background(), cfg, cmd, args)
	if testing.Verbose() && errb.Len() > 0 {
		t.Logf("stderr: %s", errb.String())
	}
	return out.String(), err
}

func mustCLI(t *testing.T, cfg *config.Config, cmd string, args ...string) string {
	t.Helper()
	out, err := runCLI(t, cfg, cmd, args...)
	if err != nil {
		t.Fatalf("hub %s %v: %v\n%s", cmd, args, err, out)
	}
	return out
}

func userEmails(t *testing.T, cfg *config.Config) []string {
	t.Helper()
	st, err := store.Open(context.Background(), cfg.DBPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.R.Query(`SELECT email FROM users ORDER BY email`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		rows.Scan(&e)
		out = append(out, e)
	}
	return out
}

func TestCLIUsersBackupRestore(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)

	out := mustCLI(t, cfg, "admin", "create-user", "--email", "Root@Example.com", "--name", "Root")
	if !strings.Contains(out, "Created admin root@example.com") || !strings.Contains(out, "Password: ") {
		t.Fatalf("create-user (first user becomes admin, password generated): %s", out)
	}
	mustCLI(t, cfg, "admin", "create-user", "--email", "kid@example.com", "--name", "Kid", "--password", "a very long password")
	if _, err := runCLI(t, cfg, "admin", "create-user", "--email", "kid@example.com", "--name", "Kid"); err == nil {
		t.Fatal("duplicate user must fail")
	}
	out = mustCLI(t, cfg, "admin", "list-users")
	if !strings.Contains(out, "root@example.com") || !strings.Contains(out, "kid@example.com") || !strings.Contains(out, "member") {
		t.Fatalf("list-users: %s", out)
	}
	out = mustCLI(t, cfg, "admin", "reset-password", "--email", "kid@example.com")
	if !strings.Contains(out, "Temporary password: ") {
		t.Fatalf("reset-password: %s", out)
	}
	mustCLI(t, cfg, "admin", "disable-2fa", "--email", "kid@example.com")
	out = mustCLI(t, cfg, "admin", "invite", "--role", "member")
	if !strings.Contains(out, "/invite/") {
		t.Fatalf("invite: %s", out)
	}
	if _, err := runCLI(t, cfg, "admin", "delete-user", "--email", "kid@example.com"); err == nil {
		t.Fatal("delete-user without a TTY must require --yes")
	}

	// A blob to back up.
	if err := os.MkdirAll(filepath.Join(cfg.BlobDir(), "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(cfg.BlobDir(), "ab", "blob1"), []byte("sealed bytes"), 0o600)

	out = mustCLI(t, cfg, "backup")
	if !strings.Contains(out, "Backup written to ") || !strings.Contains(out, "NOT included") {
		t.Fatalf("backup: %s", out)
	}
	backups := listBackups(cfg.Backup.Dir)
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	bdir := filepath.Join(cfg.Backup.Dir, backups[0])
	var man BackupManifest
	b, err := os.ReadFile(filepath.Join(bdir, manifestName))
	if err != nil || json.Unmarshal(b, &man) != nil || man.BlobFiles != 1 || len(man.Migrations) == 0 {
		t.Fatalf("manifest: %s %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(bdir, "hub.db")); err != nil {
		t.Fatal("backup has no hub.db")
	}
	if _, err := os.Stat(filepath.Join(bdir, "hub.key")); err == nil {
		t.Fatal("backup must not contain the key file")
	}
	if got, _ := os.ReadFile(filepath.Join(bdir, "blobs", "ab", "blob1")); string(got) != "sealed bytes" {
		t.Fatalf("blob copy: %q", got)
	}
	if ts, ok := lastBackupTime(cfg.Backup.Dir); !ok || ts.IsZero() {
		t.Fatal("lastBackupTime")
	}

	// Changes after the backup...
	mustCLI(t, cfg, "admin", "create-user", "--email", "late@example.com", "--name", "Late", "--password", "a very long password")
	os.WriteFile(filepath.Join(cfg.BlobDir(), "ab", "blob2"), []byte("new"), 0o600)

	// ...restore refuses while a Hub holds the lock...
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, cfg, "restore", "--from", bdir, "--yes"); !errors.Is(err, ErrLocked) {
		t.Fatalf("restore while locked: %v", err)
	}
	unlockDataDir(lock)
	// ...and works once it is stopped.
	out = mustCLI(t, cfg, "restore", "--from", bdir, "--yes")
	if !strings.Contains(out, "Restored") {
		t.Fatalf("restore: %s", out)
	}
	if got := userEmails(t, cfg); strings.Join(got, ",") != "kid@example.com,root@example.com" {
		t.Fatalf("users after restore: %v", got)
	}
	if _, err := os.Stat(filepath.Join(cfg.BlobDir(), "ab", "blob2")); err == nil {
		t.Fatal("blobs were not restored")
	}
	matches, _ := filepath.Glob(filepath.Join(cfg.DataDir, "pre-restore-*", "hub.db"))
	if len(matches) != 1 {
		t.Fatalf("safety copy: %v", matches)
	}

	// Scheduled deletion via CLI is finished by the Hub.
	mustCLI(t, cfg, "admin", "delete-user", "--email", "kid@example.com", "--yes")
	h := openTestPlatform(t, cfg)
	h.processDeletionRequests(context.Background())
	if got := userEmails(t, cfg); strings.Join(got, ",") != "root@example.com" {
		t.Fatalf("users after scheduled deletion: %v", got)
	}

	// Pruning keeps the newest N.
	cfg.Backup.Keep = 1
	mustCLI(t, cfg, "backup")
	mustCLI(t, cfg, "backup")
	if n := len(listBackups(cfg.Backup.Dir)); n != 1 {
		t.Fatalf("pruned backups: %d", n)
	}
}

// openTestPlatform opens a CLI-mode platform on cfg (closed at test end).
func openTestPlatform(t *testing.T, cfg *config.Config) *Platform {
	t.Helper()
	p, done, err := openCLI(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(done)
	return p
}

func TestCLIKeys(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)

	mustCLI(t, cfg, "keygen")
	if _, err := runCLI(t, cfg, "keygen"); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("keygen overwrite: %v", err)
	}

	// Create data (user key + a hub secret) under the first key.
	h := newTestHubAt(t, cfg)
	h.setupAdmin()
	h.ts.Close()
	h.p.Close()
	h.st.Close()
	cfg.PublicURL = ""

	// Rotate (plain → plain).
	out := mustCLI(t, cfg, "rotate-key")
	if !strings.Contains(out, "Rotated the master key: 1 secret(s)") {
		t.Fatalf("rotate-key: %s", out)
	}
	if _, err := os.Stat(cfg.KeyFile + ".bak"); err != nil {
		t.Fatal("old key not kept as .bak")
	}
	old, _ := os.ReadFile(cfg.KeyFile + ".bak")
	oldKey, _ := vault.ParseKeyFile(strings.TrimSpace(string(old)), "")
	newRaw, _ := os.ReadFile(cfg.KeyFile)
	newKey, _ := vault.ParseKeyFile(strings.TrimSpace(string(newRaw)), "")
	if len(newKey) != 32 || bytes.Equal(oldKey, newKey) {
		t.Fatal("key did not change")
	}
	checkVault(t, cfg)

	// Rotate into a sealed key file (passphrase from POSTERN_KEY_PASSPHRASE).
	cfg.KeyPassphrase = "a long enough passphrase"
	mustCLI(t, cfg, "rotate-key", "--sealed")
	if !isSealedKeyFile(cfg.KeyFile) {
		t.Fatal("key file is not sealed")
	}
	checkVault(t, cfg)
	// A sealed key needs the passphrase (no TTY here).
	pass := cfg.KeyPassphrase
	cfg.KeyPassphrase = ""
	if _, err := runCLI(t, cfg, "rotate-key"); err == nil {
		t.Fatal("rotating a sealed key without its passphrase must fail")
	}
	cfg.KeyPassphrase = pass

	// Doctor passes on a healthy data dir (warnings allowed).
	out, err := runCLI(t, cfg, "doctor")
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	if !strings.Contains(out, "integrity check passed") || !strings.Contains(out, "matches the database") || !strings.Contains(out, "schema up to date") {
		t.Fatalf("doctor output:\n%s", out)
	}
	// ...and fails when the key does not match.
	cfg.KeyPassphrase = ""
	os.WriteFile(cfg.KeyFile, old, 0o600)
	if out, err := runCLI(t, cfg, "doctor"); err == nil || !strings.Contains(out, "does not match") {
		t.Fatalf("doctor with wrong key: %v\n%s", err, out)
	}
}

// checkVault verifies the user key and hub secrets open with cfg's key file.
func checkVault(t *testing.T, cfg *config.Config) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DBPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v, err := vault.Open(cfg.KeyFile, cfg.KeyPassphrase, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.OpenIndex(ctx, false); err != nil || !st.MailOpen() {
		t.Fatalf("index key not re-sealed: %v", err)
	}
	val, _ := st.GetKV(ctx, "secret:vapid_private")
	blob, _ := decodeB64(val)
	if _, err := v.OpenHub(blob, "vapid_private"); err != nil {
		t.Fatalf("secret not re-sealed: %v", err)
	}
	var uid string
	st.R.QueryRow(`SELECT id FROM users LIMIT 1`).Scan(&uid)
	if _, err := v.Seal(ctx, uid, []byte("x"), "t"); err != nil {
		t.Fatalf("user key not re-wrapped: %v", err)
	}
}
