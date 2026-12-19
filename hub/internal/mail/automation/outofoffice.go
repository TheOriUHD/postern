package automation

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// The Hub's own out-of-office (mail/outofoffice.go): for a mailbox whose
// provider has no responder (plain IMAP without ManageSieve), mail-core
// calls AnswerOutOfOffice for new mail while the responder is on. The
// answers go through the rule mail queue like the reply step (autoreply.go):
// the same guards (no automated mail, lists, no-reply addresses, the
// mailbox itself, mail sent by a rule of this Hub), the mailbox's address,
// Auto-Submitted: auto-replied, In-Reply-To and References, the send
// limits and the Queue page. They show there as "Out of office".
//
// One answer per sender and mailbox every OutOfOfficeEvery, remembered in
// mail_out_of_office_replied (mail-core clears it when the settings change,
// so a new absence answers everyone again).

// OutOfOfficeEvery: at most one out-of-office answer per sender and mailbox
// in this window.
const OutOfOfficeEvery = 4 * 24 * time.Hour

// OutOfOfficeName is the rule name the answers carry in the queue.
const OutOfOfficeName = "Out of office"

// OutOfOfficeReply is what to answer with.
type OutOfOfficeReply struct {
	// Subject of the answer ("" = "Re: <their subject>").
	Subject string
	// Text is the plain-text message.
	Text string
	// Since: only mail received at or after this is answered (the start of
	// the range, and never mail older than a day or two that only now
	// reached Postern).
	Since time.Time
}

// AnswerOutOfOffice queues out-of-office answers for new messages of one
// mailbox (Inbox mail only). It returns how many were queued.
func (s *Service) AnswerOutOfOffice(ctx context.Context, userID, mailboxID string, messageIDs []string, o OutOfOfficeReply) (int, error) {
	if s.client() || s.ruleMailCore() == nil || len(messageIDs) == 0 || strings.TrimSpace(o.Text) == "" {
		return 0, nil
	}
	rms, err := s.core.RuleMessages(ctx, userID, messageIDs)
	if err != nil {
		return 0, err
	}
	now := s.now()
	queued := 0
	for i := range rms {
		rm := &rms[i]
		m := &rm.Message
		if m.MailboxID != mailboxID || !rm.InInbox || rm.InSpam || rm.InTrash || rm.Outgoing {
			continue
		}
		if at, err := time.Parse(time.RFC3339, rm.ReceivedAt); err == nil && at.Before(o.Since) {
			continue
		}
		key := "ooo:" + m.ID
		sc := &StepContext{UserID: userID, Message: rm, Key: key, Trigger: "newMail"}
		to := replyTarget(m)
		if why := s.replyRefusal(ctx, sc, to); why != "" {
			continue
		}
		ok, err := s.queueOutOfOffice(ctx, userID, sc, to, o, now)
		if err != nil {
			return queued, err
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.kickRuleMail()
	}
	return queued, nil
}

func (s *Service) queueOutOfOffice(ctx context.Context, userID string, sc *StepContext, to string, o OutOfOfficeReply, now time.Time) (bool, error) {
	m := &sc.Message.Message
	id, _ := jobIDs(userID, sc.Key)
	src := obSource{MessageIDHeader: m.MessageIDHeader, Subject: m.Subject, From: m.From, ReplyTo: m.ReplyTo, Seen: m.Seen,
		Flagged: m.Flagged, Answered: m.Answered, ReceivedAt: sc.Message.ReceivedAt, References: m.References}
	srcJSON, _ := json.Marshal(src)
	stepJSON, _ := json.Marshal(mailapi.RuleStep{Type: mailapi.StepReply, Text: o.Text})
	rcptJSON, _ := json.Marshal([]string{to})
	subject := strings.TrimSpace(o.Subject)
	if subject == "" {
		subject = replySubject(m.Subject)
	}
	outID := s.outMessageID(ctx, id, userID, m.MailboxID, 0)
	nowS := store.FormatTime(now)
	queued := false
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var x string
		if e := tx.QueryRowContext(ctx, `SELECT id FROM rule_outbound WHERE user_id = ? AND run_key = ?`, userID, sc.Key).Scan(&x); e == nil {
			return nil
		}
		if e := tx.QueryRowContext(ctx, `SELECT sender FROM mail_out_of_office_replied WHERE user_id = ? AND mailbox_id = ? AND sender = ?
			AND replied_at >= ?`, userID, m.MailboxID, to, store.FormatTime(now.Add(-OutOfOfficeEvery))).Scan(&x); e == nil {
			return nil
		}
		if _, err := tx.Exec(`INSERT INTO rule_outbound(id, user_id, run_key, kind, mailbox_id, rule_id, rule_name, message_id, source, step,
			recipients, subject, stage, status, custody_id, out_message_id, next_attempt_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
			id, userID, sc.Key, kindReply, m.MailboxID, OutOfOfficeName, m.ID, string(srcJSON), string(stepJSON), string(rcptJSON),
			clip(subject, 900), mailapi.StagePending, mailapi.OutboundWaiting, outID, nowS, nowS, nowS); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO mail_out_of_office_replied(user_id, mailbox_id, sender, replied_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id, mailbox_id, sender) DO UPDATE SET replied_at = excluded.replied_at`, userID, m.MailboxID, to, nowS); err != nil {
			return err
		}
		queued = true
		return nil
	})
	return queued, err
}
