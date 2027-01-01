package mail

import (
	"container/heap"
	"context"
	"database/sql"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Snooze wake-ups and follow-up reminders are Hub-side timers kept in a
// min-heap, one per (kind, user, time). The marks (mail_marks.snoozed_until /
// follow_up_at) are the source of truth: timers are reloaded on start and
// every firing processes whatever is due for the user. Device engines
// (client mode) never run the scheduler.

const (
	timerSnooze   = "snooze"
	timerFollowUp = "followup"
)

type timerItem struct {
	kind   string
	userID string
	at     time.Time
	index  int
}

func (it *timerItem) key() string {
	return timerKey(it.kind, it.userID, it.at)
}

type timerHeap []*timerItem

func (h timerHeap) Len() int           { return len(h) }
func (h timerHeap) Less(i, j int) bool { return h[i].at.Before(h[j].at) }
func (h timerHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *timerHeap) Push(x any)        { it := x.(*timerItem); it.index = len(*h); *h = append(*h, it) }
func (h *timerHeap) Pop() any {
	old := *h
	n := len(old)
	it := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	it.index = -1
	return it
}

type scheduler struct {
	mu    sync.Mutex
	h     timerHeap
	byKey map[string]*timerItem
	wake  chan struct{}
	now   func() time.Time
}

func newScheduler(now func() time.Time) *scheduler {
	return &scheduler{byKey: map[string]*timerItem{}, wake: make(chan struct{}, 1), now: now}
}

func timerKey(kind, userID string, at time.Time) string {
	return kind + ":" + userID + ":" + strconv.FormatInt(at.UnixMilli(), 10)
}

func (s *scheduler) set(it timerItem) {
	s.mu.Lock()
	k := it.key()
	if s.byKey[k] == nil {
		n := it
		heap.Push(&s.h, &n)
		s.byKey[k] = &n
	}
	s.mu.Unlock()
	s.poke()
}

func (s *scheduler) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// due pops every item due at now.
func (s *scheduler) due(now time.Time) []timerItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []timerItem
	for len(s.h) > 0 && !s.h[0].at.After(now) {
		it := heap.Pop(&s.h).(*timerItem)
		delete(s.byKey, it.key())
		out = append(out, *it)
	}
	return out
}

func (s *scheduler) next() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.h) == 0 {
		return time.Time{}, false
	}
	return s.h[0].at, true
}

func (s *scheduler) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.h)
}

// run fires timers precisely until ctx is cancelled.
func (s *scheduler) run(ctx context.Context, fire func(context.Context, timerItem)) {
	for {
		for _, it := range s.due(s.now()) {
			fire(ctx, it)
		}
		wait := time.Hour
		if at, ok := s.next(); ok {
			if d := at.Sub(s.now()); d < wait {
				wait = d
			}
		}
		if wait < 0 {
			wait = 0
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
		case <-t.C:
		}
		t.Stop()
	}
}

// loadSchedule loads every pending snooze and follow-up from the marks.
func (s *Service) loadSchedule(ctx context.Context) error {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT DISTINCT user_id, snoozed_until, follow_up_at FROM mail_marks
		WHERE snoozed_until IS NOT NULL OR follow_up_at IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		var snoozed, follow sql.NullString
		if err := rows.Scan(&userID, &snoozed, &follow); err != nil {
			return err
		}
		s.scheduleMark(userID, snoozed.String, follow.String)
	}
	return rows.Err()
}

// runDueTimers fires every timer due now (tests drive this with a fake clock).
func (s *Service) runDueTimers(ctx context.Context) {
	for _, it := range s.sched.due(s.nowUTC()) {
		s.fireTimer(ctx, it)
	}
}

func (s *Service) fireTimer(ctx context.Context, it timerItem) {
	var err error
	switch it.kind {
	case timerSnooze:
		err = s.wakeSnoozed(ctx, it.userID)
	case timerFollowUp:
		err = s.fireFollowUps(ctx, it.userID)
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("scheduler", "kind", it.kind, "user", it.userID, "err", err)
		// Retry later rather than losing the timer.
		it.at = s.nowUTC().Add(time.Minute)
		s.sched.set(it)
	}
}

// dueGroups splits due marks into the local threads they belong to and the
// rest (marks of messages this engine doesn't have, e.g. in watch mode),
// grouped by their due time (marks set by one command share it).
type dueGroups struct {
	byThread map[string][]*markRow
	threads  []string
	orphans  map[string][]*markRow // due time → marks
	times    []string
}

func (s *Service) groupDue(ctx context.Context, tx *store.Tx, userID string, marks []*markRow, at func(*markRow) string) (*dueGroups, error) {
	g := &dueGroups{byThread: map[string][]*markRow{}, orphans: map[string][]*markRow{}}
	byKey := map[string]*markRow{}
	var keys []string
	for _, m := range marks {
		byKey[m.Key] = m
		keys = append(keys, m.Key)
	}
	local := map[string]bool{}
	for _, ch := range chunks(keys, 400) {
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT mark_key, thread_id FROM mail_messages WHERE user_id = ? AND deleting = 0
			AND mark_key IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k, tid string
			if err := rows.Scan(&k, &tid); err != nil {
				rows.Close()
				return nil, err
			}
			if _, ok := g.byThread[tid]; !ok {
				g.threads = append(g.threads, tid)
			}
			g.byThread[tid] = append(g.byThread[tid], byKey[k])
			local[k] = true
		}
		rows.Close()
	}
	sort.Strings(g.threads)
	for _, m := range marks {
		if local[m.Key] {
			continue
		}
		t := at(m)
		if _, ok := g.orphans[t]; !ok {
			g.times = append(g.times, t)
		}
		g.orphans[t] = append(g.orphans[t], m)
	}
	sort.Strings(g.times)
	return g, nil
}

// bumpThreads moves threads to the top of their lists (sort key = now).
func (s *Service) bumpThreads(tx *store.Tx, threadIDs []string, now string) error {
	for _, ch := range chunks(threadIDs, 300) {
		if _, err := tx.Exec(`UPDATE mail_threads SET bumped_at = ?, sort_key = CASE WHEN last_message_at > ? THEN last_message_at ELSE ? END
			WHERE id IN (`+placeholders(len(ch))+`)`, append([]any{now, now, now}, anyArgs(ch)...)...); err != nil {
			return err
		}
	}
	return nil
}

// latestOf returns the newest non-draft message of a thread.
func (s *Service) latestOf(ctx context.Context, q querier, threadID string) (*msgRow, error) {
	msgs, err := s.loadMessagesLite(ctx, q, `m.thread_id = ? AND m.deleting = 0 AND m.draft = 0 ORDER BY m.received_at DESC, m.n DESC LIMIT 1`, threadID)
	if err != nil || len(msgs) == 0 {
		return nil, err
	}
	return msgs[0], nil
}

// wakeSnoozed returns every due snoozed conversation of a user to the inbox:
// clears the snooze marks, bumps the threads and notifies (once per thread).
// A woken conversation is back like new mail: its newest message is unread
// again, and one snoozed from outside the inbox (an archive, a folder) is
// moved back into the inbox, where the user looks for it.
func (s *Service) wakeSnoozed(ctx context.Context, userID string) error {
	now := s.nowUTC()
	nowS := store.FormatTime(now)
	var notes []core.Notification
	var moveBack, unread []string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		notes, moveBack, unread = nil, nil, nil
		due, err := s.queryMarks(ctx, tx, `user_id = ? AND snoozed_until IS NOT NULL AND snoozed_until <= ?`, userID, nowS)
		if err != nil || len(due) == 0 {
			return err
		}
		g, err := s.groupDue(ctx, tx, userID, due, func(m *markRow) string { return m.SnoozedUntil })
		if err != nil {
			return err
		}
		for _, m := range due {
			m.SnoozedUntil, m.UpdatedAt = "", ""
			if err := s.writeMark(ctx, tx, userID, m); err != nil {
				return err
			}
		}
		res, err := s.recomputeThreads(ctx, tx, userID, g.threads, s.prefs(ctx, userID).Screener)
		if err != nil {
			return err
		}
		var woke []string
		for _, tid := range g.threads {
			if sum, ok := res.summaries[tid]; ok && sum.SnoozedUntil == "" {
				woke = append(woke, tid)
			}
		}
		if err := s.bumpThreads(tx, woke, nowS); err != nil {
			return err
		}
		for _, tid := range woke {
			// The bump moved the thread to the top: the emitted summary says so.
			sum := res.summaries[tid]
			if sum.SortKey = nowS; sum.LastMessageAt > nowS {
				sum.SortKey = sum.LastMessageAt
			}
			res.summaries[tid] = sum
			res.changed[tid] = true
		}
		for _, tid := range woke {
			sum := res.summaries[tid]
			n := core.Notification{ID: ids.New("ntf"), UserID: userID, Kind: core.NotifySnooze, ThreadID: tid,
				From: sum.LastFrom, Title: "Snoozed: " + nameOrEmail(sum.LastFrom), Subject: sum.Subject, Snippet: sum.Snippet, At: now}
			latest, err := s.latestOf(ctx, tx, tid)
			if err != nil {
				return err
			}
			if latest != nil {
				n.MessageID, n.MailboxID, n.MessageIDHeader = latest.ID, latest.MailboxID, latest.MessageIDHeader
				if latest.Seen && !latest.Outgoing {
					unread = append(unread, latest.ID)
				}
				if !sum.InInbox {
					if id, err := s.wakeMessage(ctx, tx, tid); err != nil {
						return err
					} else if id != "" {
						moveBack = append(moveBack, id)
					}
				}
			}
			notes = append(notes, n)
		}
		for _, t := range g.times {
			ms := g.orphans[t]
			notes = append(notes, core.Notification{ID: ids.New("ntf"), UserID: userID, Kind: core.NotifySnooze,
				MessageIDHeader: newestKey(ms), Title: "Snoozed conversation", Subject: "A snoozed conversation is back in your inbox.", At: now})
		}
		return s.emitRecomputed(ctx, tx, userID, res, nil)
	})
	if err != nil {
		return err
	}
	var cmds []mailapi.Command
	if len(unread) > 0 {
		cmds = append(cmds, mailapi.Command{ID: ids.New("cmd"), Type: "message.markRead", MessageIDs: unread, Read: mailapi.Bool(false)})
	}
	if len(moveBack) > 0 {
		cmds = append(cmds, mailapi.Command{ID: ids.New("cmd"), Type: "message.moveToInbox", MessageIDs: moveBack})
	}
	if len(cmds) > 0 {
		s.Exec(ctx, userID, "", cmds)
	}
	for _, n := range notes {
		s.Notify(ctx, n)
	}
	return nil
}

// newestKey picks a representative Message-ID of marks set together.
func newestKey(ms []*markRow) string {
	best := ""
	for _, m := range ms {
		if strings.HasPrefix(m.Key, "id:") {
			continue
		}
		if best == "" || m.Key < best {
			best = m.Key
		}
	}
	return best
}

// fireFollowUps resurfaces every due conversation nobody replied to since
// the reminder was set (moving it back to the inbox) and notifies.
func (s *Service) fireFollowUps(ctx context.Context, userID string) error {
	now := s.nowUTC()
	nowS := store.FormatTime(now)
	var notes []core.Notification
	var moveBack []string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		notes, moveBack = nil, nil
		due, err := s.queryMarks(ctx, tx, `user_id = ? AND follow_up_at IS NOT NULL AND follow_up_at <= ?`, userID, nowS)
		if err != nil || len(due) == 0 {
			return err
		}
		g, err := s.groupDue(ctx, tx, userID, due, func(m *markRow) string { return m.FollowUpAt })
		if err != nil {
			return err
		}
		var fired []string
		for _, tid := range g.threads {
			setAt := ""
			for _, m := range g.byThread[tid] {
				if setAt == "" || (m.FollowUpSetAt != "" && m.FollowUpSetAt < setAt) {
					setAt = m.FollowUpSetAt
				}
			}
			var replies int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_messages WHERE thread_id = ? AND outgoing = 0 AND draft = 0
				AND deleting = 0 AND received_at > ?`, tid, setAt).Scan(&replies); err != nil {
				return err
			}
			if replies == 0 {
				fired = append(fired, tid)
			}
		}
		for _, m := range due {
			m.FollowUpAt, m.FollowUpSetAt, m.UpdatedAt = "", "", ""
			if err := s.writeMark(ctx, tx, userID, m); err != nil {
				return err
			}
		}
		if err := s.bumpThreads(tx, fired, nowS); err != nil {
			return err
		}
		res, err := s.recomputeThreads(ctx, tx, userID, g.threads, s.prefs(ctx, userID).Screener)
		if err != nil {
			return err
		}
		for _, tid := range fired {
			sum, ok := res.summaries[tid]
			if !ok {
				continue
			}
			if !sum.InInbox {
				id, err := s.wakeMessage(ctx, tx, tid)
				if err != nil {
					return err
				}
				if id != "" {
					moveBack = append(moveBack, id)
				}
			}
			n := core.Notification{ID: ids.New("ntf"), UserID: userID, Kind: core.NotifyFollowUp, ThreadID: tid,
				From: sum.LastFrom, Title: "No reply yet: " + sum.Subject, Subject: sum.Subject, Snippet: sum.Snippet, At: now}
			latest, err := s.latestOf(ctx, tx, tid)
			if err != nil {
				return err
			}
			if latest != nil {
				n.MessageID, n.MailboxID, n.MessageIDHeader = latest.ID, latest.MailboxID, latest.MessageIDHeader
			}
			notes = append(notes, n)
		}
		for _, t := range g.times {
			// The Hub doesn't have these messages (watch mode): the reminder
			// still fires; engines resolve the thread by Message-ID.
			notes = append(notes, core.Notification{ID: ids.New("ntf"), UserID: userID, Kind: core.NotifyFollowUp,
				MessageIDHeader: newestKey(g.orphans[t]), Title: "No reply yet", Subject: "Nobody replied to your message yet.", At: now})
		}
		return s.emitRecomputed(ctx, tx, userID, res, nil)
	})
	if err != nil {
		return err
	}
	if len(moveBack) > 0 {
		s.Exec(ctx, userID, "", []mailapi.Command{{ID: ids.New("cmd"), Type: "message.moveToInbox", MessageIDs: moveBack}})
	}
	for _, n := range notes {
		s.Notify(ctx, n)
	}
	return nil
}

// wakeMessage is the one message a conversation returning to the Inbox is
// moved back with: the newest received one (the newest of all when nothing was
// received, as for a reminder about one's own mail). Older mail of the
// conversation stays where it was filed, and nothing comes back from Trash or
// Spam: "" when that message is there.
func (s *Service) wakeMessage(ctx context.Context, q querier, threadID string) (string, error) {
	msgs, err := s.loadMessagesLite(ctx, q, `m.thread_id = ? AND m.deleting = 0 AND m.draft = 0
		ORDER BY m.outgoing, m.received_at DESC, m.n DESC LIMIT 1`, threadID)
	if err != nil || len(msgs) == 0 || msgs[0].InTrash || msgs[0].InSpam || msgs[0].InInbox {
		return "", err
	}
	return msgs[0].ID, nil
}

func nameOrEmail(a mailapi.Address) string {
	if a.Name != "" {
		return a.Name
	}
	return a.Email
}

var _ = provider.OpArchive
