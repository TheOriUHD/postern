package mail

import (
	"context"
	"fmt"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

const maxNotificationsPerBatch = 10

// New mail on the Hub is handled in three steps so a new conversation
// reaches clients once, in its final place:
//
//  1. inside the transaction that stores it: mail of muted conversations is
//     archived (archiveMutedTx);
//  2. right after that commit, before anything is announced: automation rules
//     and their category overrides run, then the held thread, message and
//     folder changes are emitted (settleNewMail);
//  3. after the sync step: notifications are decided (processNewMail).
//
// A device engine leaves rules and mute to the Hub (processNewMailClient).

// ─── the new-mail rule ───
//
// A message is new mail (it notifies, runs "new mail" rules, is counted for
// its sender and screened) only when it is genuinely new to the user. The
// sink decides it once, when it stores a message it had no row for
// (upsertOne): every other path a message takes back into a folder (undo,
// "Move to inbox", a move in another client, a folder reset, a resync, a
// mailbox added again) also ends there, so the rule must hold there:
//
//   - live: not history of a backfill or resync (mail received after one
//     began is live, D-036);
//   - unread, incoming, not a draft, not in spam or trash, sender not blocked;
//   - plausibly new by its dates: received (INTERNALDATE) within
//     newMailWindow and its Date header within newMailDateWindow. IMAP MOVE
//     and COPY keep the INTERNALDATE, so a server-side move of older mail
//     fails the first; clients that move by APPEND (between accounts) set a
//     new INTERNALDATE but keep the Date header, which fails the second;
//   - not known to the account (knownMessage): no row with its Message-ID in
//     this mailbox (a stale or moved row, or another copy), no entry in
//     mail_known_ids (removed or notified before), no mark and no sent-log
//     entry for it. Watch mode keeps no copy of what left the inbox, which is
//     why removed rows are remembered.
//
// Notifications are deduplicated by Message-ID on top (notifyNewMail): a
// copy in a second mailbox runs that mailbox's rules but does not notify
// again.

const (
	// newMailDateWindow: a Date header older than this is not new mail. Mail
	// is normally delivered within minutes; this leaves room for queues that
	// retry for days and for skewed sender clocks.
	newMailDateWindow = 72 * time.Hour
	// knownIDsKeep: how long mail_known_ids keeps a Message-ID. Only
	// messages whose Date is within newMailDateWindow are written, and those
	// can't pass the date check later than that after writing; the rest is
	// margin for Date headers in the future.
	knownIDsKeep = 7 * 24 * time.Hour
)

// isNewMail is the part of the rule a stored row answers by itself.
func isNewMail(m *msgRow, now, received, date time.Time) bool {
	// Incoming, or from one of the user's own addresses but delivered to an
	// inbox (mail between their own mailboxes).
	return !m.Seen && (!m.Outgoing || m.InInbox) && !m.Draft && !m.InSpam && !m.InTrash &&
		now.Sub(received) <= newMailWindow && now.Sub(date) <= newMailDateWindow
}

// knownMessage reports that the account (mailbox mailboxID, address account)
// already had a message with this Message-ID (see the rule above). Messages
// without one are never known.
func (s *Service) knownMessage(ctx context.Context, q querier, userID, mailboxID, account, msgIDHeader, from, subject string) (bool, error) {
	key := normMsgID(msgIDHeader)
	if key == "" {
		return false, nil
	}
	cutoff := store.FormatTime(s.nowUTC().Add(-knownIDsKeep))
	for _, c := range []struct {
		q    string
		args []any
	}{
		// The row of this mail (a reused Message-ID is another mail); an own
		// copy counts however a list sends it back.
		{`SELECT 1 FROM mail_messages WHERE user_id = ? AND mark_key = ? AND mailbox_id = ?
			AND (outgoing = 1 OR (from_email = ? AND subject = ?)) LIMIT 1`, []any{userID, key, mailboxID, from, subject}},
		{`SELECT 1 FROM mail_known_ids WHERE user_id = ? AND mark_key = ? AND account = ? AND at >= ? LIMIT 1`, []any{userID, key, lower(account), cutoff}},
		{`SELECT 1 FROM mail_marks WHERE user_id = ? AND message_id_header = ?`, []any{userID, key}},
		{`SELECT 1 FROM mail_sent_log WHERE user_id = ? AND lower(message_id_header) = ? LIMIT 1`, []any{userID, key}},
	} {
		var x int
		err := q.QueryRowContext(ctx, c.q, c.args...).Scan(&x)
		if err == nil {
			return true, nil
		}
		if !isNoRows(err) {
			return false, err
		}
	}
	return false, nil
}

// notifiedBefore reports that a message with this Message-ID was notified
// to the user (from any of their accounts) within knownIDsKeep.
func (s *Service) notifiedBefore(ctx context.Context, q querier, userID, msgIDHeader string) bool {
	key := normMsgID(msgIDHeader)
	if key == "" {
		return false
	}
	var x int
	return q.QueryRowContext(ctx, `SELECT 1 FROM mail_known_ids WHERE user_id = ? AND mark_key = ? AND reason = 'notified' AND at >= ? LIMIT 1`,
		userID, key, store.FormatTime(s.nowUTC().Add(-knownIDsKeep))).Scan(&x) == nil
}

// knownID is one mail_known_ids entry: a Message-ID and the account.
type knownID struct{ key, account string }

// rememberKnown records Message-IDs in mail_known_ids and prunes the user's
// expired entries.
func (s *Service) rememberKnown(tx *store.Tx, userID, reason string, entries []knownID) error {
	if len(entries) == 0 {
		return nil
	}
	now := s.nowUTC()
	at := store.FormatTime(now)
	for _, k := range entries {
		if _, err := tx.Exec(`INSERT INTO mail_known_ids(user_id, mark_key, account, reason, at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(user_id, mark_key, account, reason) DO UPDATE SET at = excluded.at`, userID, k.key, lower(k.account), reason, at); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`DELETE FROM mail_known_ids WHERE user_id = ? AND at < ?`, userID, store.FormatTime(now.Add(-knownIDsKeep)))
	return err
}

// rememberRemoved keeps the Message-IDs of rows about to be deleted that
// could still pass the date check of the rule.
func (s *Service) rememberRemoved(tx *store.Tx, userID string, msgs []*msgRow) error {
	cutoff := store.FormatTime(s.nowUTC().Add(-newMailDateWindow))
	accounts := map[string]string{}
	var known []knownID
	for _, m := range msgs {
		k := normMsgID(m.MessageIDHeader)
		if k == "" || m.Outgoing || m.Date < cutoff {
			continue
		}
		acct, ok := accounts[m.MailboxID]
		if !ok {
			if err := tx.QueryRow(`SELECT email FROM mail_mailboxes WHERE id = ?`, m.MailboxID).Scan(&acct); err != nil && !isNoRows(err) {
				return err
			}
			accounts[m.MailboxID] = acct
		}
		known = append(known, knownID{k, acct})
	}
	return s.rememberKnown(tx, userID, "removed", known)
}

// rememberRemovedMailbox is rememberRemoved for a whole mailbox.
func (s *Service) rememberRemovedMailbox(tx *store.Tx, m *mailboxRow) error {
	keys, err := queryStrings(context.Background(), tx, `SELECT DISTINCT mark_key FROM mail_messages
		WHERE mailbox_id = ? AND message_id_header != '' AND outgoing = 0 AND date >= ?`,
		m.ID, store.FormatTime(s.nowUTC().Add(-newMailDateWindow)))
	if err != nil {
		return err
	}
	entries := make([]knownID, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, knownID{k, m.Email})
	}
	return s.rememberKnown(tx, m.UserID, "removed", entries)
}

// settleNewMail is step 2 (the worker calls it from Upsert).
func (s *Service) settleNewMail(ctx context.Context, w *worker, msgIDs []string, held *heldEmit) {
	if s.stopBeforeAnnounce {
		return
	}
	userID := w.userID
	outcomes := map[string]mailapi.RuleOutcome{}
	if s.auto != nil {
		o, err := s.auto.OnNewMessages(ctx, userID, msgIDs)
		if err != nil {
			s.log.Warn("rules for new mail", "err", err)
		} else if o != nil {
			outcomes = o
		}
	}
	if err := s.applyRuleCategories(ctx, userID, outcomes); err != nil {
		s.log.Warn("rule categories", "err", err)
	}
	s.answerOutOfOffice(ctx, userID, w.id, msgIDs) // the Hub's own out-of-office (outofoffice.go)
	w.mu.Lock()
	if w.outcomes == nil {
		w.outcomes = map[string]mailapi.RuleOutcome{}
	}
	for id, o := range outcomes {
		w.outcomes[id] = o
	}
	w.mu.Unlock()
	// Announce the new mail as it is now. This must happen even when rules
	// failed: the rows are stored, clients have not heard of them yet.
	ectx := ctx
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ectx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
	}
	err := s.d.Store.Tx(ectx, func(tx *store.Tx) error {
		if err := s.emitFolders(ectx, tx, userID, held.folders); err != nil {
			return err
		}
		if _, err := s.touchThreads(ectx, tx, userID, held.threads, held.msgs); err != nil {
			return err
		}
		for _, ch := range chunks(held.msgs, 400) {
			if _, err := tx.Exec(`DELETE FROM mail_unsettled WHERE message_id IN (`+placeholders(len(ch))+`)`, anyArgs(ch)...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.log.Warn("announce new mail", "mailbox", w.id, "err", err)
	}
}

// unsettledNotifyWithin: mail recovered by recoverUnsettled is still notified
// when it was stored at most this long ago; older mail is only announced.
const unsettledNotifyWithin = time.Hour

// recoverUnsettled finishes steps 2 and 3 for new mail whose announcement was
// interrupted (the Hub stopped, or the announcing write failed): it was
// stored, but neither rules nor clients have seen it. Rules run again (their
// commands carry ids derived from the message, so an action that did run is
// not repeated), then the mail is announced, and notified when recent. The
// caller holds the mailbox's sem and calls it at the start of a sync step.
func (w *worker) recoverUnsettled(ctx context.Context) {
	s := w.s
	if s.client() {
		return
	}
	type row struct{ id, threadID, at string }
	var rows []row
	var stale []string
	q, err := s.d.Store.R.QueryContext(ctx, `SELECT u.message_id, COALESCE(m.thread_id, ''), u.created_at
		FROM mail_unsettled u LEFT JOIN mail_messages m ON m.id = u.message_id WHERE u.mailbox_id = ? LIMIT 1000`, w.id)
	if err != nil {
		return
	}
	for q.Next() {
		var r row
		if q.Scan(&r.id, &r.threadID, &r.at) == nil {
			if r.threadID == "" {
				stale = append(stale, r.id) // removed meanwhile
			} else {
				rows = append(rows, r)
			}
		}
	}
	q.Close()
	if len(stale) > 0 {
		_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			for _, ch := range chunks(stale, 400) {
				if _, err := tx.Exec(`DELETE FROM mail_unsettled WHERE message_id IN (`+placeholders(len(ch))+`)`, anyArgs(ch)...); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if len(rows) == 0 {
		return
	}
	held := &heldEmit{}
	var notify []string
	cutoff := s.nowUTC().Add(-unsettledNotifyWithin)
	for _, r := range rows {
		held.msgs = append(held.msgs, r.id)
		held.threads = append(held.threads, r.threadID)
		if at, err := store.ParseTime(r.at); err == nil && at.After(cutoff) {
			notify = append(notify, r.id)
		}
	}
	held.threads = uniq(held.threads)
	if folders, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT folder_id FROM mail_message_folders WHERE message_id IN (`+
		placeholders(len(held.msgs))+`)`, anyArgs(held.msgs)...); err == nil {
		held.folders = folders
	}
	s.log.Info("announcing new mail stored before an interruption", "mailbox", w.id, "messages", len(held.msgs))
	s.settleNewMail(ctx, w, held.msgs, held)
	w.newMail = append(w.newMail, notify...)
}

// processNewMail is step 3: it runs after the sync step that brought newly
// arrived (live, not backfill) messages.
func (s *Service) processNewMail(ctx context.Context, w *worker, msgIDs []string) {
	if s.client() {
		// Rules, mute and notifications run on the Hub (single executor),
		// unless it is unreachable (DIRECT-MODE.md §11.3).
		s.processNewMailClient(ctx, w, msgIDs)
		return
	}
	w.mu.Lock()
	outcomes := w.outcomes
	w.outcomes = nil
	w.mu.Unlock()
	if outcomes == nil {
		outcomes = map[string]mailapi.RuleOutcome{}
	}
	s.notifyNewMail(ctx, w.userID, msgIDs, outcomes)
	if s.automation != nil {
		s.automation.ScreenNewMail(ctx, w.userID, msgIDs)
	}
}

// archiveMutedTx keeps new mail of muted conversations out of the inbox: a
// new message is muted when its thread is, or when it replies to a muted
// message (the Hub may not have the rest of the thread in watch mode). The
// new message is marked muted too, so later replies match on any engine. It
// returns the threads it changed (and emitted).
func (s *Service) archiveMutedTx(ctx context.Context, tx *store.Tx, userID string, msgIDs []string) ([]string, error) {
	msgs, err := s.loadMessagesByIDs(ctx, tx, userID, msgIDs)
	if err != nil {
		return nil, err
	}
	var tids []string
	for _, m := range msgs {
		tids = append(tids, m.ThreadID)
	}
	threads, err := s.loadThreads(ctx, tx, userID, tids)
	if err != nil {
		return nil, err
	}
	var muted []*msgRow
	var keys, touched []string
	for _, m := range msgs {
		if m.Draft || m.Deleting {
			continue
		}
		hit := threads[m.ThreadID] != nil && threads[m.ThreadID].Muted
		if !hit {
			if hit, err = s.mutedByMarks(ctx, tx, userID, m); err != nil {
				return nil, err
			}
		}
		if !hit {
			continue
		}
		keys = append(keys, markKey(m))
		touched = append(touched, m.ThreadID)
		if m.InInbox {
			muted = append(muted, m)
		}
	}
	// Out of the inbox first: every state emitted below is the final one.
	if len(muted) > 0 {
		if err := s.applyToMessages(ctx, tx, userID, "", muted, provider.OpArchive, opParams{}); err != nil {
			return nil, err
		}
	}
	if len(keys) > 0 {
		on := true
		if _, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{{keys: uniq(keys), muted: &on}}); err != nil {
			return nil, err
		}
	}
	if len(touched) == 0 {
		return nil, nil
	}
	// The mark may have existed already (nothing emitted above): the muted
	// threads are announced here in any case, since the caller leaves them out.
	touched = uniq(touched)
	if _, err := s.touchThreads(ctx, tx, userID, touched, msgIDsOf(msgs, touched)); err != nil {
		return nil, err
	}
	return touched, nil
}

// msgIDsOf returns the ids of msgs that belong to one of the threads.
func msgIDsOf(msgs []*msgRow, threadIDs []string) []string {
	in := map[string]bool{}
	for _, t := range threadIDs {
		in[t] = true
	}
	var out []string
	for _, m := range msgs {
		if in[m.ThreadID] {
			out = append(out, m.ID)
		}
	}
	return out
}

func validCategory(c string) bool {
	return c == "people" || c == "notifications" || c == "newsletters"
}

func (s *Service) applyRuleCategories(ctx context.Context, userID string, outcomes map[string]mailapi.RuleOutcome) error {
	var ids []string
	for id, o := range outcomes {
		if validCategory(o.Category) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var threads []string
		for _, id := range ids {
			var tid string
			if err := tx.QueryRowContext(ctx, `UPDATE mail_messages SET category_override = ? WHERE id = ? AND user_id = ? RETURNING thread_id`,
				outcomes[id].Category, id, userID).Scan(&tid); err != nil {
				if isNoRows(err) {
					continue
				}
				return err
			}
			threads = append(threads, tid)
		}
		_, err := s.touchThreads(ctx, tx, userID, threads, ids)
		return err
	})
}

// inQuietHours reports whether t falls into the "HH:MM"–"HH:MM" window in
// the user's time zone loc (the Hub's when nil; windows may wrap midnight).
func inQuietHours(q quietHours, t time.Time, loc *time.Location) bool {
	if !q.Enabled {
		return false
	}
	parse := func(s string) (int, bool) {
		tt, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return 0, false
		}
		return tt.Hour()*60 + tt.Minute(), true
	}
	start, ok1 := parse(q.Start)
	end, ok2 := parse(q.End)
	if !ok1 || !ok2 || start == end {
		return false
	}
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	now := lt.Hour()*60 + lt.Minute()
	if start < end {
		return now >= start && now < end
	}
	return now >= start || now < end
}

// notifyDecision decides whether a new message should notify.
func notifyDecision(m *msgRow, t *threadRow, mbxNotify string, prefs userPrefs, c contactFlags, o mailapi.RuleOutcome, now time.Time) bool {
	// Mail from one of the user's own addresses is silent where it was sent
	// from, but not where it arrives: a message from one of their mailboxes
	// to another one is new mail in that inbox.
	if o.Notify == "never" || m.Seen || m.InSpam || m.InTrash || c.blocked || (m.Outgoing && !m.InInbox) || m.Draft {
		return false
	}
	if o.Notify == "always" {
		return true
	}
	if !m.InInbox || t == nil || t.Muted || t.Screened || t.SnoozedUntil != "" {
		return false
	}
	mode := mbxNotify
	if mode == "" || mode == "default" {
		mode = prefs.NotifyMode
	}
	switch mode {
	case "none":
		return false
	case "vip":
		if !c.vip {
			return false
		}
	}
	if inQuietHours(prefs.QuietHours, now, prefs.Location) && !c.vip {
		return false
	}
	return true
}

func (s *Service) notifyNewMail(ctx context.Context, userID string, msgIDs []string, outcomes map[string]mailapi.RuleOutcome) {
	q := s.d.Store.R
	msgs, err := s.loadMessagesByIDs(ctx, q, userID, msgIDs)
	if err != nil {
		s.log.Warn("load new mail", "err", err)
		return
	}
	prefs := s.prefs(ctx, userID)
	var senders, tids []string
	for _, m := range msgs {
		senders = append(senders, m.FromEmail)
		tids = append(tids, m.ThreadID)
	}
	contacts, err := s.contactFlagsFor(ctx, q, userID, senders)
	if err != nil {
		return
	}
	threads, err := s.loadThreads(ctx, q, userID, tids)
	if err != nil {
		return
	}
	mbxNotify, mbxEmail := map[string]string{}, map[string]string{}
	now := s.nowUTC()
	notified := map[string]bool{}
	keys := copyKeys(msgs)
	var out []*msgRow
	for _, m := range msgs {
		if _, ok := mbxNotify[m.MailboxID]; !ok {
			if mb, err := s.loadMailbox(ctx, q, userID, m.MailboxID); err == nil {
				mbxNotify[m.MailboxID], mbxEmail[m.MailboxID] = mb.Notify, mb.Email
			}
		}
		dk := keys[m.ID]
		if notified[dk] {
			continue // same message delivered to two mailboxes
		}
		// Another mail that reuses this Message-ID is news of its own.
		reused := false
		if m.MessageIDHeader != "" {
			earlier, err := s.loadMessagesLite(ctx, q, `m.user_id = ? AND m.message_id_header = ? AND m.n < ? LIMIT 20`,
				userID, m.MessageIDHeader, m.N)
			if err != nil {
				return
			}
			announced := false
			for _, e := range earlier {
				switch {
				case !sameMail(e, m):
					reused = true
				case e.InInbox:
					// Only an earlier copy in an inbox counts: the copy in
					// the sender's own Sent folder announced nothing.
					announced = true
				}
			}
			if announced {
				continue
			}
		}
		x := s.notifyExtras(ctx, q, userID, m, threads[m.ThreadID])
		if !notifyDecisionFull(m, threads[m.ThreadID], mbxNotify[m.MailboxID], prefs, contacts[m.FromEmail], outcomes[m.ID], now, x) {
			continue
		}
		if !reused && s.notifiedBefore(ctx, q, userID, m.MessageIDHeader) {
			continue // by an earlier step, before a restart, or a copy removed since
		}
		notified[dk] = true
		out = append(out, m)
	}
	// Recorded before the notifications go out: a stop in between loses one
	// rather than repeating it.
	var known []knownID
	for _, m := range out {
		if k := normMsgID(m.MessageIDHeader); k != "" {
			known = append(known, knownID{k, mbxEmail[m.MailboxID]})
		}
	}
	if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.rememberKnown(tx, userID, "notified", known) }); err != nil {
		s.log.Warn("record notified mail", "err", err)
	}
	// A burst (a mailbox coming back online, a big delivery) notifies the
	// first messages one by one and sums up the rest in one notification,
	// instead of flooding the phone or dropping them unannounced.
	single, rest := out, 0
	if len(out) > maxNotificationsPerBatch {
		single, rest = out[:maxNotificationsPerBatch-1], len(out)-(maxNotificationsPerBatch-1)
	}
	var badge *int
	if len(out) > 0 {
		badge = s.inboxBadge(ctx, userID)
	}
	for _, m := range single {
		s.Notify(ctx, core.Notification{
			ID: ids.New("ntf"), UserID: userID, Kind: core.NotifyMail, ThreadID: m.ThreadID, MessageID: m.ID,
			MessageIDHeader: m.MessageIDHeader, MailboxID: m.MailboxID, From: m.from(), Title: nameOrEmail(m.from()),
			Subject: m.Subject, Snippet: m.Snippet, At: now, Badge: badge, Sound: s.mailboxSound(ctx, q, userID, m.MailboxID),
		})
	}
	if rest > 0 {
		s.Notify(ctx, core.Notification{
			ID: ids.New("ntf"), UserID: userID, Kind: core.NotifyMail, Title: "New mail",
			Subject: fmt.Sprintf("%d more new messages", rest), At: now, Badge: badge, Count: rest,
		})
	}
}

// inboxBadge is the app icon number: the inbox's unread conversations (not
// snoozed, not in the Screener), as the apps count them. Nil when the Hub
// doesn't hold the whole inbox (watch mode keeps only recent mail, so the
// number would be too low; the app sets the badge itself when it opens).
func (s *Service) inboxBadge(ctx context.Context, userID string) *int {
	if s.client() || s.syncMode(ctx, userID) != modeFull {
		return nil
	}
	var n int
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT COALESCE(SUM(t.unread_count > 0), 0) FROM mail_threads t INDEXED BY mail_threads_counts
		WHERE t.user_id = ? AND t.in_inbox = 1 AND t.snoozed_until IS NULL AND t.screened = 0`, userID).Scan(&n); err != nil {
		s.log.Debug("inbox badge", "err", err)
		return nil
	}
	return &n
}

// Notify implements mailapi.Core.
func (s *Service) Notify(ctx context.Context, n core.Notification) {
	if s.d.Notifier == nil {
		return
	}
	if n.ID == "" {
		n.ID = ids.New("ntf")
	}
	if n.At.IsZero() {
		n.At = s.nowUTC()
	}
	s.d.Notifier.Notify(ctx, n)
}
