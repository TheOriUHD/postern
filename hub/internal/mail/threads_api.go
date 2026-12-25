package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/query"
)

// ─── search compilation ───

type resolver struct {
	s      *Service
	ctx    context.Context
	userID string
}

func (r resolver) strings(q string, args ...any) []string {
	out, err := queryStrings(r.ctx, r.s.d.Store.R, q, args...)
	if err != nil {
		return nil
	}
	return out
}

func (r resolver) MailboxIDs(v string) []string {
	return r.strings(`SELECT id FROM mail_mailboxes WHERE user_id = ? AND (lower(email) = lower(?) OR id = ?)`, r.userID, v, v)
}

func (r resolver) SpaceMailboxIDs(name string) []string {
	var out []string
	for _, raw := range r.strings(`SELECT mailbox_ids FROM mail_spaces WHERE user_id = ? AND (lower(name) = lower(?) OR id = ?)`, r.userID, name, name) {
		out = append(out, parseJSON[[]string](raw)...)
	}
	return uniq(out)
}

func (r resolver) TagIDs(name string) []string {
	return r.strings(`SELECT id FROM mail_tags WHERE user_id = ? AND (lower(name) = lower(?) OR slug = ? OR id = ?)`, r.userID, name, slugify(name), name)
}

func (r resolver) FolderIDs(name string) []string {
	return r.strings(`SELECT id FROM mail_folders WHERE user_id = ? AND (lower(name) = lower(?) OR lower(path) = lower(?) OR id = ?)`,
		r.userID, name, name, name)
}

type compiledSearch struct {
	expr         string
	args         []any
	includesJunk bool // the query explicitly searches trash/spam
	// textDriven: every match contains a free-text term (answer from the
	// full-text index). fromOnly: a single from: term (answer from the sender
	// index). usesThread: the expression reads thread columns (alias t).
	textDriven, fromOnly, usesThread bool
}

// threadAliasRe finds a reference to alias t (not mt., not a column name).
var threadAliasRe = regexp.MustCompile(`(^|[^A-Za-z0-9_])t\.`)

func (s *Service) compileSearch(ctx context.Context, userID, q string) (*compiledSearch, error) {
	node, err := query.Parse(q)
	if err != nil {
		return nil, err
	}
	expr, args, err := query.Compile(node, query.Env{Now: s.nowUTC(), Location: time.Local, Resolver: resolver{s, ctx, userID}})
	if err != nil {
		return nil, err
	}
	return &compiledSearch{expr: expr, args: args, includesJunk: mentionsJunk(node), textDriven: query.DrivenByText(node),
		fromOnly: query.OnlyFrom(node), usesThread: threadAliasRe.MatchString(expr)}, nil
}

func mentionsJunk(n query.Node) bool {
	switch v := n.(type) {
	case query.Term:
		return v.Field == "in" && (v.Value == "trash" || v.Value == "spam" || v.Value == "junk" || v.Value == "bin")
	case *query.Term:
		return v != nil && mentionsJunk(*v)
	case query.And:
		for _, c := range v.Children {
			if mentionsJunk(c) {
				return true
			}
		}
	case query.Or:
		for _, c := range v.Children {
			if mentionsJunk(c) {
				return true
			}
		}
	case query.Not:
		return mentionsJunk(v.Child)
	}
	return false
}

// searchMessages returns the FROM and WHERE of "the user's messages that
// match cs" (aliases m and, when the expression needs it, t), written so the
// plan does not depend on statistics:
//   - a text search starts from the full-text hits and resolves them through
//     the narrow index mail_messages_search (the owner only filters: "+");
//   - a from: search is decided on the sender index alone;
//   - anything else reads the user's messages.
func searchMessages(cs *compiledSearch, userID string) (from, where string, args []any) {
	from = `mail_messages m`
	owner := `m.user_id = ?`
	switch {
	case cs.textDriven:
		from += ` INDEXED BY mail_messages_search`
		owner = `+m.user_id = ?`
	case cs.fromOnly:
		from += ` INDEXED BY mail_messages_from`
	}
	if cs.usesThread {
		from += ` JOIN mail_threads t ON t.id = m.thread_id`
	}
	return from, owner + ` AND m.deleting = 0 AND (` + cs.expr + `)`, append([]any{userID}, cs.args...)
}

// searchThreadCond returns "t.id IN (...)" for a compiled search.
func searchThreadCond(cs *compiledSearch, userID string) (string, []any) {
	from, where, args := searchMessages(cs, userID)
	return `t.id IN (SELECT m.thread_id FROM ` + from + ` WHERE ` + where + `)`, args
}

func queryError(err error) error {
	var qe *query.Error
	if errors.As(err, &qe) {
		return httpx.BadRequest("%s", qe.Msg)
	}
	return httpx.BadRequest("Invalid search: %v", err)
}

// ─── thread lists ───

type listQuery struct {
	View, Q, Space, Mailbox, Split, Cursor string
	Limit                                  int
	// List power: Sort is date (default), from, subject or size; Order desc
	// (default) or asc; Filter the quick filters (all must hold); Unit
	// "message" lists one row per message.
	Sort, Order, Unit string
	Filter            []string
}

type cursor struct {
	P int    `json:"p"`
	K string `json:"k"`
	I string `json:"i"`
	// List power: T names the list (sort, order, unit) the cursor belongs to,
	// V / N the last row's sort value (text / number) and S its sort key.
	T string `json:"t,omitempty"`
	V string `json:"v,omitempty"`
	N int64  `json:"n,omitempty"`
	S string `json:"s,omitempty"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (*cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// labelView reports a folder or tag view and its id. These views are read
// from mail_thread_labels (one ordered row per thread of the folder or tag)
// instead of the thread list.
func labelView(view string) (id string, tag, ok bool) {
	if id, ok := strings.CutPrefix(view, "folder:"); ok {
		return id, false, true
	}
	if id, ok := strings.CutPrefix(view, "tag:"); ok {
		return id, true, true
	}
	return "", false, false
}

// viewCond returns the thread-level condition of a view and the matching
// message-level condition used with mailbox filters. For folder and tag
// views the condition is on alias tl (mail_thread_labels).
func (s *Service) viewCond(ctx context.Context, userID, view, q string) (cond, msgCond string, args []any, err error) {
	switch view {
	case "inbox":
		return `t.in_inbox = 1 AND t.snoozed_until IS NULL AND t.screened = 0`, `m.in_inbox = 1`, nil, nil
	case "starred":
		return `t.flagged = 1 AND t.in_all = 1`, `m.flagged = 1`, nil, nil
	case "snoozed":
		return `t.snoozed_until IS NOT NULL AND t.in_all = 1`, ``, nil, nil
	case "sent":
		return `t.in_sent = 1`, `m.in_sent = 1`, nil, nil
	case "archive":
		return `t.in_archive = 1 AND t.in_inbox = 0 AND t.in_all = 1`, `m.in_archive = 1`, nil, nil
	case "all":
		return `t.in_all = 1`, ``, nil, nil
	case "spam":
		return `t.in_spam = 1`, `m.in_spam = 1`, nil, nil
	case "trash":
		return `t.in_trash = 1`, `m.in_trash = 1`, nil, nil
	case "followups":
		return `t.follow_up_at IS NOT NULL AND t.in_all = 1`, ``, nil, nil
	case "screener":
		return `t.screened = 1 AND t.in_inbox = 1 AND t.snoozed_until IS NULL`, `m.in_inbox = 1`, nil, nil
	case "search":
		if strings.TrimSpace(q) == "" {
			return "", "", nil, httpx.BadRequest("q is required for view=search")
		}
		cs, err := s.compileSearch(ctx, userID, q)
		if err != nil {
			return "", "", nil, queryError(err)
		}
		c, a := searchThreadCond(cs, userID)
		if !cs.includesJunk {
			c += ` AND t.in_all = 1`
		}
		return c, ``, a, nil
	}
	if id, ok := strings.CutPrefix(view, "saved:"); ok {
		c, a, err := s.savedSearchCond(ctx, userID, id)
		if err != nil {
			return "", "", nil, err
		}
		return c, ``, a, nil
	}
	if id, tag, ok := labelView(view); ok {
		if tag {
			return `tl.label_id = ? AND t.in_all = 1`, ``, []any{id}, nil
		}
		return `tl.label_id = ?`, `m.id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?)`, []any{id}, nil
	}
	return "", "", nil, httpx.BadRequest("Unknown view %q", view)
}

// listKey is the value a thread is ordered by (by date) in a view.
func listKey(view string, t *mailapi.ThreadSummary) string {
	if view == "sent" {
		return t.SentAt
	}
	return t.SortKey
}

// filterMailboxes resolves the space/mailbox filters to mailbox ids (nil = no filter).
func (s *Service) filterMailboxes(ctx context.Context, userID, space, mailbox string) ([]string, error) {
	if space == "" && mailbox == "" {
		return nil, nil
	}
	var set []string
	if mailbox != "" {
		// One id, or several joined by commas (capability "mailboxSets").
		seen := map[string]bool{}
		for _, id := range strings.Split(mailbox, ",") {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			if _, err := s.loadMailbox(ctx, s.d.Store.R, userID, id); err != nil {
				return nil, httpx.NotFound("Mailbox")
			}
			seen[id] = true
			set = append(set, id)
		}
		if set == nil {
			return nil, httpx.NotFound("Mailbox")
		}
	}
	if space != "" {
		var raw string
		if err := s.d.Store.R.QueryRowContext(ctx, `SELECT mailbox_ids FROM mail_spaces WHERE id = ? AND user_id = ?`, space, userID).Scan(&raw); err != nil {
			return nil, httpx.NotFound("Space")
		}
		ids := parseJSON[[]string](raw)
		if set == nil {
			set = ids
		} else {
			in := map[string]bool{}
			for _, id := range ids {
				in[id] = true
			}
			kept := []string{}
			for _, id := range set {
				if in[id] {
					kept = append(kept, id)
				}
			}
			set = kept
		}
	}
	return nonNil(set), nil
}

// narrowFilter drops a mailbox filter that names every mailbox of the user:
// it selects everything, and checking it costs one probe per thread.
func (s *Service) narrowFilter(ctx context.Context, userID string, mbx []string) ([]string, error) {
	if len(mbx) == 0 {
		return mbx, nil // nil = no filter; empty = nothing matches
	}
	all, err := queryStrings(ctx, s.d.Store.R, `SELECT id FROM mail_mailboxes WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	in := map[string]bool{}
	for _, id := range mbx {
		in[id] = true
	}
	for _, id := range all {
		if !in[id] {
			return mbx, nil
		}
	}
	return nil, nil
}

func mailboxFilterCond(mbx []string, msgCond string) (string, []any) {
	if len(mbx) == 0 {
		return `0`, nil
	}
	c := `EXISTS (SELECT 1 FROM mail_messages m WHERE m.thread_id = t.id AND m.deleting = 0 AND m.mailbox_id IN (` + placeholders(len(mbx)) + `)`
	if msgCond != "" {
		c += ` AND ` + msgCond
	}
	return c + `)`, anyArgs(mbx)
}

func (s *Service) splitCond(ctx context.Context, userID, split string) (string, []any, error) {
	if validCategory(split) {
		return `t.category = ?`, []any{split}, nil
	}
	var q string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT query FROM mail_splits WHERE user_id = ? AND id = ? AND builtin = 0 AND placement <> 'sidebar'`, userID, split).Scan(&q); err != nil {
		return "", nil, httpx.NotFound("Split")
	}
	cs, err := s.compileSearch(ctx, userID, q)
	if err != nil {
		return "", nil, queryError(err)
	}
	c, a := searchThreadCond(cs, userID)
	return c, a, nil
}

// savedSearchCond is the thread condition of a saved search (a split shown
// in the sidebar): every conversation matching its query, trash and spam left
// out unless the query names them.
func (s *Service) savedSearchCond(ctx context.Context, userID, id string) (string, []any, error) {
	var q string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT query FROM mail_splits WHERE user_id = ? AND id = ? AND builtin = 0 AND placement = 'sidebar'`,
		userID, id).Scan(&q); err != nil {
		return "", nil, httpx.NotFound("Saved search")
	}
	cs, err := s.compileSearch(ctx, userID, q)
	if err != nil {
		return "", nil, queryError(err)
	}
	c, a := searchThreadCond(cs, userID)
	if !cs.includesJunk {
		c += ` AND t.in_all = 1`
	}
	return c, a, nil
}

func (s *Service) listThreads(ctx context.Context, userID string, lq listQuery) (*ThreadPage, error) {
	if lq.View == "" {
		return nil, httpx.BadRequest("view is required")
	}
	if err := lq.normalize(); err != nil {
		return nil, err
	}
	if lq.Unit == "message" && lq.View != "snoozed" && lq.View != "followups" {
		return s.listMessages(ctx, userID, lq)
	}
	cond, msgCond, cargs, err := s.viewCond(ctx, userID, lq.View, lq.Q)
	if err != nil {
		return nil, err
	}
	// The list is read in its final order from an index, never sorted: the
	// thread indexes for the fixed views, mail_thread_labels (alias tl) for
	// folders and tags. CROSS JOIN pins that table as the one that is walked.
	from, owner := `mail_threads t`, `t.user_id = ?`
	sortKey, sortID := `t.sort_key`, `t.id`
	if _, _, ok := labelView(lq.View); ok {
		from, owner = `mail_thread_labels tl CROSS JOIN mail_threads t ON t.id = tl.thread_id`, `+t.user_id = ?`
		sortKey, sortID = `tl.sort_key`, `tl.thread_id`
	}
	if lq.View == "sent" {
		sortKey = `t.sent_at`
	}
	where := []string{owner, cond}
	args := append([]any{userID}, cargs...)
	mbx, err := s.filterMailboxes(ctx, userID, lq.Space, lq.Mailbox)
	if err != nil {
		return nil, err
	}
	if mbx, err = s.narrowFilter(ctx, userID, mbx); err != nil {
		return nil, err
	}
	if mbx != nil {
		c, a := mailboxFilterCond(mbx, msgCond)
		if strings.HasPrefix(lq.View, "folder:") && len(mbx) > 0 {
			a = append(a, strings.TrimPrefix(lq.View, "folder:"))
		}
		where, args = append(where, c), append(args, a...)
	}
	if lq.Split != "" {
		if lq.View != "inbox" {
			return nil, httpx.BadRequest("split is only valid for view=inbox")
		}
		c, a, err := s.splitCond(ctx, userID, lq.Split)
		if err != nil {
			return nil, err
		}
		where, args = append(where, c), append(args, a...)
	}
	pinnedFirst := lq.View == "inbox"
	fconds, fargs, err := s.filterConds(ctx, userID, lq.Filter, false)
	if err != nil {
		return nil, err
	}
	where, args = append(where, fconds...), append(args, fargs...)
	if lq.customOrder() {
		return s.listThreadsOrdered(ctx, lq, from, where, args, sortKey, sortID, pinnedFirst)
	}
	if lq.Cursor != "" {
		c, err := decodeCursor(lq.Cursor)
		if err != nil || c.T != "" {
			return nil, httpx.BadRequest("Invalid cursor")
		}
		if pinnedFirst {
			where, args = append(where, `(t.pinned, t.sort_key, t.id) < (?, ?, ?)`), append(args, c.P, c.K, c.I)
		} else {
			where, args = append(where, `(`+sortKey+`, `+sortID+`) < (?, ?)`), append(args, c.K, c.I)
		}
	}
	limit := lq.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	order := sortKey + ` DESC, ` + sortID + ` DESC`
	if pinnedFirst {
		order = `t.pinned DESC, t.sort_key DESC, t.id DESC`
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+threadCols+` FROM `+from+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY `+order+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &ThreadPage{Threads: []mailapi.ThreadSummary{}}
	var last *threadRow
	n := 0
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		n++
		if n > limit {
			c := encodeCursor(cursor{P: b2i(last.Pinned && pinnedFirst), K: listKey(lq.View, &last.ThreadSummary), I: last.ID})
			if !pinnedFirst {
				c = encodeCursor(cursor{K: listKey(lq.View, &last.ThreadSummary), I: last.ID})
			}
			page.NextCursor = &c
			break
		}
		page.Threads = append(page.Threads, t.ThreadSummary)
		last = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return page, s.fillSentTo(ctx, userID, page.Threads)
}

// fillSentTo adds the recipients to conversations stored before the Hub kept them.
func (s *Service) fillSentTo(ctx context.Context, userID string, threads []mailapi.ThreadSummary) error {
	missing := map[string]*mailapi.ThreadSummary{}
	var ids []string
	for i := range threads {
		if t := &threads[i]; t.SentMessageID != "" && t.SentTo == nil {
			missing[t.SentMessageID] = t
			ids = append(ids, t.SentMessageID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT m.id, m.to_json, m.cc_json, m.bcc_json FROM mail_messages m
		WHERE m.id IN (`+placeholders(len(ids))+`) AND +m.user_id = ?`, append(anyArgs(ids), userID)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, to, cc, bcc string
		if err := rows.Scan(&id, &to, &cc, &bcc); err != nil {
			return err
		}
		missing[id].SentTo = sentTo(parseList[mailapi.Address](to), parseList[mailapi.Address](cc), parseList[mailapi.Address](bcc))
	}
	return rows.Err()
}

func (s *Service) hListThreads(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	page, err := s.listThreads(r.Context(), p.UserID, listQuery{View: q.Get("view"), Q: q.Get("q"), Space: q.Get("space"),
		Mailbox: q.Get("mailbox"), Split: q.Get("split"), Cursor: q.Get("cursor"), Limit: limit,
		Sort: q.Get("sort"), Order: q.Get("order"), Unit: q.Get("unit"), Filter: splitFilter(q.Get("filter"))})
	if err != nil {
		return err
	}
	// Lists are refetched on every reconnect, foreground and backfill tick:
	// an unchanged page answers 304.
	return httpx.OKRevalidated(w, r, page)
}

// ─── thread detail & messages ───

// ThreadDetail implements mailapi.Core.
func (s *Service) ThreadDetail(ctx context.Context, userID, threadID string) (mailapi.ThreadDetail, error) {
	var out mailapi.ThreadDetail
	t, err := s.loadThread(ctx, s.d.Store.R, userID, threadID)
	if err != nil {
		return out, err
	}
	// Headers are not part of a Message: the rows are read without them.
	msgs, err := s.threadMessageRows(ctx, s.d.Store.R, userID, []string{threadID})
	if err != nil {
		return out, err
	}
	reps, _ := dedupe(msgs)
	ids := make([]string, len(reps))
	for i, m := range reps {
		ids[i] = m.ID
	}
	atts, err := s.loadAttachments(ctx, s.d.Store.R, ids)
	if err != nil {
		return out, err
	}
	if err := s.addMarks(ctx, s.d.Store.R, userID, reps); err != nil {
		return out, err
	}
	out.Thread = t.ThreadSummary
	out.Messages = make([]mailapi.Message, 0, len(reps))
	for _, m := range reps {
		out.Messages = append(out.Messages, m.api(atts[m.ID]))
	}
	s.addBrands(ctx, userID, reps, out.Messages)
	if err := s.decorateReactions(ctx, s.d.Store.R, userID, out.Messages); err != nil {
		return out, err
	}
	if err := s.addOutlookReactions(ctx, s.d.Store.R, out.Messages); err != nil {
		return out, err
	}
	s.noteBare(userID, out.Messages)
	return out, nil
}

func (s *Service) hThread(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	d, err := s.ThreadDetail(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Thread")
	}
	s.readAhead(r.Context(), p.UserID, d.Messages)
	return httpx.OK(w, struct {
		mailapi.ThreadDetail
		NewestBody *MessageBody `json:"newestBody,omitempty"`
	}{d, s.newestBody(r.Context(), p.UserID, d.Messages)})
}

// inlineBodyMax is the stored size up to which the newest body travels with
// the thread. A larger one takes long enough to prepare that it would hold up
// the thread itself; the client asks for it separately, as before.
const inlineBodyMax = 128 << 10

// newestBody returns the body of the thread's newest message (drafts aside)
// when it can be had without waiting: it is stored already and small.
// Opening a conversation then needs one request instead of two (D-024). nil
// otherwise.
func (s *Service) newestBody(ctx context.Context, userID string, msgs []mailapi.Message) *MessageBody {
	var newest *mailapi.Message
	for i := len(msgs) - 1; i >= 0; i-- {
		if !msgs[i].IsDraft {
			newest = &msgs[i]
			break
		}
	}
	if newest == nil || newest.BodyState != "available" {
		return nil
	}
	if st, err := os.Stat(s.blobPath(userID, newest.ID, "json")); err != nil || st.Size() > inlineBodyMax {
		return nil
	}
	b, err := s.messageBody(ctx, userID, newest.ID, "")
	if err != nil {
		return nil
	}
	return b
}

// Message implements mailapi.Core.
func (s *Service) Message(ctx context.Context, userID, messageID string) (mailapi.Message, error) {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, messageID)
	if err != nil {
		return mailapi.Message{}, err
	}
	atts, err := s.loadAttachments(ctx, s.d.Store.R, []string{m.ID})
	if err != nil {
		return mailapi.Message{}, err
	}
	if err := s.addMarks(ctx, s.d.Store.R, userID, []*msgRow{m}); err != nil {
		return mailapi.Message{}, err
	}
	list := []mailapi.Message{m.api(atts[m.ID])}
	if err := s.decorateReactions(ctx, s.d.Store.R, userID, list); err != nil {
		return mailapi.Message{}, err
	}
	if err := s.addOutlookReactions(ctx, s.d.Store.R, list); err != nil {
		return mailapi.Message{}, err
	}
	s.noteBare(userID, list)
	return list[0], nil
}

func (s *Service) hMessage(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	m, err := s.Message(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Message")
	}
	return httpx.OK(w, m)
}

func notFound(err error, what string) error {
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NotFound(what)
	}
	return err
}

// ─── counts ───

// counts answers GET /counts. It runs after every burst of changes on every
// client, so each number comes from an index made for it and nothing here
// grows with the mailbox beyond the rows it counts:
//   - the inbox, its categories and the Screener: one pass over the covering
//     index mail_threads_counts;
//   - starred, snoozed, follow-ups, spam: their partial indexes;
//   - unread per mailbox: the partial index mail_messages_inbox_unread;
//   - tags: mail_thread_labels.
//
// A space or mailbox filter that names all of the user's mailboxes is no
// filter. A real one adds a probe per counted thread.
func (s *Service) counts(ctx context.Context, userID, space, mailbox string) (*Counts, error) {
	out := &Counts{Views: map[string]CountPair{}, Splits: map[string]CountPair{}, Mailboxes: map[string]MailboxCount{}, Tags: map[string]CountPair{}}
	mbx, err := s.filterMailboxes(ctx, userID, space, mailbox)
	if err != nil {
		return nil, err
	}
	q := s.d.Store.R
	all, err := s.listMailboxRows(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	if len(mbx) > 0 {
		in := map[string]bool{}
		for _, id := range mbx {
			in[id] = true
		}
		covers := true
		for _, m := range all {
			covers = covers && in[m.ID]
		}
		if covers {
			mbx = nil
		}
	}
	filter := func(msgCond string) (string, []any) {
		if mbx == nil {
			return ``, nil
		}
		c, a := mailboxFilterCond(mbx, msgCond)
		return ` AND ` + c, a
	}
	count := func(cond, msgCond string, args ...any) (CountPair, error) {
		fc, fa := filter(msgCond)
		var p CountPair
		err := q.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(t.unread_count > 0), 0) FROM mail_threads t WHERE t.user_id = ? AND `+cond+fc,
			append(append([]any{userID}, args...), fa...)...).Scan(&p.Total, &p.Unread)
		return p, err
	}

	// Inbox, categories, Screener.
	for _, c := range []string{"people", "notifications", "newsletters"} {
		out.Splits[c] = CountPair{}
	}
	inbox, inboxMsg, _, _ := s.viewCond(ctx, userID, "inbox", "")
	{
		fc, fa := filter(inboxMsg)
		rows, err := q.QueryContext(ctx, `SELECT t.screened, t.category, COUNT(*), COALESCE(SUM(t.unread_count > 0), 0)
			FROM mail_threads t INDEXED BY mail_threads_counts
			WHERE t.user_id = ? AND t.in_inbox = 1 AND t.snoozed_until IS NULL`+fc+` GROUP BY t.screened, t.category`,
			append([]any{userID}, fa...)...)
		if err != nil {
			return nil, err
		}
		var in, scr CountPair
		for rows.Next() {
			var screened bool
			var c string
			var p CountPair
			if err := rows.Scan(&screened, &c, &p.Total, &p.Unread); err != nil {
				rows.Close()
				return nil, err
			}
			if screened {
				scr.Total, scr.Unread = scr.Total+p.Total, scr.Unread+p.Unread
				continue
			}
			in.Total, in.Unread = in.Total+p.Total, in.Unread+p.Unread
			if validCategory(c) {
				out.Splits[c] = p
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out.Views["inbox"], out.Views["screener"] = in, scr
	}
	for _, v := range []string{"starred", "snoozed", "followups", "spam"} {
		cond, msgCond, args, err := s.viewCond(ctx, userID, v, "")
		if err != nil {
			return nil, err
		}
		if out.Views[v], err = count(cond, msgCond, args...); err != nil {
			return nil, err
		}
	}
	splits, err := s.listSplits(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, sp := range splits {
		if sp.Builtin || !sp.Enabled {
			continue
		}
		if sp.Sidebar() {
			c, a, err := s.savedSearchCond(ctx, userID, sp.ID)
			if err != nil {
				continue
			}
			if out.Splits[sp.ID], err = count(c, ``, a...); err != nil {
				return nil, err
			}
			continue
		}
		cs, err := s.compileSearch(ctx, userID, sp.Query)
		if err != nil {
			continue
		}
		c, a := searchThreadCond(cs, userID)
		if out.Splits[sp.ID], err = count(inbox+` AND `+c, inboxMsg, a...); err != nil {
			return nil, err
		}
	}

	// Unread inbox conversations per mailbox (never filtered).
	for _, m := range all {
		out.Mailboxes[m.ID] = MailboxCount{}
	}
	rows, err := q.QueryContext(ctx, `SELECT m.mailbox_id, COUNT(DISTINCT m.thread_id)
		FROM mail_messages m INDEXED BY mail_messages_inbox_unread CROSS JOIN mail_threads t ON t.id = m.thread_id
		WHERE m.user_id = ? AND m.in_inbox = 1 AND m.seen = 0 AND m.draft = 0 AND m.deleting = 0
		AND t.snoozed_until IS NULL AND t.screened = 0 GROUP BY m.mailbox_id`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.Mailboxes[id] = MailboxCount{InboxUnread: n}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Tags.
	tagIDs, err := queryStrings(ctx, q, `SELECT id FROM mail_tags WHERE user_id = ?`, userID)
	if err != nil || len(tagIDs) == 0 {
		return out, err
	}
	var tagQ string
	targs := anyArgs(tagIDs)
	if mbx == nil {
		tagQ = `SELECT tl.label_id, COUNT(*), COALESCE(SUM(t.unread_count > 0), 0)
			FROM mail_thread_labels tl CROSS JOIN mail_threads t ON t.id = tl.thread_id
			WHERE tl.label_id IN (` + placeholders(len(tagIDs)) + `) AND t.in_all = 1 GROUP BY tl.label_id`
	} else {
		tagQ = `SELECT mt.tag_id, COUNT(DISTINCT t.id), COUNT(DISTINCT CASE WHEN t.unread_count > 0 THEN t.id END)
			FROM mail_message_tags mt CROSS JOIN mail_messages m ON m.id = mt.message_id CROSS JOIN mail_threads t ON t.id = m.thread_id
			WHERE mt.tag_id IN (` + placeholders(len(tagIDs)) + `) AND m.deleting = 0 AND t.in_all = 1
			AND m.mailbox_id IN (` + placeholders(len(mbx)) + `) GROUP BY mt.tag_id`
		targs = append(targs, anyArgs(mbx)...)
	}
	rows, err = q.QueryContext(ctx, tagQ, targs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var p CountPair
		if err := rows.Scan(&id, &p.Total, &p.Unread); err != nil {
			rows.Close()
			return nil, err
		}
		out.Tags[id] = p
	}
	rows.Close()
	return out, rows.Err()
}

func (s *Service) hCounts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	c, err := s.counts(r.Context(), p.UserID, r.URL.Query().Get("space"), r.URL.Query().Get("mailbox"))
	if err != nil {
		return err
	}
	return httpx.OKRevalidated(w, r, c)
}

// ─── search suggestions ───

func quoteIfNeeded(v string) string {
	if strings.ContainsAny(v, " \t\"()") {
		return `"` + strings.ReplaceAll(v, `"`, ``) + `"`
	}
	return v
}

func (s *Service) suggest(ctx context.Context, userID, q string) ([]SearchSuggestion, error) {
	field, prefix, start := query.LastToken(q)
	base := q[:start]
	lp := strings.ToLower(prefix)
	out := []SearchSuggestion{}
	add := func(kind, label, token string) {
		if len(out) < 12 {
			out = append(out, SearchSuggestion{Kind: kind, Label: label, Insert: base + token + " "})
		}
	}
	contacts := func(op string) error {
		if lp == "" && op == "from" && field == "" {
			return nil
		}
		cs, err := s.searchContacts(ctx, userID, lp, 6)
		if err != nil {
			return err
		}
		for _, c := range cs {
			for _, e := range c.Emails {
				label := e
				if c.Name != "" {
					label = c.Name + " <" + e + ">"
				}
				add("contact", label, op+":"+e)
				break
			}
		}
		return nil
	}
	switch field {
	case "from", "to", "cc", "bcc":
		return out, contacts(field)
	case "in":
		for _, r := range []string{"inbox", "sent", "archive", "drafts", "trash", "spam", "all"} {
			if strings.HasPrefix(r, lp) {
				add("folder", r, "in:"+r)
			}
		}
		fs, err := s.listFolderRows(ctx, s.d.Store.R, userID, "")
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, f := range fs {
			if f.Role != "custom" || seen[strings.ToLower(f.Path)] {
				continue
			}
			if strings.Contains(strings.ToLower(f.Path), lp) {
				seen[strings.ToLower(f.Path)] = true
				add("folder", f.Path, "in:"+quoteIfNeeded(f.Path))
			}
		}
		return out, nil
	case "tag":
		tags, err := s.listTags(ctx, userID)
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			if strings.Contains(strings.ToLower(t.Name), lp) {
				add("tag", t.Name, "tag:"+quoteIfNeeded(t.Name))
			}
		}
		return out, nil
	case "mailbox":
		ms, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if strings.Contains(strings.ToLower(m.Email), lp) {
				add("operator", m.Email, "mailbox:"+m.Email)
			}
		}
		return out, nil
	case "space":
		sp, err := s.listSpaces(ctx, userID)
		if err != nil {
			return nil, err
		}
		for _, x := range sp {
			if strings.Contains(strings.ToLower(x.Name), lp) {
				add("operator", x.Name, "space:"+quoteIfNeeded(x.Name))
			}
		}
		return out, nil
	case "":
		if lp == "" {
			return out, nil
		}
		ops := append([]string(nil), query.Operators...)
		sort.Strings(ops)
		for _, op := range ops {
			if strings.HasPrefix(op, lp) && op != lp {
				out = append(out, SearchSuggestion{Kind: "operator", Label: op, Insert: base + opInsert(op)})
			}
		}
		return out, contacts("from")
	}
	ops := append([]string(nil), query.Operators...)
	sort.Strings(ops)
	for _, op := range ops {
		if strings.HasPrefix(op, field+":"+lp) {
			out = append(out, SearchSuggestion{Kind: "operator", Label: op, Insert: base + opInsert(op)})
		}
	}
	return out, nil
}

func opInsert(op string) string {
	if strings.HasSuffix(op, ":") {
		return op
	}
	return op + " "
}

func (s *Service) hSuggest(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	out, err := s.suggest(r.Context(), p.UserID, r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"suggestions": out})
}

// ─── thread lookup (direct mode) ───

// ThreadLookup is protocol ThreadLookup.
type ThreadLookup struct {
	ThreadID  string `json:"threadId"`
	MessageID string `json:"messageId"`
}

// lookupThread resolves a Message-ID header to this engine's thread and
// message (notifications carry the header; IDs differ per engine).
func (s *Service) lookupThread(ctx context.Context, userID, header string) (*ThreadLookup, error) {
	key := normMsgID(header)
	if key == "" {
		return nil, mailapi.ErrNotFound
	}
	var out ThreadLookup
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT m.thread_id, m.id FROM mail_messages m JOIN mail_threads t ON t.id = m.thread_id
		WHERE m.user_id = ? AND m.mark_key = ? AND m.deleting = 0 ORDER BY m.in_inbox DESC, m.n LIMIT 1`, userID, key).Scan(&out.ThreadID, &out.MessageID)
	if isNoRows(err) {
		return nil, mailapi.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) hThreadLookup(w http.ResponseWriter, r *http.Request) error {
	h := r.URL.Query().Get("messageIdHeader")
	if strings.TrimSpace(h) == "" {
		return httpx.BadRequest("messageIdHeader is required")
	}
	userID := httpx.MustPrincipal(r).UserID
	out, err := s.lookupThread(r.Context(), userID, h)
	if errors.Is(err, mailapi.ErrNotFound) {
		// Asked about mail this engine has not seen: a notification from the
		// Hub was tapped before the local sync caught up. Sync now (the next
		// lookup then finds it) instead of waiting for the next poll.
		s.wakeUser(r.Context(), userID)
	}
	if err != nil {
		return notFound(err, "Thread")
	}
	return httpx.OK(w, out)
}
