package jmap

import (
	"context"
	"encoding/json"
	"time"

	"postern/hub/internal/provider"
)

const (
	stateVersion     = 1
	defaultBatchSize = 200
	// maxChangeRounds bounds the Email/changes pages processed per Sync step.
	maxChangeRounds = 5
)

// syncState is the opaque cursor persisted by the engine.
type syncState struct {
	V            int           `json:"v"`
	AccountID    string        `json:"accountId,omitempty"`
	MailboxState string        `json:"mailboxState,omitempty"`
	EmailState   string        `json:"emailState,omitempty"`
	Backfill     backfillState `json:"backfill"`
}

type backfillState struct {
	Started  bool   `json:"started,omitempty"`
	Done     bool   `json:"done,omitempty"`
	After    string `json:"after,omitempty"`  // RFC 3339 lower bound ("" = all history)
	Anchor   string `json:"anchor,omitempty"` // last Email id fetched
	Position int    `json:"position"`         // number of emails fetched so far
	Total    int    `json:"total,omitempty"`
	// Since: SyncOptions.StartedAt of the step that began the listing,
	// reported as a provider.Relist when it ends (and cleared). Gappy: the
	// listing fell back to position paging after its anchor vanished, so it
	// may have skipped messages and is not reported.
	Since time.Time `json:"since,omitempty"`
	Gappy bool      `json:"gappy,omitempty"`
}

func (a *Adapter) decodeState(raw []byte) syncState {
	var st syncState
	if len(raw) == 0 || string(raw) == "null" {
		return syncState{V: stateVersion}
	}
	if err := json.Unmarshal(raw, &st); err != nil || st.V != stateVersion {
		a.log.Warn("jmap: unreadable sync state, starting a fresh (non-destructive) resync")
		return syncState{V: stateVersion}
	}
	return st
}

type queryResponse struct {
	QueryState string   `json:"queryState"`
	Position   int      `json:"position"`
	IDs        []string `json:"ids"`
	Total      *int     `json:"total"`
}

// Sync implements provider.Adapter.
func (a *Adapter) Sync(ctx context.Context, raw []byte, sink provider.Sink, opts provider.SyncOptions) (provider.SyncResult, error) {
	st := a.decodeState(raw)
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return provider.SyncResult{}, err
	}
	if st.AccountID != "" && st.AccountID != sess.MailAccount {
		a.log.Warn("jmap: primary mail account changed, starting a fresh (non-destructive) resync")
		st = syncState{V: stateVersion}
	}
	st.AccountID = sess.MailAccount

	batch := opts.BatchSize
	if batch <= 0 {
		batch = defaultBatchSize
	}
	if batch > sess.MaxObjectsInGet {
		batch = sess.MaxObjectsInGet
	}

	more := false
	if st.MailboxState == "" {
		// First call: folders strictly before messages.
		if err := a.syncAllFolders(ctx, &st, sink); err != nil {
			return provider.SyncResult{}, err
		}
	} else {
		m, err := a.syncChanges(ctx, &st, sink, batch)
		if err != nil {
			return provider.SyncResult{}, err
		}
		more = m
	}

	// Backfill bookkeeping: start, or resume when the window was extended.
	want := ""
	if !opts.BackfillBefore.IsZero() {
		want = opts.BackfillBefore.UTC().Format(time.RFC3339)
	}
	if !st.Backfill.Started {
		st.Backfill = backfillState{Started: true, After: want, Since: opts.StartedAt}
	} else if st.Backfill.Done && extendsWindow(want, st.Backfill.After) {
		st.Backfill.After = want
		st.Backfill.Done = false
	}
	var relisted []provider.Relist
	if !st.Backfill.Done {
		if err := a.backfillPage(ctx, &st, sink, batch); err != nil {
			return provider.SyncResult{}, err
		}
		if b := &st.Backfill; b.Done && !b.Since.IsZero() {
			if !b.Gappy {
				// Email/query covered every mailbox: what it did not list is gone.
				r := provider.Relist{Since: b.Since}
				var err error
				if b.After != "" {
					r.After, err = time.Parse(time.RFC3339, b.After)
				}
				if err == nil {
					relisted = append(relisted, r)
				}
			}
			b.Since, b.Gappy = time.Time{}, false
		}
	}

	res := provider.SyncResult{More: more || !st.Backfill.Done, Progress: progress(&st.Backfill), Relisted: relisted}
	if res.State, err = json.Marshal(st); err != nil {
		return provider.SyncResult{}, err
	}
	return res, nil
}

// extendsWindow reports whether the lower bound want reaches further into
// the past than have ("" means unbounded).
func extendsWindow(want, have string) bool {
	if have == "" {
		return false
	}
	if want == "" {
		return true
	}
	w, err1 := time.Parse(time.RFC3339, want)
	h, err2 := time.Parse(time.RFC3339, have)
	return err1 == nil && err2 == nil && w.Before(h)
}

func progress(b *backfillState) float64 {
	if b.Done {
		return 1
	}
	if b.Total <= 0 {
		return 0
	}
	p := float64(b.Position) / float64(b.Total)
	if p > 0.999 {
		p = 0.999
	}
	return p
}

func (a *Adapter) syncAllFolders(ctx context.Context, st *syncState, sink provider.Sink) error {
	state, err := a.loadMailboxes(ctx)
	if err != nil {
		return err
	}
	if err := sink.Folders(ctx, a.folders(), true); err != nil {
		return err
	}
	st.MailboxState = state
	return nil
}

// syncChanges runs Mailbox/changes and Email/changes (with back-referenced
// Email/get calls) and reports the results. It returns more=true when the
// server still has changes after maxChangeRounds pages.
func (a *Adapter) syncChanges(ctx context.Context, st *syncState, sink provider.Sink, batch int) (bool, error) {
	for round := 0; round < maxChangeRounds; round++ {
		withMailbox := round == 0
		withEmail := st.EmailState != ""
		if !withMailbox && !withEmail {
			return false, nil
		}
		var calls []invocation
		if withMailbox {
			calls = append(calls, invocation{"Mailbox/changes", obj{"accountId": accountPlaceholder, "sinceState": st.MailboxState}, "mc"})
		}
		if withEmail {
			calls = append(calls,
				invocation{"Email/changes", obj{"accountId": accountPlaceholder, "sinceState": st.EmailState, "maxChanges": batch}, "ec"},
				invocation{"Email/get", obj{"accountId": accountPlaceholder, "#ids": ref("ec", "Email/changes", "/created"), "properties": emailProps}, "eg"},
				invocation{"Email/get", obj{"accountId": accountPlaceholder, "#ids": ref("ec", "Email/changes", "/updated"), "properties": flagProps}, "eu"},
			)
		}
		rs, err := a.call(ctx, usingMail, calls...)
		if err != nil {
			return false, err
		}

		if withMailbox {
			var mc changesResponse
			err := rs.get("mc", "Mailbox/changes", &mc)
			switch {
			case isMethodError(err, "cannotCalculateChanges"):
				if err := a.syncAllFolders(ctx, st, sink); err != nil {
					return false, err
				}
			case err != nil:
				return false, err
			case !mc.empty():
				if err := a.syncAllFolders(ctx, st, sink); err != nil {
					return false, err
				}
			default:
				if a.mailboxes == nil {
					// Fresh adapter: populate the role cache for Apply/Send.
					if _, err := a.loadMailboxes(ctx); err != nil {
						return false, err
					}
				}
				st.MailboxState = mc.NewState
			}
		}
		if !withEmail {
			return false, nil
		}

		var ec changesResponse
		err = rs.get("ec", "Email/changes", &ec)
		if isMethodError(err, "cannotCalculateChanges") {
			a.log.Warn("jmap: server cannot calculate email changes; restarting backfill (no deletions)")
			st.EmailState = ""
			st.Backfill = backfillState{}
			return false, nil
		}
		if err != nil {
			return false, err
		}
		var created, updated emailGetResponse
		if err := rs.get("eg", "Email/get", &created); err != nil {
			return false, err
		}
		if err := rs.get("eu", "Email/get", &updated); err != nil {
			return false, err
		}

		if list := orderByIDs(created.List, ec.Created); len(list) > 0 {
			msgs := make([]provider.Message, 0, len(list))
			for _, e := range list {
				msgs = append(msgs, e.toMessage())
			}
			if err := sink.Upsert(ctx, msgs); err != nil {
				return false, err
			}
		}
		if list := orderByIDs(updated.List, ec.Updated); len(list) > 0 {
			ups := make([]provider.FlagUpdate, 0, len(list))
			for _, e := range list {
				ups = append(ups, e.toFlagUpdate())
			}
			if err := sink.Flags(ctx, ups); err != nil {
				return false, err
			}
		}
		if len(ec.Destroyed) > 0 {
			refs := make([]provider.MessageRef, 0, len(ec.Destroyed))
			for _, id := range ec.Destroyed {
				refs = append(refs, provider.MessageRef{RemoteID: id})
			}
			if err := sink.Delete(ctx, refs); err != nil {
				return false, err
			}
		}
		st.EmailState = ec.NewState
		if !ec.HasMoreChanges {
			return false, nil
		}
	}
	return true, nil
}

// backfillPage fetches one page of history, newest first.
func (a *Adapter) backfillPage(ctx context.Context, st *syncState, sink provider.Sink, batch int) error {
	b := &st.Backfill
	for attempt := 0; attempt < 2; attempt++ {
		q := obj{
			"accountId":      accountPlaceholder,
			"sort":           []obj{{"property": "receivedAt", "isAscending": false}},
			"limit":          batch,
			"calculateTotal": true,
		}
		if b.After != "" {
			q["filter"] = obj{"after": b.After}
		}
		if b.Anchor != "" {
			q["anchor"] = b.Anchor
			q["anchorOffset"] = 1
		} else {
			q["position"] = b.Position
		}
		rs, err := a.call(ctx, usingMail,
			invocation{"Email/query", q, "q"},
			invocation{"Email/get", obj{"accountId": accountPlaceholder, "#ids": ref("q", "Email/query", "/ids"), "properties": emailProps}, "g"},
		)
		if err != nil {
			return err
		}
		var qr queryResponse
		err = rs.get("q", "Email/query", &qr)
		if isMethodError(err, "anchorNotFound") && b.Anchor != "" {
			// The last fetched email vanished: fall back to position paging
			// (which can skip a message when earlier ones were removed).
			b.Anchor = ""
			b.Gappy = true
			continue
		}
		if err != nil {
			return err
		}
		var gr emailGetResponse
		if err := rs.get("g", "Email/get", &gr); err != nil {
			return err
		}
		if st.EmailState == "" {
			st.EmailState = gr.State
		}
		list := orderByIDs(gr.List, qr.IDs)
		if len(list) > 0 {
			msgs := make([]provider.Message, 0, len(list))
			for _, e := range list {
				msgs = append(msgs, e.toMessage())
			}
			if err := sink.Upsert(ctx, msgs); err != nil {
				return err
			}
		}
		b.Position = qr.Position + len(qr.IDs)
		if len(qr.IDs) > 0 {
			b.Anchor = qr.IDs[len(qr.IDs)-1]
		}
		if qr.Total != nil {
			b.Total = *qr.Total
		}
		b.Done = len(qr.IDs) == 0 || (qr.Total != nil && b.Position >= *qr.Total)
		return nil
	}
	return nil
}
