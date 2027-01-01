package mail

// Search depth (batch 2H): top results by relevance, searching at the mail
// providers ("Search on server"), and every attachment across mailboxes.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/query"
	"postern/hub/internal/provider"
)

// ─── top results ───

// rankWeights are bm25 weights of mail_fts's columns: subject, sender,
// recipients, body, attachments.
const rankWeights = `10.0, 5.0, 2.0, 1.0, 1.0`

// topResults returns the best matches of q by full-text relevance (empty
// when q has no free text).
func (s *Service) topResults(ctx context.Context, userID, q, space, mailbox string, limit int) ([]mailapi.ThreadSummary, error) {
	out := []mailapi.ThreadSummary{}
	if strings.TrimSpace(q) == "" {
		return out, nil
	}
	node, err := query.Parse(q)
	if err != nil {
		return nil, queryError(err)
	}
	match := query.RankMatch(node)
	if match == "" {
		return out, nil
	}
	cs, err := s.compileSearch(ctx, userID, q)
	if err != nil {
		return nil, queryError(err)
	}
	if limit <= 0 {
		limit = 3
	}
	if limit > 10 {
		limit = 10
	}
	join := `CROSS JOIN mail_messages m ON m.n = h.rowid`
	if cs.usesThread {
		join += ` JOIN mail_threads t ON t.id = m.thread_id`
	}
	args := []any{match, userID}
	args = append(args, cs.args...)
	inner := `SELECT m.thread_id AS tid, MIN(h.score) AS score
		FROM (SELECT rowid, bm25(mail_fts, ` + rankWeights + `) AS score FROM mail_fts WHERE mail_fts MATCH ? ORDER BY score LIMIT 2000) h
		` + join + `
		WHERE +m.user_id = ? AND m.deleting = 0 AND (` + cs.expr + `) GROUP BY m.thread_id`
	where := []string{`t.user_id = ?`}
	args = append(args, userID)
	if !cs.includesJunk {
		where = append(where, `t.in_all = 1`)
	}
	mbx, err := s.filterMailboxes(ctx, userID, space, mailbox)
	if err != nil {
		return nil, err
	}
	if mbx, err = s.narrowFilter(ctx, userID, mbx); err != nil {
		return nil, err
	}
	if mbx != nil {
		c, a := mailboxFilterCond(mbx, ``)
		where, args = append(where, c), append(args, a...)
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+threadCols+` FROM (`+inner+`) r CROSS JOIN mail_threads t ON t.id = r.tid
		WHERE `+strings.Join(where, " AND ")+` ORDER BY r.score, t.sort_key DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t.ThreadSummary)
	}
	return out, rows.Err()
}

func (s *Service) hSearchTop(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	th, err := s.topResults(r.Context(), p.UserID, q.Get("q"), q.Get("space"), q.Get("mailbox"), limit)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"threads": th})
}

// ─── search on server ───

// ServerSearchMailbox is protocol ServerSearchResult.mailboxes[].
type ServerSearchMailbox struct {
	MailboxID string `json:"mailboxId"`
	Status    string `json:"status"` // searched | unsupported | failed
	Matches   int    `json:"matches,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ServerSearchResult is protocol ServerSearchResult.
type ServerSearchResult struct {
	Threads   []mailapi.ThreadSummary `json:"threads"`
	Mailboxes []ServerSearchMailbox   `json:"mailboxes"`
}

// serverSearchTimeout bounds one provider's search.
const serverSearchTimeout = 90 * time.Second

func (s *Service) serverSearch(ctx context.Context, userID, q, space, mailbox string, limit int) (*ServerSearchResult, error) {
	if strings.TrimSpace(q) == "" {
		return nil, httpx.BadRequest("q is required")
	}
	node, err := query.Parse(q)
	if err != nil {
		return nil, queryError(err)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	st := query.ServerTerms(node, query.Env{Now: s.nowUTC(), Location: time.Local})
	sq := provider.SearchQuery{Text: st.Text, From: st.From, To: st.To, Subject: st.Subject, After: st.After, Before: st.Before}
	mbx, err := s.filterMailboxes(ctx, userID, space, mailbox)
	if err != nil {
		return nil, err
	}
	if mbx == nil {
		all, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
		if err != nil {
			return nil, err
		}
		for _, m := range all {
			mbx = append(mbx, m.ID)
		}
	}
	res := &ServerSearchResult{Threads: []mailapi.ThreadSummary{}, Mailboxes: make([]ServerSearchMailbox, len(mbx))}
	refs := make([][]provider.MessageRef, len(mbx))
	var wg sync.WaitGroup
	for i, id := range mbx {
		res.Mailboxes[i] = ServerSearchMailbox{MailboxID: id, Status: "unsupported"}
		if sq.Empty() {
			continue
		}
		w, err := s.workerFor(ctx, userID, id)
		if err != nil {
			res.Mailboxes[i].Status, res.Mailboxes[i].Error = "failed", "Mailbox not found"
			continue
		}
		wg.Add(1)
		go func(i int, w *worker) {
			defer wg.Done()
			sctx, cancel := context.WithTimeout(ctx, serverSearchTimeout)
			defer cancel()
			supported := true
			err := w.interactive(sctx, true, true, func(a provider.Adapter, _ provider.Caps) error {
				sr, ok := a.(provider.Searcher)
				if !ok {
					supported = false
					return nil
				}
				got, err := sr.Search(sctx, sq, limit, w)
				refs[i] = got
				return err
			})
			mb := &res.Mailboxes[i]
			switch {
			case errors.Is(err, provider.ErrNotSupported) || err == nil && !supported:
				mb.Status = "unsupported"
			case err != nil && len(refs[i]) == 0:
				mb.Status, mb.Error = "failed", searchErrorText(err)
				s.log.Info("server search failed", "mailbox", w.id, "err", err)
			default:
				mb.Status, mb.Matches = "searched", len(refs[i])
			}
		}(i, w)
	}
	wg.Wait()

	// The matches as stored now: their threads, newest first.
	var msgIDs, threadIDs []string
	seen := map[string]bool{}
	for i, id := range mbx {
		for _, ref := range refs[i] {
			m, err := s.findByRef(ctx, s.d.Store.R, id, ref.Key())
			if err != nil || m == nil || m.Deleting {
				continue
			}
			if m.BodyState != "available" {
				msgIDs = append(msgIDs, m.ID)
			}
			if !seen[m.ThreadID] {
				seen[m.ThreadID] = true
				threadIDs = append(threadIDs, m.ThreadID)
			}
		}
	}
	includesJunk := mentionsJunk(node)
	for _, ch := range chunks(threadIDs, 400) {
		cond := `t.user_id = ? AND t.id IN (` + placeholders(len(ch)) + `)`
		if !includesJunk {
			cond += ` AND t.in_all = 1`
		}
		rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+threadCols+` FROM mail_threads t WHERE `+cond, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			t, err := scanThread(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			res.Threads = append(res.Threads, t.ThreadSummary)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sortThreadsNewest(res.Threads)
	if len(res.Threads) > limit {
		res.Threads = res.Threads[:limit]
	}
	s.fetchFoundBodies(userID, msgIDs)
	return res, nil
}

// fetchFoundBodies downloads the bodies of a few server matches in the
// background, so the next search finds their text locally.
func (s *Service) fetchFoundBodies(userID string, msgIDs []string) {
	if len(msgIDs) == 0 {
		return
	}
	if len(msgIDs) > 20 {
		msgIDs = msgIDs[:20]
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		ctx := s.background(context.Background())
		for _, id := range msgIDs {
			if ctx.Err() != nil {
				return
			}
			if _, err := s.ensureBody(ctx, userID, id); err != nil {
				s.log.Debug("server search: body", "msg", id, "err", err)
			}
		}
	}()
}

func sortThreadsNewest(ts []mailapi.ThreadSummary) {
	key := func(t mailapi.ThreadSummary) string {
		if t.SortKey != "" {
			return t.SortKey
		}
		return t.LastMessageAt
	}
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0 && (key(ts[j]) > key(ts[j-1]) || key(ts[j]) == key(ts[j-1]) && ts[j].ID > ts[j-1].ID); j-- {
			ts[j], ts[j-1] = ts[j-1], ts[j]
		}
	}
}

// searchErrorText is the short, user-facing reason a provider search failed.
func searchErrorText(err error) string {
	switch {
	case provider.IsAuthError(err):
		return "Sign-in failed"
	case errors.Is(err, context.DeadlineExceeded):
		return "No answer in time"
	}
	return "The server couldn't search"
}

func (s *Service) hSearchServer(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		Q       string `json:"q"`
		Space   string `json:"space"`
		Mailbox string `json:"mailbox"`
		Limit   int    `json:"limit"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	res, err := s.serverSearch(r.Context(), p.UserID, in.Q, in.Space, in.Mailbox, in.Limit)
	if err != nil {
		return err
	}
	return httpx.OK(w, res)
}

// ─── attachments across mailboxes ───

// AttachmentListItem is protocol AttachmentListItem.
type AttachmentListItem struct {
	mailapi.Attachment
	Kind      string          `json:"kind"`
	MessageID string          `json:"messageId"`
	ThreadID  string          `json:"threadId"`
	MailboxID string          `json:"mailboxId"`
	From      mailapi.Address `json:"from"`
	Subject   string          `json:"subject"`
	Date      string          `json:"date"`
}

// AttachmentPage is protocol AttachmentPage.
type AttachmentPage struct {
	Attachments []AttachmentListItem `json:"attachments"`
	NextCursor  *string              `json:"nextCursor"`
}

type attachmentQuery struct {
	Kind, From, Q, Space, Mailbox, Cursor string
	Limit                                 int
}

func escLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}

// kindCond is the SQL condition (alias a) for one attachment kind.
func kindCond(kind string) (string, []any, error) {
	likes := func(pats []string) (string, []any) {
		var ors []string
		var args []any
		for _, p := range pats {
			if strings.HasPrefix(p, ".") {
				ors, args = append(ors, `a.filename LIKE ? ESCAPE '\'`), append(args, "%"+escLike(p))
			} else {
				ors, args = append(ors, `a.content_type LIKE ? ESCAPE '\'`), append(args, escLike(p)+"%")
			}
		}
		return "(" + strings.Join(ors, " OR ") + ")", args
	}
	switch kind {
	case "", "all":
		return "", nil, nil
	case "other":
		var all []string
		for _, k := range query.AttachmentKinds {
			all = append(all, query.AttachmentKindPatterns(k)...)
		}
		c, a := likes(all)
		return "NOT " + c, a, nil
	}
	pats := query.AttachmentKindPatterns(kind)
	if pats == nil {
		return "", nil, httpx.BadRequest("Unknown attachment kind %q", kind)
	}
	c, a := likes(pats)
	return c, a, nil
}

func (s *Service) listAttachments(ctx context.Context, userID string, aq attachmentQuery) (*AttachmentPage, error) {
	where := []string{`a.user_id = ?`, `a.inline = 0`, notInvite, `m.deleting = 0`, `m.in_trash = 0`, `m.in_spam = 0`, `m.draft = 0`}
	args := []any{userID}
	kc, ka, err := kindCond(aq.Kind)
	if err != nil {
		return nil, err
	}
	if kc != "" {
		where, args = append(where, kc), append(args, ka...)
	}
	if f := strings.TrimSpace(aq.From); f != "" {
		p := "%" + escLike(f) + "%"
		where, args = append(where, `(m.from_email LIKE ? ESCAPE '\' OR m.from_name LIKE ? ESCAPE '\')`), append(args, p, p)
	}
	if f := strings.TrimSpace(aq.Q); f != "" {
		where, args = append(where, `a.filename LIKE ? ESCAPE '\'`), append(args, "%"+escLike(f)+"%")
	}
	mbx, err := s.filterMailboxes(ctx, userID, aq.Space, aq.Mailbox)
	if err != nil {
		return nil, err
	}
	if mbx, err = s.narrowFilter(ctx, userID, mbx); err != nil {
		return nil, err
	}
	if mbx != nil {
		if len(mbx) == 0 {
			return &AttachmentPage{Attachments: []AttachmentListItem{}}, nil
		}
		where, args = append(where, `m.mailbox_id IN (`+placeholders(len(mbx))+`)`), append(args, anyArgs(mbx)...)
	}
	if aq.Cursor != "" {
		c, err := decodeCursor(aq.Cursor)
		if err != nil {
			return nil, httpx.BadRequest("Invalid cursor")
		}
		where, args = append(where, `(m.received_at, a.id) < (?, ?)`), append(args, c.K, c.I)
	}
	limit := aq.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT a.id, a.filename, a.content_type, a.size, a.content_id, a.part, a.section,
		m.id, m.thread_id, m.mailbox_id, m.from_name, m.from_email, m.subject, m.received_at, m.message_id_header
		FROM mail_attachments a CROSS JOIN mail_messages m ON m.id = a.message_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY m.received_at DESC, a.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &AttachmentPage{Attachments: []AttachmentListItem{}}
	seen := map[string]bool{}
	n := 0
	var lastAt, lastID string
	for rows.Next() {
		var it AttachmentListItem
		var part int
		var section sql.NullString
		var msgIDHeader string
		if err := rows.Scan(&it.ID, &it.Filename, &it.ContentType, &it.Size, &it.ContentID, &part, &section,
			&it.MessageID, &it.ThreadID, &it.MailboxID, &it.From.Name, &it.From.Email, &it.Subject, &it.Date, &msgIDHeader); err != nil {
			return nil, err
		}
		n++
		if n > limit {
			c := encodeCursor(cursor{K: lastAt, I: lastID})
			page.NextCursor = &c
			break
		}
		lastAt, lastID = it.Date, it.ID
		// The same message stored in several folders lists its files once.
		if msgIDHeader != "" {
			k := msgIDHeader + "\x00" + strconv.Itoa(part) + "\x00" + it.Filename
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		it.SizeEstimated = section.Valid && section.String != ""
		it.Kind = query.AttachmentKind(it.Filename, it.ContentType)
		page.Attachments = append(page.Attachments, it)
	}
	return page, rows.Err()
}

func (s *Service) hListAttachments(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	page, err := s.listAttachments(r.Context(), p.UserID, attachmentQuery{Kind: q.Get("kind"), From: q.Get("from"), Q: q.Get("q"),
		Space: q.Get("space"), Mailbox: q.Get("mailbox"), Cursor: q.Get("cursor"), Limit: limit})
	if err != nil {
		return err
	}
	return httpx.OKRevalidated(w, r, page)
}
