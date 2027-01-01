package compose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Outbox statuses.
const (
	statusScheduled = "scheduled"
	statusSending   = "sending"
	statusSent      = "sent"
	statusFailed    = "failed"
	statusCanceled  = "canceled"
)

const (
	defaultUndoSeconds = 10
	maxUndoSeconds     = 300
	sentRetention      = 24 * time.Hour
)

type sendRequest struct {
	SendAt      string `json:"sendAt,omitempty"`
	UndoSeconds *int   `json:"undoSeconds,omitempty"`
	FollowUpAt  string `json:"followUpAt,omitempty"`
	// Draft, when present, is saved first (exactly like PUT /drafts/{id},
	// baseUpdatedAt included), so a composer saves and sends in one round
	// trip (D-031). A conflict answers 409 and sends nothing.
	Draft *mailapi.DraftInput `json:"draft,omitempty"`
	// BaseUpdatedAt, when present, is the version of the draft the sender
	// last saved: a newer stored draft (saved on another screen or device)
	// answers 409 with it, like a save, and nothing is sent. Without it the
	// stored draft is sent, as before. With Draft, Draft.BaseUpdatedAt applies.
	BaseUpdatedAt string `json:"baseUpdatedAt,omitempty"`
	// Archive: once sent, archive the conversation the draft replies to or
	// forwards (send and archive). Ignored for new mail.
	Archive bool `json:"archive,omitempty"`

	// messageIDHeader fixes the Message-ID (adopted sends); "" = new one.
	messageIDHeader string
}

type outboxRow struct {
	ID              string
	UserID          string
	DraftID         string
	IdentityID      string
	MailboxID       string
	Subject         string
	To              []mailapi.Address
	Status          string
	SendAt          string
	IsUndoWindow    bool
	Error           string
	Attempts        int
	MessageIDHeader string
	FollowUpAt      string
	SubmitStartedAt string
	SentAt          string
	SentMessageID   string
	CreatedAt       string
	UpdatedAt       string
	Owner           string // "hub" | "device"
	Archive         bool   // archive the replied-to / forwarded conversation once sent
}

func (r *outboxRow) toAPI() mailapi.OutboxItem {
	to := r.To
	if to == nil {
		to = []mailapi.Address{}
	}
	owner := r.Owner
	if owner == "" {
		owner = ownerHub
	}
	return mailapi.OutboxItem{
		Owner:         owner,
		ID:            r.ID,
		DraftID:       r.DraftID,
		IdentityID:    r.IdentityID,
		Subject:       r.Subject,
		To:            to,
		Status:        r.Status,
		SendAt:        r.SendAt,
		IsUndoWindow:  r.IsUndoWindow,
		Error:         r.Error,
		SentMessageID: r.SentMessageID,
		CreatedAt:     r.CreatedAt,
		Archive:       r.Archive,
		MaybeSent:     r.Status == statusFailed && r.SubmitStartedAt != "",
	}
}

const outboxCols = `id, user_id, draft_id, identity_id, mailbox_id, subject, to_json, status, send_at, is_undo_window,
	error, attempts, message_id_header, follow_up_at, submit_started_at, sent_at, sent_message_id, created_at, updated_at, owner, archive`

// Outbox owners (DIRECT-MODE.md §11.2).
const (
	ownerHub    = "hub"
	ownerDevice = "device"
)

// owner is who sends the items of this outbox: the Hub, or (client mode) this device.
func (s *Service) owner() string {
	if s.client() {
		return ownerDevice
	}
	return ownerHub
}

// insertOutbox stores a new outbox item.
func insertOutbox(tx *store.Tx, item *outboxRow) error {
	toJSON, _ := json.Marshal(nonNilAddrs(item.To))
	_, err := tx.Exec(`INSERT INTO compose_outbox(`+outboxCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0, ?, ?, NULL, NULL, NULL, ?, ?, ?, ?)`,
		item.ID, item.UserID, item.DraftID, item.IdentityID, item.MailboxID, item.Subject, string(toJSON), item.Status, item.SendAt,
		boolInt(item.IsUndoWindow), item.MessageIDHeader, nullString(item.FollowUpAt), item.CreatedAt, item.UpdatedAt, item.Owner, boolInt(item.Archive))
	return err
}

func scanOutbox(sc interface{ Scan(...any) error }) (*outboxRow, error) {
	var r outboxRow
	var toJSON string
	var undo, archive int
	var errText, follow, submit, sentAt, sentID sql.NullString
	if err := sc.Scan(&r.ID, &r.UserID, &r.DraftID, &r.IdentityID, &r.MailboxID, &r.Subject, &toJSON, &r.Status, &r.SendAt, &undo,
		&errText, &r.Attempts, &r.MessageIDHeader, &follow, &submit, &sentAt, &sentID, &r.CreatedAt, &r.UpdatedAt, &r.Owner, &archive); err != nil {
		return nil, err
	}
	r.IsUndoWindow, r.Archive = undo != 0, archive != 0
	r.Error, r.FollowUpAt, r.SubmitStartedAt, r.SentAt, r.SentMessageID = errText.String, follow.String, submit.String, sentAt.String, sentID.String
	_ = json.Unmarshal([]byte(toJSON), &r.To)
	return &r, nil
}

func (s *Service) loadOutbox(ctx context.Context, q querier, userID, id string) (*outboxRow, error) {
	r, err := scanOutbox(q.QueryRowContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("Outbox item")
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return r, nil
}

func (s *Service) listOutbox(ctx context.Context, userID string) ([]mailapi.OutboxItem, error) {
	cutoff := store.FormatTime(s.clock.Now().Add(-sentRetention))
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox
		WHERE user_id = ? AND (status IN ('scheduled', 'sending', 'failed') OR (status = 'sent' AND sent_at >= ?))
		ORDER BY send_at, id`, userID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mailapi.OutboxItem{}
	for rows.Next() {
		r, err := scanOutbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r.toAPI())
	}
	return out, rows.Err()
}

func (s *Service) undoSecondsSetting(ctx context.Context, userID string) int {
	if s.d.Settings == nil {
		return defaultUndoSeconds
	}
	var n int
	found, err := s.d.Settings.AccountSetting(ctx, userID, "undoSendSeconds", &n)
	if err != nil || !found {
		return defaultUndoSeconds
	}
	return n
}

// queueDraft validates a draft and moves it into the outbox.
func (s *Service) queueDraft(ctx context.Context, userID, draftID string, req sendRequest) (*mailapi.OutboxItem, error) {
	row, err := s.loadDraft(ctx, s.d.Store.R, userID, draftID)
	if err != nil {
		return nil, err
	}
	if row.State != "draft" {
		return nil, httpx.Conflict("This draft is already in the outbox", nil)
	}
	if req.Draft == nil && req.BaseUpdatedAt != "" && !sameTime(req.BaseUpdatedAt, row.UpdatedAt) {
		// An older screen must never send over a newer save.
		return nil, txErr(&conflictError{draft: row.toAPI()})
	}
	item, err := s.planSend(ctx, userID, row, req)
	if err != nil {
		return nil, err
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE compose_drafts SET state = 'queued', identity_id = ?
			WHERE id = ? AND user_id = ? AND state = 'draft' AND updated_at = ?`, item.IdentityID, row.ID, userID, row.UpdatedAt)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			cur, err := s.loadDraft(ctx, tx, userID, row.ID)
			if err != nil {
				return err
			}
			if cur.State != "draft" {
				return httpx.Conflict("This draft is already in the outbox", nil)
			}
			return &conflictError{draft: cur.toAPI()}
		}
		if err := insertOutbox(tx, item); err != nil {
			return err
		}
		if err := s.d.Changes.Delete(tx, userID, "draft", row.ID); err != nil {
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

// planSend validates a draft for sending (recipients, identity with Smart
// From) and builds its outbox item (not stored yet).
func (s *Service) planSend(ctx context.Context, userID string, row *draftRow, req sendRequest) (*outboxRow, error) {
	// Recipients.
	all := append(append(append([]mailapi.Address{}, row.Data.To...), row.Data.Cc...), row.Data.Bcc...)
	if len(all) == 0 {
		return nil, httpx.BadRequest("Add at least one recipient")
	}
	for _, a := range all {
		if !validEmail(a.Email) {
			return nil, httpx.BadRequest("Invalid email address: %q", a.Email)
		}
	}
	// Size: every file counts toward one message, and mail servers refuse messages much
	// larger than one upload may be (POSTERN_MAX_UPLOAD_MB).
	var total int64
	for _, u := range row.Attachments {
		total += u.Size
	}
	if max := s.maxUploadBytes(); total > max {
		return nil, httpx.BadRequest("The attachments add up to %s; a message can carry at most %s. Remove some, or share them as a link.", sizeMB(total), sizeMB(max))
	}
	// Identity (Smart From when the draft has none).
	var ident *mailapi.Identity
	if row.IdentityID != "" {
		id, err := s.core.Identity(ctx, userID, row.IdentityID)
		if err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return nil, httpx.BadRequest("The sender identity no longer exists")
			}
			return nil, httpx.Internal(err)
		}
		ident = &id
	} else {
		var orig *mailapi.Message
		if row.Data.InReplyToMessageID != "" {
			if m, err := s.core.Message(ctx, userID, row.Data.InReplyToMessageID); err == nil {
				orig = &m
			}
		}
		var err error
		ident, err = PickIdentity(ctx, s.d.Store, s.core, userID, SmartFromInput{Original: orig, Recipients: all})
		if err != nil {
			return nil, httpx.Internal(err)
		}
		if ident == nil {
			return nil, httpx.BadRequest("Choose a sender identity")
		}
	}
	if !validEmail(ident.Email) {
		return nil, httpx.BadRequest("The sender identity has an invalid address")
	}

	undo := s.undoSecondsSetting(ctx, userID)
	if req.UndoSeconds != nil {
		undo = *req.UndoSeconds
	}
	if undo < 0 {
		undo = 0
	}
	if undo > maxUndoSeconds {
		undo = maxUndoSeconds
	}
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	sendAt := now.Add(time.Duration(undo) * time.Second)
	undoWindow := true
	if req.SendAt != "" {
		t, err := store.ParseTime(req.SendAt)
		if err != nil {
			return nil, httpx.BadRequest("Invalid sendAt")
		}
		if t.After(sendAt) {
			sendAt, undoWindow = t.UTC(), false
		}
	}
	followUp := ""
	if req.FollowUpAt != "" {
		t, err := store.ParseTime(req.FollowUpAt)
		if err != nil {
			return nil, httpx.BadRequest("Invalid followUpAt")
		}
		followUp = store.FormatTime(t)
	}
	mid := cleanMessageIDHeader(req.messageIDHeader)
	if mid == "" {
		mid = s.newMessageID(domainOrLocal(ident.Email))
	}
	return &outboxRow{
		ID:              s.newID(ids.Outbox),
		UserID:          userID,
		DraftID:         row.ID,
		IdentityID:      ident.ID,
		MailboxID:       ident.MailboxID,
		Subject:         row.Data.Subject,
		To:              row.Data.To,
		Status:          statusScheduled,
		SendAt:          store.FormatTime(sendAt),
		IsUndoWindow:    undoWindow,
		MessageIDHeader: mid,
		FollowUpAt:      followUp,
		CreatedAt:       store.FormatTime(now),
		UpdatedAt:       store.FormatTime(now),
		Owner:           s.owner(),
		// Only a reply or forward has a conversation to archive.
		Archive: req.Archive && (row.Data.InReplyToMessageID != "" || row.Data.ForwardOfMessageID != ""),
	}, nil
}

// sizeMB writes a byte count as "12.5 MB".
func sizeMB(n int64) string {
	mb := float64(n) / (1 << 20)
	if mb >= 10 || mb == float64(int64(mb)) {
		return fmt.Sprintf("%.0f MB", mb)
	}
	return fmt.Sprintf("%.1f MB", mb)
}

func domainOrLocal(email string) string {
	if d := domainOf(email); d != "" {
		return d
	}
	return "localhost"
}

// cancelSend moves a scheduled (or failed) item back to the drafts.
func (s *Service) cancelSend(ctx context.Context, userID, deviceID, id string) (*mailapi.Draft, error) {
	var out mailapi.Draft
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
		d, err := s.loadDraft(ctx, tx, userID, item.DraftID)
		if err != nil {
			return err
		}
		if d.Data.Kind != "" {
			// A reaction or read receipt the Hub wrote: canceling drops it
			// (it never becomes a draft).
			out = d.toAPI()
			return deleteLocalDraft(tx, userID, d.ID)
		}
		updated := store.FormatTime(nextUpdatedAt(s.clock.Now(), d.UpdatedAt))
		if _, err := tx.Exec(`UPDATE compose_drafts SET state = 'draft', updated_at = ?, last_device_id = COALESCE(?, last_device_id)
			WHERE id = ?`, updated, nullString(deviceID), d.ID); err != nil {
			return err
		}
		d, err = s.loadDraft(ctx, tx, userID, d.ID)
		if err != nil {
			return err
		}
		out = d.toAPI()
		return s.d.Changes.Upsert(tx, userID, "draft", d.ID, out)
	})
	if err != nil {
		return nil, txErr(err)
	}
	return &out, nil
}

// sendNow makes a scheduled or failed item due immediately.
func (s *Service) sendNow(ctx context.Context, userID, id string) (*mailapi.OutboxItem, error) {
	var out mailapi.OutboxItem
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		item, err := s.loadOutbox(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		if item.Status != statusScheduled && item.Status != statusFailed {
			return httpx.Conflict("This message is already being sent", map[string]any{"item": item.toAPI()})
		}
		attempts := item.Attempts
		if item.Status == statusFailed {
			attempts = 0
		}
		if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled', send_at = ?, is_undo_window = 0, error = NULL,
			submit_started_at = CASE status WHEN 'failed' THEN NULL ELSE submit_started_at END, attempts = ?, updated_at = ? WHERE id = ?`, store.FormatTime(now), attempts, store.FormatTime(now), item.ID); err != nil {
			return err
		}
		item, err = s.loadOutbox(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		out = item.toAPI()
		return s.d.Changes.Upsert(tx, userID, "outbox", item.ID, out)
	})
	if err != nil {
		return nil, txErr(err)
	}
	s.sched.add(schedEntry{at: now, id: id, userID: userID})
	return &out, nil
}

func (s *Service) handleSend(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req sendRequest
	if r.Body != nil && r.Body != http.NoBody {
		if err := json.NewDecoder(io.LimitReader(r.Body, httpx.MaxJSONBody)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			return httpx.BadRequest("Invalid JSON: %v", err)
		}
	}
	if req.Draft != nil {
		if _, err := s.updateDraft(r.Context(), p.UserID, p.DeviceID, r.PathValue("id"), req.Draft); err != nil {
			return err
		}
	}
	item, err := s.queueDraft(r.Context(), p.UserID, r.PathValue("id"), req)
	if err != nil {
		return err
	}
	return httpx.OK(w, item)
}

func (s *Service) handleListOutbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	items, err := s.listOutbox(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"items": items})
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	d, err := s.cancelSend(r.Context(), p.UserID, p.DeviceID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (s *Service) handleSendNow(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	item, err := s.sendNow(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return httpx.OK(w, item)
}
