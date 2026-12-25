package mail

import (
	"context"
	"database/sql"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
)

// List power (batch 2G, capability "listPower"): GET /threads takes sort,
// order, filter and unit. See docs/dev/private/CONTRACT-2G.md.

var quickFilters = map[string]bool{"unread": true, "flagged": true, "attachments": true, "tome": true, "vip": true}

// splitFilter splits the filter parameter (comma separated).
func splitFilter(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// normalize validates the list power parameters (400 for a bad value) and
// reduces them to their canonical form: defaults become "", filters are
// deduplicated and sorted.
func (lq *listQuery) normalize() error {
	switch lq.Sort {
	case "", "date":
		lq.Sort = ""
	case "from", "subject", "size":
	default:
		return httpx.BadRequest("sort must be date, from, subject or size")
	}
	switch lq.Order {
	case "", "desc":
		lq.Order = ""
	case "asc":
	default:
		return httpx.BadRequest("order must be desc or asc")
	}
	switch lq.Unit {
	case "", "thread":
		lq.Unit = ""
	case "message":
	default:
		return httpx.BadRequest("unit must be thread or message")
	}
	seen := map[string]bool{}
	var fs []string
	for _, f := range lq.Filter {
		f = strings.TrimSpace(f)
		if !quickFilters[f] {
			return httpx.BadRequest("Unknown filter %q (unread, flagged, attachments, tome, vip)", f)
		}
		if !seen[f] {
			seen[f] = true
			fs = append(fs, f)
		}
	}
	lq.Filter = fs
	return nil
}

// customOrder reports an order other than newest first.
func (lq listQuery) customOrder() bool { return lq.Sort != "" || lq.Order != "" }

// tag names the list a cursor belongs to ("" for the default list).
func (lq listQuery) tag() string {
	if !lq.customOrder() && lq.Unit == "" {
		return ""
	}
	s := lq.Sort
	if s == "" {
		s = "date"
	}
	o := lq.Order
	if o == "" {
		o = "desc"
	}
	return s + ":" + o + ":" + lq.Unit
}

// filterConds returns the conditions of the quick filters, on thread columns
// (alias t) or, for message lists, on message columns (alias m).
func (s *Service) filterConds(ctx context.Context, userID string, filters []string, msg bool) (conds []string, args []any, err error) {
	for _, f := range filters {
		switch f {
		case "unread":
			if msg {
				conds = append(conds, `m.seen = 0`)
			} else {
				conds = append(conds, `t.unread_count > 0`)
			}
		case "flagged":
			if msg {
				conds = append(conds, `m.flagged = 1`)
			} else {
				conds = append(conds, `t.flagged = 1`)
			}
		case "attachments":
			if msg {
				conds = append(conds, `m.has_attachments = 1`)
			} else {
				conds = append(conds, `t.has_attachments = 1`)
			}
		case "vip":
			conds = append(conds, `t.is_vip = 1`)
		case "tome":
			mine, err := s.myAddresses(ctx, s.d.Store.R, userID)
			if err != nil {
				return nil, nil, err
			}
			var list []string
			for a := range mine {
				list = append(list, a)
			}
			if len(list) == 0 {
				conds = append(conds, `0`)
				continue
			}
			in := placeholders(len(list))
			one := func(a string) string {
				return `(EXISTS (SELECT 1 FROM json_each(` + a + `.to_json) je WHERE lower(json_extract(je.value, '$.email')) IN (` + in + `))
					OR EXISTS (SELECT 1 FROM json_each(` + a + `.cc_json) je WHERE lower(json_extract(je.value, '$.email')) IN (` + in + `)))`
			}
			if msg {
				conds = append(conds, one("m"))
				args = append(args, anyArgs(list)...)
				args = append(args, anyArgs(list)...)
			} else {
				conds = append(conds, `EXISTS (SELECT 1 FROM mail_messages fm WHERE fm.thread_id = t.id AND +fm.user_id = ? AND fm.deleting = 0
					AND fm.draft = 0 AND `+one("fm")+`)`)
				args = append(args, userID)
				args = append(args, anyArgs(list)...)
				args = append(args, anyArgs(list)...)
			}
		}
	}
	return conds, args, nil
}

// orderTerm is one column of a list's order; val is the cursor's value.
type orderTerm struct {
	expr string
	desc bool
	val  any
}

// keysetAfter returns the condition for the rows after the cursor row.
func keysetAfter(ts []orderTerm) (string, []any) {
	var ors []string
	var args []any
	for i := range ts {
		var parts []string
		for j := 0; j < i; j++ {
			parts = append(parts, ts[j].expr+` = ?`)
			args = append(args, ts[j].val)
		}
		op := ` > ?`
		if ts[i].desc {
			op = ` < ?`
		}
		parts = append(parts, ts[i].expr+op)
		args = append(args, ts[i].val)
		ors = append(ors, `(`+strings.Join(parts, ` AND `)+`)`)
	}
	return `(` + strings.Join(ors, ` OR `) + `)`, args
}

func orderBy(ts []orderTerm) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = t.expr + ` ASC`
		if t.desc {
			parts[i] = t.expr + ` DESC`
		}
	}
	return strings.Join(parts, `, `)
}

// extraScan appends one more destination to a scan.
type extraScan struct {
	scanner
	extra any
}

func (e extraScan) Scan(dest ...any) error { return e.scanner.Scan(append(dest, e.extra)...) }

const (
	senderSortExpr  = `lower(coalesce(nullif(json_extract(t.last_from, '$.name'), ''), json_extract(t.last_from, '$.email'), ''))`
	msgSenderExpr   = `lower(coalesce(nullif(m.from_name, ''), m.from_email, ''))`
	msgSubjectExpr0 = `lower(trim(m.subject))`
)

// msgSubjectExpr strips two Re:/Fwd: prefixes in SQL (threads keep an exact key).
func msgSubjectExpr() string {
	strip := func(x string) string {
		return `CASE WHEN substr(` + x + `,1,3) IN ('re:','fw:','aw:','wg:','sv:') THEN trim(substr(` + x + `,4))
			WHEN substr(` + x + `,1,4) = 'fwd:' THEN trim(substr(` + x + `,5))
			WHEN substr(` + x + `,1,5) = 'antw:' THEN trim(substr(` + x + `,6)) ELSE ` + x + ` END`
	}
	return strip(strip(msgSubjectExpr0))
}

// listThreadsOrdered lists threads in an order other than newest first.
func (s *Service) listThreadsOrdered(ctx context.Context, lq listQuery, from string, where []string, args []any, sortKey, sortID string, pinnedFirst bool) (*ThreadPage, error) {
	desc := lq.Order != "asc"
	var ts []orderTerm
	if pinnedFirst {
		ts = append(ts, orderTerm{expr: `t.pinned`, desc: true})
	}
	primary := -1 // index of the primary term when it is not the sort key
	switch lq.Sort {
	case "from":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: senderSortExpr, desc: desc})
	case "subject":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: `t.sort_subject`, desc: desc})
	case "size":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: `t.size`, desc: desc})
	}
	ts = append(ts, orderTerm{expr: sortKey, desc: lq.Sort == "" && desc || lq.Sort != ""}, orderTerm{expr: sortID, desc: desc})
	return s.pageOrdered(ctx, lq, ts, primary, pinnedFirst, from, where, args, false)
}

// pageOrdered runs an ordered list query (threads or messages) and pages it
// with a cursor over ts.
func (s *Service) pageOrdered(ctx context.Context, lq listQuery, ts []orderTerm, primary int, pinnedFirst bool, from string, where []string, args []any, messages bool) (*ThreadPage, error) {
	limit := lq.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	tag := lq.tag()
	if lq.Cursor != "" {
		c, err := decodeCursor(lq.Cursor)
		if err != nil || c.T != tag {
			return nil, httpx.BadRequest("Invalid cursor")
		}
		i := 0
		if pinnedFirst {
			ts[0].val = c.P
			i = 1
		}
		if primary >= 0 {
			if lq.Sort == "size" {
				ts[primary].val = c.N
			} else {
				ts[primary].val = c.V
			}
			i = primary + 1
		}
		ts[i].val, ts[i+1].val = c.S, c.I
		w, a := keysetAfter(ts)
		where, args = append(where, w), append(args, a...)
	}
	sel := threadCols
	var extra any
	if messages {
		sel = messageListCols
	}
	if primary >= 0 {
		sel += `, ` + ts[primary].expr
		if lq.Sort == "size" {
			extra = new(int64)
		} else {
			extra = new(string)
		}
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+sel+` FROM `+from+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY `+orderBy(ts)+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &ThreadPage{Threads: []mailapi.ThreadSummary{}}
	var last *mailapi.ThreadSummary
	var lastPinned bool
	var lastVal string
	var lastNum int64
	n := 0
	for rows.Next() {
		var sc scanner = rows
		if extra != nil {
			sc = extraScan{rows, extra}
		}
		var sum mailapi.ThreadSummary
		var pinned bool
		if messages {
			sum, err = scanMessageRow(sc)
		} else {
			var t *threadRow
			if t, err = scanThread(sc); err == nil {
				sum = t.ThreadSummary
			}
		}
		if err != nil {
			return nil, err
		}
		pinned = sum.Pinned
		n++
		if n > limit {
			c := cursor{T: tag, I: rowID(last, messages), S: last.SortKey}
			if !messages {
				c.S = listKey(lq.View, last)
			}
			if pinnedFirst && lastPinned {
				c.P = 1
			}
			c.V, c.N = lastVal, lastNum
			enc := encodeCursor(c)
			page.NextCursor = &enc
			break
		}
		page.Threads = append(page.Threads, sum)
		last, lastPinned = &page.Threads[len(page.Threads)-1], pinned
		switch v := extra.(type) {
		case *int64:
			lastNum = *v
		case *string:
			lastVal = *v
		}
	}
	return page, rows.Err()
}

func rowID(t *mailapi.ThreadSummary, messages bool) string {
	if messages {
		return t.MessageID
	}
	return t.ID
}

// ─── message lists (unit=message) ───

const messageListCols = `m.id, m.thread_id, m.subject, m.snippet, m.from_name, m.from_email, m.seen, m.flagged, m.has_attachments, m.size,
	m.received_at, m.mailbox_id, m.in_inbox,
	(SELECT json_group_array(mf.folder_id) FROM mail_message_folders mf WHERE mf.message_id = m.id),
	t.tag_ids, t.pinned, t.muted, t.snoozed_until, t.follow_up_at, t.category, t.is_vip, t.screened, t.notify_replies,
	t.flag_color, t.flag_due_at, t.thread_color,
	m.to_json, m.cc_json, m.bcc_json, m.warnings, m.outgoing, m.draft, COALESCE((SELECT mk.ai_check FROM mail_marks mk WHERE mk.user_id = m.user_id AND mk.message_id_header = m.mark_key), ''),
	COALESCE((SELECT mk.marked_safe FROM mail_marks mk WHERE mk.user_id = m.user_id AND mk.message_id_header = m.mark_key), 0)`

// scanMessageRow reads a row of messageListCols as a ThreadSummary of one
// message: id is the conversation, messageId the message; the conversation's
// tags, pin, mute, snooze and follow-up are carried along.
func scanMessageRow(sc scanner) (mailapi.ThreadSummary, error) {
	var t mailapi.ThreadSummary
	var fromName, fromEmail, mailbox, folders, tags, to, cc, bcc, warnings, aiCheck string
	var seen, flagged, outgoing, draft, safe bool
	var snoozed, follow, flagDue sql.NullString
	var flagColor, color sql.NullInt64
	err := sc.Scan(&t.MessageID, &t.ID, &t.Subject, &t.Snippet, &fromName, &fromEmail, &seen, &flagged, &t.HasAttachments, &t.Size,
		&t.LastMessageAt, &mailbox, &t.InInbox, &folders, &tags, &t.Pinned, &t.Muted, &snoozed, &follow, &t.Category, &t.IsVIP,
		&t.Screened, &t.NotifyReplies, &flagColor, &flagDue, &color,
		&to, &cc, &bcc, &warnings, &outgoing, &draft, &aiCheck, &safe)
	if err != nil {
		return t, err
	}
	if outgoing {
		t.SentTo = sentTo(parseList[mailapi.Address](to), parseList[mailapi.Address](cc), parseList[mailapi.Address](bcc))
	}
	if !outgoing && !draft {
		t.Risk = phish.Verdict(parseJSON[[]mailapi.SecurityWarning](warnings), parseAICheck(aiCheck), safe)
	}
	from := mailapi.Address{Name: fromName, Email: fromEmail}
	t.Participants, t.LastFrom = []mailapi.Address{from}, from
	t.MessageCount = 1
	if !seen {
		t.UnreadCount = 1
	}
	t.SortKey = t.LastMessageAt
	t.MailboxIDs = []string{mailbox}
	t.FolderIDs = nonNil(parseJSON[[]string](folders))
	t.TagIDs = nonNil(parseJSON[[]string](tags))
	if color.Valid {
		c := int(color.Int64)
		t.Color = &c
	}
	t.Flagged = flagged
	if flagged {
		if flagColor.Valid {
			c := int(flagColor.Int64)
			t.FlagColor = &c
		}
		t.FlagDueAt = strOrEmpty(flagDue)
	}
	t.SnoozedUntil, t.FollowUpAt = strOrEmpty(snoozed), strOrEmpty(follow)
	if t.Category == "" {
		t.Category = "people"
	}
	return t, nil
}

// messageViewCond returns the message-level condition of a view (alias m).
func (s *Service) messageViewCond(ctx context.Context, userID string, lq listQuery, msgCond string) (string, []any, error) {
	live := `m.in_trash = 0 AND m.in_spam = 0`
	switch lq.View {
	case "inbox", "starred", "sent", "archive", "spam", "trash", "screener":
		return msgCond, nil, nil
	case "all":
		return live, nil, nil
	case "search":
		cs, err := s.compileSearch(ctx, userID, lq.Q)
		if err != nil {
			return "", nil, queryError(err)
		}
		c, a := `(`+cs.expr+`)`, cs.args
		if !cs.includesJunk {
			c += ` AND ` + live
		}
		return c, a, nil
	}
	if id, ok := strings.CutPrefix(lq.View, "saved:"); ok {
		var q string
		if err := s.d.Store.R.QueryRowContext(ctx, `SELECT query FROM mail_splits WHERE user_id = ? AND id = ? AND builtin = 0 AND placement = 'sidebar'`,
			userID, id).Scan(&q); err != nil {
			return "", nil, httpx.NotFound("Saved search")
		}
		cs, err := s.compileSearch(ctx, userID, q)
		if err != nil {
			return "", nil, queryError(err)
		}
		c, a := `(`+cs.expr+`)`, cs.args
		if !cs.includesJunk {
			c += ` AND ` + live
		}
		return c, a, nil
	}
	if id, tag, ok := labelView(lq.View); ok {
		if tag {
			return `m.id IN (SELECT message_id FROM mail_message_tags WHERE tag_id = ?) AND ` + live, []any{id}, nil
		}
		return msgCond, []any{id}, nil
	}
	return "", nil, httpx.BadRequest("Unknown view %q", lq.View)
}

// listMessages is the thread list with one row per message (conversations off).
func (s *Service) listMessages(ctx context.Context, userID string, lq listQuery) (*ThreadPage, error) {
	cond, msgCond, cargs, err := s.viewCond(ctx, userID, lq.View, lq.Q)
	if err != nil {
		return nil, err
	}
	mc, margs, err := s.messageViewCond(ctx, userID, lq, msgCond)
	if err != nil {
		return nil, err
	}
	from := `mail_messages m JOIN mail_threads t ON t.id = m.thread_id`
	where := []string{`+m.user_id = ?`, `m.deleting = 0`, `m.draft = 0`, `+t.user_id = ?`}
	args := []any{userID, userID}
	_, _, isLabel := labelView(lq.View)
	if !isLabel && lq.View != "search" && !strings.HasPrefix(lq.View, "saved:") {
		// The thread condition is only needed where it says more than the message's own (the Inbox: not snoozed, not screened).
		where, args = append(where, cond), append(args, cargs...)
	}
	where, args = append(where, mc), append(args, margs...)
	mbx, err := s.filterMailboxes(ctx, userID, lq.Space, lq.Mailbox)
	if err != nil {
		return nil, err
	}
	if mbx, err = s.narrowFilter(ctx, userID, mbx); err != nil {
		return nil, err
	}
	if mbx != nil {
		if len(mbx) == 0 {
			where = append(where, `0`)
		} else {
			where, args = append(where, `m.mailbox_id IN (`+placeholders(len(mbx))+`)`), append(args, anyArgs(mbx)...)
		}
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
	fconds, fargs, err := s.filterConds(ctx, userID, lq.Filter, true)
	if err != nil {
		return nil, err
	}
	where, args = append(where, fconds...), append(args, fargs...)
	pinnedFirst := lq.View == "inbox"
	desc := lq.Order != "asc"
	var ts []orderTerm
	if pinnedFirst {
		ts = append(ts, orderTerm{expr: `t.pinned`, desc: true})
	}
	primary := -1
	switch lq.Sort {
	case "from":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: msgSenderExpr, desc: desc})
	case "subject":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: msgSubjectExpr(), desc: desc})
	case "size":
		primary = len(ts)
		ts = append(ts, orderTerm{expr: `m.size`, desc: desc})
	}
	ts = append(ts, orderTerm{expr: `m.received_at`, desc: lq.Sort == "" && desc || lq.Sort != ""}, orderTerm{expr: `m.id`, desc: desc})
	return s.pageOrdered(ctx, lq, ts, primary, pinnedFirst, from, where, args, true)
}
