package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/provider"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
)

// The action pipeline: commands change local state immediately (optimistic)
// and enqueue durable provider operations (mail_ops, FIFO per mailbox). The
// mailbox worker executes them with retries; a PermanentError reverts the
// local change and notifies the user.

const (
	opTag   = "tag"
	opUntag = "untag"
	// opRemoteTag sets or clears a tag's provider form directly (a label or
	// keyword named in the payload): pushes a tag rename or delete, after
	// which the tag's own row no longer says what the provider has.
	opRemoteTag = "remoteTag"
)

type opParams struct {
	Value          bool
	TargetFolderID string
	SourceFolderID string
	TagID          string
	// NoJournal: the command is undone without command.restore (mark all
	// read, which can be tens of thousands of messages, names what it read).
	NoJournal bool
}

type opPayload struct {
	Kind       string   `json:"kind"`
	MessageIDs []string `json:"messageIds"`
	Value      bool     `json:"value,omitempty"`
	Target     string   `json:"target,omitempty"` // folder id
	Source     string   `json:"source,omitempty"` // folder id
	TagID      string   `json:"tagId,omitempty"`
	// opRemoteTag: "label" or "keyword", the label's remote id or the
	// keyword; Value true adds it, false removes it.
	RemoteKind string `json:"remoteKind,omitempty"`
	Remote     string `json:"remote,omitempty"`
}

type msgSnapshot struct {
	ID        string   `json:"id"`
	Seen      bool     `json:"seen"`
	Flagged   bool     `json:"flagged"`
	Answered  bool     `json:"answered"`
	FolderIDs []string `json:"folderIds"`
	TagIDs    []string `json:"tagIds"`
}

type opRevert struct {
	Messages []msgSnapshot `json:"messages"`
}

type pendingOp struct {
	payload opPayload
	revert  opRevert
	// local: the change is Hub-only for this mailbox (the provider has no
	// such state); nothing is queued, but the messages still count as changed.
	local bool
}

// answeredIsLocal reports whether a provider kind has no answered state that
// can be written (Gmail, Graph): the mark stays Hub-local and is kept by the
// sink (see Flags/Upsert), so no provider op is queued.
func answeredIsLocal(kind string) bool {
	k := provider.Kind(kind)
	return k == provider.KindGmail || k == provider.KindMicrosoft
}

func snapshot(m *msgRow) msgSnapshot {
	return msgSnapshot{ID: m.ID, Seen: m.Seen, Flagged: m.Flagged, Answered: m.Answered,
		FolderIDs: append([]string(nil), m.FolderIDs...), TagIDs: append([]string(nil), m.TagIDs...)}
}

func (env *mbxEnv) folderByRole(role string) string {
	best := ""
	for id, f := range env.byID {
		if f.Role == role && (best == "" || id < best) {
			best = id
		}
	}
	return best
}

func (env *mbxEnv) without(ids []string, roles ...string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		f := env.byID[id]
		drop := false
		for _, r := range roles {
			if f != nil && f.Role == r {
				drop = true
			}
		}
		if !drop {
			out = append(out, id)
		}
	}
	return out
}

func one(id string) []string {
	if id == "" {
		return []string{}
	}
	return []string{id}
}

// targetFolders computes a message's folder set after a folder-changing op.
func (env *mbxEnv) targetFolders(m *msgRow, kind provider.OpKind, p opParams) []string {
	labels := env.caps.Labels
	cur := m.FolderIDs
	inbox, trash, spam := env.folderByRole("inbox"), env.folderByRole("trash"), env.folderByRole("spam")
	switch kind {
	case provider.OpArchive:
		if labels {
			return env.without(cur, "inbox")
		}
		if a := env.folderByRole("archive"); a != "" {
			return []string{a}
		}
		return env.without(cur, "inbox")
	case provider.OpMoveToInbox, provider.OpNotSpam:
		if labels {
			return sortedUniq(append(env.without(cur, "trash", "spam"), inbox))
		}
		return one(inbox)
	case provider.OpTrash:
		if labels {
			return sortedUniq(append(env.without(cur, "inbox", "spam"), trash))
		}
		return one(trash)
	case provider.OpSpam:
		if labels {
			return sortedUniq(append(env.without(cur, "inbox", "trash"), spam))
		}
		return one(spam)
	case provider.OpMove:
		t := env.byID[p.TargetFolderID]
		if t == nil {
			return cur
		}
		switch t.Role {
		case "trash":
			return env.targetFolders(m, provider.OpTrash, p)
		case "spam":
			return env.targetFolders(m, provider.OpSpam, p)
		case "inbox":
			return env.targetFolders(m, provider.OpMoveToInbox, p)
		}
		if !labels {
			return []string{t.ID}
		}
		var rest []string
		for _, id := range cur {
			if p.SourceFolderID != "" && id == p.SourceFolderID {
				continue
			}
			if p.SourceFolderID == "" && (id == inbox || id == trash || id == spam) {
				continue
			}
			rest = append(rest, id)
		}
		return sortedUniq(append(rest, t.ID))
	}
	return cur
}

func isFolderOp(kind string) bool {
	switch provider.OpKind(kind) {
	case provider.OpArchive, provider.OpMoveToInbox, provider.OpTrash, provider.OpSpam, provider.OpNotSpam, provider.OpMove,
		provider.OpAddLabel, provider.OpRemoveLabel:
		return true
	}
	return false
}

// localApply changes local state for msgs (all of env's mailbox) and returns
// the provider operation to enqueue (nil when nothing changed or the change
// is Hub-only for this mailbox).
func (s *Service) localApply(ctx context.Context, tx *store.Tx, env *mbxEnv, msgs []*msgRow, kind provider.OpKind, p opParams) ([]pendingOp, error) {
	op := pendingOp{payload: opPayload{Kind: string(kind), Value: p.Value, Target: p.TargetFolderID, Source: p.SourceFolderID, TagID: p.TagID}}
	now := store.FormatTime(s.nowUTC())
	for _, m := range msgs {
		if m.MailboxID != env.mbx.ID || m.Deleting {
			continue
		}
		snap := snapshot(m)
		changed := false
		switch kind {
		case provider.OpSetSeen:
			if m.Seen != p.Value {
				m.Seen, changed = p.Value, true
				_, err := tx.Exec(`UPDATE mail_messages SET seen = ?, updated_at = ? WHERE id = ?`, b2i(p.Value), now, m.ID)
				if err != nil {
					return nil, err
				}
			}
		case provider.OpSetFlagged:
			if m.Flagged != p.Value {
				m.Flagged, changed = p.Value, true
				if _, err := tx.Exec(`UPDATE mail_messages SET flagged = ?, updated_at = ? WHERE id = ?`, b2i(p.Value), now, m.ID); err != nil {
					return nil, err
				}
			}
		case provider.OpSetAnswered:
			if m.Answered != p.Value {
				m.Answered, changed = p.Value, true
				if _, err := tx.Exec(`UPDATE mail_messages SET answered = ?, updated_at = ? WHERE id = ?`, b2i(p.Value), now, m.ID); err != nil {
					return nil, err
				}
			}
		case provider.OpDelete:
			changed = true
			m.Deleting = true
			if _, err := tx.Exec(`UPDATE mail_messages SET deleting = 1, updated_at = ? WHERE id = ?`, now, m.ID); err != nil {
				return nil, err
			}
		case opTag, opUntag:
			has := false
			for _, t := range m.TagIDs {
				if t == p.TagID {
					has = true
				}
			}
			if kind == opTag && !has {
				m.TagIDs = sortedUniq(append(m.TagIDs, p.TagID))
				changed = true
			} else if kind == opUntag && has {
				var rest []string
				for _, t := range m.TagIDs {
					if t != p.TagID {
						rest = append(rest, t)
					}
				}
				m.TagIDs, changed = rest, true
			}
			if changed {
				if err := s.writeTags(tx, m.ID, m.TagIDs); err != nil {
					return nil, err
				}
			}
		default:
			nf := env.targetFolders(m, kind, p)
			if strings.Join(nf, ",") != strings.Join(m.FolderIDs, ",") || kind == provider.OpMove {
				changed = strings.Join(nf, ",") != strings.Join(m.FolderIDs, ",")
				m.FolderIDs = nf
				if err := s.writeFolders(tx, m.ID, nf); err != nil {
					return nil, err
				}
				if err := s.writeRoleFlags(tx, m, env.roles(nf, m.Draft)); err != nil {
					return nil, err
				}
			}
		}
		if changed {
			op.payload.MessageIDs = append(op.payload.MessageIDs, m.ID)
			op.revert.Messages = append(op.revert.Messages, snap)
		}
	}
	if len(op.payload.MessageIDs) == 0 {
		return nil, nil
	}
	if kind == opTag || kind == opUntag {
		if !env.caps.Labels && !env.caps.Keywords {
			op.local = true // tag stays Hub-local for this provider
		}
	}
	if kind == provider.OpSetAnswered && answeredIsLocal(env.mbx.Provider) {
		op.local = true
	}
	return []pendingOp{op}, nil
}

// enqueueOps stores operations for the mailbox and marks their messages as
// pending so a concurrent sync does not undo the optimistic change.
func (s *Service) enqueueOps(ctx context.Context, tx *store.Tx, userID, mailboxID, commandID string, ops []pendingOp) error {
	if len(ops) == 0 {
		return nil
	}
	now := store.FormatTime(s.nowUTC())
	var w *worker
	for _, op := range ops {
		if op.local {
			continue
		}
		if w == nil {
			w = s.getWorker(mailboxID, userID)
			tx.OnCommit(w.wake)
		}
		if _, err := tx.Exec(`INSERT INTO mail_ops(user_id, mailbox_id, command_id, kind, payload, revert, next_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, userID, mailboxID, commandID, op.payload.Kind, jsonString(op.payload),
			jsonString(op.revert), now, now); err != nil {
			return err
		}
		w.markPending(op.payload.MessageIDs)
	}
	return nil
}

func (w *worker) markPending(ids []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending == nil {
		w.pending = map[string]bool{}
	}
	for _, id := range ids {
		w.pending[id] = true
	}
}

func (w *worker) isPending(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pending[id]
}

func (s *Service) pendingOpMessages(ctx context.Context, mailboxID string) (map[string]bool, error) {
	payloads, err := queryStrings(ctx, s.d.Store.R, `SELECT payload FROM mail_ops WHERE mailbox_id = ?`, mailboxID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range payloads {
		for _, id := range parseJSON[opPayload](p).MessageIDs {
			out[id] = true
		}
	}
	return out, nil
}

type opRow struct {
	id                int64
	userID, mailboxID string
	payload           opPayload
	revert            opRevert
	attempts          int
	nextAt            time.Time
	createdAt         time.Time
	started, parked   bool
	refusals          int
	refusedAt         time.Time
}

const opPage = 100

// opsAfter reads the next operations of a mailbox's queue.
func (s *Service) opsAfter(ctx context.Context, mailboxID string, after int64) ([]*opRow, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, user_id, mailbox_id, payload, revert, attempts, next_at, created_at,
		started, parked, refusals, refused_at FROM mail_ops WHERE mailbox_id = ? AND id > ? ORDER BY id LIMIT ?`, mailboxID, after, opPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*opRow
	for rows.Next() {
		var o opRow
		var payload, revert, next, created, refused string
		if err := rows.Scan(&o.id, &o.userID, &o.mailboxID, &payload, &revert, &o.attempts, &next, &created,
			&o.started, &o.parked, &o.refusals, &refused); err != nil {
			return nil, err
		}
		o.payload, o.revert = parseJSON[opPayload](payload), parseJSON[opRevert](revert)
		o.nextAt, _ = store.ParseTime(next)
		o.createdAt, _ = store.ParseTime(created)
		o.refusedAt, _ = store.ParseTime(refused)
		out = append(out, &o)
	}
	return out, rows.Err()
}

// opOutcome says what the queue does after an operation.
type opOutcome int

const (
	opDone   opOutcome = iota // gone from the queue
	opParked                  // waits; later operations on other messages go ahead
	opHold                    // the provider can't be reached: everything waits
)

// runOps executes queued operations. They run in order; one the server
// refuses (or that waits for its messages) holds back only the operations on
// the same messages, one the provider can't be reached for holds back all.
func (w *worker) runOps(ctx context.Context) error {
	s := w.s
	blocked := map[string]bool{} // messages with an earlier operation waiting
	block := func(o *opRow) {
		for _, id := range o.payload.MessageIDs {
			blocked[id] = true
		}
	}
	var after int64
	for ran := 0; ran < 500; {
		page, err := s.opsAfter(ctx, w.id, after)
		if err != nil || len(page) == 0 {
			return err
		}
		for _, op := range page {
			after = op.id
			if slices.ContainsFunc(op.payload.MessageIDs, func(id string) bool { return blocked[id] }) {
				block(op)
				continue
			}
			if d := op.nextAt.Sub(s.nowUTC()); d > 0 {
				time.AfterFunc(d, w.wake)
				if !op.parked {
					return nil
				}
				block(op)
				continue
			}
			outcome, err := w.execOp(ctx, op)
			if err != nil {
				return err
			}
			ran++
			switch outcome {
			case opHold:
				return nil
			case opParked:
				block(op)
			}
		}
	}
	w.wake() // more to do
	return nil
}

func opBackoff(attempts int) time.Duration {
	d := 5 * time.Second << min(attempts, 10)
	if d > time.Hour {
		d = time.Hour
	}
	return d
}

// A change the server keeps refusing is tried this often over about an hour,
// then undone and reported.
var refusalDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute}

const refusalPatience = time.Hour

// execOp performs one queued operation.
func (w *worker) execOp(ctx context.Context, op *opRow) (opOutcome, error) {
	s := w.s
	msgs, err := s.loadMessagesByIDs(ctx, s.d.Store.R, op.userID, op.payload.MessageIDs)
	if err != nil {
		return opHold, err
	}
	var refs []provider.MessageRef
	stale := 0
	for _, m := range msgs {
		if m.Stale {
			stale++
			continue
		}
		refs = append(refs, m.ref())
	}
	if stale > 0 {
		// A message awaits reconciliation (folder reset, our own move on a
		// server without UIDPLUS): wait until it has its new ref instead of
		// leaving it out, or the next sync would overwrite the user's change
		// with the server state (SY-09). Refs are resolved again each time.
		if !s.opExpired(op) {
			return opParked, s.postponeOp(ctx, op, 30*time.Second, true, "waiting for the folder to re-sync")
		}
		return opDone, s.revertOp(ctx, w, op, errors.New("the messages could not be found at the provider after it re-synced"), false)
	}
	if len(refs) == 0 {
		return opDone, s.finishOp(ctx, w, op, msgs, provider.OperationResult{}, nil)
	}

	if err := w.acquire(ctx); err != nil {
		return opHold, err
	}
	// A change on its way to the provider: an update waits until it is done.
	defer quiet.Begin(quiet.ProviderWrite)()
	var res provider.OperationResult
	var applyErr error
	var targetRemote string
	func() {
		defer w.release()
		a, caps, err := w.ensureAdapter(ctx)
		if err != nil {
			applyErr = err
			return
		}
		pop, skip, err := s.buildOperation(ctx, a, caps, op, refs)
		if err != nil {
			applyErr = err
			return
		}
		if skip {
			return
		}
		targetRemote = pop.TargetFolderRemoteID
		// Written down before the call: whoever runs it again, after a lost
		// answer or a restart, looks before repeating a copy.
		pop.Retry = op.started
		if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_ops SET started = 1 WHERE id = ?`, op.id)
			return err
		}); err != nil {
			applyErr = err
			return
		}
		actx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		res, applyErr = a.Apply(actx, pop)
	}()
	if applyErr == nil {
		return opDone, s.finishOp(ctx, w, op, msgs, res, &targetRemote)
	}
	if ctx.Err() != nil {
		return opHold, ctx.Err()
	}
	switch {
	case provider.IsAuthError(applyErr):
		return opHold, applyErr
	case errors.Is(applyErr, provider.ErrGone) && (isFolderOp(op.payload.Kind) || op.payload.Kind == string(provider.OpDelete)):
		// Already moved or deleted (by another client, or by our own
		// attempt whose answer was lost): the change is done; the next sync
		// reconciles (SY-10).
		s.log.Info("provider operation found its messages gone; treating it as done", "mailbox", w.id, "kind", op.payload.Kind)
		return opDone, s.finishOp(ctx, w, op, msgs, provider.OperationResult{}, nil)
	case errors.Is(applyErr, provider.ErrNotSupported) && keepLocalWhenUnsupported(op.payload.Kind):
		// The provider has no such state (Graph has no answered flag): the
		// change stays Hub-local, which is what the user sees anyway.
		return opDone, s.finishOp(ctx, w, op, msgs, provider.OperationResult{}, nil)
	case provider.IsPermanent(applyErr) || errors.Is(applyErr, provider.ErrNotSupported) || s.opExpired(op):
		s.log.Warn("provider operation failed permanently", "mailbox", w.id, "kind", op.payload.Kind, "err", applyErr)
		return opDone, s.revertOp(ctx, w, op, applyErr, false)
	case provider.IsRefused(applyErr):
		since := op.refusedAt
		if since.IsZero() {
			since = s.nowUTC()
		}
		if op.refusals >= len(refusalDelays) && s.nowUTC().Sub(since) >= refusalPatience {
			s.log.Warn("provider keeps refusing an operation; undoing it", "mailbox", w.id, "kind", op.payload.Kind, "err", applyErr)
			return opDone, s.revertOp(ctx, w, op, applyErr, true)
		}
		delay := refusalDelays[min(op.refusals, len(refusalDelays)-1)]
		s.log.Info("provider refused an operation, will retry", "mailbox", w.id, "kind", op.payload.Kind, "err", applyErr, "retry", delay)
		return opParked, s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_ops SET attempts = attempts + 1, refusals = refusals + 1, refused_at = ?, parked = 1,
				next_at = ?, last_error = ? WHERE id = ?`, store.FormatTime(since), store.FormatTime(s.nowUTC().Add(delay)),
				truncate(applyErr.Error(), 500), op.id)
			return err
		})
	case errors.Is(applyErr, provider.ErrNotYet):
		return opParked, s.postponeOp(ctx, op, 30*time.Second, true, applyErr.Error())
	default:
		delay := opBackoff(op.attempts)
		if ra, ok := provider.RetryAfter(applyErr); ok && ra > 0 {
			delay = ra
		}
		s.log.Info("provider operation failed, will retry", "mailbox", w.id, "kind", op.payload.Kind, "err", applyErr, "retry", delay)
		return opHold, s.postponeOp(ctx, op, delay, false, applyErr.Error())
	}
}

// maxOpAge: a change the provider keeps failing with transient errors
// (outage, no network) is retried for this long before it is undone (SY-05).
// Only a permanent rejection undoes it sooner.
const maxOpAge = 3 * 24 * time.Hour

func (s *Service) opExpired(op *opRow) bool {
	return !op.createdAt.IsZero() && s.nowUTC().Sub(op.createdAt) >= maxOpAge
}

// keepLocalWhenUnsupported: op kinds whose ErrNotSupported means "keep the
// change on the Hub" rather than "undo it".
func keepLocalWhenUnsupported(kind string) bool {
	switch kind {
	case string(provider.OpSetAnswered), opTag, opUntag, opRemoteTag:
		return true
	}
	return false
}

func (s *Service) postponeOp(ctx context.Context, op *opRow, d time.Duration, parked bool, msg string) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_ops SET attempts = attempts + 1, next_at = ?, parked = ?, last_error = ? WHERE id = ?`,
			store.FormatTime(s.nowUTC().Add(d)), b2i(parked), truncate(msg, 500), op.id)
		return err
	})
}

// buildOperation maps a queued op to the adapter Operation. skip=true means
// nothing has to be done at the provider.
func (s *Service) buildOperation(ctx context.Context, a provider.Adapter, caps provider.Caps, op *opRow, refs []provider.MessageRef) (provider.Operation, bool, error) {
	p := op.payload
	out := provider.Operation{Kind: provider.OpKind(p.Kind), Refs: refs, Value: p.Value}
	remote := func(folderID string) (string, error) {
		if folderID == "" {
			return "", nil
		}
		var r string
		err := s.d.Store.R.QueryRowContext(ctx, `SELECT remote_id FROM mail_folders WHERE id = ? AND mailbox_id = ?`, folderID, op.mailboxID).Scan(&r)
		if isNoRows(err) {
			return "", &provider.PermanentError{Err: fmt.Errorf("folder no longer exists")}
		}
		return r, err
	}
	switch p.Kind {
	case string(provider.OpMove):
		t, err := remote(p.Target)
		if err != nil {
			return out, false, err
		}
		src, err := remote(p.Source)
		if err != nil {
			return out, false, err
		}
		out.TargetFolderRemoteID, out.SourceFolderRemoteID = t, src
	case string(provider.OpAddLabel), string(provider.OpRemoveLabel):
		t, err := remote(p.Target)
		if err != nil {
			return out, false, err
		}
		out.TargetFolderRemoteID = t
	case opRemoteTag:
		switch p.RemoteKind {
		case "label":
			out.Kind, out.TargetFolderRemoteID = provider.OpAddLabel, p.Remote
			if !p.Value {
				out.Kind = provider.OpRemoveLabel
			}
		case "keyword":
			out.Kind, out.Keyword = provider.OpAddKeyword, p.Remote
			if !p.Value {
				out.Kind = provider.OpRemoveKeyword
			}
		default:
			return out, true, nil
		}
	case opTag, opUntag:
		kind, value, err := s.tagRemote(ctx, a, caps, op.userID, op.mailboxID, p.TagID, p.Kind == opTag)
		if err != nil {
			return out, false, err
		}
		switch kind {
		case "label":
			out.Kind, out.TargetFolderRemoteID = provider.OpAddLabel, value
			if p.Kind == opUntag {
				out.Kind = provider.OpRemoveLabel
			}
		case "keyword":
			out.Kind, out.Keyword = provider.OpAddKeyword, value
			if p.Kind == opUntag {
				out.Kind = provider.OpRemoveKeyword
			}
		default:
			return out, true, nil
		}
	}
	return out, false, nil
}

// tagRemote returns how a tag is represented in a mailbox, creating the Gmail
// label on demand (caller holds the adapter lock).
func (s *Service) tagRemote(ctx context.Context, a provider.Adapter, caps provider.Caps, userID, mailboxID, tagID string, create bool) (kind, value string, err error) {
	err = s.d.Store.R.QueryRowContext(ctx, `SELECT kind, remote FROM mail_tag_remotes WHERE tag_id = ? AND mailbox_id = ?`, tagID, mailboxID).Scan(&kind, &value)
	if err == nil {
		return kind, value, nil
	}
	if !isNoRows(err) {
		return "", "", err
	}
	var name, slug string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT name, slug FROM mail_tags WHERE id = ? AND user_id = ?`, tagID, userID).Scan(&name, &slug); err != nil {
		if isNoRows(err) {
			return "", "", &provider.PermanentError{Err: fmt.Errorf("tag no longer exists")}
		}
		return "", "", err
	}
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return "", "", err
	}
	switch {
	// JMAP has both: a keyword, like IMAP and other apps (Thunderbird,
	// Apple Mail) use for tags, rather than a mailbox per tag.
	case caps.Labels && !caps.Keywords:
		if !create {
			return "", "", nil
		}
		// Reuse an existing label with the same name.
		var remote string
		err := s.d.Store.R.QueryRowContext(ctx, `SELECT remote_id FROM mail_folders WHERE mailbox_id = ? AND role = 'custom' AND lower(path) = lower(?)`,
			mailboxID, name).Scan(&remote)
		if isNoRows(err) {
			if !caps.FolderCreate {
				return "", "", nil
			}
			f, err := a.CreateFolder(ctx, name, "")
			if err != nil {
				return "", "", err
			}
			w := s.getWorker(mailboxID, userID)
			if err := s.storeFolders(ctx, w, []provider.Folder{f}, false); err != nil {
				return "", "", err
			}
			remote = f.RemoteID
		} else if err != nil {
			return "", "", err
		}
		kind, value = "label", remote
	case caps.Keywords:
		kind, value = "keyword", "$MC_"+slug
		if m.Provider == string(provider.KindMicrosoft) {
			value = name
		}
	default:
		return "", "", nil
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO mail_tag_remotes(tag_id, mailbox_id, kind, remote) VALUES (?, ?, ?, ?)`, tagID, mailboxID, kind, value)
		return err
	})
	return kind, value, err
}

// finishOp removes a completed op and records identity changes.
func (s *Service) finishOp(ctx context.Context, w *worker, op *opRow, msgs []*msgRow, res provider.OperationResult, targetRemote *string) error {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM mail_ops WHERE id = ?`, op.id); err != nil {
			return err
		}
		m, err := s.loadMailbox(ctx, tx, op.userID, op.mailboxID)
		if err != nil {
			return err
		}
		caps := s.capsOf(ctx, m)
		var gone []*msgRow
		var threads []string
		for _, msg := range msgs {
			if op.payload.Kind == string(provider.OpDelete) {
				gone = append(gone, msg)
				threads = append(threads, msg.ThreadID)
				continue
			}
			if nr, ok := res.Moved[msg.ref().Key()]; ok {
				if _, err := tx.Exec(`UPDATE mail_messages SET ref_key = ?, remote_id = ?, folder_remote_id = ?, stale = 0 WHERE id = ?`,
					nr.Key(), nr.RemoteID, nr.FolderRemoteID, msg.ID); err != nil {
					return err
				}
				continue
			}
			if isFolderOp(op.payload.Kind) && !caps.Labels && !msg.Stale && msg.FolderRemoteID != "" {
				// The message got a new identity in the target folder; it is
				// reconciled by Message-ID when the folder syncs.
				target := msg.FolderRemoteID
				if len(msg.FolderIDs) == 1 {
					var r string
					if err := tx.QueryRowContext(ctx, `SELECT remote_id FROM mail_folders WHERE id = ?`, msg.FolderIDs[0]).Scan(&r); err == nil {
						target = r
					}
				}
				if _, err := tx.Exec(`UPDATE mail_messages SET stale = 1, stale_since = ?, folder_remote_id = ? WHERE id = ?`,
					store.FormatTime(s.nowUTC()), target, msg.ID); err != nil {
					return err
				}
			}
		}
		if len(gone) > 0 {
			if err := s.deleteMessageRows(ctx, tx, op.userID, gone); err != nil {
				return err
			}
			if _, err := s.touchThreads(ctx, tx, op.userID, threads, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	_ = targetRemote
	w.mu.Lock()
	for _, id := range op.payload.MessageIDs {
		delete(w.pending, id)
	}
	w.mu.Unlock()
	return nil
}

// revertOp restores the state from before the optimistic change, emits the
// corrected state and notifies the user.
func (s *Service) revertOp(ctx context.Context, w *worker, op *opRow, cause error, refused bool) error {
	var email string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM mail_ops WHERE id = ?`, op.id); err != nil {
			return err
		}
		m, err := s.loadMailbox(ctx, tx, op.userID, op.mailboxID)
		if err != nil {
			return err
		}
		email = m.Email
		env, err := s.newEnv(ctx, tx, m, s.capsOf(ctx, m))
		if err != nil {
			return err
		}
		var threads, changed, folders []string
		for _, snap := range op.revert.Messages {
			msg, err := s.loadMessage(ctx, tx, op.userID, snap.ID)
			if err != nil {
				continue
			}
			folders = append(append(folders, msg.FolderIDs...), snap.FolderIDs...)
			if _, err := tx.Exec(`UPDATE mail_messages SET seen = ?, flagged = ?, answered = ?, deleting = 0, updated_at = ? WHERE id = ?`,
				b2i(snap.Seen), b2i(snap.Flagged), b2i(snap.Answered), store.FormatTime(s.nowUTC()), msg.ID); err != nil {
				return err
			}
			if err := s.writeFolders(tx, msg.ID, snap.FolderIDs); err != nil {
				return err
			}
			if err := s.writeTags(tx, msg.ID, snap.TagIDs); err != nil {
				return err
			}
			if err := s.writeRoleFlags(tx, msg, env.roles(snap.FolderIDs, msg.Draft)); err != nil {
				return err
			}
			threads = append(threads, msg.ThreadID)
			changed = append(changed, msg.ID)
		}
		if len(threads) == 0 {
			return nil
		}
		if err := s.emitFolders(ctx, tx, op.userID, folders); err != nil {
			return err
		}
		_, err = s.touchThreads(ctx, tx, op.userID, threads, changed)
		return err
	})
	if err != nil {
		return err
	}
	w.mu.Lock()
	for _, id := range op.payload.MessageIDs {
		delete(w.pending, id)
	}
	w.mu.Unlock()
	// One report per mailbox and ten minutes: a server that refuses one
	// message of a bulk action usually refuses them all.
	w.mu.Lock()
	quietly := s.nowUTC().Sub(w.lastUndone) < 10*time.Minute
	if !quietly {
		w.lastUndone = s.nowUTC()
	}
	w.mu.Unlock()
	if quietly {
		return nil
	}
	lang := s.userLang(ctx, op.userID)
	what := i18n.T(lang, opLabel(op.payload.Kind))
	subject := i18n.T(lang, "The provider rejected %s: %s", what, truncate(cause.Error(), 200))
	if refused {
		subject = i18n.T(lang, "The provider kept refusing %s, so your messages are back as they were.", what)
	}
	s.Notify(ctx, core.Notification{
		ID: ids.New("ntf"), UserID: op.userID, Kind: core.NotifySystem, MailboxID: op.mailboxID,
		Title:   i18n.T(lang, "Change undone for %s", email),
		Subject: subject,
		At:      s.nowUTC(),
	})
	return nil
}

func opLabel(kind string) string {
	switch kind {
	case string(provider.OpSetSeen):
		return "marking messages read/unread"
	case string(provider.OpSetFlagged):
		return "starring messages"
	case string(provider.OpArchive):
		return "archiving"
	case string(provider.OpTrash):
		return "moving to trash"
	case string(provider.OpSpam), string(provider.OpNotSpam):
		return "changing spam status"
	case string(provider.OpMove), string(provider.OpMoveToInbox), string(provider.OpAddLabel), string(provider.OpRemoveLabel):
		return "moving messages"
	case string(provider.OpDelete):
		return "deleting messages"
	case opTag, opUntag, opRemoteTag:
		return "changing tags"
	}
	return "a change"
}
