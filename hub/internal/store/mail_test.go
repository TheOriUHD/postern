package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func key32(t *testing.T) []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func fileHas(t *testing.T, path, s string) bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Contains(b, []byte(s))
}

func count(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.R.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestMailSplit: an existing hub.db (mail tables inside) moves them to an
// encrypted mail.db on the first OpenMail; nothing readable stays behind.
func TestMailSplit(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.db")
	s, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	// Before phase 3: everything in hub.db.
	err = s.Tx(ctx, func(tx *Tx) error {
		for i := 1; i <= 3; i++ {
			if _, err := tx.Exec(`INSERT INTO change_log(user_id, entity, op, entity_id, data, created_at) VALUES ('u1', 'message', 'upsert', ?, '{"subject":"secretword subject"}', ?)`, i, Now()); err != nil {
				return err
			}
		}
		// The highest sequence number is gone: the counter must survive the move.
		if _, err := tx.Exec(`DELETE FROM change_log WHERE seq = 3`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO mail_fts(rowid, subject, sender, recipients, body, attachments) VALUES (7, 'zebrafish', 'a@example.test', '', 'quokka body', '')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.MailOpen() {
		t.Fatal("open before OpenMail")
	}
	key := key32(t)
	if err := s.OpenMail(ctx, key); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.MailReady():
	default:
		t.Fatal("MailReady still waiting")
	}
	if n := count(t, s, `SELECT COUNT(*) FROM pragma_table_list WHERE schema = 'main' AND name IN ('change_log', 'mail_messages', 'mail_fts', 'account_settings')`); n != 0 {
		t.Fatalf("%d mail tables left in hub.db", n)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM pragma_table_list WHERE schema = 'main' AND name = 'users'`); n != 1 {
		t.Fatal("users moved")
	}
	if n := count(t, s, `SELECT COUNT(*) FROM change_log WHERE data LIKE '%secretword%'`); n != 2 {
		t.Fatalf("change_log rows: %d", n)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM mail_fts WHERE mail_fts MATCH 'quokka'`); n != 1 {
		t.Fatalf("search after the move: %d", n)
	}
	err = s.Tx(ctx, func(tx *Tx) error {
		r, err := tx.Exec(`INSERT INTO change_log(user_id, entity, op, entity_id, data, created_at) VALUES ('u1', 'message', 'upsert', 'x', '{}', ?)`, Now())
		if err != nil {
			return err
		}
		if id, _ := r.LastInsertId(); id != 4 {
			t.Errorf("next sequence %d, want 4", id)
		}
		// account_settings no longer points at hub.db's users.
		_, err = tx.Exec(`INSERT INTO account_settings(user_id, data, updated_at) VALUES ('nobody', '{"signature":"secretword"}', ?)`, Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Triggers moved along: counting folders works.
	if n := count(t, s, `SELECT COUNT(*) FROM mail.sqlite_master WHERE type = 'trigger'`); n < 7 {
		t.Fatalf("%d triggers in mail.db", n)
	}

	backup := filepath.Join(dir, "backups", "b.db")
	if err := s.BackupTo(ctx, backup); err != nil {
		t.Fatal(err)
	}
	s.Close()

	for _, f := range []string{path, filepath.Join(dir, MailFile), backup, MailPathFor(backup)} {
		for _, word := range []string{"secretword", "zebrafish", "quokka"} {
			if fileHas(t, f, word) {
				t.Errorf("%s contains %q", filepath.Base(f), word)
			}
		}
	}

	// Reopen: a wrong key is refused, the right one opens.
	s, err = Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.OpenMail(ctx, key32(t)); !errors.Is(err, ErrMailKey) {
		t.Fatalf("wrong key: %v", err)
	}
	if s.MailOpen() {
		t.Fatal("open with a wrong key")
	}
	if err := s.OpenMail(ctx, key); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM change_log`); n != 3 {
		t.Fatalf("change_log after reopening: %d", n)
	}
	s.Close()

	// The backup opens with the same key.
	b, err := Open(ctx, backup, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.OpenMail(ctx, key); err != nil {
		t.Fatal(err)
	}
	if n := count(t, b, `SELECT COUNT(*) FROM mail_fts WHERE mail_fts MATCH 'zebrafish'`); n != 1 {
		t.Fatalf("search in the backup: %d", n)
	}
	b.Close()

	// The key is lost: an empty mail.db with the full schema.
	s, err = Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ResetMail(); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenMail(ctx, key32(t)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM change_log`); n != 0 {
		t.Fatalf("change_log after a reset: %d", n)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM mail_messages`); n != 0 {
		t.Fatal("mail_messages")
	}
	if n := count(t, s, `SELECT COUNT(*) FROM mail.sqlite_master WHERE type = 'trigger'`); n < 7 {
		t.Fatalf("%d triggers after a reset", n)
	}
}

// TestMailPlain: the device engine's mail.db, not encrypted.
func TestMailPlain(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "engine.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(s.MailPath()) != "engine-mail.db" {
		t.Fatal(s.MailPath())
	}
	if err := s.Tx(ctx, func(tx *Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_fts(rowid, subject, sender, recipients, body, attachments) VALUES (1, 'hello', '', '', '', '')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT COUNT(*) FROM mail_fts WHERE mail_fts MATCH 'hello'`); n != 1 {
		t.Fatal(n)
	}
}

// A database split by a build that didn't have a later hub.db migration yet.
func TestMigrationOfMovedTable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	s, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`ALTER TABLE mail.automation_rules DROP COLUMN age_swept_at`,
		`DELETE FROM main.schema_migrations WHERE name = '3405_rules_age_sweep.sql'`,
	} {
		if _, err := s.W.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(ctx, path, ""); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.W.ExecContext(ctx, `SELECT age_swept_at FROM mail.automation_rules`); err != nil {
		t.Fatal(err)
	}
}
