package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Sending from the device (DIRECT-MODE.md §11.2). POST /drafts/{id}/send is
// handled by the engine: immediate sends (with the undo window) always go
// through the local outbox and the device's own adapters; a send later goes
// to the Hub when it is reachable, otherwise the device owns it and hands it
// over (POST /outbox/adopt) once the Hub is back, or sends it itself when it
// is due first.

const (
	// entQueuedDraft keeps the mirrored draft (as the Hub has it) while it
	// sits in the local outbox, so cancelling restores it unchanged
	// (internal, never emitted).
	entQueuedDraft = "queuedDraft"
	// entUpload caches upload metadata of proxied uploads (internal).
	entUpload = "upload"
)

type sendReq struct {
	SendAt      string `json:"sendAt,omitempty"`
	UndoSeconds *int   `json:"undoSeconds,omitempty"`
	FollowUpAt  string `json:"followUpAt,omitempty"`
	Archive     bool   `json:"archive,omitempty"`
}

func (e *Engine) handleSend(w http.ResponseWriter, r *http.Request, rt ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req sendReq
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return httpx.BadRequest("Invalid JSON: %v", err)
		}
	}
	if !e.writeBehindNow() {
		// Send what the Hub has right now (an edit may have been proxied a
		// moment ago); without the Hub the mirror is the latest anyway.
		if err := e.syncHub(ctx); err != nil {
			e.pullErr(ctx, err)
		}
	}
	raw, ok := e.mirrorGet(ctx, entDraft, rt.id)
	if !ok {
		if e.mail.Compose().LocalDraftActive(ctx, p.UserID, rt.id) {
			return httpx.Conflict("This draft is already in the outbox", nil)
		}
		return httpx.NotFound("Draft")
	}
	var d mailapi.Draft
	if err := json.Unmarshal(raw, &d); err != nil {
		return httpx.Internal(err)
	}
	// A forward that takes the original's files along starts on the device:
	// only it has them. It answers at once; the files are copied to the Hub
	// and the send handed over in the background (handoffScheduled).
	localFiles := d.ForwardOfMessageID != "" && d.IncludeOriginalAttachments
	if e.isSendLater(ctx, p.UserID, req) && !e.writeBehindNow() && !localFiles {
		// The Hub owns it (single owner, its own Message-ID).
		status, rb, err := e.sendRaw(ctx, http.MethodPost, r.URL.Path, body)
		if err == nil {
			e.setHubOnline(true)
			if status < 300 {
				e.kickPull()
				if objectID(rb) != "" {
					_ = e.st.Tx(ctx, func(tx *store.Tx) error {
						if err := e.mirrorDelete(tx, p.UserID, entDraft, d.ID, true); err != nil {
							return err
						}
						return e.mirrorUpsert(tx, p.UserID, entOutbox, objectID(rb), withDefault(rb, "owner", `"hub"`))
					})
				}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write(rb)
			return nil
		}
		e.setHubOnline(false) // the device owns it until the Hub is back
	}
	item, err := e.mail.Compose().QueueLocal(ctx, p.UserID, p.DeviceID, d, compose.LocalSend{SendAt: req.SendAt, UndoSeconds: req.UndoSeconds, FollowUpAt: req.FollowUpAt, Archive: req.Archive})
	if err != nil {
		return err
	}
	err = e.st.Tx(ctx, func(tx *store.Tx) error {
		if _, err := e.mirrorPut(tx, p.UserID, entQueuedDraft, d.ID, raw, -1, false); err != nil {
			return err
		}
		return e.mirrorDelete(tx, p.UserID, entDraft, d.ID, true)
	})
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, item)
}

// isSendLater reports a user-scheduled send (sendAt after the undo window).
func (e *Engine) isSendLater(ctx context.Context, userID string, req sendReq) bool {
	if req.SendAt == "" {
		return false
	}
	t, err := store.ParseTime(req.SendAt)
	if err != nil {
		return false
	}
	undo := 10
	if req.UndoSeconds != nil {
		undo = *req.UndoSeconds
	} else {
		_, _ = (&mirrorSettings{e: e}).AccountSetting(ctx, userID, "undoSendSeconds", &undo)
	}
	return t.After(e.clock().Add(time.Duration(max(undo, 0)) * time.Second))
}

// handleLocalOutboxAction: cancel / send-now of a device-owned item.
func (e *Engine) handleLocalOutboxAction(w http.ResponseWriter, r *http.Request, rt ctlRoute, _ []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	c := e.mail.Compose()
	if rt.kind == "sendNow" {
		item, err := c.SendNowLocal(ctx, p.UserID, rt.id)
		if err != nil {
			return err
		}
		return httpx.OK(w, item)
	}
	draftID, err := c.CancelLocal(ctx, p.UserID, rt.id)
	if err != nil {
		return err
	}
	raw, ok := e.mirrorGet(ctx, entQueuedDraft, draftID)
	if !ok {
		// A reaction or read receipt the engine wrote itself: it never was
		// a draft, so canceling just drops it.
		return httpx.OK(w, mailapi.Draft{ID: draftID, To: []mailapi.Address{}, Cc: []mailapi.Address{}, Bcc: []mailapi.Address{},
			Attachments: []mailapi.Upload{}})
	}
	err = e.st.Tx(ctx, func(tx *store.Tx) error {
		if err := e.mirrorDelete(tx, p.UserID, entQueuedDraft, draftID, false); err != nil {
			return err
		}
		return e.mirrorUpsert(tx, p.UserID, entDraft, draftID, raw)
	})
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, raw)
}

var _ mailapi.LocalSendObserver = (*Engine)(nil)

// LocalSent implements mailapi.LocalSendObserver: the device sent a draft,
// so the Hub's copy is deleted (write-behind; a pending create of it is
// simply dropped).
func (e *Engine) LocalSent(ctx context.Context, userID, draftID string) {
	ctx = context.WithoutCancel(ctx)
	_ = e.st.Tx(ctx, func(tx *store.Tx) error { return e.mirrorDelete(tx, userID, entQueuedDraft, draftID, false) })
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodDelete, Path: "/api/v1/drafts/" + draftID, Kind: qDelete, Entity: entDraft, EntityID: draftID}); err != nil {
		e.log.Warn("queue draft delete after a local send", "draft", draftID, "err", err)
	}
}

// handoffScheduled hands device-owned scheduled sends to the Hub (it is
// reachable and the queue is drained). The Message-ID stays the one fixed
// when scheduling; adopt is idempotent on it.
func (e *Engine) handoffScheduled(ctx context.Context) {
	p := e.principal.Load()
	if p == nil || !e.hubOnline.Load() || e.pendingN.Load() > 0 {
		return
	}
	c := e.mail.Compose()
	items, err := c.ClaimHandoffs(ctx, p.UserID, handoffLead)
	if err != nil {
		e.log.Warn("claim scheduled sends for the Hub", "err", err)
	}
	for i, h := range items {
		if e.handoffFailed[h.OutboxID] {
			c.ReleaseHandoff(ctx, p.UserID, h.OutboxID)
			continue
		}
		body, _ := json.Marshal(map[string]any{"draft": h.Draft, "messageIdHeader": h.MessageIDHeader, "sendAt": h.SendAt,
			"followUpAt": nonEmpty(h.FollowUpAt), "archive": h.Archive})
		status, rb, err := e.sendRaw(ctx, http.MethodPost, "/api/v1/outbox/adopt", body)
		switch {
		case err != nil:
			e.setHubOnline(false)
			for _, rest := range items[i:] {
				c.ReleaseHandoff(ctx, p.UserID, rest.OutboxID)
			}
			return
		case status < 300:
			if err := c.CompleteHandoff(ctx, p.UserID, h.OutboxID); err != nil {
				e.log.Warn("drop a handed-over send", "err", err)
			}
			_ = e.st.Tx(ctx, func(tx *store.Tx) error {
				if err := e.mirrorDelete(tx, p.UserID, entQueuedDraft, h.Draft.ID, false); err != nil {
					return err
				}
				if id := objectID(rb); id != "" {
					return e.mirrorUpsert(tx, p.UserID, entOutbox, id, withDefault(rb, "owner", `"hub"`))
				}
				return nil
			})
			e.log.Info("scheduled send handed over to the Hub", "outbox", h.OutboxID)
		default:
			// The Hub refused it: the device keeps it and sends it when due.
			e.handoffFailed[h.OutboxID] = true
			c.ReleaseHandoff(ctx, p.UserID, h.OutboxID)
			e.log.Warn("the Hub refused a scheduled send; the device keeps it", "status", status, "message", hubMessage(rb, status))
		}
	}
}

func nonEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ─── mailapi optional ControlPlane extensions ───

var (
	_ mailapi.UploadFetcher = (*Engine)(nil)
	_ mailapi.RulesSource   = (*Engine)(nil)
)

// FetchUpload implements mailapi.UploadFetcher (GET {hub}/api/v1/uploads/{id}).
func (e *Engine) FetchUpload(ctx context.Context, uploadID string) (mailapi.Upload, io.ReadCloser, error) {
	req, err := e.hub.newRequest(ctx, http.MethodGet, "/api/v1/uploads/"+uploadID, nil)
	if err != nil {
		return mailapi.Upload{}, nil, err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := e.hub.do(req)
	if err != nil {
		if isUnreachable(err) {
			e.setHubOnline(false)
		}
		return mailapi.Upload{}, nil, err
	}
	up := mailapi.Upload{ID: uploadID, ContentType: resp.Header.Get("Content-Type")}
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		up.Filename = params["filename"]
	}
	return up, resp.Body, nil
}

// MirroredRules implements mailapi.RulesSource.
func (e *Engine) MirroredRules(ctx context.Context) ([]mailapi.Rule, error) {
	raws, err := e.mirrorList(ctx, entRule)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.Rule, 0, len(raws))
	for _, raw := range raws {
		var r mailapi.Rule
		if json.Unmarshal(raw, &r) == nil && r.ID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

// uploadMeta returns what the engine knows about an upload (for optimistic drafts).
func (e *Engine) uploadMeta(ctx context.Context, id string, prev []mailapi.Upload) mailapi.Upload {
	for _, u := range prev {
		if u.ID == id {
			return u
		}
	}
	if raw, ok := e.mirrorGet(ctx, entUpload, id); ok {
		var u mailapi.Upload
		if json.Unmarshal(raw, &u) == nil && u.ID == id {
			return u
		}
	}
	return mailapi.Upload{ID: id, Filename: "attachment", ContentType: "application/octet-stream"}
}

// rememberUpload caches the metadata of an upload proxied to the Hub.
func (e *Engine) rememberUpload(raw []byte) {
	id := objectID(raw)
	p := e.principal.Load()
	if id == "" || p == nil {
		return
	}
	_ = e.st.Tx(e.ctx, func(tx *store.Tx) error {
		_, err := e.mirrorPut(tx, p.UserID, entUpload, id, raw, -1, false)
		return err
	})
}

// skipMirroredDraft: a Hub upsert of a draft that sits in the local outbox
// stays out of the drafts list.
func (e *Engine) skipMirroredDraft(ctx context.Context, c hubChange) bool {
	if c.Entity != entDraft || c.Op != changelog.OpUpsert {
		return false
	}
	p := e.principal.Load()
	return p != nil && e.mail.Compose().LocalDraftActive(ctx, p.UserID, c.ID)
}

var errNoHub = errors.New("clientmode: needs the Hub")
