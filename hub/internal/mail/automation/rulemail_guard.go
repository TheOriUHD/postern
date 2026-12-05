package automation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"postern/hub/internal/store"
)

// Loop guards and self-healing of rule mail (docs/dev/rules/REVIEW-B.md #4,
// #5, #7).

// maxPosternHops: mail that other Postern Hubs' rules already sent on this
// many times is not sent on again (two Hubs redirecting to each other).
const maxPosternHops = 3

// sendRefusal is why a sending step (redirect, forward) must not act on a
// message ("" = it may): mail sent by a rule of this Hub, mail that went
// through too many other Postern rules, automatic mail (Auto-Submitted other
// than "no") and delivery reports (multipart/report, an empty Return-Path, a
// MAILER-DAEMON or postmaster sender). h are the message's headers: the
// stored subset on the new-mail path, the full header block in the worker.
func (s *Service) sendRefusal(ctx context.Context, h map[string][]string, from string) string {
	foreign, ours := s.posternHops(ctx, h["X-Postern-Id"])
	switch {
	case ours:
		return "Loop guard: this message was sent by a rule of this Hub"
	case foreign >= maxPosternHops:
		return fmt.Sprintf("Loop guard: this message was already sent on by %d other Postern rules", foreign)
	}
	if v := h["Auto-Submitted"]; len(v) > 0 {
		if a := strings.ToLower(strings.TrimSpace(v[0])); a != "" && a != "no" {
			return "Loop guard: automatic mail (Auto-Submitted: " + a + ") is not sent on"
		}
	}
	if isDaemonAddress(from) {
		return "Loop guard: delivery reports are not sent on"
	}
	if ct := strings.ToLower(strings.Join(h["Content-Type"], " ")); strings.Contains(ct, "multipart/report") {
		return "Loop guard: delivery reports are not sent on"
	}
	if rp := h["Return-Path"]; len(rp) > 0 && strings.TrimSpace(rp[0]) == "<>" {
		return "Loop guard: delivery reports are not sent on"
	}
	return ""
}

// tooManyHops: other Postern Hubs' rules already sent the message on
// maxPosternHops times.
func (s *Service) tooManyHops(ctx context.Context, values []string) bool {
	foreign, _ := s.posternHops(ctx, values)
	return foreign >= maxPosternHops
}

// isDaemonAddress: the sender of delivery reports.
func isDaemonAddress(addr string) bool {
	local, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(addr)), "@")
	return strings.HasPrefix(local, "mailer-daemon") || local == "postmaster"
}

// fullHeaders reads every header field of a message (canonical keys).
func fullHeaders(raw []byte) map[string][]string {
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
	return h
}

// normAddress is the form addresses are compared in by the loop guard:
// lower case, without a +tag (plus addressing), Gmail without dots.
func normAddress(a string) string {
	a = strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(a), "<>")))
	local, domain, ok := strings.Cut(a, "@")
	if !ok {
		return a
	}
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	if domain == "googlemail.com" {
		domain = "gmail.com"
	}
	if domain == "gmail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}
	return local + "@" + domain
}

// ownAddresses are the addresses of mailboxes (normAddress form): each
// mailbox's own address and every identity (alias) of it. mailboxIDs nil =
// every mailbox of the user.
func (s *Service) ownAddresses(ctx context.Context, userID string, mailboxIDs []string) map[string]bool {
	own := map[string]bool{}
	in := func(id string) bool { return mailboxIDs == nil || contains(mailboxIDs, id) }
	mbx := map[string]bool{}
	for _, id := range mailboxIDs {
		mbx[id] = true
	}
	if idents, err := s.core.Identities(ctx, userID); err == nil {
		for _, id := range idents {
			if in(id.MailboxID) {
				own[normAddress(id.Email)] = true
				mbx[id.MailboxID] = true
			}
		}
	}
	for id := range mbx {
		if e, err := s.core.MailboxEmail(ctx, userID, id); err == nil {
			own[normAddress(e)] = true
		}
	}
	return own
}

// requeueRecovered tries rows that failed with an auth error again once
// their mailbox works again (it synced after the failure), with a growing
// pause between automatic requeues of the same row (authRequeue).
func (s *Service) requeueRecovered(ctx context.Context) {
	rm := s.ruleMailCore()
	if rm == nil {
		return
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, user_id, mailbox_id, updated_at, auto_retries FROM rule_outbound
		WHERE status = 'needs_attention' AND error_class = 'auth' LIMIT 200`)
	if err != nil {
		return
	}
	type cand struct {
		id, user, mbx, updated string
		n                      int
	}
	var cs []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.id, &c.user, &c.mbx, &c.updated, &c.n) == nil {
			cs = append(cs, c)
		}
	}
	rows.Close()
	now := s.now()
	type mbxHealth struct {
		ok   bool
		last time.Time
	}
	health := map[string]mbxHealth{}
	requeued := false
	for _, c := range cs {
		failed, err := store.ParseTime(c.updated)
		if err != nil {
			continue
		}
		if now.Before(failed.Add(authRequeue[min(c.n, len(authRequeue)-1)])) {
			continue
		}
		h, known := health[c.mbx]
		if !known {
			h.ok, h.last = rm.MailboxHealth(ctx, c.user, c.mbx)
			health[c.mbx] = h
		}
		if !h.ok || !h.last.After(failed) {
			continue // not signed in again yet, or no sync since the failure
		}
		nowS := store.FormatTime(now)
		_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_outbound SET status = 'waiting', attempts = 0, error = '', error_class = '', next_attempt_at = ?,
				auto_retries = auto_retries + 1, updated_at = ? WHERE id = ? AND status = 'needs_attention' AND error_class = 'auth'`, nowS, nowS, c.id)
			return err
		})
		requeued = true
	}
	if requeued {
		s.kickRuleMail()
	}
}
