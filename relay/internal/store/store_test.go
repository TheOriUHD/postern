package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	h, secret, err := s.Register(ctx, "Home", "1.2.3", now)
	if err != nil {
		t.Fatal(err)
	}
	if !SecretMatches(secret, h.SecretHash) || SecretMatches(secret+"x", h.SecretHash) {
		t.Error("SecretMatches")
	}
	got, err := s.Get(ctx, h.ID)
	if err != nil || got.Name != "Home" || got.Version != "1.2.3" || !got.CreatedAt.Equal(now) || got.Disabled {
		t.Fatalf("get: %+v %v", got, err)
	}
	if err := s.RecordPushes(ctx, h.ID, 5, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDisabled(ctx, h.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, h.ID)
	if got.Pushes != 5 || !got.LastPushAt.Equal(now.Add(time.Minute)) || !got.Disabled {
		t.Errorf("after updates: %+v", got)
	}
	list, _ := s.List(ctx)
	if len(list) != 1 {
		t.Errorf("list %d", len(list))
	}
	if err := s.Delete(ctx, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, h.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after delete: %v", err)
	}
	if err := s.Delete(ctx, h.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete missing: %v", err)
	}
	s.Close()

	// Reopen: schema creation is idempotent and the file is private.
	s, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	fi, err := os.Stat(filepath.Join(dir, "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("relay.db mode %v", fi.Mode().Perm())
	}
}

func TestIDsAndSecretsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id, _ := newID()
		sec, _ := newSecret()
		if seen[id] || seen[sec] {
			t.Fatal("duplicate id or secret")
		}
		seen[id], seen[sec] = true, true
	}
}
