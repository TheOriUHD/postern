package compose

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"postern/hub/internal/vault"
	"sync"
	"time"

	hubcore "postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
)

type schedEntry struct {
	at     time.Time
	id     string
	userID string
}

type schedHeap []schedEntry

func (h schedHeap) Len() int { return len(h) }
func (h schedHeap) Less(i, j int) bool {
	if h[i].at.Equal(h[j].at) {
		return h[i].id < h[j].id
	}
	return h[i].at.Before(h[j].at)
}
func (h schedHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *schedHeap) Push(x any)   { *h = append(*h, x.(schedEntry)) }
func (h *schedHeap) Pop() any {
	old := *h
	e := old[len(old)-1]
	*h = old[:len(old)-1]
	return e
}

// scheduler is a min-heap of due times plus a wake channel. Entries can be
// stale (canceled, rescheduled): the database state decides when popped.
type scheduler struct {
	mu   sync.Mutex
	h    schedHeap
	wake chan struct{}
}

func newScheduler() *scheduler { return &scheduler{wake: make(chan struct{}, 1)} }

func (sc *scheduler) add(e schedEntry) {
	sc.mu.Lock()
	heap.Push(&sc.h, e)
	sc.mu.Unlock()
	select {
	case sc.wake <- struct{}{}:
	default:
	}
}

func (sc *scheduler) popDue(now time.Time) []schedEntry {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	var out []schedEntry
	seen := map[string]bool{}
	for sc.h.Len() > 0 && !sc.h[0].at.After(now) {
		e := heap.Pop(&sc.h).(schedEntry)
		if !seen[e.id] {
			seen[e.id] = true
			out = append(out, e)
		}
	}
	return out
}

func (sc *scheduler) next() (time.Time, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.h.Len() == 0 {
		return time.Time{}, false
	}
	return sc.h[0].at, true
}

func (sc *scheduler) removeUser(userID string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	kept := sc.h[:0]
	for _, e := range sc.h {
		if e.userID != userID {
			kept = append(kept, e)
		}
	}
	sc.h = kept
	heap.Init(&sc.h)
}

// maxWait caps a single wait so wall-clock jumps (suspend, NTP) are noticed.
const maxWait = time.Minute

func (s *Service) runScheduler(ctx context.Context) error {
	s.stop = ctx.Done()
	if err := s.recoverOutbox(ctx); err != nil {
		s.log.Error("outbox recovery failed", "err", err)
	}
	hkDone := make(chan struct{})
	go func() {
		defer close(hkDone)
		s.housekeepingLoop(ctx)
	}()

	workers := s.sendWorkers
	if workers <= 0 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer func() {
		wg.Wait()
		s.copies.Wait()
		<-hkDone
	}()
	// Sends run on a context that survives shutdown so an in-flight provider
	// call is never abandoned halfway (bounded by sendTimeout).
	sendCtx := context.WithoutCancel(ctx)
	for {
		now := s.clock.Now()
		for _, e := range s.sched.popDue(now) {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return nil
			}
			wg.Add(1)
			go func(e schedEntry) {
				defer wg.Done()
				defer func() { <-sem }()
				s.processItem(sendCtx, e)
			}(e)
		}
		var timer <-chan time.Time
		if at, ok := s.sched.next(); ok {
			if limit := now.Add(maxWait); at.After(limit) {
				at = limit
			}
			timer = s.clock.Until(at)
		} else {
			timer = s.clock.Until(now.Add(maxWait))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-s.sched.wake:
		case <-timer:
		}
	}
}

func (s *Service) housekeepingLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		s.housekeeping(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) housekeeping(ctx context.Context) {
	if _, err := s.gcUploads(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("upload gc failed", "err", err)
	}
	if err := s.pruneSent(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("outbox prune failed", "err", err)
	}
}

// pruneSent drops sent items older than sentRetention.
func (s *Service) pruneSent(ctx context.Context) error {
	cutoff := store.FormatTime(s.clock.Now().Add(-sentRetention))
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, user_id FROM compose_outbox WHERE status IN ('sent', 'canceled') AND COALESCE(sent_at, updated_at) < ? LIMIT 1000`, cutoff)
		if err != nil {
			return err
		}
		type item struct{ id, user string }
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.user); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		for _, it := range items {
			if _, err := tx.Exec(`DELETE FROM compose_outbox WHERE id = ?`, it.id); err != nil {
				return err
			}
			if err := s.d.Changes.Delete(tx, it.user, "outbox", it.id); err != nil {
				return err
			}
		}
		return nil
	})
}

// recoverOutbox runs once at startup. Items left in 'sending' were
// interrupted: if the provider call had not started they are rescheduled;
// otherwise they may already have been delivered (resolveInDoubt).
func (s *Service) recoverOutbox(ctx context.Context) error {
	now := s.clock.Now()
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox WHERE status = 'sending'`)
		if err != nil {
			return err
		}
		var stuck []*outboxRow
		for rows.Next() {
			r, err := scanOutbox(rows)
			if err != nil {
				rows.Close()
				return err
			}
			stuck = append(stuck, r)
		}
		rows.Close()
		for _, r := range stuck {
			if r.SubmitStartedAt == "" {
				if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled', updated_at = ? WHERE id = ?`, store.FormatTime(now), r.ID); err != nil {
					return err
				}
				r.Status = statusScheduled
			} else {
				// submit_started_at stays: resolveInDoubt decides, and never
				// sends again without evidence.
				if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled', send_at = ?, updated_at = ? WHERE id = ?`,
					store.FormatTime(now), store.FormatTime(now), r.ID); err != nil {
					return err
				}
				r.Status, r.SendAt = statusScheduled, store.FormatTime(now)
			}
			if err := s.d.Changes.Upsert(tx, r.UserID, "outbox", r.ID, r.toAPI()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, user_id, send_at FROM compose_outbox WHERE status = 'scheduled'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, user, at string
		if err := rows.Scan(&id, &user, &at); err != nil {
			return err
		}
		t, _ := store.ParseTime(at)
		s.sched.add(schedEntry{at: t, id: id, userID: user})
	}
	return rows.Err()
}

// beginSending atomically claims a due scheduled item.
func (s *Service) beginSending(ctx context.Context, e schedEntry) (*outboxRow, bool, error) {
	now := s.clock.Now()
	var claimed *outboxRow
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		r, err := s.loadOutbox(ctx, tx, e.userID, e.id)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == httpx.CodeNotFound {
				return nil // canceled
			}
			return err
		}
		if r.Status != statusScheduled {
			return nil
		}
		if at, _ := store.ParseTime(r.SendAt); at.After(now) {
			// Rescheduled later; a newer heap entry exists.
			return nil
		}
		res, err := tx.Exec(`UPDATE compose_outbox SET status = 'sending', attempts = attempts + 1, updated_at = ?
			WHERE id = ? AND status = 'scheduled'`, store.FormatTime(now), r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		r.Status = statusSending
		r.Attempts++
		claimed = r
		return s.d.Changes.Upsert(tx, r.UserID, "outbox", r.ID, r.toAPI())
	})
	if err != nil {
		return nil, false, err
	}
	return claimed, claimed != nil, nil
}

// markSubmitting persists that the provider call is about to start.
func (s *Service) markSubmitting(ctx context.Context, id string) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE compose_outbox SET submit_started_at = ? WHERE id = ? AND status = 'sending'`,
			store.FormatTime(s.clock.Now()), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("outbox item is no longer sending")
		}
		return nil
	})
}

// permanentError marks failures that retrying cannot fix.
type permanentError struct{ msg string }

func (e *permanentError) Error() string { return e.msg }

func permanentf(format string, args ...any) error {
	return &permanentError{msg: fmt.Sprintf(format, args...)}
}

// processItem sends one due outbox item.
func (s *Service) processItem(ctx context.Context, e schedEntry) {
	// From the claim to the stored result: an update waits until it is done.
	defer quiet.Begin(quiet.Send)()
	if s.d.Hosted != nil && s.d.Hosted.ReadOnly() {
		// A hosted Hub whose plan ended sends nothing; the item stays
		// scheduled and goes out once the plan is renewed.
		s.sched.add(schedEntry{at: s.clock.Now().Add(10 * time.Minute), id: e.id, userID: e.userID})
		return
	}
	item, ok, err := s.beginSending(ctx, e)
	if err != nil {
		s.log.Error("claim outbox item", "id", e.id, "err", err)
		return
	}
	if !ok {
		return
	}
	if s.alreadySent(ctx, item) {
		// Another executor sent it (a handoff between a device and the Hub).
		s.finishAlreadySent(ctx, item)
		return
	}
	if item.SubmitStartedAt != "" && !s.resolveInDoubt(ctx, item) {
		return
	}
	job, err := s.prepareSend(ctx, item)
	if err != nil {
		s.finishFailure(ctx, item, err)
		return
	}
	if err := s.markSubmitting(ctx, item.ID); err != nil {
		s.finishFailure(ctx, item, err)
		return
	}
	item.SubmitStartedAt = store.FormatTime(s.clock.Now())
	sctx, cancel := context.WithTimeout(ctx, s.sendTimeout)
	defer cancel()
	var res provider.SendResult
	var called, needsCopy bool
	err = s.core.WithAdapter(sctx, item.UserID, job.mailboxID, func(a provider.Adapter, caps provider.Caps) error {
		out := job.out
		if !caps.ServerSavesSent {
			out.SentFolderRemoteID = job.sentFolderRemoteID
			needsCopy = true
		}
		called = true
		r, err := a.Send(sctx, out)
		res = r
		return err
	})
	if err != nil {
		if called && provider.SendInDoubt(err) {
			s.log.Warn("send not confirmed by the provider", "id", item.ID, "err", err)
			s.waitInDoubt(ctx, item, needsCopy)
			return
		}
		s.finishFailure(ctx, item, err)
		return
	}
	s.finishSuccess(ctx, item, job, res)
	if needsCopy && !job.generated && (res.CopyErr != nil || job.sentFolderRemoteID == "") {
		s.saveSentCopy(ctx, item, job)
	}
}

func (s *Service) finishSuccess(ctx context.Context, item *outboxRow, job *sendJob, res provider.SendResult) {
	now := s.clock.Now()
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'sent', sent_at = ?, error = NULL, updated_at = ? WHERE id = ?`,
			store.FormatTime(now), store.FormatTime(now), item.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM compose_drafts WHERE id = ? AND user_id = ?`, item.DraftID, item.UserID); err != nil {
			return err
		}
		if !job.generated {
			if err := recordSentHistory(tx, item.UserID, item.IdentityID, job.recipients, now); err != nil {
				return err
			}
		}
		item.Status, item.Error, item.SentAt = statusSent, "", store.FormatTime(now)
		return s.d.Changes.Upsert(tx, item.UserID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		// The message went out; never resend. Log loudly.
		s.log.Error("record sent message", "id", item.ID, "err", err)
	}
	info := job.info
	info.SentAt = now
	info.SentRef = res.Ref
	if err := s.core.OnSent(ctx, item.UserID, info); err != nil {
		s.log.Warn("core OnSent failed", "id", item.ID, "err", err)
	}
	if item.Archive {
		s.archiveAfterSend(ctx, item, job.info)
	}
	s.localSent(ctx, item)
}

// archiveAfterSend archives the conversation a sent reply or forward belongs
// to (send and archive), exactly like the command thread.archive.
func (s *Service) archiveAfterSend(ctx context.Context, item *outboxRow, info mailapi.SentInfo) {
	threadID := ""
	for _, id := range []string{info.InReplyToMessageID, info.ForwardOfMessageID} {
		if id == "" {
			continue
		}
		if m, err := s.core.Message(ctx, item.UserID, id); err == nil && m.ThreadID != "" {
			threadID = m.ThreadID
			break
		}
	}
	if threadID == "" {
		threadID = info.ThreadID
	}
	if threadID == "" {
		return // the conversation isn't known here (direct mode)
	}
	res, err := s.core.Exec(ctx, item.UserID, "", []mailapi.Command{{ID: "archive-" + item.ID, Type: "thread.archive", ThreadIDs: []string{threadID}}})
	if err != nil {
		s.log.Warn("archive after send", "id", item.ID, "err", err)
		return
	}
	for _, r := range res {
		if !r.OK && r.Error != nil {
			s.log.Warn("archive after send", "id", item.ID, "err", r.Error.Message)
		}
	}
}

// classify decides whether a failure is worth retrying and after how long.
// msg is for the person who wrote the message; the cause goes to the log.
func (s *Service) classify(err error, attempts int) (retry bool, after time.Duration, msg string) {
	var pe *permanentError
	switch {
	case errors.Is(err, vault.ErrLocked):
		// Zero-access: waits until one of the user's devices unlocks the data.
		return true, time.Minute, "Waiting for one of your devices to unlock your data."
	case errors.As(err, &pe):
		return false, 0, pe.msg
	case provider.IsAuthError(err):
		return false, 0, "The mail provider rejected the mailbox credentials. Reconnect the mailbox and send again."
	case errors.Is(err, mailapi.ErrNotFound):
		return false, 0, "The mailbox or identity no longer exists."
	}
	msg = failureText(err)
	if provider.IsPermanent(err) {
		return false, 0, msg
	}
	var he *httpx.Error
	if errors.As(err, &he) && he.Status >= 400 && he.Status < 500 {
		return false, 0, he.Message
	}
	if attempts >= s.maxAttempts {
		return false, 0, msg
	}
	if d, ok := provider.RetryAfter(err); ok && d > 0 {
		return true, d, msg
	}
	i := attempts - 1
	if i < 0 {
		i = 0
	}
	if i >= len(s.retryBackoff) {
		i = len(s.retryBackoff) - 1
	}
	after = time.Minute
	if i >= 0 && len(s.retryBackoff) > 0 {
		after = s.retryBackoff[i]
	}
	return true, after, msg
}

func (s *Service) finishFailure(ctx context.Context, item *outboxRow, cause error) {
	retry, after, msg := s.classify(cause, item.Attempts)
	// Stored as the user reads it: the apps show item.Error as it is.
	msg = i18n.Translate(s.userLang(ctx, item.UserID), msg)
	now := s.clock.Now()
	var next time.Time
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if retry {
			next = now.Add(after)
			item.Status, item.SendAt = statusScheduled, store.FormatTime(next)
			if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled', send_at = ?, is_undo_window = 0, error = ?,
				submit_started_at = NULL, updated_at = ? WHERE id = ? AND status = 'sending'`, item.SendAt, msg, store.FormatTime(now), item.ID); err != nil {
				return err
			}
		} else {
			item.Status = statusFailed
			if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'failed', error = ?, submit_started_at = NULL, updated_at = ?
				WHERE id = ? AND status = 'sending'`, msg, store.FormatTime(now), item.ID); err != nil {
				return err
			}
		}
		item.Error, item.IsUndoWindow = msg, false
		return s.d.Changes.Upsert(tx, item.UserID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		s.log.Error("record send failure", "id", item.ID, "err", err)
		return
	}
	s.log.Warn("send failed", "id", item.ID, "retry", retry, "after", after, "err", cause)
	if retry {
		s.sched.add(schedEntry{at: next, id: item.ID, userID: item.UserID})
		return
	}
	s.notifyFailure(ctx, item, msg)
}

func (s *Service) notifyFailure(ctx context.Context, item *outboxRow, msg string) {
	subject := item.Subject
	if subject == "" {
		subject = "(no subject)"
	}
	s.core.Notify(ctx, hubcore.Notification{
		ID:        ids.New("ntf"),
		UserID:    item.UserID,
		Kind:      hubcore.NotifySendFail,
		MailboxID: item.MailboxID,
		Title:     "Message not sent",
		Subject:   subject,
		Snippet:   msg,
		At:        s.clock.Now(),
	})
}

// userLang is the language of text stored for a user (outbox errors).
func (s *Service) userLang(ctx context.Context, userID string) i18n.Lang {
	l, _ := i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, userID, i18n.Device{})
	return l.Lang
}
