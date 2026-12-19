package vault

// The index key encrypts mail.db, the mail index (docs/dev/ZERO-ACCESS.md,
// phase 3). index_keys holds it wrapped: by the master key (holder "hub"),
// and on Hubs whose index opens only with users' passwords (lock) by the data
// key of each user with an encryption password instead.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"postern/hub/internal/store"
)

const indexHolderHub = "hub"

func indexAAD(holder string) string { return "index-key:" + holder }

// OpenIndex opens mail.db with the index key, creating the key on a Hub that
// has none (the first start with phase 3, or after the key was lost: mail.db
// then starts empty). With lock, mail.db may stay closed until a user with an
// encryption password unlocks (Unlock opens it).
func (v *Vault) OpenIndex(ctx context.Context, lock bool) error {
	v.mu.Lock()
	v.indexLock = lock
	v.mu.Unlock()
	wraps, err := v.indexWraps(ctx)
	if err != nil {
		return err
	}
	if len(wraps) == 0 {
		if v.st.MailExists() {
			// Encrypted with a key nobody holds any more.
			if err := v.st.ResetMail(); err != nil {
				return err
			}
		}
		s := NewKey()
		w, err := seal(v.master, s, indexAAD(indexHolderHub))
		if err != nil {
			return err
		}
		if err := v.st.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`INSERT INTO index_keys(holder, wrapped, created_at) VALUES (?, ?, ?)`, indexHolderHub, w, store.Now())
			return err
		}); err != nil {
			return err
		}
		return v.openIndexWith(ctx, s)
	}
	if w, ok := wraps[indexHolderHub]; ok {
		s, err := open(v.master, w, indexAAD(indexHolderHub))
		if err != nil {
			return fmt.Errorf("vault: unwrap the index key: %w", err)
		}
		return v.openIndexWith(ctx, s)
	}
	return nil // only users hold it
}

// IndexLocked reports whether mail.db is waiting for a user to unlock it.
func (v *Vault) IndexLocked() bool { return !v.st.MailOpen() }

func (v *Vault) indexWraps(ctx context.Context) (map[string][]byte, error) {
	rows, err := v.st.R.QueryContext(ctx, `SELECT holder, wrapped FROM index_keys`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var h string
		var w []byte
		if err := rows.Scan(&h, &w); err != nil {
			return nil, err
		}
		out[h] = w
	}
	return out, rows.Err()
}

func (v *Vault) openIndexWith(ctx context.Context, s []byte) error {
	if err := v.st.OpenMail(ctx, s); err != nil {
		return err
	}
	v.mu.Lock()
	v.index = append([]byte(nil), s...)
	v.mu.Unlock()
	return v.syncIndexWraps(ctx)
}

// indexAfterUnlock opens mail.db with the user's wrap of the index key, if
// it is closed, and brings the wraps up to date.
func (v *Vault) indexAfterUnlock(ctx context.Context, userID string, dek []byte) error {
	if !v.st.MailOpen() {
		var w []byte
		err := v.st.R.QueryRowContext(ctx, `SELECT wrapped FROM index_keys WHERE holder = ?`, userID).Scan(&w)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // someone else has to unlock it
		}
		if err != nil {
			return err
		}
		s, err := open(dek, w, indexAAD(userID))
		if err != nil {
			return nil // a wrap for an older data key
		}
		return v.openIndexWith(ctx, s)
	}
	return v.syncIndexWraps(ctx)
}

// syncIndexWraps makes index_keys match the policy, as far as the keys in
// memory allow: without lock only the master key holds the index key; with
// lock every unlocked user with an encryption password does, and the master
// key only while no user does. Wraps of users without an encryption password
// any more (turned off, started over, deleted) are removed.
func (v *Vault) syncIndexWraps(ctx context.Context) error {
	v.mu.RLock()
	s := v.index
	lock := v.indexLock
	v.mu.RUnlock()
	wraps, err := v.indexWraps(ctx)
	if err != nil {
		return err
	}
	za := map[string]bool{}
	rows, err := v.st.R.QueryContext(ctx, `SELECT user_id FROM user_keys WHERE wrap = 'account'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		za[id] = true
	}
	rows.Close()

	put := map[string][]byte{}
	var del []string
	users := 0
	for h := range wraps {
		if h == indexHolderHub {
			continue
		}
		if !lock || !za[h] {
			del = append(del, h)
			continue
		}
		users++
	}
	if s != nil && lock {
		v.mu.RLock()
		for id := range za {
			dek, ok := v.deks[id]
			if !ok {
				continue
			}
			if w, have := wraps[id]; have {
				if got, err := open(dek, w, indexAAD(id)); err == nil && string(got) == string(s) {
					continue
				}
			} else {
				users++
			}
			w, err := seal(dek, s, indexAAD(id))
			if err != nil {
				v.mu.RUnlock()
				return err
			}
			put[id] = w
		}
		v.mu.RUnlock()
	}
	_, hasHub := wraps[indexHolderHub]
	switch {
	case lock && users > 0 && hasHub:
		del = append(del, indexHolderHub)
	case (!lock || users == 0) && !hasHub && s != nil:
		w, err := seal(v.master, s, indexAAD(indexHolderHub))
		if err != nil {
			return err
		}
		put[indexHolderHub] = w
	}
	if len(put) == 0 && len(del) == 0 {
		return nil
	}
	return v.st.Tx(ctx, func(tx *store.Tx) error {
		for h, w := range put {
			if _, err := tx.Exec(`INSERT INTO index_keys(holder, wrapped, created_at) VALUES (?, ?, ?)
				ON CONFLICT(holder) DO UPDATE SET wrapped = excluded.wrapped`, h, w, store.Now()); err != nil {
				return err
			}
		}
		for _, h := range del {
			if _, err := tx.Exec(`DELETE FROM index_keys WHERE holder = ?`, h); err != nil {
				return err
			}
		}
		return nil
	})
}
