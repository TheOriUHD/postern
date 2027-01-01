package automation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"postern/hub/internal/vault"
	"strings"
	"sync"
	"time"

	hubcore "postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Rule jobs (docs/dev/rules/PHASE-C.md): durable work that calls out but is
// not rule mail. The step runners and RecordAlert only insert a rule_jobs
// row (INSERT OR IGNORE on run_key) and kick the worker; the new-mail path
// never waits for a network call.
//
//	webhook: POST a small JSON document to the step's URL
//	notify:  a Postern notification on the user's devices (and, with
//	         alertChannels, one channel job per enabled alert channel)
//	channel: one message to one alert channel (ntfy, Discord, Gotify)
//
// Every outbound request goes through the guarded hook client (hookclient.go).
// Retries 1 m, 5 m, 30 m, 2 h, 6 h (retryDelays), then the job is failed: a
// failed webhook marks its activity entry failed and raises rule_failed. A
// job that was running when the Hub stopped runs again at the next start
// (at least once: receivers can de-duplicate on X-Postern-Delivery).

const (
	jobWebhook = "webhook"
	jobNotify  = "notify"
	jobChannel = "channel"

	jobWaiting = "waiting"
	jobRunning = "running"
	jobDone    = "done"
	jobFailed  = "failed"
)

var (
	jobWorkers = 4
	jobTimeout = 10 * time.Second
	jobKeep    = 30 * 24 * time.Hour
)

// jobState is the worker's in-memory state.
type jobState struct {
	mu   sync.Mutex
	busy map[string]bool
	kick chan struct{}
	sem  chan struct{}
	wg   sync.WaitGroup
}

func newJobState() jobState {
	return jobState{busy: map[string]bool{}, kick: make(chan struct{}, 1), sem: make(chan struct{}, jobWorkers)}
}

func (s *Service) kickJobs() {
	select {
	case s.jobs.kick <- struct{}{}:
	default:
	}
}

type jobRow struct {
	ID, UserID, RunKey, Kind, RuleID, Target, Payload, Status string
	Attempts                                                  int
	NextAttemptAt, Error, CreatedAt                           string
}

const jobCols = `id, user_id, run_key, kind, rule_id, target, payload, status, attempts, next_attempt_at, error, created_at`

func scanJob(sc interface{ Scan(...any) error }) (*jobRow, error) {
	var j jobRow
	err := sc.Scan(&j.ID, &j.UserID, &j.RunKey, &j.Kind, &j.RuleID, &j.Target, &j.Payload, &j.Status, &j.Attempts, &j.NextAttemptAt,
		&j.Error, &j.CreatedAt)
	return &j, err
}

// jobID derives the job id from its run key (a re-run finds the same row).
func jobID(userID, runKey string) string {
	sum := sha256.Sum256([]byte("job\x00" + userID + "\x00" + runKey))
	return "rjb_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
}

// insertJobTx queues a job in a transaction (no-op when the run key exists).
func (s *Service) insertJobTx(tx *store.Tx, userID, runKey, kind, ruleID, target string, payload any) (string, error) {
	id := jobID(userID, runKey)
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	now := store.FormatTime(s.now())
	_, err = tx.Exec(`INSERT OR IGNORE INTO rule_jobs(id, user_id, run_key, kind, rule_id, target, payload, status, next_attempt_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'waiting', ?, ?, ?)`, id, userID, runKey, kind, ruleID, target, string(b), now, now, now)
	return id, err
}

// ─── payloads ───

// WebhookPayload is what a webhook step POSTs (protocol RuleWebhookPayload).
// No body, no recipients beyond the mailbox.
type WebhookPayload struct {
	Event           string `json:"event"` // "rule.matched"
	DeliveryID      string `json:"deliveryId"`
	RuleID          string `json:"ruleId"`
	Rule            string `json:"rule"`
	MailboxID       string `json:"mailboxId"`
	Mailbox         string `json:"mailbox"`
	Sender          string `json:"sender"`
	SenderName      string `json:"senderName,omitempty"`
	Subject         string `json:"subject"`
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
	ReceivedAt      string `json:"receivedAt,omitempty"`
}

type notifyPayload struct {
	Title           string          `json:"title"`
	Subject         string          `json:"subject,omitempty"`
	Snippet         string          `json:"snippet,omitempty"`
	ThreadID        string          `json:"threadId,omitempty"`
	MessageID       string          `json:"messageId,omitempty"`
	MessageIDHeader string          `json:"messageIdHeader,omitempty"`
	MailboxID       string          `json:"mailboxId,omitempty"`
	From            mailapi.Address `json:"from"`
	Channels        bool            `json:"channels,omitempty"`
	ChannelText     string          `json:"channelText,omitempty"`
}

// channelPayload is one message to an alert channel.
type channelPayload struct {
	Title   string `json:"title"`
	Message string `json:"message"`
	Level   string `json:"level"` // info | warning
}

// ─── runners ───

// registerJobSteps installs the webhook and notifyMessage runners.
func (s *Service) registerJobSteps() {
	s.RegisterStep(mailapi.StepWebhook, StepRunnerFunc(s.enqueueWebhook))
	s.RegisterStep(mailapi.StepNotifyMessage, StepRunnerFunc(s.enqueueNotify))
}

func (s *Service) enqueueJob(ctx context.Context, sc *StepContext, kind, target string, payload any) StepResult {
	if sc.Device || s.client() {
		return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: detailHubOnly}
	}
	var id string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		id, err = s.insertJobTx(tx, sc.UserID, sc.Key, kind, sc.Rule.ID, target, payload)
		return err
	})
	if err != nil {
		return StepResult{Outcome: mailapi.OutcomeFailed, Detail: "Could not queue the action: " + err.Error()}
	}
	s.kickJobs()
	return StepResult{Detail: "Queued (" + id + ")"}
}

func (s *Service) enqueueWebhook(ctx context.Context, sc *StepContext) StepResult {
	m := &sc.Message.Message
	mbx, _ := s.core.MailboxEmail(ctx, sc.UserID, m.MailboxID)
	p := WebhookPayload{Event: "rule.matched", DeliveryID: jobID(sc.UserID, sc.Key), RuleID: sc.Rule.ID, Rule: sc.Rule.Name,
		MailboxID: m.MailboxID, Mailbox: mbx, Sender: m.From.Email, SenderName: m.From.Name, Subject: m.Subject,
		MessageIDHeader: m.MessageIDHeader, ReceivedAt: sc.Message.ReceivedAt}
	if p.ReceivedAt == "" {
		p.ReceivedAt = m.Date
	}
	return s.enqueueJob(ctx, sc, jobWebhook, sc.Step.URL, p)
}

func (s *Service) enqueueNotify(ctx context.Context, sc *StepContext) StepResult {
	m := &sc.Message.Message
	sender := m.From.Name
	if sender == "" {
		sender = m.From.Email
	}
	p := notifyPayload{Title: sender, Subject: m.Subject, Snippet: m.Snippet, ThreadID: m.ThreadID, MessageID: m.ID,
		MessageIDHeader: m.MessageIDHeader, MailboxID: m.MailboxID, From: m.From, Channels: sc.Step.AlertChannels}
	text := strings.TrimSpace(sc.Step.Message)
	if text != "" {
		p.Title, p.Snippet = text, "From "+m.From.Email
	}
	p.ChannelText = text
	if p.ChannelText == "" {
		p.ChannelText = fmt.Sprintf("“%s” from %s", m.Subject, m.From.Email)
	}
	if sc.Rule.Name != "" {
		p.ChannelText = "Rule “" + sc.Rule.Name + "”: " + p.ChannelText
	}
	return s.enqueueJob(ctx, sc, jobNotify, "", p)
}

// ─── the worker ───

// runJobsLoop resumes jobs interrupted by a stop, then runs due jobs when
// kicked and every ruleMailTick, and prunes old ones hourly.
func (s *Service) runJobsLoop(ctx context.Context) {
	if s.client() {
		return
	}
	s.ReconcileJobs(ctx)
	tick := time.NewTicker(ruleMailTick)
	defer tick.Stop()
	lastClean := time.Time{}
	for {
		s.dispatchJobs(ctx)
		if time.Since(lastClean) > ruleMailClean {
			lastClean = time.Now()
			s.cleanupJobs(ctx)
		}
		select {
		case <-ctx.Done():
			s.jobs.wg.Wait()
			return
		case <-s.jobs.kick:
		case <-tick.C:
		}
	}
}

// ReconcileJobs makes jobs that were running when the Hub stopped due again.
func (s *Service) ReconcileJobs(ctx context.Context) {
	now := store.FormatTime(s.now())
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_jobs SET status = 'waiting', next_attempt_at = ?, updated_at = ? WHERE status = 'running'`, now, now)
		return err
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("rules: reconcile rule jobs", "err", err)
	}
}

func (s *Service) dueJobs(ctx context.Context) []*jobRow {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+jobCols+` FROM rule_jobs WHERE status = 'waiting' AND next_attempt_at <= ?
		ORDER BY next_attempt_at, id LIMIT 200`, store.FormatTime(s.now()))
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("rules: due rule jobs", "err", err)
		}
		return nil
	}
	defer rows.Close()
	var out []*jobRow
	for rows.Next() {
		if j, err := scanJob(rows); err == nil {
			out = append(out, j)
		}
	}
	return out
}

func (s *Service) claimJob(id string) bool {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	if s.jobs.busy[id] {
		return false
	}
	s.jobs.busy[id] = true
	return true
}

func (s *Service) releaseJob(id string) {
	s.jobs.mu.Lock()
	delete(s.jobs.busy, id)
	s.jobs.mu.Unlock()
}

func (s *Service) dispatchJobs(ctx context.Context) {
	for _, j := range s.dueJobs(ctx) {
		if ctx.Err() != nil || !s.claimJob(j.ID) {
			continue
		}
		j := j
		s.jobs.wg.Add(1)
		go func() {
			defer s.jobs.wg.Done()
			defer s.releaseJob(j.ID)
			select {
			case s.jobs.sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-s.jobs.sem }()
			s.runJob(ctx, j)
		}()
	}
}

// DrainJobs runs every due job synchronously until none is left (tests).
func (s *Service) DrainJobs(ctx context.Context) {
	for i := 0; i < 20 && ctx.Err() == nil; i++ {
		due := s.dueJobs(ctx)
		if len(due) == 0 {
			return
		}
		for _, j := range due {
			if s.claimJob(j.ID) {
				s.runJob(ctx, j)
				s.releaseJob(j.ID)
			}
		}
	}
}

// JobHooks are test hooks.
type JobHooks struct {
	// AfterStart runs after a job was marked running and before its request;
	// an error stops it there, as a crash would.
	AfterStart func(jobID, kind string) error
}

// SetJobHooks installs test hooks.
func (s *Service) SetJobHooks(h JobHooks) {
	s.jobs.mu.Lock()
	s.jobHooks = h
	s.jobs.mu.Unlock()
}

func (s *Service) jobHook() JobHooks {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	return s.jobHooks
}

// errPermanent marks a job error that retrying will not fix.
type errPermanent struct{ error }

func (e errPermanent) Unwrap() error { return e.error }

func (s *Service) runJob(ctx context.Context, j *jobRow) {
	now := store.FormatTime(s.now())
	var n int64
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE rule_jobs SET status = 'running', updated_at = ? WHERE id = ? AND status = 'waiting'`, now, j.ID)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	if err != nil || n == 0 {
		return
	}
	if h := s.jobHook().AfterStart; h != nil && h(j.ID, j.Kind) != nil {
		return // simulated crash: the row stays "running" until ReconcileJobs
	}
	var detail string
	switch j.Kind {
	case jobWebhook:
		detail, err = s.postWebhook(ctx, j)
	case jobNotify:
		err = s.deliverNotify(ctx, j)
	case jobChannel:
		err = s.deliverChannelJob(ctx, j)
	default:
		err = errPermanent{fmt.Errorf("unknown job kind %q", j.Kind)}
	}
	if ctx.Err() != nil {
		return // stopping: resumed at the next start
	}
	wctx := context.WithoutCancel(ctx)
	if err == nil {
		_ = s.d.Store.Tx(wctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_jobs SET status = 'done', error = '', updated_at = ? WHERE id = ?`, store.FormatTime(s.now()), j.ID)
			return err
		})
		if j.Kind == jobWebhook {
			s.noteJobActivity(wctx, j, mailapi.OutcomeDone, detail)
		}
		return
	}
	if errors.Is(err, vault.ErrLocked) {
		// Zero-access: wait for a device to unlock the user's data, without
		// using up an attempt.
		_ = s.d.Store.Tx(wctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_jobs SET status = 'waiting', next_attempt_at = ?, updated_at = ? WHERE id = ?`,
				store.FormatTime(s.now().Add(time.Minute)), store.FormatTime(s.now()), j.ID)
			return err
		})
		return
	}
	attempt := j.Attempts + 1
	var perm errPermanent
	if !errors.As(err, &perm) && attempt <= len(retryDelays) {
		at := s.now().Add(retryDelays[attempt-1])
		_ = s.d.Store.Tx(wctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_jobs SET status = 'waiting', attempts = ?, next_attempt_at = ?, error = ?, updated_at = ? WHERE id = ?`,
				attempt, store.FormatTime(at), clip(err.Error(), 1000), store.FormatTime(s.now()), j.ID)
			return err
		})
		return
	}
	_ = s.d.Store.Tx(wctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_jobs SET status = 'failed', attempts = ?, error = ?, updated_at = ? WHERE id = ?`,
			attempt, clip(err.Error(), 1000), store.FormatTime(s.now()), j.ID)
		return err
	})
	switch j.Kind {
	case jobWebhook:
		s.noteJobActivity(wctx, j, mailapi.OutcomeFailed, "Webhook failed: "+err.Error())
		s.raiseAlert(wctx, j.UserID, AlertRuleFailed, AlertDetail{RuleID: j.RuleID,
			Message: "A rule's webhook could not be delivered to " + hostOf(j.Target) + ". Check the address in the rule."})
		s.log.Info("rules: webhook failed", "id", j.ID, "err", err)
	default:
		s.log.Info("rules: rule job failed", "id", j.ID, "kind", j.Kind, "err", err)
	}
}

// noteJobActivity updates the activity entry of the step that queued a job.
// The step runner queues the job before the engine commits the activity
// row, so a quick job can finish first: the note is then retried for a few
// seconds.
func (s *Service) noteJobActivity(ctx context.Context, j *jobRow, outcome, detail string) {
	runKey := strings.TrimPrefix(j.RunKey, "rules:")
	note := func() bool {
		var n int64
		err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			res, err := tx.Exec(`UPDATE rule_activity SET outcome = ?, detail = ? WHERE user_id = ? AND run_key = ?`,
				outcome, clip(detail, 2000), j.UserID, runKey)
			if err == nil {
				n, _ = res.RowsAffected()
			}
			return err
		})
		return err != nil || n > 0
	}
	if note() {
		return
	}
	s.jobs.wg.Add(1)
	go func() {
		defer s.jobs.wg.Done()
		for i := 0; i < 25; i++ {
			time.Sleep(200 * time.Millisecond)
			if note() {
				return
			}
		}
	}()
}

// postWebhook delivers a webhook job: one POST, 2xx is success, 4xx other
// than 408/429 is permanent.
func (s *Service) postWebhook(ctx context.Context, j *jobRow) (string, error) {
	if err := checkHookURL(j.Target, s.hookPolicy()); err != nil {
		return "", errPermanent{err}
	}
	status, err := s.hookPost(ctx, j.Target, "application/json", []byte(j.Payload), map[string]string{
		"X-Postern-Event": "rule.matched", "X-Postern-Delivery": j.ID,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Delivered (HTTP %d)", status), nil
}

// hookPost sends one POST through the guarded client. A non-2xx answer is
// an error (permanent for 4xx other than 408 and 429).
func (s *Service) hookPost(ctx context.Context, url, contentType string, body []byte, hdr map[string]string) (int, error) {
	rctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, errPermanent{err}
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", s.userAgent)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := s.hookClientFor().Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return 0, errPermanent{err}
		}
		return 0, err
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	err = fmt.Errorf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
		return resp.StatusCode, errPermanent{err}
	}
	return resp.StatusCode, err
}

// deliverNotify sends a rule notification to the user's devices and queues
// the channel deliveries (once: the notification is sent before the job is
// marked done, a stop in between repeats it).
func (s *Service) deliverNotify(ctx context.Context, j *jobRow) error {
	var p notifyPayload
	if err := json.Unmarshal([]byte(j.Payload), &p); err != nil {
		return errPermanent{err}
	}
	s.core.Notify(ctx, hubcore.Notification{ID: "ntf_" + strings.TrimPrefix(j.ID, "rjb_"), UserID: j.UserID, Kind: hubcore.NotifyMail,
		ThreadID: p.ThreadID, MessageID: p.MessageID, MessageIDHeader: p.MessageIDHeader, MailboxID: p.MailboxID,
		From: hubcore.Address{Name: p.From.Name, Email: p.From.Email}, Title: p.Title, Subject: p.Subject, Snippet: p.Snippet, At: s.now()})
	if !p.Channels {
		return nil
	}
	return s.queueChannelDeliveries(ctx, j.UserID, "notify:"+j.ID, j.RuleID, channelPayload{Title: "Postern", Message: p.ChannelText, Level: "info"})
}

// cleanupJobs drops finished jobs after jobKeep and dismissed alerts after
// alertKeep.
func (s *Service) cleanupJobs(ctx context.Context) {
	cut := store.FormatTime(s.now().Add(-jobKeep))
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM rule_jobs WHERE status IN ('done', 'failed') AND updated_at < ?`, cut); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM rule_alerts WHERE dismissed_at IS NOT NULL AND dismissed_at < ?`, store.FormatTime(s.now().Add(-alertKeep)))
		return err
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("rules: prune rule jobs", "err", err)
	}
}

// CleanupJobs runs the hourly housekeeping of jobs and alerts now (tests).
func (s *Service) CleanupJobs(ctx context.Context) { s.cleanupJobs(ctx) }

func hostOf(u string) string {
	rest := u
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	return rest
}
