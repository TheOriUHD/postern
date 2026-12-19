package microsoft

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// syncState is the opaque cursor persisted by the engine. Delta and next
// links are absolute Graph URLs (each a few hundred bytes to ~2 KB).
type syncState struct {
	V         int                     `json:"v"`
	FoldersAt time.Time               `json:"foldersAt,omitempty"`
	WellKnown map[string]string       `json:"wellKnown,omitempty"`
	Folders   map[string]*folderState `json:"folders"`
	// Repair: messages whose delta item was partial and could not be read in
	// full (a transient error); they were stored as they were and are read
	// again on later steps.
	Repair []string `json:"repair,omitempty"`
}

// maxRepair caps the Repair list (oldest entries are dropped).
const maxRepair = 500

type folderState struct {
	Role       provider.FolderRole `json:"role,omitempty"`
	Next       string              `json:"next,omitempty"`       // @odata.nextLink while paging a round
	Delta      string              `json:"delta,omitempty"`      // @odata.deltaLink of the last finished round
	Backfilled bool                `json:"backfilled,omitempty"` // initial round finished
	Fetched    int                 `json:"fetched,omitempty"`    // messages seen in the initial round
	Total      int                 `json:"total,omitempty"`      // totalItemCount at last folder listing
	Newest     time.Time           `json:"newest,omitempty"`     // newest receivedDateTime seen
	// RelistSince: SyncOptions.StartedAt of the step that began the running
	// initial round, reported as a provider.Relist when the round ends.
	RelistSince time.Time `json:"relistSince,omitempty"`
}

// live reports whether the folder is in incremental mode.
func (f *folderState) live() bool { return f.Backfilled }

const messageSelect = "id,conversationId,internetMessageId,subject,from,sender,toRecipients," +
	"ccRecipients,bccRecipients,replyTo,receivedDateTime,sentDateTime,isRead,isDraft,flag," +
	"categories,hasAttachments,bodyPreview,parentFolderId"

type gEmail struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type gRecipient struct {
	EmailAddress gEmail `json:"emailAddress"`
}

type gHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type gMessage struct {
	ID      string `json:"id"`
	Removed *struct {
		Reason string `json:"reason"`
	} `json:"@removed,omitempty"`
	ConversationID    string       `json:"conversationId"`
	InternetMessageID string       `json:"internetMessageId"`
	Subject           *string      `json:"subject"` // nil: not in the response (a partial delta item)
	From              *gRecipient  `json:"from"`
	Sender            *gRecipient  `json:"sender"`
	ToRecipients      []gRecipient `json:"toRecipients"`
	CcRecipients      []gRecipient `json:"ccRecipients"`
	BccRecipients     []gRecipient `json:"bccRecipients"`
	ReplyTo           []gRecipient `json:"replyTo"`
	ReceivedDateTime  time.Time    `json:"receivedDateTime"`
	SentDateTime      time.Time    `json:"sentDateTime"`
	IsRead            bool         `json:"isRead"`
	IsDraft           bool         `json:"isDraft"`
	Flag              *struct {
		FlagStatus string `json:"flagStatus"`
	} `json:"flag"`
	Categories             []string  `json:"categories"`
	HasAttachments         bool      `json:"hasAttachments"`
	BodyPreview            string    `json:"bodyPreview"`
	ParentFolderID         string    `json:"parentFolderId"`
	InternetMessageHeaders []gHeader `json:"internetMessageHeaders"`
	// Outlook reactions (reactions.go), with the headers only.
	SingleValueExtendedProperties []gExtProp `json:"singleValueExtendedProperties"`
}

type deltaPage struct {
	Value     []gMessage `json:"value"`
	NextLink  string     `json:"@odata.nextLink"`
	DeltaLink string     `json:"@odata.deltaLink"`
}

func decodeState(b []byte) (*syncState, error) {
	st := &syncState{V: 1}
	if len(b) > 0 && string(b) != "null" {
		if err := json.Unmarshal(b, st); err != nil {
			return nil, fmt.Errorf("microsoft: invalid sync state: %w", err)
		}
	}
	if st.Folders == nil {
		st.Folders = map[string]*folderState{}
	}
	st.V = 1
	return st, nil
}

// Sync implements provider.Adapter. See the package comment for the design.
func (a *Adapter) Sync(ctx context.Context, state []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	st, err := decodeState(state)
	if err != nil {
		return provider.SyncResult{}, err
	}
	now := a.now()
	a.mu.Lock()
	if len(a.wellKnown) == 0 && len(st.WellKnown) > 0 {
		a.wellKnown = st.WellKnown
	}
	a.mu.Unlock()

	pageSize := opts.BatchSize
	if pageSize <= 0 {
		pageSize = defaultBatchSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	if pageSize < 10 {
		pageSize = 10
	}

	refresh := st.FoldersAt.IsZero() || now.Sub(st.FoldersAt) >= folderRefreshInterval
	if refresh {
		if err := a.refreshFolders(ctx, st, sink, now); err != nil {
			return provider.SyncResult{}, err
		}
	}

	ids := a.folderOrder(st, opts.Folders)
	vanished := false
	budget := pageSize * 4
	run := &syncRun{a: a, st: st, sink: sink, pageSize: pageSize, batch: opts.BatchSize, now: now, before: opts.BackfillBefore,
		startedAt: opts.StartedAt}
	if run.batch <= 0 {
		run.batch = defaultBatchSize
	}

	// Live folders first: cheap, and keeps new mail flowing during backfill.
	for _, id := range ids {
		fs := st.Folders[id]
		if !fs.live() {
			continue
		}
		gone, err := run.incremental(ctx, id, fs)
		if err != nil {
			return provider.SyncResult{}, err
		}
		vanished = vanished || gone
	}
	// Then one backfill page per folder, in priority order, within budget.
	for _, id := range ids {
		fs := st.Folders[id]
		if fs == nil || fs.live() {
			continue
		}
		if budget <= 0 {
			break
		}
		n, gone, err := run.backfillPage(ctx, id, fs)
		if err != nil {
			return provider.SyncResult{}, err
		}
		budget -= n
		vanished = vanished || gone
	}
	if vanished && !refresh {
		if err := a.refreshFolders(ctx, st, sink, now); err != nil {
			return provider.SyncResult{}, err
		}
	}
	if err := run.repair(ctx); err != nil {
		return provider.SyncResult{}, err
	}

	a.mu.Lock()
	st.WellKnown = a.wellKnown
	a.mu.Unlock()
	more, progress := st.progress()
	out, err := json.Marshal(st)
	if err != nil {
		return provider.SyncResult{}, err
	}
	return provider.SyncResult{State: out, More: more, Progress: progress, Relisted: run.relisted}, nil
}

// refreshFolders lists folders, reports them (complete) and reconciles the
// per-folder state.
func (a *Adapter) refreshFolders(ctx context.Context, st *syncState, sink provider.Sink, now time.Time) error {
	list, err := a.listFolders(ctx)
	if err != nil {
		return err
	}
	folders := make([]provider.Folder, len(list))
	present := make(map[string]bool, len(list))
	for i, f := range list {
		folders[i] = f.Folder
		present[f.RemoteID] = true
	}
	if err := sink.Folders(ctx, folders, true); err != nil {
		return err
	}
	for id := range st.Folders {
		if !present[id] {
			delete(st.Folders, id)
		}
	}
	for _, f := range list {
		fs := st.Folders[f.RemoteID]
		if fs == nil {
			fs = &folderState{}
			st.Folders[f.RemoteID] = fs
		}
		fs.Role = f.Role
		if f.Total >= 0 {
			fs.Total = f.Total
		}
	}
	st.FoldersAt = now
	return nil
}

// folderOrder returns the folder IDs to process this step, by role priority.
func (a *Adapter) folderOrder(st *syncState, only []string) []string {
	var ids []string
	if only != nil {
		seen := map[string]bool{}
		for _, id := range only {
			if st.Folders[id] != nil && !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	} else {
		for id := range st.Folders {
			ids = append(ids, id)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		pi, pj := rolePriority(st.Folders[ids[i]].Role), rolePriority(st.Folders[ids[j]].Role)
		if pi != pj {
			return pi < pj
		}
		fi, oki := a.cachedFolder(ids[i])
		fj, okj := a.cachedFolder(ids[j])
		if oki && okj && fi.Path != fj.Path {
			return fi.Path < fj.Path
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (st *syncState) progress() (more bool, progress float64) {
	var total, done float64
	for _, fs := range st.Folders {
		if !fs.Backfilled || fs.Next != "" {
			more = true
		}
		t := float64(fs.Total)
		if t <= 0 {
			continue
		}
		total += t
		if fs.Backfilled {
			done += t
		} else {
			done += min(float64(fs.Fetched), t)
		}
	}
	if !more {
		return false, 1
	}
	if total == 0 {
		return true, 0
	}
	p := done / total
	if p >= 1 {
		p = 0.99
	}
	return true, p
}

// syncRun carries per-step parameters.
type syncRun struct {
	a        *Adapter
	st       *syncState
	sink     provider.Sink
	pageSize int
	batch    int
	now      time.Time
	before   time.Time
	// startedAt: SyncOptions.StartedAt (zero: no relist reports).
	startedAt time.Time
	relisted  []provider.Relist
}

func (r *syncRun) initialURL(folderID string) string {
	q := "$select=" + messageSelect + "&$orderby=receivedDateTime+desc"
	if !r.before.IsZero() {
		q += "&$filter=receivedDateTime+ge+" + r.before.UTC().Format("2006-01-02T15:04:05Z")
	}
	return "/me/mailFolders/" + url.PathEscape(folderID) + "/messages/delta?" + q
}

func (r *syncRun) fetchPage(ctx context.Context, link string) (*deltaPage, error) {
	var page deltaPage
	err := r.a.getJSON(ctx, link, &page, "odata.maxpagesize="+strconv.Itoa(r.pageSize))
	if err != nil {
		return nil, err
	}
	return &page, nil
}

// backfillPage fetches one page of the folder's initial round. It returns
// the number of messages seen and whether the folder vanished.
func (r *syncRun) backfillPage(ctx context.Context, id string, fs *folderState) (int, bool, error) {
	link := fs.Next
	if link == "" {
		link = r.initialURL(id)
		if fs.RelistSince.IsZero() {
			// A restart keeps the earlier time: the rows touched since then
			// were seen by a listing too.
			fs.RelistSince = r.startedAt
		}
	}
	page, err := r.fetchPage(ctx, link)
	if err != nil {
		switch {
		case isSyncReset(err) && fs.Next != "":
			r.restart(fs)
			return 0, false, nil
		case isNotFound(err):
			delete(r.st.Folders, id)
			return 0, true, nil
		}
		return 0, false, err
	}
	enrich := func(m *provider.Message) bool {
		return !m.ReceivedAt.IsZero() && r.now.Sub(m.ReceivedAt) <= headerWindow
	}
	n, err := r.apply(ctx, id, fs, page, enrich)
	if err != nil {
		return 0, false, err
	}
	fs.Fetched += n
	if page.NextLink != "" {
		fs.Next = page.NextLink
	} else {
		fs.Next = ""
		fs.Delta = page.DeltaLink
		fs.Backfilled = true
		if !fs.RelistSince.IsZero() {
			// Every message of the folder (within the window) was reported.
			r.relisted = append(r.relisted, provider.Relist{Since: fs.RelistSince, Folders: []string{id}, After: r.before})
			fs.RelistSince = time.Time{}
		}
	}
	return n + 1, false, nil // +1 so empty pages still consume budget
}

// incremental follows the folder's delta link until a new delta link (or
// maxIncrementalPages pages). It reports whether the folder vanished.
func (r *syncRun) incremental(ctx context.Context, id string, fs *folderState) (bool, error) {
	for pages := 0; pages < maxIncrementalPages; pages++ {
		link := fs.Next
		if link == "" {
			link = fs.Delta
		}
		if link == "" {
			r.restart(fs)
			return false, nil
		}
		page, err := r.fetchPage(ctx, link)
		if err != nil {
			switch {
			case isSyncReset(err):
				r.a.log.Info("microsoft: delta token expired, restarting folder sync", "folder", id)
				r.restart(fs)
				return false, nil
			case isNotFound(err):
				delete(r.st.Folders, id)
				return true, nil
			}
			return false, err
		}
		watermark := fs.Newest
		all := len(page.Value) <= smallPageEnrichAll
		enrich := func(m *provider.Message) bool {
			return all || m.ReceivedAt.After(watermark)
		}
		if _, err := r.apply(ctx, id, fs, page, enrich); err != nil {
			return false, err
		}
		if page.NextLink != "" {
			fs.Next = page.NextLink
			continue
		}
		fs.Next = ""
		if page.DeltaLink != "" {
			fs.Delta = page.DeltaLink
		}
		return false, nil
	}
	return false, nil
}

// restart drops the folder's delta cursor so the next step begins a fresh
// initial round. Known messages are re-reported via Upsert; nothing is
// deleted.
func (r *syncRun) restart(fs *folderState) {
	fs.Next = ""
	fs.Delta = ""
	fs.Backfilled = false
	fs.Fetched = 0
}

// apply reports one delta page to the sink: changed items as Upsert (with
// header enrichment for messages selected by enrich), removed items as
// Delete after verification. It returns the number of changed items.
func (r *syncRun) apply(ctx context.Context, folderID string, fs *folderState, page *deltaPage, enrich func(*provider.Message) bool) (int, error) {
	var msgs []provider.Message
	var removed []string
	// Graph's delta sometimes returns an item with only some of the selected
	// properties (no subject, sender or receivedDateTime). Stored as is, it
	// shows no sender, no subject and the wrong time: read those in full.
	full, failed, err := r.a.completePartial(ctx, page.Value)
	if err != nil {
		return 0, err
	}
	for _, g := range page.Value {
		if partial(g) && g.Removed == nil && g.ID != "" {
			f, ok := full[g.ID]
			switch {
			case ok:
				g = f // may still lack a sender: then that is the message
			case failed[g.ID]:
				// Unreadable now: store what the delta gave and read it
				// again on a later step (the delta link moves on).
				r.st.addRepair(g.ID)
			default:
				continue // deleted meanwhile (404)
			}
		}
		if g.ID == "" {
			continue
		}
		if g.Removed != nil {
			removed = append(removed, g.ID)
			continue
		}
		m := toMessage(g, folderID)
		msgs = append(msgs, m)
		if m.ReceivedAt.After(fs.Newest) {
			fs.Newest = m.ReceivedAt
		}
	}
	var want []*provider.Message
	for i := range msgs {
		if enrich(&msgs[i]) {
			want = append(want, &msgs[i])
		}
	}
	if err := r.a.enrichHeaders(ctx, want); err != nil {
		return 0, err
	}
	for start := 0; start < len(msgs); start += r.batch {
		end := min(start+r.batch, len(msgs))
		if err := r.sink.Upsert(ctx, msgs[start:end]); err != nil {
			return 0, err
		}
	}
	if len(removed) > 0 {
		gone, err := r.a.verifyRemoved(ctx, folderID, removed, r.st)
		if err != nil {
			return 0, err
		}
		if len(gone) > 0 {
			refs := make([]provider.MessageRef, len(gone))
			for i, id := range gone {
				refs[i] = provider.MessageRef{RemoteID: id}
			}
			if err := r.sink.Delete(ctx, refs); err != nil {
				return 0, err
			}
		}
	}
	return len(msgs), nil
}

// verifyRemoved checks messages reported as removed from folderID. A
// message that still exists in another synced folder was moved (the
// destination's delta reports it), so only messages that are gone (404) or
// now live outside the synced folders are returned for deletion.
func (a *Adapter) verifyRemoved(ctx context.Context, folderID string, ids []string, st *syncState) ([]string, error) {
	reqs := make([]batchRequest, len(ids))
	for i, id := range ids {
		reqs[i] = newBatchRequest(http.MethodGet, "/me/messages/"+url.PathEscape(id)+"?$select=id,parentFolderId", nil)
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return nil, err
	}
	var gone []string
	for i, rr := range res {
		if rr.Err != nil {
			if isNotFound(rr.Err) {
				gone = append(gone, ids[i])
				continue
			}
			return nil, rr.Err
		}
		var m struct {
			ParentFolderID string `json:"parentFolderId"`
		}
		if err := json.Unmarshal(rr.Body, &m); err != nil {
			return nil, fmt.Errorf("microsoft: decoding message: %w", err)
		}
		if m.ParentFolderID == folderID {
			continue // still here (e.g. left a filtered delta window)
		}
		if st.Folders[m.ParentFolderID] != nil {
			continue // moved to another synced folder
		}
		gone = append(gone, ids[i])
	}
	return gone, nil
}

// interestingHeaders are kept from internetMessageHeaders.
var interestingHeaders = map[string]bool{
	"List-Unsubscribe":         true,
	"List-Unsubscribe-Post":    true,
	"List-Id":                  true,
	"List-Post":                true,
	"Authentication-Results":   true,
	"Auto-Submitted":           true,
	"Precedence":               true,
	"X-Auto-Response-Suppress": true,
	"In-Reply-To":              true,
	"References":               true,
	"Return-Path":              true,
	"X-Mailer":                 true,
	"X-Postern-Id":             true,
}

// enrichHeaders fills Headers/InReplyTo/References from
// internetMessageHeaders. Per-message failures other than throttling are
// ignored (headers are best effort); throttling and whole-batch failures are
// returned so the step is retried.
func (a *Adapter) enrichHeaders(ctx context.Context, msgs []*provider.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	reqs := make([]batchRequest, len(msgs))
	for i, m := range msgs {
		reqs[i] = newBatchRequest(http.MethodGet, "/me/messages/"+url.PathEscape(m.Ref.RemoteID)+"?$select=internetMessageHeaders&"+reactionsExpand(), nil)
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return err
	}
	for i, rr := range res {
		if rr.Err != nil {
			if _, ok := provider.RetryAfter(rr.Err); ok {
				return rr.Err
			}
			continue
		}
		var g gMessage
		if err := json.Unmarshal(rr.Body, &g); err != nil {
			continue
		}
		applyHeaders(msgs[i], g.InternetMessageHeaders)
		if v := reactionsValue(g.SingleValueExtendedProperties); v != "" {
			msgs[i].Headers.Set(ReactionsHeader, v)
		}
	}
	return nil
}

func applyHeaders(m *provider.Message, hs []gHeader) {
	h := textproto.MIMEHeader{}
	for _, x := range hs {
		k := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(x.Name))
		if interestingHeaders[k] {
			h.Add(k, strings.TrimSpace(x.Value))
		}
	}
	if ids := msgIDs(h.Get("In-Reply-To")); len(ids) > 0 {
		m.InReplyTo = ids[0]
	}
	if ids := msgIDs(strings.Join(h.Values("References"), " ")); len(ids) > 0 {
		m.References = ids
	}
	m.Headers = h
}

// msgIDs extracts message IDs ("<a@b>") from a header value, without
// brackets. Values without brackets are split on whitespace.
func msgIDs(v string) []string {
	var out []string
	for {
		i := strings.IndexByte(v, '<')
		if i < 0 {
			break
		}
		j := strings.IndexByte(v[i:], '>')
		if j < 0 {
			break
		}
		if id := strings.TrimSpace(v[i+1 : i+j]); id != "" {
			out = append(out, id)
		}
		v = v[i+j+1:]
	}
	if len(out) == 0 {
		for _, f := range strings.Fields(v) {
			out = append(out, strings.Trim(f, "<>"))
		}
	}
	return out
}

func toAddr(r *gRecipient) *provider.Address {
	if r == nil || (r.EmailAddress.Address == "" && r.EmailAddress.Name == "") {
		return nil
	}
	return &provider.Address{Name: r.EmailAddress.Name, Email: r.EmailAddress.Address}
}

func toAddrs(rs []gRecipient) []provider.Address {
	if len(rs) == 0 {
		return nil
	}
	out := make([]provider.Address, 0, len(rs))
	for _, r := range rs {
		if r.EmailAddress.Address == "" && r.EmailAddress.Name == "" {
			continue
		}
		out = append(out, provider.Address{Name: r.EmailAddress.Name, Email: r.EmailAddress.Address})
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// partial reports a delta item that lacks properties every message has: the
// received time, the subject key (empty is fine, absent is not) or both
// sender fields.
func partial(g gMessage) bool {
	return g.ReceivedDateTime.IsZero() || g.Subject == nil || (g.From == nil && g.Sender == nil && !g.IsDraft)
}

// completePartial reads the partial items of a delta page in full (one $batch
// per 20). Missing from the result: deleted meanwhile (404), or failed to
// read (listed in failed). A message that is still partial when read on its
// own (no sender at all) is returned as read.
func (a *Adapter) completePartial(ctx context.Context, items []gMessage) (map[string]gMessage, map[string]bool, error) {
	var ids []string
	for _, g := range items {
		if g.ID != "" && g.Removed == nil && partial(g) {
			ids = append(ids, g.ID)
		}
	}
	return a.readMessages(ctx, ids)
}

// readMessages reads messages by ID with the sync properties. Missing from
// both results: the message no longer exists.
func (a *Adapter) readMessages(ctx context.Context, ids []string) (map[string]gMessage, map[string]bool, error) {
	out := map[string]gMessage{}
	failed := map[string]bool{}
	for start := 0; start < len(ids); start += 20 {
		chunk := ids[start:min(start+20, len(ids))]
		reqs := make([]batchRequest, len(chunk))
		for i, id := range chunk {
			reqs[i] = newBatchRequest(http.MethodGet, "/me/messages/"+url.PathEscape(id)+"?$select="+messageSelect, nil)
		}
		res, err := a.batch(ctx, reqs)
		if err != nil {
			return nil, nil, err
		}
		for i, rr := range res {
			if rr.Err != nil {
				if _, ok := provider.RetryAfter(rr.Err); ok {
					return nil, nil, rr.Err
				}
				if provider.IsAuthError(rr.Err) {
					return nil, nil, rr.Err
				}
				if !isNotFound(rr.Err) {
					failed[chunk[i]] = true
				}
				continue
			}
			var g gMessage
			if json.Unmarshal(rr.Body, &g) == nil && g.ID != "" && !g.ReceivedDateTime.IsZero() && g.Subject != nil {
				out[chunk[i]] = g
			} else {
				failed[chunk[i]] = true
			}
		}
	}
	return out, failed, nil
}

func (st *syncState) addRepair(id string) {
	for _, x := range st.Repair {
		if x == id {
			return
		}
	}
	st.Repair = append(st.Repair, id)
	if len(st.Repair) > maxRepair {
		st.Repair = st.Repair[len(st.Repair)-maxRepair:]
	}
}

// repairPerStep bounds the re-reads of the Repair list per step.
const repairPerStep = 20

// repair reads messages of the Repair list again and stores them in full;
// the ones that are gone are deleted, the ones that still fail stay listed.
func (r *syncRun) repair(ctx context.Context) error {
	if len(r.st.Repair) == 0 {
		return nil
	}
	ids := r.st.Repair[:min(len(r.st.Repair), repairPerStep)]
	full, failed, err := r.a.readMessages(ctx, ids)
	if err != nil {
		return err
	}
	if err := r.a.storeRead(ctx, r.sink, ids, full, failed); err != nil {
		return err
	}
	rest := append([]string(nil), r.st.Repair[len(ids):]...)
	for _, id := range ids {
		if failed[id] {
			rest = append(rest, id) // to the back: others get their turn
		}
	}
	r.st.Repair = rest
	return nil
}

// storeRead reports what readMessages returned: read messages as Upsert
// (with headers), messages that no longer exist as Delete.
func (a *Adapter) storeRead(ctx context.Context, sink provider.Sink, ids []string, full map[string]gMessage, failed map[string]bool) error {
	var msgs []provider.Message
	var gone []provider.MessageRef
	for _, id := range ids {
		if g, ok := full[id]; ok {
			msgs = append(msgs, toMessage(g, g.ParentFolderID))
		} else if !failed[id] {
			gone = append(gone, provider.MessageRef{RemoteID: id})
		}
	}
	if len(msgs) > 0 {
		want := make([]*provider.Message, len(msgs))
		for i := range msgs {
			want[i] = &msgs[i]
		}
		if err := a.enrichHeaders(ctx, want); err != nil {
			return err
		}
		if err := sink.Upsert(ctx, msgs); err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		return sink.Delete(ctx, gone)
	}
	return nil
}

// Refresh implements provider.Refresher: it reads the given messages again
// and reports them (Upsert), or reports them deleted when they no longer
// exist. Used to repair rows stored from incomplete delta items.
func (a *Adapter) Refresh(ctx context.Context, refs []provider.MessageRef, sink provider.Sink) error {
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.RemoteID != "" {
			ids = append(ids, ref.RemoteID)
		}
	}
	full, failed, err := a.readMessages(ctx, ids)
	if err != nil {
		return err
	}
	return a.storeRead(ctx, sink, ids, full, failed)
}

func toMessage(g gMessage, folderID string) provider.Message {
	folder := g.ParentFolderID
	if folder == "" {
		folder = folderID
	}
	m := provider.Message{
		Ref:              provider.MessageRef{RemoteID: g.ID},
		FolderRemoteIDs:  []string{folder},
		ProviderThreadID: g.ConversationID,
		MessageID:        strings.TrimSpace(strings.Trim(strings.TrimSpace(g.InternetMessageID), "<>")),
		From:             toAddr(g.From),
		To:               toAddrs(g.ToRecipients),
		Cc:               toAddrs(g.CcRecipients),
		Bcc:              toAddrs(g.BccRecipients),
		ReplyTo:          toAddrs(g.ReplyTo),
		Subject:          deref(g.Subject),
		Date:             g.SentDateTime,
		ReceivedAt:       g.ReceivedDateTime,
		Seen:             g.IsRead,
		Flagged:          g.Flag != nil && strings.EqualFold(g.Flag.FlagStatus, "flagged"),
		Draft:            g.IsDraft,
		Keywords:         g.Categories,
		Snippet:          g.BodyPreview,
		HasAttachments:   g.HasAttachments,
	}
	if m.From == nil {
		m.From = toAddr(g.Sender)
	}
	if m.Date.IsZero() {
		m.Date = m.ReceivedAt
	}
	if len(g.InternetMessageHeaders) > 0 {
		applyHeaders(&m, g.InternetMessageHeaders)
	}
	return m
}
