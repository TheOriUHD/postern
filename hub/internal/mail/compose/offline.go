package compose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Offline-first devices (docs/dev/DIRECT-MODE.md §11.2).
//
// Hub: POST /api/v1/outbox/adopt takes over a scheduled send from a device
// (draft + outbox item in one step, the device's Message-ID kept, idempotent
// on it). Every executor skips an item whose Message-ID was already sent.
//
// Client mode (device engine): the engine hands drafts from its Hub mirror to
// the LOCAL outbox (QueueLocal) — the undo window and the send run on the
// device, through its own adapters; scheduled items the device owns are
// handed to the Hub with ClaimHandoffs/CompleteHandoff when it is reachable.

// adoptRequest is protocol OutboxAdoptRequest.
type adoptRequest struct {
	Draft           mailapi.DraftInput `json:"draft"`
	MessageIDHeader string             `json:"messageIdHeader"`
	SendAt          string             `json:"sendAt"`
	FollowUpAt      string             `json:"followUpAt,omitempty"`
	// Archive: send and archive (SendRequest.archive of the original send).
	Archive bool `json:"archive,omitempty"`
}

func (s *Service) handleAdopt(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req adoptRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	item, err := s.adopt(r.Context(), p.UserID, p.DeviceID, req)
	if err != nil {
		return err
	}
	return httpx.OK(w, item)
}

// adopt stores the device's draft and schedules it on the Hub.
func (s *Service) adopt(ctx context.Context, userID, deviceID string, req adoptRequest) (*mailapi.OutboxItem, error) {
	if !ids.Valid(req.Draft.ID, ids.Draft) {
		return nil, httpx.BadRequest("draft.id must be a draft id")
	}
	mid := cleanMessageIDHeader(req.MessageIDHeader)
	if mid == "" {
		return nil, httpx.BadRequest("messageIdHeader is required")
	}
	if cur, err := s.outboxByMessageID(ctx, s.d.Store.R, userID, mid); err != nil {
		return nil, err
	} else if cur != nil {
		out := cur.toAPI()
		return &out, nil // idempotent: already adopted (or sent)
	}
	if _, err := store.ParseTime(req.SendAt); err != nil {
		return nil, httpx.BadRequest("Invalid sendAt")
	}
	v, err := s.validateDraftInput(ctx, userID, &req.Draft)
	if err != nil {
		return nil, err
	}
	zero := 0
	plan := &draftRow{ID: req.Draft.ID, UserID: userID, IdentityID: v.IdentityID, ThreadID: v.ThreadID, Data: v.Data}
	item, err := s.planSend(ctx, userID, plan, sendRequest{SendAt: req.SendAt, UndoSeconds: &zero, FollowUpAt: req.FollowUpAt, Archive: req.Archive, messageIDHeader: mid})
	if err != nil {
		return nil, err
	}
	item.IsUndoWindow = false // a user-scheduled send, even when it is already due
	data, err := json.Marshal(v.Data)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	now := store.FormatTime(s.clock.Now())
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var owner, state string
		err := tx.QueryRowContext(ctx, `SELECT user_id, state FROM compose_drafts WHERE id = ?`, plan.ID).Scan(&owner, &state)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.Exec(`INSERT INTO compose_drafts(`+draftCols+`) VALUES (?, ?, 'queued', ?, ?, ?, ?, ?, ?)`,
				plan.ID, userID, item.IdentityID, nullString(v.ThreadID), string(data), now, now, nullString(deviceID)); err != nil {
				return err
			}
		case err != nil:
			return err
		case owner != userID:
			return httpx.Conflict("This id is already in use", nil)
		case state != "draft":
			return httpx.Conflict("This draft is already in the outbox", nil)
		default:
			if _, err := tx.Exec(`UPDATE compose_drafts SET state = 'queued', identity_id = ?, thread_id = ?, data = ?, updated_at = ?,
				last_device_id = ? WHERE id = ?`, item.IdentityID, nullString(v.ThreadID), string(data), now, nullString(deviceID), plan.ID); err != nil {
				return err
			}
			if err := s.d.Changes.Delete(tx, userID, "draft", plan.ID); err != nil {
				return err
			}
		}
		if err := s.setDraftUploads(tx, plan.ID, v.UploadIDs); err != nil {
			return err
		}
		if err := insertOutbox(tx, item); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, userID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		return nil, txErr(err)
	}
	at, _ := store.ParseTime(item.SendAt)
	s.sched.add(schedEntry{at: at, id: item.ID, userID: userID})
	out := item.toAPI()
	return &out, nil
}

func (s *Service) outboxByMessageID(ctx context.Context, q querier, userID, mid string) (*outboxRow, error) {
	r, err := scanOutbox(q.QueryRowContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox WHERE user_id = ? AND message_id_header = ?
		ORDER BY created_at DESC LIMIT 1`, userID, mid))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return r, nil
}

// alreadySent reports whether the item's Message-ID was sent before (by this
// executor or, seen in synced mail, by another one).
func (s *Service) alreadySent(ctx context.Context, item *outboxRow) bool {
	sl, ok := s.core.(mailapi.SentLookup)
	return ok && item.MessageIDHeader != "" && sl.MessageSent(ctx, item.UserID, item.MessageIDHeader)
}

// finishAlreadySent records an item as sent without sending it again.
func (s *Service) finishAlreadySent(ctx context.Context, item *outboxRow) {
	now := s.clock.Now()
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'sent', sent_at = ?, error = NULL, updated_at = ? WHERE id = ?`,
			store.FormatTime(now), store.FormatTime(now), item.ID); err != nil {
			return err
		}
		if err := deleteLocalDraft(tx, item.UserID, item.DraftID); err != nil {
			return err
		}
		item.Status, item.Error, item.SentAt = statusSent, "", store.FormatTime(now)
		return s.d.Changes.Upsert(tx, item.UserID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		s.log.Error("record already-sent message", "id", item.ID, "err", err)
	}
	s.log.Info("skipped a send whose Message-ID was already sent", "id", item.ID)
	s.localSent(ctx, item)
}

// localSent tells the device engine that a local send completed.
func (s *Service) localSent(ctx context.Context, item *outboxRow) {
	if !s.client() {
		return
	}
	if obs, ok := s.control.(mailapi.LocalSendObserver); ok {
		obs.LocalSent(ctx, item.UserID, item.DraftID)
	}
}

func deleteLocalDraft(tx *store.Tx, userID, draftID string) error {
	if _, err := tx.Exec(`DELETE FROM compose_draft_uploads WHERE draft_id IN (SELECT id FROM compose_drafts WHERE id = ? AND user_id = ?)`,
		draftID, userID); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM compose_drafts WHERE id = ? AND user_id = ?`, draftID, userID)
	return err
}

// ─── client mode: the device's local outbox ───

// LocalSend are the options of a local send (protocol SendRequest).
type LocalSend struct {
	SendAt      string
	UndoSeconds *int
	FollowUpAt  string
	Archive     bool
}

// draftInputOf turns a (mirrored) Draft back into its input.
func draftInputOf(d mailapi.Draft) mailapi.DraftInput {
	in := mailapi.DraftInput{
		ID: d.ID, IdentityID: d.IdentityID, To: d.To, Cc: d.Cc, Bcc: d.Bcc, Subject: d.Subject, HTML: d.HTML, Text: d.Text,
		AttachmentIDs: []string{}, ReplyMode: d.ReplyMode, InReplyToMessageID: d.InReplyToMessageID,
		ForwardOfMessageID: d.ForwardOfMessageID, IncludeOriginalAttachments: d.IncludeOriginalAttachments, PlainText: d.PlainText,
		InReplyToHeader: d.InReplyToHeader, ReferencesHeader: d.ReferencesHeader, RequestReadReceipt: d.RequestReadReceipt, Sign: d.Sign,
	}
	for _, a := range d.Attachments {
		in.AttachmentIDs = append(in.AttachmentIDs, a.ID)
	}
	return in
}

// QueueLocal (client mode) puts a draft from the Hub mirror into the local
// outbox: it is sent by this device after the undo window or at sendAt.
// Attachments are copied from the Hub's uploads first.
func (s *Service) QueueLocal(ctx context.Context, userID, deviceID string, d mailapi.Draft, opt LocalSend) (*mailapi.OutboxItem, error) {
	if !s.client() {
		return nil, errors.New("compose: QueueLocal needs client mode")
	}
	for _, a := range d.Attachments {
		if err := s.ensureLocalUpload(ctx, userID, a); err != nil {
			return nil, err
		}
	}
	// Pictures the HTML refers to by URL (signature pictures) are copied
	// now, while the Hub is likely reachable; sending also tries again.
	for _, id := range referencedUploads(d.HTML) {
		_ = s.ensureLocalUpload(ctx, userID, mailapi.Upload{ID: id, Filename: "image"})
	}
	if s.core != nil && d.IdentityID != nil {
		if ident, err := s.core.Identity(ctx, userID, *d.IdentityID); err == nil {
			for _, id := range referencedUploads(ident.SignatureHTML) {
				_ = s.ensureLocalUpload(ctx, userID, mailapi.Upload{ID: id, Filename: "image"})
			}
		}
	}
	in := draftInputOf(d)
	v, err := s.validateDraftInput(ctx, userID, &in)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(v.Data)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	now := store.FormatTime(s.clock.Now())
	created := d.CreatedAt
	if created == "" {
		created = now
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var state string
		err := tx.QueryRowContext(ctx, `SELECT state FROM compose_drafts WHERE id = ? AND user_id = ?`, d.ID, userID).Scan(&state)
		switch {
		case err == nil && state != "draft":
			return httpx.Conflict("This draft is already in the outbox", nil)
		case err == nil:
			if err := deleteLocalDraft(tx, userID, d.ID); err != nil {
				return err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if _, err := tx.Exec(`INSERT INTO compose_drafts(`+draftCols+`) VALUES (?, ?, 'draft', ?, ?, ?, ?, ?, ?)`,
			d.ID, userID, nullString(v.IdentityID), nullString(v.ThreadID), string(data), created, now, nullString(deviceID)); err != nil {
			return err
		}
		return s.setDraftUploads(tx, d.ID, v.UploadIDs)
	})
	if err != nil {
		return nil, txErr(err)
	}
	item, err := s.queueDraft(ctx, userID, d.ID, sendRequest{SendAt: opt.SendAt, UndoSeconds: opt.UndoSeconds, FollowUpAt: opt.FollowUpAt, Archive: opt.Archive})
	if err != nil {
		_ = s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
			return deleteLocalDraft(tx, userID, d.ID)
		})
		return nil, err
	}
	return item, nil
}

// ensureLocalUpload copies a Hub upload into the local uploads (same id).
func (s *Service) ensureLocalUpload(ctx context.Context, userID string, up mailapi.Upload) error {
	if !validID(up.ID, ids.Upload) {
		return httpx.BadRequest("Invalid attachment id %q", up.ID)
	}
	if _, _, err := s.uploadMeta(ctx, s.d.Store.R, userID, up.ID); err == nil {
		return nil
	}
	f, ok := s.control.(mailapi.UploadFetcher)
	if !ok {
		return httpx.BadRequest("The attachment %q is not available on this device", up.Filename)
	}
	meta, rc, err := f.FetchUpload(ctx, up.ID)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status < 500 {
			return httpx.BadRequest("The attachment %q is no longer available", up.Filename)
		}
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: httpx.CodeProviderError,
			Message: fmt.Sprintf("The attachment %q is stored on your Hub, which is unreachable. Try again when it's back.", up.Filename), Err: err}
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, s.maxUploadBytes()+1))
	if err != nil {
		return httpx.Internal(err)
	}
	if int64(len(data)) > s.maxUploadBytes() {
		return tooLarge("Attachment is too large")
	}
	if meta.ID == "" {
		meta = up
	}
	meta.ID = up.ID
	return s.storeUploadAs(ctx, userID, meta, data)
}

// storeUploadAs stores upload bytes under a given id and metadata (copies of
// Hub uploads on a device).
func (s *Service) storeUploadAs(ctx context.Context, userID string, up mailapi.Upload, data []byte) error {
	sealed, err := s.d.Vault.Seal(ctx, userID, data, uploadAAD(up.ID))
	if err != nil {
		return httpx.Internal(err)
	}
	dir := s.uploadsDir(userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return httpx.Internal(err)
	}
	path := filepath.Join(dir, up.ID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return httpx.Internal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return httpx.Internal(err)
	}
	ct := up.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO compose_uploads(id, user_id, filename, content_type, size, content_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, up.ID, userID, mimebuild.SanitizeFilename(up.Filename), ct, int64(len(data)),
			nullString(up.ContentID), store.FormatTime(s.clock.Now()))
		return err
	})
}

// LocalOutbox lists the device's own outbox items.
func (s *Service) LocalOutbox(ctx context.Context, userID string) ([]mailapi.OutboxItem, error) {
	return s.listOutbox(ctx, userID)
}

// LocalItem reports whether id is an item of the local outbox.
func (s *Service) LocalItem(ctx context.Context, userID, id string) bool {
	var x int
	return s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM compose_outbox WHERE id = ? AND user_id = ?`, id, userID).Scan(&x) == nil
}

// LocalDraftActive reports whether a draft currently sits in the local
// outbox (the engine keeps the Hub's copy of it out of the drafts list).
func (s *Service) LocalDraftActive(ctx context.Context, userID, draftID string) bool {
	var x int
	return s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM compose_drafts WHERE id = ? AND user_id = ?`, draftID, userID).Scan(&x) == nil
}

// CancelLocal takes a local item out of the outbox (undo / cancel a send
// later). It returns the draft id; the engine restores the draft itself.
func (s *Service) CancelLocal(ctx context.Context, userID, id string) (string, error) {
	var draftID string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		item, err := s.loadOutbox(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		if item.Status != statusScheduled && item.Status != statusFailed {
			return httpx.Conflict("This message can no longer be canceled", map[string]any{"item": item.toAPI()})
		}
		if _, err := tx.Exec(`DELETE FROM compose_outbox WHERE id = ?`, item.ID); err != nil {
			return err
		}
		if err := s.d.Changes.Delete(tx, userID, "outbox", item.ID); err != nil {
			return err
		}
		draftID = item.DraftID
		return deleteLocalDraft(tx, userID, item.DraftID)
	})
	return draftID, txErr(err)
}

// SendNowLocal makes a local item due immediately.
func (s *Service) SendNowLocal(ctx context.Context, userID, id string) (*mailapi.OutboxItem, error) {
	return s.sendNow(ctx, userID, id)
}

// Handoff is a device-owned scheduled send to hand to the Hub.
type Handoff struct {
	OutboxID        string
	Draft           mailapi.DraftInput // with ID
	MessageIDHeader string
	SendAt          string
	FollowUpAt      string
	Archive         bool
}

// ClaimHandoffs claims the local scheduled sends that are due later than
// minLead from now (status "sending" without a submit, so the local
// scheduler leaves them alone) and returns what the Hub needs to adopt them.
// Every claim ends with CompleteHandoff or ReleaseHandoff.
func (s *Service) ClaimHandoffs(ctx context.Context, userID string, minLead time.Duration) ([]Handoff, error) {
	cutoff := store.FormatTime(s.clock.Now().Add(minLead))
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox WHERE user_id = ? AND status = 'scheduled'
		AND is_undo_window = 0 AND send_at > ? ORDER BY send_at`, userID, cutoff)
	if err != nil {
		return nil, err
	}
	var items []*outboxRow
	for rows.Next() {
		r, err := scanOutbox(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, r)
	}
	rows.Close()
	var out []Handoff
	for _, it := range items {
		d, err := s.loadDraft(ctx, s.d.Store.R, userID, it.DraftID)
		if err != nil {
			continue
		}
		// A forward with the original's files: the Hub will send it and may
		// not have the original, so the files are copied into Hub uploads
		// first. When that fails the device keeps the send (and tries again
		// on the next round, or sends it itself when it is due).
		var copied []string
		if d.Data.ForwardOfMessageID != "" && d.Data.IncludeOriginalAttachments {
			orig, err := s.core.Message(ctx, userID, d.Data.ForwardOfMessageID)
			if err != nil {
				continue
			}
			if copied, err = s.copyAttachmentsToHub(ctx, userID, orig.Attachments); err != nil {
				s.log.Warn("copy forwarded attachments to the Hub", "outbox", it.ID, "err", err)
				continue
			}
		}
		var claimed bool
		err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			res, err := tx.Exec(`UPDATE compose_outbox SET status = 'sending', submit_started_at = NULL WHERE id = ? AND status = 'scheduled'`, it.ID)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			claimed = n > 0
			return nil
		})
		if err != nil {
			return out, err
		}
		if !claimed {
			continue
		}
		api := d.toAPI()
		in := draftInputOf(api)
		if d.Data.ForwardOfMessageID != "" && d.Data.IncludeOriginalAttachments {
			in.AttachmentIDs = append(in.AttachmentIDs, copied...)
			in.IncludeOriginalAttachments = false
		}
		ident := it.IdentityID
		in.IdentityID = &ident
		out = append(out, Handoff{OutboxID: it.ID, Draft: in, MessageIDHeader: it.MessageIDHeader, SendAt: it.SendAt, FollowUpAt: it.FollowUpAt, Archive: it.Archive})
	}
	return out, nil
}

// ReleaseHandoff gives a claimed item back to the local scheduler.
func (s *Service) ReleaseHandoff(ctx context.Context, userID, id string) {
	var at string
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled' WHERE id = ? AND user_id = ? AND status = 'sending'
			AND submit_started_at IS NULL`, id, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return tx.QueryRowContext(ctx, `SELECT send_at FROM compose_outbox WHERE id = ?`, id).Scan(&at)
		}
		return nil
	})
	if t, err := store.ParseTime(at); err == nil && at != "" {
		s.sched.add(schedEntry{at: t, id: id, userID: userID})
	}
}

// CompleteHandoff removes an item the Hub adopted from the local outbox.
func (s *Service) CompleteHandoff(ctx context.Context, userID, id string) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		item, err := s.loadOutbox(ctx, tx, userID, id)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == httpx.CodeNotFound {
				return nil
			}
			return err
		}
		if _, err := tx.Exec(`DELETE FROM compose_outbox WHERE id = ?`, item.ID); err != nil {
			return err
		}
		if err := deleteLocalDraft(tx, userID, item.DraftID); err != nil {
			return err
		}
		return s.d.Changes.Delete(tx, userID, "outbox", item.ID)
	})
}

// referencedUploads lists the upload ids an HTML body refers to by URL
// (/api/v1/uploads/<id>), each once.
func referencedUploads(h string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range uploadURLRe.FindAllStringSubmatch(h, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}
