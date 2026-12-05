package mail

import (
	"context"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// After a full listing (cursor lost, resync, first sync) the adapter reports
// a provider.Relist: every message of its scope was upserted since Since,
// and Upsert rewrites updated_at on every row it touches. Rows of that scope
// the listing did not touch no longer exist at the provider and are removed
// here (SY-02). Rows with queued operations, rows being deleted and stale
// rows (awaiting reconciliation) are kept; so are rows a user changed during
// the listing (their updated_at moved too).

const relistSweepBatch = 500

// relistClockMargin: rows touched shortly before the listing began are kept,
// so a wall clock that steps back a little (NTP) during the listing cannot
// make a row it touched look older than the listing.
const relistClockMargin = 2 * time.Minute

// sweepRelisted removes the rows the completed listings did not see.
func (w *worker) sweepRelisted(ctx context.Context, relists []provider.Relist) error {
	for _, r := range relists {
		if r.Since.IsZero() {
			continue
		}
		if r.Folders != nil && len(r.Folders) == 0 {
			continue
		}
		total := 0
		for {
			n, more, err := w.sweepRelistBatch(ctx, r)
			if err != nil {
				return err
			}
			total += n
			if !more {
				break
			}
		}
		if total > 0 {
			w.s.log.Info("removed messages a full re-list did not find", "mailbox", w.id, "messages", total,
				"folders", len(r.Folders))
		}
	}
	return nil
}

func (w *worker) sweepRelistBatch(ctx context.Context, r provider.Relist) (n int, more bool, err error) {
	s := w.s
	pending, err := s.pendingOpMessages(ctx, w.id)
	if err != nil {
		return 0, false, err
	}
	where := `m.mailbox_id = ? AND m.updated_at < ? AND m.deleting = 0 AND m.stale = 0`
	args := []any{w.id, store.FormatTime(r.Since.Add(-relistClockMargin))}
	if !r.After.IsZero() {
		where += ` AND m.received_at >= ?`
		args = append(args, store.FormatTime(r.After))
	}
	if r.Folders != nil {
		where += ` AND m.id IN (SELECT mf.message_id FROM mail_message_folders mf JOIN mail_folders f ON f.id = mf.folder_id
			WHERE f.mailbox_id = ? AND f.remote_id IN (?` + strings.Repeat(",?", len(r.Folders)-1) + `))`
		args = append(args, w.id)
		for _, f := range r.Folders {
			args = append(args, f)
		}
	}
	// Rows skipped below stay in the result set: page past them.
	where += ` ORDER BY m.id LIMIT ?`
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		n, more = 0, false
		offset := 0
		var gone []*msgRow
		for {
			msgs, err := s.loadMessagesLite(ctx, tx, where+` OFFSET ?`, append(append([]any(nil), args...), relistSweepBatch+1, offset)...)
			if err != nil {
				return err
			}
			page := msgs
			if len(page) > relistSweepBatch {
				page = page[:relistSweepBatch]
			}
			for _, m := range page {
				if !pending[m.ID] && !w.isPending(m.ID) {
					gone = append(gone, m)
				}
			}
			offset += len(page)
			if len(msgs) <= relistSweepBatch {
				break
			}
			if len(gone) >= relistSweepBatch {
				more = true
				break
			}
		}
		if len(gone) == 0 {
			return nil
		}
		var folders []string
		for _, m := range gone {
			folders = append(folders, m.FolderIDs...)
		}
		if err := s.deleteMessageRows(ctx, tx, w.userID, gone); err != nil {
			return err
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, s.threadsOf(gone), s.prefs(ctx, w.userID).Screener)
		if err != nil {
			return err
		}
		n = len(gone)
		if w.bulk {
			w.dirty = true
			return nil
		}
		for _, m := range gone {
			if rep := res.rep[m.ID]; rep == "" || rep == m.ID {
				if err := s.d.Changes.Delete(tx, w.userID, entMessage, m.ID); err != nil {
					return err
				}
			}
		}
		if err := s.emitFolders(ctx, tx, w.userID, folders); err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, res, nil)
	})
	return n, more, err
}

// repairLimit bounds the rows repairIncomplete reads again per worker start.
const repairLimit = 100

// repairIncomplete reads rows that were stored from incomplete provider data
// (Graph delta items without sender, subject or time, before SY-04) again,
// once per worker start, when the adapter can (provider.Refresher).
func (w *worker) repairIncomplete(ctx context.Context, a provider.Adapter) error {
	r, ok := a.(provider.Refresher)
	if !ok {
		w.repaired = true
		return nil
	}
	refs, err := w.incompleteRefs(ctx)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		w.s.log.Info("reading incomplete messages again", "mailbox", w.id, "messages", len(refs))
		if err := r.Refresh(ctx, refs, w); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Best effort: the next worker start tries again.
			w.s.log.Warn("reading incomplete messages again failed", "mailbox", w.id, "err", err)
		}
	}
	w.repaired = true
	return nil
}

func (w *worker) incompleteRefs(ctx context.Context) ([]provider.MessageRef, error) {
	rows, err := w.s.d.Store.R.QueryContext(ctx, `SELECT remote_id, folder_remote_id FROM mail_messages
		WHERE mailbox_id = ? AND from_email = '' AND from_name = '' AND snippet = '' AND draft = 0 AND outgoing = 0
		AND stale = 0 AND deleting = 0 AND remote_id != '' ORDER BY received_at DESC LIMIT ?`, w.id, repairLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []provider.MessageRef
	for rows.Next() {
		var ref provider.MessageRef
		if err := rows.Scan(&ref.RemoteID, &ref.FolderRemoteID); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
