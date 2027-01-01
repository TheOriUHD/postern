package imap

import (
	"context"
	"errors"
	"sort"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

const (
	recentWindow     = 500              // messages covered by the frequent flag resync
	recentEveryInbox = 1 * time.Minute  // flag resync interval for INBOX (no CONDSTORE)
	recentEveryOther = 15 * time.Minute // ... for other folders
	fullResyncEvery  = 6 * time.Hour    // whole-folder flag resync (no CONDSTORE)
	// condstoreExpungeEvery: under CONDSTORE the EXISTS count only shows an
	// expunge when no new mail arrived in the same interval; a UID
	// comparison runs at least this often (SY-03).
	condstoreExpungeEvery = 30 * time.Minute
	folderReportEvery     = 15 * time.Minute // re-send Folders (counts) at most this often when unchanged
	backfillBudgetMult    = 4                // messages per Sync step = mult * BatchSize
	syncStepTimeout       = 5 * time.Minute
)

// Sync implements provider.Adapter.
func (a *Adapter) Sync(ctx context.Context, state []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	ctx, cancel := withTimeout(ctx, syncStepTimeout)
	defer cancel()
	st, err := parseState(state)
	if err != nil {
		a.log.Warn("imap: discarding unreadable sync state; resyncing", "err", err)
		st, _ = parseState(nil)
	}
	batch := opts.BatchSize
	if batch <= 0 {
		batch = defaultBatch
	}

	lstart := time.Now()
	infos, err := a.listFolders(ctx)
	if err != nil {
		return provider.SyncResult{}, err
	}
	if d := time.Since(lstart); d > 500*time.Millisecond {
		a.log.Debug("imap: slow folder list", "took", d.Round(time.Millisecond), "folders", len(infos))
	}
	folders := reported(infos)
	for i, f := range folders {
		// Unread mail that is marked \Deleted doesn't count (the server's
		// UNSEEN includes it).
		if fs := st.Folders[f.RemoteID]; fs != nil && f.Unread > 0 {
			folders[i].Unread = max(f.Unread-fs.HiddenNew.Len(), 0)
		}
	}
	now := a.now()
	if h := folderHash(folders); h != st.FolderHash || now.Sub(st.FoldersAt) >= folderReportEvery {
		if err := sink.Folders(ctx, folders, true); err != nil {
			return provider.SyncResult{}, err
		}
		st.FolderHash, st.FoldersAt = h, now
	}
	for name := range st.Folders {
		if fi := a.folders[name]; fi == nil || !fi.sync {
			delete(st.Folders, name)
		}
	}

	var want map[string]bool
	if opts.Folders != nil {
		want = map[string]bool{}
		for _, f := range opts.Folders {
			want[f] = true
		}
	}
	step := &syncStep{sink: sink, opts: opts, batch: batch, budget: backfillBudgetMult * batch, explicit: want != nil}
	for _, fi := range infos {
		if !fi.sync || (want != nil && !want[fi.RemoteID]) {
			continue
		}
		fs := st.Folders[fi.RemoteID]
		if fs == nil {
			fs = &folderState{Digest: digests{}}
			st.Folders[fi.RemoteID] = fs
		}
		fstart := time.Now()
		err := a.syncFolder(ctx, fi, fs, step)
		if d := time.Since(fstart); d > 500*time.Millisecond {
			a.log.Debug("imap: slow folder step", "folder", fi.RemoteID, "took", d.Round(time.Millisecond))
		}
		if err != nil {
			if errors.Is(err, errNoSuchFolder) {
				// Deleted between LIST and SELECT: the next LIST drops it.
				delete(st.Folders, fi.RemoteID)
				continue
			}
			return provider.SyncResult{}, err
		}
	}

	res := provider.SyncResult{State: st.marshal(), More: step.pending, Relisted: step.relisted}
	var total, done float64
	for _, fs := range st.Folders {
		if backfillWanted(fs, opts) {
			res.More = true
		}
		t := float64(fs.Total)
		if t == 0 {
			continue
		}
		total += t
		if fs.Done {
			done += t
		} else {
			k := float64(fs.Known.Len())
			if k > t {
				k = t
			}
			done += k
		}
	}
	res.Progress = 1
	if total > 0 && res.More {
		res.Progress = done / total
		if res.Progress >= 1 {
			res.Progress = 0.99
		}
	}
	return res, nil
}

// syncStep carries per-call parameters through the folder loop.
type syncStep struct {
	sink     provider.Sink
	opts     provider.SyncOptions
	batch    int
	budget   int  // remaining messages this step may fetch for backfill / large influx
	explicit bool // folders were requested explicitly (Watch wake-up)
	pending  bool // new mail left unfetched because of the budget
	relisted []provider.Relist
}

// needsSelect decides from LIST-STATUS data whether a folder can be skipped.
func (a *Adapter) needsSelect(fi *folderInfo, fs *folderState, opts provider.SyncOptions, now time.Time, explicit bool) bool {
	if fs.UIDValidity == 0 || !fs.Done || !fs.HiddenChecked || explicit || fi.status == nil {
		return true
	}
	s := fi.status
	if s.UIDValidity != fs.UIDValidity || uint32(s.UIDNext) != fs.UIDNext || s.NumMessages == nil || *s.NumMessages != fs.Count {
		return true
	}
	if backfillWanted(fs, opts) {
		return true
	}
	if a.condstore() {
		return s.HighestModSeq == 0 || s.HighestModSeq != fs.HighestModSeq || now.Sub(fs.ExpungeAt) >= condstoreExpungeEvery
	}
	return a.recentDue(fi, fs, now) || now.Sub(fs.FullAt) >= fullResyncEvery
}

func (a *Adapter) recentDue(fi *folderInfo, fs *folderState, now time.Time) bool {
	every := recentEveryOther
	if fi.Role == provider.RoleInbox {
		every = recentEveryInbox
	}
	return now.Sub(fs.FlagsAt) >= every
}

// backfillWanted reports whether older history should still be fetched.
func backfillWanted(fs *folderState, opts provider.SyncOptions) bool {
	if !fs.Done {
		return true
	}
	if fs.BackfillUntil.IsZero() {
		return false // whole history done
	}
	return opts.BackfillBefore.IsZero() || opts.BackfillBefore.Before(fs.BackfillUntil)
}

// selectFolder SELECTs (or EXAMINEs) a mailbox.
func (a *Adapter) selectFolder(c *imapclient.Client, name string, readOnly bool) (*goimap.SelectData, error) {
	sel, err := c.Select(name, &goimap.SelectOptions{ReadOnly: readOnly, CondStore: a.condstore()}).Wait()
	if err != nil {
		a.selected = ""
		return nil, mapError(err)
	}
	a.selected, a.readOnly = name, readOnly
	if sel.UIDNext == 0 {
		// RFC 2060 servers may omit UIDNEXT: derive it from the last UID.
		sel.UIDNext = 1
		if sel.NumMessages > 0 {
			bufs, err := c.Fetch(goimap.SeqSetNum(sel.NumMessages), &goimap.FetchOptions{UID: true}).Collect()
			if err == nil && len(bufs) > 0 {
				sel.UIDNext = bufs[0].UID + 1
			}
		}
	}
	return sel, nil
}

// syncFolder runs one step for a folder: UIDVALIDITY check, new mail, flag
// changes, expunges and (budget permitting) one backfill batch.
func (a *Adapter) syncFolder(ctx context.Context, fi *folderInfo, fs *folderState, step *syncStep) error {
	now := a.now()
	sink, opts, explicit := step.sink, step.opts, step.explicit
	if fi.status == nil && fs.UIDValidity != 0 && fs.Done && !explicit && a.selected != fi.RemoteID {
		// No LIST-STATUS: a STATUS is cheaper than SELECT + FETCH when
		// nothing changed.
		_ = a.do(ctx, func(c *imapclient.Client) error {
			s, err := c.Status(fi.RemoteID, a.statusOptions()).Wait()
			if err == nil {
				fi.status = s
			}
			return nil
		})
	}
	if !a.needsSelect(fi, fs, opts, now, explicit) {
		return nil
	}
	name := fi.RemoteID
	return a.do(ctx, func(c *imapclient.Client) error {
		sel, err := a.selectFolder(c, name, true)
		if err != nil {
			return err
		}
		if fs.UIDValidity != 0 && sel.UIDValidity != fs.UIDValidity {
			a.log.Info("imap: UIDVALIDITY changed; resetting folder", "folder", name)
			if err := sink.ResetFolder(ctx, name); err != nil {
				return err
			}
			*fs = folderState{Digest: digests{}}
		}
		if fs.UIDValidity == 0 {
			fs.UIDValidity = sel.UIDValidity
			fs.UIDNext = uint32(sel.UIDNext)
			fs.Low = fs.UIDNext
			fs.HighestModSeq = sel.HighestModSeq
			fs.Count = sel.NumMessages
			fs.Total = 0 // set by the first backfill batch
			fs.FlagsAt, fs.FullAt, fs.ExpungeAt = now, now, now
			fs.Known = nil
			fs.RelistSince = opts.StartedAt
			fs.HiddenChecked = true
		}
		uv := fs.UIDValidity

		// 1. New messages (oldest first so UIDNext only moves forward).
		oldNext := fs.UIDNext
		newCount := 0
		if uint32(sel.UIDNext) > fs.UIDNext || sel.NumMessages > fs.Count {
			n, err := a.fetchNew(ctx, c, fi, fs, step)
			if err != nil {
				return err
			}
			newCount = n
		}

		if !fs.HiddenChecked {
			if err := a.findDeleted(ctx, c, name, fs, sink); err != nil {
				return err
			}
		}

		// 2. Flag changes for known messages.
		if fs.Known.Len() > 0 || fs.Hidden.Len() > 0 {
			if a.condstore() && fs.HighestModSeq != 0 && sel.HighestModSeq != 0 {
				if sel.HighestModSeq != fs.HighestModSeq {
					if err := a.condstoreFlags(ctx, c, name, fs, oldNext, sink); err != nil {
						return err
					}
				}
			} else {
				full := now.Sub(fs.FullAt) >= fullResyncEvery
				if full || explicit || a.recentDue(fi, fs, now) {
					if err := a.resyncFlags(ctx, c, name, fs, fs.UIDNext, full, sink); err != nil {
						return err
					}
					fs.FlagsAt = now
					if full {
						fs.FullAt = now
					}
				}
			}
		}
		if sel.HighestModSeq != 0 {
			fs.HighestModSeq = sel.HighestModSeq
		}

		// 3. Expunges: compare EXISTS with what we expect. Under CONDSTORE
		// (no periodic full flag resync) an expunge hides behind new mail
		// that arrived in the same interval (the counts balance), so the
		// UIDs are compared whenever new mail came in, and periodically.
		exists := sel.NumMessages
		if mb := c.Mailbox(); mb != nil {
			exists = mb.NumMessages
		}
		cs := a.condstore()
		check := exists != fs.Count+uint32(newCount) ||
			cs && (newCount > 0 || uint32(sel.UIDNext) != oldNext || now.Sub(fs.ExpungeAt) >= condstoreExpungeEvery)
		if check && (fs.Known.Len() > 0 || fs.Hidden.Len() > 0) {
			if err := a.detectExpunges(ctx, c, name, uv, fs, sink); err != nil {
				return err
			}
			fs.ExpungeAt = now
		}
		if mb := c.Mailbox(); mb != nil {
			exists = mb.NumMessages
		}
		fs.Count = exists

		// 4. Backfill one batch.
		if backfillWanted(fs, opts) && step.budget > 0 {
			if err := a.backfill(ctx, c, fi, fs, step); err != nil {
				return err
			}
		}
		if fs.Done && !fs.RelistSince.IsZero() {
			if fs.BackfillUntil.IsZero() {
				// The whole folder was listed from scratch.
				step.relisted = append(step.relisted, provider.Relist{Since: fs.RelistSince, Folders: []string{name}})
			}
			fs.RelistSince = time.Time{}
		}
		return nil
	})
}

// fetchNew fetches messages with UID >= fs.UIDNext in ascending batches.
func (a *Adapter) fetchNew(ctx context.Context, c *imapclient.Client, fi *folderInfo, fs *folderState, step *syncStep) (int, error) {
	data, err := c.UIDSearch(&goimap.SearchCriteria{UID: []goimap.UIDSet{{goimap.UIDRange{Start: goimap.UID(fs.UIDNext), Stop: 0}}}}, a.searchOpts()).Wait()
	if err != nil {
		return 0, mapError(err)
	}
	var uids []goimap.UID
	for _, u := range data.AllUIDs() {
		if uint32(u) >= fs.UIDNext {
			uids = append(uids, u)
		}
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	total := 0
	for len(uids) > 0 {
		n := min(len(uids), step.batch)
		chunk := uids[:n]
		uids = uids[n:]
		msgs, deleted, err := a.fetchMessages(ctx, c, fi.RemoteID, fs.UIDValidity, chunk, true)
		if err != nil {
			return total, err
		}
		for _, b := range deleted {
			fs.hide(uint32(b.UID), parseFlags(b.Flags).seen)
		}
		if len(msgs) > 0 {
			if err := step.sink.Upsert(ctx, msgs); err != nil {
				return total, err
			}
		}
		for _, m := range msgs {
			_, uid, _ := parseRemoteID(m.Ref.RemoteID)
			fs.Known.Add(uint32(uid))
			fs.Digest.add(uint32(uid), flagStringOf(m))
		}
		fs.UIDNext = uint32(chunk[len(chunk)-1]) + 1
		total += len(msgs) + len(deleted)
		// New mail is never starved by backfill, but a huge influx (e.g.
		// after weeks offline) is spread over several steps.
		step.budget -= len(msgs)
		if step.budget <= -step.batch*backfillBudgetMult && len(uids) > 0 {
			step.pending = true
			break
		}
	}
	return total, nil
}

func (a *Adapter) searchOpts() *goimap.SearchOptions {
	if a.caps.Has(goimap.CapESearch) || a.caps.Has(goimap.CapIMAP4rev2) {
		return &goimap.SearchOptions{ReturnAll: true}
	}
	return nil
}

// flagStringOf rebuilds the canonical flag string from a converted message.
func flagStringOf(m provider.Message) string {
	var fl []goimap.Flag
	if m.Seen {
		fl = append(fl, goimap.FlagSeen)
	}
	if m.Flagged {
		fl = append(fl, goimap.FlagFlagged)
	}
	if m.Answered {
		fl = append(fl, goimap.FlagAnswered)
	}
	if m.Draft {
		fl = append(fl, goimap.FlagDraft)
	}
	for _, k := range m.Keywords {
		fl = append(fl, goimap.Flag(k))
	}
	return flagString(fl)
}

// condstoreFlags uses CHANGEDSINCE to find flag changes.
func (a *Adapter) condstoreFlags(ctx context.Context, c *imapclient.Client, name string, fs *folderState, below uint32, sink provider.Sink) error {
	if fs.Low >= below {
		return nil
	}
	set := goimap.UIDSet{goimap.UIDRange{Start: goimap.UID(fs.Low), Stop: goimap.UID(below - 1)}}
	bufs, err := c.Fetch(set, &goimap.FetchOptions{UID: true, Flags: true, ModSeq: true, ChangedSince: fs.HighestModSeq}).Collect()
	if err != nil {
		return mapError(err)
	}
	var ups []provider.FlagUpdate
	var hidden []*imapclient.FetchMessageBuffer
	var back []goimap.UID
	for _, b := range bufs {
		u := uint32(b.UID)
		if u >= below {
			continue
		}
		deleted := parseFlags(b.Flags).deleted
		switch {
		case fs.Hidden.Contains(u):
			if !deleted {
				back = append(back, b.UID)
			} else {
				fs.hide(u, parseFlags(b.Flags).seen)
			}
		case !fs.Known.Contains(u):
		case deleted:
			hidden = append(hidden, b)
		default:
			ups = append(ups, flagUpdate(name, fs.UIDValidity, b))
		}
	}
	if len(ups) > 0 {
		if err := sink.Flags(ctx, ups); err != nil {
			return err
		}
	}
	if err := a.hideKnown(ctx, name, fs, hidden, sink); err != nil {
		return err
	}
	return a.unhideUIDs(ctx, c, name, fs, back, sink)
}

func flagUpdate(name string, uv uint32, b *imapclient.FetchMessageBuffer) provider.FlagUpdate {
	fb := parseFlags(b.Flags)
	return provider.FlagUpdate{
		Ref:      provider.MessageRef{RemoteID: remoteID(uv, b.UID), FolderRemoteID: name},
		Seen:     fb.seen,
		Flagged:  fb.flagged,
		Answered: fb.answered,
		Draft:    fb.draft,
		Keywords: fb.keywords,
	}
}

// resyncFlags fetches FLAGS for the recent window (or the whole backfilled
// range) and reports every known message in buckets whose digest changed.
// Known messages missing from the response were expunged.
func (a *Adapter) resyncFlags(ctx context.Context, c *imapclient.Client, name string, fs *folderState, below uint32, full bool, sink provider.Sink) error {
	if fs.Known.Len() == 0 && fs.Hidden.Len() == 0 || fs.Low >= below {
		return nil
	}
	lo := fs.Low
	if !full && fs.Known.Len() > 0 {
		lo = fs.Known.NthFromTop(recentWindow) &^ (1<<bucketShift - 1)
		if lo < fs.Low {
			lo = fs.Low
		}
	}
	if lo == 0 {
		lo = 1
	}
	set := goimap.UIDSet{goimap.UIDRange{Start: goimap.UID(lo), Stop: goimap.UID(below - 1)}}
	bufs, err := c.Fetch(set, &goimap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		return mapError(err)
	}
	cur := map[uint32]*imapclient.FetchMessageBuffer{}
	newDig := digests{}
	var hidden []*imapclient.FetchMessageBuffer
	var back []goimap.UID
	present := map[uint32]bool{}
	for _, b := range bufs {
		u := uint32(b.UID)
		if u < lo || u >= below {
			continue
		}
		present[u] = true
		deleted := parseFlags(b.Flags).deleted
		if fs.Hidden.Contains(u) {
			if !deleted {
				back = append(back, b.UID)
			} else {
				fs.hide(u, parseFlags(b.Flags).seen)
			}
			continue
		}
		if !fs.Known.Contains(u) {
			continue
		}
		if deleted {
			hidden = append(hidden, b)
			continue
		}
		cur[u] = b
		newDig.add(u, flagString(b.Flags))
	}
	// Expunged within the window.
	var gone []provider.MessageRef
	var goneUIDs []uint32
	fs.Known.Each(func(u uint32) {
		if u >= lo && u < below && !present[u] {
			gone = append(gone, provider.MessageRef{RemoteID: remoteID(fs.UIDValidity, goimap.UID(u)), FolderRemoteID: name})
			goneUIDs = append(goneUIDs, u)
		}
	})
	// lo is bucket-aligned (or equals fs.Low, below which nothing is
	// known), so every bucket in range is fully covered: compare digests.
	changed := map[uint32]bool{}
	firstBucket, lastBucket := lo>>bucketShift, (below-1)>>bucketShift
	for k := firstBucket; k <= lastBucket; k++ {
		if fs.Digest[k] != newDig[k] {
			changed[k] = true
		}
	}
	var ups []provider.FlagUpdate
	for u, b := range cur {
		if changed[u>>bucketShift] {
			ups = append(ups, flagUpdate(name, fs.UIDValidity, b))
		}
	}
	sort.Slice(ups, func(i, j int) bool { return ups[i].Ref.RemoteID > ups[j].Ref.RemoteID })
	if len(ups) > 0 {
		if err := sink.Flags(ctx, ups); err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		if err := sink.Delete(ctx, gone); err != nil {
			return err
		}
		for _, u := range goneUIDs {
			fs.Known.Remove(u)
		}
	}
	for k := firstBucket; k <= lastBucket; k++ {
		if v, ok := newDig[k]; ok {
			fs.Digest[k] = v
		} else {
			delete(fs.Digest, k)
		}
	}
	fs.dropGoneHidden(lo, below, func(u uint32) bool { return present[u] })
	if len(hidden) > 0 {
		var refs []provider.MessageRef
		for _, b := range hidden {
			refs = append(refs, provider.MessageRef{RemoteID: remoteID(fs.UIDValidity, b.UID), FolderRemoteID: name})
		}
		if err := sink.Delete(ctx, refs); err != nil {
			return err
		}
		for _, b := range hidden {
			// Not in newDig: the bucket digest is already without it.
			fs.hide(uint32(b.UID), parseFlags(b.Flags).seen)
			fs.Known.Remove(uint32(b.UID))
		}
	}
	return a.unhideUIDs(ctx, c, name, fs, back, sink)
}

// detectExpunges diffs the known set against UID SEARCH.
func (a *Adapter) detectExpunges(ctx context.Context, c *imapclient.Client, name string, uv uint32, fs *folderState, sink provider.Sink) error {
	lo := fs.Low
	if lo == 0 {
		lo = 1
	}
	data, err := c.UIDSearch(&goimap.SearchCriteria{UID: []goimap.UIDSet{{goimap.UIDRange{Start: goimap.UID(lo), Stop: 0}}}}, a.searchOpts()).Wait()
	if err != nil {
		return mapError(err)
	}
	present := fromIMAPSet(data.All)
	fs.dropGoneHidden(lo, ^uint32(0), present.Contains)
	var gone []provider.MessageRef
	var goneUIDs []uint32
	fs.Known.Each(func(u uint32) {
		if !present.Contains(u) {
			gone = append(gone, provider.MessageRef{RemoteID: remoteID(uv, goimap.UID(u)), FolderRemoteID: name})
			goneUIDs = append(goneUIDs, u)
		}
	})
	if len(gone) == 0 {
		return nil
	}
	if err := sink.Delete(ctx, gone); err != nil {
		return err
	}
	for _, u := range goneUIDs {
		fs.Known.Remove(u)
		fs.Digest.markDirty(u)
	}
	return nil
}

// backfill fetches one batch of messages older than fs.Low, newest first.
func (a *Adapter) backfill(ctx context.Context, c *imapclient.Client, fi *folderInfo, fs *folderState, step *syncStep) error {
	opts := step.opts
	n := min(step.batch, step.budget)
	if fs.Done && backfillWanted(fs, opts) {
		fs.Done = false // the engine wants more history than last time
	}
	if fs.Low <= 1 {
		fs.Done, fs.BackfillUntil = true, time.Time{}
		return nil
	}
	var (
		uids     []goimap.UID
		finished bool // this batch reaches the end of the wanted range
		until    time.Time
	)
	if !opts.BackfillBefore.IsZero() {
		// Date-bounded: search the window below Low (INTERNALDATE).
		until = opts.BackfillBefore
		since := opts.BackfillBefore.UTC().Truncate(24 * time.Hour)
		data, err := c.UIDSearch(&goimap.SearchCriteria{
			UID:   []goimap.UIDSet{{goimap.UIDRange{Start: 1, Stop: goimap.UID(fs.Low - 1)}}},
			Since: since,
		}, a.searchOpts()).Wait()
		if err != nil {
			return mapError(err)
		}
		all := data.AllUIDs()
		sort.Slice(all, func(i, j int) bool { return all[i] > all[j] })
		if fs.Total == 0 {
			fs.Total = uint32(len(all) + fs.Known.Len())
		}
		if len(all) <= n {
			finished = true
		} else {
			all = all[:n]
		}
		uids = all
	} else {
		// Whole history: the sequence range just below the lowest known
		// message (sequence numbers follow UID order).
		hi, err := a.countBelow(c, fs)
		if err != nil {
			return err
		}
		if fs.Total == 0 || fs.BackfillUntil.IsZero() && uint32(hi+fs.Known.Len()) > fs.Total {
			fs.Total = uint32(max(hi, 0) + fs.Known.Len())
		}
		if hi <= 0 {
			fs.Done, fs.BackfillUntil = true, time.Time{}
			return nil
		}
		lo := max(1, hi-n+1)
		bufs, err := c.Fetch(goimap.SeqSet{goimap.SeqRange{Start: uint32(lo), Stop: uint32(hi)}}, &goimap.FetchOptions{UID: true}).Collect()
		if err != nil {
			return mapError(err)
		}
		for _, b := range bufs {
			if uint32(b.UID) < fs.Low {
				uids = append(uids, b.UID)
			}
		}
		sort.Slice(uids, func(i, j int) bool { return uids[i] > uids[j] })
		// Sequence order is UID order, so reaching sequence 1 means nothing
		// older remains.
		finished = lo == 1
	}
	if len(uids) > 0 {
		msgs, deleted, err := a.fetchMessages(ctx, c, fi.RemoteID, fs.UIDValidity, uids, false)
		if err != nil {
			return err
		}
		if len(msgs) > 0 {
			if err := step.sink.Upsert(ctx, msgs); err != nil {
				return err
			}
		}
		for _, m := range msgs {
			_, uid, _ := parseRemoteID(m.Ref.RemoteID)
			fs.Known.Add(uint32(uid))
			fs.Digest.add(uint32(uid), flagStringOf(m))
		}
		for _, b := range deleted {
			fs.hide(uint32(b.UID), parseFlags(b.Flags).seen)
		}
		if low := uint32(uids[len(uids)-1]); low < fs.Low {
			fs.Low = low
		}
		step.budget -= len(uids)
	}
	if finished {
		fs.Done, fs.BackfillUntil = true, until
	}
	return nil
}

// countBelow returns how many messages have UID < fs.Low, i.e. the sequence
// number of the highest not-yet-backfilled message. With ESEARCH it is
// exact; otherwise it is estimated from EXISTS and the known count (an
// overestimate only while new mail is still pending, which backfill
// tolerates by filtering on UID).
func (a *Adapter) countBelow(c *imapclient.Client, fs *folderState) (int, error) {
	if fs.Low <= 1 {
		return 0, nil
	}
	if a.caps.Has(goimap.CapESearch) || a.caps.Has(goimap.CapIMAP4rev2) {
		data, err := c.UIDSearch(&goimap.SearchCriteria{UID: []goimap.UIDSet{{goimap.UIDRange{Start: 1, Stop: goimap.UID(fs.Low - 1)}}}},
			&goimap.SearchOptions{ReturnCount: true}).Wait()
		if err != nil {
			return 0, mapError(err)
		}
		return int(data.Count), nil
	}
	exists := fs.Count
	if mb := c.Mailbox(); mb != nil {
		exists = mb.NumMessages
	}
	return int(exists) - fs.Known.Len() - fs.Hidden.Len(), nil
}

// dropGoneHidden forgets hidden messages in [lo, below) that were expunged.
func (fs *folderState) dropGoneHidden(lo, below uint32, present func(uint32) bool) {
	var gone []uint32
	fs.Hidden.Each(func(u uint32) {
		if u >= lo && u < below && !present(u) {
			gone = append(gone, u)
		}
	})
	for _, u := range gone {
		fs.unhide(u)
	}
}
