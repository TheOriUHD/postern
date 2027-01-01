package compose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// draftData is the JSON stored in compose_drafts.data.
type draftData struct {
	To                         []mailapi.Address `json:"to"`
	Cc                         []mailapi.Address `json:"cc"`
	Bcc                        []mailapi.Address `json:"bcc"`
	Subject                    string            `json:"subject"`
	HTML                       string            `json:"html"`
	Text                       string            `json:"text,omitempty"`
	ReplyMode                  string            `json:"replyMode,omitempty"`
	InReplyToMessageID         string            `json:"inReplyToMessageId,omitempty"`
	ForwardOfMessageID         string            `json:"forwardOfMessageId,omitempty"`
	IncludeOriginalAttachments bool              `json:"includeOriginalAttachments,omitempty"`
	// PlainText: Text is the body and HTML is "" (COMPOSE-HTML.md §7).
	PlainText bool `json:"plainText,omitempty"`
	// Reply headers from the engine that created the reply (direct mode).
	InReplyToHeader  string   `json:"inReplyToHeader,omitempty"`
	ReferencesHeader []string `json:"referencesHeader,omitempty"`
	// RequestReadReceipt adds Disposition-Notification-To (the sender).
	RequestReadReceipt bool `json:"requestReadReceipt,omitempty"`
	// Sign: S/MIME sign this message; nil leaves it to the sender's certificate.
	Sign *bool `json:"sign,omitempty"`

	// Kind marks a message the Hub writes itself ("reaction", "receipt"):
	// it goes straight to the outbox and is never shown as a draft.
	Kind    string       `json:"kind,omitempty"`
	Emoji   string       `json:"emoji,omitempty"`   // kind "reaction"
	Receipt *receiptData `json:"receipt,omitempty"` // kind "receipt"
}

type draftRow struct {
	ID           string
	UserID       string
	State        string
	IdentityID   string
	ThreadID     string
	Data         draftData
	CreatedAt    string
	UpdatedAt    string
	LastDeviceID string
	Attachments  []mailapi.Upload
}

func (r *draftRow) toAPI() mailapi.Draft {
	d := mailapi.Draft{
		ID:                         r.ID,
		To:                         nonNilAddrs(r.Data.To),
		Cc:                         nonNilAddrs(r.Data.Cc),
		Bcc:                        nonNilAddrs(r.Data.Bcc),
		Subject:                    r.Data.Subject,
		HTML:                       r.Data.HTML,
		Text:                       r.Data.Text,
		Attachments:                r.Attachments,
		ReplyMode:                  r.Data.ReplyMode,
		InReplyToMessageID:         r.Data.InReplyToMessageID,
		ForwardOfMessageID:         r.Data.ForwardOfMessageID,
		IncludeOriginalAttachments: r.Data.IncludeOriginalAttachments,
		PlainText:                  r.Data.PlainText,
		InReplyToHeader:            r.Data.InReplyToHeader,
		ReferencesHeader:           r.Data.ReferencesHeader,
		RequestReadReceipt:         r.Data.RequestReadReceipt,
		Sign:                       r.Data.Sign,
		ThreadID:                   r.ThreadID,
		CreatedAt:                  r.CreatedAt,
		UpdatedAt:                  r.UpdatedAt,
		LastDeviceID:               r.LastDeviceID,
	}
	if d.Attachments == nil {
		d.Attachments = []mailapi.Upload{}
	}
	if r.IdentityID != "" {
		id := r.IdentityID
		d.IdentityID = &id
	}
	return d
}

// cleanMessageIDHeader returns a Message-ID without angle brackets ("" when
// it isn't a plausible header value).
func cleanMessageIDHeader(v string) string {
	v = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(v), "<"), ">")
	if v == "" || len(v) > 250 || strings.ContainsAny(v, "<>\r\n \t,") {
		return ""
	}
	return v
}

func nonNilAddrs(a []mailapi.Address) []mailapi.Address {
	if a == nil {
		return []mailapi.Address{}
	}
	return a
}

const draftCols = `id, user_id, state, identity_id, thread_id, data, created_at, updated_at, last_device_id`

func scanDraft(sc interface{ Scan(...any) error }) (*draftRow, error) {
	var r draftRow
	var ident, thread, dev sql.NullString
	var data string
	if err := sc.Scan(&r.ID, &r.UserID, &r.State, &ident, &thread, &data, &r.CreatedAt, &r.UpdatedAt, &dev); err != nil {
		return nil, err
	}
	r.IdentityID, r.ThreadID, r.LastDeviceID = ident.String, thread.String, dev.String
	if err := json.Unmarshal([]byte(data), &r.Data); err != nil {
		return nil, fmt.Errorf("draft %s: %w", r.ID, err)
	}
	return &r, nil
}

// loadDraft loads a draft (any state) with its attachments; httpx 404 if missing.
func (s *Service) loadDraft(ctx context.Context, q querier, userID, id string) (*draftRow, error) {
	row, err := scanDraft(q.QueryRowContext(ctx, `SELECT `+draftCols+` FROM compose_drafts WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("Draft")
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	atts, err := s.draftUploads(ctx, q, []string{row.ID})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	row.Attachments = atts[row.ID]
	return row, nil
}

func (s *Service) draftUploads(ctx context.Context, q querier, draftIDs []string) (map[string][]mailapi.Upload, error) {
	out := map[string][]mailapi.Upload{}
	if len(draftIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(draftIDs))
	for i, id := range draftIDs {
		args[i] = id
	}
	rows, err := q.QueryContext(ctx, `SELECT du.draft_id, u.id, u.filename, u.content_type, u.size, u.content_id
		FROM compose_draft_uploads du JOIN compose_uploads u ON u.id = du.upload_id
		WHERE du.draft_id IN (`+placeholders(len(args))+`) ORDER BY du.draft_id, du.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var did string
		var u mailapi.Upload
		var cid sql.NullString
		if err := rows.Scan(&did, &u.ID, &u.Filename, &u.ContentType, &u.Size, &cid); err != nil {
			return nil, err
		}
		u.ContentID = cid.String
		out[did] = append(out[did], u)
	}
	return out, rows.Err()
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

func (s *Service) listDrafts(ctx context.Context, userID string) ([]mailapi.Draft, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+draftCols+` FROM compose_drafts
		WHERE user_id = ? AND state = 'draft' ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	var list []*draftRow
	for rows.Next() {
		r, err := scanDraft(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	idsList := make([]string, len(list))
	for i, r := range list {
		idsList[i] = r.ID
	}
	atts, err := s.draftUploads(ctx, s.d.Store.R, idsList)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.Draft, 0, len(list))
	for _, r := range list {
		r.Attachments = atts[r.ID]
		out = append(out, r.toAPI())
	}
	return out, nil
}

// validatedDraft is a DraftInput checked against Core and the upload table.
type validatedDraft struct {
	IdentityID string
	ThreadID   string
	Data       draftData
	UploadIDs  []string
}

func (s *Service) validateDraftInput(ctx context.Context, userID string, in *mailapi.DraftInput) (*validatedDraft, error) {
	v := &validatedDraft{}
	if in.IdentityID != nil && *in.IdentityID != "" {
		if _, err := s.core.Identity(ctx, userID, *in.IdentityID); err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return nil, httpx.BadRequest("Unknown sender identity")
			}
			return nil, httpx.Internal(err)
		}
		v.IdentityID = *in.IdentityID
	}
	d := draftData{
		To:      normalizeAddresses(in.To),
		Cc:      normalizeAddresses(in.Cc),
		Bcc:     normalizeAddresses(in.Bcc),
		Subject: cleanHeaderText(in.Subject),
		HTML:    in.HTML,
		Text:    in.Text,

		RequestReadReceipt: in.RequestReadReceipt,
		Sign:               in.Sign,
	}
	if in.PlainText {
		// A plain-text draft has no HTML: what an editor may still send
		// along is dropped, so it can't go out as rich text by mistake.
		d.PlainText, d.HTML = true, ""
	}
	if len(d.To)+len(d.Cc)+len(d.Bcc) > maxRecipients {
		return nil, httpx.BadRequest("Too many recipients (at most %d)", maxRecipients)
	}
	if len(d.Subject) > maxSubjectLen {
		return nil, httpx.BadRequest("Subject is too long")
	}
	if len(d.HTML)+len(d.Text) > maxHTMLBytes {
		return nil, tooLarge("Message body is too large")
	}
	switch in.ReplyMode {
	case "", "reply", "replyAll", "forward":
		d.ReplyMode = in.ReplyMode
	default:
		return nil, httpx.BadRequest("Invalid replyMode %q", in.ReplyMode)
	}
	if h := cleanMessageIDHeader(in.InReplyToHeader); h != "" {
		d.InReplyToHeader = h
		for _, r := range in.ReferencesHeader {
			if r = cleanMessageIDHeader(r); r != "" && len(d.ReferencesHeader) < 100 {
				d.ReferencesHeader = append(d.ReferencesHeader, r)
			}
		}
	}
	// Drafts created by a device engine may refer to messages this Hub
	// doesn't have (direct mode, watch mode): the reply headers or uploaded
	// copies of the attachments are enough then.
	if in.InReplyToMessageID != "" {
		m, err := s.core.Message(ctx, userID, in.InReplyToMessageID)
		switch {
		case err == nil:
			d.InReplyToMessageID = m.ID
			v.ThreadID = m.ThreadID
		case errors.Is(err, mailapi.ErrNotFound) && d.InReplyToHeader != "":
			d.InReplyToMessageID = in.InReplyToMessageID
		case errors.Is(err, mailapi.ErrNotFound):
			return nil, httpx.BadRequest("The message being replied to does not exist")
		default:
			return nil, httpx.Internal(err)
		}
	}
	if in.ForwardOfMessageID != "" {
		m, err := s.core.Message(ctx, userID, in.ForwardOfMessageID)
		switch {
		case err == nil:
			d.ForwardOfMessageID = m.ID
			d.IncludeOriginalAttachments = in.IncludeOriginalAttachments
			if v.ThreadID == "" {
				v.ThreadID = m.ThreadID
			}
		case errors.Is(err, mailapi.ErrNotFound) && (!in.IncludeOriginalAttachments || !s.client()):
			// The Hub may not hold the original (it keeps no copy of mail read
			// on devices): the draft still says what is forwarded and whether
			// its files come along. The device that sends it has them.
			d.ForwardOfMessageID = in.ForwardOfMessageID
			d.IncludeOriginalAttachments = in.IncludeOriginalAttachments
		case errors.Is(err, mailapi.ErrNotFound):
			return nil, httpx.BadRequest("The forwarded message does not exist")
		default:
			return nil, httpx.Internal(err)
		}
	}
	// Attachments: unique, owned by the user.
	seen := map[string]bool{}
	for _, id := range in.AttachmentIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		v.UploadIDs = append(v.UploadIDs, id)
	}
	if len(v.UploadIDs) > maxAttachments {
		return nil, httpx.BadRequest("Too many attachments (at most %d)", maxAttachments)
	}
	if len(v.UploadIDs) > 0 {
		args := []any{userID}
		for _, id := range v.UploadIDs {
			args = append(args, id)
		}
		var n int
		if err := s.d.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM compose_uploads WHERE user_id = ? AND id IN (`+
			placeholders(len(v.UploadIDs))+`)`, args...).Scan(&n); err != nil {
			return nil, httpx.Internal(err)
		}
		if n != len(v.UploadIDs) {
			return nil, httpx.BadRequest("Unknown attachment upload")
		}
	}
	v.Data = d
	return v, nil
}

func (s *Service) setDraftUploads(tx *store.Tx, draftID string, uploadIDs []string) error {
	if _, err := tx.Exec(`DELETE FROM compose_draft_uploads WHERE draft_id = ?`, draftID); err != nil {
		return err
	}
	for i, id := range uploadIDs {
		if _, err := tx.Exec(`INSERT INTO compose_draft_uploads(draft_id, upload_id, position) VALUES (?, ?, ?)`, draftID, id, i); err != nil {
			return err
		}
	}
	return nil
}

// clientID validates a client-generated id for a create (offline-first
// devices): "" = generate one.
func clientID(id, prefix string) (string, error) {
	if id == "" {
		return "", nil
	}
	if !ids.Valid(id, prefix) {
		return "", httpx.BadRequest("Invalid id %q (expected %s_ followed by 26 lowercase letters or digits)", id, prefix)
	}
	return id, nil
}

// existingDraft handles a repeated create with a client id: the user's own
// draft (in any state) is returned as is; another user's id is a conflict.
func (s *Service) existingDraft(ctx context.Context, userID, id string) (*mailapi.Draft, bool, error) {
	var owner string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT user_id FROM compose_drafts WHERE id = ?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, httpx.Internal(err)
	}
	if owner != userID {
		return nil, false, httpx.Conflict("This id is already in use", nil)
	}
	row, err := s.loadDraft(ctx, s.d.Store.R, userID, id)
	if err != nil {
		return nil, false, err
	}
	d := row.toAPI()
	return &d, true, nil
}

// codeAlreadySending (409): the draft is in the outbox (scheduled, sending,
// failed or recently sent). details.item is that OutboxItem, so a composer
// that never heard the answer to its send closes as sent instead of saving
// the same message as a second draft.
const codeAlreadySending = "already_sending"

// inOutbox is the already_sending answer for a draft in the outbox, nil for
// any other draft.
func (s *Service) inOutbox(ctx context.Context, q querier, userID, draftID string) error {
	item, err := scanOutbox(q.QueryRowContext(ctx, `SELECT `+outboxCols+` FROM compose_outbox
		WHERE user_id = ? AND draft_id = ? AND status <> ? ORDER BY created_at DESC LIMIT 1`, userID, draftID, statusCanceled))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return httpx.Internal(err)
	}
	return &httpx.Error{Status: http.StatusConflict, Code: codeAlreadySending, Message: "This message is already being sent",
		Details: map[string]any{"item": item.toAPI()}}
}

func (s *Service) createDraft(ctx context.Context, userID, deviceID string, in *mailapi.DraftInput) (*mailapi.Draft, error) {
	id, err := clientID(in.ID, ids.Draft)
	if err != nil {
		return nil, err
	}
	if id != "" {
		if d, ok, err := s.existingDraft(ctx, userID, id); err != nil || ok {
			return d, err
		}
		// Sent since (the draft row is gone): never brought back to life.
		if err := s.inOutbox(ctx, s.d.Store.R, userID, id); err != nil {
			return nil, err
		}
	} else {
		id = s.newID(ids.Draft)
	}
	v, err := s.validateDraftInput(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(v.Data)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	now := store.FormatTime(s.clock.Now())
	var out mailapi.Draft
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`INSERT INTO compose_drafts(`+draftCols+`) VALUES (?, ?, 'draft', ?, ?, ?, ?, ?, ?)`,
			id, userID, nullString(v.IdentityID), nullString(v.ThreadID), string(data), now, now, nullString(deviceID)); err != nil {
			return err
		}
		if err := s.setDraftUploads(tx, id, v.UploadIDs); err != nil {
			return err
		}
		row, err := s.loadDraft(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		out = row.toAPI()
		return s.d.Changes.Upsert(tx, userID, "draft", id, out)
	})
	if err != nil {
		return nil, txErr(err)
	}
	return &out, nil
}

// conflictError carries the current draft for a 409 response.
type conflictError struct{ draft mailapi.Draft }

func (e *conflictError) Error() string { return "draft conflict" }

func (s *Service) updateDraft(ctx context.Context, userID, deviceID, id string, in *mailapi.DraftInput) (*mailapi.Draft, error) {
	if cur, err := s.loadDraft(ctx, s.d.Store.R, userID, id); err != nil || cur.State != "draft" {
		if queued := s.inOutbox(ctx, s.d.Store.R, userID, id); queued != nil {
			return nil, queued
		}
		if err != nil {
			return nil, err
		}
		return nil, httpx.NotFound("Draft")
	}
	v, err := s.validateDraftInput(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(v.Data)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	var out mailapi.Draft
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		cur, err := s.loadDraft(ctx, tx, userID, id)
		if err != nil || cur.State != "draft" {
			// Queued or sent between the check above and here.
			if queued := s.inOutbox(ctx, tx, userID, id); queued != nil {
				return queued
			}
			if err != nil {
				return err
			}
			return httpx.NotFound("Draft")
		}
		if in.BaseUpdatedAt != "" && !sameTime(in.BaseUpdatedAt, cur.UpdatedAt) {
			return &conflictError{draft: cur.toAPI()}
		}
		if unchangedDraft(cur, v, data) {
			// An autosave of what is already stored (D-030): nothing is
			// written, nothing is logged, every device keeps its copy.
			out = cur.toAPI()
			return nil
		}
		updated := store.FormatTime(nextUpdatedAt(s.clock.Now(), cur.UpdatedAt))
		if _, err := tx.Exec(`UPDATE compose_drafts SET identity_id = ?, thread_id = ?, data = ?, updated_at = ?, last_device_id = ?
			WHERE id = ? AND user_id = ?`, nullString(v.IdentityID), nullString(v.ThreadID), string(data), updated, nullString(deviceID), id, userID); err != nil {
			return err
		}
		if err := s.setDraftUploads(tx, id, v.UploadIDs); err != nil {
			return err
		}
		row, err := s.loadDraft(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		out = row.toAPI()
		return s.d.Changes.Upsert(tx, userID, "draft", id, out)
	})
	if err != nil {
		return nil, txErr(err)
	}
	return &out, nil
}

// unchangedDraft reports that saving v (encoded as data) would store exactly
// what cur holds.
func unchangedDraft(cur *draftRow, v *validatedDraft, data []byte) bool {
	if cur.IdentityID != v.IdentityID || cur.ThreadID != v.ThreadID || len(cur.Attachments) != len(v.UploadIDs) {
		return false
	}
	if old, err := json.Marshal(cur.Data); err != nil || string(old) != string(data) {
		return false
	}
	have := map[string]bool{}
	for _, u := range cur.Attachments {
		have[u.ID] = true
	}
	for _, id := range v.UploadIDs {
		if !have[id] {
			return false
		}
	}
	return true
}

func (s *Service) deleteDraft(ctx context.Context, userID, id string) error {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM compose_drafts WHERE id = ? AND user_id = ? AND state = 'draft'`, id, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var state string
			if err := tx.QueryRowContext(ctx, `SELECT state FROM compose_drafts WHERE id = ? AND user_id = ?`, id, userID).Scan(&state); err == nil {
				return httpx.Conflict("This draft is in the outbox; cancel the send first", nil)
			}
			return nil // already gone: deletes are idempotent (offline-first replays)
		}
		return s.d.Changes.Delete(tx, userID, "draft", id)
	})
	return txErr(err)
}

// txErr passes API errors through and wraps everything else as 500.
func txErr(err error) error {
	if err == nil {
		return nil
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	var ce *conflictError
	if errors.As(err, &ce) {
		return httpx.Conflict("The draft was changed on another device", map[string]any{"draft": ce.draft})
	}
	return httpx.Internal(err)
}

func (s *Service) handleListDrafts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	list, err := s.listDrafts(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"drafts": list})
}

func (s *Service) handleCreateDraft(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in mailapi.DraftInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := s.createDraft(r.Context(), p.UserID, p.DeviceID, &in)
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (s *Service) handleUpdateDraft(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in mailapi.DraftInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := s.updateDraft(r.Context(), p.UserID, p.DeviceID, r.PathValue("id"), &in)
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (s *Service) handleDeleteDraft(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	if err := s.deleteDraft(r.Context(), p.UserID, r.PathValue("id")); err != nil {
		return err
	}
	return httpx.NoContent(w)
}
