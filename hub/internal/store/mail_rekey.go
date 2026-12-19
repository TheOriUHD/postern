package store

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// OpenMailRekey opens mail.db with key (nil: a plain file). When it doesn't
// open with key but does with one of the others (nil among them for a plain
// file), it is written again under key and opened. This is the device
// engine's "encrypt this computer's copy" switch: the app passes the key it
// wants now and the one it used before. When no key opens it, mail.db is
// started again empty (it is a copy of the Hub; the engine fetches it again).
// rekeyed reports a conversion, reset an empty start.
func (s *Store) OpenMailRekey(ctx context.Context, key []byte, others ...[]byte) (rekeyed, reset bool, err error) {
	err = s.OpenMail(ctx, key)
	if !errors.Is(err, ErrMailKey) {
		return false, false, err
	}
	tried := map[string]bool{string(key): true}
	for _, k := range others {
		if tried[string(k)] || (k != nil && len(k) != 32) {
			continue
		}
		tried[string(k)] = true
		err = s.OpenMail(ctx, k)
		if errors.Is(err, ErrMailKey) {
			continue
		}
		if err != nil {
			return false, false, err
		}
		if err := s.rekeyMail(ctx, key); err != nil {
			return false, false, err
		}
		return true, false, nil
	}
	s.dropIdle()
	if err := s.ResetMail(); err != nil {
		return false, false, err
	}
	if err := s.OpenMail(ctx, key); err != nil {
		return false, true, err
	}
	return false, true, nil
}

// rekeyMail writes the open mail.db again under key and opens the new file in
// its place. Only while nothing else uses the store (at open).
func (s *Store) rekeyMail(ctx context.Context, key []byte) error {
	if key != nil && len(key) != 32 {
		return fmt.Errorf("store: index key must be 32 bytes")
	}
	path := s.MailPath()
	tmp := path + ".rekey"
	if err := removeDBFiles(tmp); err != nil {
		return err
	}
	conn, err := s.W.Conn(ctx)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "VACUUM mail INTO ?", mailURIFor(tmp, key))
	conn.Close()
	if err != nil {
		_ = removeDBFiles(tmp)
		return fmt.Errorf("rewrite mail.db: %w", err)
	}
	// Detach: every pooled connection holding the old file is closed before
	// it is replaced (Windows can't remove an open file).
	s.mail.mu.Lock()
	s.mail.setURI("")
	s.mail.open.Store(false)
	s.mail.mu.Unlock()
	s.dropIdle()
	if err := removeDBFiles(path); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace mail.db: %w", err)
	}
	return s.OpenMail(ctx, key)
}

// dropIdle closes the pools' idle connections (each is made again on use).
func (s *Store) dropIdle() {
	r := s.R.Stats().MaxOpenConnections
	s.W.SetMaxIdleConns(0)
	s.R.SetMaxIdleConns(0)
	s.W.SetMaxIdleConns(1)
	s.R.SetMaxIdleConns(r)
}
