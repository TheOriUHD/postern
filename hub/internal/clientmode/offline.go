package clientmode

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Offline-first devices (docs/dev/DIRECT-MODE.md §11.1): Hub reachability,
// the durable write-behind queue (client_outbox), its replay and the
// engine.status messages.

const (
	// defaultProbeInterval: how often an engine checks an unreachable Hub
	// (and retries the queue / hands over scheduled sends).
	defaultProbeInterval = 15 * time.Second
	probeTimeout         = 5 * time.Second
	// maxReplayAttempts: a queued write the Hub keeps failing with 5xx is
	// dropped after this many tries (it would block the queue forever).
	maxReplayAttempts = 5
	// handoffLead: device-owned scheduled sends due sooner than this stay on
	// the device (a handoff that late could race the local send).
	handoffLead = 10 * time.Second
)

// Queue item kinds (client_outbox.kind).
const (
	qCreate   = "create"
	qUpdate   = "update"
	qDelete   = "delete"
	qDraftPut = "draftPut" // PUT /drafts/{id}: 409 → "(conflict)" copy
	qVault    = "vault"    // credential upsync (only the newest per mailbox)
	qOther    = ""
)

const aadOutbox = "engine-outbox:" // + item id

// ─── Hub reachability and engine status ───

func (e *Engine) clock() time.Time {
	if e.opts.Now != nil {
		return e.opts.Now()
	}
	return time.Now()
}

// setHubOnline records whether the Hub is reachable; a change is broadcast
// as engine.status and, when the Hub comes back, the queue is replayed and
// the Hub WebSocket reconnected right away.
func (e *Engine) setHubOnline(v bool) {
	prev := e.hubOnline.Swap(v)
	e.statusMu.Lock()
	if !v && (prev || e.downSince.IsZero()) {
		e.downSince = e.clock()
	}
	if v {
		e.downSince = time.Time{}
	}
	e.statusMu.Unlock()
	if prev == v {
		return
	}
	if v {
		e.log.Info("Hub reachable again")
		e.kickReplay()
		select {
		case e.wsKick <- struct{}{}:
		default:
		}
	} else {
		e.log.Warn("Hub unreachable; working offline")
	}
	e.broadcastStatus()
}

// HubUnreachableFor implements mailapi.HubStatus.
func (e *Engine) HubUnreachableFor() time.Duration {
	if e.hubOnline.Load() {
		return 0
	}
	e.statusMu.Lock()
	since := e.downSince
	e.statusMu.Unlock()
	if since.IsZero() {
		return 0
	}
	return max(e.clock().Sub(since), time.Nanosecond)
}

var _ mailapi.HubStatus = (*Engine)(nil)

// PendingChanges is the number of queued Hub writes.
func (e *Engine) PendingChanges() int { return int(e.pendingN.Load()) }

// writeBehindNow reports whether Hub writes go to the queue instead of the
// Hub: it is unreachable, or earlier writes still wait (order is kept).
func (e *Engine) writeBehindNow() bool {
	return !e.hubOnline.Load() || e.pendingN.Load() > 0
}

func (e *Engine) noteSynced() {
	e.statusMu.Lock()
	e.lastSyncAt = e.clock()
	e.statusMu.Unlock()
}

// statusMsg is the protocol engine.status WebSocket message.
func (e *Engine) statusMsg() []byte {
	e.statusMu.Lock()
	last := e.lastSyncAt
	e.statusMu.Unlock()
	m := map[string]any{"type": "engine.status", "hubOnline": e.hubOnline.Load(), "pendingChanges": e.PendingChanges()}
	if !last.IsZero() {
		m["lastSyncAt"] = store.FormatTime(last)
	}
	return marshalWS(m)
}

func (e *Engine) broadcastStatus() { e.ws.broadcast(e.statusMsg()) }

func (e *Engine) kickReplay() {
	select {
	case e.replayKick <- struct{}{}:
	default:
	}
}

// probe checks the Hub (authenticated, so a revoked token is noticed too).
func (e *Engine) probe(ctx context.Context) bool {
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, err := e.hub.session(pctx)
	switch {
	case err == nil:
		e.setHubOnline(true)
		return true
	case isUnauthorized(err):
		e.verifySession(ctx)
		return false
	case ctx.Err() != nil:
		return false
	case isUnreachable(err):
		e.setHubOnline(false)
		return false
	default:
		// An HTTP answer (other than 401): the Hub is there.
		e.setHubOnline(true)
		return true
	}
}

// ─── the queue ───

type queuedReq struct {
	Method, Path string
	Body         []byte // JSON (nil = none)
	Kind         string
	Entity       string
	EntityID     string
}

type queueItem struct {
	Seq int64
	ID  string
	queuedReq
	Attempts int
}

func (e *Engine) loadPendingCount(ctx context.Context) {
	var n int64
	_ = e.st.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_outbox`).Scan(&n)
	e.pendingN.Store(n)
}

func (e *Engine) sealBody(id string, body []byte) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	return e.vault.SealHub(body, aadOutbox+id)
}

// enqueue stores a Hub write (coalescing with pending ones: a delete
// cancels a pending create of the same id, draft edits fold into the pending
// create/edit, only the newest credential upsync per mailbox is kept) and
// kicks the replay.
func (e *Engine) enqueue(ctx context.Context, q queuedReq) error {
	err := e.st.Tx(ctx, func(tx *store.Tx) error {
		type pend struct {
			id, method, kind string
			body             []byte
		}
		var pending []pend
		if q.Entity != "" && q.EntityID != "" {
			rows, err := tx.Query(`SELECT id, method, kind, body FROM client_outbox WHERE entity = ? AND entity_id = ? ORDER BY seq`, q.Entity, q.EntityID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var p pend
				if err := rows.Scan(&p.id, &p.method, &p.kind, &p.body); err != nil {
					rows.Close()
					return err
				}
				pending = append(pending, p)
			}
			rows.Close()
		}
		del := func(id string) error {
			_, err := tx.Exec(`DELETE FROM client_outbox WHERE id = ?`, id)
			return err
		}
		switch q.Kind {
		case qDelete:
			created := false
			for _, p := range pending {
				created = created || p.kind == qCreate
			}
			for _, p := range pending {
				if created || p.kind == qUpdate || p.kind == qDraftPut {
					if err := del(p.id); err != nil {
						return err
					}
				}
			}
			if created {
				return nil // the Hub never saw it
			}
		case qDraftPut:
			for _, p := range pending {
				if p.kind != qCreate && p.kind != qDraftPut {
					continue
				}
				old, err := e.vault.OpenHub(p.body, aadOutbox+p.id)
				if err != nil {
					break
				}
				merged := foldDraftEdit(old, q.Body, p.kind == qCreate)
				sealed, err := e.sealBody(p.id, merged)
				if err != nil {
					return err
				}
				_, err = tx.Exec(`UPDATE client_outbox SET body = ? WHERE id = ?`, sealed, p.id)
				return err
			}
		case qVault:
			for _, p := range pending {
				if p.kind == qVault {
					if err := del(p.id); err != nil {
						return err
					}
				}
			}
		}
		id := ids.New("cob")
		sealed, err := e.sealBody(id, q.Body)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO client_outbox(id, method, path, body, kind, entity, entity_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, q.Method, q.Path, sealed, q.Kind, q.Entity, q.EntityID, store.Now())
		return err
	})
	if err != nil {
		return err
	}
	e.afterQueueChange(ctx)
	e.kickReplay()
	return nil
}

func (e *Engine) afterQueueChange(ctx context.Context) {
	before := e.pendingN.Load()
	e.loadPendingCount(ctx)
	if e.pendingN.Load() != before {
		e.broadcastStatus()
	}
}

// foldDraftEdit merges a newer draft body into a pending create (keeps its
// id) or a pending edit (keeps the Hub version it was based on).
func foldDraftEdit(old, newer []byte, isCreate bool) []byte {
	var o, n map[string]json.RawMessage
	if json.Unmarshal(old, &o) != nil || json.Unmarshal(newer, &n) != nil {
		return newer
	}
	keepID, keepBase := o["id"], o["baseUpdatedAt"]
	out := n
	delete(out, "baseUpdatedAt")
	if isCreate {
		if keepID != nil {
			out["id"] = keepID
		}
	} else {
		delete(out, "id")
		if keepBase != nil {
			out["baseUpdatedAt"] = keepBase
		}
	}
	b, _ := json.Marshal(out)
	return b
}

func (e *Engine) nextQueued(ctx context.Context) (*queueItem, error) {
	var it queueItem
	var body []byte
	err := e.st.R.QueryRowContext(ctx, `SELECT seq, id, method, path, body, kind, entity, entity_id, attempts FROM client_outbox ORDER BY seq LIMIT 1`).
		Scan(&it.Seq, &it.ID, &it.Method, &it.Path, &body, &it.Kind, &it.Entity, &it.EntityID, &it.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		plain, err := e.vault.OpenHub(body, aadOutbox+it.ID)
		if err != nil {
			e.log.Warn("unreadable queued change dropped", "path", it.Path, "err", err)
			e.dropQueued(ctx, it.ID)
			return e.nextQueued(ctx)
		}
		it.Body = plain
	}
	return &it, nil
}

func (e *Engine) dropQueued(ctx context.Context, id string) {
	_ = e.st.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM client_outbox WHERE id = ?`, id)
		return err
	})
	e.afterQueueChange(ctx)
}

func (e *Engine) pendingFor(ctx context.Context, entity, id string) int {
	var n int
	_ = e.st.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_outbox WHERE entity = ? AND entity_id = ?`, entity, id).Scan(&n)
	return n
}

// ─── replay ───

// replayLoop replays the queue whenever the Hub is (or may be) reachable:
// kicked by writes and reconnects, and every probe interval (which also
// probes an unreachable Hub and hands over device-owned scheduled sends).
func (e *Engine) replayLoop(ctx context.Context) {
	every := e.opts.ProbeInterval
	if every <= 0 {
		every = defaultProbeInterval
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.replayKick:
		case <-t.C:
		}
		if e.signedOut.Load() {
			return
		}
		if !e.hubOnline.Load() && !e.probe(ctx) {
			continue
		}
		e.drain(ctx)
	}
}

type replayResult int

const (
	replayDone replayResult = iota
	replayStop              // Hub unreachable / transient: keep the item, retry later
	replayDrop              // rejected: dropped, the Hub's state is restored
)

// drain replays queued writes in order until the queue is empty or the Hub
// can't be reached, then pulls the Hub feed (re-bootstrapping after a
// dropped change so the Hub's version replaces the local one) and hands
// over device-owned scheduled sends.
func (e *Engine) drain(ctx context.Context) {
	e.replayMu.Lock()
	defer e.replayMu.Unlock()
	rebootstrap := false
	for ctx.Err() == nil {
		it, err := e.nextQueued(ctx)
		if err != nil {
			e.log.Warn("read the queue", "err", err)
			return
		}
		if it == nil {
			break
		}
		switch e.replayOne(ctx, it) {
		case replayStop:
			return
		case replayDrop:
			rebootstrap = true
		}
	}
	if ctx.Err() != nil {
		return
	}
	if rebootstrap {
		_ = e.st.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`DELETE FROM client_state WHERE key = ?`, stHubCursor)
			return err
		})
	}
	if err := e.syncHub(ctx); err != nil {
		e.pullErr(ctx, err)
	}
	e.handoffScheduled(ctx)
}

// replayOne sends one queued write to the Hub.
func (e *Engine) replayOne(ctx context.Context, it *queueItem) replayResult {
	status, body, err := e.sendRaw(ctx, it.Method, it.Path, it.Body)
	if err != nil {
		if ctx.Err() == nil {
			e.setHubOnline(false)
		}
		return replayStop
	}
	e.setHubOnline(true)
	switch {
	case status < 300, status == http.StatusNotFound && it.Method == http.MethodDelete:
		e.dropQueued(ctx, it.ID)
		e.applyReplayResult(ctx, it, body)
		return replayDone
	case status == http.StatusUnauthorized:
		e.verifySessionAsync()
		return replayStop
	case status == http.StatusConflict && it.Kind == qDraftPut:
		return e.draftConflict(ctx, it)
	case status == http.StatusLocked:
		// A zero-access Hub after a restart: unlock it, then replay again.
		e.noteHubLocked()
		return replayStop
	case status == http.StatusRequestTimeout, status == http.StatusTooEarly, status == http.StatusTooManyRequests:
		return replayStop
	case status >= 500:
		attempts := it.Attempts + 1
		_ = e.st.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE client_outbox SET attempts = ?, last_error = ? WHERE id = ?`, attempts, truncate(string(body), 300), it.ID)
			return err
		})
		if attempts < maxReplayAttempts {
			return replayStop
		}
	}
	msg := hubMessage(body, status)
	e.log.Warn("the Hub rejected a queued change; dropped", "method", it.Method, "path", it.Path, "status", status, "message", msg)
	e.dropQueued(ctx, it.ID)
	e.notifySystem(ctx, "A change couldn't be saved: "+describe(it), msg)
	return replayDrop
}

// sendRaw makes one Hub call; err is set only when no HTTP answer came back
// (or a gateway in front of the Hub reported it down).
func (e *Engine) sendRaw(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	cctx, cancel := context.WithTimeout(ctx, hubCallTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := e.hub.newRequest(cctx, method, path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.hub.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if gatewayDown(resp) {
		return 0, nil, fmt.Errorf("hub gateway answered %d", resp.StatusCode)
	}
	return resp.StatusCode, b, nil
}

// gatewayDown: a 502/503/504 that isn't a Hub API error (a proxy in front
// of a stopped Hub).
func gatewayDown(resp *http.Response) bool {
	return gatewayStatus(resp.StatusCode) && !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json")
}

// gatewayStatus reports whether an HTTP status is how a proxy in front of
// the Hub says "the Hub is not there": 502/503/504, and Cloudflare's own
// 520–530 (530 with "error code: 1033" is a tunnel that is down, 521–524 an
// origin that is down or not answering). Only without a Hub JSON error body.
func gatewayStatus(code int) bool {
	switch code {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return code >= 520 && code <= 530
}

func hubMessage(body []byte, status int) string {
	var eb struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &eb) == nil && eb.Error.Message != "" {
		return eb.Error.Message
	}
	return fmt.Sprintf("The Hub answered %d.", status)
}

// describe names the change for the user.
func describe(it *queueItem) string {
	names := map[string]string{"identity": "sender identity", "signature": "signature", "space": "space", "tag": "tag", "split": "split", "rule": "rule",
		"template": "template", "draft": "draft", "settings": "settings", "mailbox": "mailbox", "folderPref": "folder",
		"marks": "conversation state", "senders": "sender setting", "vault": "mailbox credentials"}
	what := names[it.Entity]
	if what == "" {
		what = strings.TrimPrefix(it.Path, "/api/v1/")
	}
	switch it.Method {
	case http.MethodDelete:
		return "deleting a " + what
	case http.MethodPost:
		if it.Kind == qCreate {
			return "new " + what
		}
	}
	return what
}

// draftConflict keeps both versions of a draft edited on another device
// meanwhile: the local one becomes a new draft "(conflict) …".
func (e *Engine) draftConflict(ctx context.Context, it *queueItem) replayResult {
	var in map[string]json.RawMessage
	if json.Unmarshal(it.Body, &in) != nil {
		e.dropQueued(ctx, it.ID)
		return replayDrop
	}
	var subject string
	_ = json.Unmarshal(in["subject"], &subject)
	in["subject"], _ = json.Marshal("(conflict) " + subject)
	delete(in, "baseUpdatedAt")
	newID := ids.New(ids.Draft)
	in["id"], _ = json.Marshal(newID)
	b, _ := json.Marshal(in)
	status, body, err := e.sendRaw(ctx, http.MethodPost, "/api/v1/drafts", b)
	if err != nil {
		e.setHubOnline(false)
		return replayStop
	}
	e.dropQueued(ctx, it.ID)
	if status >= 300 {
		e.notifySystem(ctx, "A change couldn't be saved: draft", hubMessage(body, status))
	} else {
		e.log.Info("draft edited on two devices; kept the local version as a copy", "draft", it.EntityID, "copy", newID)
		e.applyReplayResult(ctx, &queueItem{queuedReq: queuedReq{Method: http.MethodPost, Kind: qCreate, Entity: entDraft, EntityID: newID}}, body)
	}
	return replayDrop // re-bootstrap: the Hub's version of the original comes back
}

// applyReplayResult mirrors the Hub's answer to a replayed write right away
// (unless more local changes of the same entity are still queued).
func (e *Engine) applyReplayResult(ctx context.Context, it *queueItem, body []byte) {
	if it.Entity == "" || it.EntityID == "" || it.Method == http.MethodDelete || len(body) == 0 || body[0] != '{' {
		return
	}
	if e.pendingFor(ctx, it.Entity, it.EntityID) > 0 {
		return
	}
	p := e.principal.Load()
	if p == nil {
		return
	}
	switch {
	case ownEntities[it.Entity]:
		if it.Entity == entDraft && e.mail.Compose().LocalDraftActive(ctx, p.UserID, it.EntityID) {
			return // it sits in the local outbox
		}
		if objectID(body) != it.EntityID {
			return
		}
		_ = e.st.Tx(ctx, func(tx *store.Tx) error { return e.mirrorUpsert(tx, p.UserID, it.Entity, it.EntityID, body) })
	case mailEntities[it.Entity] && it.Entity != "mailbox":
		if objectID(body) != it.EntityID {
			return
		}
		if err := e.mirror.ApplyControl(ctx, p.UserID, it.Entity, changelog.OpUpsert, it.EntityID, body); err != nil {
			e.mirrorErr(it.Entity, err)
		}
	}
}

// ─── notifications ───

// mailNotification is protocol MailNotification.
type mailNotification struct {
	ID              string        `json:"id"`
	Kind            string        `json:"kind"`
	ThreadID        string        `json:"threadId,omitempty"`
	MessageID       string        `json:"messageId,omitempty"`
	MessageIDHeader string        `json:"messageIdHeader,omitempty"`
	MailboxID       string        `json:"mailboxId,omitempty"`
	From            *core.Address `json:"from,omitempty"`
	Title           string        `json:"title"`
	Body            string        `json:"body"`
	At              string        `json:"at"`
}

func (e *Engine) sendNotification(n mailNotification) {
	if n.ID == "" {
		n.ID = ids.New("ntf")
	}
	if n.At == "" {
		n.At = store.FormatTime(e.clock())
	}
	e.ws.broadcast(marshalWS(map[string]any{"type": "notification", "notification": n}))
}

func (e *Engine) notifySystem(_ context.Context, title, body string) {
	e.sendNotification(mailNotification{Kind: string(core.NotifySystem), Title: title, Body: body})
}

// localNotifier delivers the notifications mail-core and compose decide on
// a device (new mail and reminders while the Hub is away, failed local
// sends) to the local WebSocket clients.
type localNotifier struct{ e *Engine }

var _ core.Notifier = localNotifier{}

func (l localNotifier) Notify(_ context.Context, n core.Notification) {
	mn := mailNotification{ID: n.ID, Kind: string(n.Kind), ThreadID: n.ThreadID, MessageID: n.MessageID,
		MessageIDHeader: n.MessageIDHeader, MailboxID: n.MailboxID, Title: n.Title}
	if mn.Kind == "" {
		mn.Kind = string(core.NotifyMail)
	}
	if !n.At.IsZero() {
		mn.At = store.FormatTime(n.At)
	}
	if n.From.Email != "" {
		f := n.From
		mn.From = &f
	}
	if mn.Title == "" {
		mn.Title = n.From.Name
		if mn.Title == "" {
			mn.Title = n.From.Email
		}
	}
	body := strings.TrimSpace(n.Subject)
	if sn := strings.TrimSpace(n.Snippet); sn != "" {
		if body != "" {
			body += "\n"
		}
		body += sn
	}
	mn.Body = truncate(body, 300)
	l.e.sendNotification(mn)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
