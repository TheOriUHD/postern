package mail

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/store"
)

// ─── reactions ───

// ReactionsHook adds reactions a provider keeps itself, next to reaction
// mails: Outlook reactions on Microsoft mailboxes (HUB-B). It gets the
// messages about to be shown (ThreadDetail, GET /messages/{id} and message
// changes on the feed) and returns extra reactions by message id, which are
// merged with those from reaction mails (same emoji: senders and counts are
// added up). It must be cheap: read what sync stored, never call the provider.
type ReactionsHook func(ctx context.Context, userID string, msgs []mailapi.Message) map[string][]mailapi.MessageReaction

// SetReactionsHook installs the provider reactions hook (nil = none).
func (s *Service) SetReactionsHook(h ReactionsHook) {
	s.hookMu.Lock()
	s.reactionsHook = h
	s.hookMu.Unlock()
}

// recordReaction remembers that message m is a reaction mail,
// as found when its body was stored. It returns the id of the message it
// reacts to when that is known here ("" otherwise).
func (s *Service) recordReaction(ctx context.Context, tx *store.Tx, userID string, m *msgRow, parsed *mailmime.Parsed) (string, error) {
	target := ""
	if parsed.Reaction != nil {
		// In-Reply-To must name exactly one message.
		ids := strings.Fields(strings.NewReplacer("<", " ", ">", " ").Replace(parsed.Headers.Get("In-Reply-To")))
		if len(ids) == 1 {
			target = normMsgID(ids[0])
		}
	}
	if target == "" {
		// The same source always parses the same way: no row to remove
		// (rows of deleted messages drop out through the join on read).
		return "", nil
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO mail_reactions(user_id, message_id, target_mid, emoji, from_email, from_name)
		VALUES (?, ?, ?, ?, ?, ?)`, userID, m.ID, target, parsed.Reaction.Emoji, strings.ToLower(m.FromEmail), m.FromName); err != nil {
		return "", err
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT m.id FROM mail_messages m WHERE m.user_id = ? AND m.mark_key = ? AND m.deleting = 0
		AND m.thread_id = ? ORDER BY m.n LIMIT 1`, userID, target, m.ThreadID).Scan(&id)
	if err != nil && !isNoRows(err) {
		return "", err
	}
	return id, nil
}

// decorateReactions fills Message.reactions (reaction mails in the same
// conversation, plus the provider hook) and Message.isReaction.
func (s *Service) decorateReactions(ctx context.Context, q querier, userID string, msgs []mailapi.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	byKey := map[string][]int{} // normalized Message-ID → indexes in msgs
	idx := map[string]int{}
	ids := make([]string, 0, len(msgs))
	for i, m := range msgs {
		idx[m.ID] = i
		ids = append(ids, m.ID)
		if k := normMsgID(m.MessageIDHeader); k != "" {
			byKey[k] = append(byKey[k], i)
		}
	}
	// Messages that are reactions themselves: to a message of their thread.
	for _, ch := range chunks(ids, 300) {
		rows, err := q.QueryContext(ctx, `SELECT r.message_id, r.target_mid FROM mail_reactions r
			WHERE r.user_id = ? AND r.message_id IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return err
		}
		type pair struct{ id, target string }
		var found []pair
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.id, &p.target); err != nil {
				rows.Close()
				return err
			}
			found = append(found, p)
		}
		rows.Close()
		for _, p := range found {
			i := idx[p.id]
			inThread := false
			for _, j := range byKey[p.target] {
				inThread = inThread || msgs[j].ThreadID == msgs[i].ThreadID
			}
			if !inThread {
				var x int
				err := q.QueryRowContext(ctx, `SELECT 1 FROM mail_messages m WHERE m.user_id = ? AND m.mark_key = ? AND m.thread_id = ?
					AND m.deleting = 0 LIMIT 1`, userID, p.target, msgs[i].ThreadID).Scan(&x)
				inThread = err == nil
			}
			msgs[i].IsReaction = inThread
		}
	}
	// Reactions to these messages.
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	type agg struct {
		order []string
		by    map[string]*mailapi.MessageReaction
		seen  map[string]bool // emoji + sender
	}
	aggs := map[int]*agg{}
	var mine map[string]bool
	entry := func(i int, emoji string) (*agg, *mailapi.MessageReaction) {
		a := aggs[i]
		if a == nil {
			a = &agg{by: map[string]*mailapi.MessageReaction{}, seen: map[string]bool{}}
			aggs[i] = a
		}
		r := a.by[emoji]
		if r == nil {
			r = &mailapi.MessageReaction{Emoji: emoji, From: []mailapi.Address{}}
			a.by[emoji] = r
			a.order = append(a.order, emoji)
		}
		return a, r
	}
	// add counts one sender once per emoji.
	add := func(i int, emoji string, from mailapi.Address, isMine bool) {
		a, r := entry(i, emoji)
		k := emoji + "\x00" + strings.ToLower(from.Email)
		if a.seen[k] {
			return
		}
		a.seen[k] = true
		r.From = append(r.From, from)
		r.Count++
		r.Mine = r.Mine || isMine
	}
	for _, ch := range chunks(keys, 300) {
		rows, err := q.QueryContext(ctx, `SELECT r.target_mid, r.emoji, r.from_email, r.from_name, m.thread_id FROM mail_reactions r
			JOIN mail_messages m ON m.id = r.message_id
			WHERE r.user_id = ? AND r.target_mid IN (`+placeholders(len(ch))+`) AND m.deleting = 0 AND m.in_trash = 0 AND m.in_spam = 0
			ORDER BY m.received_at, m.n`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return err
		}
		type row struct{ target, emoji, email, name, thread string }
		var list []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.target, &r.emoji, &r.email, &r.name, &r.thread); err != nil {
				rows.Close()
				return err
			}
			list = append(list, r)
		}
		rows.Close()
		if len(list) > 0 && mine == nil {
			var err error
			if mine, err = s.myAddresses(ctx, q, userID); err != nil {
				return err
			}
		}
		for _, r := range list {
			for _, i := range byKey[r.target] {
				if msgs[i].ThreadID != r.thread {
					continue // a reaction counts in its own conversation
				}
				add(i, r.emoji, mailapi.Address{Name: r.name, Email: r.email}, mine[r.email])
			}
		}
	}
	s.hookMu.Lock()
	hook := s.reactionsHook
	s.hookMu.Unlock()
	if hook != nil {
		for id, list := range hook(ctx, userID, msgs) {
			i, ok := idx[id]
			if !ok {
				continue
			}
			for _, r := range list {
				// Provider reactions (Outlook names only some people): its
				// count is added as given, its names where not listed yet.
				a, e := entry(i, r.Emoji)
				for _, f := range r.From {
					k := r.Emoji + "\x00" + strings.ToLower(f.Email)
					if f.Email == "" || !a.seen[k] {
						a.seen[k] = true
						e.From = append(e.From, f)
					}
				}
				e.Count += r.Count
				e.Mine = e.Mine || r.Mine
			}
		}
	}
	for i, a := range aggs {
		out := make([]mailapi.MessageReaction, 0, len(a.order))
		for _, e := range a.order {
			out = append(out, *a.by[e])
		}
		msgs[i].Reactions = out
	}
	return nil
}

// ─── read receipts ───

// ReadReceipt is protocol MessageBody.readReceipt.
type ReadReceipt struct {
	To    string `json:"to"`
	State string `json:"state"` // pending | sent | declined
}

// readReceiptFor says whether the user is asked for a read receipt of m
// (receiptTo: its Disposition-Notification-To).
func (s *Service) readReceiptFor(ctx context.Context, userID string, m *msgRow, receiptTo string) *ReadReceipt {
	if receiptTo == "" || m.Outgoing || m.Draft || m.InTrash || m.InSpam || m.ListID != "" || m.ListUnsub != nil {
		return nil
	}
	if my, err := s.myAddresses(ctx, s.d.Store.R, userID); err != nil || my[strings.ToLower(m.FromEmail)] {
		return nil
	}
	if compose.ReadReceiptsSetting(ctx, s.d.Settings, userID) == "never" {
		return nil
	}
	st := compose.ReadReceiptState(ctx, s.d.Store.R, userID, m.ID)
	if st == "" {
		st = "pending"
	}
	return &ReadReceipt{To: receiptTo, State: st}
}

// ─── "no reply yet" nudges ───

// Nudge is protocol Nudge.
type Nudge struct {
	Thread mailapi.ThreadSummary `json:"thread"`
	SentAt string                `json:"sentAt"`
	To     []mailapi.Address     `json:"to"`
}

const (
	nudgeMinAge = 3 * 24 * time.Hour
	nudgeMaxAge = 14 * 24 * time.Hour
	nudgeMax    = 20
	// nudgeScan bounds the candidate conversations looked at per request.
	nudgeScan = 400
)

var noReplyRe = regexp.MustCompile(`(?i)^(no[-_.]?reply|do[-_.]?not[-_.]?reply|donotreply|mailer-daemon|postmaster|notifications?|bounces?)([-+.].*)?@`)

func (s *Service) nudgesOn(ctx context.Context, userID string) bool {
	if s.d.Settings == nil {
		return true
	}
	on := true
	if ok, err := s.d.Settings.AccountSetting(ctx, userID, "nudges", &on); err != nil || !ok {
		return true
	}
	return on
}

// nudges lists conversations where the user wrote last, 3 to 14 days ago, to
// people, and nobody answered (protocol GET /nudges). It reads the sent
// threads of the last two weeks from their index (mail_threads_sent), then
// each candidate's newest message.
func (s *Service) nudges(ctx context.Context, userID string) ([]Nudge, error) {
	out := []Nudge{}
	if !s.nudgesOn(ctx, userID) {
		return out, nil
	}
	now := s.nowUTC()
	lo, hi := store.FormatTime(now.Add(-nudgeMaxAge)), store.FormatTime(now.Add(-nudgeMinAge))
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+threadCols+` FROM mail_threads t
		WHERE t.user_id = ? AND t.in_sent = 1 AND t.sort_key >= ?
		AND t.last_message_at >= ? AND t.last_message_at <= ? AND t.muted = 0 AND t.follow_up_at IS NULL
		AND t.snoozed_until IS NULL AND t.in_all = 1
		ORDER BY t.sort_key DESC, t.id DESC LIMIT ?`, userID, lo, lo, hi, nudgeScan)
	if err != nil {
		return nil, err
	}
	var cands []*threadRow
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return out, nil
	}
	my, err := s.myAddresses(ctx, s.d.Store.R, userID)
	if err != nil {
		return nil, err
	}
	dismissed := map[string]string{}
	drows, err := s.d.Store.R.QueryContext(ctx, `SELECT thread_id, last_message_at FROM mail_nudge_dismissals WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	for drows.Next() {
		var id, at string
		if err := drows.Scan(&id, &at); err != nil {
			drows.Close()
			return nil, err
		}
		dismissed[id] = at
	}
	drows.Close()
	mrows, err := s.queryMarks(ctx, s.d.Store.R, `user_id = ? AND nudge_dismissed = 1`, userID)
	if err != nil {
		return nil, err
	}
	marks := make(map[string]*markRow, len(mrows))
	for _, m := range mrows {
		marks[m.Key] = m
	}
	for _, t := range cands {
		if len(out) == nudgeMax {
			break
		}
		if !my[strings.ToLower(t.LastFrom.Email)] {
			continue // someone else wrote last
		}
		if at, ok := dismissed[t.ID]; ok && at == t.LastMessageAt {
			continue
		}
		msgs, err := s.loadMessagesLite(ctx, s.d.Store.R, `m.thread_id = ? AND +m.user_id = ? AND m.deleting = 0 AND m.draft = 0
			ORDER BY m.received_at DESC, m.n DESC`, t.ID, userID)
		if err != nil {
			return nil, err
		}
		if len(msgs) == 0 {
			continue
		}
		newest := msgs[0]
		if mk := marks[markKey(newest)]; mk != nil && mk.NudgeDismissed {
			continue // dismissed here or on another device
		}
		if !(newest.Outgoing || my[strings.ToLower(newest.FromEmail)]) || newest.InTrash || newest.InSpam {
			continue
		}
		list := false
		for _, m := range msgs {
			list = list || m.ListID != "" || m.ListUnsub != nil
		}
		if list {
			continue
		}
		var to []mailapi.Address
		seen := map[string]bool{}
		for _, a := range append(append([]mailapi.Address{}, newest.To...), newest.Cc...) {
			e := strings.ToLower(strings.TrimSpace(a.Email))
			if e == "" || my[e] || seen[e] || noReplyRe.MatchString(e) {
				continue
			}
			seen[e] = true
			to = append(to, a)
		}
		if len(to) == 0 {
			continue
		}
		sent := newest.Date
		if sent == "" {
			sent = newest.ReceivedAt
		}
		out = append(out, Nudge{Thread: t.ThreadSummary, SentAt: sent, To: to})
	}
	return out, nil
}

func (s *Service) hNudges(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	list, err := s.nudges(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"nudges": list})
}

func (s *Service) hDismissNudge(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	t, err := s.loadThread(ctx, s.d.Store.R, p.UserID, r.PathValue("threadId"))
	if err != nil {
		return notFound(err, "Thread")
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO mail_nudge_dismissals(user_id, thread_id, last_message_at) VALUES (?, ?, ?)`,
			p.UserID, t.ID, t.LastMessageAt)
		return err
	})
	if err != nil {
		return err
	}
	// Also on the newest message's mark: that syncs to the other devices, and
	// a newer message (which has no mark) brings the suggestion back.
	msgs, err := s.loadMessagesLite(ctx, s.d.Store.R, `m.thread_id = ? AND +m.user_id = ? AND m.deleting = 0 AND m.draft = 0
		ORDER BY m.received_at DESC, m.n DESC LIMIT 1`, t.ID, p.UserID)
	if err != nil {
		return err
	}
	if len(msgs) > 0 {
		yes := true
		if err := s.putMarkUpdate(ctx, p.UserID, markUpdate{keys: []string{markKey(msgs[0])}, nudgeDismissed: &yes}); err != nil {
			return err
		}
	}
	return httpx.NoContent(w)
}

// ─── conversation clean up ───

// cleanupCandidates returns the messages of a thread whose whole own text is
// quoted in a later message (read, not starred, not a draft, files also
// attached to that later message). The newest message always stays; messages
// whose bodies aren't stored are kept.
func (s *Service) cleanupCandidates(ctx context.Context, userID, threadID string) ([]string, error) {
	if _, err := s.loadThread(ctx, s.d.Store.R, userID, threadID); err != nil {
		return nil, err
	}
	rows, err := s.threadMessageRows(ctx, s.d.Store.R, userID, []string{threadID})
	if err != nil {
		return nil, err
	}
	reps, _ := dedupe(rows)
	var msgs []*msgRow
	for _, m := range reps {
		if !m.Draft && !m.InTrash {
			msgs = append(msgs, m)
		}
	}
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].ReceivedAt != msgs[j].ReceivedAt {
			return msgs[i].ReceivedAt < msgs[j].ReceivedAt
		}
		return msgs[i].N < msgs[j].N
	})
	if len(msgs) < 2 {
		return []string{}, nil
	}
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	atts, err := s.loadAttachments(ctx, s.d.Store.R, ids)
	if err != nil {
		return nil, err
	}
	texts := map[string]string{} // id → full normalized text ("" = no body)
	own := map[string]string{}
	for _, m := range msgs {
		if m.BodyState != "available" {
			continue
		}
		c, err := s.loadContent(ctx, userID, m.ID)
		if err != nil {
			continue
		}
		texts[m.ID] = normalizeQuoted(c.Text)
		own[m.ID] = normalizeQuoted(ownText(c.Text))
	}
	out := []string{}
	for i, m := range msgs[:len(msgs)-1] {
		o := own[m.ID]
		if !m.Seen || m.Flagged || o == "" {
			continue
		}
		for _, later := range msgs[i+1:] {
			if t := texts[later.ID]; t != "" && strings.Contains(t, o) && filesAlsoIn(atts[m.ID], atts[later.ID]) {
				out = append(out, m.ID)
				break
			}
		}
	}
	return out, nil
}

// filesAlsoIn reports whether every file of a (inline images aside) is
// attached to b too (same name and size).
func filesAlsoIn(a, b []mailapi.Attachment) bool {
	have := map[string]bool{}
	for _, x := range b {
		have[strings.ToLower(x.Filename)+"\x00"+strconv.FormatInt(x.Size, 10)] = true
	}
	for _, x := range a {
		if x.Inline {
			continue
		}
		if !have[strings.ToLower(x.Filename)+"\x00"+strconv.FormatInt(x.Size, 10)] {
			return false
		}
	}
	return true
}

var (
	attributionRe = regexp.MustCompile(`(?i)(^|\s)(wrote|schrieb|a écrit|escribió)\s*:\s*$`)
	separatorRe   = regexp.MustCompile(`(?i)^(-{2,}\s*(original message|ursprüngliche nachricht|forwarded message|weitergeleitete nachricht)\s*-{2,}|_{10,})\s*$`)
	headerLineRe  = regexp.MustCompile(`(?i)^(from|von|de)\s*:\s`)
)

// ownText is the text a message added itself: what comes before its quote
// of earlier mail (a "> " block, an "On … wrote:" line, an Outlook header
// block or a forwarded message).
func ownText(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	cut := len(lines)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, ">") || separatorRe.MatchString(t) || attributionRe.MatchString(t) ||
			(headerLineRe.MatchString(t) && (i == 0 || strings.TrimSpace(lines[i-1]) == "")) {
			cut = i
			break
		}
	}
	own := lines[:cut]
	// An attribution wrapped over two lines ("On Mon, … Bob <" / "bob@x> wrote:").
	for len(own) > 0 && strings.TrimSpace(own[len(own)-1]) == "" {
		own = own[:len(own)-1]
	}
	if len(own) > 0 && cut < len(lines) {
		last := strings.ToLower(strings.TrimSpace(own[len(own)-1]))
		if strings.HasPrefix(last, "on ") || strings.HasPrefix(last, "am ") {
			own = own[:len(own)-1]
		}
	}
	return strings.Join(own, "\n")
}

// normalizeQuoted makes texts comparable however they were quoted: quote
// markers and signature separators go, whitespace collapses, case folds.
func normalizeQuoted(text string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimLeft(l, " \t>")
		if strings.TrimSpace(t) == "--" {
			continue
		}
		b.WriteString(t)
		b.WriteByte(' ')
	}
	return strings.ToLower(strings.Join(strings.Fields(b.String()), " "))
}

type cleanupRequest struct {
	DryRun bool `json:"dryRun"`
}

func (s *Service) hThreadCleanup(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req cleanupRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	ids, err := s.cleanupCandidates(ctx, p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Thread")
	}
	if !req.DryRun && len(ids) > 0 {
		res, err := s.Exec(ctx, p.UserID, p.DeviceID, []mailapi.Command{{ID: "cleanup", Type: "message.trash", MessageIDs: ids}})
		if err != nil {
			return err
		}
		for _, c := range res {
			if !c.OK && c.Error != nil {
				return httpx.BadRequest("%s", c.Error.Message)
			}
		}
	}
	return httpx.OK(w, map[string]any{"messageIds": ids})
}
