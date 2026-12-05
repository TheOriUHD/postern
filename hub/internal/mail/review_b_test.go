package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/mail/automation"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/providers/devmail"
	"postern/hub/internal/store"
)

// The reliability review of rule mail (docs/dev/rules/REVIEW-B.md), end to
// end: one test per finding (#10 is in providers/microsoft, #13 in
// automation). Same environment as rulemail_test.go.

func (r *rmEnv) custodyCount() int {
	r.t.Helper()
	var n int
	if err := r.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_custody WHERE user_id = ?`, userA).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *rmEnv) exec(q string, args ...any) {
	r.t.Helper()
	if err := r.d.Store.Tx(r.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rmEnv) jobOf(kind string) rmJob {
	r.t.Helper()
	for _, j := range r.jobs() {
		if j.Kind == kind {
			return j
		}
	}
	r.t.Fatalf("no %s job: %+v", kind, r.jobs())
	return rmJob{}
}

// crashAt returns hooks that kill the worker once cond holds (and keep it
// dead until the restart).
func crashAt(stage, send string) automation.RuleMailHooks {
	var mu sync.Mutex
	dead := false
	crash := func(cond bool) error {
		mu.Lock()
		defer mu.Unlock()
		if dead || cond {
			dead = true
			return errors.New("killed")
		}
		return nil
	}
	return automation.RuleMailHooks{
		BeforeStage: func(string, string) error { return crash(false) },
		AfterStage:  func(_, s string) error { return crash(stage != "" && s == stage) },
		BeforeSend:  func(string) error { return crash(send == "before") },
		AfterSend:   func(string) error { return crash(send == "after") },
	}
}

func bounceFor(id, pid, outID string) []byte {
	return []byte("From: Mail Delivery System <MAILER-DAEMON@dev.test>\r\nTo: " + nmMe + "\r\nSubject: Undelivered Mail Returned to Sender\r\n" +
		"Message-ID: <" + id + "@dev.test>\r\nDate: " + time.Now().Format(time.RFC1123Z) + "\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"b1\"\r\n\r\n--b1\r\nContent-Type: text/plain\r\n\r\n" +
		"Your message could not be delivered.\r\n--b1\r\nContent-Type: message/delivery-status\r\n\r\nReporting-MTA: dns; dev.test\r\n\r\n" +
		"Final-Recipient: rfc822; " + nmMe2 + "\r\nAction: failed\r\nStatus: 5.1.1\r\nDiagnostic-Code: smtp; 550 5.1.1 user unknown\r\n" +
		"--b1\r\nContent-Type: text/rfc822-headers\r\n\r\nFrom: " + nmMe + "\r\nMessage-ID: " + outID + "\r\nX-Postern-Id: " + pid + "\r\n--b1--\r\n")
}

// arriveReport delivers a delivery report (multipart/report) from rmShop.
func (r *rmEnv) arriveReport(subject string) string {
	r.t.Helper()
	r.seq++
	id := fmt.Sprintf("report-%d-%d@shop.test", time.Now().UnixNano(), r.seq)
	raw := "From: Ann <" + rmShop + ">\r\nTo: <" + nmMe + ">\r\nSubject: " + subject + "\r\nDate: " + time.Now().Format(time.RFC1123Z) +
		"\r\nMessage-ID: <" + id + ">\r\nMIME-Version: 1.0\r\nContent-Type: multipart/report; report-type=delivery-status; boundary=\"b1\"\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain\r\n\r\nNot delivered.\r\n--b1\r\nContent-Type: message/delivery-status\r\n\r\n" +
		"Reporting-MTA: dns; shop.test\r\n\r\nFinal-Recipient: rfc822; x@elsewhere.test\r\nAction: failed\r\nStatus: 5.1.1\r\n--b1--\r\n"
	r.box(nmMe, "INBOX").Append([]byte(raw), nil, time.Now())
	r.sync(r.mbxID)
	return id
}

// #1: the kept copy of a bounced redirect outlives the retention while the
// row waits for the user; Retry sends it again from that copy.
func TestReviewBRetentionKeepsBouncedCopy(t *testing.T) {
	r := newRMEnv(t)
	r.putSettings(func(st *mailapi.RuleSettings) { st.CustodyRetentionDays = 1 })
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.arrive("Bounces")
	r.drain()
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	r.box(nmMe, "INBOX").Append(bounceFor("bounce-r1", ds[0].Header.Get("X-Postern-Id"), ds[0].Header.Get("Message-ID")), nil, time.Now())
	r.sync(r.mbxID)
	r.drain()
	if q := r.queue(); q.Attention != 1 || q.Items[0].Bounce == nil {
		t.Fatalf("queue: %+v", q)
	}
	// Long after the retention and the bounce watch window: the user has
	// not decided yet, so the copy (and the row) stay.
	r.setOffset(40 * 24 * time.Hour)
	r.s.automation.CleanupRuleMail(r.ctx)
	if n := r.custodyCount(); n != 1 {
		t.Fatalf("kept copies: %d", n)
	}
	q := r.queue()
	if len(q.Items) != 1 {
		t.Fatalf("queue after cleanup: %+v", q)
	}
	r.post("/api/v1/rules/queue/"+q.Items[0].ID+"/retry", nil, 200)
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Errorf("resend: %d deliveries", n)
	}
	// Finished now: the copy expires one retention period later.
	r.setOffset(40*24*time.Hour + 15*24*time.Hour)
	r.s.automation.CleanupRuleMail(r.ctx)
	if n := r.custodyCount(); n != 0 {
		t.Errorf("kept copies after the resend expired: %d", n)
	}
}

// #14: copies that are kept (captures, here 1000 old ones) do not keep
// younger expired copies from being pruned.
func TestReviewBPruneNotStarved(t *testing.T) {
	r := newRMEnv(t)
	old := store.FormatTime(time.Now().Add(-300 * 24 * time.Hour))
	err := r.d.Store.Tx(r.ctx, func(tx *store.Tx) error {
		for i := 0; i < 1000; i++ {
			if _, err := tx.Exec(`INSERT INTO mail_custody(id, user_id, mailbox_id, kind, blob_path, sha256, size, created_at)
				VALUES (?, ?, ?, 'capture', 'none', '', 0, ?)`, fmt.Sprintf("cus_cap%04d", i), userA, r.mbxID, old); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`INSERT INTO mail_custody(id, user_id, mailbox_id, kind, blob_path, sha256, size, created_at)
			VALUES ('cus_expired', ?, ?, 'redirect_source', 'none', '', 0, ?)`, userA, r.mbxID, store.FormatTime(time.Now().Add(-100*24*time.Hour)))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r.s.automation.CleanupRuleMail(r.ctx)
	var n int
	_ = r.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_custody WHERE id = 'cus_expired'`).Scan(&n)
	if n != 0 {
		t.Error("the expired copy was not pruned")
	}
	if c := r.custodyCount(); c != 1000 {
		t.Errorf("captures: %d", c)
	}
}

// #2: a send interrupted by a crash is not sent again just because the Hub
// was down for a few minutes; the provider's Sent folder is asked (live,
// without a local sync) once the grace period has passed.
func TestReviewBInDoubtWaitsForSentFolder(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.setHooks(crashAt("", "after"))
	r.arrive("Interrupted")
	r.s.automation.DrainRuleMail(r.ctx)
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("deliveries: %d", n)
	}
	r.setHooks(automation.RuleMailHooks{})
	r.restart()
	r.setOffset(3 * time.Minute) // down for three minutes; Sent not synced
	r.drain()
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("sent again after a short downtime: %d deliveries", n)
	}
	if j := r.job(); j.Stage != mailapi.StageQueued {
		t.Fatalf("resolved too early: %+v", j)
	}
	r.setOffset(11 * time.Minute)
	r.drain()
	if n := len(r.deliveries()); n != 1 {
		t.Errorf("%d deliveries, want 1", n)
	}
	if j := r.job(); j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
		t.Errorf("job: %+v", j)
	}
	if n := r.box(nmMe, "Sent").Len(); n != 0 {
		t.Errorf("Sent folder has %d messages", n)
	}
}

// #3: a send that times out after the message was handed over is not
// retried as if it had failed. The Sent folder cannot tell (the copy stored
// before the send was never confirmed), so it waits for the user, whose
// Retry sends it again.
func TestReviewBSendTimeoutIsInDoubt(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.setHooks(automation.RuleMailHooks{SendTimeout: 2 * time.Second})
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate, r.entered = gate, make(chan struct{}, 1)
	r.mu.Unlock()
	r.arrive("Slow server")
	r.drain() // the send waits at the gate until the timeout
	j := r.job()
	if j.Stage != mailapi.StageQueued || j.Status != mailapi.OutboundWaiting || !strings.Contains(j.Error, "did not confirm") {
		t.Fatalf("after the timeout: %+v", j)
	}
	r.mu.Lock()
	r.gate = nil
	r.mu.Unlock()
	close(gate) // the server delivers it after all
	waitFor(t, func() bool { return len(r.deliveries()) == 1 })
	r.setOffset(5 * time.Minute)
	r.drain()
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("retried after a timeout: %d deliveries", n)
	}
	r.setOffset(11 * time.Minute)
	r.drain()
	j = r.job()
	if j.Status != mailapi.OutboundNeedsAttention || j.ErrorClass != "unconfirmed" || !strings.Contains(j.Error, "could not confirm") {
		t.Fatalf("not held for the user: %+v", j)
	}
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("%d deliveries", n)
	}
	if q := r.queue(); q.Attention != 1 || q.Items[0].ErrorClass != "unconfirmed" {
		t.Fatalf("queue: %+v", q)
	}
	r.post("/api/v1/rules/queue/"+j.ID+"/retry", nil, 200)
	r.drain()
	if n := len(r.deliveries()); n != 2 {
		t.Errorf("after Retry: %d deliveries", n)
	}
	if j := r.job(); j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
		t.Errorf("job: %+v", j)
	}
	if n := r.box(nmMe, "Sent").Len(); n != 0 {
		t.Errorf("Sent folder has %d messages", n)
	}
}

// #4: the Sent-copy cleanup leaves the copy the target delivered back into
// this mailbox alone; the loop guard compares addresses without case or
// +tag.
func TestReviewBCleanupKeepsDeliveredCopy(t *testing.T) {
	r := newRMEnv(t)
	local, domain, _ := strings.Cut(nmMe, "@")
	resp, b := r.do("POST", "/api/v1/rules", userA, map[string]any{"name": "Loop", "mode": "live", "mailboxIds": []string{r.mbxID},
		"steps": []any{map[string]any{"type": "redirect", "to": []string{strings.ToUpper(local) + "+rules@" + strings.ToUpper(domain)}}},
		"query": "from:shop.test"})
	if resp.StatusCode != 400 || !strings.Contains(string(b), "steps.0.to") {
		t.Errorf("plus address of this mailbox accepted: %d %s", resp.StatusCode, b)
	}

	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.setHooks(crashAt(mailapi.StageSent, ""))
	r.arrive("Comes back")
	r.s.automation.DrainRuleMail(r.ctx)
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	outID := trimBrackets(ds[0].Header.Get("Message-ID"))
	// The target forwards it back: the same message arrives in the inbox.
	r.mu.Lock()
	raw := r.got[0].Raw
	r.mu.Unlock()
	r.box(nmMe, "INBOX").Append(raw, nil, time.Now())
	r.sync(r.mbxID)
	r.setHooks(automation.RuleMailHooks{})
	r.restart()
	r.drain()
	if j := r.job(); j.Stage != mailapi.StageDone {
		t.Fatalf("job: %+v", j)
	}
	if !r.in("INBOX", outID) {
		t.Error("the delivered copy in the inbox was deleted")
	}
	if n := r.box(nmMe, "Sent").Len(); n != 0 {
		t.Errorf("Sent folder has %d messages", n)
	}
}

// #5: a copy that cannot be made waits for the user in the queue (Retry,
// Cancel) and does not hold another rule's removal of the same message.
func TestReviewBEveryKindHasAWayOut(t *testing.T) {
	r := newRMEnv(t)
	keep := r.folderID("Keep")
	r.rule("Copy", map[string]any{"type": "copy", "folderId": keep})
	r.rule("Capture", map[string]any{"type": "capture"})
	r.exec(`UPDATE mail_folders SET selectable = 0 WHERE id = ?`, keep) // gone at the server
	msgID := r.arrive("Copy fails")
	r.drain()
	cp, capJ := r.jobOf("copy"), r.jobOf("capture")
	if cp.Status != mailapi.OutboundNeedsAttention {
		t.Fatalf("copy: %+v", cp)
	}
	if capJ.Stage != mailapi.StageDone || r.in("INBOX", msgID) {
		t.Fatalf("the capture waited for the copy: %+v, in inbox %v", capJ, r.in("INBOX", msgID))
	}
	q := r.queue()
	if q.Attention != 1 || len(q.Items) != 1 || q.Items[0].Kind != "copy" {
		t.Fatalf("queue: %+v", q)
	}
	// Retry is accepted (the message is gone now, so it ends as failed and
	// leaves the queue); a capture that is done cannot be retried.
	r.post("/api/v1/rules/queue/"+cp.ID+"/retry", nil, 200)
	r.drain()
	if j := r.jobOf("copy"); j.Status != "failed" {
		t.Errorf("copy after retry: %+v", j)
	}
	if q := r.queue(); q.Attention != 0 || len(q.Items) != 0 {
		t.Errorf("queue after retry: %+v", q)
	}
	r.post("/api/v1/rules/queue/"+capJ.ID+"/retry", nil, 409)

	// Cancel: a copy waiting for the user is closed and never made.
	r.exec(`UPDATE mail_folders SET selectable = 0 WHERE id = ?`, keep)
	msg2 := r.arriveRaw("Ann <"+rmShop+">", "Copy fails again")
	r.drain()
	var cp2 rmJob
	for _, j := range r.jobs() {
		if j.Kind == "copy" && j.ID != cp.ID {
			cp2 = j
		}
	}
	if cp2.Status != mailapi.OutboundNeedsAttention {
		t.Fatalf("second copy: %+v", cp2)
	}
	var it mailapi.RuleOutboundItem
	_ = jsonUnmarshal(r.post("/api/v1/rules/queue/"+cp2.ID+"/restore", nil, 200), &it)
	if it.Status != mailapi.OutboundRestored {
		t.Errorf("cancelled copy: %+v", it)
	}
	r.exec(`UPDATE mail_folders SET selectable = 1 WHERE id = ?`, keep)
	r.setOffset(48 * time.Hour)
	r.drain()
	if r.in("Keep", msg2) {
		t.Error("a cancelled copy was made")
	}
}

// #5: a send that failed because the mailbox needed a sign-in is sent by
// itself once the mailbox works again.
func TestReviewBAuthFailureRequeues(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.arrive("Password changed")
	r.st.User(nmMe).SetPassword("changed")
	r.drain()
	j := r.job()
	if j.Status != mailapi.OutboundNeedsAttention || j.ErrorClass != "auth" {
		t.Fatalf("job: %+v", j)
	}
	r.drain()
	if n := len(r.deliveries()); n != 0 {
		t.Fatalf("sent while signed out: %d", n)
	}
	r.st.User(nmMe).SetPassword(devmail.DefaultPassword)
	time.Sleep(10 * time.Millisecond)
	r.exec(`UPDATE mail_mailboxes SET status = 'live' WHERE id = ?`, r.mbxID) // what a successful sign-in does
	r.sync(r.mbxID)
	r.drain()
	if n := len(r.deliveries()); n != 1 {
		t.Fatalf("not sent after the mailbox recovered: %d deliveries, job %+v", n, r.job())
	}
	if j := r.job(); j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundSent {
		t.Errorf("job: %+v", j)
	}
}

// #6: a restore interrupted after the row was closed never sends the
// message, and the worker finishes the import after the lease ran out.
func TestReviewBRestoreCrashSafe(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.stopSMTP()
	msgID := r.arrive("Put back, crash")
	j := r.failUntilAttention()
	off := r.offset
	r.setHooks(automation.RuleMailHooks{BeforeImport: func(string) error { return errors.New("killed") }})
	if resp, _ := r.do("POST", "/api/v1/rules/queue/"+j.ID+"/restore", userA, nil); resp.StatusCode < 400 {
		t.Fatalf("restore: %d", resp.StatusCode)
	}
	if j := r.job(); j.Status != mailapi.OutboundRestored {
		t.Fatalf("the row was not closed before the import: %+v", j)
	}
	r.setHooks(automation.RuleMailHooks{})
	r.restart()
	r.startSMTP()
	r.drain()
	if n := len(r.deliveries()); n != 0 {
		t.Fatalf("a cancelled redirect was sent: %d", n)
	}
	if r.in("INBOX", msgID) {
		t.Fatal("imported before the lease ran out")
	}
	r.setOffset(off + 6*time.Minute)
	r.drain()
	if n := countMsg(r, "INBOX", msgID); n != 1 {
		t.Fatalf("restored copies: %d", n)
	}
	// Restore again is harmless.
	r.post("/api/v1/rules/queue/"+j.ID+"/restore", nil, 200)
	if n := countMsg(r, "INBOX", msgID); n != 1 || len(r.deliveries()) != 0 {
		t.Errorf("after a second restore: %d copies, %d deliveries", n, len(r.deliveries()))
	}
}

// #7: sending steps leave automatic mail, delivery reports and mail that
// went through too many other Postern Hubs alone; a redirect keeps the
// other Hubs' ids so the next Hub can count.
func TestReviewBLoopGuards(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	refused := []struct {
		name, from string
		extra      []string
	}{
		{"auto-submitted", "Ann <" + rmShop + ">", []string{"Auto-Submitted: auto-replied"}},
		{"hops", "Ann <" + rmShop + ">", []string{"X-Postern-Id: hub-a/1", "X-Postern-Id: hub-b/2", "X-Postern-Id: hub-c/3"}},
		{"daemon", "MAILER-DAEMON@shop.test", nil},
		{"null return path", "Ann <" + rmShop + ">", []string{"Return-Path: <>"}},
	}
	for _, c := range refused {
		r.arriveRaw(c.from, "Refused "+c.name, c.extra...)
	}
	r.arriveReport("Refused report")
	r.drain()
	if n := len(r.deliveries()); n != 0 {
		t.Fatalf("%d refused messages were sent on", n)
	}
	guarded := 0
	for _, a := range r.stepActivity("redirect") {
		if a.Outcome == mailapi.OutcomeSkipped && strings.Contains(a.Detail, "Loop guard") && !a.Undoable {
			guarded++
		}
	}
	if guarded != len(refused)+1 {
		t.Errorf("loop-guard entries: %d of %d: %+v", guarded, len(refused)+1, r.stepActivity("redirect"))
	}
	// Decided on the new-mail path where the stored headers suffice: no job.
	for _, j := range r.jobs() {
		if j.Status != "skipped" {
			t.Errorf("job not skipped: %+v", j)
		}
	}
	if n := len(r.jobs()); n > 2 {
		t.Errorf("%d jobs for refused mail (only the header checks that need the full header may queue one)", n)
	}
	// Two other Hubs: still sent on, with their ids and ours.
	id := r.arriveRaw("Ann <"+rmShop+">", "Two hops", "X-Postern-Id: hub-a/1", "X-Postern-Id: hub-b/2")
	r.drain()
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	if ids := ds[0].Header["X-Postern-Id"]; len(ids) != 3 {
		t.Errorf("X-Postern-Id: %v", ids)
	}
	_ = id
}

// #8: a bounce that arrives before the cleanup of the Sent copy ran does
// not leave the row stuck: the cleanup runs, the row is done and waits
// for the user.
func TestReviewBBounceBeforeCleanup(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	r.setHooks(crashAt(mailapi.StageSent, ""))
	r.arrive("Bounces early")
	r.s.automation.DrainRuleMail(r.ctx)
	ds := r.deliveries()
	if len(ds) != 1 {
		t.Fatalf("deliveries: %d", len(ds))
	}
	r.setHooks(automation.RuleMailHooks{})
	r.restart()
	// The cleanup waits (as it does for a provider that files the Sent copy
	// itself); the bounce comes first.
	r.exec(`UPDATE rule_outbound SET next_attempt_at = ?`, store.FormatTime(time.Now().Add(time.Hour)))
	r.box(nmMe, "INBOX").Append(bounceFor("bounce-e1", ds[0].Header.Get("X-Postern-Id"), ds[0].Header.Get("Message-ID")), nil, time.Now())
	r.sync(r.mbxID)
	r.drain()
	if j := r.job(); j.Stage != mailapi.StageSent || j.Status != mailapi.OutboundNeedsAttention {
		t.Fatalf("bounce not recorded in stage sent: %+v", j)
	}
	r.setOffset(2 * time.Hour)
	r.drain()
	j := r.job()
	if j.Stage != mailapi.StageDone || j.Status != mailapi.OutboundNeedsAttention {
		t.Fatalf("job: %+v", j)
	}
	if n := r.box(nmMe, "Sent").Len(); n != 0 {
		t.Errorf("Sent folder has %d messages", n)
	}
	if q := r.queue(); q.Attention != 1 || q.Items[0].Bounce == nil {
		t.Errorf("queue: %+v", q)
	}
}

// #9: undo of a capture still works after its job row was pruned.
func TestReviewBUndoAfterRowPruned(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Capture", map[string]any{"type": "capture"})
	msgID := r.arrive("Undo later")
	r.drain()
	if r.in("INBOX", msgID) {
		t.Fatal("not captured")
	}
	var act *mailapi.RuleActivity
	for _, a := range r.stepActivity("capture") {
		if a.Undoable {
			a := a
			act = &a
		}
	}
	if act == nil {
		t.Fatalf("activity: %+v", r.activity())
	}
	r.setOffset(31 * 24 * time.Hour)
	r.s.automation.CleanupRuleMail(r.ctx)
	if n := len(r.jobs()); n != 0 {
		t.Fatalf("job row not pruned: %d", n)
	}
	r.post("/api/v1/rules/activity/"+act.ID+"/undo", nil, 200)
	if n := countMsg(r, "INBOX", msgID); n != 1 {
		t.Errorf("restored copies: %d", n)
	}
}

// #11: a job that ends (here: skipped by the full-header check) before
// the engine commits the activity row is not shown as done.
func TestReviewBActivityAdoptsEarlyOutcome(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Redirect", map[string]any{"type": "redirect", "to": []string{nmMe2}})
	var once sync.Once
	r.setHooks(automation.RuleMailHooks{BeforeActivityCommit: func() {
		once.Do(func() { r.s.automation.DrainRuleMail(context.WithoutCancel(r.ctx)) })
	}})
	// Content-Type is not among the stored headers: the worker refuses it.
	r.arriveReport("Early report")
	if j := r.job(); j.Status != "skipped" {
		t.Fatalf("job: %+v", j)
	}
	acts := r.stepActivity("redirect")
	if len(acts) != 1 || acts[0].Outcome != mailapi.OutcomeSkipped || acts[0].Undoable {
		t.Errorf("activity: %+v", acts)
	}
}

// #12: a cancel between the worker's read and its claim is seen by the
// worker: no kept copy is made for a cancelled job.
func TestReviewBCancelBeforeClaim(t *testing.T) {
	r := newRMEnv(t)
	r.rule("Capture", map[string]any{"type": "capture"})
	var once sync.Once
	r.setHooks(automation.RuleMailHooks{BeforeClaim: func(id string) {
		once.Do(func() {
			if resp, b := r.do("POST", "/api/v1/rules/queue/"+id+"/restore", userA, nil); resp.StatusCode != 200 {
				t.Errorf("cancel: %d %s", resp.StatusCode, b)
			}
		})
	}})
	msgID := r.arrive("Cancel me")
	r.drain()
	if j := r.job(); j.Status != mailapi.OutboundRestored {
		t.Errorf("job: %+v", j)
	}
	if n := r.custodyCount(); n != 0 {
		t.Errorf("orphan kept copies: %d", n)
	}
	if countMsg(r, "INBOX", msgID) != 1 {
		t.Error("the message left the inbox")
	}
}
