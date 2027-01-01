package mail

import (
	"context"
	"net/textproto"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/classify"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/textfold"
)

var _ provider.Sink = (*worker)(nil)

// mbxEnv caches what storing and changing messages of one mailbox needs.
type mbxEnv struct {
	mbx          *mailboxRow
	caps         provider.Caps
	byRemote     map[string]*folderRow
	byID         map[string]*folderRow
	my           map[string]bool
	myDomains    []string
	prefs        userPrefs
	tagByLabel   map[string]string // label folder id → tag id
	tagByKeyword map[string]string // lowercase keyword → tag id
	remoteTags   map[string]bool   // tags represented in this mailbox
	now          time.Time

	// Loaded on first use (only storing new mail needs them).
	known       []string
	knownLoaded bool
	lang        i18n.Lang // language of security warnings (warnLang)
	langLoaded  bool
	// hasStale: the mailbox has messages whose ref is awaiting reconciliation
	// (worker.env sets it; without any, new mail skips that lookup).
	hasStale bool
}

// knownDomains returns the domains of the people the user wrote to (phishing
// hints compare a new sender against them). It is a join over the contacts,
// so it is read once per batch of new mail and never for commands.
func (s *Service) knownDomains(ctx context.Context, q querier, env *mbxEnv) ([]string, error) {
	if env.knownLoaded {
		return env.known, nil
	}
	known, err := queryStrings(ctx, q, `SELECT DISTINCT substr(ce.email, instr(ce.email, '@') + 1)
		FROM mail_contact_emails ce JOIN mail_contacts c ON c.id = ce.contact_id
		WHERE ce.user_id = ? AND c.known = 1 LIMIT 5000`, env.mbx.UserID)
	if err != nil {
		return nil, err
	}
	env.known, env.knownLoaded = known, true
	return known, nil
}

func (s *Service) newEnv(ctx context.Context, q querier, m *mailboxRow, caps provider.Caps) (*mbxEnv, error) {
	env := &mbxEnv{mbx: m, caps: caps, byRemote: map[string]*folderRow{}, byID: map[string]*folderRow{},
		tagByLabel: map[string]string{}, tagByKeyword: map[string]string{}, remoteTags: map[string]bool{}, now: s.nowUTC()}
	fs, err := s.listFolderRows(ctx, q, m.UserID, m.ID)
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		env.byRemote[f.RemoteID] = f
		env.byID[f.ID] = f
	}
	if env.my, err = s.myAddresses(ctx, q, m.UserID); err != nil {
		return nil, err
	}
	for a := range env.my {
		if _, d, ok := strings.Cut(a, "@"); ok {
			env.myDomains = append(env.myDomains, d)
		}
	}
	env.myDomains = sortedUniq(env.myDomains)
	rows, err := q.QueryContext(ctx, `SELECT tag_id, kind, remote FROM mail_tag_remotes WHERE mailbox_id = ?`, m.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tag, kind, remote string
		if err := rows.Scan(&tag, &kind, &remote); err != nil {
			rows.Close()
			return nil, err
		}
		env.remoteTags[tag] = true
		if kind == "label" {
			if f := env.byRemote[remote]; f != nil {
				env.tagByLabel[f.ID] = tag
			}
		} else {
			env.tagByKeyword[strings.ToLower(remote)] = tag
		}
	}
	rows.Close()
	env.prefs = s.prefs(ctx, m.UserID)
	return env, rows.Err()
}

func (w *worker) env(ctx context.Context, q querier) (*mbxEnv, error) {
	m, err := w.s.loadMailbox(ctx, q, "", w.id)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	caps := w.caps
	has := w.adapter != nil
	w.mu.Unlock()
	if !has {
		caps = w.s.capsOf(ctx, m)
	}
	env, err := w.s.newEnv(ctx, q, m, caps)
	if err != nil {
		return nil, err
	}
	// One probe of the (normally empty) partial index mail_messages_stale.
	var stale int
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mail_messages WHERE mailbox_id = ? AND stale = 1)`, w.id).Scan(&stale); err != nil {
		return nil, err
	}
	env.hasStale = stale == 1
	return env, nil
}

// roleFlags are the message-level view memberships derived from folders.
type roleFlags struct{ inbox, sent, drafts, trash, spam, archive bool }

func (env *mbxEnv) roles(folderIDs []string, draft bool) roleFlags {
	var r roleFlags
	other := false
	for _, id := range folderIDs {
		f := env.byID[id]
		if f == nil {
			continue
		}
		switch f.Role {
		case "inbox":
			r.inbox = true
		case "sent":
			r.sent = true
		case "drafts":
			r.drafts = true
		case "trash":
			r.trash = true
		case "spam":
			r.spam = true
		case "archive", "all":
			other = true
			if !env.caps.Labels {
				r.archive = true
			}
		}
	}
	if env.caps.Labels {
		r.archive = !r.inbox && !r.trash && !r.spam && !r.drafts && !draft && !r.sent
	}
	_ = other
	return r
}

func (r *msgRow) setRoles(f roleFlags) {
	r.InInbox, r.InSent, r.InDrafts, r.InTrash, r.InSpam, r.InArchive = f.inbox, f.sent, f.drafts, f.trash, f.spam, f.archive
}

func folderOrder(role string) int {
	switch role {
	case "inbox":
		return 0
	case "drafts":
		return 1
	case "sent":
		return 2
	case "archive":
		return 3
	case "all":
		return 4
	case "starred":
		return 5
	case "important":
		return 6
	case "spam":
		return 7
	case "trash":
		return 8
	}
	return 10
}

// ─── Folders ───

func (w *worker) Folders(ctx context.Context, folders []provider.Folder, complete bool) error {
	return w.s.storeFolders(ctx, w, folders, complete)
}

func (s *Service) storeFolders(ctx context.Context, w *worker, folders []provider.Folder, complete bool) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		env, err := w.env(ctx, tx)
		if err != nil {
			return err
		}
		now := store.FormatTime(s.nowUTC())
		seen := map[string]bool{}
		var emit, roleChanged []string
		for _, f := range folders {
			if f.RemoteID == "" {
				continue
			}
			seen[f.RemoteID] = true
			role := string(f.Role)
			if role == "" {
				role = "custom"
			}
			name := f.Name
			if name == "" {
				name = f.Path
			}
			path := f.Path
			if path == "" {
				path = name
			}
			if ex := env.byRemote[f.RemoteID]; ex != nil {
				if ex.Name == name && ex.Path == path && ex.ParentRemoteID == f.ParentRemoteID && ex.Role == role &&
					ex.Selectable == f.Selectable && ex.RemoteTotal == f.Total && ex.RemoteUnread == f.Unread {
					continue
				}
				if _, err := tx.Exec(`UPDATE mail_folders SET name = ?, path = ?, parent_remote_id = ?, role = ?, selectable = ?,
					remote_total = ?, remote_unread = ? WHERE id = ?`, name, path, f.ParentRemoteID, role, b2i(f.Selectable),
					f.Total, f.Unread, ex.ID); err != nil {
					return err
				}
				if ex.Role != role {
					roleChanged = append(roleChanged, ex.ID)
				}
				emit = append(emit, ex.ID)
				continue
			}
			id := FolderID(w.id, f.RemoteID)
			if _, err := tx.Exec(`INSERT INTO mail_folders(id, user_id, mailbox_id, remote_id, name, path, parent_remote_id, role,
				selectable, remote_total, remote_unread, sort_order, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				id, w.userID, w.id, f.RemoteID, name, path, f.ParentRemoteID, role, b2i(f.Selectable), f.Total, f.Unread,
				folderOrder(role), now); err != nil {
				return err
			}
			// Prefs stored before the folder was known here.
			if _, err := tx.Exec(`UPDATE mail_folder_prefs SET mailbox_id = ? WHERE user_id = ? AND folder_id = ? AND mailbox_id = ''`,
				w.id, w.userID, id); err != nil {
				return err
			}
			emit = append(emit, id)
		}
		var touchedThreads, deletedMsgs []string
		if complete {
			for remote, f := range env.byRemote {
				if seen[remote] || f.Role == "inbox" {
					continue
				}
				msgs, err := s.loadMessages(ctx, tx, `m.id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?)`, f.ID)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM mail_message_folders WHERE folder_id = ?`, f.ID); err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM mail_tag_remotes WHERE mailbox_id = ? AND kind = 'label' AND remote = ?`, w.id, remote); err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM mail_folders WHERE id = ?`, f.ID); err != nil {
					return err
				}
				delete(env.byID, f.ID)
				if err := s.d.Changes.Delete(tx, w.userID, entFolder, f.ID); err != nil {
					return err
				}
				var gone []*msgRow
				for _, m := range msgs {
					rest := make([]string, 0, len(m.FolderIDs))
					for _, id := range m.FolderIDs {
						if id != f.ID {
							rest = append(rest, id)
						}
					}
					touchedThreads = append(touchedThreads, m.ThreadID)
					if len(rest) == 0 && !env.caps.Labels {
						gone = append(gone, m)
						continue
					}
					m.FolderIDs = rest
					if err := s.writeRoleFlags(tx, m, env.roles(rest, m.Draft)); err != nil {
						return err
					}
				}
				if err := s.deleteMessageRows(ctx, tx, w.userID, gone); err != nil {
					return err
				}
				for _, m := range gone {
					deletedMsgs = append(deletedMsgs, m.ID)
				}
			}
		}
		if len(roleChanged) > 0 {
			env2, err := w.env(ctx, tx)
			if err != nil {
				return err
			}
			for _, fid := range roleChanged {
				msgs, err := s.loadMessages(ctx, tx, `m.id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?)`, fid)
				if err != nil {
					return err
				}
				for _, m := range msgs {
					if err := s.writeRoleFlags(tx, m, env2.roles(m.FolderIDs, m.Draft)); err != nil {
						return err
					}
					touchedThreads = append(touchedThreads, m.ThreadID)
				}
			}
		}
		if err := s.emitFolders(ctx, tx, w.userID, emit); err != nil {
			return err
		}
		if len(touchedThreads) == 0 {
			return nil
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, touchedThreads, env.prefs.Screener)
		if err != nil {
			return err
		}
		if w.bulk {
			w.dirty = true
			return nil
		}
		for _, id := range deletedMsgs {
			if err := s.d.Changes.Delete(tx, w.userID, entMessage, id); err != nil {
				return err
			}
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, res, nil)
	})
}

func (s *Service) writeRoleFlags(tx *store.Tx, m *msgRow, r roleFlags) error {
	m.setRoles(r)
	_, err := tx.Exec(`UPDATE mail_messages SET in_inbox = ?, in_sent = ?, in_drafts = ?, in_trash = ?, in_spam = ?, in_archive = ?
		WHERE id = ?`, b2i(r.inbox), b2i(r.sent), b2i(r.drafts), b2i(r.trash), b2i(r.spam), b2i(r.archive), m.ID)
	return err
}

// ─── Upsert ───

type upsertResult struct {
	row      *msgRow
	threads  []string
	folders  []string
	changed  bool
	newMail  bool
	needBody bool
	blocked  bool
	rescue   bool // in Spam, but the user took this sender's mail out of it before (notspam.go)
	// live: the message counts as a live change (emitted and, when new,
	// announced) rather than as history of a backfill.
	live bool
}

// heldEmit is new mail that was stored but not announced yet: its threads,
// messages and folders reach the change feed once rules ran, so clients see
// a new conversation once, in its final place (never in the inbox first and
// archived a moment later).
type heldEmit struct {
	threads, msgs, folders []string
}

// subset returns the part of res that belongs to the threads keep accepts.
func (res *recomputed) subset(keep func(threadID string) bool) *recomputed {
	out := &recomputed{summaries: map[string]mailapi.ThreadSummary{}, rep: res.rep, repRows: res.repRows, changed: res.changed, aggs: res.aggs}
	for id, sum := range res.summaries {
		if keep(id) {
			out.summaries[id] = sum
		}
	}
	for _, id := range res.emptied {
		if keep(id) {
			out.emptied = append(out.emptied, id)
		}
	}
	return out
}

// upsertChunk is how many messages one write transaction stores. There is a
// single writer: while a backfill stores a batch, every archive and mark-read
// waits for it. A hundred messages keep that wait to a few dozen
// milliseconds whatever batch size an adapter reports.
const upsertChunk = 100

func (w *worker) Upsert(ctx context.Context, msgs []provider.Message) error {
	for len(msgs) > upsertChunk {
		if err := w.upsertBatch(ctx, msgs[:upsertChunk]); err != nil {
			return err
		}
		msgs = msgs[upsertChunk:]
	}
	return w.upsertBatch(ctx, msgs)
}

// upsertBatch stores one transaction's worth of messages. Storing is
// idempotent: when a later batch fails, the adapter reports all of them again.
func (w *worker) upsertBatch(ctx context.Context, msgs []provider.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	s := w.s
	type rawJob struct {
		id   string
		raw  []byte
		live bool
	}
	var raws []rawJob
	var newMail []string
	var held *heldEmit
	w.upserted += len(msgs)
	// Rules (Hub only) run right after the commit; until then new mail is held
	// back from the change feed.
	hold := !s.client() && s.auto != nil
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		raws, newMail, held = nil, nil, nil
		env, err := w.env(ctx, tx)
		if err != nil {
			return err
		}
		var threads []string
		var liveThreads, liveChanged, liveFolders []string
		newThreads := map[string]bool{} // threads that received new mail
		var blocked, rescued []*msgRow
		quiet := false // something changed that is not announced on its own
		for i := range msgs {
			r, err := w.upsertOne(ctx, tx, env, &msgs[i])
			if err != nil {
				return err
			}
			if r == nil {
				continue
			}
			if changed, err := s.storeOutlookReactions(tx, env, &msgs[i], r.row); err != nil {
				return err
			} else if changed && !r.changed {
				r.changed = true // shows on the message (outlookreactions.go)
				r.threads = append(r.threads, r.row.ThreadID)
			}
			threads = append(threads, r.threads...)
			if r.live {
				liveThreads = append(liveThreads, r.threads...)
				liveFolders = append(liveFolders, r.folders...)
				if r.changed {
					liveChanged = append(liveChanged, r.row.ID)
				}
			} else {
				quiet = true
			}
			if r.needBody && len(msgs[i].Raw) > 0 && !w.watch {
				raws = append(raws, rawJob{r.row.ID, msgs[i].Raw, r.live})
			}
			if r.newMail {
				newMail = append(newMail, r.row.ID)
				newThreads[r.row.ThreadID] = true
			}
			if r.blocked {
				blocked = append(blocked, r.row)
			}
			if r.rescue {
				rescued = append(rescued, r.row)
				arrived := *r.row
				arrived.InSpam, arrived.InInbox = false, true
				if !s.client() && isNewMail(&arrived, env.now, msgTime(arrived.ReceivedAt), msgTime(arrived.Date)) {
					newMail = append(newMail, r.row.ID)
					newThreads[r.row.ThreadID] = true
				}
			}
		}
		if len(rescued) > 0 && s.client() {
			s.rescueLater(tx, w.userID, rescued)
		} else if len(rescued) > 0 {
			ops, err := s.localApply(ctx, tx, env, rescued, provider.OpNotSpam, opParams{})
			if err != nil {
				return err
			}
			if err := s.enqueueOps(ctx, tx, w.userID, w.id, "", ops); err != nil {
				return err
			}
			for _, m := range rescued {
				liveFolders = append(liveFolders, m.FolderIDs...)
			}
		}
		if len(blocked) > 0 {
			ops, err := s.localApply(ctx, tx, env, blocked, provider.OpSpam, opParams{})
			if err != nil {
				return err
			}
			if err := s.enqueueOps(ctx, tx, w.userID, w.id, "", ops); err != nil {
				return err
			}
			for _, m := range blocked {
				liveFolders = append(liveFolders, m.FolderIDs...)
			}
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, threads, env.prefs.Screener)
		if err != nil {
			return err
		}
		live := map[string]bool{}
		for _, id := range liveThreads {
			live[id] = true
		}
		if quiet {
			// History (a backfill or resync): the counts move, and of the
			// conversations only those at the top of a list are announced.
			w.countsDirty, w.listsStale = true, true
			if err := s.emitListHeads(ctx, tx, w.userID, res, live); err != nil {
				return err
			}
		}
		if len(liveThreads) == 0 {
			return nil
		}
		// Muted conversations: new mail never shows up in the inbox. The mute
		// step emits the threads it changes itself.
		muted := map[string]bool{}
		if !s.client() && len(newMail) > 0 {
			tids, err := s.archiveMutedTx(ctx, tx, w.userID, newMail)
			if err != nil {
				return err
			}
			for _, id := range tids {
				muted[id] = true
			}
		}
		if hold && len(newMail) > 0 {
			held = &heldEmit{msgs: newMail}
			for id := range newThreads {
				held.threads = append(held.threads, id)
			}
			sort.Strings(held.threads)
			held.folders = uniq(liveFolders)
			// Until announced, the mail is remembered here (a stop in between
			// must not lose it: recoverUnsettled).
			at := store.FormatTime(s.nowUTC())
			for _, id := range newMail {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO mail_unsettled(message_id, mailbox_id, created_at) VALUES (?, ?, ?)`, id, w.id, at); err != nil {
					return err
				}
			}
		} else if err := s.emitFolders(ctx, tx, w.userID, liveFolders); err != nil {
			return err
		}
		now := res.subset(func(id string) bool { return live[id] && !muted[id] && (held == nil || !newThreads[id]) })
		var changed []string
		for _, id := range liveChanged {
			if rep := res.repRows[res.rep[id]]; rep != nil && (muted[rep.ThreadID] || held != nil && newThreads[rep.ThreadID]) {
				continue
			}
			changed = append(changed, id)
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, now, changed)
	})
	if err != nil {
		return err
	}
	if held != nil {
		s.settleNewMail(ctx, w, newMail, held)
	}
	w.newMail = append(w.newMail, newMail...)
	for _, j := range raws {
		if err := s.storeBody(ctx, w.userID, j.id, j.raw, j.live); err != nil {
			s.log.Warn("store body", "message", j.id, "err", err)
		}
	}
	return nil
}

func headerMap(h textproto.MIMEHeader) map[string][]string {
	out := map[string][]string{}
	total := 0
	for k, v := range h {
		for _, x := range v {
			if total += len(x); total > 16<<10 {
				return out
			}
		}
		out[textproto.CanonicalMIMEHeaderKey(k)] = v
	}
	return out
}

func cleanAddrs(in []mailapi.Address) []mailapi.Address {
	out := make([]mailapi.Address, 0, len(in))
	for _, a := range in {
		a.Email = lower(a.Email)
		a.Name = strings.TrimSpace(a.Name)
		if a.Email == "" {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (s *Service) findByRef(ctx context.Context, q querier, mailboxID, key string) (*msgRow, error) {
	ms, err := s.loadMessages(ctx, q, `m.mailbox_id = ? AND m.ref_key = ?`, mailboxID, key)
	if err != nil || len(ms) == 0 {
		return nil, err
	}
	return ms[0], nil
}

// findStaleMatch finds a message whose ref became invalid (folder reset or
// move awaiting reconciliation) that is the same message as pm.
func (s *Service) findStaleMatch(ctx context.Context, q querier, mailboxID string, pm *provider.Message) (*msgRow, error) {
	var ms []*msgRow
	var err error
	if mid := strings.Trim(pm.MessageID, "<> "); mid != "" {
		ms, err = s.loadMessages(ctx, q, `m.mailbox_id = ? AND m.stale = 1 AND m.message_id_header = ?
			ORDER BY (m.folder_remote_id = ?) DESC, m.n LIMIT 1`, mailboxID, mid, pm.Ref.FolderRemoteID)
	} else if pm.From != nil {
		ms, err = s.loadMessages(ctx, q, `m.mailbox_id = ? AND m.stale = 1 AND m.message_id_header = '' AND m.from_email = ?
			AND m.subject = ? AND m.date = ? LIMIT 1`, mailboxID, lower(pm.From.Email), pm.Subject, store.FormatTime(pm.Date))
	}
	if err != nil || len(ms) == 0 {
		return nil, err
	}
	return ms[0], nil
}

// tagsFor derives the tag ids represented by labels/keywords. It creates
// tags for "$MC_<slug>" keywords and Microsoft categories on first sight.
func (s *Service) tagsFor(ctx context.Context, tx *store.Tx, env *mbxEnv, folderIDs, keywords []string) ([]string, error) {
	var out []string
	for _, f := range folderIDs {
		if t := env.tagByLabel[f]; t != "" {
			out = append(out, t)
		}
	}
	for _, kw := range keywords {
		lk := strings.ToLower(kw)
		if t := env.tagByKeyword[lk]; t != "" {
			out = append(out, t)
			continue
		}
		var tag string
		switch {
		case strings.HasPrefix(lk, "$mc_") && len(kw) > 4:
			if s.client() {
				// Tags are created by the Hub (mirrored here); only map known ones.
				err := tx.QueryRowContext(ctx, `SELECT id FROM mail_tags WHERE user_id = ? AND slug = ?`, env.mbx.UserID, slugify(kw[4:])).Scan(&tag)
				if isNoRows(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				break
			}
			t, err := s.ensureTag(ctx, tx, env.mbx.UserID, kw[4:])
			if err != nil {
				return nil, err
			}
			tag = t
		case env.mbx.Provider == string(provider.KindMicrosoft):
			// Outlook categories map to existing tags with the same name only.
			err := tx.QueryRowContext(ctx, `SELECT id FROM mail_tags WHERE user_id = ? AND (lower(name) = ? OR slug = ?)`,
				env.mbx.UserID, lk, slugify(kw)).Scan(&tag)
			if isNoRows(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
		default:
			continue
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO mail_tag_remotes(tag_id, mailbox_id, kind, remote) VALUES (?, ?, 'keyword', ?)`,
			tag, env.mbx.ID, kw); err != nil {
			return nil, err
		}
		env.tagByKeyword[lk] = tag
		env.remoteTags[tag] = true
		out = append(out, tag)
	}
	return sortedUniq(out), nil
}

// ownCopies marks the copies of a sent message that arrived before it (a note to
// self) as the user's own and returns their conversations.
func (s *Service) ownCopies(ctx context.Context, tx *store.Tx, sent *msgRow) ([]string, error) {
	if sent.MessageIDHeader == "" {
		return nil, nil
	}
	copies, err := s.loadMessagesLite(ctx, tx, `m.user_id = ? AND m.message_id_header = ? AND m.from_email = ? AND m.outgoing = 0 AND m.id != ?`,
		sent.UserID, sent.MessageIDHeader, sent.FromEmail, sent.ID)
	if err != nil {
		return nil, err
	}
	var threads []string
	for _, m := range copies {
		if phish.DMARCFailed(textproto.MIMEHeader(canonicalHeaders(s.headersOf(ctx, tx, m)))) {
			continue
		}
		if _, err := tx.Exec(`UPDATE mail_messages SET outgoing = 1, warnings = '[]' WHERE id = ?`, m.ID); err != nil {
			return nil, err
		}
		threads = append(threads, m.ThreadID)
	}
	return threads, nil
}

// headersOf are a message's stored headers, read when m doesn't carry them.
func (s *Service) headersOf(ctx context.Context, q querier, m *msgRow) map[string][]string {
	if m.Headers != nil {
		return m.Headers
	}
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT headers FROM mail_messages WHERE id = ?`, m.ID).Scan(&raw); err != nil {
		return nil
	}
	return parseJSON[map[string][]string](raw)
}

// warningsFor are the fake-mail hints of a received message.
func (s *Service) warningsFor(ctx context.Context, tx *store.Tx, env *mbxEnv, row *msgRow, hdr textproto.MIMEHeader, firstTime bool, impersonates string) ([]mailapi.SecurityWarning, error) {
	known, err := s.knownDomains(ctx, tx, env)
	if err != nil {
		return nil, err
	}
	return localWarnings(s.warnLang(ctx, env), phish.Check(phish.Input{From: mailapi.Address{Name: row.FromName, Email: row.FromEmail}, ReplyTo: row.ReplyTo,
		Headers: hdr, KnownDomains: known, MyDomains: env.myDomains, FirstTime: firstTime, ContactEmail: impersonates})), nil
}

func (w *worker) upsertOne(ctx context.Context, tx *store.Tx, env *mbxEnv, pm *provider.Message) (*upsertResult, error) {
	s := w.s
	if pm.Ref.RemoteID == "" {
		return nil, nil
	}
	existing, err := s.findByRef(ctx, tx, w.id, pm.Ref.Key())
	if err != nil {
		return nil, err
	}
	reconciled := false
	if existing == nil && env.hasStale {
		if existing, err = s.findStaleMatch(ctx, tx, w.id, pm); err != nil {
			return nil, err
		}
		reconciled = existing != nil
	}

	remoteFolders := pm.FolderRemoteIDs
	if len(remoteFolders) == 0 && pm.Ref.FolderRemoteID != "" {
		remoteFolders = []string{pm.Ref.FolderRemoteID}
	}
	var folderIDs []string
	for _, rf := range remoteFolders {
		if f := env.byRemote[rf]; f != nil {
			folderIDs = append(folderIDs, f.ID)
		}
	}
	folderIDs = sortedUniq(folderIDs)

	var from mailapi.Address
	if pm.From != nil {
		from = mailapi.Address{Name: strings.TrimSpace(pm.From.Name), Email: lower(pm.From.Email)}
	}
	received := pm.ReceivedAt
	if received.IsZero() {
		received = pm.Date
	}
	if received.IsZero() {
		received = env.now
	}
	date := pm.Date
	if date.IsZero() {
		date = received
	}
	hdr := pm.Headers
	if hdr == nil {
		hdr = textproto.MIMEHeader{}
	}
	refs := make([]string, 0, len(pm.References))
	for _, r := range pm.References {
		if r = strings.Trim(strings.TrimSpace(r), "<>"); r != "" {
			refs = append(refs, r)
		}
	}
	row := &msgRow{
		UserID: w.userID, MailboxID: w.id, RefKey: pm.Ref.Key(), RemoteID: pm.Ref.RemoteID,
		FolderRemoteID: pm.Ref.FolderRemoteID, ProviderThreadID: pm.ProviderThreadID,
		MessageIDHeader: strings.Trim(strings.TrimSpace(pm.MessageID), "<>"),
		InReplyTo:       strings.Trim(strings.TrimSpace(pm.InReplyTo), "<>"), Refs: refs,
		FromName: from.Name, FromEmail: from.Email,
		To: cleanAddrs(pm.To), Cc: cleanAddrs(pm.Cc), Bcc: cleanAddrs(pm.Bcc), ReplyTo: cleanAddrs(pm.ReplyTo),
		Subject: pm.Subject, Date: store.FormatTime(date), ReceivedAt: store.FormatTime(received),
		Snippet: strings.TrimSpace(pm.Snippet), Seen: pm.Seen, Flagged: pm.Flagged, Answered: pm.Answered, Draft: pm.Draft,
		Keywords: nonNil(pm.Keywords), Size: pm.Size, HasAttachments: pm.HasAttachments, Headers: headerMap(hdr),
		ListID: mailmime.ListID(hdr), ListUnsub: mailmime.ParseListUnsubscribe(hdr),
		Category: classify.Category(from, hdr, pm.Subject), Outgoing: env.my[from.Email], BodyState: "fetchable",
		FolderIDs: folderIDs,
	}
	if row.Snippet != "" {
		// Provider previews (IMAP partial body, Graph bodyPreview, ...) can be long and raw.
		row.Snippet = mailmime.Snippet(row.Snippet, 200)
	}
	tags, err := s.tagsFor(ctx, tx, env, folderIDs, pm.Keywords)
	if err != nil {
		return nil, err
	}
	res := &upsertResult{row: row, live: !w.bulk}
	now := store.FormatTime(env.now)

	if existing != nil {
		if pm.Headers == nil && len(existing.Headers) > 0 {
			// Some providers (Graph) omit headers on updates: keep what we have.
			row.Headers = existing.Headers
			eh := textproto.MIMEHeader(existing.Headers)
			row.ListID, row.ListUnsub = mailmime.ListID(eh), mailmime.ParseListUnsubscribe(eh)
			row.Category = classify.Category(from, eh, pm.Subject)
		}
		if row.Size == 0 {
			row.Size = existing.Size
		}
		if k := provider.Kind(env.mbx.Provider); k == provider.KindGmail || k == provider.KindMicrosoft {
			row.Answered = row.Answered || existing.Answered // not reported by these providers
		}
		row.ID, row.N, row.ThreadID = existing.ID, existing.N, existing.ThreadID
		row.BodyState, row.HasLink, row.HasInvite = existing.BodyState, existing.HasLink, existing.HasInvite
		row.AttachmentNames, row.Invite, row.InviteStatus = existing.AttachmentNames, existing.Invite, existing.InviteStatus
		row.CategoryOverride, row.Warnings = existing.CategoryOverride, existing.Warnings
		if row.Snippet == "" {
			row.Snippet = existing.Snippet
		}
		if existing.HasAttachments {
			row.HasAttachments = true
		} else if existing.BodyState == "available" {
			row.HasAttachments = false // the body knows better: a provider may count a signature as a file
		}
		// Local tags (not represented at this provider) survive.
		for _, t := range existing.TagIDs {
			if !env.remoteTags[t] {
				tags = append(tags, t)
			}
		}
		tags = sortedUniq(tags)
		if w.isPending(existing.ID) {
			// A queued operation will change this message: keep the optimistic state.
			row.Seen, row.Flagged, row.Answered, row.Draft = existing.Seen, existing.Flagged, existing.Answered, existing.Draft
			row.FolderIDs, tags = existing.FolderIDs, existing.TagIDs
		}
		if existing.Deleting {
			return nil, nil
		}
		row.setRoles(env.roles(row.FolderIDs, row.Draft))
		if row.Outgoing && !s.isOwnMail(ctx, tx, env, row, row.Headers, !existing.Outgoing) {
			row.Outgoing = false
			if existing.Outgoing {
				// Stored as the user's own before this was checked: no warnings yet.
				if row.Warnings, err = s.warningsFor(ctx, tx, env, row, textproto.MIMEHeader(canonicalHeaders(row.Headers)), false, ""); err != nil {
					return nil, err
				}
				if _, err := tx.Exec(`UPDATE mail_messages SET warnings = ? WHERE id = ?`, jsonString(row.Warnings), row.ID); err != nil {
					return nil, err
				}
			}
		}
		res.changed = existing.Seen != row.Seen || existing.Flagged != row.Flagged || existing.Answered != row.Answered ||
			existing.Draft != row.Draft || strings.Join(existing.FolderIDs, ",") != strings.Join(row.FolderIDs, ",") ||
			strings.Join(existing.TagIDs, ",") != strings.Join(tags, ",") || existing.Subject != row.Subject
		if _, err := tx.Exec(`UPDATE mail_messages SET ref_key = ?, remote_id = ?, folder_remote_id = ?, provider_thread_id = ?,
			message_id_header = ?, in_reply_to = ?, refs = ?, from_name = ?, from_email = ?, to_json = ?, cc_json = ?, bcc_json = ?,
			reply_to_json = ?, subject = ?, date = ?, received_at = ?, snippet = ?, seen = ?, flagged = ?, answered = ?, draft = ?,
			keywords = ?, size = ?, has_attachments = ?, headers = ?, list_id = ?, list_unsub = ?, category = ?, outgoing = ?,
			in_inbox = ?, in_sent = ?, in_drafts = ?, in_trash = ?, in_spam = ?, in_archive = ?, stale = 0, mark_key = ?, updated_at = ?
			WHERE id = ?`,
			row.RefKey, row.RemoteID, row.FolderRemoteID, row.ProviderThreadID, row.MessageIDHeader, row.InReplyTo,
			jsonString(row.Refs), row.FromName, row.FromEmail, jsonString(row.To), jsonString(row.Cc), jsonString(row.Bcc),
			jsonString(row.ReplyTo), row.Subject, row.Date, row.ReceivedAt, row.Snippet, b2i(row.Seen), b2i(row.Flagged),
			b2i(row.Answered), b2i(row.Draft), jsonString(row.Keywords), row.Size, b2i(row.HasAttachments),
			jsonString(row.Headers), row.ListID, nullJSON(row.ListUnsub), row.Category, b2i(row.Outgoing),
			b2i(row.InInbox), b2i(row.InSent), b2i(row.InDrafts), b2i(row.InTrash), b2i(row.InSpam), b2i(row.InArchive),
			markKey(row), now, row.ID); err != nil {
			return nil, err
		}
		res.threads = []string{row.ThreadID}
		res.folders = append(append([]string(nil), existing.FolderIDs...), row.FolderIDs...)
		if strings.Join(existing.FolderIDs, ",") != strings.Join(row.FolderIDs, ",") {
			if err := s.writeFolders(tx, row.ID, row.FolderIDs); err != nil {
				return nil, err
			}
		}
		if strings.Join(existing.TagIDs, ",") != strings.Join(tags, ",") {
			if err := s.writeTags(tx, row.ID, tags); err != nil {
				return nil, err
			}
		}
		row.TagIDs = tags
		if reconciled {
			res.changed = res.changed || false
		}
		if row.Outgoing && row.InSent && !existing.InSent { // a draft that was sent
			own, err := s.ownCopies(ctx, tx, row)
			if err != nil {
				return nil, err
			}
			res.threads = sortedUniq(append(res.threads, own...))
		}
		res.needBody = existing.BodyState != "available"
		return res, nil
	}

	// New message.
	row.TagIDs = tags
	row.setRoles(env.roles(row.FolderIDs, row.Draft))
	row.Outgoing = row.Outgoing && s.isOwnMail(ctx, tx, env, row, hdr, s.wasForeign(ctx, tx, row))
	if w.watch && (!row.InInbox || received.Before(env.now.Add(-watchWindow))) {
		// Watch mode keeps only recent inbox headers (DIRECT-MODE.md §7).
		return nil, nil
	}
	if row.ID, err = s.newMessageID(ctx, tx, w.id, pm.Ref); err != nil {
		return nil, err
	}
	// Mail that arrives while a backfill or resync runs is new mail, not
	// history: it is announced like any other (D-036).
	live := !w.bulk || (!w.bulkSince.IsZero() && received.After(w.bulkSince))
	res.live = live
	hub := !s.client()
	firstTime := false
	impersonates, notSpam := "", false
	duplicate := false
	screen := false
	if row.MessageIDHeader != "" {
		var x int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_messages WHERE user_id = ? AND message_id_header = ? LIMIT 1`, w.userID, row.MessageIDHeader).Scan(&x)
		duplicate = err == nil
	}
	// A message the account already had (moved back into a folder, synced
	// again) is not new: not counted, ruled, screened or notified again.
	known := false
	if live {
		if known, err = s.knownMessage(ctx, tx, w.userID, w.id, env.mbx.Email, row.MessageIDHeader, row.FromEmail, row.Subject); err != nil {
			return nil, err
		}
	}
	if duplicate || known {
		// Another copy (other mailbox/folder) was already counted.
	} else if env.my[from.Email] && !row.Outgoing {
		// The user's own address, not (yet) shown to be theirs: a note to self whose
		// copy in Sent comes later, or forged mail. Neither makes a contact, a
		// stranger for the Screener or a first message.
	} else if !row.Outgoing && from.Email != "" {
		prev, flags, err := s.bumpContactReceived(ctx, tx, w.userID, from, row.ReceivedAt)
		if err != nil {
			return nil, err
		}
		firstTime = live && prev == 0 && !flags.known
		notSpam = flags.notSpam && !flags.blocked
		if firstTime && !flags.vip {
			if impersonates, err = s.impersonatedContact(ctx, tx, w.userID, from); err != nil {
				return nil, err
			}
		}
		// Blocked senders and the Screener run on the Hub only (one executor).
		res.blocked = hub && live && flags.blocked && !row.InSpam && !row.InTrash && !row.Draft
		if hub && live && env.prefs.Screener && row.InInbox && !row.Draft && !flags.known && !flags.vip {
			switch {
			case flags.screening == "pending":
				screen = true
			case flags.screening == "none" && prev == 0:
				if err := s.writeSender(ctx, tx, w.userID, &senderRow{Email: from.Email, Screening: "pending"}); err != nil {
					return nil, err
				}
				screen = true
			}
		}
	} else if row.Outgoing && !row.Draft {
		rcpts := append(append(append([]mailapi.Address(nil), row.To...), row.Cc...), row.Bcc...)
		if err := s.bumpContactsSent(ctx, tx, w.userID, rcpts, row.Date, row.MessageIDHeader, env.my); err != nil {
			return nil, err
		}
	}
	if row.Outgoing {
		row.Warnings = []mailapi.SecurityWarning{}
	} else {
		if row.Warnings, err = s.warningsFor(ctx, tx, env, row, hdr, firstTime, impersonates); err != nil {
			return nil, err
		}
	}
	res.rescue = live && notSpam && !known && !duplicate && row.InSpam && !row.Draft && !row.Outgoing && s.genuineSender(ctx, tx, env.mbx, from.Email, hdr, row.Warnings)
	tid, merged, err := s.assignThread(ctx, tx, w.userID, w.id, row)
	if err != nil {
		return nil, err
	}
	row.ThreadID = tid
	r, err := tx.Exec(`INSERT INTO mail_messages(id, user_id, mailbox_id, thread_id, ref_key, remote_id, folder_remote_id,
		provider_thread_id, message_id_header, in_reply_to, refs, from_name, from_email, to_json, cc_json, bcc_json,
		reply_to_json, subject, date, received_at, snippet, seen, flagged, answered, draft, keywords, size, has_attachments,
		headers, list_id, list_unsub, category, outgoing, in_inbox, in_sent, in_drafts, in_trash, in_spam, in_archive,
		warnings, body_state, mark_key, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		row.ID, w.userID, w.id, tid, row.RefKey, row.RemoteID, row.FolderRemoteID, row.ProviderThreadID,
		row.MessageIDHeader, row.InReplyTo, jsonString(row.Refs), row.FromName, row.FromEmail, jsonString(row.To),
		jsonString(row.Cc), jsonString(row.Bcc), jsonString(row.ReplyTo), row.Subject, row.Date, row.ReceivedAt,
		row.Snippet, b2i(row.Seen), b2i(row.Flagged), b2i(row.Answered), b2i(row.Draft), jsonString(row.Keywords),
		row.Size, b2i(row.HasAttachments), jsonString(row.Headers), row.ListID, nullJSON(row.ListUnsub), row.Category,
		b2i(row.Outgoing), b2i(row.InInbox), b2i(row.InSent), b2i(row.InDrafts), b2i(row.InTrash), b2i(row.InSpam),
		b2i(row.InArchive), jsonString(nonNil(row.Warnings)), row.BodyState, markKey(row), now, now)
	if err != nil {
		return nil, err
	}
	row.N, _ = r.LastInsertId()
	if err := s.indexMessage(tx, row, "", ""); err != nil {
		return nil, err
	}
	if err := s.writeFolders(tx, row.ID, row.FolderIDs); err != nil {
		return nil, err
	}
	if err := s.writeTags(tx, row.ID, row.TagIDs); err != nil {
		return nil, err
	}
	if err := s.clearFollowUpsOnReply(ctx, tx, w.userID, row); err != nil {
		return nil, err
	}
	if screen {
		if err := s.setScreenedMark(ctx, tx, w.userID, row); err != nil {
			return nil, err
		}
	}
	res.threads = append([]string{tid}, merged...)
	res.folders = row.FolderIDs
	if row.Outgoing && row.InSent {
		own, err := s.ownCopies(ctx, tx, row)
		if err != nil {
			return nil, err
		}
		res.threads = sortedUniq(append(res.threads, own...))
	}
	res.changed = true
	res.needBody = true
	res.newMail = isNewMail(row, env.now, received, date) && live && !known && !res.blocked
	// Also for history: a conversation announced as a list head must not
	// linger once it was merged into another.
	for _, id := range merged {
		if err := s.d.Changes.Delete(tx, w.userID, entThread, id); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// ─── list heads during a backfill (D-009) ───

// listHead is how many of the newest conversations of a list count as its
// head: what a client has on screen and revalidates (a page is 50, a
// revalidation at most 200).
const listHead = 200

// emitListHeads announces, among the conversations a history batch changed,
// those that belong to the first listHead rows of a list they appear in (the
// inbox, sent, archive, starred, spam, trash, all mail, a folder, a tag).
//
// A backfill used to announce nothing and tell clients every five seconds to
// refetch every list; each refetch replaced rows the client already had and
// cut off what had been scrolled. Now the top of each list arrives like any
// other change, as it is stored (newest first, so it settles within the
// first batches), and the rest of the history arrives without a word: a
// client sees it when it scrolls there. skip names threads announced by the
// caller.
func (s *Service) emitListHeads(ctx context.Context, tx *store.Tx, userID string, res *recomputed, skip map[string]bool) error {
	for _, id := range res.emptied {
		if err := s.d.Changes.Delete(tx, userID, entThread, id); err != nil {
			return err
		}
	}
	// cutoff: the sort key of a list's listHead-th row ("" while it is shorter).
	cutoffs := map[string]string{}
	cutoff := func(key, query string, args ...any) (string, error) {
		if c, ok := cutoffs[key]; ok {
			return c, nil
		}
		var c string
		err := tx.QueryRowContext(ctx, query+` LIMIT 1 OFFSET ?`, append(args, listHead-1)...).Scan(&c)
		if err != nil && !isNoRows(err) {
			return "", err
		}
		cutoffs[key] = c
		return c, nil
	}
	const byUser = `SELECT sort_key FROM mail_threads WHERE user_id = ?`
	const newest = ` ORDER BY sort_key DESC, id DESC`
	ids := make([]string, 0, len(res.summaries))
	for id := range res.summaries {
		if res.changed[id] && !skip[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		sum, agg := res.summaries[id], res.aggs[id]
		type list struct {
			key, query string
			arg        any
		}
		lists := []list{{"all", byUser + newest, userID}}
		if sum.InInbox && sum.SnoozedUntil == "" && !sum.Screened {
			lists = append(lists, list{"inbox", byUser + ` AND in_inbox = 1 AND snoozed_until IS NULL AND screened = 0
				ORDER BY pinned DESC, sort_key DESC, id DESC`, userID})
		}
		for _, v := range []struct {
			in        bool
			key, cond string
		}{
			{agg.archive && !sum.InInbox, "archive", `in_archive = 1 AND in_inbox = 0`},
			{sum.Flagged, "starred", `flagged = 1`},
			{agg.spam, "spam", `in_spam = 1`},
			{agg.trash, "trash", `in_trash = 1`},
		} {
			if v.in {
				lists = append(lists, list{v.key, byUser + ` AND ` + v.cond + newest, userID})
			}
		}
		head := false
		if agg.sent {
			// Sent is ordered by the user's own newest message, not by replies.
			c, err := cutoff("sent", `SELECT sent_at FROM mail_threads WHERE user_id = ? AND in_sent = 1 ORDER BY sent_at DESC, id DESC`, userID)
			if err != nil {
				return err
			}
			head = sum.SentAt >= c
		}
		for _, l := range append(append([]string(nil), sum.FolderIDs...), sum.TagIDs...) {
			lists = append(lists, list{l, `SELECT sort_key FROM mail_thread_labels WHERE label_id = ? ORDER BY sort_key DESC, thread_id DESC`, l})
		}
		for _, l := range lists {
			if head {
				break
			}
			c, err := cutoff(l.key, l.query, l.arg)
			if err != nil {
				return err
			}
			if sum.SortKey >= c {
				head = true
				break
			}
		}
		if !head {
			continue
		}
		if err := s.d.Changes.Upsert(tx, userID, entThread, id, sum); err != nil {
			return err
		}
	}
	return nil
}

func nullJSON(v *mailapi.ListUnsubscribe) any {
	if v == nil {
		return nil
	}
	return jsonString(v)
}

func (s *Service) writeFolders(tx *store.Tx, msgID string, folderIDs []string) error {
	if _, err := tx.Exec(`DELETE FROM mail_message_folders WHERE message_id = ?`, msgID); err != nil {
		return err
	}
	for _, f := range uniq(folderIDs) {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO mail_message_folders(message_id, folder_id) VALUES (?, ?)`, msgID, f); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeTags(tx *store.Tx, msgID string, tagIDs []string) error {
	if _, err := tx.Exec(`DELETE FROM mail_message_tags WHERE message_id = ?`, msgID); err != nil {
		return err
	}
	for _, t := range uniq(tagIDs) {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO mail_message_tags(message_id, tag_id) VALUES (?, ?)`, msgID, t); err != nil {
			return err
		}
	}
	return nil
}

func addrText(as ...[]mailapi.Address) string {
	var b strings.Builder
	for _, list := range as {
		for _, a := range list {
			b.WriteString(a.Name)
			b.WriteByte(' ')
			b.WriteString(a.Email)
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// indexMessage (re)writes the message's full-text row. attText is the text
// found inside its attachments (attext), indexed with their names.
func (s *Service) indexMessage(tx *store.Tx, m *msgRow, body, attText string) error {
	if _, err := tx.Exec(`DELETE FROM mail_fts WHERE rowid = ?`, m.N); err != nil {
		return err
	}
	if body == "" {
		body = m.Snippet // until the body is fetched
	}
	if len(body) > 256<<10 {
		body = body[:256<<10]
	}
	_, err := tx.Exec(`INSERT INTO mail_fts(rowid, subject, sender, recipients, body, attachments) VALUES (?, ?, ?, ?, ?, ?)`,
		m.N, textfold.Segment(m.Subject), textfold.Segment(m.FromName+" "+m.FromEmail), textfold.Segment(addrText(m.To, m.Cc, m.Bcc)),
		textfold.Segment(body), textfold.Segment(joinNonEmpty(m.AttachmentNames, attText)))
	return err
}

func joinNonEmpty(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "\n" + b
}

// ─── Flags ───

func (w *worker) Flags(ctx context.Context, updates []provider.FlagUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	s := w.s
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		env, err := w.env(ctx, tx)
		if err != nil {
			return err
		}
		var threads, changed, folders []string
		for _, u := range updates {
			m, err := s.findByRef(ctx, tx, w.id, u.Ref.Key())
			if err != nil {
				return err
			}
			if m == nil || w.isPending(m.ID) || m.Deleting {
				continue
			}
			oldFolders := m.FolderIDs
			newFolders := m.FolderIDs
			if u.FolderRemoteIDs != nil {
				newFolders = nil
				for _, rf := range u.FolderRemoteIDs {
					if f := env.byRemote[rf]; f != nil {
						newFolders = append(newFolders, f.ID)
					}
				}
				newFolders = sortedUniq(newFolders)
			}
			tags := m.TagIDs
			if u.Keywords != nil || u.FolderRemoteIDs != nil {
				kws := u.Keywords
				if kws == nil {
					kws = m.Keywords
				}
				tags, err = s.tagsFor(ctx, tx, env, newFolders, kws)
				if err != nil {
					return err
				}
				for _, t := range m.TagIDs {
					if !env.remoteTags[t] {
						tags = append(tags, t)
					}
				}
				tags = sortedUniq(tags)
			}
			if k := provider.Kind(env.mbx.Provider); (k == provider.KindGmail || k == provider.KindMicrosoft) && m.Answered {
				u.Answered = true
			}
			foldersChanged := strings.Join(oldFolders, ",") != strings.Join(newFolders, ",")
			tagsChanged := strings.Join(m.TagIDs, ",") != strings.Join(tags, ",")
			if m.Seen == u.Seen && m.Flagged == u.Flagged && m.Answered == u.Answered && m.Draft == u.Draft &&
				!foldersChanged && !tagsChanged && (u.Keywords == nil || strings.Join(u.Keywords, ",") == strings.Join(m.Keywords, ",")) {
				continue
			}
			r := env.roles(newFolders, u.Draft)
			kw := m.Keywords
			if u.Keywords != nil {
				kw = u.Keywords
			}
			if _, err := tx.Exec(`UPDATE mail_messages SET seen = ?, flagged = ?, answered = ?, draft = ?, keywords = ?,
				in_inbox = ?, in_sent = ?, in_drafts = ?, in_trash = ?, in_spam = ?, in_archive = ?, updated_at = ? WHERE id = ?`,
				b2i(u.Seen), b2i(u.Flagged), b2i(u.Answered), b2i(u.Draft), jsonString(nonNil(kw)), b2i(r.inbox), b2i(r.sent),
				b2i(r.drafts), b2i(r.trash), b2i(r.spam), b2i(r.archive), store.FormatTime(env.now), m.ID); err != nil {
				return err
			}
			if foldersChanged {
				if err := s.writeFolders(tx, m.ID, newFolders); err != nil {
					return err
				}
			}
			if tagsChanged {
				if err := s.writeTags(tx, m.ID, tags); err != nil {
					return err
				}
			}
			threads = append(threads, m.ThreadID)
			changed = append(changed, m.ID)
			folders = append(append(folders, oldFolders...), newFolders...)
		}
		if len(threads) == 0 {
			return nil
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, threads, env.prefs.Screener)
		if err != nil {
			return err
		}
		if w.bulk {
			w.dirty = true
			return nil
		}
		if err := s.emitFolders(ctx, tx, w.userID, folders); err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, res, changed)
	})
}

// ─── Delete ───

func (w *worker) Delete(ctx context.Context, refs []provider.MessageRef) error {
	if len(refs) == 0 {
		return nil
	}
	s := w.s
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		env, err := w.env(ctx, tx)
		if err != nil {
			return err
		}
		var gone []*msgRow
		var threads, changed, folders []string
		for _, ref := range refs {
			m, err := s.findByRef(ctx, tx, w.id, ref.Key())
			if err != nil {
				return err
			}
			if m == nil || m.Stale {
				// Unknown, or awaiting reconciliation after our own move/reset.
				continue
			}
			threads = append(threads, m.ThreadID)
			folders = append(folders, m.FolderIDs...)
			if env.caps.Labels && ref.FolderRemoteID != "" {
				f := env.byRemote[ref.FolderRemoteID]
				var rest []string
				for _, id := range m.FolderIDs {
					if f == nil || id != f.ID {
						rest = append(rest, id)
					}
				}
				if len(rest) > 0 {
					if err := s.writeFolders(tx, m.ID, rest); err != nil {
						return err
					}
					if err := s.writeRoleFlags(tx, m, env.roles(rest, m.Draft)); err != nil {
						return err
					}
					changed = append(changed, m.ID)
					continue
				}
			}
			gone = append(gone, m)
		}
		if err := s.deleteMessageRows(ctx, tx, w.userID, gone); err != nil {
			return err
		}
		if len(threads) == 0 {
			return nil
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, threads, env.prefs.Screener)
		if err != nil {
			return err
		}
		if w.bulk {
			w.dirty = true
			return nil
		}
		for _, m := range gone {
			if r := res.rep[m.ID]; r == "" || r == m.ID {
				if err := s.d.Changes.Delete(tx, w.userID, entMessage, m.ID); err != nil {
					return err
				}
			}
		}
		if err := s.emitFolders(ctx, tx, w.userID, folders); err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, res, changed)
	})
}

// deleteMessageRows removes messages, their memberships, index rows and
// (after commit) their blobs.
func (s *Service) deleteMessageRows(ctx context.Context, tx *store.Tx, userID string, msgs []*msgRow) error {
	if err := s.rememberRemoved(tx, userID, msgs); err != nil {
		return err
	}
	for _, m := range msgs {
		for _, q := range []string{
			`DELETE FROM mail_fts WHERE rowid = ?`,
		} {
			if _, err := tx.Exec(q, m.N); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`DELETE FROM mail_message_folders WHERE message_id = ?`,
			`DELETE FROM mail_message_tags WHERE message_id = ?`,
			`DELETE FROM mail_attachments WHERE message_id = ?`,
			`DELETE FROM mail_outlook_reactions WHERE message_id = ?`,
			`DELETE FROM mail_messages WHERE id = ?`,
		} {
			if _, err := tx.Exec(q, m.ID); err != nil {
				return err
			}
		}
		id := m.ID
		tx.OnCommit(func() { s.removeBlobs(userID, id) })
	}
	return nil
}

// ─── ResetFolder ───

func (w *worker) ResetFolder(ctx context.Context, folderRemoteID string) error {
	s := w.s
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var folderID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM mail_folders WHERE mailbox_id = ? AND remote_id = ?`, w.id, folderRemoteID).Scan(&folderID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		now := store.FormatTime(s.nowUTC())
		if _, err := tx.Exec(`UPDATE mail_folders SET reset_at = ? WHERE id = ?`, now, folderID); err != nil {
			return err
		}
		// Keep every message visible; the refs are reconciled by Message-ID as
		// the folder re-syncs. What finds no match by the time the folder has
		// been read completely is removed then (dropUnmatchedStale).
		_, err = tx.Exec(`UPDATE mail_messages SET stale_since = CASE WHEN stale = 1 AND stale_since IS NOT NULL THEN stale_since ELSE ? END,
			stale = 1 WHERE mailbox_id = ? AND (folder_remote_id = ?
			OR id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?))`, now, w.id, folderRemoteID, folderID)
		return err
	})
}

// dropUnmatchedStale finishes folder resets. The caller holds the mailbox
// semaphore and the adapter just reported that nothing is left to sync
// (SyncResult.More is false), so every folder that was reset has been read
// again from start to end, and each of its messages on the server was matched
// to a stale row by Message-ID or stored as new. A row that is still stale
// since before the reset belongs to a message that is no longer in that
// folder on the server (expunged or moved there by someone else while the
// refs were invalid, when deletions could not be told apart). It would stay
// forever: listed, counted, never openable. It is removed here, with
// everything derived from it.
//
// Left alone: rows that went stale after the reset began (a move this engine
// made meanwhile; they match when their new copy is seen), rows older than a
// backfill limit (the server was not asked about them) and folders this sync
// did not cover (watch mode).
func (w *worker) dropUnmatchedStale(ctx context.Context, opts provider.SyncOptions) error {
	s := w.s
	var pending int
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_folders WHERE mailbox_id = ? AND reset_at IS NOT NULL`, w.id).Scan(&pending); err != nil || pending == 0 {
		return err
	}
	covered := func(remoteID string) bool {
		if opts.Folders == nil {
			return true
		}
		for _, f := range opts.Folders {
			if f == remoteID {
				return true
			}
		}
		return false
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		env, err := w.env(ctx, tx)
		if err != nil {
			return err
		}
		var gone []*msgRow
		seen := map[string]bool{}
		var folders []string
		for _, f := range env.byID {
			if f.ResetAt == "" || !covered(f.RemoteID) {
				continue
			}
			where := `m.mailbox_id = ? AND m.stale = 1 AND (m.stale_since IS NULL OR m.stale_since <= ?)
				AND (m.folder_remote_id = ? OR m.id IN (SELECT message_id FROM mail_message_folders WHERE folder_id = ?))`
			args := []any{w.id, f.ResetAt, f.RemoteID, f.ID}
			if !opts.BackfillBefore.IsZero() {
				where += ` AND m.received_at >= ?`
				args = append(args, store.FormatTime(opts.BackfillBefore))
			}
			msgs, err := s.loadMessagesLite(ctx, tx, where, args...)
			if err != nil {
				return err
			}
			for _, m := range msgs {
				if !seen[m.ID] {
					seen[m.ID] = true
					gone = append(gone, m)
					folders = append(folders, m.FolderIDs...)
				}
			}
			if _, err := tx.Exec(`UPDATE mail_folders SET reset_at = NULL WHERE id = ?`, f.ID); err != nil {
				return err
			}
		}
		if len(gone) == 0 {
			return nil
		}
		s.log.Info("removed messages that were gone after a folder reset", "mailbox", w.id, "messages", len(gone))
		if err := s.deleteMessageRows(ctx, tx, w.userID, gone); err != nil {
			return err
		}
		res, err := s.recomputeThreads(ctx, tx, w.userID, s.threadsOf(gone), env.prefs.Screener)
		if err != nil {
			return err
		}
		if w.bulk {
			w.dirty = true
			return nil
		}
		for _, m := range gone {
			if r := res.rep[m.ID]; r == "" || r == m.ID {
				if err := s.d.Changes.Delete(tx, w.userID, entMessage, m.ID); err != nil {
					return err
				}
			}
		}
		if err := s.emitFolders(ctx, tx, w.userID, folders); err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, w.userID, res, nil)
	})
}

// newMessageID returns the deterministic ID for a new message, or a random
// one when it is taken (a reconciled copy keeps its original identity).
func (s *Service) newMessageID(ctx context.Context, q querier, mailboxID string, ref provider.MessageRef) (string, error) {
	id := MessageID(mailboxID, ref)
	var x int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM mail_messages WHERE id = ?`, id).Scan(&x)
	if isNoRows(err) {
		return id, nil
	}
	if err != nil {
		return "", err
	}
	return ids.New(ids.Message), nil
}

var _ = sort.Strings
