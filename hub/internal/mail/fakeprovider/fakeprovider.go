// Package fakeprovider is an in-memory mail account implementing
// provider.Adapter, for tests of the sync engine and everything above it.
//
// An Account holds folders and messages and keeps a version counter; Sync
// reports the folder list and a newest-first backfill on the first calls,
// then replays changes (upserts, flag changes, deletes, folder resets)
// recorded since the version stored in the opaque state.
package fakeprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/provider"
)

// Account is a fake remote account.
type Account struct {
	mu sync.Mutex

	Kind provider.Kind
	Caps provider.Caps
	// Email the account answers to (the registry matches Config.Email).
	Email string

	folders    []provider.Folder
	folderVer  int64
	msgs       map[string]*entry // by ref key
	deleted    []refAt
	resets     []folderAt
	ver        int64
	nextUID    int
	uidValid   map[string]int
	raws       map[string][]byte // by Message-ID (survives ref changes)
	watchWakes []func()

	// Recorded calls.
	Applied []provider.Operation
	Created []provider.Folder
	Fetched []provider.MessageRef
	Sent    []provider.OutgoingMessage
	Imports []Imported
	Syncs   int
	// SyncOpts records the options of every Sync call.
	SyncOpts []provider.SyncOptions

	// Error injection (consumed by the next call when set via the helpers).
	CheckErr  error
	SyncErrs  []error
	ApplyErr  func(op provider.Operation) error
	FetchErr  error
	SyncDelay time.Duration
	// FetchDelay makes FetchRaw slow (a large message on a slow link).
	FetchDelay time.Duration
	// MaxConns, when set, is how many adapters may be open at once (a server
	// that limits connections per account): FetchRaw on one beyond the limit
	// fails like a refused login. Logins counts the refused attempts.
	MaxConns int
	Logins   int
	open     int
	// ReturnMoved makes IMAP-style moves report OperationResult.Moved (like
	// the real IMAP adapter); the next Sync still reports delete + add.
	ReturnMoved bool
	// NoRelist: backfills do not report provider.Relist when they end.
	NoRelist bool
	// Refreshable enables provider.Refresher (Refresh); Refreshed records it.
	Refreshable bool
	Refreshed   []provider.MessageRef
	// Searchable enables provider.Searcher (Search matches the words of the
	// subject, snippet and raw source); Searched records the queries.
	Searchable bool
	Searched   []provider.SearchQuery
	cursorGen  int
}

// ExpireCursor makes the next incremental Sync find its cursor expired (Gmail
// history gone, Graph syncStateNotFound): it restarts a full listing.
func (a *Account) ExpireCursor() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cursorGen++
}

// Vanish removes a message without recording the deletion: an incremental
// Sync never reports it (it went while the cursor was lost).
func (a *Account) Vanish(ref provider.MessageRef) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.msgs, ref.Key())
}

type entry struct {
	msg        provider.Message
	createdVer int64
	ver        int64
	flagsOnly  bool
}

type refAt struct {
	ver int64
	ref provider.MessageRef
}

type folderAt struct {
	ver    int64
	folder string
}

// New creates an empty IMAP-like account (folders, IDLE, keywords).
func New(email string) *Account {
	return &Account{Kind: provider.KindIMAP, Email: email, msgs: map[string]*entry{}, uidValid: map[string]int{},
		raws: map[string][]byte{}, nextUID: 1,
		Caps: provider.Caps{Watch: false, Keywords: true, FolderCreate: true, PollInterval: time.Hour}}
}

// NewGmail creates a Labels-capable account (Gmail-like).
func NewGmail(email string) *Account {
	a := New(email)
	a.Kind = provider.KindGmail
	a.Caps = provider.Caps{Labels: true, ServerSavesSent: true, Threads: true, FolderCreate: true, PollInterval: time.Hour}
	return a
}

// Registry returns a provider registry serving the given accounts by email
// for every adapter kind.
func Registry(accounts ...*Account) provider.Registry {
	byEmail := map[string]*Account{}
	for _, a := range accounts {
		byEmail[strings.ToLower(a.Email)] = a
	}
	f := func(cfg provider.Config) (provider.Adapter, error) {
		a := byEmail[strings.ToLower(cfg.Email)]
		if a == nil {
			return nil, fmt.Errorf("fakeprovider: no account %s", cfg.Email)
		}
		a.mu.Lock()
		a.open++
		over := a.MaxConns > 0 && a.open > a.MaxConns
		a.mu.Unlock()
		return &Adapter{acct: a, cfg: cfg, over: over}, nil
	}
	return provider.Registry{provider.KindIMAP: f, provider.KindGmail: f, provider.KindMicrosoft: f, provider.KindJMAP: f}
}

// ─── test helpers ───

// AddFolder adds (or updates) a folder.
func (a *Account) AddFolder(remoteID, name string, role provider.FolderRole) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, f := range a.folders {
		if f.RemoteID == remoteID {
			a.folders[i].Name, a.folders[i].Path, a.folders[i].Role = name, name, role
			a.ver++
			a.folderVer = a.ver
			return
		}
	}
	a.folders = append(a.folders, provider.Folder{RemoteID: remoteID, Name: name, Path: name, Role: role, Selectable: true, Total: -1, Unread: -1})
	a.uidValid[remoteID] = 1
	a.ver++
	a.folderVer = a.ver
}

// RemoveFolder deletes a folder and (non-Labels) its messages.
func (a *Account) RemoveFolder(remoteID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var rest []provider.Folder
	for _, f := range a.folders {
		if f.RemoteID != remoteID {
			rest = append(rest, f)
		}
	}
	a.folders = rest
	a.ver++
	a.folderVer = a.ver
}

func (a *Account) labels() bool { return a.Caps.Labels }

func (a *Account) newRef(folder string) provider.MessageRef {
	uid := a.nextUID
	a.nextUID++
	if a.labels() {
		return provider.MessageRef{RemoteID: fmt.Sprintf("m%d", uid)}
	}
	return provider.MessageRef{RemoteID: fmt.Sprintf("%d:%d", a.uidValid[folder], uid), FolderRemoteID: folder}
}

// Deliver adds a message in folder (Labels accounts: with that label) and
// returns its ref. Zero dates default to now.
func (a *Account) Deliver(folder string, m provider.Message) provider.MessageRef {
	a.mu.Lock()
	defer a.mu.Unlock()
	if m.Ref.RemoteID == "" {
		m.Ref = a.newRef(folder)
	}
	if len(m.FolderRemoteIDs) == 0 {
		m.FolderRemoteIDs = []string{folder}
	}
	if !a.labels() {
		m.FolderRemoteIDs = []string{m.Ref.FolderRemoteID}
	}
	if m.ReceivedAt.IsZero() {
		m.ReceivedAt = time.Now().UTC()
	}
	if m.Date.IsZero() {
		m.Date = m.ReceivedAt
	}
	if len(m.Raw) > 0 && m.MessageID != "" {
		a.raws[m.MessageID] = m.Raw
	}
	a.ver++
	a.msgs[m.Ref.Key()] = &entry{msg: m, createdVer: a.ver, ver: a.ver}
	return m.Ref
}

// SetRaw registers the raw source returned by FetchRaw for a Message-ID.
func (a *Account) SetRaw(messageID string, raw []byte) {
	a.mu.Lock()
	a.raws[messageID] = raw
	a.mu.Unlock()
}

// Update changes a message's state (flags, labels) as another client would.
func (a *Account) Update(ref provider.MessageRef, fn func(m *provider.Message)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.msgs[ref.Key()]
	if e == nil {
		return
	}
	fn(&e.msg)
	a.ver++
	e.ver, e.flagsOnly = a.ver, true
}

// Remove expunges a message.
func (a *Account) Remove(ref provider.MessageRef) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.remove(ref)
}

func (a *Account) remove(ref provider.MessageRef) {
	if _, ok := a.msgs[ref.Key()]; !ok {
		return
	}
	delete(a.msgs, ref.Key())
	a.ver++
	a.deleted = append(a.deleted, refAt{a.ver, ref})
}

// MoveTo moves a message to another folder the way IMAP does (new UID: the
// engine sees a delete and an add). Returns the new ref.
func (a *Account) MoveTo(ref provider.MessageRef, folder string) provider.MessageRef {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.moveTo(ref, folder)
}

func (a *Account) moveTo(ref provider.MessageRef, folder string) provider.MessageRef {
	e := a.msgs[ref.Key()]
	if e == nil {
		return ref
	}
	if a.labels() {
		e.msg.FolderRemoteIDs = []string{folder}
		a.ver++
		e.ver, e.flagsOnly = a.ver, true
		return ref
	}
	m := e.msg
	a.remove(ref)
	m.Ref = a.newRef(folder)
	m.FolderRemoteIDs = []string{folder}
	a.ver++
	a.msgs[m.Ref.Key()] = &entry{msg: m, createdVer: a.ver, ver: a.ver}
	return m.Ref
}

// ResetFolder simulates a UIDVALIDITY change: every ref in the folder changes.
func (a *Account) ResetFolder(folder string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.uidValid[folder]++
	a.ver++
	a.resets = append(a.resets, folderAt{a.ver, folder})
	var moved []*entry
	for k, e := range a.msgs {
		if e.msg.Ref.FolderRemoteID == folder {
			delete(a.msgs, k)
			moved = append(moved, e)
		}
	}
	for _, e := range moved {
		e.msg.Ref = a.newRef(folder)
		e.createdVer, e.ver, e.flagsOnly = a.ver, a.ver, false
		a.msgs[e.msg.Ref.Key()] = e
	}
}

// Message returns a copy of the message with that ref.
func (a *Account) Message(ref provider.MessageRef) (provider.Message, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.msgs[ref.Key()]
	if e == nil {
		return provider.Message{}, false
	}
	return e.msg, true
}

// Find returns the current ref of the message with that Message-ID.
func (a *Account) Find(messageID string) (provider.MessageRef, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.msgs {
		if e.msg.MessageID == messageID {
			return e.msg.Ref, true
		}
	}
	return provider.MessageRef{}, false
}

// Count returns the number of messages.
func (a *Account) Count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.msgs)
}

// Ops returns a copy of the applied operations.
func (a *Account) Ops() []provider.Operation {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]provider.Operation(nil), a.Applied...)
}

// ClearOps forgets recorded operations.
func (a *Account) ClearOps() {
	a.mu.Lock()
	a.Applied = nil
	a.mu.Unlock()
}

// WakeWatchers calls every wake function registered by Watch.
func (a *Account) WakeWatchers() {
	a.mu.Lock()
	ws := append([]func(){}, a.watchWakes...)
	a.mu.Unlock()
	for _, w := range ws {
		w()
	}
}

// ─── adapter ───

// Adapter is the provider.Adapter view of an Account.
type Adapter struct {
	acct   *Account
	cfg    provider.Config
	closed bool
	over   bool // opened beyond Account.MaxConns
}

func (d *Adapter) Kind() provider.Kind { return d.acct.Kind }
func (d *Adapter) Caps() provider.Caps {
	d.acct.mu.Lock()
	defer d.acct.mu.Unlock()
	return d.acct.Caps
}

func (d *Adapter) Check(ctx context.Context) error {
	d.acct.mu.Lock()
	defer d.acct.mu.Unlock()
	return d.acct.CheckErr
}

type state struct {
	V          int64     `json:"v"`
	Backfilled bool      `json:"b"`
	Cursor     int       `json:"c"`
	SnapVer    int64     `json:"s"`
	Snapshot   []string  `json:"keys,omitempty"`
	Gen        int       `json:"g,omitempty"`
	Since      time.Time `json:"since,omitempty"`
}

func (d *Adapter) Sync(ctx context.Context, raw []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	a := d.acct
	a.mu.Lock()
	a.Syncs++
	a.SyncOpts = append(a.SyncOpts, opts)
	if len(a.SyncErrs) > 0 {
		err := a.SyncErrs[0]
		a.SyncErrs = a.SyncErrs[1:]
		a.mu.Unlock()
		if err != nil {
			return provider.SyncResult{}, err
		}
		a.mu.Lock()
	}
	delay := a.SyncDelay
	a.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return provider.SyncResult{}, ctx.Err()
		}
	}
	var st state
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &st); err != nil {
			return provider.SyncResult{}, err
		}
	}
	batch := opts.BatchSize
	if batch <= 0 {
		batch = 200
	}
	a.mu.Lock()
	gen := a.cursorGen
	a.mu.Unlock()
	if len(raw) == 0 || (st.Backfilled && st.Gen != gen) {
		st = state{Gen: gen, Since: opts.StartedAt}
	}
	if !st.Backfilled {
		return d.backfill(ctx, st, sink, batch, opts)
	}
	return d.incremental(ctx, st, sink)
}

func (d *Adapter) backfill(ctx context.Context, st state, sink provider.Sink, batch int, opts provider.SyncOptions) (provider.SyncResult, error) {
	a := d.acct
	a.mu.Lock()
	if st.Snapshot == nil {
		// Freeze the set of messages to backfill (newest first) and the version.
		type kv struct {
			k string
			t time.Time
		}
		var all []kv
		for k, e := range a.msgs {
			if !opts.BackfillBefore.IsZero() && e.msg.ReceivedAt.Before(opts.BackfillBefore) {
				continue
			}
			all = append(all, kv{k, e.msg.ReceivedAt})
		}
		sort.Slice(all, func(i, j int) bool {
			if !all[i].t.Equal(all[j].t) {
				return all[i].t.After(all[j].t)
			}
			return all[i].k < all[j].k
		})
		st.Snapshot = make([]string, len(all))
		for i, x := range all {
			st.Snapshot[i] = x.k
		}
		st.SnapVer = a.ver
	}
	folders := append([]provider.Folder(nil), a.folders...)
	end := st.Cursor + batch
	if end > len(st.Snapshot) {
		end = len(st.Snapshot)
	}
	var msgs []provider.Message
	for _, k := range st.Snapshot[st.Cursor:end] {
		if e := a.msgs[k]; e != nil {
			msgs = append(msgs, e.msg)
		}
	}
	a.mu.Unlock()
	if st.Cursor == 0 {
		if err := sink.Folders(ctx, folders, true); err != nil {
			return provider.SyncResult{}, err
		}
	}
	if err := sink.Upsert(ctx, msgs); err != nil {
		return provider.SyncResult{}, err
	}
	st.Cursor = end
	more := st.Cursor < len(st.Snapshot)
	progress := 1.0
	if len(st.Snapshot) > 0 {
		progress = float64(st.Cursor) / float64(len(st.Snapshot))
	}
	if !more {
		since := st.Since
		st.Backfilled, st.V, st.Snapshot, st.Cursor, st.Since = true, st.SnapVer, nil, 0, time.Time{}
		// Catch up on anything that changed during the backfill.
		res, err := d.incremental(ctx, st, sink)
		if err != nil {
			return provider.SyncResult{}, err
		}
		res.Progress = 1
		a.mu.Lock()
		report := !a.NoRelist
		a.mu.Unlock()
		if report && !since.IsZero() {
			res.Relisted = []provider.Relist{{Since: since, After: opts.BackfillBefore}}
		}
		return res, nil
	}
	b, _ := json.Marshal(st)
	return provider.SyncResult{State: b, More: true, Progress: progress}, nil
}

func (d *Adapter) incremental(ctx context.Context, st state, sink provider.Sink) (provider.SyncResult, error) {
	a := d.acct
	a.mu.Lock()
	var folders []provider.Folder
	if a.folderVer > st.V {
		folders = append(folders, a.folders...)
	}
	var resets []string
	for _, r := range a.resets {
		if r.ver > st.V {
			resets = append(resets, r.folder)
		}
	}
	var dels []provider.MessageRef
	for _, r := range a.deleted {
		if r.ver > st.V {
			dels = append(dels, r.ref)
		}
	}
	var ups []provider.Message
	var flags []provider.FlagUpdate
	type sorted struct {
		v int64
		e *entry
	}
	var changed []sorted
	for _, e := range a.msgs {
		if e.ver > st.V {
			changed = append(changed, sorted{e.ver, e})
		}
	}
	sort.Slice(changed, func(i, j int) bool { return changed[i].v < changed[j].v })
	for _, c := range changed {
		e := c.e
		if e.createdVer > st.V || !e.flagsOnly {
			ups = append(ups, e.msg)
			continue
		}
		u := provider.FlagUpdate{Ref: e.msg.Ref, Seen: e.msg.Seen, Flagged: e.msg.Flagged, Answered: e.msg.Answered,
			Draft: e.msg.Draft, Keywords: append([]string{}, e.msg.Keywords...)}
		if a.labels() {
			u.FolderRemoteIDs = append([]string{}, e.msg.FolderRemoteIDs...)
		}
		flags = append(flags, u)
	}
	ver := a.ver
	a.mu.Unlock()

	if folders != nil {
		if err := sink.Folders(ctx, folders, true); err != nil {
			return provider.SyncResult{}, err
		}
	}
	for _, f := range resets {
		if err := sink.ResetFolder(ctx, f); err != nil {
			return provider.SyncResult{}, err
		}
	}
	if err := sink.Delete(ctx, dels); err != nil {
		return provider.SyncResult{}, err
	}
	if err := sink.Upsert(ctx, ups); err != nil {
		return provider.SyncResult{}, err
	}
	if err := sink.Flags(ctx, flags); err != nil {
		return provider.SyncResult{}, err
	}
	st.V = ver
	b, _ := json.Marshal(st)
	return provider.SyncResult{State: b, Progress: 1}, nil
}

// Refresh implements provider.Refresher when Account.Refreshable is set.
func (d *Adapter) Refresh(ctx context.Context, refs []provider.MessageRef, sink provider.Sink) error {
	a := d.acct
	a.mu.Lock()
	if !a.Refreshable {
		a.mu.Unlock()
		return provider.ErrNotSupported
	}
	a.Refreshed = append(a.Refreshed, refs...)
	var ups []provider.Message
	var gone []provider.MessageRef
	for _, ref := range refs {
		if e := a.msgs[ref.Key()]; e != nil {
			ups = append(ups, e.msg)
		} else {
			gone = append(gone, ref)
		}
	}
	a.mu.Unlock()
	if err := sink.Upsert(ctx, ups); err != nil {
		return err
	}
	return sink.Delete(ctx, gone)
}

func (d *Adapter) Watch(ctx context.Context, wake func()) error {
	a := d.acct
	a.mu.Lock()
	if !a.Caps.Watch {
		a.mu.Unlock()
		return provider.ErrNotSupported
	}
	a.watchWakes = append(a.watchWakes, wake)
	a.mu.Unlock()
	<-ctx.Done()
	return ctx.Err()
}

func (d *Adapter) FetchRaw(ctx context.Context, ref provider.MessageRef) ([]byte, error) {
	a := d.acct
	a.mu.Lock()
	if d.over {
		a.Logins++
		a.mu.Unlock()
		return nil, errors.New("[LIMIT] too many connections for this account")
	}
	a.Fetched = append(a.Fetched, ref)
	delay := a.FetchDelay
	a.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.FetchErr != nil {
		return nil, a.FetchErr
	}
	e := a.msgs[ref.Key()]
	if e == nil {
		return nil, &provider.PermanentError{Err: errors.New("no such message")}
	}
	if raw := a.raws[e.msg.MessageID]; raw != nil {
		if l := provider.FetchLimit(ctx); l > 0 && int64(len(raw)) > l {
			return nil, provider.ErrTooLarge
		}
		return raw, nil
	}
	if e.msg.Raw != nil {
		return e.msg.Raw, nil
	}
	return []byte(fmt.Sprintf("From: %s\r\nSubject: %s\r\nMessage-ID: <%s>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
		addr(e.msg.From), e.msg.Subject, e.msg.MessageID, e.msg.Snippet)), nil
}

func addr(a *provider.Address) string {
	if a == nil {
		return "unknown@example.invalid"
	}
	return a.String()
}

func (a *Account) folderByRole(role provider.FolderRole) string {
	for _, f := range a.folders {
		if f.Role == role {
			return f.RemoteID
		}
	}
	return ""
}

func without(list []string, drop ...string) []string {
	var out []string
	for _, x := range list {
		keep := true
		for _, d := range drop {
			if x == d {
				keep = false
			}
		}
		if keep {
			out = append(out, x)
		}
	}
	return out
}

func addUniq(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func (d *Adapter) Apply(ctx context.Context, op provider.Operation) (provider.OperationResult, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Applied = append(a.Applied, op)
	if a.ApplyErr != nil {
		if err := a.ApplyErr(op); err != nil {
			return provider.OperationResult{}, err
		}
	}
	res := provider.OperationResult{}
	inbox, trash, spam, archive := a.folderByRole(provider.RoleInbox), a.folderByRole(provider.RoleTrash),
		a.folderByRole(provider.RoleSpam), a.folderByRole(provider.RoleArchive)
	for _, ref := range op.Refs {
		e := a.msgs[ref.Key()]
		if e == nil {
			return res, &provider.PermanentError{Err: fmt.Errorf("message %s: %w", ref.RemoteID, provider.ErrGone)}
		}
		touch := func() { a.ver++; e.ver, e.flagsOnly = a.ver, true }
		move := func(target string) {
			if target == "" {
				return
			}
			if a.labels() {
				e.msg.FolderRemoteIDs = []string{target}
				touch()
				return
			}
			nr := a.moveTo(ref, target)
			if a.ReturnMoved {
				if res.Moved == nil {
					res.Moved = map[string]provider.MessageRef{}
				}
				res.Moved[ref.Key()] = nr
			}
		}
		switch op.Kind {
		case provider.OpSetSeen:
			e.msg.Seen = op.Value
			touch()
		case provider.OpSetFlagged:
			e.msg.Flagged = op.Value
			touch()
		case provider.OpSetAnswered:
			e.msg.Answered = op.Value
			touch()
		case provider.OpArchive:
			if a.labels() {
				e.msg.FolderRemoteIDs = without(e.msg.FolderRemoteIDs, inbox)
				touch()
			} else {
				move(archive)
			}
		case provider.OpMoveToInbox, provider.OpNotSpam:
			if a.labels() {
				e.msg.FolderRemoteIDs = addUniq(without(e.msg.FolderRemoteIDs, trash, spam), inbox)
				touch()
			} else {
				move(inbox)
			}
		case provider.OpTrash:
			if a.labels() {
				e.msg.FolderRemoteIDs = addUniq(without(e.msg.FolderRemoteIDs, inbox, spam), trash)
				touch()
			} else {
				move(trash)
			}
		case provider.OpSpam:
			if a.labels() {
				e.msg.FolderRemoteIDs = addUniq(without(e.msg.FolderRemoteIDs, inbox, trash), spam)
				touch()
			} else {
				move(spam)
			}
		case provider.OpMove:
			if a.labels() {
				// As the Gmail adapter does (providers/gmail/apply.go).
				var drop []string
				switch op.TargetFolderRemoteID {
				case trash:
					drop = []string{inbox, spam}
				case spam:
					drop = []string{inbox, trash}
				case inbox:
					drop = []string{trash, spam}
				default:
					if op.SourceFolderRemoteID == "" {
						drop = []string{inbox, trash, spam}
					}
				}
				if src := op.SourceFolderRemoteID; src != "" && src != op.TargetFolderRemoteID {
					drop = append(drop, src)
				}
				e.msg.FolderRemoteIDs = addUniq(without(e.msg.FolderRemoteIDs, drop...), op.TargetFolderRemoteID)
				touch()
			} else {
				move(op.TargetFolderRemoteID)
			}
		case provider.OpAddLabel:
			e.msg.FolderRemoteIDs = addUniq(e.msg.FolderRemoteIDs, op.TargetFolderRemoteID)
			touch()
		case provider.OpRemoveLabel:
			e.msg.FolderRemoteIDs = without(e.msg.FolderRemoteIDs, op.TargetFolderRemoteID)
			touch()
		case provider.OpAddKeyword:
			e.msg.Keywords = addUniq(e.msg.Keywords, op.Keyword)
			touch()
		case provider.OpRemoveKeyword:
			e.msg.Keywords = without(e.msg.Keywords, op.Keyword)
			touch()
		case provider.OpDelete:
			a.remove(ref)
		default:
			return res, provider.ErrNotSupported
		}
	}
	return res, nil
}

func (d *Adapter) Send(ctx context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Sent = append(a.Sent, msg)
	return provider.SendResult{}, nil
}

func (d *Adapter) CreateFolder(ctx context.Context, name, parent string) (provider.Folder, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Caps.FolderCreate {
		return provider.Folder{}, provider.ErrNotSupported
	}
	id := "Label_" + name
	if !a.labels() {
		id = name
		if parent != "" {
			id = parent + "/" + name
		}
	}
	path := name
	if j := a.folderIndex(parent); j >= 0 {
		path = a.folders[j].Path + "/" + name
	}
	f := provider.Folder{RemoteID: id, Name: name, Path: path, ParentRemoteID: parent, Role: provider.RoleCustom, Selectable: true, Total: 0, Unread: 0}
	a.folders = append(a.folders, f)
	a.ver++
	a.folderVer = a.ver
	a.uidValid[id] = 1
	a.Created = append(a.Created, f)
	return f, nil
}

func (d *Adapter) Close() error {
	d.acct.mu.Lock()
	if !d.closed {
		d.acct.open--
	}
	d.acct.mu.Unlock()
	d.closed = true
	return nil
}

// Search implements provider.Searcher when the account is Searchable.
func (d *Adapter) Search(ctx context.Context, q provider.SearchQuery, limit int, sink provider.Sink) ([]provider.MessageRef, error) {
	a := d.acct
	a.mu.Lock()
	if !a.Searchable {
		a.mu.Unlock()
		return nil, provider.ErrNotSupported
	}
	a.Searched = append(a.Searched, q)
	var found []provider.Message
	for _, e := range a.msgs {
		text := strings.ToLower(e.msg.Subject + " " + e.msg.Snippet + " " + string(a.raws[e.msg.MessageID]) + " " + string(e.msg.Raw))
		ok := true
		for _, t := range q.Text {
			ok = ok && strings.Contains(text, strings.ToLower(t))
		}
		for _, f := range q.From {
			ok = ok && e.msg.From != nil && strings.Contains(strings.ToLower(e.msg.From.Email+" "+e.msg.From.Name), strings.ToLower(f))
		}
		if ok {
			found = append(found, e.msg)
		}
	}
	a.mu.Unlock()
	sort.Slice(found, func(i, j int) bool { return found[i].ReceivedAt.After(found[j].ReceivedAt) })
	if limit > 0 && len(found) > limit {
		found = found[:limit]
	}
	refs := make([]provider.MessageRef, 0, len(found))
	for _, m := range found {
		refs = append(refs, m.Ref)
	}
	if len(found) > 0 {
		if err := sink.Upsert(ctx, found); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// ─── folder management (provider.FolderManager) ───

var _ provider.FolderManager = (*Adapter)(nil)

// ListFolders implements provider.FolderManager.
func (d *Adapter) ListFolders(ctx context.Context) ([]provider.Folder, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]provider.Folder(nil), a.folders...), nil
}

// FolderDeleteMail implements provider.FolderManager.
func (d *Adapter) FolderDeleteMail() string {
	if d.acct.labels() {
		return provider.FolderMailKept
	}
	return provider.FolderMailToTrash
}

func (a *Account) folderIndex(remoteID string) int {
	for i, f := range a.folders {
		if f.RemoteID == remoteID {
			return i
		}
	}
	return -1
}

// inTree reports whether id is root or below it (by ParentRemoteID).
func (a *Account) inTree(id, root string) bool {
	for seen := 0; id != "" && seen < 64; seen++ {
		if id == root {
			return true
		}
		i := a.folderIndex(id)
		if i < 0 {
			return false
		}
		id = a.folders[i].ParentRemoteID
	}
	return false
}

// UpdateFolder implements provider.FolderManager. Labels accounts keep ids;
// IMAP-like ones get new ids ("parent/name"), and their messages new refs.
func (d *Adapter) UpdateFolder(ctx context.Context, remoteID, name, parent string) (provider.Folder, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.folderIndex(remoteID)
	if i < 0 {
		return provider.Folder{}, &provider.PermanentError{Err: fmt.Errorf("folder %w", provider.ErrGone)}
	}
	if a.folders[i].Role != provider.RoleCustom {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("system folder")}
	}
	if parent != "" && (a.folderIndex(parent) < 0 || a.inTree(parent, remoteID)) {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("bad parent")}
	}
	for _, f := range a.folders {
		if f.RemoteID != remoteID && f.ParentRemoteID == parent && strings.EqualFold(f.Name, name) {
			return provider.Folder{}, &provider.PermanentError{Err: provider.ErrFolderExists}
		}
	}
	path := func(p string) string {
		if j := a.folderIndex(p); j >= 0 {
			return a.folders[j].Path + "/"
		}
		return ""
	}
	var tree []int
	for j := range a.folders {
		if a.inTree(a.folders[j].RemoteID, remoteID) {
			tree = append(tree, j)
		}
	}
	oldPath := a.folders[i].Path
	newPath := path(parent) + name
	newID := remoteID
	if !a.labels() {
		newID = newPath
	}
	idMap := map[string]string{}
	for _, j := range tree {
		f := &a.folders[j]
		f.Path = newPath + strings.TrimPrefix(f.Path, oldPath)
		if !a.labels() {
			idMap[f.RemoteID] = newID + strings.TrimPrefix(f.RemoteID, remoteID)
		}
	}
	a.folders[i].Name, a.folders[i].ParentRemoteID = name, parent
	for _, j := range tree {
		f := &a.folders[j]
		if nid, ok := idMap[f.RemoteID]; ok {
			a.uidValid[nid] = a.uidValid[f.RemoteID]
			f.RemoteID = nid
		}
		if nid, ok := idMap[f.ParentRemoteID]; ok {
			f.ParentRemoteID = nid
		}
	}
	for old, nid := range idMap {
		var refs []provider.MessageRef
		for _, e := range a.msgs {
			if e.msg.Ref.FolderRemoteID == old {
				refs = append(refs, e.msg.Ref)
			}
		}
		for _, r := range refs {
			a.moveTo(r, nid)
		}
	}
	a.ver++
	a.folderVer = a.ver
	return a.folders[i], nil
}

// DeleteFolder implements provider.FolderManager: IMAP-like accounts move
// the mail to the trash, Labels accounts drop the label.
func (d *Adapter) DeleteFolder(ctx context.Context, remoteID string) error {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.folderIndex(remoteID)
	if i < 0 {
		return nil
	}
	if a.folders[i].Role != provider.RoleCustom {
		return &provider.PermanentError{Err: errors.New("system folder")}
	}
	gone := map[string]bool{}
	for _, f := range a.folders {
		if a.inTree(f.RemoteID, remoteID) {
			gone[f.RemoteID] = true
		}
	}
	trash := a.folderByRole(provider.RoleTrash)
	for _, e := range a.msgs {
		if a.labels() {
			var rest []string
			for _, id := range e.msg.FolderRemoteIDs {
				if !gone[id] {
					rest = append(rest, id)
				}
			}
			if len(rest) != len(e.msg.FolderRemoteIDs) {
				e.msg.FolderRemoteIDs = rest
				a.ver++
				e.ver, e.flagsOnly = a.ver, true
			}
		}
	}
	if !a.labels() {
		var refs []provider.MessageRef
		for _, e := range a.msgs {
			if gone[e.msg.Ref.FolderRemoteID] {
				refs = append(refs, e.msg.Ref)
			}
		}
		for _, r := range refs {
			if trash != "" {
				a.moveTo(r, trash)
			} else {
				a.remove(r)
			}
		}
	}
	var rest []provider.Folder
	for _, f := range a.folders {
		if !gone[f.RemoteID] {
			rest = append(rest, f)
		}
	}
	a.folders = rest
	a.ver++
	a.folderVer = a.ver
	return nil
}

// Imported records the messages stored with Import (provider.Importer).
type Imported struct {
	Folder string
	Raw    []byte
	Opt    provider.ImportOptions
}

var _ provider.Importer = (*Adapter)(nil)

// Import implements provider.Importer: the message is delivered into folder
// (its Message-ID header becomes the message's) and recorded in Imports.
func (d *Adapter) Import(ctx context.Context, folder string, raw []byte, opt provider.ImportOptions) (*provider.MessageRef, error) {
	a := d.acct
	mid := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.ToLower(line), "message-id:") {
			mid = strings.Trim(strings.TrimSpace(line[len("message-id:"):]), "<>")
		}
		if strings.TrimSpace(line) == "" {
			break
		}
	}
	a.mu.Lock()
	a.Imports = append(a.Imports, Imported{Folder: folder, Raw: raw, Opt: opt})
	a.mu.Unlock()
	ref := a.Deliver(folder, provider.Message{MessageID: mid, Raw: raw, Seen: opt.Seen, Flagged: opt.Flagged, Answered: opt.Answered, ReceivedAt: opt.Received})
	return &ref, nil
}

var _ provider.MessageFinder = (*Adapter)(nil)

// FindInFolder implements provider.MessageFinder.
func (d *Adapter) FindInFolder(_ context.Context, folder, messageID string) ([]provider.MessageRef, error) {
	a := d.acct
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []provider.MessageRef
	for _, e := range a.msgs {
		if e.msg.MessageID == messageID && (e.msg.Ref.FolderRemoteID == folder || slices.Contains(e.msg.FolderRemoteIDs, folder)) {
			out = append(out, e.msg.Ref)
		}
	}
	return out, nil
}
