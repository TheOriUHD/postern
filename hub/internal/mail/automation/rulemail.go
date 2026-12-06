package automation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Rule mail (RULES-PLAN.md §3.3-3.6, docs/dev/rules/PHASE-B.md): the steps
// that keep, remove, copy and send mail. Their runners only write a row to
// rule_outbound (fast, on the new-mail path) and kick the worker here. The
// worker walks each row through its stages, every transition one durable
// conditional UPDATE:
//
//	redirect: pending → custody_saved → source_removed → queued → sent → done
//	forward:  pending → custody_saved → queued → sent → done
//	capture, delete {permanent}: pending → custody_saved → source_removed → done
//	copy:     pending → done
//
// Two lanes keep removal fast: the fast lane (pending → … → queued: read the
// message, keep a verified copy, remove the source) never waits for a send;
// the send lane (queued → sent → done) runs one goroutine per mailbox. A
// reconciler at start and a periodic tick resume every unfinished row from
// its stage, so nothing needs the user after a crash or restart. A failed
// send never puts the message back by itself: after the retries (1 m, 5 m,
// 30 m, 2 h, 6 h) the row waits for the user (Retry, Change recipient,
// Restore to mailbox, Download .eml).

// Job kinds (rule_outbound.kind).
const (
	kindRedirect = "redirect"
	kindForward  = "forward"
	kindReply    = "reply"
	kindCapture  = "capture"
	kindDelete   = "delete"
	kindCopy     = "copy"
)

// Internal final statuses of rows that are not sending items.
const (
	statusDone    = "done"
	statusFailed  = "failed"
	statusSkipped = "skipped"
)

// Error classes (protocol RuleOutboundItem.errorClass).
const (
	errTemporary = "temporary"
	errAuth      = "auth"
	errRejected  = "rejected"
	errLimit     = "limit"
	errBreaker   = "breaker"
	// errUnconfirmed: a send was interrupted and whether it went out could
	// not be established (REVIEW-B #2/#3); the row waits for the user.
	errUnconfirmed = "unconfirmed"
)

// Alert kinds raised through Service.RaiseAlert (protocol AlertKind).
const (
	AlertSendingPaused       = "sending_paused"
	AlertQueueNeedsAttention = "queue_needs_attention"
	AlertMailboxNeedsSignin  = "mailbox_needs_signin"
)

// AlertDetail is what RaiseAlert reports (protocol Alert).
type AlertDetail struct {
	Message    string
	MailboxID  string
	RuleID     string
	OutboundID string
}

var (
	// retryDelays: after the last one the row waits for the user.
	retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

	ruleMailTick  = 15 * time.Second
	ruleMailClean = time.Hour
	// inDoubtGrace: a send whose outcome is unknown (interrupted by a crash,
	// a timeout or a lost connection after the message was handed over) is
	// looked for in the provider's Sent folder this long after it started,
	// before anything else happens: longer than a send can take (sendTimeout)
	// plus the time providers take to file the sent copy.
	inDoubtGrace = 10 * time.Minute
	// inDoubtRecheck: how often the Sent folder is asked again while the
	// lookup itself fails; inDoubtMax: after this long without an answer the
	// row waits for the user (asking is better than a duplicate).
	inDoubtRecheck = 5 * time.Minute
	inDoubtMax     = 6 * time.Hour
	// sentCopyWait: how long the cleanup looks for the provider's automatic
	// Sent copy of a redirect before giving up.
	sentCopyWait = 10 * time.Minute
	// orderWait: removal waits for other jobs of the same message that still
	// need to read it.
	orderWait   = 2 * time.Second
	sendTimeout = 3 * time.Minute
	// fastWorkers bounds concurrent fast-lane jobs.
	fastWorkers = 4
	// outboundKeep: finished rows are kept this long (Queue page, limits).
	outboundKeep = 30 * 24 * time.Hour
	// authRequeue: a row that failed with an auth error is tried again by
	// itself when its mailbox works again (synced after the failure), at
	// most this often (by the number of automatic requeues so far): a
	// mailbox whose sync works while sending keeps failing does not loop.
	authRequeue = []time.Duration{0, 15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour}
	// restoreLease: a restore (import of a kept copy) that has not finished
	// after this long was interrupted; it is resumed.
	restoreLease = 5 * time.Minute
)

// errWait: the row was rescheduled; errStop: processing of the row ends
// for now (finished, or a test hook simulated a crash).
var (
	errWait = errors.New("rule mail: waiting")
	errStop = errors.New("rule mail: stop")
)

// RuleMailHooks are test hooks (package mail's integration tests).
type RuleMailHooks struct {
	// BeforeStage runs before a row's stage is worked on; an error skips the
	// row (a dead process does nothing).
	BeforeStage func(outboundID, stage string) error
	// AfterStage runs after every persisted stage transition; an error
	// stops the row's processing at once, as a crash would.
	AfterStage func(outboundID, stage string) error
	// BeforeSend runs just before the provider Send (after send_started_at
	// was persisted); an error stops processing as a crash would.
	BeforeSend func(outboundID string) error
	// AfterSend runs after the provider accepted the message and before
	// that is recorded; an error stops processing as a crash would (the send
	// is then in doubt at the next start).
	AfterSend func(outboundID string) error
	// BeforeClaim runs when the worker picked a due row, before it claims
	// it (a user action may change the row in between).
	BeforeClaim func(outboundID string)
	// BeforeImport runs before a kept copy is imported (restore); an error
	// stops there as a crash would (the restore lease stays).
	BeforeImport func(custodyID string) error
	// BeforeActivityCommit runs after the step runners of a batch and before
	// its activity rows are committed.
	BeforeActivityCommit func()
	// SendTimeout replaces sendTimeout (0 = default).
	SendTimeout time.Duration
}

// ruleMailState is the worker's in-memory state (lost on restart by design:
// the rows carry everything needed to resume).
type ruleMailState struct {
	mu        sync.Mutex
	busy      map[string]bool // rows being processed
	sendBusy  map[string]bool // mailboxes with a running send lane
	kick      chan struct{}
	fastSem   chan struct{}
	hubTag    string
	hooks     RuleMailHooks
	bouncing  bool
	restoring bool
	wg        sync.WaitGroup
	// recent: users with rule mail sent recently (bounce watch), with the
	// time it was checked.
	recent map[string]recentEntry
}

type recentEntry struct {
	yes bool
	at  time.Time
}

func newRuleMailState() ruleMailState {
	return ruleMailState{busy: map[string]bool{}, sendBusy: map[string]bool{}, kick: make(chan struct{}, 1),
		fastSem: make(chan struct{}, fastWorkers), recent: map[string]recentEntry{}}
}

// SetRuleMailHooks installs test hooks.
func (s *Service) SetRuleMailHooks(h RuleMailHooks) {
	s.rm.mu.Lock()
	s.rm.hooks = h
	s.rm.mu.Unlock()
}

// SetNow replaces the clock (tests).
func (s *Service) SetNow(now func() time.Time) { s.now = now }

func (s *Service) hooks() RuleMailHooks {
	s.rm.mu.Lock()
	defer s.rm.mu.Unlock()
	return s.rm.hooks
}

func (s *Service) kickRuleMail() {
	select {
	case s.rm.kick <- struct{}{}:
	default:
	}
}

// ruleMailCore is mail-core's rule mail interface (nil when Core does not
// implement it, e.g. some test fakes).
func (s *Service) ruleMailCore() mailapi.RuleMail {
	rm, _ := s.core.(mailapi.RuleMail)
	return rm
}

// ─── rows ───

type obSource struct {
	FolderID        string            `json:"folderId,omitempty"`
	Seen            bool              `json:"seen,omitempty"`
	Flagged         bool              `json:"flagged,omitempty"`
	Answered        bool              `json:"answered,omitempty"`
	MessageIDHeader string            `json:"messageIdHeader,omitempty"`
	Subject         string            `json:"subject,omitempty"`
	From            mailapi.Address   `json:"from"`
	ReplyTo         []mailapi.Address `json:"replyTo,omitempty"`
	ReceivedAt      string            `json:"receivedAt,omitempty"`
	// References of the source (automatic replies).
	References []string `json:"references,omitempty"`
}

type obRow struct {
	ID, UserID, RunKey, Kind, MailboxID, RuleID, RuleName, MessageID string
	Source                                                           obSource
	Step                                                             mailapi.RuleStep
	Recipients                                                       []string
	Subject                                                          string
	Stage, Status, CustodyID, OutMessageID                           string
	Attempts                                                         int
	NextAttemptAt                                                    string
	SendStartedAt, SentAt, BounceAt                                  string
	SentRef                                                          string
	ErrorClass, Error, BounceReason                                  string
	CreatedAt, UpdatedAt                                             string
	AutoRetries                                                      int
}

const obCols = `id, user_id, run_key, kind, mailbox_id, rule_id, rule_name, message_id, source, step, recipients, subject, stage, status,
	custody_id, out_message_id, attempts, next_attempt_at, send_started_at, sent_at, sent_ref, error_class, error, bounce_at, bounce_reason,
	created_at, updated_at, auto_retries`

func scanOB(sc interface{ Scan(...any) error }) (*obRow, error) {
	var r obRow
	var src, step, rcpts string
	var started, sent, bounce sql.NullString
	if err := sc.Scan(&r.ID, &r.UserID, &r.RunKey, &r.Kind, &r.MailboxID, &r.RuleID, &r.RuleName, &r.MessageID, &src, &step, &rcpts,
		&r.Subject, &r.Stage, &r.Status, &r.CustodyID, &r.OutMessageID, &r.Attempts, &r.NextAttemptAt, &started, &sent, &r.SentRef,
		&r.ErrorClass, &r.Error, &bounce, &r.BounceReason, &r.CreatedAt, &r.UpdatedAt, &r.AutoRetries); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(src), &r.Source)
	_ = json.Unmarshal([]byte(step), &r.Step)
	_ = json.Unmarshal([]byte(rcpts), &r.Recipients)
	r.SendStartedAt, r.SentAt, r.BounceAt = started.String, sent.String, bounce.String
	return &r, nil
}

func (s *Service) loadOB(ctx context.Context, q querier, userID, id string) (*obRow, error) {
	r, err := scanOB(q.QueryRowContext(ctx, `SELECT `+obCols+` FROM rule_outbound WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, mailapi.ErrNotFound
	}
	return r, err
}

func isSendingKind(k string) bool { return k == kindRedirect || k == kindForward || k == kindReply }
func removesSource(k string) bool { return k == kindRedirect || k == kindCapture || k == kindDelete }

func custodyKindOf(k string) string {
	switch k {
	case kindRedirect:
		return mailapi.CustodyRedirectSource
	case kindForward:
		return mailapi.CustodyOutgoing
	case kindDelete:
		return mailapi.CustodyDeleted
	}
	return mailapi.CustodyCapture
}

// jobIDs derives the row and custody ids from the step key: a re-run of the
// same evaluation finds the same row.
func jobIDs(userID, key string) (rowID, custodyID string) {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	enc := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
	return "rob_" + enc, "cus_" + enc
}

// hubTag identifies this Hub in X-Postern-Id (random, kept in kv).
func (s *Service) hubTag(ctx context.Context) string {
	s.rm.mu.Lock()
	tag := s.rm.hubTag
	s.rm.mu.Unlock()
	if tag != "" {
		return tag
	}
	const key = "rules:hub_tag"
	tag, err := s.d.Store.GetKV(ctx, key)
	if err != nil || tag == "" {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		tag = hex.EncodeToString(b)
		if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			// Another caller may have written it meanwhile: keep the first.
			var cur string
			if e := tx.QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&cur); e == nil && cur != "" {
				tag = cur
				return nil
			}
			return store.SetKV(tx, key, tag)
		}); err != nil {
			s.log.Warn("rules: store hub tag", "err", err)
		}
	}
	s.rm.mu.Lock()
	if s.rm.hubTag == "" {
		s.rm.hubTag = tag
	}
	tag = s.rm.hubTag
	s.rm.mu.Unlock()
	return tag
}

// posternID is the X-Postern-Id of a rule mail.
func (s *Service) posternID(ctx context.Context, rowID string) string {
	return s.hubTag(ctx) + "/" + rowID
}

// carriesOurID reports whether header values contain this Hub's
// X-Postern-Id (mail sent by a rule of this Hub).
func (s *Service) carriesOurID(ctx context.Context, values []string) bool {
	_, ours := s.posternHops(ctx, values)
	return ours
}

// posternHops counts the X-Postern-Id values of other Hubs (each one is a
// rule that already sent the message on) and reports whether one is ours.
func (s *Service) posternHops(ctx context.Context, values []string) (foreign int, ours bool) {
	tag := s.hubTag(ctx) + "/"
	for _, v := range values {
		v = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), "<>"))
		switch {
		case v == "":
		case strings.HasPrefix(v, tag):
			ours = true
		default:
			foreign++
		}
	}
	return foreign, ours
}

// ─── runners ───

// registerRuleMailSteps installs the phase B runners. They run on the Hub
// only: device engines never reach them (rulematch.IsHubOnly), and refuse
// if they do.
func (s *Service) registerRuleMailSteps() {
	for key, kind := range map[string]string{
		mailapi.StepRedirect: kindRedirect, mailapi.StepForward: kindForward, mailapi.StepCapture: kindCapture,
		rulematch.KeyDeletePermanent: kindDelete, mailapi.StepCopy: kindCopy, mailapi.StepReply: kindReply,
	} {
		kind := kind
		s.RegisterStep(key, StepRunnerFunc(func(ctx context.Context, sc *StepContext) StepResult { return s.enqueueRuleMail(ctx, sc, kind) }))
	}
}

func (s *Service) enqueueRuleMail(ctx context.Context, sc *StepContext, kind string) StepResult {
	if kind == kindReply {
		return s.enqueueReply(ctx, sc)
	}
	if sc.Device || s.client() {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: detailHubOnly}
	}
	if s.ruleMailCore() == nil {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: detailNotAvailable}
	}
	m := &sc.Message.Message
	if isSendingKind(kind) {
		// Loop guards on the stored headers (checked again on the full header
		// block by the worker): no rule mail of this Hub, no mail that went
		// through too many other Postern rules, no automatic mail and no
		// delivery reports. The step is skipped, not run: the message stays
		// where it is and later rules still run for it.
		if why := s.sendRefusal(ctx, sc.Message.Headers, m.From.Email); why != "" {
			return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: why}
		}
		own := s.ownAddresses(ctx, sc.UserID, []string{m.MailboxID})
		for _, to := range sc.Step.To {
			if own[normAddress(to)] {
				return StepResult{Outcome: mailapi.OutcomeFailed, Detail: "Loop guard: " + to + " is an address of the mailbox this message is in"}
			}
		}
	}
	id, cusID := jobIDs(sc.UserID, sc.Key)
	if kind == kindCopy {
		cusID = ""
	}
	src := obSource{MessageIDHeader: m.MessageIDHeader, Subject: m.Subject, From: m.From, ReplyTo: m.ReplyTo, Seen: m.Seen,
		Flagged: m.Flagged, Answered: m.Answered, ReceivedAt: sc.Message.ReceivedAt}
	if folder := s.sourceFolder(ctx, sc.UserID, sc.Message); folder != "" {
		src.FolderID = folder
	}
	subject := m.Subject
	var rcpts []string
	outID := ""
	switch kind {
	case kindRedirect:
		subject = redirectSubject(m.Subject, sc.Step)
		rcpts = sc.Step.To
	case kindForward:
		subject = forwardSubject(m.Subject)
		rcpts = sc.Step.To
	}
	if isSendingKind(kind) {
		outID = s.outMessageID(ctx, id, sc.UserID, m.MailboxID, 0)
	}
	srcJSON, _ := json.Marshal(src)
	stepJSON, _ := json.Marshal(sc.Step)
	rcptJSON, _ := json.Marshal(nonNilStrings(rcpts))
	now := store.FormatTime(s.now())
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR IGNORE INTO rule_outbound(id, user_id, run_key, kind, mailbox_id, rule_id, rule_name, message_id, source, step,
			recipients, subject, stage, status, custody_id, out_message_id, next_attempt_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, sc.UserID, sc.Key, kind, m.MailboxID, sc.Rule.ID, sc.Rule.Name, m.ID, string(srcJSON), string(stepJSON), string(rcptJSON),
			clip(subject, 900), mailapi.StagePending, mailapi.OutboundWaiting, cusID, outID, now, now, now)
		return err
	})
	if err != nil {
		return StepResult{Outcome: mailapi.OutcomeFailed, Detail: "Could not queue the action: " + err.Error()}
	}
	s.kickRuleMail()
	res := StepResult{Detail: "Queued (" + id + ")", Gone: removesSource(kind)}
	switch kind {
	case kindRedirect, kindCapture, kindDelete:
		res.Undo = &mailapi.RuleUndo{OutboundID: id, CustodyID: cusID}
	}
	return res
}

// sourceFolder is the folder a message is restored to: the inbox when it
// is in the inbox, else its first folder.
func (s *Service) sourceFolder(ctx context.Context, userID string, rm *mailapi.RuleMessage) string {
	m := &rm.Message
	if rm.InInbox {
		if id, _, err := s.core.FolderByRole(ctx, userID, m.MailboxID, provider.RoleInbox); err == nil {
			return id
		}
	}
	if len(m.FolderIDs) > 0 {
		return m.FolderIDs[0]
	}
	return ""
}

// outMessageID is the Message-ID of a rule mail (n > 0 after a change of
// recipients, so receivers do not drop it as a duplicate).
func (s *Service) outMessageID(ctx context.Context, rowID, userID, mailboxID string, n int) string {
	domain := "postern.invalid"
	if email, err := s.core.MailboxEmail(ctx, userID, mailboxID); err == nil {
		if _, d, ok := strings.Cut(email, "@"); ok && d != "" {
			domain = strings.ToLower(d)
		}
	}
	local := strings.TrimPrefix(rowID, "rob_") + "." + s.hubTag(ctx)
	if n > 0 {
		local += fmt.Sprintf(".r%d", n)
	}
	return local + "@" + domain
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// ─── the worker ───

// runRuleMailLoop resumes unfinished rows, then processes due rows when
// kicked and every ruleMailTick, and prunes hourly.
func (s *Service) runRuleMailLoop(ctx context.Context) {
	if s.client() || s.ruleMailCore() == nil {
		return
	}
	s.ReconcileRuleMail(ctx)
	tick := time.NewTicker(ruleMailTick)
	defer tick.Stop()
	lastClean := time.Time{}
	for {
		s.dispatchRuleMail(ctx)
		if time.Since(lastClean) > ruleMailClean {
			lastClean = time.Now()
			s.cleanupRuleMail(ctx)
		}
		select {
		case <-ctx.Done():
			s.rm.wg.Wait()
			return
		case <-s.rm.kick:
		case <-tick.C:
		}
	}
}

// ReconcileRuleMail resumes after a restart: a send that may have been in
// flight is marked in doubt (checked against the synced mail before it is
// sent again); every other row resumes from its stage when due.
func (s *Service) ReconcileRuleMail(ctx context.Context) {
	now := store.FormatTime(s.now())
	var n int64
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE rule_outbound SET status = 'waiting', updated_at = ? WHERE status = 'sending'`, now)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	if err != nil {
		s.log.Warn("rules: reconcile rule mail", "err", err)
		return
	}
	var open int
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM rule_outbound WHERE stage != 'done'`).Scan(&open)
	if open > 0 || n > 0 {
		s.log.Info("rules: resuming rule mail", "open", open, "interruptedSends", n)
	}
}

// dueRowsSQL selects open rows that are due. It reads only the partial
// indexes on open rows (rule_outbound_open, rule_outbound_lane: stage !=
// 'done'), so finished rows cost nothing. A row waiting for the user is not
// due, except one still in stage sent (a bounce arrived before its cleanup
// ran: the cleanup still runs, the row keeps waiting afterwards).
const dueRowsSQL = `SELECT ` + obCols + ` FROM rule_outbound WHERE stage != 'done' AND next_attempt_at <= ?
	AND (status != 'needs_attention' OR stage = 'sent')`

func (s *Service) dueRows(ctx context.Context, where string, args ...any) []*obRow {
	q := dueRowsSQL
	if where != "" {
		q += " AND " + where
	}
	rows, err := s.d.Store.R.QueryContext(ctx, q+` ORDER BY next_attempt_at, id LIMIT 200`, append([]any{store.FormatTime(s.now())}, args...)...)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("rules: due rule mail", "err", err)
		}
		return nil
	}
	defer rows.Close()
	var out []*obRow
	for rows.Next() {
		if r, err := scanOB(rows); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func fastStage(stage string) bool {
	return stage == mailapi.StagePending || stage == mailapi.StageCustodySaved || stage == mailapi.StageSourceRemoved
}

func (s *Service) claim(id string) bool {
	s.rm.mu.Lock()
	defer s.rm.mu.Unlock()
	if s.rm.busy[id] {
		return false
	}
	s.rm.busy[id] = true
	return true
}

func (s *Service) release(id string) {
	s.rm.mu.Lock()
	delete(s.rm.busy, id)
	s.rm.mu.Unlock()
}

// claimFresh claims a row picked by dueRows and reads it again: between the
// read and the claim a user action (cancel, restore, retry) may have changed
// it, and a stale copy must never be worked on (REVIEW-B #12). It returns the
// current row, or false (nothing claimed) when it is no longer due.
func (s *Service) claimFresh(ctx context.Context, r *obRow) (*obRow, bool) {
	if h := s.hooks().BeforeClaim; h != nil {
		h(r.ID)
	}
	if !s.claim(r.ID) {
		return nil, false
	}
	fresh, err := s.loadOB(ctx, s.d.Store.R, r.UserID, r.ID)
	due := err == nil && fresh.Stage != mailapi.StageDone &&
		(fresh.Status != mailapi.OutboundNeedsAttention || fresh.Stage == mailapi.StageSent)
	if due {
		if at, perr := store.ParseTime(fresh.NextAttemptAt); perr == nil && at.After(s.now()) {
			due = false
		}
	}
	if !due {
		s.release(r.ID)
		return nil, false
	}
	return fresh, true
}

// dispatchRuleMail starts work for due rows: fast-lane rows on the shared
// pool, sending rows on their mailbox's send lane.
func (s *Service) dispatchRuleMail(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	mailboxes := map[string]string{}
	for _, r := range s.dueRows(ctx, "") {
		if !fastStage(r.Stage) {
			mailboxes[r.MailboxID] = r.UserID
			continue
		}
		r, ok := s.claimFresh(ctx, r)
		if !ok {
			continue
		}
		s.rm.wg.Add(1)
		go func() {
			defer s.rm.wg.Done()
			defer s.release(r.ID)
			select {
			case s.rm.fastSem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-s.rm.fastSem }()
			s.advance(ctx, r, laneFast)
		}()
	}
	for mbx := range mailboxes {
		s.startSendLane(ctx, mbx)
	}
	s.startBounceChecks(ctx)
	s.requeueRecovered(ctx)
	s.startResumeRestores(ctx)
}

func (s *Service) startSendLane(ctx context.Context, mailboxID string) {
	s.rm.mu.Lock()
	if s.rm.sendBusy[mailboxID] {
		s.rm.mu.Unlock()
		return
	}
	s.rm.sendBusy[mailboxID] = true
	s.rm.mu.Unlock()
	s.rm.wg.Add(1)
	go func() {
		defer s.rm.wg.Done()
		defer func() {
			s.rm.mu.Lock()
			delete(s.rm.sendBusy, mailboxID)
			s.rm.mu.Unlock()
		}()
		for ctx.Err() == nil {
			progressed := false
			for _, r := range s.dueRows(ctx, "mailbox_id = ? AND stage IN ('queued', 'sent')", mailboxID) {
				r, ok := s.claimFresh(ctx, r)
				if !ok {
					continue
				}
				s.advance(ctx, r, laneSend)
				s.release(r.ID)
				progressed = true
			}
			if !progressed {
				return
			}
		}
	}()
}

// DrainRuleMail processes every due row and bounce check synchronously
// until nothing is left to do now (tests; the Hub uses the lanes).
func (s *Service) DrainRuleMail(ctx context.Context) {
	for i := 0; i < 100 && ctx.Err() == nil; i++ {
		progressed := false
		s.requeueRecovered(ctx)
		if s.resumeRestores(ctx) > 0 {
			progressed = true
		}
		for _, r := range s.dueRows(ctx, "") {
			r, ok := s.claimFresh(ctx, r)
			if !ok {
				continue
			}
			before := r.Stage + r.Status + r.NextAttemptAt
			s.advance(ctx, r, laneAll)
			s.release(r.ID)
			if after, err := s.loadOB(ctx, s.d.Store.R, r.UserID, r.ID); err == nil && after.Stage+after.Status+after.NextAttemptAt != before {
				progressed = true
			}
		}
		if s.runBounceChecks(ctx) > 0 {
			progressed = true
		}
		if !progressed {
			return
		}
	}
}

type lane int

const (
	laneFast lane = iota
	laneSend
	laneAll
)

// advance walks a row through its stages until it waits, finishes or
// belongs to the other lane.
func (s *Service) advance(ctx context.Context, r *obRow, l lane) {
	for ctx.Err() == nil {
		if h := s.hooks().BeforeStage; h != nil && h(r.ID, r.Stage) != nil {
			return
		}
		var err error
		switch r.Stage {
		case mailapi.StagePending:
			if l == laneSend {
				return
			}
			err = s.stageCustody(ctx, r)
		case mailapi.StageCustodySaved:
			if l == laneSend {
				return
			}
			err = s.stageRemove(ctx, r)
		case mailapi.StageSourceRemoved:
			if l == laneSend {
				return
			}
			err = s.stageQueue(ctx, r)
		case mailapi.StageQueued:
			if l == laneFast {
				s.kickRuleMail()
				return
			}
			err = s.stageSend(ctx, r)
		case mailapi.StageSent:
			if l == laneFast {
				s.kickRuleMail()
				return
			}
			err = s.stageCleanup(ctx, r)
		default:
			return
		}
		if err != nil {
			if !errors.Is(err, errWait) && !errors.Is(err, errStop) {
				s.log.Warn("rules: rule mail", "id", r.ID, "stage", r.Stage, "err", err)
			}
			return
		}
		if h := s.hooks().AfterStage; h != nil {
			if h(r.ID, r.Stage) != nil {
				return // simulated crash
			}
		}
	}
}

// transition moves a row from one stage to the next (conditional on the
// current stage, so a stale worker cannot move it twice) and sets extra
// columns in the same statement.
func (s *Service) transition(ctx context.Context, r *obRow, to, status string, set string, args ...any) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.transitionTx(ctx, tx, r, to, status, set, args...) })
}

func (s *Service) transitionTx(ctx context.Context, tx *store.Tx, r *obRow, to, status string, set string, args ...any) error {
	now := store.FormatTime(s.now())
	q := `UPDATE rule_outbound SET stage = ?, status = ?, updated_at = ?, next_attempt_at = ?`
	if set != "" {
		q += ", " + set
	}
	q += ` WHERE id = ? AND stage = ?`
	all := append([]any{to, status, now, now}, args...)
	all = append(all, r.ID, r.Stage)
	res, err := tx.Exec(q, all...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: row %s left stage %s meanwhile", errStop, r.ID, r.Stage)
	}
	if to == mailapi.StageDone && r.CustodyID != "" {
		// The kept copy's retention counts from here (REVIEW-B #1).
		if _, err := tx.Exec(`UPDATE mail_custody SET finished_at = ? WHERE id = ? AND user_id = ?`, now, r.CustodyID, r.UserID); err != nil {
			return err
		}
	}
	r.Stage, r.Status, r.UpdatedAt, r.NextAttemptAt = to, status, now, now
	return nil
}

// reschedule keeps the row at its stage and sets when to try again.
func (s *Service) reschedule(ctx context.Context, r *obRow, status, class, msg string, at time.Time, countAttempt bool) error {
	now := store.FormatTime(s.now())
	inc := 0
	if countAttempt {
		inc = 1
	}
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_outbound SET status = ?, error_class = ?, error = ?, next_attempt_at = ?, attempts = attempts + ?, updated_at = ?
			WHERE id = ? AND stage = ?`, status, class, clip(msg, 1000), store.FormatTime(at), inc, now, r.ID, r.Stage)
		return err
	})
	if err != nil {
		return err
	}
	r.Status, r.ErrorClass, r.Error, r.NextAttemptAt, r.UpdatedAt = status, class, msg, store.FormatTime(at), now
	r.Attempts += inc
	return errWait
}

// finish ends a row that will not be carried out (message gone, loop guard).
func (s *Service) finish(ctx context.Context, r *obRow, status, msg, activityOutcome string) error {
	if err := s.transition(ctx, r, mailapi.StageDone, status, "error = ?", clip(msg, 1000)); err != nil {
		return err
	}
	r.Error = msg
	s.noteActivity(ctx, r, activityOutcome, msg)
	s.wakeSiblings(ctx, r) // jobs waiting for this one (removal order)
	return errStop
}

// fail handles an error of a stage: retry with backoff, then wait for the
// user. Auth errors and permanent refusals wait for the user at once.
func (s *Service) fail(ctx context.Context, r *obRow, err error) error {
	class, retry := classifyErr(err)
	msg := err.Error()
	attempt := r.Attempts + 1
	if retry && attempt <= len(retryDelays) {
		d := retryDelays[attempt-1]
		if ra, ok := provider.RetryAfter(err); ok && ra > d {
			d = ra
		}
		return s.reschedule(ctx, r, mailapi.OutboundWaiting, class, msg, s.now().Add(d), true)
	}
	werr := s.reschedule(ctx, r, mailapi.OutboundNeedsAttention, class, msg, s.now(), true)
	// A job waiting for the user no longer holds a sibling's removal
	// (stageRemove): wake a sibling that already waits on this one, or it
	// sleeps out orderWait for nothing (and a drain stops before it).
	s.wakeSiblings(ctx, r)
	kind := AlertQueueNeedsAttention
	text := "A rule mail needs your attention: " + clip(msg, 200)
	if class == errAuth {
		kind = AlertMailboxNeedsSignin
		text = "The mailbox needs to be signed in again; rule mail is waiting."
	}
	s.raiseAlert(ctx, r.UserID, kind, AlertDetail{Message: text, MailboxID: r.MailboxID, RuleID: r.RuleID, OutboundID: r.ID})
	return werr
}

func classifyErr(err error) (class string, retry bool) {
	var he *httpx.Error
	switch {
	case provider.IsAuthError(err):
		return errAuth, false
	case provider.IsPermanent(err), errors.Is(err, provider.ErrNotSupported):
		return errRejected, false
	case errors.Is(err, mailapi.ErrNotFound):
		return errRejected, false
	case errors.As(err, &he) && he.Status >= 400 && he.Status < 500:
		return errRejected, false
	}
	return errTemporary, true
}

func (s *Service) raiseAlert(ctx context.Context, userID, kind string, d AlertDetail) {
	if s.RaiseAlert != nil {
		s.RaiseAlert(ctx, userID, kind, d)
	}
}

// noteActivity updates the activity entry of the step that created the row
// when the job ended differently than "done".
func (s *Service) noteActivity(ctx context.Context, r *obRow, outcome, detail string) {
	if outcome == "" {
		return
	}
	runKey := strings.TrimPrefix(r.RunKey, "rules:")
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		q := `UPDATE rule_activity SET outcome = ?, detail = ?`
		if outcome != mailapi.OutcomeDone {
			q += `, undo = NULL`
		}
		_, err := tx.Exec(q+` WHERE user_id = ? AND run_key = ?`, outcome, clip(detail, 2000), r.UserID, runKey)
		return err
	})
}

// ─── stages ───

// stageCustody: read the whole message and keep a verified copy (copy jobs
// copy it instead and finish).
func (s *Service) stageCustody(ctx context.Context, r *obRow) error {
	if r.Kind == kindReply {
		return s.stageReplyCheck(ctx, r)
	}
	rm := s.ruleMailCore()
	raw, err := rm.MessageSource(ctx, r.UserID, r.MessageID)
	if errors.Is(err, mailapi.ErrNotFound) {
		return s.finish(ctx, r, statusFailed, "The message was gone before the rule could act on it; nothing was changed", mailapi.OutcomeFailed)
	}
	if err != nil {
		return s.fail(ctx, r, err)
	}
	if isSendingKind(r.Kind) {
		// The stored headers passed; the full header block may say more.
		if why := s.sendRefusal(ctx, fullHeaders(raw), r.Source.From.Email); why != "" {
			return s.finish(ctx, r, statusSkipped, why, mailapi.OutcomeSkipped)
		}
	}
	if r.Kind == kindCopy {
		if err := rm.CopyMessage(ctx, r.UserID, r.MessageID, r.Step.FolderID); err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return s.finish(ctx, r, statusFailed, "The message was gone before it could be copied", mailapi.OutcomeFailed)
			}
			return s.fail(ctx, r, err)
		}
		if err := s.transition(ctx, r, mailapi.StageDone, statusDone, "error = ''"); err != nil {
			return err
		}
		s.wakeSiblings(ctx, r)
		return nil
	}
	meta := custodyMeta{MailboxID: r.MailboxID, SourceMessageID: r.MessageID, FolderID: r.Source.FolderID, Seen: r.Source.Seen,
		Flagged: r.Source.Flagged, Answered: r.Source.Answered, MessageIDHeader: r.Source.MessageIDHeader, Subject: r.Source.Subject,
		FromName: r.Source.From.Name, FromEmail: r.Source.From.Email, ReceivedAt: r.Source.ReceivedAt, RuleID: r.RuleID,
		RuleName: r.RuleName, OutboundID: r.ID}
	if err := s.saveCustody(ctx, r.UserID, r.CustodyID, custodyKindOf(r.Kind), raw, meta); err != nil {
		return s.fail(ctx, r, err)
	}
	if err := s.transition(ctx, r, mailapi.StageCustodySaved, mailapi.OutboundWaiting, "error = '', error_class = ''"); err != nil {
		return err
	}
	s.wakeSiblings(ctx, r) // removal of the same message may wait for this copy
	return nil
}

// wakeSiblings makes jobs of the same message that wait for this one (the
// removal waits until every job has read the message) due now.
func (s *Service) wakeSiblings(ctx context.Context, r *obRow) {
	now := store.FormatTime(s.now())
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_outbound SET next_attempt_at = ? WHERE user_id = ? AND message_id = ? AND id != ?
			AND stage = 'custody_saved' AND status = 'waiting' AND next_attempt_at > ?`, now, r.UserID, r.MessageID, r.ID, now)
		return err
	})
	s.kickRuleMail()
}

// stageRemove: remove the source (redirect, capture, delete) once every
// other job of the message has read it; forwards go straight to the queue.
func (s *Service) stageRemove(ctx context.Context, r *obRow) error {
	if !removesSource(r.Kind) {
		return s.transition(ctx, r, mailapi.StageQueued, mailapi.OutboundWaiting, "")
	}
	// A sibling that waits for the user does not hold the removal: it may
	// wait forever (REVIEW-B #5). This job's own copy is kept either way.
	var others int
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM rule_outbound WHERE user_id = ? AND message_id = ? AND id != ?
		AND stage = 'pending' AND status != 'needs_attention'`, r.UserID, r.MessageID, r.ID).Scan(&others)
	if others > 0 {
		return s.reschedule(ctx, r, mailapi.OutboundWaiting, "", "Waiting for another rule action on this message", s.now().Add(orderWait), false)
	}
	rm := s.ruleMailCore()
	// The removal is queued in mail-core's action pipeline and the stage is
	// moved in the same transaction: source_removed ⇔ removal queued.
	err := rm.RemoveMessages(ctx, r.UserID, "rules-remove:"+r.ID, []string{r.MessageID}, func(tx *store.Tx) error {
		return s.transitionTx(ctx, tx, r, mailapi.StageSourceRemoved, mailapi.OutboundWaiting, "")
	})
	if err != nil {
		if errors.Is(err, errStop) {
			return err
		}
		return s.fail(ctx, r, err)
	}
	return nil
}

// stageQueue: redirects go to the send queue; capture and delete are done.
func (s *Service) stageQueue(ctx context.Context, r *obRow) error {
	if r.Kind == kindRedirect {
		return s.transition(ctx, r, mailapi.StageQueued, mailapi.OutboundWaiting, "")
	}
	return s.transition(ctx, r, mailapi.StageDone, statusDone, "")
}

func (s *Service) sendTimeout() time.Duration {
	if d := s.hooks().SendTimeout; d > 0 {
		return d
	}
	return sendTimeout
}

// stageSend: an unknown outcome of an earlier send is resolved first, then
// the guards, then one provider Send.
//
// Where the provider does not file sent mail itself (IMAP/SMTP), a copy is
// stored in Sent before the submission, without \Seen, and marked \Seen once
// the server took the message. That copy is how the outcome of an
// interrupted send is known later (resolveInDoubt): none = not sent, \Seen =
// sent, unseen = unknown. Providers that file sent mail themselves are asked
// for their copy after inDoubtGrace.
func (s *Service) stageSend(ctx context.Context, r *obRow) error {
	if r.SendStartedAt != "" {
		again, err := s.resolveInDoubt(ctx, r)
		if err != nil || !again {
			return err
		}
	}
	if err := s.checkGuards(ctx, r); err != nil {
		return err
	}
	raw, from, err := s.buildOutgoing(ctx, r)
	if err != nil {
		if errors.Is(err, errStop) {
			return err
		}
		return s.fail(ctx, r, &provider.PermanentError{Err: err})
	}
	now := store.FormatTime(s.now())
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE rule_outbound SET status = 'sending', send_started_at = ?, sent_ref = '', updated_at = ? WHERE id = ? AND stage = 'queued'`,
			now, now, r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errStop
		}
		return nil
	})
	if err != nil {
		return err
	}
	r.Status, r.SendStartedAt, r.SentRef = mailapi.OutboundSending, now, ""
	if h := s.hooks().BeforeSend; h != nil {
		if h(r.ID) != nil {
			return errStop // simulated crash while the send is in flight
		}
	}
	var res provider.SendResult
	var serverSaves, called bool
	var marker *provider.MessageRef // the copy stored in Sent before the send
	premarked := false
	sentFolder := ""
	if _, remote, err := s.core.FolderByRole(ctx, r.UserID, r.MailboxID, provider.RoleSent); err == nil {
		sentFolder = remote
	}
	sctx, cancel := context.WithTimeout(ctx, s.sendTimeout())
	err = s.core.WithAdapter(sctx, r.UserID, r.MailboxID, func(a provider.Adapter, caps provider.Caps) error {
		serverSaves = caps.ServerSavesSent
		out := provider.OutgoingMessage{From: from, Recipients: r.Recipients, Raw: raw}
		if !caps.ServerSavesSent {
			if imp, ok := a.(provider.Importer); ok && sentFolder != "" {
				ref, ierr := imp.Import(sctx, sentFolder, raw, provider.ImportOptions{})
				if ierr == nil {
					premarked, marker = true, ref
				} else {
					s.log.Info("rules: the Sent copy could not be stored before sending", "id", r.ID, "err", ierr)
				}
			}
			if !premarked {
				// Without that copy an interrupted send can never be
				// confirmed: say so before sending (resolveInDoubt asks the
				// user then). The adapter files its usual copy afterwards.
				out.SentFolderRemoteID = sentFolder
				ref, _ := json.Marshal(sentRef{NoMarker: true})
				if err := s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
					_, err := tx.Exec(`UPDATE rule_outbound SET sent_ref = ? WHERE id = ?`, string(ref), r.ID)
					return err
				}); err != nil {
					return provider.NotSent(err)
				}
			}
		}
		called = true
		var err error
		res, err = a.Send(sctx, out)
		if err == nil && premarked {
			// Sent: the copy becomes the ordinary Sent copy (\Seen).
			if marker == nil {
				marker = s.pendingCopy(sctx, a, sentFolder, r.OutMessageID)
			}
			if marker != nil {
				if _, merr := a.Apply(sctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{*marker}}); merr != nil {
					s.log.Info("rules: the Sent copy could not be marked sent", "id", r.ID, "err", merr)
				}
				res.Ref = marker
			}
		}
		return err
	})
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return errStop // shutting down: in doubt, resolved at the next start
		}
		if called && sendInDoubt(err) {
			// The provider may have taken it (REVIEW-B #3): never simply sent
			// again. The Sent folder decides after inDoubtGrace.
			started, _ := store.ParseTime(r.SendStartedAt)
			return s.reschedule(ctx, r, mailapi.OutboundWaiting, errTemporary,
				"The mail server did not confirm the send ("+clip(err.Error(), 300)+"); the Sent folder is checked before anything is sent again",
				started.Add(inDoubtGrace), false)
		}
		// Definitely not sent: drop the copy stored for it and retry.
		if premarked {
			s.dropPendingCopy(ctx, r, sentFolder, marker)
		}
		_ = s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_outbound SET send_started_at = NULL, sent_ref = '', status = 'waiting' WHERE id = ?`, r.ID)
			return err
		})
		r.SendStartedAt, r.SentRef, r.Status = "", "", mailapi.OutboundWaiting
		return s.fail(ctx, r, err)
	}
	if h := s.hooks().AfterSend; h != nil {
		if h(r.ID) != nil {
			return errStop // simulated crash before the send was recorded
		}
	}
	return s.markSent(ctx, r, res, serverSaves)
}

// sendInDoubt reports whether a failed Send may still have delivered the
// message: anything but a failure known to have happened before the message
// was handed over (connection refused, authentication, a refusal by the
// provider).
func sendInDoubt(err error) bool {
	switch {
	case errors.Is(err, provider.ErrMaybeSent):
		return true
	case provider.IsNotSent(err), provider.IsAuthError(err), provider.IsPermanent(err), errors.Is(err, provider.ErrNotSupported):
		return false
	}
	var rl *provider.RateLimitError
	if errors.As(err, &rl) {
		return false
	}
	var he *httpx.Error
	if errors.As(err, &he) && he.Status >= 400 && he.Status < 500 {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return false
	}
	var dns *net.DNSError
	return !errors.As(err, &dns)
}

// pendingCopy finds the unseen copy stored in Sent before a send (when the
// provider did not report its reference).
func (s *Service) pendingCopy(ctx context.Context, a provider.Adapter, sentFolder, msgID string) *provider.MessageRef {
	f, ok := a.(provider.SentFinder)
	if !ok {
		return nil
	}
	found, err := f.FindSent(ctx, sentFolder, msgID)
	if err != nil {
		return nil
	}
	for _, c := range found {
		if c.Pending {
			ref := c.Ref
			return &ref
		}
	}
	return nil
}

// dropPendingCopy deletes the copy stored in Sent for a send that
// definitely did not happen (best effort: one left behind only makes a later
// interrupted send of this row wait for the user).
func (s *Service) dropPendingCopy(ctx context.Context, r *obRow, sentFolder string, marker *provider.MessageRef) {
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	err := s.core.WithAdapter(dctx, r.UserID, r.MailboxID, func(a provider.Adapter, _ provider.Caps) error {
		if marker == nil {
			marker = s.pendingCopy(dctx, a, sentFolder, r.OutMessageID)
		}
		if marker == nil {
			return nil
		}
		_, err := a.Apply(dctx, provider.Operation{Kind: provider.OpDelete, Refs: []provider.MessageRef{*marker}})
		return err
	})
	if err != nil && !errors.Is(err, provider.ErrGone) {
		s.log.Info("rules: the Sent copy of a failed send could not be removed", "id", r.ID, "err", err)
	}
}

// resolveInDoubt decides what happens to a send whose outcome is unknown
// (send_started_at is set: the Hub stopped while it was in flight, or the
// provider did not answer). It never sends again without evidence that the
// first attempt did not go out (REVIEW-B #2): the provider's Sent folder is
// asked once inDoubtGrace has passed since the send started. A sent copy →
// recorded as sent; nothing → sent again (same Message-ID); a copy that
// proves nothing, or no answer within inDoubtMax → the row waits for the
// user ("We could not confirm whether this was sent"). again reports that
// the message may be sent now.
func (s *Service) resolveInDoubt(ctx context.Context, r *obRow) (again bool, err error) {
	started, perr := store.ParseTime(r.SendStartedAt)
	if perr != nil {
		started = s.now()
	}
	if s.now().Before(started.Add(inDoubtGrace)) {
		return false, s.reschedule(ctx, r, mailapi.OutboundWaiting, errTemporary,
			"Checking whether an interrupted send went out", started.Add(inDoubtGrace), false)
	}
	var sr sentRef
	_ = json.Unmarshal([]byte(r.SentRef), &sr)
	_, copies, err := s.ruleMailCore().FindSentCopies(ctx, r.UserID, r.MailboxID, r.OutMessageID)
	if err != nil {
		if ctx.Err() != nil {
			return false, errStop
		}
		switch {
		case errors.Is(err, provider.ErrNotSupported):
			return false, s.holdUnconfirmed(ctx, r, "this provider cannot be asked for its sent mail")
		case provider.IsAuthError(err):
			// Waits for the sign-in; the check runs again after it.
			return false, s.fail(ctx, r, err)
		case s.now().After(started.Add(inDoubtMax)):
			return false, s.holdUnconfirmed(ctx, r, "the Sent folder could not be checked: "+clip(err.Error(), 200))
		}
		return false, s.reschedule(ctx, r, mailapi.OutboundWaiting, errTemporary,
			"Checking whether an interrupted send went out (the Sent folder could not be read yet: "+clip(err.Error(), 200)+")",
			s.now().Add(inDoubtRecheck), false)
	}
	pending := false
	for _, c := range copies {
		if !c.Pending {
			ref := c.Ref
			return false, s.markSent(ctx, r, provider.SendResult{Ref: &ref}, false)
		}
		pending = true
	}
	if pending {
		return false, s.holdUnconfirmed(ctx, r, "the copy in the Sent folder was stored before sending and the send was not confirmed")
	}
	if sr.NoMarker {
		return false, s.holdUnconfirmed(ctx, r, "no copy could be stored in the Sent folder before sending")
	}
	// No copy anywhere: it did not go out. Sent again with the same Message-ID.
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_outbound SET send_started_at = NULL, sent_ref = '' WHERE id = ? AND stage = 'queued'`, r.ID)
		return err
	})
	if err != nil {
		return false, err
	}
	r.SendStartedAt, r.SentRef = "", ""
	return true, nil
}

// holdUnconfirmed makes an in-doubt row wait for the user. send_started_at
// stays set: only the user's Retry sends it again.
func (s *Service) holdUnconfirmed(ctx context.Context, r *obRow, why string) error {
	msg := "We could not confirm whether this was sent (" + why + "). Check with a recipient or your Sent folder; Retry sends it again."
	err := s.reschedule(ctx, r, mailapi.OutboundNeedsAttention, errUnconfirmed, msg, s.now(), false)
	s.raiseAlert(ctx, r.UserID, AlertQueueNeedsAttention, AlertDetail{Message: "We could not confirm whether a rule mail was sent; it waits for you.",
		MailboxID: r.MailboxID, RuleID: r.RuleID, OutboundID: r.ID})
	return err
}

type sentRef struct {
	Ref             *provider.MessageRef `json:"ref,omitempty"`
	ServerSavesSent bool                 `json:"serverSavesSent,omitempty"`
	// NoMarker: no copy was stored in Sent before the send (resolveInDoubt).
	NoMarker bool `json:"noMarker,omitempty"`
}

func (s *Service) markSent(ctx context.Context, r *obRow, res provider.SendResult, serverSaves bool) error {
	ref, _ := json.Marshal(sentRef{Ref: res.Ref, ServerSavesSent: serverSaves})
	now := store.FormatTime(s.now())
	// Recorded even if ctx ends now: the message went out.
	err := s.transition(context.WithoutCancel(ctx), r, mailapi.StageSent, mailapi.OutboundSent,
		"sent_at = ?, send_started_at = NULL, sent_ref = ?, error = '', error_class = ''", now, string(ref))
	if err != nil {
		s.log.Error("rules: record a sent rule mail", "id", r.ID, "err", err)
		return err
	}
	r.SentAt, r.SentRef, r.SendStartedAt = now, string(ref), ""
	s.rm.mu.Lock()
	s.rm.recent[r.UserID] = recentEntry{yes: true, at: s.now()} // bounces are watched from now on
	s.rm.mu.Unlock()
	s.noteActivity(ctx, r, mailapi.OutcomeDone, "Sent to "+strings.Join(r.Recipients, ", "))
	return nil
}

// stageCleanup removes the Sent copy of a redirect (and of a forward or
// reply with keepSentCopy false), best effort. Only the copy in the Sent
// folder is touched (REVIEW-B #4): the provider is asked for it, and a
// message that is also in another folder (Gmail: the same message is in the
// inbox when the target delivered back to this mailbox) only loses its Sent
// label. A delivered copy is never deleted.
func (s *Service) stageCleanup(ctx context.Context, r *obRow) error {
	remove := r.Kind == kindRedirect || ((r.Kind == kindForward || r.Kind == kindReply) && r.Step.KeepSentCopy != nil && !*r.Step.KeepSentCopy)
	if !remove {
		return s.finishSent(ctx, r)
	}
	var sr sentRef
	_ = json.Unmarshal([]byte(r.SentRef), &sr)
	waitMore := false
	if sent, err := store.ParseTime(r.SentAt); err == nil && s.now().Before(sent.Add(sentCopyWait)) {
		waitMore = true
	}
	sentFolder, copies, err := s.ruleMailCore().FindSentCopies(ctx, r.UserID, r.MailboxID, r.OutMessageID)
	if err != nil {
		if ctx.Err() != nil {
			return errStop
		}
		if waitMore && !errors.Is(err, provider.ErrNotSupported) {
			return s.rescheduleCleanup(ctx, r, s.now().Add(time.Minute))
		}
		s.log.Info("rules: the Sent copy of a rule mail could not be looked up", "id", r.ID, "err", err)
		return s.finishSent(ctx, r)
	}
	if len(copies) == 0 {
		if sr.ServerSavesSent && waitMore {
			// The provider files the copy itself: wait for it to show up.
			return s.rescheduleCleanup(ctx, r, s.now().Add(time.Minute))
		}
		return s.finishSent(ctx, r)
	}
	var del, unlabel []provider.MessageRef
	for _, c := range copies {
		if c.Elsewhere {
			unlabel = append(unlabel, c.Ref)
		} else {
			del = append(del, c.Ref)
		}
	}
	err = s.core.WithAdapter(ctx, r.UserID, r.MailboxID, func(a provider.Adapter, caps provider.Caps) error {
		if len(del) > 0 {
			if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpDelete, Refs: del}); err != nil && !errors.Is(err, provider.ErrGone) {
				return err
			}
		}
		if len(unlabel) > 0 && caps.Labels && sentFolder != "" {
			if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpRemoveLabel, Refs: unlabel, TargetFolderRemoteID: sentFolder}); err != nil &&
				!errors.Is(err, provider.ErrGone) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.log.Info("rules: the Sent copy of a rule mail could not be removed", "id", r.ID, "err", err)
	}
	return s.finishSent(ctx, r)
}

// finishSent ends a sent row. A bounce that arrived meanwhile keeps it
// waiting for the user (decided in the statement, so a concurrent bounce is
// never overwritten: REVIEW-B #8).
func (s *Service) finishSent(ctx context.Context, r *obRow) error {
	if err := s.transition(ctx, r, mailapi.StageDone, mailapi.OutboundSent,
		"status = CASE WHEN bounce_at IS NOT NULL THEN 'needs_attention' ELSE 'sent' END"); err != nil {
		return err
	}
	if r.BounceAt != "" {
		r.Status = mailapi.OutboundNeedsAttention
	}
	return nil
}

// rescheduleCleanup waits for the Sent copy without touching the status (a
// bounce may set it at any time).
func (s *Service) rescheduleCleanup(ctx context.Context, r *obRow, at time.Time) error {
	now := store.FormatTime(s.now())
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_outbound SET next_attempt_at = ?, updated_at = ? WHERE id = ? AND stage = 'sent'`, store.FormatTime(at), now, r.ID)
		return err
	})
	if err != nil {
		return err
	}
	r.NextAttemptAt, r.UpdatedAt = store.FormatTime(at), now
	return errWait
}

// ─── guards (RULES-PLAN §3.5) ───

// checkGuards enforces the breaker and the daily limits. A row that may not
// send now is paused (it stays queued and resumes by itself).
func (s *Service) checkGuards(ctx context.Context, r *obRow) error {
	now := s.now()
	var until string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT until FROM rule_send_pause WHERE mailbox_id = ?`, r.MailboxID).Scan(&until); err == nil {
		if t, err := store.ParseTime(until); err == nil && now.Before(t) {
			return s.pause(ctx, r, errBreaker, "Sending from this mailbox is paused until "+t.Format(time.RFC3339)+" (too many rule mails in a minute)", t, false)
		}
	}
	st, err := s.ruleSettings(ctx, r.UserID)
	if err != nil {
		return s.fail(ctx, r, err)
	}
	l := st.Limits
	dayAgo := store.FormatTime(now.Add(-24 * time.Hour))
	if r.RuleID != "" {
		if n, oldest := s.sentSince(ctx, r.UserID, "rule_id", r.RuleID, dayAgo, l.PerRulePerDay); n >= l.PerRulePerDay {
			return s.pause(ctx, r, errLimit, fmt.Sprintf("The rule reached its limit of %d mails a day", l.PerRulePerDay), oldest.Add(24*time.Hour), true)
		}
	}
	if n, oldest := s.sentSince(ctx, r.UserID, "mailbox_id", r.MailboxID, dayAgo, l.PerMailboxPerDay); n >= l.PerMailboxPerDay {
		return s.pause(ctx, r, errLimit, fmt.Sprintf("The mailbox reached its limit of %d rule mails a day", l.PerMailboxPerDay), oldest.Add(24*time.Hour), true)
	}
	minuteAgo := store.FormatTime(now.Add(-time.Minute))
	if n, _ := s.sentSince(ctx, r.UserID, "mailbox_id", r.MailboxID, minuteAgo, l.BreakerPerMinute); n >= l.BreakerPerMinute {
		t := now.Add(time.Duration(l.BreakerPauseMinutes) * time.Minute)
		err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`INSERT INTO rule_send_pause(mailbox_id, user_id, until, reason) VALUES (?, ?, ?, 'breaker')
				ON CONFLICT(mailbox_id) DO UPDATE SET until = excluded.until, reason = excluded.reason`, r.MailboxID, r.UserID, store.FormatTime(t))
			return err
		})
		if err != nil {
			return s.fail(ctx, r, err)
		}
		s.raiseAlert(ctx, r.UserID, AlertSendingPaused, AlertDetail{MailboxID: r.MailboxID, RuleID: r.RuleID, OutboundID: r.ID,
			Message: fmt.Sprintf("More than %d rule mails in a minute: sending from this mailbox is paused for %d minutes", l.BreakerPerMinute, l.BreakerPauseMinutes)})
		return s.pause(ctx, r, errBreaker, "Sending from this mailbox is paused until "+t.Format(time.RFC3339)+" (too many rule mails in a minute)", t, false)
	}
	return nil
}

// sentSince counts rule mails sent since a time (by rule or mailbox) and
// returns, when the limit is reached, the send that frees a slot first.
func (s *Service) sentSince(ctx context.Context, userID, col, val, since string, limit int) (int, time.Time) {
	var n int
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM rule_outbound WHERE user_id = ? AND `+col+` = ? AND sent_at >= ?`,
		userID, val, since).Scan(&n)
	if n < limit || limit <= 0 {
		return n, time.Time{}
	}
	var at string
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT sent_at FROM rule_outbound WHERE user_id = ? AND `+col+` = ? AND sent_at >= ?
		ORDER BY sent_at LIMIT 1 OFFSET ?`, userID, val, since, n-limit).Scan(&at)
	t, err := store.ParseTime(at)
	if err != nil {
		t = s.now()
	}
	return n, t
}

// pause holds a row until a time; the alert is raised when the row first
// gets paused for this reason.
func (s *Service) pause(ctx context.Context, r *obRow, class, msg string, until time.Time, alert bool) error {
	first := r.Status != mailapi.OutboundPaused || r.ErrorClass != class
	if !until.After(s.now()) {
		until = s.now().Add(time.Minute)
	}
	err := s.reschedule(ctx, r, mailapi.OutboundPaused, class, msg, until, false)
	if alert && first {
		s.raiseAlert(ctx, r.UserID, AlertSendingPaused, AlertDetail{Message: msg, MailboxID: r.MailboxID, RuleID: r.RuleID, OutboundID: r.ID})
	}
	return err
}

// ─── housekeeping ───

// CleanupRuleMail runs the hourly housekeeping now (tests).
func (s *Service) CleanupRuleMail(ctx context.Context) { s.cleanupRuleMail(ctx) }

func (s *Service) cleanupRuleMail(ctx context.Context) {
	s.pruneCustody(ctx)
	cut := store.FormatTime(s.now().Add(-outboundKeep))
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM rule_outbound WHERE stage = 'done' AND status != 'needs_attention' AND updated_at < ?`, cut); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM rule_send_pause WHERE until < ?`, store.FormatTime(s.now())); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM rule_bounce_checks WHERE created_at < ?`, cut)
		return err
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("rules: prune rule mail", "err", err)
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
