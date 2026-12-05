package automation

import (
	"context"
	"encoding/json"
	"errors"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// Automatic replies (RULES-PLAN §3.5, docs/dev/rules/PHASE-C.md): the step
// `reply {text, keepSentCopy}` goes through the rule mail queue like a
// forward, but needs neither the body nor a kept copy: everything the reply
// is built from (sender, subject, Message-ID, References) is in the stored
// row. The runner inserts the row; the fast lane reads the full header
// block once (the stored subset lacks X-Postern-Id and Return-Path) and
// moves it to `queued`; the send lane takes it from there (limits, breaker,
// in-doubt handling, Queue page).
//
//	reply: pending → queued → sent → done
//
// Guards on the new-mail path, from the stored row and headers:
// never to mail sent by a rule of this Hub, automated mail (Auto-Submitted,
// Precedence bulk/list/junk, X-Auto-Response-Suppress), mailing lists
// (List-*), no-reply style addresses, the mailbox itself or mail without a
// sender, and at most one reply per sender per mailbox in 24 hours
// (durable: counted from rule_outbound inside the insert's transaction).
// The worker checks the full headers again (replyCheck) before queuing.

// replyWindow: one automatic reply per sender and mailbox in this window.
var replyWindow = 24 * time.Hour

// noReplyLocal matches local parts of addresses that must never get an
// automatic reply (MailManager's list plus list-manager conventions).
var noReplyLocal = regexp.MustCompile(`(?i)((^|[._+-])(no[-_.]?reply|do[-_.]?not[-_.]?reply|mailer[-_.]?daemon|postmaster|bounces?|listserv|majordomo)([._+-]|$)|^owner-|-(request|owner|bounces?)$)`)

// isNoReplyAddress reports addresses of machines, not people.
func isNoReplyAddress(addr string) bool {
	local, _, ok := strings.Cut(strings.TrimSpace(addr), "@")
	if !ok || local == "" {
		return true
	}
	return noReplyLocal.MatchString(local)
}

// replyTarget is who an automatic reply goes to: the first Reply-To, else
// From (lowercased).
func replyTarget(m *mailapi.Message) string {
	for _, a := range m.ReplyTo {
		if e := strings.TrimSpace(a.Email); e != "" {
			return strings.ToLower(e)
		}
	}
	return strings.ToLower(strings.TrimSpace(m.From.Email))
}

func replySubject(subject string) string {
	l := strings.ToLower(strings.TrimSpace(subject))
	if strings.HasPrefix(l, "re:") {
		return subject
	}
	return "Re: " + strings.TrimSpace(subject)
}

// isAutomatedMail: RFC 3834 and list headers (rulematch.IsAutomated), any
// other List-* header, and X-Auto-Response-Suppress asking for no
// automatic replies.
func isAutomatedMail(h map[string][]string) bool {
	if rulematch.IsAutomated(&rulematch.Input{Headers: h}) {
		return true
	}
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "list-") {
			return true
		}
	}
	for _, v := range h["X-Auto-Response-Suppress"] {
		for _, f := range strings.Split(v, ",") {
			switch strings.ToLower(strings.TrimSpace(f)) {
			case "all", "oof", "autoreply":
				return true
			}
		}
	}
	return false
}

// replyRefusal is why a message gets no automatic reply ("" = it may).
func (s *Service) replyRefusal(ctx context.Context, sc *StepContext, to string) string {
	m := &sc.Message.Message
	switch {
	case s.carriesOurID(ctx, sc.Message.Headers["X-Postern-Id"]):
		return "Loop guard: this message was sent by a rule of this Hub"
	case s.tooManyHops(ctx, sc.Message.Headers["X-Postern-Id"]):
		return "Loop guard: this message already went through other Postern rules"
	case sc.Message.Outgoing:
		return "No automatic reply to mail sent from this mailbox"
	case to == "":
		return "The message has no sender to reply to"
	case isAutomatedMail(sc.Message.Headers):
		return "No automatic reply to automated mail or mailing lists"
	case isNoReplyAddress(to) || (m.From.Email != "" && isNoReplyAddress(m.From.Email)):
		return "No automatic reply to a no-reply address"
	}
	if s.ownAddresses(ctx, sc.UserID, []string{m.MailboxID})[normAddress(to)] {
		return "Loop guard: the sender is this mailbox"
	}
	return ""
}

// enqueueReply is the runner of the reply step.
func (s *Service) enqueueReply(ctx context.Context, sc *StepContext) StepResult {
	if sc.Device || s.client() {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: detailHubOnly}
	}
	if s.ruleMailCore() == nil {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: detailNotAvailable}
	}
	m := &sc.Message.Message
	to := replyTarget(m)
	if why := s.replyRefusal(ctx, sc, to); why != "" {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: why}
	}
	id, _ := jobIDs(sc.UserID, sc.Key)
	src := obSource{MessageIDHeader: m.MessageIDHeader, Subject: m.Subject, From: m.From, ReplyTo: m.ReplyTo, Seen: m.Seen,
		Flagged: m.Flagged, Answered: m.Answered, ReceivedAt: sc.Message.ReceivedAt, References: m.References}
	srcJSON, _ := json.Marshal(src)
	stepJSON, _ := json.Marshal(sc.Step)
	rcptJSON, _ := json.Marshal([]string{to})
	outID := s.outMessageID(ctx, id, sc.UserID, m.MailboxID, 0)
	now := s.now()
	nowS := store.FormatTime(now)
	var existing, dup string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		// A re-run of the same evaluation finds its own row.
		if e := tx.QueryRowContext(ctx, `SELECT id FROM rule_outbound WHERE user_id = ? AND run_key = ?`, sc.UserID, sc.Key).Scan(&existing); e == nil {
			return nil
		}
		// Once per sender per mailbox in replyWindow: the check and the
		// insert share the write transaction, so two messages of the same
		// batch cannot both pass.
		if e := tx.QueryRowContext(ctx, `SELECT id FROM rule_outbound WHERE user_id = ? AND mailbox_id = ? AND kind = 'reply'
			AND created_at >= ? AND recipients = ? AND status NOT IN ('failed', 'skipped', 'restored') LIMIT 1`,
			sc.UserID, m.MailboxID, store.FormatTime(now.Add(-replyWindow)), string(rcptJSON)).Scan(&dup); e == nil {
			return nil
		}
		_, err := tx.Exec(`INSERT INTO rule_outbound(id, user_id, run_key, kind, mailbox_id, rule_id, rule_name, message_id, source, step,
			recipients, subject, stage, status, custody_id, out_message_id, next_attempt_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
			id, sc.UserID, sc.Key, kindReply, m.MailboxID, sc.Rule.ID, sc.Rule.Name, m.ID, string(srcJSON), string(stepJSON), string(rcptJSON),
			clip(replySubject(m.Subject), 900), mailapi.StagePending, mailapi.OutboundWaiting, outID, nowS, nowS, nowS)
		return err
	})
	if err != nil {
		return StepResult{Outcome: mailapi.OutcomeFailed, Detail: "Could not queue the reply: " + err.Error()}
	}
	if dup != "" {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: "Already replied to " + to + " in the last 24 hours"}
	}
	s.kickRuleMail()
	if existing != "" {
		id = existing
	}
	return StepResult{Detail: "Queued (" + id + ")"}
}

// replyCheck runs the reply guards on the full header block of the source
// ("" = may reply). A source that is gone or unreadable is no reason to hold
// the reply: the stored headers passed the guards already.
func (s *Service) replyCheck(ctx context.Context, raw []byte) string {
	if s.carriesOurID(ctx, headerValues(raw, "X-Postern-Id")) {
		return "Loop guard: this message was sent by a rule of this Hub"
	}
	if s.tooManyHops(ctx, headerValues(raw, "X-Postern-Id")) {
		return "Loop guard: this message already went through other Postern rules"
	}
	if rp := headerValues(raw, "Return-Path"); len(rp) > 0 && strings.TrimSpace(rp[0]) == "<>" {
		return "No automatic reply to a delivery report"
	}
	h := map[string][]string{}
	head, _ := splitMessage(raw)
	for _, f := range parseFields(head) {
		if f.name == "" {
			continue
		}
		k := canonicalHeader(f.name)
		if _, ok := h[k]; !ok {
			h[k] = headerValues(raw, k)
		}
	}
	if isAutomatedMail(h) {
		return "No automatic reply to automated mail or mailing lists"
	}
	if ct := strings.ToLower(strings.Join(h["Content-Type"], " ")); strings.Contains(ct, "multipart/report") {
		return "No automatic reply to a delivery report"
	}
	return ""
}

// stageReplyCheck: pending → queued for a reply, after the full-header check.
func (s *Service) stageReplyCheck(ctx context.Context, r *obRow) error {
	rctx, cancel := context.WithTimeout(ctx, sendTimeout)
	raw, err := s.ruleMailCore().MessageSource(rctx, r.UserID, r.MessageID)
	cancel()
	if err == nil {
		if why := s.replyCheck(ctx, raw); why != "" {
			return s.finish(ctx, r, statusSkipped, why, mailapi.OutcomeSkipped)
		}
	} else if ctx.Err() != nil {
		return errStop
	} else if !errors.Is(err, mailapi.ErrNotFound) {
		return s.fail(ctx, r, err)
	}
	if err := s.transition(ctx, r, mailapi.StageQueued, mailapi.OutboundWaiting, "error = '', error_class = ''"); err != nil {
		return err
	}
	s.wakeSiblings(ctx, r)
	return nil
}

// buildReply builds an automatic reply from the row (RFC 3834: In-Reply-To,
// References, Auto-Submitted: auto-replied).
func buildReply(from mailapi.Address, r *obRow, posternID, userAgent string, date time.Time) ([]byte, error) {
	to := make([]mailapi.Address, 0, len(r.Recipients))
	for _, a := range r.Recipients {
		to = append(to, mailapi.Address{Email: a})
	}
	m := &mimebuild.Message{
		From: from, To: to, Subject: r.Subject, Date: date, MessageID: r.OutMessageID, UserAgent: userAgent, Text: r.Step.Text,
		Headers: [][2]string{{"Auto-Submitted", "auto-replied"}, {"X-Auto-Response-Suppress", "All"}, {"X-Postern-Id", posternID}},
	}
	if r.RuleID != "" {
		m.Headers = append(m.Headers, [2]string{"X-Postern-Rule", r.RuleID})
	}
	if orig := strings.Trim(r.Source.MessageIDHeader, "<> "); orig != "" {
		m.InReplyTo = orig
		refs := make([]string, 0, len(r.Source.References)+1)
		for _, x := range r.Source.References {
			if x = strings.Trim(x, "<> "); x != "" && x != orig {
				refs = append(refs, x)
			}
		}
		m.References = mimebuild.CapReferences(append(refs, orig), mimebuild.MaxReferences)
	}
	return mimebuild.Build(m)
}

func canonicalHeader(name string) string { return textproto.CanonicalMIMEHeaderKey(name) }
