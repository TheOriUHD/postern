// Package changelog implements the per-user change feed that keeps every
// client in sync. Any code that changes client-visible state appends a change
// inside the same transaction; subscribers (WebSocket connections) are
// notified after commit.
package changelog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/store"
)

// Ops.
const (
	OpUpsert = "upsert"
	OpDelete = "delete"
)

// Change is one entry of the feed, exactly as sent to clients.
type Change struct {
	Seq    int64           `json:"seq"`
	Entity string          `json:"entity"`
	Op     string          `json:"op"`
	ID     string          `json:"id"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// ErrCursorExpired means the client's cursor is older than the compaction
// floor; it must re-bootstrap.
var ErrCursorExpired = errors.New("changelog: cursor expired")

// Log is the change feed.
type Log struct {
	st   *store.Store
	mu   sync.Mutex
	subs map[string]map[chan int64]struct{}
}

// New creates a Log on top of st.
func New(st *store.Store) *Log {
	return &Log{st: st, subs: map[string]map[chan int64]struct{}{}}
}

// Upsert records that entity/id now has the given client-visible data
// (marshalled to JSON with the protocol field names).
func (l *Log) Upsert(tx *store.Tx, userID, entity, id string, data any) error {
	return l.append(tx, userID, entity, OpUpsert, id, data)
}

// Delete records that entity/id no longer exists.
func (l *Log) Delete(tx *store.Tx, userID, entity, id string) error {
	return l.append(tx, userID, entity, OpDelete, id, nil)
}

func (l *Log) append(tx *store.Tx, userID, entity, op, id string, data any) error {
	if userID == "" || entity == "" || id == "" {
		return fmt.Errorf("changelog: userID, entity and id are required")
	}
	if l.st != nil && !l.st.MailOpen() {
		// The feed lives in mail.db, locked until a user unlocks it
		// (ZERO-ACCESS.md, phase 3). Only sign-in and device changes happen
		// meanwhile; the apps load those again after unlocking.
		return nil
	}
	var raw sql.NullString
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("changelog: marshal %s: %w", entity, err)
		}
		raw = sql.NullString{String: string(b), Valid: true}
	}
	res, err := tx.Exec(`INSERT INTO change_log(user_id, entity, op, entity_id, data, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, userID, entity, op, id, raw, store.Now())
	if err != nil {
		return fmt.Errorf("changelog: insert: %w", err)
	}
	seq, err := res.LastInsertId()
	if err != nil {
		return err
	}
	tx.OnCommit(func() { l.publish(userID, seq) })
	return nil
}

// Head returns the latest sequence number. Read it BEFORE assembling a
// bootstrap snapshot so no change can be missed.
func (l *Log) Head(ctx context.Context) (int64, error) {
	var seq sql.NullInt64
	if err := l.st.R.QueryRowContext(ctx, `SELECT MAX(seq) FROM change_log`).Scan(&seq); err != nil {
		return 0, err
	}
	return seq.Int64, nil
}

// UserHead returns the sequence number of userID's latest change (0 when it
// has none): the cursor a client of that user reaches once it has pulled
// everything committed so far.
func (l *Log) UserHead(ctx context.Context, userID string) (int64, error) {
	var seq sql.NullInt64
	if err := l.st.R.QueryRowContext(ctx, `SELECT MAX(seq) FROM change_log WHERE user_id = ?`, userID).Scan(&seq); err != nil {
		return 0, err
	}
	return seq.Int64, nil
}

// Since returns up to limit changes for userID after cursor, coalesced so
// each (entity, id) appears once with its latest state. next is the cursor to
// use for the following call; more reports whether more changes are pending.
func (l *Log) Since(ctx context.Context, userID string, cursor int64, limit int) (changes []Change, next int64, more bool, err error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	var floor sql.NullInt64
	err = l.st.R.QueryRowContext(ctx, `SELECT seq FROM change_log_floor WHERE user_id = ?`, userID).Scan(&floor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, err
	}
	if floor.Valid && cursor < floor.Int64 {
		return nil, 0, false, ErrCursorExpired
	}
	// Two passes in one read snapshot: first which changes there are (no
	// payloads), then the payload of the one change per entity that survives
	// coalescing. A draft autosaved 300 times costs one draft to read, not
	// 300 (D-030).
	tx, err := l.st.R.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, false, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT seq, entity, op, entity_id FROM change_log
		WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`, userID, cursor, limit+1)
	if err != nil {
		return nil, 0, false, err
	}
	var all []Change
	for rows.Next() {
		var c Change
		if err := rows.Scan(&c.Seq, &c.Entity, &c.Op, &c.ID); err != nil {
			rows.Close()
			return nil, 0, false, err
		}
		all = append(all, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}
	if len(all) > limit {
		all = all[:limit]
		more = true
	}
	next = cursor
	if len(all) > 0 {
		next = all[len(all)-1].Seq
	}
	changes = coalesce(all)
	bySeq := make(map[int64]int, len(changes))
	var seqs []any
	for i, c := range changes {
		if c.Op == OpUpsert {
			bySeq[c.Seq] = i
			seqs = append(seqs, c.Seq)
		}
	}
	for len(seqs) > 0 {
		n := min(len(seqs), 500)
		drows, err := tx.QueryContext(ctx, `SELECT seq, data FROM change_log WHERE seq IN (?`+strings.Repeat(",?", n-1)+`)`, seqs[:n]...)
		if err != nil {
			return nil, 0, false, err
		}
		for drows.Next() {
			var seq int64
			var data sql.NullString
			if err := drows.Scan(&seq, &data); err != nil {
				drows.Close()
				return nil, 0, false, err
			}
			if data.Valid {
				changes[bySeq[seq]].Data = json.RawMessage(data.String)
			}
		}
		drows.Close()
		if err := drows.Err(); err != nil {
			return nil, 0, false, err
		}
		seqs = seqs[n:]
	}
	return changes, next, more, nil
}

// coalesce keeps only the last change per (entity, id), ordered by seq.
func coalesce(in []Change) []Change {
	type key struct{ e, id string }
	last := make(map[key]int, len(in))
	for i, c := range in {
		last[key{c.Entity, c.ID}] = i
	}
	out := make([]Change, 0, len(last))
	for i, c := range in {
		if last[key{c.Entity, c.ID}] == i {
			out = append(out, c)
		}
	}
	return out
}

// Subscribe returns a channel that receives the latest sequence number
// whenever a change for userID is committed. The channel has a buffer of one
// and values may be dropped: always re-read from your cursor.
func (l *Log) Subscribe(userID string) (<-chan int64, func()) {
	ch := make(chan int64, 1)
	l.mu.Lock()
	if l.subs[userID] == nil {
		l.subs[userID] = map[chan int64]struct{}{}
	}
	l.subs[userID][ch] = struct{}{}
	l.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			l.mu.Lock()
			delete(l.subs[userID], ch)
			if len(l.subs[userID]) == 0 {
				delete(l.subs, userID)
			}
			l.mu.Unlock()
		})
	}
}

func (l *Log) publish(userID string, seq int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ch := range l.subs[userID] {
		select {
		case ch <- seq:
		default:
			// Full: drain and replace with the newer value.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- seq:
			default:
			}
		}
	}
}

// Compact deletes entries older than maxAge and raises each affected user's
// floor so stale cursors are detected.
func (l *Log) Compact(ctx context.Context, maxAge time.Duration) (int64, error) {
	cutoff := store.FormatTime(time.Now().Add(-maxAge))
	var deleted int64
	err := l.st.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`INSERT INTO change_log_floor(user_id, seq)
			SELECT user_id, MAX(seq) FROM change_log WHERE created_at < ? GROUP BY user_id
			ON CONFLICT(user_id) DO UPDATE SET seq = MAX(change_log_floor.seq, excluded.seq)`, cutoff); err != nil {
			return err
		}
		res, err := tx.Exec(`DELETE FROM change_log WHERE created_at < ?`, cutoff)
		if err != nil {
			return err
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return deleted, err
}

// DeleteUser removes all feed entries for a user (account deletion).
func (l *Log) DeleteUser(tx *store.Tx, userID string) error {
	if l.st != nil && !l.st.MailOpen() {
		return store.ErrMailLocked
	}
	if _, err := tx.Exec(`DELETE FROM change_log WHERE user_id = ?`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM change_log_floor WHERE user_id = ?`, userID)
	return err
}
