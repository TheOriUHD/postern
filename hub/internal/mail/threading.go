package mail

import (
	"context"
	"sort"
	"strings"

	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Threading
//
// A thread is identified through keys in mail_thread_keys:
//   - "p:<mailboxId>:<providerThreadId>" — provider threads (Gmail threadId,
//     Graph conversationId, JMAP threadId, X-GM-THRID) within one mailbox;
//   - "m:<message-id>" — the message's own Message-ID, its In-Reply-To and
//     References, across ALL of the user's mailboxes (cross-mailbox threads).
//
// A new message joins the thread any of its keys points to. When its keys
// point to several threads, those threads are merged (union). Keys are kept
// when a thread empties, so a message that reappears (IMAP move seen as
// delete + add) gets its old thread id back.

func normMsgID(id string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(id), "<>"))
}

func threadKeys(mailboxID string, m *msgRow) []string {
	var keys []string
	if m.ProviderThreadID != "" {
		keys = append(keys, "p:"+mailboxID+":"+m.ProviderThreadID)
	}
	add := func(id string) {
		if id = normMsgID(id); id != "" {
			keys = append(keys, "m:"+id)
		}
	}
	add(m.MessageIDHeader)
	add(m.InReplyTo)
	for _, r := range m.Refs {
		add(r)
	}
	return uniq(keys)
}

// assignThread picks (or creates) the thread for a new message and records
// its keys. mergedAway lists threads that were merged into the result.
func (s *Service) assignThread(ctx context.Context, tx *store.Tx, userID, mailboxID string, m *msgRow) (threadID string, mergedAway []string, err error) {
	keys := threadKeys(mailboxID, m)
	var found []string // thread ids in key priority order
	if len(keys) > 0 {
		byKey := map[string]string{}
		for _, ch := range chunks(keys, 400) {
			rows, err := tx.QueryContext(ctx, `SELECT key, thread_id FROM mail_thread_keys WHERE user_id = ? AND key IN (`+placeholders(len(ch))+`)`,
				append([]any{userID}, anyArgs(ch)...)...)
			if err != nil {
				return "", nil, err
			}
			for rows.Next() {
				var k, t string
				if err := rows.Scan(&k, &t); err != nil {
					rows.Close()
					return "", nil, err
				}
				byKey[k] = t
			}
			rows.Close()
		}
		for _, k := range keys {
			if t := byKey[k]; t != "" {
				found = append(found, t)
			}
		}
		found = uniq(found)
	}

	now := store.FormatTime(s.nowUTC())
	if len(found) == 0 {
		threadID = ids.New(ids.Thread)
		if _, err := tx.Exec(`INSERT INTO mail_threads(id, user_id, updated_at) VALUES (?, ?, ?)`, threadID, userID, now); err != nil {
			return "", nil, err
		}
	} else {
		existing, err := queryStrings(ctx, tx, `SELECT id FROM mail_threads WHERE id IN (`+placeholders(len(found))+`) AND +user_id = ?`,
			append(anyArgs(found), userID)...)
		if err != nil {
			return "", nil, err
		}
		exists := map[string]bool{}
		for _, id := range existing {
			exists[id] = true
		}
		var live []string
		for _, id := range found {
			if exists[id] {
				live = append(live, id)
			}
		}
		if len(live) == 0 {
			threadID = found[0]
			if _, err := tx.Exec(`INSERT INTO mail_threads(id, user_id, updated_at) VALUES (?, ?, ?)`, threadID, userID, now); err != nil {
				return "", nil, err
			}
		} else {
			threadID = live[0]
			if len(live) > 1 {
				mergedAway = live[1:]
				if err := s.mergeThreads(ctx, tx, userID, threadID, mergedAway); err != nil {
					return "", nil, err
				}
			}
		}
		// Keys of vanished threads are repointed below.
		var stale []string
		for _, id := range found {
			if !exists[id] && id != threadID {
				stale = append(stale, id)
			}
		}
		if len(stale) > 0 {
			if _, err := tx.Exec(`UPDATE mail_thread_keys SET thread_id = ? WHERE +user_id = ? AND thread_id IN (`+placeholders(len(stale))+`)`,
				append([]any{threadID, userID}, anyArgs(stale)...)...); err != nil {
				return "", nil, err
			}
		}
	}
	for _, k := range keys {
		if _, err := tx.Exec(`INSERT INTO mail_thread_keys(user_id, key, thread_id) VALUES (?, ?, ?)
			ON CONFLICT(user_id, key) DO UPDATE SET thread_id = excluded.thread_id`, userID, k, threadID); err != nil {
			return "", nil, err
		}
	}
	return threadID, mergedAway, nil
}

// mergeThreads moves every message and key of others into target. Thread
// state needs no merging: it is derived from the messages' marks.
func (s *Service) mergeThreads(ctx context.Context, tx *store.Tx, userID, target string, others []string) error {
	if len(others) == 0 {
		return nil
	}
	in := placeholders(len(others))
	args := append([]any{target, userID}, anyArgs(others)...)
	// "+user_id": the thread ids pick the index, the owner only filters.
	if _, err := tx.Exec(`UPDATE mail_messages SET thread_id = ? WHERE +user_id = ? AND thread_id IN (`+in+`)`, args...); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE mail_thread_keys SET thread_id = ? WHERE +user_id = ? AND thread_id IN (`+in+`)`, args...); err != nil {
		return err
	}
	// Keep the later of the bump times (snooze wake-ups, follow-ups).
	if _, err := tx.Exec(`UPDATE mail_threads SET bumped_at = (SELECT MAX(bumped_at) FROM mail_threads WHERE +user_id = ? AND id IN (`+
		placeholders(len(others)+1)+`)) WHERE id = ? AND +user_id = ?`, append(append([]any{userID, target}, anyArgs(others)...), target, userID)...); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM mail_threads WHERE +user_id = ? AND id IN (`+in+`)`, append([]any{userID}, anyArgs(others)...)...)
	return err
}

// ─── aggregates ───

// recomputed is the result of recomputeThreads.
type recomputed struct {
	// summaries of threads that still have messages (or drafts).
	summaries map[string]mailapi.ThreadSummary
	// emptied threads (deleted or kept dormant for their Hub-side state).
	emptied []string
	// rep maps every message id of the recomputed threads to its
	// representative (deduplicated) message; repRows holds the merged views.
	rep     map[string]string
	repRows map[string]*msgRow
	// changed holds the threads whose stored state differs from before.
	changed map[string]bool
	// aggs holds the stored view memberships that are not part of a summary.
	aggs map[string]threadAgg
}

type contactFlags struct {
	vip, blocked, known, allowImages bool
	notSpam                          bool
	screening                        string
}

func (s *Service) contactFlagsFor(ctx context.Context, q querier, userID string, emails []string) (map[string]contactFlags, error) {
	out := map[string]contactFlags{}
	for _, ch := range chunks(uniq(emails), 400) {
		rows, err := q.QueryContext(ctx, `SELECT ce.email, c.known FROM mail_contact_emails ce JOIN mail_contacts c ON c.id = ce.contact_id
			WHERE ce.user_id = ? AND ce.email IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var e string
			f := contactFlags{screening: "none"}
			if err := rows.Scan(&e, &f.known); err != nil {
				rows.Close()
				return nil, err
			}
			out[e] = f
		}
		rows.Close()
	}
	snd, err := s.loadSenders(ctx, q, userID, emails)
	if err != nil {
		return nil, err
	}
	for e, r := range snd {
		f, ok := out[e]
		if !ok {
			f = contactFlags{screening: "none"}
		}
		f.vip, f.blocked, f.allowImages, f.screening = r.VIP, r.Blocked, r.AllowImages, r.screening()
		out[e] = f
	}
	return out, nil
}

// dedupeKey groups copies of the same message (same Message-ID) delivered
// to several mailboxes or folders.
func dedupeKey(m *msgRow) string {
	if id := normMsgID(m.MessageIDHeader); id != "" {
		return "m:" + id
	}
	return "i:" + m.ID
}

// dedupe returns the representative merged views (sorted oldest first) and
// a map message id → representative id.
func dedupe(msgs []*msgRow) ([]*msgRow, map[string]string) {
	groups := map[string][]*msgRow{}
	var order []string
	for _, m := range msgs {
		k := dedupeKey(m)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], m)
	}
	rep := make(map[string]string, len(msgs))
	out := make([]*msgRow, 0, len(order))
	for _, k := range order {
		g := groups[k]
		best := g[0]
		score := func(m *msgRow) int {
			sc := 0
			if m.InInbox {
				sc += 4
			}
			if m.BodyState == "available" {
				sc += 2
			}
			if !m.Stale {
				sc++
			}
			return sc
		}
		for _, m := range g[1:] {
			if score(m) > score(best) || (score(m) == score(best) && m.N < best.N) {
				best = m
			}
		}
		v := *best
		v.FolderIDs = append([]string(nil), best.FolderIDs...)
		v.TagIDs = append([]string(nil), best.TagIDs...)
		v.CopyMailboxes = nil
		for _, m := range g {
			rep[m.ID] = best.ID
			v.CopyMailboxes = append(v.CopyMailboxes, m.MailboxID)
			if m == best {
				continue
			}
			v.FolderIDs = append(v.FolderIDs, m.FolderIDs...)
			v.TagIDs = append(v.TagIDs, m.TagIDs...)
			v.Seen = v.Seen && m.Seen
			v.Flagged = v.Flagged || m.Flagged
			v.Answered = v.Answered || m.Answered
			v.InInbox = v.InInbox || m.InInbox
			v.InSent = v.InSent || m.InSent
			v.InArchive = v.InArchive || m.InArchive
			v.InTrash = v.InTrash || m.InTrash
			v.InSpam = v.InSpam || m.InSpam
			v.HasAttachments = v.HasAttachments || m.HasAttachments
		}
		v.FolderIDs = sortedUniq(v.FolderIDs)
		v.TagIDs = sortedUniq(v.TagIDs)
		v.CopyMailboxes = sortedUniq(v.CopyMailboxes)
		out = append(out, &v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ReceivedAt != out[j].ReceivedAt {
			return out[i].ReceivedAt < out[j].ReceivedAt
		}
		return out[i].N < out[j].N
	})
	return out, rep
}

// recomputeThreads recomputes the aggregates of the given threads from their
// messages inside tx. A thread whose aggregate comes out as stored is not
// written (res.changed says which ones were).
func (s *Service) recomputeThreads(ctx context.Context, tx *store.Tx, userID string, threadIDs []string, screenerOn bool) (*recomputed, error) {
	res := &recomputed{summaries: map[string]mailapi.ThreadSummary{}, rep: map[string]string{}, repRows: map[string]*msgRow{},
		changed: map[string]bool{}, aggs: map[string]threadAgg{}}
	threadIDs = uniq(threadIDs)
	now := store.FormatTime(s.nowUTC())
	for _, ch := range chunks(threadIDs, 200) {
		msgs, err := s.threadMessageRows(ctx, tx, userID, ch)
		if err != nil {
			return nil, err
		}
		byThread := map[string][]*msgRow{}
		var senders []string
		for _, m := range msgs {
			byThread[m.ThreadID] = append(byThread[m.ThreadID], m)
			if !m.Outgoing && m.FromEmail != "" {
				senders = append(senders, m.FromEmail)
			}
		}
		contacts, err := s.contactFlagsFor(ctx, tx, userID, senders)
		if err != nil {
			return nil, err
		}
		marks, err := s.loadMarks(ctx, tx, userID, markKeysOf(msgs))
		if err != nil {
			return nil, err
		}
		states, err := s.loadThreads(ctx, tx, userID, ch)
		if err != nil {
			return nil, err
		}
		for _, tid := range ch {
			st := states[tid]
			if st == nil {
				continue
			}
			ms := byThread[tid]
			if len(ms) == 0 {
				// Thread state lives in the messages' marks: nothing to keep.
				res.emptied = append(res.emptied, tid)
				res.changed[tid] = true
				if _, err := tx.Exec(`DELETE FROM mail_threads WHERE id = ?`, tid); err != nil {
					return nil, err
				}
				continue
			}
			reps, repOf := dedupe(ms)
			for k, v := range repOf {
				res.rep[k] = v
			}
			for _, r := range reps {
				res.repRows[r.ID] = r
			}
			sum, agg := s.aggregate(st, reps, contacts, aggregateMarks(ms, marks), screenerOn)
			sum.SortKey = sum.LastMessageAt
			if b := st.BumpedAt; b > sum.SortKey {
				sum.SortKey = b
			}
			res.summaries[tid], res.aggs[tid] = sum, agg
			if agg == st.agg() && jsonString(sum) == jsonString(st.ThreadSummary) {
				continue
			}
			res.changed[tid] = true
			if _, err := tx.Exec(`UPDATE mail_threads SET subject = ?, snippet = ?, participants = ?, last_from = ?,
				message_count = ?, unread_count = ?, draft_count = ?, last_message_at = ?, sort_key = ?, mailbox_ids = ?,
				folder_ids = ?, tag_ids = ?, flagged = ?, has_attachments = ?, in_inbox = ?, in_sent = ?, in_trash = ?,
				in_spam = ?, in_archive = ?, in_all = ?, category = ?, is_vip = ?, screened = ?, pinned = ?, muted = ?,
				notify_replies = ?, snoozed_until = ?, follow_up_at = ?, follow_up_set_at = ?, flag_color = ?, flag_due_at = ?, thread_color = ?, risk = ?, size = ?, sort_subject = ?,
				sent_at = ?, sent_message_id = ?, sent_snippet = ?, sent_to = ?,
				updated_at = ? WHERE id = ?`,
				sum.Subject, sum.Snippet, jsonString(sum.Participants), jsonString(sum.LastFrom), sum.MessageCount,
				sum.UnreadCount, sum.DraftCount, sum.LastMessageAt, sum.SortKey, jsonString(sum.MailboxIDs),
				jsonString(sum.FolderIDs), jsonString(sum.TagIDs), b2i(sum.Flagged), b2i(sum.HasAttachments),
				b2i(sum.InInbox), b2i(agg.sent), b2i(agg.trash), b2i(agg.spam), b2i(agg.archive), b2i(agg.all),
				sum.Category, b2i(sum.IsVIP), b2i(sum.Screened), b2i(sum.Pinned), b2i(sum.Muted), b2i(sum.NotifyReplies), nullStr(sum.SnoozedUntil),
				nullStr(sum.FollowUpAt), nullStr(agg.followSetAt), nullInt(sum.FlagColor), nullStr(sum.FlagDueAt), nullInt(sum.Color), sum.Risk, sum.Size, subjectSortKey(sum.Subject),
				sum.SentAt, sum.SentMessageID, sum.SentSnippet, sentToColumn(sum.SentTo), now, tid); err != nil {
				return nil, err
			}
		}
	}
	return res, nil
}

// sentTo is who a sent message went to, for ThreadSummary.sentTo.
func sentTo(lists ...[]mailapi.Address) []mailapi.Address {
	for _, l := range lists {
		if len(l) > 0 {
			return l[:min(len(l), 5)]
		}
	}
	return nil
}

func sentToColumn(l []mailapi.Address) string {
	if len(l) == 0 {
		return ""
	}
	return jsonString(l)
}

type threadAgg struct {
	sent, trash, spam, archive, all bool
	followSetAt                     string
}

// agg returns the stored aggregate that is not part of the summary.
func (t *threadRow) agg() threadAgg {
	return threadAgg{sent: t.InSent, trash: t.InTrash, spam: t.InSpam, archive: t.InArchive, all: t.InAll, followSetAt: t.FollowUpSetAt}
}

// aggregate computes the thread summary from deduplicated messages.
func (s *Service) aggregate(st *threadRow, reps []*msgRow, contacts map[string]contactFlags, marks markAgg, screenerOn bool) (mailapi.ThreadSummary, threadAgg) {
	sum := st.ThreadSummary
	var agg threadAgg
	sum.Pinned, sum.Muted, sum.SnoozedUntil, sum.FollowUpAt = marks.pinned, marks.muted, marks.snoozed, marks.follow
	sum.NotifyReplies, sum.Color, sum.Risk = marks.notifyReplies, marks.color, marks.risk
	agg.followSetAt = marks.setAt
	var mailboxes, folders, tags []string
	sum.MessageCount, sum.UnreadCount, sum.DraftCount = 0, 0, 0
	sum.Flagged, sum.HasAttachments, sum.InInbox, sum.IsVIP, sum.Screened = false, false, false, false, false
	sum.FlagColor, sum.FlagDueAt, sum.Size = nil, "", 0
	var kwColor *int
	sum.Participants = []mailapi.Address{}
	seenSender := map[string]bool{}
	var latest, latestAny, latestInbound, latestSent *msgRow
	var firstSubject string
	hasOutgoing := false
	for _, m := range reps {
		// Union over every copy (a message delivered to two mailboxes counts for both).
		mailboxes = append(append(mailboxes, m.MailboxID), m.CopyMailboxes...)
		folders = append(folders, m.FolderIDs...)
		tags = append(tags, m.TagIDs...)
		if m.Flagged {
			sum.Flagged = true
			if c, ok := keywordFlagColor(m.Keywords); ok && kwColor == nil {
				kwColor = &c
			}
		}
		if !m.Draft {
			sum.Size += m.Size
		}
		if m.HasAttachments {
			sum.HasAttachments = true
		}
		if m.InInbox {
			sum.InInbox = true
		}
		agg.sent = agg.sent || m.InSent
		agg.trash = agg.trash || m.InTrash
		agg.spam = agg.spam || m.InSpam
		agg.archive = agg.archive || m.InArchive
		if !m.InTrash && !m.InSpam {
			agg.all = true
		}
		latestAny = m
		if m.Draft {
			sum.DraftCount++
			continue
		}
		sum.MessageCount++
		if !m.Seen {
			sum.UnreadCount++
		}
		if firstSubject == "" && m.Subject != "" {
			firstSubject = m.Subject
		}
		latest = m
		if m.InSent {
			latestSent = m
		}
		if m.Outgoing {
			hasOutgoing = true
		} else {
			latestInbound = m
		}
		if e := m.FromEmail; e != "" && !seenSender[e] && len(sum.Participants) < 5 {
			seenSender[e] = true
			sum.Participants = append(sum.Participants, m.from())
		}
		if c, ok := contacts[m.FromEmail]; ok && c.vip && !m.Outgoing {
			sum.IsVIP = true
		}
	}
	if latest == nil {
		latest = latestAny
	}
	if firstSubject == "" {
		firstSubject = latest.Subject
	}
	if sum.Flagged {
		switch {
		case kwColor != nil:
			sum.FlagColor = kwColor
		case marks.flagColor != nil:
			sum.FlagColor = marks.flagColor
		}
		sum.FlagDueAt = marks.flagDue
	}
	sum.Subject = firstSubject
	sum.Snippet = latest.Snippet
	sum.LastFrom = latest.from()
	sum.LastMessageAt = latest.ReceivedAt
	sum.SentAt, sum.SentMessageID, sum.SentSnippet, sum.SentTo = "", "", "", nil
	if latestSent != nil {
		sum.SentAt, sum.SentMessageID, sum.SentSnippet = latestSent.ReceivedAt, latestSent.ID, latestSent.Snippet
		sum.SentTo = sentTo(latestSent.To, latestSent.Cc, latestSent.Bcc)
	} else if agg.sent {
		sum.SentAt = sum.LastMessageAt
	}
	sum.MailboxIDs = sortedUniq(mailboxes)
	sum.FolderIDs = sortedUniq(folders)
	sum.TagIDs = sortedUniq(tags)
	sum.Category = "people"
	if latestInbound != nil {
		sum.Category = latestInbound.effectiveCategory()
		// Held in the Screener: a message is marked screened, nobody answered
		// and no decision released the sender since.
		if screenerOn && marks.screened && !hasOutgoing {
			if c := contacts[latestInbound.FromEmail]; c.screening != "allowed" && c.screening != "blocked" && !c.vip {
				sum.Screened = true
			}
		}
	}
	return sum, agg
}

// emitRecomputed appends thread upserts/deletes and message upserts for
// changed messages (representatives only), plus a counts invalidation. Every
// recomputed thread is emitted, changed or not: a command confirms the state
// of the threads it was sent for.
func (s *Service) emitRecomputed(ctx context.Context, tx *store.Tx, userID string, res *recomputed, changedMsgs []string) error {
	return s.emitThreadsOf(ctx, tx, userID, res, changedMsgs, false)
}

// emitRecomputedChanged is emitRecomputed for state that was merely observed
// again (a sync pass, a stored body): only threads whose state really changed
// are emitted, and nothing at all when nothing changed. Clients treat every
// thread change as a reason to refetch counts and undecidable lists.
func (s *Service) emitRecomputedChanged(ctx context.Context, tx *store.Tx, userID string, res *recomputed, changedMsgs []string) error {
	return s.emitThreadsOf(ctx, tx, userID, res, changedMsgs, true)
}

func (s *Service) emitThreadsOf(ctx context.Context, tx *store.Tx, userID string, res *recomputed, changedMsgs []string, changedOnly bool) error {
	emitted := 0 // thread changes (what counts depend on)
	for _, id := range res.emptied {
		if err := s.d.Changes.Delete(tx, userID, entThread, id); err != nil {
			return err
		}
		emitted++
	}
	tids := make([]string, 0, len(res.summaries))
	for id := range res.summaries {
		if changedOnly && !res.changed[id] {
			continue
		}
		tids = append(tids, id)
	}
	sort.Strings(tids)
	for _, id := range tids {
		if err := s.d.Changes.Upsert(tx, userID, entThread, id, res.summaries[id]); err != nil {
			return err
		}
		emitted++
	}
	var reps []string
	for _, mid := range uniq(changedMsgs) {
		if r := res.rep[mid]; r != "" {
			reps = append(reps, r)
		}
	}
	reps = uniq(reps)
	if len(reps) > 0 {
		atts, err := s.loadAttachments(ctx, tx, reps)
		if err != nil {
			return err
		}
		var rows []*msgRow
		for _, r := range reps {
			if row := res.repRows[r]; row != nil {
				rows = append(rows, row)
			}
		}
		if err := s.addMarks(ctx, tx, userID, rows); err != nil {
			return err
		}
		var list []mailapi.Message
		for _, row := range rows {
			list = append(list, row.api(atts[row.ID]))
		}
		if err := s.decorateReactions(ctx, tx, userID, list); err != nil {
			return err
		}
		if err := s.addOutlookReactions(ctx, tx, list); err != nil {
			return err
		}
		for _, m := range list {
			if err := s.d.Changes.Upsert(tx, userID, entMessage, m.ID, m); err != nil {
				return err
			}
		}
	}
	if changedOnly && emitted == 0 {
		return nil // no thread changed: no count did
	}
	return s.d.Changes.Upsert(tx, userID, entInvalidate, "counts", map[string]any{})
}

// touchThreads recomputes threads and emits their changes (live updates).
func (s *Service) touchThreads(ctx context.Context, tx *store.Tx, userID string, threadIDs, changedMsgs []string) (*recomputed, error) {
	res, err := s.recomputeThreads(ctx, tx, userID, threadIDs, s.prefs(ctx, userID).Screener)
	if err != nil {
		return nil, err
	}
	return res, s.emitRecomputed(ctx, tx, userID, res, changedMsgs)
}

// threadsOf returns the thread ids of the given messages.
func (s *Service) threadsOf(msgs []*msgRow) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.ThreadID)
	}
	return uniq(out)
}
