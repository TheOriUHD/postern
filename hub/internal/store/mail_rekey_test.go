package store

import (
	"context"
	"path/filepath"
	"testing"
)

// TestMailRekey: the device engine's cache switch. A plain mail.db is written
// again encrypted (and back), keeping its rows; nothing readable stays on
// disk; a lost key starts an empty mail.db.
func TestMailRekey(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.db")
	open := func(key []byte, others ...[]byte) (*Store, bool, bool) {
		t.Helper()
		s, err := Open(ctx, path, "")
		if err != nil {
			t.Fatal(err)
		}
		rekeyed, reset, err := s.OpenMailRekey(ctx, key, others...)
		if err != nil {
			s.Close()
			t.Fatal(err)
		}
		return s, rekeyed, reset
	}
	s, rekeyed, reset := open(nil)
	if rekeyed || reset {
		t.Fatal("fresh", rekeyed, reset)
	}
	if err := s.Tx(ctx, func(tx *Tx) error {
		_, err := tx.Exec(`INSERT INTO client_state(key, value, updated_at) VALUES ('cursor', 'secret-subject-42', '')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if !fileHas(t, MailPathFor(path), "secret-subject-42") {
		t.Fatal("plain file should hold the row")
	}

	k := key32(t)
	s, rekeyed, reset = open(k, nil)
	if !rekeyed || reset {
		t.Fatal("encrypt", rekeyed, reset)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM client_state WHERE value = 'secret-subject-42'`); n != 1 {
		t.Fatal("row lost", n)
	}
	s.Close()
	if fileHas(t, MailPathFor(path), "secret-subject-42") {
		t.Fatal("encrypted file is readable")
	}

	// Same key again: nothing to do.
	s, rekeyed, reset = open(k, nil)
	if rekeyed || reset {
		t.Fatal("again", rekeyed, reset)
	}
	s.Close()

	// Back to plain with the old key at hand.
	s, rekeyed, reset = open(nil, k)
	if !rekeyed || reset {
		t.Fatal("decrypt", rekeyed, reset)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM client_state WHERE value = 'secret-subject-42'`); n != 1 {
		t.Fatal("row lost", n)
	}
	s.Close()

	// Encrypted, then the key is lost: an empty mail.db.
	s, _, _ = open(k, nil)
	s.Close()
	s, rekeyed, reset = open(key32(t))
	if rekeyed || !reset {
		t.Fatal("lost key", rekeyed, reset)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM client_state`); n != 0 {
		t.Fatal("not empty", n)
	}
	s.Close()
}
