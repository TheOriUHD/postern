package automation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// The Queue (RULES-PLAN §3.4): sending rule jobs as protocol
// RuleOutboundItem, and the user's actions on them (Retry, Change recipient,
// Restore to mailbox, Download .eml). Activity undo of redirect, capture and
// permanent delete goes through restoreOutbound too.

func (r *obRow) item() mailapi.RuleOutboundItem {
	it := mailapi.RuleOutboundItem{
		ID: r.ID, Kind: r.Kind, MailboxID: r.MailboxID, RuleID: r.RuleID, RuleName: r.RuleName, Stage: r.Stage, Status: r.Status,
		To: nonNilStrings(r.Recipients), Subject: r.Subject, Attempts: r.Attempts, ErrorClass: r.ErrorClass, Error: r.Error,
		CustodyID: r.CustodyID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if it.Stage == mailapi.StagePending {
		it.Stage = mailapi.StageCustodySaved // not in the protocol: the copy is about to be saved
	}
	switch r.Status {
	case statusDone:
		it.Status = mailapi.OutboundSent
	case statusFailed, statusSkipped:
		it.Status = mailapi.OutboundNeedsAttention
	}
	if r.Stage != mailapi.StageDone && (r.Status == mailapi.OutboundWaiting || r.Status == mailapi.OutboundPaused) {
		it.NextAttemptAt = r.NextAttemptAt
	}
	if r.BounceAt != "" {
		it.Bounce = &mailapi.RuleOutboundBounce{At: r.BounceAt, Reason: r.BounceReason}
	}
	return it
}

var queueStatuses = map[string]bool{mailapi.OutboundWaiting: true, mailapi.OutboundSending: true, mailapi.OutboundPaused: true,
	mailapi.OutboundNeedsAttention: true, mailapi.OutboundSent: true, mailapi.OutboundRestored: true}

// queueListedSQL: the rows the Queue page lists: every sending job, and a job
// of any other kind (capture, permanent delete, copy) while it waits for the
// user (REVIEW-B #5).
const queueListedSQL = `(kind IN ('redirect', 'forward', 'reply') OR status = 'needs_attention')`

// handleListQueue: GET /api/v1/rules/queue?status=&cursor=&limit= → RuleOutboundList
// (newest first; loop-guard skips and vanished sources are in the activity
// log only).
func (s *Service) handleListQueue(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	where := []string{"user_id = ?", queueListedSQL, "status NOT IN ('failed', 'skipped')"}
	args := []any{p.UserID}
	if v := q.Get("status"); v != "" {
		var sts []any
		for _, st := range strings.Split(v, ",") {
			if !queueStatuses[st] {
				return httpx.BadRequest("Unknown status %q", st)
			}
			sts = append(sts, st)
		}
		where, args = append(where, "status IN ("+placeholders(len(sts))+")"), append(args, sts...)
	}
	if v := q.Get("cursor"); v != "" {
		at, id, ok := strings.Cut(v, "|")
		if !ok {
			return httpx.BadRequest("Invalid cursor")
		}
		where, args = append(where, "(created_at < ? OR (created_at = ? AND id < ?))"), append(args, at, at, id)
	}
	limit, err := pageLimit(q.Get("limit"))
	if err != nil {
		return err
	}
	rows, err := s.d.Store.R.QueryContext(r.Context(), `SELECT `+obCols+` FROM rule_outbound WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return httpx.Internal(err)
	}
	out := mailapi.RuleOutboundList{Items: []mailapi.RuleOutboundItem{}}
	var last *obRow
	for rows.Next() {
		row, err := scanOB(rows)
		if err != nil {
			rows.Close()
			return httpx.Internal(err)
		}
		if len(out.Items) == limit {
			out.NextCursor = last.CreatedAt + "|" + last.ID
			break
		}
		it := row.item()
		it.Error = httpx.Localize(r, it.Error)
		out.Items = append(out.Items, it)
		last = row
	}
	rows.Close()
	_ = s.d.Store.R.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM rule_outbound WHERE user_id = ? AND status = 'needs_attention'`,
		p.UserID).Scan(&out.Attention)
	return httpx.OK(w, out)
}

// lockRow waits briefly for the worker to finish with a row.
func (s *Service) lockRow(ctx context.Context, id string) error {
	deadline := time.Now().Add(5 * time.Second)
	for !s.claim(id) {
		if time.Now().After(deadline) {
			return httpx.Conflict("This item is being sent right now. Try again in a moment.", nil)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

func (s *Service) queueRow(ctx context.Context, userID, id string) (*obRow, error) {
	r, err := s.loadOB(ctx, s.d.Store.R, userID, id)
	if errors.Is(err, mailapi.ErrNotFound) {
		return nil, httpx.NotFound("Queue item")
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return r, nil
}

func (s *Service) writeItem(w http.ResponseWriter, ctx context.Context, userID, id string) error {
	r, err := s.queueRow(ctx, userID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, r.item())
}

// handleRetryQueue: POST /api/v1/rules/queue/{id}/retry → RuleOutboundItem.
// A waiting, paused or attention row of any kind is tried again now (with a
// fresh set of retries); a bounced one is sent again, and so is one whose
// send could not be confirmed (the user decided). Limits and the breaker
// still apply.
func (s *Service) handleRetryQueue(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	row, err := s.queueRow(r.Context(), p.UserID, id)
	if err != nil {
		return err
	}
	if err := s.lockRow(r.Context(), id); err != nil {
		return err
	}
	defer s.release(id)
	if row, err = s.queueRow(r.Context(), p.UserID, id); err != nil {
		return err
	}
	if err := s.requeue(r.Context(), row, nil); err != nil {
		return err
	}
	s.kickRuleMail()
	return s.writeItem(w, r.Context(), p.UserID, id)
}

// requeue makes a row due now. to (optional) replaces the recipients.
func (s *Service) requeue(ctx context.Context, row *obRow, to []string) error {
	if row.Status == mailapi.OutboundRestored {
		return httpx.Conflict("The message was put back into the mailbox; this item is closed", nil)
	}
	if row.Status == statusFailed || row.Status == statusSkipped {
		return httpx.Conflict("The rule did not act on this message", nil)
	}
	resend := isSendingKind(row.Kind) && row.BounceAt != "" && (row.Stage == mailapi.StageSent || row.Stage == mailapi.StageDone)
	if !resend && row.Stage == mailapi.StageDone {
		if isSendingKind(row.Kind) {
			return httpx.Conflict("This message was already sent", nil)
		}
		return httpx.Conflict("This action is already done", nil)
	}
	if !resend && row.Stage == mailapi.StageSent {
		return httpx.Conflict("This message was already sent", nil)
	}
	now := store.FormatTime(s.now())
	set := []string{"status = 'waiting'", "attempts = 0", "error = ''", "error_class = ''", "next_attempt_at = ?", "updated_at = ?"}
	args := []any{now, now}
	if row.ErrorClass == errUnconfirmed || to != nil {
		// The user decided to send it (again) although the first send may
		// have gone out.
		set = append(set, "send_started_at = NULL", "sent_ref = ''")
	}
	if to != nil {
		rc, _ := json.Marshal(to)
		n := nextGeneration(row.OutMessageID)
		set = append(set, "recipients = ?", "out_message_id = ?")
		args = append(args, string(rc), s.outMessageID(ctx, row.ID, row.UserID, row.MailboxID, n))
	}
	if resend {
		set = append(set, "stage = 'queued'", "sent_at = NULL", "sent_ref = ''", "bounce_at = NULL", "bounce_reason = ''")
		if to == nil {
			// The same recipients again: a new Message-ID, or the receiving
			// side may treat it as the bounced one.
			n := nextGeneration(row.OutMessageID)
			set = append(set, "out_message_id = ?")
			args = append(args, s.outMessageID(ctx, row.ID, row.UserID, row.MailboxID, n))
		}
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_outbound SET `+strings.Join(set, ", ")+` WHERE id = ? AND user_id = ?`, append(args, row.ID, row.UserID)...)
		return err
	})
}

// handleQueueRecipients: POST /api/v1/rules/queue/{id}/recipients {to} → RuleOutboundItem.
func (s *Service) handleQueueRecipients(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	var req struct {
		To []string `json:"to"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	st := mailapi.RuleStep{Type: mailapi.StepForward, To: req.To}
	rulematch.NormalizeStep(&st)
	if err := rulematch.ValidateStep("to", st); err != nil {
		return httpx.BadRequest("%s", strings.TrimPrefix(err.Error(), "to.to: "))
	}
	row, err := s.queueRow(r.Context(), p.UserID, id)
	if err != nil {
		return err
	}
	if row.Kind != kindRedirect && row.Kind != kindForward {
		return httpx.Conflict("Only a redirect or a forward has recipients to change", nil)
	}
	own := s.ownAddresses(r.Context(), p.UserID, []string{row.MailboxID})
	for _, a := range st.To {
		if own[normAddress(a)] {
			return httpx.BadRequest("%s is an address of the mailbox the message came from", a)
		}
	}
	if err := s.lockRow(r.Context(), id); err != nil {
		return err
	}
	defer s.release(id)
	if row, err = s.queueRow(r.Context(), p.UserID, id); err != nil {
		return err
	}
	if err := s.requeue(r.Context(), row, st.To); err != nil {
		return err
	}
	s.kickRuleMail()
	return s.writeItem(w, r.Context(), p.UserID, id)
}

// handleQueueRestore: POST /api/v1/rules/queue/{id}/restore → RuleOutboundItem.
func (s *Service) handleQueueRestore(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	if _, err := s.queueRow(r.Context(), p.UserID, id); err != nil {
		return err
	}
	if _, err := s.restoreOutbound(r.Context(), p.UserID, id); err != nil {
		return err
	}
	return s.writeItem(w, r.Context(), p.UserID, id)
}

// handleQueueEML: GET /api/v1/rules/queue/{id}/eml → the message as it is
// (or would be) sent.
func (s *Service) handleQueueEML(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	row, err := s.queueRow(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if row.CustodyID == "" && row.Kind != kindReply {
		return httpx.Conflict("No copy of this message is kept", nil)
	}
	if !isSendingKind(row.Kind) {
		// Capture, permanent delete: the kept original.
		raw, c, err := s.readCustody(r.Context(), p.UserID, row.CustodyID)
		if err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return httpx.Conflict("The kept copy of this message no longer exists", nil)
			}
			return httpx.Internal(err)
		}
		writeEML(w, c.Subject, raw)
		return nil
	}
	raw, _, err := s.buildOutgoing(r.Context(), row)
	if err != nil {
		return httpx.Conflict("The message can't be built. Check the addresses and text of the rule.", nil).WithDetail(err)
	}
	writeEML(w, row.Subject, raw)
	return nil
}

// restoreOutbound undoes (cancels) a rule job: a job that has not removed
// the source yet is cancelled; otherwise the kept copy is put back into the
// mailbox (original folder, flags and date). A redirect not sent yet is not
// sent; a copy not made yet is not made. Idempotent.
//
// The row is closed before the import (REVIEW-B #6): once the user asked for
// the message back, the worker never sends it, whatever happens to the
// import. An import that fails or is interrupted leaves the kept copy
// unrestored; Restore again (here, on the Captured page or by undo) or the
// worker (an interrupted one, resumeRestores) finishes it.
func (s *Service) restoreOutbound(ctx context.Context, userID, id string) (*obRow, error) {
	if err := s.lockRow(ctx, id); err != nil {
		return nil, err
	}
	defer s.release(id)
	r, err := s.loadOB(ctx, s.d.Store.R, userID, id)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, err
		}
		return nil, httpx.Internal(err)
	}
	if r.Status == mailapi.OutboundRestored {
		// Closed. A put-back that did not finish is finished now.
		if removesSource(r.Kind) && r.CustodyID != "" {
			if c, err := s.loadCustody(ctx, s.d.Store.R, userID, r.CustodyID); err == nil && c.RestoredAt == "" {
				if _, err := s.importCustody(ctx, userID, r.CustodyID); err != nil {
					return nil, err
				}
			}
		}
		return r, nil
	}
	if r.Status == mailapi.OutboundSending {
		return nil, httpx.Conflict("This item is being sent right now. Try again in a moment.", nil)
	}
	switch r.Kind {
	case kindCopy:
		if r.Stage == mailapi.StageDone {
			return nil, httpx.Conflict("The message was already copied; delete the copy instead", nil)
		}
		return r, s.closeRestored(ctx, r, "Cancelled; nothing was copied", false)
	case kindForward:
		if r.Stage == mailapi.StageSent || r.Stage == mailapi.StageDone {
			return nil, httpx.Conflict("This message was already forwarded; the original is still in the mailbox", nil)
		}
		return r, s.closeRestored(ctx, r, "Cancelled; the original stayed in the mailbox", false)
	case kindReply:
		if r.Stage == mailapi.StageSent || r.Stage == mailapi.StageDone {
			return nil, httpx.Conflict("This automatic reply was already sent; the original is still in the mailbox", nil)
		}
		return r, s.closeRestored(ctx, r, "Cancelled; no automatic reply was sent", false)
	}
	if r.Status == statusFailed || r.Status == statusSkipped {
		return nil, httpx.Conflict("The rule did not act on this message", nil)
	}
	removed := r.Stage == mailapi.StageSourceRemoved || r.Stage == mailapi.StageQueued || r.Stage == mailapi.StageSent || r.Stage == mailapi.StageDone
	if !removed {
		// The source is still in the mailbox (the removal is queued with the
		// stage change, so custody_saved means not removed). The kept copy
		// goes with the row, in the same transaction.
		if err := s.closeRestored(ctx, r, "Cancelled before the message was removed", true); err != nil {
			return nil, err
		}
		return r, nil
	}
	if err := s.closeRestored(ctx, r, "Put back into the mailbox", false); err != nil {
		return nil, err
	}
	if _, err := s.importCustody(ctx, userID, r.CustodyID); err != nil {
		return nil, err
	}
	return r, nil
}

// closeRestored marks a row restored (finished), conditional on the state
// it was read in: a row the worker moved meanwhile is not closed blindly.
// dropCopy deletes the row's kept copy in the same transaction (the blob
// after it).
func (s *Service) closeRestored(ctx context.Context, r *obRow, msg string, dropCopy bool) error {
	now := store.FormatTime(s.now())
	var blob string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE rule_outbound SET stage = 'done', status = 'restored', error = ?, error_class = '', send_started_at = NULL,
			updated_at = ? WHERE id = ? AND user_id = ? AND stage = ? AND status = ?`, msg, now, r.ID, r.UserID, r.Stage, r.Status)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errStop
		}
		if r.CustodyID == "" {
			return nil
		}
		if dropCopy {
			_ = tx.QueryRowContext(ctx, `SELECT blob_path FROM mail_custody WHERE id = ? AND user_id = ?`, r.CustodyID, r.UserID).Scan(&blob)
			_, err := tx.Exec(`DELETE FROM mail_custody WHERE id = ? AND user_id = ?`, r.CustodyID, r.UserID)
			return err
		}
		_, err = tx.Exec(`UPDATE mail_custody SET finished_at = ? WHERE id = ? AND user_id = ?`, now, r.CustodyID, r.UserID)
		return err
	})
	if errors.Is(err, errStop) {
		return httpx.Conflict("This item changed meanwhile. Look again and retry.", nil)
	}
	if err != nil {
		return httpx.Internal(err)
	}
	if blob != "" {
		if err := os.Remove(filepath.Join(s.blobDir(), blob)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("custody: remove blob", "id", r.CustodyID, "err", err)
		}
	}
	r.Stage, r.Status, r.Error, r.UpdatedAt = mailapi.StageDone, mailapi.OutboundRestored, msg, now
	return nil
}

// nextGeneration is the suffix number of the next Message-ID of a row
// ("<id>.<tag>.r<n>@domain").
func nextGeneration(outID string) int {
	local, _, _ := strings.Cut(outID, "@")
	i := strings.LastIndex(local, ".r")
	if i < 0 {
		return 1
	}
	n, err := strconv.Atoi(local[i+2:])
	if err != nil {
		return 1
	}
	return n + 1
}
