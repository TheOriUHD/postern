package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

const stateVersion = 1

type syncState struct {
	V         int            `json:"v"`
	HistoryID string         `json:"historyId,omitempty"`
	Labels    string         `json:"labels,omitempty"` // hash of the last reported folder structure
	Backfill  *backfillState `json:"backfill,omitempty"`
}

type backfillState struct {
	PageToken string `json:"pageToken,omitempty"`
	Fetched   int    `json:"fetched"`
	Total     int    `json:"total"`
	Query     string `json:"q,omitempty"`
	// Since/After: SyncOptions.StartedAt of the step that began the listing
	// and its lower date bound, reported as a provider.Relist when it ends.
	Since time.Time `json:"since,omitempty"`
	After time.Time `json:"after,omitempty"`
}

var errHistoryGone = errors.New("gmail: history id expired")

// interactiveHistoryFetch: new messages up to this many are fetched ahead of
// background work; a larger catch-up (after a long time offline) queues.
const interactiveHistoryFetch = 100

func parseState(b []byte) (syncState, error) {
	var st syncState
	if len(b) == 0 || string(b) == "null" {
		return st, nil
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return syncState{}, fmt.Errorf("gmail: invalid sync state: %w", err)
	}
	if st.V != stateVersion {
		// Unknown layout: start over (safe — resync never deletes).
		return syncState{}, nil
	}
	return st, nil
}

// Sync implements provider.Adapter. See the package documentation.
func (a *Adapter) Sync(ctx context.Context, state []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	res, err := a.syncStep(ctx, state, sink, opts)
	if err != nil {
		return res, err
	}
	a.labelMu.Lock()
	stale := a.labelsStale
	a.labelMu.Unlock()
	if stale {
		// A message of this step carried a label that was not in the list the
		// step worked with, so it was stored without it. Run the step again
		// from the same state with a fresh list: everything a step reports is
		// idempotent.
		return a.syncStep(ctx, state, sink, opts)
	}
	return res, nil
}

func (a *Adapter) syncStep(ctx context.Context, state []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	// Sync is background work for the budget (quota.go); only the small
	// history increments that bring new mail go ahead of it (syncHistory).
	ctx = withPriority(ctx, prioBackground)
	st, err := parseState(state)
	if err != nil {
		a.log.Warn("gmail: discarding unreadable sync state; resyncing", "err", err)
		st = syncState{}
	}
	batch := opts.BatchSize
	if batch <= 0 {
		batch = defaultBatchSize
	}
	if batch > maxBatchSize {
		batch = maxBatchSize
	}

	labels, err := a.syncLabels(ctx)
	if err != nil {
		return provider.SyncResult{}, err
	}
	folders, folderSet, hash := buildFolders(labels)
	fresh := st.HistoryID == ""
	if fresh || hash != st.Labels {
		if err := a.fillCounts(ctx, folders); err != nil {
			return provider.SyncResult{}, err
		}
		if err := sink.Folders(ctx, folders, true); err != nil {
			return provider.SyncResult{}, err
		}
		st.Labels = hash
	}

	historyMore := false
	if fresh {
		if err := a.startBackfill(ctx, &st, opts); err != nil {
			return provider.SyncResult{}, err
		}
	} else {
		historyMore, err = a.syncHistory(ctx, &st, sink, folderSet, batch)
		if errors.Is(err, errHistoryGone) {
			a.log.Info("gmail: history expired; restarting full resync")
			historyMore = false
			if err := a.startBackfill(ctx, &st, opts); err != nil {
				return provider.SyncResult{}, err
			}
		} else if err != nil {
			return provider.SyncResult{}, err
		}
	}

	var relisted []provider.Relist
	if bf := st.Backfill; bf != nil {
		// A page holds what the budget pays for in a few seconds, so a step
		// (and the commands queued behind it) never waits long.
		if err := a.backfillPage(ctx, &st, sink, folderSet, a.quota.pageSize(batch)); err != nil {
			return provider.SyncResult{}, err
		}
		if st.Backfill == nil && !bf.Since.IsZero() {
			// The listing covered every message (Spam and Trash included):
			// what it did not report is gone.
			relisted = append(relisted, provider.Relist{Since: bf.Since, After: bf.After})
		}
	}

	res := provider.SyncResult{More: st.Backfill != nil || historyMore, Progress: 1, Relisted: relisted}
	if bf := st.Backfill; bf != nil {
		total := max(bf.Total, bf.Fetched+1)
		res.Progress = min(float64(bf.Fetched)/float64(total), 0.99)
	}
	res.State, err = json.Marshal(st)
	if err != nil {
		return provider.SyncResult{}, err
	}
	return res, nil
}

// startBackfill captures the current historyId (before listing anything, so
// no change is missed) and resets the backfill cursor.
func (a *Adapter) startBackfill(ctx context.Context, st *syncState, opts provider.SyncOptions) error {
	p, err := a.profile(ctx)
	if err != nil {
		return err
	}
	if p.HistoryID == "" {
		return errors.New("gmail: profile has no historyId")
	}
	q := "-in:chats"
	if !opts.BackfillBefore.IsZero() {
		// Seconds since the epoch: a date would be read in Google's own
		// (Pacific) time zone.
		q = "after:" + strconv.FormatInt(opts.BackfillBefore.Unix(), 10) + " " + q
	}
	st.V = stateVersion
	st.HistoryID = p.HistoryID
	st.Backfill = &backfillState{Total: p.MessagesTotal, Query: q, Since: opts.StartedAt, After: opts.BackfillBefore}
	return nil
}

type listResp struct {
	Messages []struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	} `json:"messages"`
	NextPageToken      string `json:"nextPageToken"`
	ResultSizeEstimate int    `json:"resultSizeEstimate"`
}

// backfillPage fetches one messages.list page (newest first) with metadata.
func (a *Adapter) backfillPage(ctx context.Context, st *syncState, sink provider.Sink, folders map[string]bool, batch int) error {
	bf := st.Backfill
	q := url.Values{
		"maxResults":       {strconv.Itoa(batch)},
		"includeSpamTrash": {"true"},
	}
	if bf.Query != "" {
		q.Set("q", bf.Query)
	}
	if bf.PageToken != "" {
		q.Set("pageToken", bf.PageToken)
	}
	var lr listResp
	if err := a.call(ctx, http.MethodGet, "/messages", q, nil, &lr); err != nil {
		if restutil.IsStatus(err, http.StatusBadRequest) && bf.PageToken != "" {
			// Stale page token: restart the listing; Upsert is idempotent.
			a.log.Info("gmail: backfill page token rejected; restarting listing")
			bf.PageToken = ""
			bf.Fetched = 0
			return nil
		}
		return err
	}
	ids := make([]string, 0, len(lr.Messages))
	for _, m := range lr.Messages {
		ids = append(ids, m.ID)
	}
	if len(ids) > 0 {
		found, _, err := a.getMetadata(ctx, ids)
		if err != nil {
			return err
		}
		msgs := make([]provider.Message, 0, len(ids))
		for _, id := range ids {
			if m := found[id]; m != nil && !hasLabel(m.LabelIDs, labelChat) {
				msgs = append(msgs, a.toMessage(m, folders))
			}
		}
		if len(msgs) > 0 {
			if err := sink.Upsert(ctx, msgs); err != nil {
				return err
			}
		}
	}
	bf.Fetched += len(ids)
	if lr.NextPageToken == "" {
		st.Backfill = nil
	} else {
		bf.PageToken = lr.NextPageToken
	}
	return nil
}

type historyMessage struct {
	ID       string   `json:"id"`
	ThreadID string   `json:"threadId"`
	LabelIDs []string `json:"labelIds"`
}

type historyMessageEvent struct {
	Message historyMessage `json:"message"`
}

type historyLabelEvent struct {
	Message  historyMessage `json:"message"`
	LabelIDs []string       `json:"labelIds"`
}

type historyRecord struct {
	ID              string                `json:"id"`
	MessagesAdded   []historyMessageEvent `json:"messagesAdded"`
	MessagesDeleted []historyMessageEvent `json:"messagesDeleted"`
	LabelsAdded     []historyLabelEvent   `json:"labelsAdded"`
	LabelsRemoved   []historyLabelEvent   `json:"labelsRemoved"`
}

type historyResp struct {
	History       []historyRecord `json:"history"`
	NextPageToken string          `json:"nextPageToken"`
	HistoryID     string          `json:"historyId"`
}

// msgChange is the coalesced effect of the history records on one message.
type msgChange struct {
	fetch     bool // needs a metadata fetch + Upsert (new, or moved into INBOX)
	deleted   bool
	hasLabels bool
	labels    []string
	chat      bool
}

// syncHistory applies history.list increments since st.HistoryID. It
// returns more=true when it stopped early (page cap) and should be called
// again soon.
func (a *Adapter) syncHistory(ctx context.Context, st *syncState, sink provider.Sink, folders map[string]bool, batch int) (bool, error) {
	// New mail is what people wait for: the history pages and a small
	// metadata fetch go ahead of backfill work (applyHistory).
	hctx := withPriority(ctx, prioInteractive)
	var (
		records   []historyRecord
		latest    string
		pageToken string
		capped    bool
	)
	for page := 0; ; page++ {
		q := url.Values{
			"startHistoryId": {st.HistoryID},
			"maxResults":     {strconv.Itoa(historyPageSize)},
			"historyTypes":   {"messageAdded", "messageDeleted", "labelAdded", "labelRemoved"},
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var hr historyResp
		if err := a.call(hctx, http.MethodGet, "/history", q, nil, &hr); err != nil {
			if restutil.IsStatus(err, http.StatusNotFound) {
				return false, errHistoryGone
			}
			return false, err
		}
		records = append(records, hr.History...)
		if hr.HistoryID != "" {
			latest = hr.HistoryID
		}
		if hr.NextPageToken == "" {
			break
		}
		if page+1 >= maxHistoryPages {
			capped = true
			break
		}
		pageToken = hr.NextPageToken
	}

	if err := a.applyHistory(ctx, records, sink, folders, batch); err != nil {
		return false, err
	}

	switch {
	case capped && len(records) > 0:
		st.HistoryID = records[len(records)-1].ID
	case !capped && latest != "":
		st.HistoryID = latest
	}
	return capped, nil
}

func (a *Adapter) applyHistory(ctx context.Context, records []historyRecord, sink provider.Sink, folders map[string]bool, batch int) error {
	changes := make(map[string]*msgChange)
	var order []string
	get := func(id string) *msgChange {
		c := changes[id]
		if c == nil {
			c = &msgChange{}
			changes[id] = c
			order = append(order, id)
		}
		return c
	}
	for _, r := range records {
		for _, e := range r.MessagesAdded {
			if e.Message.ID == "" {
				continue
			}
			c := get(e.Message.ID)
			c.fetch = true
			c.hasLabels, c.labels = true, e.Message.LabelIDs
			a.noteLabels(e.Message.LabelIDs)
			c.chat = hasLabel(e.Message.LabelIDs, labelChat)
		}
		for _, e := range r.LabelsAdded {
			if e.Message.ID == "" {
				continue
			}
			c := get(e.Message.ID)
			c.hasLabels, c.labels = true, e.Message.LabelIDs
			a.noteLabels(e.Message.LabelIDs)
			if hasLabel(e.LabelIDs, labelInbox) {
				c.fetch = true
			}
		}
		for _, e := range r.LabelsRemoved {
			if e.Message.ID == "" {
				continue
			}
			c := get(e.Message.ID)
			c.hasLabels, c.labels = true, e.Message.LabelIDs
			a.noteLabels(e.Message.LabelIDs)
		}
		for _, e := range r.MessagesDeleted {
			if e.Message.ID == "" {
				continue
			}
			get(e.Message.ID).deleted = true
		}
	}

	var fetchIDs []string
	for _, id := range order {
		if c := changes[id]; c.fetch && !c.deleted && !c.chat {
			fetchIDs = append(fetchIDs, id)
		}
	}
	var deleted []provider.MessageRef
	if len(fetchIDs) > 0 {
		fctx := ctx
		if len(fetchIDs) <= interactiveHistoryFetch {
			fctx = withPriority(ctx, prioInteractive)
		}
		found, missing, err := a.getMetadata(fctx, fetchIDs)
		if err != nil {
			return err
		}
		msgs := make([]provider.Message, 0, len(fetchIDs))
		for _, id := range fetchIDs {
			if m := found[id]; m != nil {
				if !hasLabel(m.LabelIDs, labelChat) {
					msgs = append(msgs, a.toMessage(m, folders))
				}
			} else if missing[id] {
				changes[id].deleted = true
			}
		}
		for start := 0; start < len(msgs); start += batch {
			if err := sink.Upsert(ctx, msgs[start:min(start+batch, len(msgs))]); err != nil {
				return err
			}
		}
	}

	var updates []provider.FlagUpdate
	for _, id := range order {
		c := changes[id]
		if c.deleted {
			deleted = append(deleted, provider.MessageRef{RemoteID: id})
			continue
		}
		if c.fetch || !c.hasLabels || c.chat {
			continue
		}
		updates = append(updates, provider.FlagUpdate{
			Ref:             provider.MessageRef{RemoteID: id},
			Seen:            !hasLabel(c.labels, labelUnread),
			Flagged:         hasLabel(c.labels, labelStarred),
			Draft:           hasLabel(c.labels, labelDraft),
			FolderRemoteIDs: folderIDs(c.labels, folders),
		})
	}
	for start := 0; start < len(updates); start += batch {
		if err := sink.Flags(ctx, updates[start:min(start+batch, len(updates))]); err != nil {
			return err
		}
	}
	for start := 0; start < len(deleted); start += batch {
		if err := sink.Delete(ctx, deleted[start:min(start+batch, len(deleted))]); err != nil {
			return err
		}
	}
	return nil
}
