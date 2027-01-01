package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// cmdError is a client-visible command failure.
type cmdError struct {
	code, msg string
}

func (e *cmdError) Error() string { return e.code + ": " + e.msg }

func badCmd(msg string) error       { return &cmdError{httpx.CodeInvalidRequest, msg} }
func notFoundCmd(what string) error { return &cmdError{httpx.CodeNotFound, what + " not found"} }

func (s *Service) hCommands(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req struct {
		Commands []mailapi.Command `json:"commands"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if len(req.Commands) > 500 {
		return httpx.BadRequest("Too many commands in one batch (max 500)")
	}
	res, err := s.Exec(r.Context(), p.UserID, p.DeviceID, req.Commands)
	if err != nil {
		return err
	}
	for i := range res {
		if res[i].Error != nil {
			e := *res[i].Error
			e.Message = httpx.Localize(r, e.Message)
			res[i].Error = &e
		}
	}
	out := map[string]any{"results": res}
	// Where the change feed stands now that the batch is committed: a client
	// keeps its optimistic state until its cursor got there (and not merely
	// until its next pull, which may have been answered before the commit).
	if cursor, err := s.d.Changes.UserHead(r.Context(), p.UserID); err == nil {
		out["cursor"] = cursor
	}
	return httpx.OK(w, out)
}

// maxCommandBatch bounds how many commands share one write transaction, so
// a very large batch does not keep the only writer from the sync engine for
// too long.
const maxCommandBatch = 50

// Exec implements mailapi.Core (same semantics as POST /api/v1/commands).
//
// Commands run in order. Consecutive commands that only change local state
// share one write transaction (each inside its own savepoint, so one failing
// does not undo the others): a batch of ten costs one commit and one wait for
// the writer instead of ten. Commands that call out (the Hub from a device,
// automation) run on their own between such batches.
func (s *Service) Exec(ctx context.Context, userID, deviceID string, cmds []mailapi.Command) ([]mailapi.CommandResult, error) {
	out := make([]mailapi.CommandResult, len(cmds))
	if deviceID != "" && deviceID != "rules" { // the user's own hand
		lessons := s.spamLessons(ctx, userID, cmds)
		defer func() { s.learnSpam(ctx, userID, lessons, out) }()
	}
	for i := 0; i < len(cmds); {
		if !s.batchable(cmds[i]) {
			out[i] = s.execOne(ctx, userID, cmds[i])
			i++
			continue
		}
		j := i + 1
		for j < len(cmds) && j-i < maxCommandBatch && s.batchable(cmds[j]) {
			j++
		}
		s.execBatch(ctx, userID, cmds[i:j], out[i:j])
		i = j
	}
	return out, nil
}

// batchable reports commands that are a plain local write (applyCommand).
func (s *Service) batchable(c mailapi.Command) bool {
	if c.ID == "" || c.Type == "thread.unsubscribe" || c.Type == "invite.respond" || c.Type == "invite.propose" || c.Type == "invite.removeEvent" {
		return false
	}
	return !(s.client() && (isControlCommand(c.Type) || isFlagWithOptions(c)))
}

// clientVisible reports a failure whose result is stored and returned as is
// (the command was understood and refused); anything else is an internal
// error the client may retry.
func clientVisible(err error) bool {
	var ce *cmdError
	return errors.As(err, &ce) || errors.Is(err, mailapi.ErrNotFound)
}

// execBatch runs batchable commands in one write transaction and fills out.
func (s *Service) execBatch(ctx context.Context, userID string, cmds []mailapi.Command, out []mailapi.CommandResult) {
	bctx := withEnvCache(ctx)
	prior := make([]bool, len(cmds))
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for k, c := range cmds {
			prior[k] = false
			// Idempotency: a repeated id (an earlier request, or earlier in
			// this batch) returns the stored result.
			if p := priorResult(ctx, tx, userID, c.ID); p != nil {
				out[k], prior[k] = *p, true
				continue
			}
			var res mailapi.CommandResult
			err := tx.Nested(func() error {
				data, err := s.applyCommand(bctx, tx, userID, c)
				if err != nil {
					return err
				}
				res = cmdResult(c.ID, data, nil)
				return saveResult(tx, userID, res)
			})
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				res = cmdResult(c.ID, nil, err)
				if clientVisible(err) {
					if err := saveResult(tx, userID, res); err != nil {
						return err
					}
				} else {
					s.log.Warn("command failed", "type", c.Type, "err", err)
				}
			}
			out[k] = res
		}
		return nil
	})
	if err != nil {
		// Nothing of this batch was committed.
		s.log.Warn("command batch failed", "commands", len(cmds), "err", err)
		for k, c := range cmds {
			if !prior[k] {
				out[k] = cmdResult(c.ID, nil, err)
			}
		}
	}
}

func priorResult(ctx context.Context, q querier, userID, id string) *mailapi.CommandResult {
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT result FROM mail_commands WHERE user_id = ? AND id = ?`, userID, id).Scan(&raw); err != nil {
		return nil
	}
	var r mailapi.CommandResult
	if json.Unmarshal([]byte(raw), &r) != nil {
		return nil
	}
	return &r
}

func saveResult(tx *store.Tx, userID string, r mailapi.CommandResult) error {
	_, err := tx.Exec(`INSERT OR REPLACE INTO mail_commands(user_id, id, result, created_at) VALUES (?, ?, ?, ?)`,
		userID, r.ID, jsonString(r), store.Now())
	return err
}

func cmdResult(id string, data any, err error) mailapi.CommandResult {
	if err == nil {
		return mailapi.CommandResult{ID: id, OK: true, Data: data}
	}
	var ce *cmdError
	var he *httpx.Error
	switch {
	case errors.As(err, &ce):
		return mailapi.CommandResult{ID: id, Error: &mailapi.CommandError{Code: ce.code, Message: ce.msg}}
	case errors.As(err, &he):
		return mailapi.CommandResult{ID: id, Error: &mailapi.CommandError{Code: he.Code, Message: he.Message}}
	case errors.Is(err, mailapi.ErrNotFound):
		return mailapi.CommandResult{ID: id, Error: &mailapi.CommandError{Code: httpx.CodeNotFound, Message: "Not found"}}
	}
	return mailapi.CommandResult{ID: id, Error: &mailapi.CommandError{Code: httpx.CodeInternal, Message: "Internal error"}}
}

// execOne runs a command that is not batchable: one without an id, one that
// automation handles, or (on a device) one whose state the Hub owns.
func (s *Service) execOne(ctx context.Context, userID string, c mailapi.Command) mailapi.CommandResult {
	if c.ID == "" {
		return cmdResult(c.ID, nil, badCmd("Command id is required"))
	}
	if prior := priorResult(ctx, s.d.Store.R, userID, c.ID); prior != nil {
		return *prior
	}
	if s.client() && (isControlCommand(c.Type) || isFlagWithOptions(c)) {
		return s.execControlCommand(ctx, userID, c)
	}
	if s.cmds == nil {
		return cmdResult(c.ID, nil, badCmd("Not supported"))
	}
	data, err := s.cmds.HandleCommand(ctx, userID, c)
	res := cmdResult(c.ID, data, err)
	if err != nil && res.Error.Code == httpx.CodeInternal {
		s.log.Warn("command failed", "type", c.Type, "err", err)
		return res
	}
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error { return saveResult(tx, userID, res) })
	if err == nil && c.Type == "thread.unsubscribe" {
		s.noteUnsubscribed(ctx, userID, c.ThreadID, data)
	}
	return res
}

// envCache lets the commands of one batch (one transaction) share what they
// read about a mailbox (its folders, tags, the user's addresses).
type envCache struct{ byMailbox map[string]*mbxEnv }

type envCacheKey struct{}

func withEnvCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, envCacheKey{}, &envCache{byMailbox: map[string]*mbxEnv{}})
}

// envFor returns the environment of a mailbox of userID for changing its
// messages inside tx.
func (s *Service) envFor(ctx context.Context, tx *store.Tx, userID, mailboxID string) (*mbxEnv, error) {
	cache, _ := ctx.Value(envCacheKey{}).(*envCache)
	if cache != nil {
		if env := cache.byMailbox[mailboxID]; env != nil && env.mbx.UserID == userID {
			return env, nil
		}
	}
	mbx, err := s.loadMailbox(ctx, tx, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	env, err := s.newEnv(ctx, tx, mbx, s.capsOf(ctx, mbx))
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache.byMailbox[mailboxID] = env
	}
	return env, nil
}

// threadMessages loads the (non-deleting) messages of the given threads; a
// missing thread is an error.
func (s *Service) threadMessages(ctx context.Context, tx *store.Tx, userID string, threadIDs []string) ([]*msgRow, error) {
	if len(threadIDs) == 0 {
		return nil, badCmd("threadIds is required")
	}
	threadIDs = uniq(threadIDs)
	for _, ch := range chunks(threadIDs, 400) {
		found, err := queryStrings(ctx, tx, `SELECT id FROM mail_threads WHERE id IN (`+placeholders(len(ch))+`) AND +user_id = ?`,
			append(anyArgs(ch), userID)...)
		if err != nil {
			return nil, err
		}
		if len(found) != len(ch) {
			return nil, notFoundCmd("Thread")
		}
	}
	return s.threadMessageRows(ctx, tx, userID, threadIDs)
}

// withCopies expands messages to every copy with the same Message-ID in the
// same thread (deduplicated messages act as one).
func (s *Service) withCopies(ctx context.Context, tx *store.Tx, userID string, msgs []*msgRow) ([]*msgRow, error) {
	var tids []string
	for _, m := range msgs {
		tids = append(tids, m.ThreadID)
	}
	all, err := s.threadMessages(ctx, tx, userID, uniq(tids))
	if err != nil {
		return nil, err
	}
	copies := copyKeys(all)
	keys := map[string]bool{}
	for _, m := range msgs {
		keys[m.ThreadID+"|"+copies[m.ID]] = true
	}
	var out []*msgRow
	for _, m := range all {
		if keys[m.ThreadID+"|"+copies[m.ID]] {
			out = append(out, m)
		}
	}
	return out, nil
}

func filter(msgs []*msgRow, keep func(m *msgRow) bool) []*msgRow {
	var out []*msgRow
	for _, m := range msgs {
		if keep(m) {
			out = append(out, m)
		}
	}
	return out
}

// applyToMessages applies a provider-backed change locally, enqueues the
// provider operations per mailbox and emits the resulting state.
func (s *Service) applyToMessages(ctx context.Context, tx *store.Tx, userID, commandID string, msgs []*msgRow, kind provider.OpKind, p opParams) error {
	byMailbox := map[string][]*msgRow{}
	var order []string
	for _, m := range msgs {
		if _, ok := byMailbox[m.MailboxID]; !ok {
			order = append(order, m.MailboxID)
		}
		byMailbox[m.MailboxID] = append(byMailbox[m.MailboxID], m)
	}
	var threads, changed, folders []string
	for _, mid := range order {
		ms := byMailbox[mid]
		env, err := s.envFor(ctx, tx, userID, mid)
		if err != nil {
			return err
		}
		for _, m := range ms {
			folders = append(folders, m.FolderIDs...)
		}
		for _, part := range chunkMsgs(ms, 500) {
			ops, err := s.localApply(ctx, tx, env, part, kind, p)
			if err != nil {
				return err
			}
			if !p.NoJournal && (isFolderOp(string(kind)) || kind == provider.OpSetSeen) {
				now := make(map[string]*msgRow, len(part))
				for _, m := range part {
					now[m.ID] = m
				}
				for _, op := range ops {
					if err := s.journal(tx, userID, commandID, op.revert.Messages, now); err != nil {
						return err
					}
				}
			}
			if err := s.enqueueOps(ctx, tx, userID, mid, commandID, ops); err != nil {
				return err
			}
			for _, op := range ops {
				changed = append(changed, op.payload.MessageIDs...)
			}
		}
		for _, m := range ms {
			threads = append(threads, m.ThreadID)
			folders = append(folders, m.FolderIDs...)
		}
	}
	if len(threads) == 0 {
		return nil
	}
	if err := s.emitFolders(ctx, tx, userID, folders); err != nil {
		return err
	}
	_, err := s.touchThreads(ctx, tx, userID, threads, changed)
	return err
}

func chunkMsgs(ms []*msgRow, n int) [][]*msgRow {
	var out [][]*msgRow
	for len(ms) > n {
		out = append(out, ms[:n])
		ms = ms[n:]
	}
	if len(ms) > 0 {
		out = append(out, ms)
	}
	return out
}

func needBool(b *bool, name string) (bool, error) {
	if b == nil {
		return false, badCmd(name + " is required")
	}
	return *b, nil
}

func parseOptTime(v *string, name string) (*time.Time, error) {
	if v == nil || *v == "" {
		return nil, nil
	}
	t, err := store.ParseTime(*v)
	if err != nil {
		return nil, badCmd("Invalid " + name)
	}
	t = t.UTC()
	return &t, nil
}

// latestByThread returns the most recent non-draft message of every thread.
func latestByThread(msgs []*msgRow) []*msgRow {
	best := map[string]*msgRow{}
	for _, m := range msgs {
		if m.Draft {
			continue
		}
		if b := best[m.ThreadID]; b == nil || m.ReceivedAt > b.ReceivedAt || (m.ReceivedAt == b.ReceivedAt && m.N > b.N) {
			best[m.ThreadID] = m
		}
	}
	out := make([]*msgRow, 0, len(best))
	for _, m := range best {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

func (s *Service) applyCommand(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command) (any, error) {
	notDraft := func(m *msgRow) bool { return !m.Draft }
	switch c.Type {
	case "thread.markRead":
		read, err := needBool(c.Read, "read")
		if err != nil {
			return nil, err
		}
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, notDraft), provider.OpSetSeen, opParams{Value: read})

	case "thread.flag":
		flagged, err := needBool(c.Flagged, "flagged")
		if err != nil {
			return nil, err
		}
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		if c.Color.Set || c.DueAt.Set || !flagged {
			u, err := threadMarkUpdate(c, msgs)
			if err != nil {
				return nil, err
			}
			if _, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{u}); err != nil {
				return nil, err
			}
		}
		return nil, s.flagMail(ctx, tx, userID, c, msgs)

	case "thread.archive":
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		// Undo of a delete by a client without command.restore: a
		// conversation with nothing left in the Inbox goes back to where it
		// was deleted from.
		var away []*msgRow
		for _, t := range byThread(msgs) {
			if len(filter(t, func(m *msgRow) bool { return m.InInbox })) == 0 {
				away = append(away, t...)
			}
		}
		if _, err := s.untrashOwn(ctx, tx, userID, c.ID, away, func(env *mbxEnv, _ *msgRow, before []string) bool {
			return !env.hasRole(before, "inbox")
		}); err != nil {
			return nil, err
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InInbox }), provider.OpArchive, opParams{})

	case "thread.moveToInbox":
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		// Own replies that a delete took along go back to where they were.
		own, err := s.untrashOwn(ctx, tx, userID, c.ID, msgs, func(_ *mbxEnv, m *msgRow, _ []string) bool { return m.Outgoing })
		if err != nil {
			return nil, err
		}
		target := pick(filter(msgs, func(m *msgRow) bool { return !own[m.ID] }), c.View, func(thread []*msgRow) []*msgRow {
			t := filter(thread, func(m *msgRow) bool { return !m.Draft && !m.Outgoing && !m.InInbox })
			if len(t) == 0 {
				t = filter(latestByThread(thread), func(m *msgRow) bool { return !m.InInbox })
			}
			return t
		})
		return nil, s.toInbox(ctx, tx, userID, c.ID, target)

	case "thread.trash":
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.InTrash }), provider.OpTrash, opParams{})

	case "thread.spam":
		spam, err := needBool(c.Spam, "spam")
		if err != nil {
			return nil, err
		}
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		if spam {
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.InSpam && !m.Outgoing }), provider.OpSpam, opParams{})
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InSpam }), provider.OpNotSpam, opParams{})

	case "thread.reportPhishing":
		return s.reportPhishing(ctx, tx, userID, c)

	case "thread.delete":
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		// Only what is in Trash or Spam goes: a reply that arrived since (or
		// mail filed elsewhere) stays where it is.
		gone := filter(msgs, func(m *msgRow) bool { return m.InTrash || m.InSpam })
		if len(gone) == 0 && len(msgs) > 0 {
			return nil, badCmd("Only conversations in Trash or Spam can be deleted permanently")
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, gone, provider.OpDelete, opParams{})

	case "thread.move":
		if c.FolderID == "" {
			return nil, badCmd("folderId is required")
		}
		f, err := s.loadFolder(ctx, tx, userID, c.FolderID)
		if err != nil {
			return nil, notFoundCmd("Folder")
		}
		if !f.Selectable {
			return nil, badCmd("Mail can't be moved into this folder")
		}
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		inMailbox := filter(msgs, func(m *msgRow) bool { return m.MailboxID == f.MailboxID })
		if len(inMailbox) == 0 {
			// Another mailbox: copy each message there (download, then
			// append/import), then move the original to its trash
			// (crossMove, after this transaction).
			other := filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.InTrash && !(m.InSent && m.Outgoing) })
			if len(other) == 0 {
				other = filter(msgs, notDraft)
			}
			if len(other) == 0 {
				return nil, badCmd("There's nothing to move in this conversation")
			}
			if err := s.queueMoves(tx, userID, c.ID, f.ID, other); err != nil {
				return nil, err
			}
			return map[string]any{"crossMailbox": len(other)}, nil
		}
		if f.Role != "trash" {
			// Own replies that a delete took along go back to where they
			// were (into Sent means everything goes back).
			own, err := s.untrashOwn(ctx, tx, userID, c.ID, inMailbox, func(_ *mbxEnv, m *msgRow, _ []string) bool {
				return m.Outgoing || f.Role == "sent"
			})
			if err != nil {
				return nil, err
			}
			inMailbox = filter(inMailbox, func(m *msgRow) bool { return !own[m.ID] })
		}
		mbx, err := s.loadMailbox(ctx, tx, userID, f.MailboxID)
		if err != nil {
			return nil, err
		}
		gmail := provider.Kind(mbx.Provider) == provider.KindGmail
		view := c.View
		if f.Role == "trash" || f.Role == "spam" {
			view = f.Role // everything goes there
		}
		target := pick(inMailbox, view, func(thread []*msgRow) []*msgRow {
			return filter(thread, func(m *msgRow) bool {
				if m.Draft {
					return false
				}
				own := m.InSent && m.Outgoing
				if m.InInbox && f.Role != "inbox" && (!own || gmail) {
					// Mail with labels can be in the Inbox and in the folder
					// or Sent at once: it still has to leave the Inbox, or
					// the whole conversation stays there. (A JMAP move would
					// take an own reply out of Sent.)
					return true
				}
				return !own && !slices.Contains(m.FolderIDs, f.ID)
			})
		})
		if len(target) == 0 {
			target = filter(inMailbox, notDraft)
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, target, provider.OpMove, opParams{TargetFolderID: f.ID})

	case "thread.tag":
		add, err := needBool(c.Add, "add")
		if err != nil {
			return nil, err
		}
		if c.TagID == "" {
			return nil, badCmd("tagId is required")
		}
		var x int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_tags WHERE id = ? AND user_id = ?`, c.TagID, userID).Scan(&x); err != nil {
			return nil, notFoundCmd("Tag")
		}
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		kind := provider.OpKind(opTag)
		if !add {
			kind = opUntag
		}
		return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, notDraft), kind, opParams{TagID: c.TagID})

	case "thread.snooze", "thread.pin", "thread.mute", "thread.followUp", "thread.notifyReplies", "thread.color", "thread.markSafe":
		msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
		if err != nil {
			return nil, err
		}
		u, err := threadMarkUpdate(c, msgs)
		if err != nil {
			return nil, err
		}
		if _, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{u}); err != nil {
			return nil, err
		}
		if err := s.touchThreadsIfMissing(ctx, tx, userID, c.ThreadIDs); err != nil {
			return nil, err
		}
		if c.Type == "thread.mute" && *u.muted {
			// Muting archives the conversation; later replies skip the inbox too.
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InInbox }), provider.OpArchive, opParams{})
		}
		return nil, nil

	case "message.markRead", "message.flag", "message.trash", "message.archive", "message.moveToInbox", "message.move", "message.spam":
		if len(c.MessageIDs) == 0 {
			return nil, badCmd("messageIds is required")
		}
		msgs, err := s.loadMessagesByIDs(ctx, tx, userID, c.MessageIDs)
		if err != nil {
			return nil, err
		}
		if len(msgs) != len(uniq(c.MessageIDs)) {
			return nil, notFoundCmd("Message")
		}
		if msgs, err = s.withCopies(ctx, tx, userID, msgs); err != nil {
			return nil, err
		}
		switch c.Type {
		case "message.markRead":
			read, err := needBool(c.Read, "read")
			if err != nil {
				return nil, err
			}
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpSetSeen, opParams{Value: read})
		case "message.flag":
			fl, err := needBool(c.Flagged, "flagged")
			if err != nil {
				return nil, err
			}
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpSetFlagged, opParams{Value: fl})
		case "message.archive":
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InInbox }), provider.OpArchive, opParams{})
		case "message.moveToInbox":
			return nil, s.toInbox(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.InInbox }))
		case "message.spam":
			spam, err := needBool(c.Spam, "spam")
			if err != nil {
				return nil, err
			}
			if spam {
				return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.InSpam && !m.Outgoing }), provider.OpSpam, opParams{})
			}
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InSpam }), provider.OpNotSpam, opParams{})
		case "message.move":
			return s.moveMessages(ctx, tx, userID, c, msgs)
		default:
			return nil, s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return !m.InTrash }), provider.OpTrash, opParams{})
		}

	case "view.empty":
		return s.emptyView(ctx, tx, userID, c)

	case "command.restore":
		return s.restoreCommand(ctx, tx, userID, c)

	case "folder.markAllRead":
		if c.FolderID == "" {
			return nil, badCmd("folderId is required")
		}
		if _, err := s.loadFolder(ctx, tx, userID, c.FolderID); err != nil {
			return nil, notFoundCmd("Folder")
		}
		msgs, err := s.loadMessagesLite(ctx, tx, `m.id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?)
			AND +m.user_id = ? AND m.seen = 0 AND m.deleting = 0`, c.FolderID, userID)
		if err != nil {
			return nil, err
		}
		return markedRead(msgs), s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpSetSeen, opParams{Value: true, NoJournal: true})

	case "view.markAllRead":
		msgs, err := s.viewUnreadMessages(ctx, tx, userID, c)
		if err != nil {
			return nil, err
		}
		return markedRead(msgs), s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpSetSeen, opParams{Value: true, NoJournal: true})

	case "sender.vip", "sender.block", "sender.allowImages", "sender.screen":
		u, err := senderCommandUpdate(c)
		if err != nil {
			return nil, err
		}
		if _, err := s.applySenderUpdate(ctx, tx, userID, u); err != nil {
			return nil, err
		}
		return s.afterSenderCommand(ctx, tx, userID, c)
	}
	return nil, badCmd("Unknown command type " + c.Type)
}

// markedRead is the result of a "mark all as read": the messages it read, which
// an undo sets unread again (message.markRead).
func markedRead(msgs []*msgRow) any {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	return map[string]any{"messageIds": ids}
}

// viewUnreadMessages returns the unread messages of a list as the thread
// list shows it (view.markAllRead): the unified Inbox (optionally one split,
// space or mailbox), Starred, a tag, a folder... Only the messages that put
// a thread in the view are read (the Inbox messages of an Inbox thread).
func (s *Service) viewUnreadMessages(ctx context.Context, tx querier, userID string, c mailapi.Command) ([]*msgRow, error) {
	if c.View == "" || c.View == "search" {
		return nil, badCmd("view is required and can't be search")
	}
	cond, msgCond, args, err := s.viewCond(ctx, userID, c.View, "")
	if err != nil {
		return nil, badCmd(err.Error())
	}
	from, owner := `mail_threads t`, `t.user_id = ?`
	var msgArgs []any
	if id, tag, ok := labelView(c.View); ok {
		from, owner = `mail_thread_labels tl CROSS JOIN mail_threads t ON t.id = tl.thread_id`, `+t.user_id = ?`
		if !tag {
			if _, err := s.loadFolder(ctx, tx, userID, id); err != nil {
				return nil, notFoundCmd("Folder")
			}
			msgArgs = []any{id} // msgCond names the folder too
		}
	}
	all := append([]any{userID}, args...)
	if c.Split != "" {
		sc, sa, err := s.splitCond(ctx, userID, c.Split)
		if err != nil {
			return nil, notFoundCmd("Split")
		}
		cond += ` AND ` + sc
		all = append(all, sa...)
	}
	where := `m.thread_id IN (SELECT t.id FROM ` + from + ` WHERE ` + owner + ` AND ` + cond + `)
		AND +m.user_id = ? AND m.seen = 0 AND m.deleting = 0`
	all = append(all, userID)
	if msgCond != "" {
		where += ` AND ` + msgCond
		all = append(all, msgArgs...)
	}
	mbx, err := s.filterMailboxes(ctx, userID, c.Space, c.Mailbox)
	if err != nil {
		return nil, notFoundCmd("Mailbox")
	}
	if mbx != nil {
		if len(mbx) == 0 {
			return nil, nil
		}
		where += ` AND m.mailbox_id IN (` + placeholders(len(mbx)) + `)`
		all = append(all, anyArgs(mbx)...)
	}
	return s.loadMessagesLite(ctx, tx, where, all...)
}

// threadMarkUpdate builds the mark update of a thread state command: every
// message of the threads gets the new state (DIRECT-MODE.md §5).
func threadMarkUpdate(c mailapi.Command, msgs []*msgRow) (markUpdate, error) {
	u := markUpdate{keys: markKeysOf(msgs)}
	switch c.Type {
	case "thread.snooze":
		until, err := parseOptTime(c.Until, "until")
		if err != nil {
			return u, err
		}
		v := ""
		if until != nil {
			v = store.FormatTime(*until)
		}
		u.snoozed = &v
	case "thread.flag":
		flagged, err := needBool(c.Flagged, "flagged")
		if err != nil {
			return u, err
		}
		none, noDue := -1, ""
		switch {
		case !flagged:
			// Unflagging clears the colour and the due date.
			u.flagColor, u.flagDue = &none, &noDue
		default:
			if c.Color.Set {
				if c.Color.V == nil {
					u.flagColor = &none
				} else if *c.Color.V < 0 || *c.Color.V > 6 {
					return u, badCmd("color must be 0 to 6")
				} else {
					v := *c.Color.V
					u.flagColor = &v
				}
			}
			if c.DueAt.Set {
				v := ""
				if c.DueAt.V != nil && *c.DueAt.V != "" {
					t, err := parseOptTime(c.DueAt.V, "dueAt")
					if err != nil {
						return u, err
					}
					v = store.FormatTime(*t)
				}
				u.flagDue = &v
			}
		}
	case "thread.pin":
		pinned, err := needBool(c.Pinned, "pinned")
		if err != nil {
			return u, err
		}
		u.pinned = &pinned
	case "thread.mute":
		muted, err := needBool(c.Muted, "muted")
		if err != nil {
			return u, err
		}
		u.muted = &muted
	case "thread.notifyReplies":
		on, err := needBool(c.NotifyReplies, "notifyReplies")
		if err != nil {
			return u, err
		}
		u.notifyReplies = &on
	case "thread.markSafe":
		safe, err := needBool(c.Safe, "safe")
		if err != nil {
			return u, err
		}
		u.markedSafe = &safe
	case "thread.color":
		v := -1
		if !c.Color.Set {
			return u, badCmd("color is required")
		}
		if c.Color.V != nil {
			if v = *c.Color.V; v < 0 || v > 6 {
				return u, badCmd("color must be 0 to 6")
			}
		}
		u.color = &v
	case "thread.followUp":
		at, err := parseOptTime(c.At, "at")
		if err != nil {
			return u, err
		}
		v := ""
		if at != nil {
			v = store.FormatTime(*at)
		}
		u.follow = &v
	}
	return u, nil
}

// apiMarkUpdate converts a validated update for ControlPlane.PutMarks.
func (u markUpdate) api() mailapi.MarkUpdate {
	return mailapi.MarkUpdate{MessageIDHeaders: u.keys, Pinned: u.pinned, Muted: u.muted, Screened: u.screened, NotifyReplies: u.notifyReplies,
		SnoozedUntil: u.snoozed, FollowUpAt: u.follow, FlagColor: optIntOf(u.flagColor), FlagDueAt: optStringOf(u.flagDue), Color: optIntOf(u.color),
		ReceiptState: u.receipt, NudgeDismissed: u.nudgeDismissed, AICheck: u.aiCheck, MarkedSafe: u.markedSafe}
}

// touchThreadsIfMissing emits threads whose state didn't change so the
// command still confirms them (idempotent commands).
func (s *Service) touchThreadsIfMissing(ctx context.Context, tx *store.Tx, userID string, threadIDs []string) error {
	return s.emitThreads(ctx, tx, userID, threadIDs)
}

// senderCommandUpdate maps a sender.* command to a SenderUpdate.
func senderCommandUpdate(c mailapi.Command) (mailapi.SenderUpdate, error) {
	email := lower(c.Email)
	u := mailapi.SenderUpdate{Email: email}
	if c.Type == "sender.allowImages" && isDomainKey(email) {
		// allowed: a whole domain ("@amazon.de")
	} else if email == "" || !validEmail(email) {
		return u, badCmd("A valid email is required")
	}
	switch c.Type {
	case "sender.vip":
		v, err := needBool(c.VIP, "vip")
		if err != nil {
			return u, err
		}
		u.VIP = &v
	case "sender.block":
		v, err := needBool(c.Blocked, "blocked")
		if err != nil {
			return u, err
		}
		u.Blocked = &v
	case "sender.allowImages":
		v, err := needBool(c.Allow, "allow")
		if err != nil {
			return u, err
		}
		u.AllowImages = &v
	case "sender.screen":
		var scr string
		switch c.Decision {
		case "allow":
			scr = "allowed"
		case "block":
			scr = "blocked"
			b := true
			u.Blocked = &b
		default:
			return u, badCmd(`decision must be "allow" or "block"`)
		}
		u.Screening = &scr
	}
	return u, nil
}

// afterSenderCommand performs the mail side of a sender command (blocking
// from the Screener moves the sender's inbox mail to spam) and returns the
// contact as command data.
func (s *Service) afterSenderCommand(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command) (any, error) {
	email := lower(c.Email)
	if c.Type == "sender.screen" && c.Decision == "block" {
		msgs, err := s.loadMessagesLite(ctx, tx, `m.user_id = ? AND m.from_email = ? AND m.deleting = 0 AND m.in_inbox = 1`, userID, email)
		if err != nil {
			return nil, err
		}
		if err := s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpSpam, opParams{}); err != nil {
			return nil, err
		}
	}
	contact, err := s.contactForEmail(ctx, tx, userID, email)
	if err != nil {
		return nil, err
	}
	return contact, s.d.Changes.Upsert(tx, userID, entContact, contact.ID, contact)
}

// isControlCommand reports commands whose state the Hub owns (marks, senders).
func isControlCommand(t string) bool {
	switch t {
	case "thread.snooze", "thread.pin", "thread.mute", "thread.followUp", "thread.notifyReplies", "thread.color", "thread.markSafe",
		"sender.vip", "sender.block", "sender.allowImages", "sender.screen":
		return true
	}
	return false
}

// execControlCommand runs a mark/sender command on a device engine: the
// Hub is written first (ControlPlane), then its answer is applied to the
// local mirror together with the mail side (archive on mute, spam on block).
func (s *Service) execControlCommand(ctx context.Context, userID string, c mailapi.Command) mailapi.CommandResult {
	var data any
	if c.Type == "thread.snooze" || c.Type == "thread.pin" || c.Type == "thread.mute" || c.Type == "thread.followUp" || c.Type == "thread.notifyReplies" ||
		c.Type == "thread.color" || c.Type == "thread.markSafe" || c.Type == "thread.flag" {
		var u markUpdate
		err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
			if err != nil {
				return err
			}
			u, err = threadMarkUpdate(c, msgs)
			return err
		})
		if err != nil {
			return s.controlFailure(ctx, userID, c, err)
		}
		marks, err := s.opts.Control.PutMarks(ctx, []mailapi.MarkUpdate{u.api()})
		queued := errors.Is(err, mailapi.ErrQueued) // Hub away: apply locally, the engine replays it
		if err != nil && !queued {
			return s.controlFailure(ctx, userID, c, hubError(err))
		}
		err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			if queued {
				if _, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{u}); err != nil {
					return err
				}
			} else {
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
				if err := s.touchMarkThreads(ctx, tx, userID, keys); err != nil {
					return err
				}
			}
			if err := s.emitThreads(ctx, tx, userID, c.ThreadIDs); err != nil {
				return err
			}
			if c.Type == "thread.flag" {
				msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
				if err != nil {
					return err
				}
				if err := s.flagMail(ctx, tx, userID, c, msgs); err != nil {
					return err
				}
			}
			if c.Type == "thread.mute" && *u.muted {
				msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
				if err != nil {
					return err
				}
				if err := s.applyToMessages(ctx, tx, userID, c.ID, filter(msgs, func(m *msgRow) bool { return m.InInbox }), provider.OpArchive, opParams{}); err != nil {
					return err
				}
			}
			return saveResult(tx, userID, cmdResult(c.ID, nil, nil))
		})
		if err != nil {
			return s.controlFailure(ctx, userID, c, err)
		}
		return cmdResult(c.ID, nil, nil)
	}
	u, err := senderCommandUpdate(c)
	if err != nil {
		return s.controlFailure(ctx, userID, c, err)
	}
	snd, err := s.opts.Control.PutSender(ctx, u)
	queued := errors.Is(err, mailapi.ErrQueued)
	if err != nil && !queued {
		return s.controlFailure(ctx, userID, c, hubError(err))
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if queued {
			if _, err := s.applySenderUpdate(ctx, tx, userID, u); err != nil {
				return err
			}
		} else if err := s.replaceSender(ctx, tx, userID, snd); err != nil {
			return err
		}
		var err error
		if data, err = s.afterSenderCommand(ctx, tx, userID, c); err != nil {
			return err
		}
		return saveResult(tx, userID, cmdResult(c.ID, data, nil))
	})
	if err != nil {
		return s.controlFailure(ctx, userID, c, err)
	}
	return cmdResult(c.ID, data, nil)
}

func (s *Service) controlFailure(ctx context.Context, userID string, c mailapi.Command, err error) mailapi.CommandResult {
	res := cmdResult(c.ID, nil, err)
	var ce *cmdError
	if errors.As(err, &ce) || errors.Is(err, mailapi.ErrNotFound) {
		_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error { return saveResult(tx, userID, res) })
	} else {
		s.log.Warn("command failed", "type", c.Type, "err", err)
	}
	return res
}

// hubError reports a failed Hub call (client mode) as a command/API error.
func hubError(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
		Message: "Couldn't reach the Hub. Try again when you're online.", Err: err}
}

// emitThreads appends upserts with the threads' current summaries.
func (s *Service) emitThreads(ctx context.Context, tx *store.Tx, userID string, threadIDs []string) error {
	ts, err := s.loadThreads(ctx, tx, userID, threadIDs)
	if err != nil {
		return err
	}
	for _, id := range uniq(threadIDs) {
		if t := ts[id]; t != nil {
			if err := s.d.Changes.Upsert(tx, userID, entThread, id, t.ThreadSummary); err != nil {
				return err
			}
		}
	}
	return s.d.Changes.Upsert(tx, userID, entInvalidate, "counts", map[string]any{})
}

func validEmail(e string) bool {
	at := -1
	for i, r := range e {
		if r == '@' {
			if at >= 0 {
				return false
			}
			at = i
		}
		if r == ' ' || r == '<' || r == '>' {
			return false
		}
	}
	return at > 0 && at < len(e)-1
}
