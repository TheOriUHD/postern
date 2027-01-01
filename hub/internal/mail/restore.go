package mail

import (
	"context"
	"slices"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Undo that is exact to the message. Every command that moves messages (or
// changes their read state) writes down what each one looked like before and
// after (mail_undo). "command.restore" puts them back where they were, and
// only those still where the command put them: what another device or the
// server moved since stays where it is.
//
// The same journal brings back own sent replies that a delete took along when
// a client without command.restore brings the conversation back (untrashOwn).

const undoKeep = 30 * 24 * time.Hour

type undoRow struct {
	messageID             string
	before, after         []string
	seenBefore, seenAfter *bool
}

// journal records what one operation of a command changed: before holds the
// snapshots, now the same messages as they are after it.
func (s *Service) journal(tx *store.Tx, userID, commandID string, before []msgSnapshot, now map[string]*msgRow) error {
	if commandID == "" || len(before) == 0 {
		return nil
	}
	at := s.nowUTC()
	for _, snap := range before {
		m := now[snap.ID]
		if m == nil {
			continue
		}
		var seenBefore, seenAfter any
		if snap.Seen != m.Seen {
			seenBefore, seenAfter = b2i(snap.Seen), b2i(m.Seen)
		}
		// A command that touches a message twice (spam, then move) keeps
		// the first "before".
		if _, err := tx.Exec(`INSERT INTO mail_undo(user_id, command_id, message_id, folders_before, folders_after, seen_before, seen_after, at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, command_id, message_id) DO UPDATE SET folders_after = excluded.folders_after,
			seen_before = COALESCE(mail_undo.seen_before, excluded.seen_before), seen_after = COALESCE(excluded.seen_after, mail_undo.seen_after)`,
			userID, commandID, snap.ID, jsonString(nonNil(snap.FolderIDs)), jsonString(nonNil(m.FolderIDs)), seenBefore, seenAfter,
			store.FormatTime(at)); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`DELETE FROM mail_undo WHERE user_id = ? AND at < ?`, userID, store.FormatTime(at.Add(-undoKeep)))
	return err
}

func (s *Service) undoRows(ctx context.Context, q querier, where string, args ...any) ([]undoRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT message_id, folders_before, folders_after, seen_before, seen_after FROM mail_undo WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []undoRow
	for rows.Next() {
		var r undoRow
		var before, after string
		if err := rows.Scan(&r.messageID, &before, &after, &r.seenBefore, &r.seenAfter); err != nil {
			return nil, err
		}
		r.before, r.after = parseJSON[[]string](before), parseJSON[[]string](after)
		out = append(out, r)
	}
	return out, rows.Err()
}

// restoreCommand is command.restore.
func (s *Service) restoreCommand(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command) (any, error) {
	if c.CommandID == "" {
		return nil, badCmd("commandId is required")
	}
	rows, err := s.undoRows(ctx, tx, `user_id = ? AND command_id = ?`, userID, c.CommandID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && priorResult(ctx, tx, userID, c.CommandID) == nil {
		return nil, badCmd("This can no longer be undone")
	}
	n, err := s.restoreRows(ctx, tx, userID, c.ID, rows)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM mail_undo WHERE user_id = ? AND command_id = ?`, userID, c.CommandID); err != nil {
		return nil, err
	}
	return map[string]any{"restored": n}, nil
}

// difference returns the elements of a that b doesn't have.
func difference(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// stillWhere reports whether a message is still where a command that took it
// from before to after left it.
func (env *mbxEnv) stillWhere(cur []string, r undoRow) bool {
	if !env.caps.Labels {
		if sameSet(cur, r.after) {
			return true
		}
		// Archived on an account that had no Archive folder yet.
		return len(r.after) == 0 && len(env.without(cur, "archive")) == 0
	}
	for _, id := range difference(r.after, r.before) {
		if !slices.Contains(cur, id) {
			return false
		}
	}
	for _, id := range difference(r.before, r.after) {
		if slices.Contains(cur, id) {
			return false
		}
	}
	// Deleted or marked as spam since: leave it there.
	for _, id := range difference(cur, r.after) {
		if f := env.byID[id]; f != nil && (f.Role == "trash" || f.Role == "spam") {
			return false
		}
	}
	return true
}

func sameSet(a, b []string) bool {
	return len(difference(a, b)) == 0 && len(difference(b, a)) == 0
}

type restoreKey struct {
	mailbox, kind, target string
}

// restoreRows puts messages back and queues the provider operations. It
// returns how many messages it changed.
func (s *Service) restoreRows(ctx context.Context, tx *store.Tx, userID, commandID string, rows []undoRow) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.messageID
	}
	msgs, err := s.loadMessagesByIDs(ctx, tx, userID, ids)
	if err != nil {
		return 0, err
	}
	byID := make(map[string]*msgRow, len(msgs))
	for _, m := range msgs {
		byID[m.ID] = m
	}
	ops := map[restoreKey]*pendingOp{}
	var order []restoreKey
	add := func(m *msgRow, kind provider.OpKind, target string, value bool, snap msgSnapshot) {
		k := restoreKey{m.MailboxID, string(kind), target}
		if kind == provider.OpSetSeen && value {
			k.target = "read"
		}
		op := ops[k]
		if op == nil {
			op = &pendingOp{payload: opPayload{Kind: string(kind), Target: target, Value: value}}
			ops[k] = op
			order = append(order, k)
		}
		op.payload.MessageIDs = append(op.payload.MessageIDs, m.ID)
		op.revert.Messages = append(op.revert.Messages, snap)
	}
	now := store.FormatTime(s.nowUTC())
	var threads, changed, folders []string
	for _, r := range rows {
		m := byID[r.messageID]
		if m == nil || m.Deleting {
			continue
		}
		env, err := s.envFor(ctx, tx, userID, m.MailboxID)
		if err != nil {
			return 0, err
		}
		snap := snapshot(m)
		touched := false
		var exists []string // folders of before that are still there
		for _, id := range r.before {
			if env.byID[id] != nil {
				exists = append(exists, id)
			}
		}
		if !sameSet(r.before, r.after) && env.stillWhere(m.FolderIDs, r) && (len(exists) > 0 || len(r.before) == 0) {
			var next []string
			if env.caps.Labels {
				next = sortedUniq(append(difference(m.FolderIDs, difference(r.after, r.before)), difference(exists, r.after)...))
			} else {
				next = exists
			}
			if !sameSet(next, m.FolderIDs) {
				env.restoreOps(m, next, snap, add)
				m.FolderIDs, touched = next, true
				if err := s.writeFolders(tx, m.ID, next); err != nil {
					return 0, err
				}
				if err := s.writeRoleFlags(tx, m, env.roles(next, m.Draft)); err != nil {
					return 0, err
				}
			}
		}
		if r.seenBefore != nil && r.seenAfter != nil && m.Seen == *r.seenAfter && m.Seen != *r.seenBefore {
			m.Seen, touched = *r.seenBefore, true
			if _, err := tx.Exec(`UPDATE mail_messages SET seen = ?, updated_at = ? WHERE id = ?`, b2i(m.Seen), now, m.ID); err != nil {
				return 0, err
			}
			add(m, provider.OpSetSeen, "", m.Seen, snap)
		}
		if !touched {
			continue
		}
		if _, err := tx.Exec(`UPDATE mail_messages SET updated_at = ? WHERE id = ?`, now, m.ID); err != nil {
			return 0, err
		}
		threads = append(threads, m.ThreadID)
		changed = append(changed, m.ID)
		folders = append(append(folders, snap.FolderIDs...), m.FolderIDs...)
	}
	// Folders are added before others are removed (a JMAP message is always
	// in at least one mailbox).
	slices.SortStableFunc(order, func(a, b restoreKey) int {
		rank := func(k restoreKey) int {
			if k.kind == string(provider.OpRemoveLabel) {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	for _, k := range order {
		op := ops[k]
		for _, part := range chunks(op.payload.MessageIDs, 500) {
			p := *op
			p.payload.MessageIDs = part
			p.revert.Messages = nil
			for _, snap := range op.revert.Messages {
				if slices.Contains(part, snap.ID) {
					p.revert.Messages = append(p.revert.Messages, snap)
				}
			}
			if err := s.enqueueOps(ctx, tx, userID, k.mailbox, commandID, []pendingOp{p}); err != nil {
				return 0, err
			}
		}
	}
	if len(threads) == 0 {
		return 0, nil
	}
	if err := s.emitFolders(ctx, tx, userID, folders); err != nil {
		return 0, err
	}
	_, err = s.touchThreads(ctx, tx, userID, threads, changed)
	return len(uniq(changed)), err
}

// restoreOps says which provider operations take m from where it is to next.
func (env *mbxEnv) restoreOps(m *msgRow, next []string, snap msgSnapshot, add func(*msgRow, provider.OpKind, string, bool, msgSnapshot)) {
	role := func(id string) string {
		if f := env.byID[id]; f != nil {
			return f.Role
		}
		return ""
	}
	has := func(ids []string, r string) bool {
		return slices.ContainsFunc(ids, func(id string) bool { return role(id) == r })
	}
	if !env.caps.Labels {
		if len(next) == 0 {
			return
		}
		switch role(next[0]) {
		case "inbox":
			if has(m.FolderIDs, "spam") {
				add(m, provider.OpNotSpam, "", false, snap)
			} else {
				add(m, provider.OpMoveToInbox, "", false, snap)
			}
		case "trash":
			add(m, provider.OpTrash, "", false, snap)
		case "spam":
			add(m, provider.OpSpam, "", false, snap)
		default:
			add(m, provider.OpMove, next[0], false, snap)
		}
		return
	}
	adds, removes := difference(next, m.FolderIDs), difference(m.FolderIDs, next)
	if has(removes, "spam") && has(adds, "inbox") {
		// "Not spam", which the server learns from.
		add(m, provider.OpNotSpam, "", false, snap)
		drop := func(ids []string, r string) []string {
			return slices.DeleteFunc(ids, func(id string) bool { return role(id) == r })
		}
		adds, removes = drop(adds, "inbox"), drop(drop(removes, "spam"), "trash")
	}
	for _, id := range adds {
		add(m, provider.OpAddLabel, id, false, snap)
	}
	for _, id := range removes {
		add(m, provider.OpRemoveLabel, id, false, snap)
	}
}

// untrashOwn serves clients that undo a delete with a plain command (they
// move the conversation back, which leaves own sent replies alone). Of msgs,
// the ones a command moved to the trash and that eligible accepts go back
// where they were. It returns the ids handled.
func (s *Service) untrashOwn(ctx context.Context, tx *store.Tx, userID, commandID string, msgs []*msgRow,
	eligible func(env *mbxEnv, m *msgRow, before []string) bool) (map[string]bool, error) {
	done := map[string]bool{}
	var rows []undoRow
	for _, m := range msgs {
		if !m.InTrash || m.Draft {
			continue
		}
		env, err := s.envFor(ctx, tx, userID, m.MailboxID)
		if err != nil {
			return nil, err
		}
		latest, err := s.undoRows(ctx, tx, `user_id = ? AND message_id = ? ORDER BY at DESC LIMIT 1`, userID, m.ID)
		if err != nil {
			return nil, err
		}
		if len(latest) == 0 {
			continue
		}
		r := latest[0]
		trash := env.folderByRole("trash")
		if trash == "" || !slices.Contains(r.after, trash) || slices.Contains(r.before, trash) || !eligible(env, m, r.before) {
			continue
		}
		rows = append(rows, r)
		done[m.ID] = true
	}
	_, err := s.restoreRows(ctx, tx, userID, commandID, rows)
	return done, err
}

// hasRole reports whether one of the folders has a role.
func (env *mbxEnv) hasRole(ids []string, role string) bool {
	return slices.ContainsFunc(ids, func(id string) bool {
		f := env.byID[id]
		return f != nil && f.Role == role
	})
}

// ─── what thread commands act on ───

// byThread groups messages by conversation, keeping the order.
func byThread(msgs []*msgRow) [][]*msgRow {
	idx := map[string]int{}
	var out [][]*msgRow
	for _, m := range msgs {
		i, ok := idx[m.ThreadID]
		if !ok {
			i = len(out)
			idx[m.ThreadID] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], m)
	}
	return out
}

// pick chooses, per conversation, the messages a command moves. Mail in Trash
// or Spam stays there, unless the command came from that list (view), or the
// whole conversation is there, or nothing else is left to move (a client that
// doesn't say which list it is in).
func pick(msgs []*msgRow, view string, choose func([]*msgRow) []*msgRow) []*msgRow {
	fromThere := view == "trash" || view == "spam" || strings.HasSuffix(view, ":trash") || strings.HasSuffix(view, ":spam")
	var out []*msgRow
	for _, thread := range byThread(msgs) {
		live := filter(thread, func(m *msgRow) bool { return !m.InTrash && !m.InSpam && !m.Draft })
		var got []*msgRow
		if !fromThere && len(live) > 0 {
			got = choose(live)
		}
		if len(got) == 0 {
			got = choose(thread)
		}
		out = append(out, got...)
	}
	return out
}
