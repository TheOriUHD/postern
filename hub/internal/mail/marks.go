package mail

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/store"
)

// Marks (docs/dev/DIRECT-MODE.md §5) are the per-message state the Hub owns:
// pin, mute, snooze, follow-up and screener, keyed by the normalized
// Message-ID header so every engine (with its own thread IDs) agrees. A
// thread is pinned/muted/screened if ANY of its messages is; snoozedUntil and
// followUpAt are the max over its messages. The mail_threads columns are a
// cache of that aggregate (recomputeThreads).

const entMark = "mark"

type markRow struct {
	Key                                     string
	Pinned, Muted, Screened                 bool
	NotifyReplies                           bool
	SnoozedUntil, FollowUpAt, FollowUpSetAt string
	// FlagColor (0–6) and FlagDueAt of a flagged message; nil / "" = none.
	FlagColor *int
	FlagDueAt string
	// Color (0–6) tints the conversation in the list; nil = none.
	Color *int
	// ReceiptState is the answer to a read-receipt request ("sent", "declined");
	// NudgeDismissed hides the "no reply yet" suggestion of the conversation this message ends.
	ReceiptState   string
	NudgeDismissed bool
	AICheck        *mailapi.AICheck
	MarkedSafe     bool
	UpdatedAt      string
}

func (m *markRow) empty() bool {
	return !m.Pinned && !m.Muted && !m.Screened && !m.NotifyReplies && m.SnoozedUntil == "" && m.FollowUpAt == "" &&
		m.FlagColor == nil && m.FlagDueAt == "" && m.Color == nil &&
		m.ReceiptState == "" && !m.NudgeDismissed && m.AICheck == nil && !m.MarkedSafe
}

func (m *markRow) same(o *markRow) bool {
	return m.Pinned == o.Pinned && m.Muted == o.Muted && m.Screened == o.Screened && m.NotifyReplies == o.NotifyReplies &&
		m.SnoozedUntil == o.SnoozedUntil &&
		m.FollowUpAt == o.FollowUpAt && m.FollowUpSetAt == o.FollowUpSetAt && m.FlagDueAt == o.FlagDueAt &&
		m.ReceiptState == o.ReceiptState && m.NudgeDismissed == o.NudgeDismissed &&
		m.MarkedSafe == o.MarkedSafe && sameAICheck(m.AICheck, o.AICheck) &&
		sameInt(m.FlagColor, o.FlagColor) && sameInt(m.Color, o.Color)
}

func sameAICheck(a, b *mailapi.AICheck) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// validAICheck cleans an AI answer from the Hub or a device; nil when it says nothing.
func validAICheck(c *mailapi.AICheck) *mailapi.AICheck {
	if c == nil || c.Verdict != "legit" && c.Verdict != phish.RiskSuspicious && c.Verdict != phish.RiskDangerous {
		return nil
	}
	out := *c
	out.Score = min(max(out.Score, 0), 100)
	if r := []rune(strings.TrimSpace(out.Reason)); len(r) > 400 {
		out.Reason = string(r[:400]) + "…"
	}
	out.CheckedAt = normTime(out.CheckedAt)
	return &out
}

func aiCheckColumn(c *mailapi.AICheck) string {
	if c == nil {
		return ""
	}
	return jsonString(c)
}

func parseAICheck(s string) *mailapi.AICheck {
	if s == "" {
		return nil
	}
	return validAICheck(parseJSON[*mailapi.AICheck](s))
}

func sameInt(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (m *markRow) api() mailapi.Mark {
	return mailapi.Mark{ID: MarkID(m.Key), MessageIDHeader: m.Key, Pinned: m.Pinned, Muted: m.Muted, Screened: m.Screened,
		NotifyReplies: m.NotifyReplies,
		SnoozedUntil:  m.SnoozedUntil, FollowUpAt: m.FollowUpAt, FollowUpSetAt: m.FollowUpSetAt, UpdatedAt: m.UpdatedAt,
		FlagColor: m.FlagColor, FlagDueAt: m.FlagDueAt, Color: m.Color, ReceiptState: m.ReceiptState, NudgeDismissed: m.NudgeDismissed,
		AICheck: m.AICheck, MarkedSafe: m.MarkedSafe}
}

func markFromAPI(mk mailapi.Mark) *markRow {
	r := &markRow{Key: normMsgID(mk.MessageIDHeader), Pinned: mk.Pinned, Muted: mk.Muted, Screened: mk.Screened,
		NotifyReplies: mk.NotifyReplies,
		SnoozedUntil:  normTime(mk.SnoozedUntil), FollowUpAt: normTime(mk.FollowUpAt), FollowUpSetAt: normTime(mk.FollowUpSetAt),
		UpdatedAt: mk.UpdatedAt, FlagDueAt: normTime(mk.FlagDueAt),
		ReceiptState: validReceiptState(mk.ReceiptState), NudgeDismissed: mk.NudgeDismissed,
		AICheck: validAICheck(mk.AICheck), MarkedSafe: mk.MarkedSafe}
	if mk.FlagColor != nil && *mk.FlagColor >= 0 && *mk.FlagColor <= 6 {
		c := *mk.FlagColor
		r.FlagColor = &c
	}
	if mk.Color != nil && *mk.Color >= 0 && *mk.Color <= 6 {
		c := *mk.Color
		r.Color = &c
	}
	if r.FollowUpAt == "" {
		r.FollowUpSetAt = ""
	}
	return r
}

// validReceiptState keeps "sent" and "declined"; anything else is "no answer".
func validReceiptState(v string) string {
	if v == "sent" || v == "declined" {
		return v
	}
	return ""
}

// normTime reformats a timestamp with store.TimeLayout ("" when invalid).
func normTime(v string) string {
	if v == "" {
		return ""
	}
	t, err := store.ParseTime(v)
	if err != nil || t.IsZero() {
		return ""
	}
	return store.FormatTime(t)
}

const markCols = `message_id_header, pinned, muted, screened, snoozed_until, follow_up_at, follow_up_set_at, updated_at, notify_replies, flag_color, flag_due_at, receipt_state, nudge_dismissed, thread_color, ai_check, marked_safe`

func scanMark(sc scanner) (*markRow, error) {
	var m markRow
	var snoozed, follow, followSet, flagDue sql.NullString
	var flagColor, color sql.NullInt64
	var aiCheck string
	if err := sc.Scan(&m.Key, &m.Pinned, &m.Muted, &m.Screened, &snoozed, &follow, &followSet, &m.UpdatedAt, &m.NotifyReplies,
		&flagColor, &flagDue, &m.ReceiptState, &m.NudgeDismissed, &color, &aiCheck, &m.MarkedSafe); err != nil {
		return nil, err
	}
	if flagColor.Valid {
		c := int(flagColor.Int64)
		m.FlagColor = &c
	}
	if color.Valid {
		c := int(color.Int64)
		m.Color = &c
	}
	m.FlagDueAt, m.AICheck = strOrEmpty(flagDue), parseAICheck(aiCheck)
	m.SnoozedUntil, m.FollowUpAt, m.FollowUpSetAt = strOrEmpty(snoozed), strOrEmpty(follow), strOrEmpty(followSet)
	return &m, nil
}

func (s *Service) queryMarks(ctx context.Context, q querier, where string, args ...any) ([]*markRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+markCols+` FROM mail_marks WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*markRow
	for rows.Next() {
		m, err := scanMark(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// loadMarks returns the marks of the given keys (missing keys have no state).
func (s *Service) loadMarks(ctx context.Context, q querier, userID string, keys []string) (map[string]*markRow, error) {
	out := map[string]*markRow{}
	for _, ch := range chunks(uniq(keys), 400) {
		ms, err := s.queryMarks(ctx, q, `user_id = ? AND message_id_header IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			out[m.Key] = m
		}
	}
	return out, nil
}

func (s *Service) listMarks(ctx context.Context, q querier, userID string) ([]mailapi.Mark, error) {
	ms, err := s.queryMarks(ctx, q, `user_id = ? ORDER BY message_id_header`, userID)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.Mark, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.api())
	}
	return out, nil
}

// writeMark stores m (deleting the row when no state is left), emits the
// change and (Hub mode) schedules its timers after commit.
func (s *Service) writeMark(ctx context.Context, tx *store.Tx, userID string, m *markRow) error {
	if m.Key == "" {
		return nil
	}
	if m.UpdatedAt == "" {
		m.UpdatedAt = store.FormatTime(s.nowUTC())
	}
	if m.FollowUpAt == "" {
		m.FollowUpSetAt = ""
	}
	if m.empty() {
		res, err := tx.Exec(`DELETE FROM mail_marks WHERE user_id = ? AND message_id_header = ?`, userID, m.Key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return s.d.Changes.Delete(tx, userID, entMark, MarkID(m.Key))
		}
		return nil
	}
	if _, err := tx.Exec(`INSERT INTO mail_marks(user_id, message_id_header, id, pinned, muted, screened, snoozed_until, follow_up_at,
		follow_up_set_at, updated_at, notify_replies, flag_color, flag_due_at, receipt_state, nudge_dismissed, thread_color, ai_check, marked_safe) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, message_id_header) DO UPDATE SET pinned = excluded.pinned, muted = excluded.muted,
		screened = excluded.screened, snoozed_until = excluded.snoozed_until, follow_up_at = excluded.follow_up_at,
		follow_up_set_at = excluded.follow_up_set_at, updated_at = excluded.updated_at, notify_replies = excluded.notify_replies,
		flag_color = excluded.flag_color, flag_due_at = excluded.flag_due_at,
		receipt_state = excluded.receipt_state, nudge_dismissed = excluded.nudge_dismissed,
		thread_color = excluded.thread_color, ai_check = excluded.ai_check, marked_safe = excluded.marked_safe`,
		userID, m.Key, MarkID(m.Key), b2i(m.Pinned), b2i(m.Muted), b2i(m.Screened), nullStr(m.SnoozedUntil),
		nullStr(m.FollowUpAt), nullStr(m.FollowUpSetAt), m.UpdatedAt, b2i(m.NotifyReplies), nullInt(m.FlagColor), nullStr(m.FlagDueAt),
		m.ReceiptState, b2i(m.NudgeDismissed), nullInt(m.Color), aiCheckColumn(m.AICheck), b2i(m.MarkedSafe)); err != nil {
		return err
	}
	if !s.client() {
		snoozed, follow := m.SnoozedUntil, m.FollowUpAt
		tx.OnCommit(func() { s.scheduleMark(userID, snoozed, follow) })
	}
	return s.d.Changes.Upsert(tx, userID, entMark, MarkID(m.Key), m.api())
}

func (s *Service) scheduleMark(userID, snoozed, follow string) {
	if t, err := store.ParseTime(snoozed); err == nil && !t.IsZero() {
		s.sched.set(timerItem{kind: timerSnooze, userID: userID, at: t})
	}
	if t, err := store.ParseTime(follow); err == nil && !t.IsZero() {
		s.sched.set(timerItem{kind: timerFollowUp, userID: userID, at: t})
	}
}

// markUpdate is a validated mailapi.MarkUpdate.
type markUpdate struct {
	keys                    []string
	pinned, muted, screened *bool
	notifyReplies           *bool
	snoozed, follow         *string // "" clears
	// flagColor: nil = unchanged, -1 clears; flagDue: nil = unchanged, "" clears.
	flagColor *int
	flagDue   *string
	color     *int // nil = unchanged, -1 clears
	// receipt ("", "sent", "declined") and nudgeDismissed: nil = unchanged.
	receipt        *string
	nudgeDismissed *bool
	aiCheck        mailapi.OptAICheck
	markedSafe     *bool
}

func validateMarkUpdate(u mailapi.MarkUpdate) (markUpdate, error) {
	out := markUpdate{pinned: u.Pinned, muted: u.Muted, screened: u.Screened, notifyReplies: u.NotifyReplies,
		nudgeDismissed: u.NudgeDismissed, markedSafe: u.MarkedSafe}
	if u.AICheck.Set {
		out.aiCheck = mailapi.OptAICheck{Set: true, V: validAICheck(u.AICheck.V)}
	}
	if u.ReceiptState != nil {
		v := *u.ReceiptState
		if v != "" && validReceiptState(v) == "" {
			return out, badCmd("Invalid receiptState")
		}
		out.receipt = &v
	}
	for _, h := range u.MessageIDHeaders {
		if k := normMsgID(h); k != "" {
			if len(k) > 998 {
				return out, badCmd("messageIdHeaders contains an invalid value")
			}
			out.keys = append(out.keys, k)
		}
	}
	if u.FlagColor.Set {
		c := -1
		if u.FlagColor.V != nil {
			if *u.FlagColor.V < 0 || *u.FlagColor.V > 6 {
				return out, badCmd("Invalid flagColor")
			}
			c = *u.FlagColor.V
		}
		out.flagColor = &c
	}
	if u.Color.Set {
		c := -1
		if u.Color.V != nil {
			if *u.Color.V < 0 || *u.Color.V > 6 {
				return out, badCmd("Invalid color")
			}
			c = *u.Color.V
		}
		out.color = &c
	}
	if u.FlagDueAt.Set {
		v := ""
		if u.FlagDueAt.V != nil && *u.FlagDueAt.V != "" {
			t, err := store.ParseTime(*u.FlagDueAt.V)
			if err != nil || t.IsZero() {
				return out, badCmd("Invalid flagDueAt")
			}
			v = store.FormatTime(t)
		}
		out.flagDue = &v
	}
	out.keys = uniq(out.keys)
	if len(out.keys) == 0 {
		return out, badCmd("messageIdHeaders is required")
	}
	if len(out.keys) > 5000 {
		return out, badCmd("Too many messageIdHeaders (max 5000)")
	}
	for _, p := range []struct {
		in   *string
		out  **string
		name string
	}{{u.SnoozedUntil, &out.snoozed, "snoozedUntil"}, {u.FollowUpAt, &out.follow, "followUpAt"}} {
		if p.in == nil {
			continue
		}
		v := ""
		if *p.in != "" {
			t, err := store.ParseTime(*p.in)
			if err != nil || t.IsZero() {
				return out, badCmd("Invalid " + p.name)
			}
			v = store.FormatTime(t)
		}
		*p.out = &v
	}
	return out, nil
}

// applyMarkUpdates applies validated updates inside tx: writes and emits the
// marks, then recomputes and emits every local thread they belong to.
// It returns the resulting marks (an empty mark for ones without state).
func (s *Service) applyMarkUpdates(ctx context.Context, tx *store.Tx, userID string, updates []markUpdate) ([]mailapi.Mark, error) {
	now := store.FormatTime(s.nowUTC())
	var touched []string
	result := map[string]*markRow{}
	var order []string
	for _, u := range updates {
		existing, err := s.loadMarks(ctx, tx, userID, u.keys)
		if err != nil {
			return nil, err
		}
		for _, k := range u.keys {
			m := existing[k]
			if m == nil {
				m = &markRow{Key: k}
			}
			before := *m
			if u.pinned != nil {
				m.Pinned = *u.pinned
			}
			if u.muted != nil {
				m.Muted = *u.muted
			}
			if u.screened != nil {
				m.Screened = *u.screened
			}
			if u.notifyReplies != nil {
				m.NotifyReplies = *u.notifyReplies
			}
			if u.snoozed != nil {
				m.SnoozedUntil = *u.snoozed
			}
			if u.flagColor != nil {
				m.FlagColor = nil
				if *u.flagColor >= 0 {
					c := *u.flagColor
					m.FlagColor = &c
				}
			}
			if u.color != nil {
				m.Color = nil
				if *u.color >= 0 {
					c := *u.color
					m.Color = &c
				}
			}
			if u.flagDue != nil {
				m.FlagDueAt = *u.flagDue
			}
			if u.receipt != nil {
				m.ReceiptState = *u.receipt
			}
			if u.nudgeDismissed != nil {
				m.NudgeDismissed = *u.nudgeDismissed
			}
			if u.aiCheck.Set {
				m.AICheck = u.aiCheck.V
			}
			if u.markedSafe != nil {
				m.MarkedSafe = *u.markedSafe
			}
			if u.follow != nil {
				m.FollowUpAt = *u.follow
				m.FollowUpSetAt = ""
				if m.FollowUpAt != "" {
					m.FollowUpSetAt = now
				}
			}
			if _, ok := result[k]; !ok {
				order = append(order, k)
			}
			result[k] = m
			if m.same(&before) {
				if m.UpdatedAt == "" {
					m.UpdatedAt = now
				}
				continue
			}
			m.UpdatedAt = now
			if err := s.writeMark(ctx, tx, userID, m); err != nil {
				return nil, err
			}
			touched = append(touched, k)
		}
	}
	if err := s.touchMarkThreads(ctx, tx, userID, touched); err != nil {
		return nil, err
	}
	out := make([]mailapi.Mark, 0, len(order))
	for _, k := range order {
		out = append(out, result[k].api())
	}
	return out, nil
}

// putMarkUpdate applies one mark update the way a command would: in Hub mode
// directly; on a device engine the Hub is written first (so the answer syncs
// to every device) and its answer mirrored, or the update is applied locally
// when the Hub is away (the engine replays it later).
func (s *Service) putMarkUpdate(ctx context.Context, userID string, u markUpdate) error {
	if !s.client() {
		return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{u})
			return err
		})
	}
	marks, err := s.opts.Control.PutMarks(ctx, []mailapi.MarkUpdate{u.api()})
	queued := errors.Is(err, mailapi.ErrQueued)
	if err != nil && !queued {
		return hubError(err)
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if queued {
			_, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{u})
			return err
		}
		var keys []string
		for _, mk := range marks {
			m := markFromAPI(mk)
			changed, err := s.replaceMark(ctx, tx, userID, m)
			if err != nil {
				return err
			}
			if changed {
				keys = append(keys, m.Key)
			}
		}
		return s.touchMarkThreads(ctx, tx, userID, keys)
	})
}

// RecordReceiptAnswer stores the answer to a message's read-receipt request
// ("sent" or "declined"; "" takes it back) on the message's mark, so it syncs
// to the user's other devices.
func (s *Service) RecordReceiptAnswer(ctx context.Context, userID, messageID, state string) error {
	msgs, err := s.loadMessagesLite(ctx, s.d.Store.R, `m.id = ? AND +m.user_id = ?`, messageID, userID)
	if err != nil {
		return err
	}
	if len(msgs) == 0 {
		return mailapi.ErrNotFound
	}
	u := markUpdate{keys: []string{markKey(msgs[0])}, receipt: &state}
	return s.putMarkUpdate(ctx, userID, u)
}

// replaceMark stores a mark exactly as given (mirrored from the Hub or the
// Hub's answer to PutMarks). It reports whether anything changed.
func (s *Service) replaceMark(ctx context.Context, tx *store.Tx, userID string, m *markRow) (bool, error) {
	if m.Key == "" {
		return false, nil
	}
	cur, err := s.loadMarks(ctx, tx, userID, []string{m.Key})
	if err != nil {
		return false, err
	}
	if c := cur[m.Key]; c != nil && c.same(m) || cur[m.Key] == nil && m.empty() {
		return false, nil
	}
	return true, s.writeMark(ctx, tx, userID, m)
}

// threadsWithMarkKeys returns the local threads containing messages with the given mark keys.
func (s *Service) threadsWithMarkKeys(ctx context.Context, q querier, userID string, keys []string) ([]string, error) {
	var out []string
	for _, ch := range chunks(uniq(keys), 400) {
		tids, err := queryStrings(ctx, q, `SELECT DISTINCT thread_id FROM mail_messages WHERE user_id = ? AND mark_key IN (`+
			placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, tids...)
	}
	return uniq(out), nil
}

// touchMarkThreads recomputes and emits the local threads of changed marks.
func (s *Service) touchMarkThreads(ctx context.Context, tx *store.Tx, userID string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tids, err := s.threadsWithMarkKeys(ctx, tx, userID, keys)
	if err != nil || len(tids) == 0 {
		return err
	}
	risky, err := s.riskyMessages(ctx, tx, userID, keys)
	if err != nil {
		return err
	}
	_, err = s.touchThreads(ctx, tx, userID, tids, risky)
	return err
}

// riskyMessages returns the messages of changed marks whose warnings depend
// on the mark (an AI answer, "This is safe" set or taken back): clients that
// have them open must learn the new state, not only the conversation's.
func (s *Service) riskyMessages(ctx context.Context, q querier, userID string, keys []string) ([]string, error) {
	keys = uniq(keys)
	if len(keys) > 400 {
		return nil, nil // a first sync: nothing is open yet
	}
	msgs, err := s.loadMessagesLite(ctx, q, `m.user_id = ? AND m.mark_key IN (`+placeholders(len(keys))+`) AND m.deleting = 0`,
		append([]any{userID}, anyArgs(keys)...)...)
	if err != nil {
		return nil, err
	}
	if err := s.addMarks(ctx, q, userID, msgs); err != nil {
		return nil, err
	}
	var out []string
	for _, m := range msgs {
		if m.risk(nil) != "" || m.mark != nil && (m.mark.AICheck != nil || m.mark.MarkedSafe) {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// markKeysOf returns the mark keys of messages.
func markKeysOf(msgs []*msgRow) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, markKey(m))
	}
	return uniq(out)
}

// refKeys returns the normalized In-Reply-To and References ids of a message.
func refKeys(m *msgRow) []string {
	var out []string
	if k := normMsgID(m.InReplyTo); k != "" {
		out = append(out, k)
	}
	for _, r := range m.Refs {
		if k := normMsgID(r); k != "" {
			out = append(out, k)
		}
	}
	return uniq(out)
}

// markAgg is the thread-level aggregate of its messages' marks.
type markAgg struct {
	pinned, muted, screened bool
	notifyReplies           bool
	snoozed, follow, setAt  string
	// flagColor: the colour of the most recently changed mark that has one; flagDue the latest due date.
	flagColor            *int
	flagColorAt, flagDue string
	color                *int
	colorAt              string
	risk                 string
}

func aggregateMarks(msgs []*msgRow, marks map[string]*markRow) markAgg {
	var a markAgg
	for _, m := range msgs {
		a.risk = phish.Worse(a.risk, m.risk(marks[markKey(m)]))
	}
	for _, k := range markKeysOf(msgs) {
		m := marks[k]
		if m == nil {
			continue
		}
		a.pinned = a.pinned || m.Pinned
		a.muted = a.muted || m.Muted
		a.screened = a.screened || m.Screened
		a.notifyReplies = a.notifyReplies || m.NotifyReplies
		if m.SnoozedUntil > a.snoozed {
			a.snoozed = m.SnoozedUntil
		}
		if m.FlagColor != nil && (a.flagColor == nil || m.UpdatedAt > a.flagColorAt) {
			c := *m.FlagColor
			a.flagColor, a.flagColorAt = &c, m.UpdatedAt
		}
		if m.Color != nil && (a.color == nil || m.UpdatedAt > a.colorAt) {
			c := *m.Color
			a.color, a.colorAt = &c, m.UpdatedAt
		}
		if m.FlagDueAt > a.flagDue {
			a.flagDue = m.FlagDueAt
		}
		if m.FollowUpAt > a.follow {
			a.follow, a.setAt = m.FollowUpAt, m.FollowUpSetAt
		}
	}
	return a
}

// ─── HTTP (Hub) ───

func (s *Service) hListMarks(w http.ResponseWriter, r *http.Request) error {
	ms, err := s.listMarks(r.Context(), s.d.Store.R, httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"marks": ms})
}

// rawMarkUpdate decodes MarkUpdate keeping the difference between an
// absent field (unchanged) and null (clear).
type rawMarkUpdate struct {
	MessageIDHeaders []string           `json:"messageIdHeaders"`
	Pinned           *bool              `json:"pinned"`
	Muted            *bool              `json:"muted"`
	Screened         *bool              `json:"screened"`
	NotifyReplies    *bool              `json:"notifyReplies"`
	SnoozedUntil     json.RawMessage    `json:"snoozedUntil"`
	FollowUpAt       json.RawMessage    `json:"followUpAt"`
	FlagColor        mailapi.OptInt     `json:"flagColor"`
	FlagDueAt        mailapi.OptString  `json:"flagDueAt"`
	Color            mailapi.OptInt     `json:"color"`
	ReceiptState     *string            `json:"receiptState"`
	NudgeDismissed   *bool              `json:"nudgeDismissed"`
	AICheck          mailapi.OptAICheck `json:"aiCheck"`
	MarkedSafe       *bool              `json:"markedSafe"`
}

func optTimeField(raw json.RawMessage, name string) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		v := ""
		return &v, nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, httpx.BadRequest("%s must be a timestamp or null", name)
	}
	return &v, nil
}

func (s *Service) hPostMarks(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req struct {
		Updates []rawMarkUpdate `json:"updates"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if len(req.Updates) == 0 {
		return httpx.BadRequest("updates is required")
	}
	if len(req.Updates) > 200 {
		return httpx.BadRequest("Too many updates (max 200)")
	}
	var ups []markUpdate
	for _, ru := range req.Updates {
		mu := mailapi.MarkUpdate{MessageIDHeaders: ru.MessageIDHeaders, Pinned: ru.Pinned, Muted: ru.Muted, Screened: ru.Screened,
			NotifyReplies: ru.NotifyReplies, FlagColor: ru.FlagColor, FlagDueAt: ru.FlagDueAt, Color: ru.Color,
			ReceiptState: ru.ReceiptState, NudgeDismissed: ru.NudgeDismissed, AICheck: ru.AICheck, MarkedSafe: ru.MarkedSafe}
		var err error
		if mu.SnoozedUntil, err = optTimeField(ru.SnoozedUntil, "snoozedUntil"); err != nil {
			return err
		}
		if mu.FollowUpAt, err = optTimeField(ru.FollowUpAt, "followUpAt"); err != nil {
			return err
		}
		u, err := validateMarkUpdate(mu)
		if err != nil {
			return httpx.BadRequest("%s", err.(*cmdError).msg)
		}
		ups = append(ups, u)
	}
	var out []mailapi.Mark
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		var err error
		out, err = s.applyMarkUpdates(r.Context(), tx, p.UserID, ups)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"marks": nonNil(out)})
}

// ─── new mail (Hub) ───

// clearFollowUpsOnReply cancels follow-ups when someone replied: marks of
// the reply's thread and of the messages it references that were set
// before it arrived.
func (s *Service) clearFollowUpsOnReply(ctx context.Context, tx *store.Tx, userID string, m *msgRow) error {
	if s.client() || m.Draft || m.Outgoing || automaticResponse(m) {
		return nil
	}
	keys := refKeys(m)
	// "+user_id": the thread picks the index (a user_id index would read the
	// whole mailbox for every new message).
	tkeys, err := queryStrings(ctx, tx, `SELECT DISTINCT mark_key FROM mail_messages WHERE thread_id = ? AND +user_id = ? AND +mark_key != ''`,
		m.ThreadID, userID)
	if err != nil {
		return err
	}
	keys = append(keys, tkeys...)
	if len(keys) == 0 {
		return nil
	}
	marks, err := s.loadMarks(ctx, tx, userID, keys)
	if err != nil {
		return err
	}
	var touched []string
	for _, mk := range marks {
		if mk.FollowUpAt == "" || (mk.FollowUpSetAt != "" && mk.FollowUpSetAt >= m.ReceivedAt) {
			continue
		}
		mk.FollowUpAt, mk.FollowUpSetAt, mk.UpdatedAt = "", "", ""
		if err := s.writeMark(ctx, tx, userID, mk); err != nil {
			return err
		}
		touched = append(touched, mk.Key)
	}
	if len(touched) == 0 {
		return nil
	}
	// Other threads (normally just this one, which the caller recomputes).
	tids, err := s.threadsWithMarkKeys(ctx, tx, userID, touched)
	if err != nil {
		return err
	}
	var others []string
	for _, t := range tids {
		if t != m.ThreadID {
			others = append(others, t)
		}
	}
	if len(others) > 0 {
		_, err = s.touchThreads(ctx, tx, userID, others, nil)
	}
	return err
}

// autoReplySubjects start the subjects of out-of-office and other automatic
// replies (lowercase; the common languages of Exchange, Gmail and others).
var autoReplySubjects = []string{
	"automatic reply", "auto reply", "auto-reply", "autoreply", "auto response", "auto-response", "autoresponse",
	"out of office", "out of the office", "ooo:", "abwesenheitsnotiz", "automatische antwort",
	"réponse automatique", "respuesta automática", "fuera de la oficina", "risposta automatica",
	"automatisch antwoord", "afwezig", "resposta automática", "automatyczna odpowiedź", "autosvar",
	"automaattinen vastaus", "otomatik yanıt",
}

// automaticResponse reports mail a program sent in response to the user's
// message (out of office, auto-replies, delivery reports): it doesn't answer
// the message, so it doesn't cancel a follow-up reminder. RFC 3834
// Auto-Submitted, the vendor auto-reply headers, Precedence, a mailer-daemon
// sender and, for providers that don't pass those headers on, the subject.
func automaticResponse(m *msgRow) bool {
	h := m.Headers
	if v := h["Auto-Submitted"]; len(v) > 0 {
		if a := strings.ToLower(strings.TrimSpace(v[0])); a != "" && a != "no" {
			return true
		}
	}
	for _, k := range []string{"X-Autoreply", "X-Autorespond", "X-Auto-Reply", "X-Autogenerated", "X-Ms-Exchange-Generated-Message-Source"} {
		if len(h[k]) > 0 {
			return true
		}
	}
	if v := h["Precedence"]; len(v) > 0 {
		switch strings.ToLower(strings.TrimSpace(v[0])) {
		case "auto_reply", "bulk", "junk", "list":
			return true
		}
	}
	if v := h["Content-Type"]; len(v) > 0 && strings.Contains(strings.ToLower(v[0]), "multipart/report") {
		return true
	}
	if local, _, ok := strings.Cut(strings.ToLower(m.FromEmail), "@"); ok {
		switch local {
		case "mailer-daemon", "postmaster":
			return true
		}
	}
	subj := strings.ToLower(strings.TrimSpace(m.Subject))
	for _, p := range []string{"re:", "aw:", "sv:", "fw:", "wg:"} {
		if rest, ok := strings.CutPrefix(subj, p); ok {
			subj = strings.TrimSpace(rest)
			break
		}
	}
	for _, p := range autoReplySubjects {
		if strings.HasPrefix(subj, p) {
			return true
		}
	}
	return false
}

// mutedByMarks reports whether a new message replies to a muted message.
func (s *Service) mutedByMarks(ctx context.Context, q querier, userID string, m *msgRow) (bool, error) {
	keys := refKeys(m)
	if len(keys) == 0 {
		return false, nil
	}
	marks, err := s.loadMarks(ctx, q, userID, keys)
	if err != nil {
		return false, err
	}
	for _, mk := range marks {
		if mk.Muted {
			return true, nil
		}
	}
	return false, nil
}

// notifyRepliesByMarks reports whether a new message replies to a message
// the user asked to be notified about (the Hub may not hold the rest of the
// thread in watch mode).
func (s *Service) notifyRepliesByMarks(ctx context.Context, q querier, userID string, m *msgRow) bool {
	keys := refKeys(m)
	if len(keys) == 0 {
		return false
	}
	marks, err := s.loadMarks(ctx, q, userID, keys)
	if err != nil {
		return false
	}
	for _, mk := range marks {
		if mk.NotifyReplies {
			return true
		}
	}
	return false
}

// setScreenedMark holds a new message from an unknown sender in the Screener.
func (s *Service) setScreenedMark(ctx context.Context, tx *store.Tx, userID string, m *msgRow) error {
	key := markKey(m)
	cur, err := s.loadMarks(ctx, tx, userID, []string{key})
	if err != nil {
		return err
	}
	mk := cur[key]
	if mk == nil {
		mk = &markRow{Key: key}
	}
	if mk.Screened {
		return nil
	}
	mk.Screened, mk.UpdatedAt = true, ""
	return s.writeMark(ctx, tx, userID, mk)
}

// clearScreenedFrom releases the messages of a sender from the Screener.
func (s *Service) clearScreenedFrom(ctx context.Context, tx *store.Tx, userID, email string) error {
	keys, err := queryStrings(ctx, tx, `SELECT DISTINCT mark_key FROM mail_messages WHERE user_id = ? AND from_email = ? AND mark_key != ''`, userID, email)
	if err != nil || len(keys) == 0 {
		return err
	}
	marks, err := s.loadMarks(ctx, tx, userID, keys)
	if err != nil {
		return err
	}
	for _, mk := range marks {
		if !mk.Screened {
			continue
		}
		mk.Screened, mk.UpdatedAt = false, ""
		if err := s.writeMark(ctx, tx, userID, mk); err != nil {
			return err
		}
	}
	return nil
}

var _ = strings.TrimSpace
var _ = time.Second

// Flag colours round-trip with Apple Mail as IMAP keywords: $MailFlagBit0–2
// hold the colour number in binary (red = no bit set).
var flagBitKeywords = [3]string{"$MailFlagBit0", "$MailFlagBit1", "$MailFlagBit2"}

// keywordFlagColor returns the colour the keywords say; ok is false when the
// message carries none of the bits (red, or a client that doesn't set them).
func keywordFlagColor(keywords []string) (color int, ok bool) {
	for _, k := range keywords {
		for i, b := range flagBitKeywords {
			if strings.EqualFold(k, b) {
				color |= 1 << i
				ok = true
			}
		}
	}
	if color > 6 {
		color = 6
	}
	return color, ok
}

// flagKeywordsFor returns the keywords to add and remove so that a message
// with the current keywords carries colour c.
func flagKeywordsFor(current []string, c int) (add, remove []string) {
	have := map[string]bool{}
	for _, k := range current {
		have[strings.ToLower(k)] = true
	}
	for i, b := range flagBitKeywords {
		want := c&(1<<i) != 0
		switch {
		case want && !have[strings.ToLower(b)]:
			add = append(add, b)
		case !want && have[strings.ToLower(b)]:
			remove = append(remove, b)
		}
	}
	return add, remove
}
