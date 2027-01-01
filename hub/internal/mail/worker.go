package mail

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"postern/hub/internal/vault"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
	"postern/hub/internal/store"
)

// worker owns one mailbox: its adapter (all calls except Watch are
// serialized through sem), the sync loop and the provider operation queue.
// The worker also implements provider.Sink for its mailbox.
type worker struct {
	s      *Service
	id     string
	userID string
	sem    chan struct{}
	wakeCh chan struct{}

	// Manual checks coalesce. A check requested during a sync must survive
	// the end of that sync, even if it has several pages.
	pendingChecks atomic.Uint64
	roundChecks   uint64
	continuing    bool

	mu           sync.Mutex
	adapter      provider.Adapter
	caps         provider.Caps
	credsVersion int
	watchCancel  context.CancelFunc
	cancel       context.CancelFunc
	done         chan struct{}

	// The fetch connection (bodies.go): a second adapter for downloading
	// bodies, used under fetchSem.
	fetchSem     chan struct{}
	fetchAdapter provider.Adapter
	fetchCreds   int
	fetchIdle    *time.Timer
	// fetchSharedUntil: the second connection failed; until then interactive
	// work uses the sync connection (bodies.go, fetchShareFor).
	fetchSharedUntil time.Time
	fetchWaiting     atomic.Int32 // people waiting for a body of this mailbox
	prefetching      atomic.Bool
	stopCtx          context.Context // ends downloads in flight when the worker stops
	stopCancel       context.CancelFunc

	// Per sync step (only touched while holding sem).
	bulk           bool
	bulkSince      time.Time // when the running backfill/resync began (zero when unknown)
	watch          bool      // watch mode: recent inbox headers only (syncmode.go)
	upserted       int       // messages reported by Upsert this step
	addressChecked bool      // fixMicrosoftAddress ran (msaddress.go)
	repaired       bool      // repairIncomplete ran (relist.go)
	inboxFirst     bool      // the IMAP doorbell rang: the next step reads INBOX only
	snapshotTried  bool      // importHubSnapshot ran (hubsnapshot.go): once per start
	snapshotNoted  time.Time // last progress note of the copy
	pending        map[string]bool
	newMail        []string
	outcomes       map[string]mailapi.RuleOutcome // rule results of newMail (guarded by mu)
	dirty          bool                           // lists changed in a way that was not announced thread by thread
	countsDirty    bool                           // history was stored: the counts moved
	listsStale     bool                           // history below the list heads was stored since lists were last invalidated
	lastInvalidate time.Time
	lastProgress   time.Time // last mailbox change that only carried backfill progress
	bulkSteps      int       // steps of the running backfill (statistics refresh)
	progress       float64
	lastUndone     time.Time // when an undone change was last reported (ops.go)
	// throttledSince: when the provider began rate-limiting this mailbox's
	// sync (zero while it is not); see handleError.
	throttledSince time.Time
	// failingSince/failures: the running streak of other sync errors; a
	// live mailbox shows a problem only once it persists (SY-11).
	failingSince time.Time
	failures     int
}

func (s *Service) getWorker(mailboxID, userID string) *worker {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.workers[mailboxID]
	if w == nil {
		w = &worker{s: s, id: mailboxID, userID: userID, sem: make(chan struct{}, 1), wakeCh: make(chan struct{}, 1),
			fetchSem: make(chan struct{}, 1)}
		w.stopCtx, w.stopCancel = context.WithCancel(context.Background())
		s.workers[mailboxID] = w
	}
	return w
}

// workerFor returns the worker of a mailbox owned by userID.
func (s *Service) workerFor(ctx context.Context, userID, mailboxID string) (*worker, error) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	return s.getWorker(m.ID, m.UserID), nil
}

func (s *Service) startAllWorkers(ctx context.Context) error {
	ms, err := s.listMailboxRows(ctx, s.d.Store.R, "")
	if err != nil {
		return err
	}
	for _, m := range ms {
		s.startWorker(m.ID, m.UserID)
	}
	return nil
}

// startWorker starts the sync loop of a mailbox if Run is active.
func (s *Service) startWorker(mailboxID, userID string) {
	w := s.getWorker(mailboxID, userID)
	s.mu.Lock()
	ctx := s.runCtx
	s.mu.Unlock()
	if ctx == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		return
	}
	wctx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.done = make(chan struct{})
	s.runWG.Add(1)
	go func() {
		defer s.runWG.Done()
		w.loop(wctx)
	}()
}

// stopWorker stops and forgets the worker of a mailbox.
func (s *Service) stopWorker(mailboxID string) {
	s.mu.Lock()
	w := s.workers[mailboxID]
	delete(s.workers, mailboxID)
	s.mu.Unlock()
	if w != nil {
		w.stop()
	}
}

func (s *Service) stopAllWorkers() {
	// Background work first (body downloads, read-ahead): it uses the workers.
	s.mu.Lock()
	s.bgCancel()
	s.mu.Unlock()
	s.bgWG.Wait()
	s.mu.Lock()
	s.bgCtx, s.bgCancel = context.WithCancel(context.Background())
	ws := make([]*worker, 0, len(s.workers))
	for _, w := range s.workers {
		ws = append(ws, w)
	}
	s.mu.Unlock()
	for _, w := range ws {
		w.stop()
	}
	s.runWG.Wait()
	s.bgWG.Wait()
}

func (w *worker) stop() {
	w.mu.Lock()
	cancel, done, wc := w.cancel, w.done, w.watchCancel
	w.cancel, w.watchCancel = nil, nil
	w.mu.Unlock()
	if wc != nil {
		wc()
	}
	if cancel != nil {
		cancel()
		<-done
	}
	// Close the adapter while holding the lock so no call is in flight.
	w.sem <- struct{}{}
	w.mu.Lock()
	a := w.adapter
	w.adapter = nil
	w.mu.Unlock()
	<-w.sem
	if a != nil {
		_ = a.Close()
	}
	// The fetch connection: end a download in flight, then close.
	w.mu.Lock()
	w.stopCancel()
	w.mu.Unlock()
	w.fetchSem <- struct{}{}
	w.mu.Lock()
	w.stopCtx, w.stopCancel = context.WithCancel(context.Background())
	fa := w.fetchAdapter
	w.fetchAdapter = nil
	if w.fetchIdle != nil {
		w.fetchIdle.Stop()
	}
	w.mu.Unlock()
	<-w.fetchSem
	if fa != nil {
		_ = fa.Close()
	}
}

// wake asks the loop to sync now (non-blocking).
func (w *worker) wake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *worker) acquire(ctx context.Context) error {
	select {
	case w.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *worker) release() { <-w.sem }

// ensureAdapter returns the adapter, (re)building it when the credentials
// changed. Caller holds sem.
func (w *worker) ensureAdapter(ctx context.Context) (provider.Adapter, provider.Caps, error) {
	m, err := w.s.loadMailbox(ctx, w.s.d.Store.R, "", w.id)
	if err != nil {
		return nil, provider.Caps{}, err
	}
	w.mu.Lock()
	a, caps, ver := w.adapter, w.caps, w.credsVersion
	w.mu.Unlock()
	if a != nil && ver == m.CredsVersion {
		return a, caps, nil
	}
	if a != nil {
		_ = a.Close()
	}
	na, err := w.s.buildAdapter(ctx, m)
	if err != nil {
		return nil, provider.Caps{}, err
	}
	caps = na.Caps()
	w.mu.Lock()
	w.adapter, w.caps, w.credsVersion = na, caps, m.CredsVersion
	if w.watchCancel != nil {
		w.watchCancel()
		w.watchCancel = nil
	}
	w.mu.Unlock()
	if jsonString(caps) != jsonString(m.Caps) {
		_ = w.s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_mailboxes SET caps = ? WHERE id = ?`, jsonString(caps), w.id)
			return err
		})
	}
	return na, caps, nil
}

// do runs fn with the adapter, serialized with every other adapter call of
// the mailbox.
func (w *worker) do(ctx context.Context, fn func(a provider.Adapter, caps provider.Caps) error) error {
	if err := w.acquire(ctx); err != nil {
		return err
	}
	defer w.release()
	a, caps, err := w.ensureAdapter(ctx)
	if err != nil {
		return err
	}
	return fn(a, caps)
}

// capsOf returns the mailbox's capabilities without network I/O.
func (s *Service) capsOf(ctx context.Context, m *mailboxRow) provider.Caps {
	s.mu.Lock()
	w := s.workers[m.ID]
	s.mu.Unlock()
	if w != nil {
		w.mu.Lock()
		a, caps := w.adapter, w.caps
		w.mu.Unlock()
		if a != nil {
			return caps
		}
	}
	if m.Caps != (provider.Caps{}) {
		return m.Caps
	}
	if a, err := s.buildAdapter(ctx, m); err == nil {
		caps := a.Caps()
		_ = a.Close()
		return caps
	}
	return defaultCaps(provider.Kind(m.Provider))
}

func defaultCaps(k provider.Kind) provider.Caps {
	switch k {
	case provider.KindGmail:
		return provider.Caps{Labels: true, ServerSavesSent: true, Threads: true, FolderCreate: true}
	case provider.KindJMAP:
		return provider.Caps{Labels: true, ServerSavesSent: false, Watch: true, Threads: true, Keywords: true, FolderCreate: true}
	case provider.KindMicrosoft:
		return provider.Caps{ServerSavesSent: true, Threads: true, Keywords: true, FolderCreate: true}
	default:
		return provider.Caps{Watch: true, Keywords: true, FolderCreate: true}
	}
}

// Shares of a provider's per-user API quota (provider.Config.QuotaShare):
// the Hub and the device engines of a user sync the same accounts with the
// same API project, so their budgets add up. The Hub takes most of it (it
// backfills for everyone, and a first download of a large Gmail account is
// bounded by this budget alone); when a device engine syncs too and Google
// answers rateLimitExceeded, both back off and recover (providers/gmail).
// POSTERN_GMAIL_QUOTA_SHARE overrides both.
const (
	hubQuotaShare    = 0.75
	deviceQuotaShare = 0.3
)

// buildAdapter decrypts the credentials and constructs the adapter.
func (s *Service) buildAdapter(ctx context.Context, m *mailboxRow) (provider.Adapter, error) {
	if s.client() {
		return s.buildClientAdapter(ctx, m) // credentials come from the Hub vault (clientmode.go)
	}
	if m.SharedVia != "" {
		return s.buildSharedAdapter(ctx, m) // the parent's sign-in (shared.go)
	}
	creds, err := s.loadCreds(ctx, m.UserID, m.ID)
	if err != nil {
		return nil, err
	}
	cfg := provider.Config{
		Kind: provider.Kind(m.Provider), Email: m.Email, IMAP: m.Config.IMAP, SMTP: m.Config.SMTP,
		JMAPSessionURL: m.Config.JMAPSessionURL,
		Creds:          provider.Credentials{Username: m.Config.Username, Password: creds.Password, Token: creds.Token},
		Logger:         s.log.With("mailbox", m.ID, "provider", m.Provider),
		Now:            s.now,
		QuotaShare:     hubQuotaShare,
	}
	if creds.OAuth != nil {
		ts, err := s.tokenSource(ctx, m, creds.OAuth)
		if err != nil {
			return nil, err
		}
		cfg.Creds.OAuth = ts
		if cfg.Kind == provider.KindMicrosoft {
			cfg.Creds.IMAPOAuth = s.microsoftIMAPTokenSource(ctx, m, creds.OAuth) // Watch doorbell (oauth_imap.go)
		}
	}
	return s.providers.New(cfg)
}

func (s *Service) loadCreds(ctx context.Context, userID, mailboxID string) (mailboxCreds, error) {
	var creds mailboxCreds
	var blob []byte
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT credentials FROM mail_mailboxes WHERE id = ?`, mailboxID).Scan(&blob); err != nil {
		return creds, err
	}
	if len(blob) == 0 {
		return creds, nil
	}
	err := s.d.Vault.OpenJSON(ctx, userID, blob, "mailbox-cred:"+mailboxID, &creds)
	if errors.Is(err, vault.ErrDecrypt) {
		// Sealed with a data key the user no longer has (they started over):
		// as good as none, the mailbox asks to sign in again.
		s.log.Warn("mailbox sign-in can't be read any more; asking to sign in again", "mailbox", mailboxID)
		return mailboxCreds{}, nil
	}
	return creds, err
}

// ─── loop ───

const (
	minBackoff      = 2 * time.Second
	maxBackoff      = 5 * time.Minute
	invalidateEvery = 5 * time.Second
	defaultPoll     = 60 * time.Second
	idleFolderPoll  = 2 * time.Minute
	syncBatchSize   = 200
	prefetchBatch   = 25
	newMailWindow   = 24 * time.Hour
)

func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	f := 0.8 + 0.4*rand.Float64()
	return time.Duration(float64(d) * f)
}

func (w *worker) pollInterval() time.Duration {
	w.mu.Lock()
	caps := w.caps
	w.mu.Unlock()
	if caps.PollInterval > 0 {
		return caps.PollInterval
	}
	if caps.Watch {
		return idleFolderPoll
	}
	return defaultPoll
}

func (w *worker) sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-w.wakeCh:
		return true
	case <-t.C:
		return true
	}
}

func (w *worker) loop(ctx context.Context) {
	defer close(w.done)
	backoff := time.Duration(0)
	for ctx.Err() == nil {
		checks := w.pendingChecks.Load()
		m, err := w.s.loadMailbox(ctx, w.s.d.Store.R, "", w.id)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			if !w.sleep(ctx, time.Minute) {
				return
			}
			continue
		}
		if w.s.hostedReadOnly() {
			// A hosted Hub whose plan ended: no syncing until it is renewed.
			w.mu.Lock()
			if w.watchCancel != nil {
				w.watchCancel()
				w.watchCancel = nil
			}
			w.mu.Unlock()
			if !w.sleep(ctx, time.Minute) {
				return
			}
			continue
		}
		if m.Paused || m.waitingForCredentials() && !w.s.authRetryDue(m) || w.s.locked(ctx, w.userID) {
			// Wait for credentials / unpause (both wake the worker); no push connection meanwhile.
			w.pendingChecks.CompareAndSwap(checks, 0)
			w.continuing = false
			w.mu.Lock()
			if w.watchCancel != nil {
				w.watchCancel()
				w.watchCancel = nil
			}
			w.mu.Unlock()
			if !w.sleep(ctx, 30*time.Minute) {
				return
			}
			continue
		}
		w.s.fixMicrosoftAddress(ctx, w)
		stepStart := time.Now()
		more, err := w.step(ctx)
		w.s.log.Debug("sync step", "mailbox", w.id, "took", time.Since(stepStart).Round(time.Millisecond), "more", more, "upserted", w.upserted, "err", err)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			delay := w.handleError(ctx, err, &backoff)
			if delay < 0 {
				continue // auth error: next iteration waits
			}
			if !w.sleep(ctx, delay) {
				return
			}
			continue
		}
		backoff = 0
		// Bodies of recent mail are fetched ahead on their own connection,
		// during a backfill too.
		w.kickPrefetch(ctx)
		if more {
			continue
		}
		w.ensureWatch(ctx)
		if !w.sleep(ctx, jitter(w.pollInterval())) {
			return
		}
	}
}

// throttleSurfaceAfter: a provider that keeps rate-limiting a mailbox's sync
// for this long (or asks for a pause at least this long) is shown to its
// owner. Shorter throttling is how quota-metered providers (Gmail) work and
// stays out of sight: the mailbox keeps its status and its progress.
const throttleSurfaceAfter = 15 * time.Minute

// A live mailbox surfaces a sync problem after this many consecutive failed
// steps or this long, whichever comes first: one timeout of a 10-second poll
// is not worth a banner.
const (
	failSurfaceCount = 3
	failSurfaceAfter = 5 * time.Minute
)

// Older engines saved IMAP connection limits as auth_error. Let those
// mailboxes run again with the existing credentials, even after a restart.
func (m *mailboxRow) waitingForCredentials() bool {
	if m.Status != StatusAuthError {
		return false
	}
	if provider.Kind(m.Provider) != provider.KindIMAP {
		return true
	}
	last := strings.ToLower(m.LastError)
	return !strings.HasPrefix(last, "authentication failed: login rejected [alert]: too many simultaneous connections") &&
		!strings.HasPrefix(last, "authentication failed: login rejected: too many simultaneous connections")
}

// authRetryEvery: a Google or Microsoft mailbox whose sign-in was rejected
// is tried again this often. A rejection is not always final (a token the
// provider turned down for a while, a clock that was off, a device that
// slept through the token's lifetime), and nobody should have to sign in
// again for a sign-in that works. A retry costs one token request.
const authRetryEvery = 30 * time.Minute

// authRetryDue reports whether an auth_error mailbox is due for a retry.
func (s *Service) authRetryDue(m *mailboxRow) bool {
	switch provider.Kind(m.Provider) {
	case provider.KindGmail, provider.KindMicrosoft:
	default:
		return false // a password the server rejected stays wrong
	}
	at, err := store.ParseTime(m.LastErrorAt)
	return err != nil || s.nowUTC().Sub(at) >= authRetryEvery
}

// handleError records a sync error; returns the delay before retrying (-1
// for auth errors, which wait for new credentials).
func (w *worker) handleError(ctx context.Context, err error, backoff *time.Duration) time.Duration {
	s := w.s
	if errors.Is(err, vault.ErrLocked) {
		return time.Minute // the next iteration waits for the unlock
	}
	if provider.IsAuthError(err) {
		s.setStatus(ctx, w.userID, w.id, StatusAuthError, msgAuthFailed, err)
		return -1
	}
	if *backoff == 0 {
		*backoff = minBackoff
	} else {
		*backoff *= 2
		if *backoff > maxBackoff {
			*backoff = maxBackoff
		}
	}
	delay := jitter(*backoff)
	ra, rateLimited := provider.RetryAfter(err)
	if rateLimited && ra > 0 {
		delay = ra
	}
	if rateLimited {
		now := s.now()
		w.mu.Lock()
		if w.throttledSince.IsZero() {
			w.throttledSince = now
		}
		since := w.throttledSince
		w.mu.Unlock()
		if now.Sub(since) < throttleSurfaceAfter && ra < throttleSurfaceAfter {
			// Normal operation: keep the status (backfilling with its
			// progress, or live); the error is only for the admin.
			s.log.Info("mailbox sync rate limited", "mailbox", w.id, "err", err, "retry", delay.Round(time.Second))
			s.noteSyncError(ctx, w.id, err)
			return delay
		}
	}
	now := s.now()
	w.mu.Lock()
	if w.failingSince.IsZero() {
		w.failingSince = now
	}
	w.failures++
	failures, since := w.failures, w.failingSince
	w.mu.Unlock()
	// The error itself is for the log and the admin (last_error); the mailbox
	// tells its owner what is wrong in plain words (syncerror.go).
	s.log.Warn("mailbox sync failed", "mailbox", w.id, "err", err, "retry", delay.Round(time.Second))
	where := "the mail server"
	m, lerr := s.loadMailbox(ctx, s.d.Store.R, "", w.id)
	if lerr == nil {
		where = serverName(m)
		if !rateLimited && m.Status == StatusLive && failures < failSurfaceCount && now.Sub(since) < failSurfaceAfter {
			s.noteSyncError(ctx, w.id, err)
			return delay
		}
	}
	s.setStatus(ctx, w.userID, w.id, StatusDegraded, syncProblem(err, where), err)
	return delay
}

// stepSucceeded ends a rate-limit streak.
func (w *worker) stepSucceeded() {
	w.mu.Lock()
	w.throttledSince = time.Time{}
	w.failingSince, w.failures = time.Time{}, 0
	w.mu.Unlock()
}

// noteSyncError records err for the admin (last_error) without changing
// what the mailbox shows.
func (s *Service) noteSyncError(ctx context.Context, mailboxID string, err error) {
	terr := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, e := tx.Exec(`UPDATE mail_mailboxes SET last_error = ?, last_error_at = ? WHERE id = ?`,
			truncate(err.Error(), 500), store.FormatTime(s.nowUTC()), mailboxID)
		return e
	})
	if terr != nil && !errors.Is(terr, context.Canceled) {
		s.log.Warn("record sync error", "mailbox", mailboxID, "err", terr)
	}
}

// setStatus updates the mailbox status (emitting a mailbox change when it
// changes) and records errors. Auth errors notify the user once.
func (s *Service) setStatus(ctx context.Context, userID, mailboxID, status, message string, cause error) {
	var notify bool
	var email string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		m, err := s.loadMailbox(ctx, tx, userID, mailboxID)
		if err != nil {
			return err
		}
		email = m.Email
		if message == msgAuthFailed && m.Config.IMAP != nil {
			// Some providers switch access off by themselves: say where to look.
			if help := providers.SignInHelp(m.Config.IMAP.Host); help != "" {
				message = help
			}
		}
		now := store.FormatTime(s.nowUTC())
		if cause != nil {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET last_error = ?, last_error_at = ? WHERE id = ?`, truncate(cause.Error(), 500), now, mailboxID); err != nil {
				return err
			}
		}
		if status == StatusAuthError && !m.AuthNotified {
			notify = true
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET auth_notified = 1 WHERE id = ?`, mailboxID); err != nil {
				return err
			}
		}
		if m.Status == StatusAuthError && status != StatusAuthError && m.AuthNotified {
			// The sign-in works again: a later rejection is reported again.
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET auth_notified = 0 WHERE id = ?`, mailboxID); err != nil {
				return err
			}
		}
		if m.Status == status && m.StatusMessage == message {
			return nil
		}
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET status = ?, status_message = ?, updated_at = ? WHERE id = ?`, status, message, now, mailboxID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, userID, mailboxID)
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.log.Warn("set mailbox status", "mailbox", mailboxID, "err", err)
		}
		return
	}
	if notify {
		s.Notify(ctx, core.Notification{
			ID: ids.New("ntf"), UserID: userID, Kind: core.NotifySystem, MailboxID: mailboxID,
			Title:   "Reconnect " + email,
			Subject: "Mail for " + email + " can't sync because the provider rejected the sign-in.",
			At:      s.nowUTC(),
		})
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// step performs one unit of work: pending provider operations, one Sync
// call, then new-mail processing. more reports that Sync has more to do.
func (w *worker) step(ctx context.Context) (more bool, err error) {
	if err := w.runOps(ctx); err != nil {
		return false, err
	}
	s := w.s
	if err := w.acquire(ctx); err != nil {
		return false, err
	}
	m, err := s.loadMailbox(ctx, s.d.Store.R, "", w.id)
	if err != nil {
		w.release()
		return false, err
	}
	// Watch or full mode (DIRECT-MODE.md §7); a switch restarts the sync.
	if mode := s.syncMode(ctx, w.userID); m.SyncMode != mode {
		if err := w.applyMode(ctx, m, mode); err != nil {
			w.release()
			return false, err
		}
		if m, err = s.loadMailbox(ctx, s.d.Store.R, "", w.id); err != nil {
			w.release()
			return false, err
		}
	}
	if s.auto != nil {
		w.recoverUnsettled(ctx)
	}
	a, caps, err := w.ensureAdapter(ctx)
	if err != nil {
		w.release()
		return false, err
	}
	w.watch = m.SyncMode == modeWatch
	w.upserted = 0
	w.bulk = !m.BackfillDone || m.Resyncing
	w.bulkSince = time.Time{}
	if w.bulk {
		since := m.BulkSince
		if since == "" {
			since = m.CreatedAt // the first backfill began when the mailbox was added
		}
		w.bulkSince, _ = store.ParseTime(since)
	}
	pending, err := s.pendingOpMessages(ctx, w.id)
	if err != nil {
		w.release()
		return false, err
	}
	w.mu.Lock()
	w.pending = pending
	w.mu.Unlock()
	if !m.BackfillDone && m.Status != StatusBackfilling {
		s.setStatus(ctx, w.userID, w.id, StatusBackfilling, "", nil)
	}
	opts := provider.SyncOptions{BatchSize: syncBatchSize}
	if s.d.Config != nil && s.d.Config.BackfillDays > 0 {
		opts.BackfillBefore = s.nowUTC().AddDate(0, 0, -s.d.Config.BackfillDays)
	}
	inbox := ""
	w.mu.Lock()
	inboxFirst := w.inboxFirst
	w.inboxFirst = false
	w.mu.Unlock()
	if w.watch {
		opts.BackfillBefore = s.nowUTC().Add(-watchWindow)
		inbox = s.inboxRemoteID(ctx, w.id)
		opts.Folders = []string{} // until the folder list is known
		if inbox != "" {
			opts.Folders = []string{inbox}
		}
	} else if inboxFirst && provider.Kind(m.Provider) == provider.KindIMAP && m.BackfillDone && !m.Resyncing {
		// New mail rang the IDLE doorbell: read INBOX alone (one SELECT)
		// instead of every folder; the other folders follow on the next poll.
		if ib := s.inboxRemoteID(ctx, w.id); ib != "" {
			opts.Folders = []string{ib}
		}
	}
	if !w.watch {
		// Full listings report when they end (relist.go). Watch mode lists
		// only the recent inbox; its retention is pruneWatch's job.
		opts.StartedAt = s.nowUTC()
	}
	if s.client() && !w.watch && !m.BackfillDone && !w.snapshotTried {
		// First download on a device: copy the list from the Hub, then
		// continue at the provider from the Hub's cursor (hubsnapshot.go).
		w.snapshotTried = true
		if st := w.importHubSnapshot(ctx, m); st != nil {
			m.SyncState = st
			if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
				_, err := tx.Exec(`UPDATE mail_mailboxes SET sync_state = ? WHERE id = ?`, st, w.id)
				return err
			}); err != nil {
				w.release()
				return false, err
			}
		}
	}
	if !w.continuing {
		w.roundChecks = w.pendingChecks.Load()
	}
	res, err := a.Sync(ctx, m.SyncState, w, opts)
	if err == nil && len(res.Relisted) > 0 && !w.watch {
		err = w.sweepRelisted(ctx, res.Relisted)
	}
	if err == nil && !w.repaired && m.BackfillDone && !w.watch {
		err = w.repairIncomplete(ctx, a)
	}
	if err == nil && !res.More {
		// Everything was read: what a folder reset left unmatched is gone.
		err = w.dropUnmatchedStale(ctx, opts)
	}
	morePrune := false
	if err == nil && w.watch && s.copyExpired(ctx, w.userID) {
		// Watch mode keeps the full copy until its retention ran out (syncmode.go).
		morePrune, err = w.pruneWatch(ctx)
	}
	w.release()
	_ = caps
	if err != nil {
		return false, err
	}
	if w.watch {
		// Adapters may report More for folders watch mode doesn't sync:
		// continue only while the step made progress (or the inbox just
		// became known).
		res.More = (res.More && w.upserted > 0) || morePrune || (inbox == "" && s.inboxRemoteID(ctx, w.id) != "")
		if s.syncMode(ctx, w.userID) != modeWatch {
			// The web app was used while this step ran: the Hub now holds
			// more than the watch window (evaluateMode already reported
			// done=false). This step's end is not the end of that backfill,
			// and its progress belongs to the watch window: the next step
			// applies the switch.
			res.More, res.Progress = true, 0
		}
	}
	w.stepSucceeded()
	if err := w.finishStep(ctx, m, res); err != nil {
		return false, err
	}
	w.refreshStats(ctx, m, res)
	if ids := w.takeNewMail(); len(ids) > 0 && !s.stopBeforeAnnounce {
		s.processNewMail(ctx, w, ids)
	}
	if err := w.runOps(ctx); err != nil {
		return false, err
	}
	w.continuing = res.More
	if !res.More && !w.pendingChecks.CompareAndSwap(w.roundChecks, 0) {
		// A newer check arrived. A retry delay may have consumed its wake.
		w.wake()
	}
	return res.More, nil
}

// finishStep persists the adapter state, status and backfill progress and
// flushes debounced invalidations.
func (w *worker) finishStep(ctx context.Context, m *mailboxRow, res provider.SyncResult) error {
	s := w.s
	now := s.nowUTC()
	state := res.State
	if len(state) == 0 {
		state = m.SyncState
	}
	progress := res.Progress
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}
	finished := !res.More
	if !finished && progress >= 1 {
		// 1 means done (backfill-done contract, CONTRACT.md): an adapter
		// that has nothing left to count but More to do is not there yet.
		progress = 0.99
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		cur, err := s.loadMailbox(ctx, tx, "", w.id)
		if err != nil {
			return err
		}
		// Progress never goes back within one backfill (a folder whose size
		// becomes known later grows the total); a new backfill starts at 0
		// with done=false (applyMode, startFullCopy).
		progress = max(progress, cur.BackfillProgress)
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET sync_state = ?, last_sync_at = ? WHERE id = ?`, state, store.FormatTime(now), w.id); err != nil {
			return err
		}
		emit := false
		if !cur.BackfillDone {
			if finished {
				if _, err := tx.Exec(`UPDATE mail_mailboxes SET backfill_done = 1, backfill_progress = 1, live_since = ? WHERE id = ?`, store.FormatTime(now), w.id); err != nil {
					return err
				}
				emit = true
			} else if progress != cur.BackfillProgress {
				if _, err := tx.Exec(`UPDATE mail_mailboxes SET backfill_progress = ? WHERE id = ?`, progress, w.id); err != nil {
					return err
				}
				// Progress alone is announced at most every invalidateEvery,
				// whether or not this step stored anything.
				if now.Sub(w.lastProgress) >= invalidateEvery {
					emit = true
				}
			}
		}
		if cur.Resyncing && finished {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET resyncing = 0, bulk_since = NULL WHERE id = ?`, w.id); err != nil {
				return err
			}
		}
		status := cur.Status
		if finished || cur.BackfillDone {
			if status != StatusLive && status != StatusPaused {
				status = StatusLive
				emit = true
			}
		} else if status != StatusBackfilling {
			status = StatusBackfilling
			emit = true
		}
		if status != cur.Status || cur.StatusMessage != "" && status == StatusLive {
			// A sign-in that works again can be reported again when it fails.
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET status = ?, status_message = '',
				auth_notified = CASE WHEN ? = 'auth_error' THEN 0 ELSE auth_notified END WHERE id = ?`, status, cur.Status, w.id); err != nil {
				return err
			}
			emit = true
		}
		// While history is stored the counts are refreshed every
		// invalidateEvery. Lists are not: the head of each list was announced
		// thread by thread (emitListHeads) and the rest is below what a client
		// shows. They are invalidated when something else changed them
		// (dirty), and once when the backfill or resync ends.
		//
		// The end of a backfill or resync always invalidates both, whatever
		// this process saw: listsStale and countsDirty live in memory, and a
		// Hub restarted after the last history was stored would otherwise
		// never tell clients that their lists are incomplete.
		endOfBulk := finished && (!cur.BackfillDone || cur.Resyncing)
		if (w.dirty || w.countsDirty || endOfBulk) && (finished || now.Sub(w.lastInvalidate) >= invalidateEvery) {
			data := map[string]string{"mailboxId": w.id}
			if w.dirty || endOfBulk {
				if err := s.d.Changes.Upsert(tx, w.userID, entInvalidate, "threads", data); err != nil {
					return err
				}
				w.listsStale = false
			}
			if err := s.d.Changes.Upsert(tx, w.userID, entInvalidate, "counts", data); err != nil {
				return err
			}
			w.dirty, w.countsDirty = false, false
			w.lastInvalidate = now
			emit = true
		}
		if finished && (!cur.BackfillDone || cur.Resyncing) {
			// Folder counts were not emitted while backfilling. They are kept
			// by triggers; a full recount here costs one pass per backfill and
			// repairs a counter that ever went wrong.
			if !s.noRecount {
				if err := s.recountFolders(ctx, tx, w.id); err != nil {
					return err
				}
			}
			fids, err := queryStrings(ctx, tx, `SELECT id FROM mail_folders WHERE mailbox_id = ?`, w.id)
			if err != nil {
				return err
			}
			if err := s.emitFolders(ctx, tx, w.userID, fids); err != nil {
				return err
			}
		}
		if emit {
			w.lastProgress = now
			return s.emitMailbox(ctx, tx, w.userID, w.id)
		}
		return nil
	})
}

// statsEverySteps: during a backfill the planner's statistics are checked
// every this many steps (PRAGMA optimize: a no-op unless a table has none or
// grew tenfold).
const statsEverySteps = 10

// refreshStats keeps the query planner's statistics in step with a mailbox
// that is filling up: without them SQLite plans as if every index were
// equally selective. Checked regularly while a backfill or resync runs,
// re-sampled in full when it ends.
func (w *worker) refreshStats(ctx context.Context, m *mailboxRow, res provider.SyncResult) {
	if m.BackfillDone && !m.Resyncing {
		return
	}
	s := w.s
	var err error
	if !res.More {
		w.bulkSteps = 0
		err = s.d.Store.Analyze(ctx)
	} else if w.bulkSteps++; w.bulkSteps%statsEverySteps == 1 {
		err = s.d.Store.Optimize(ctx)
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("refresh query statistics", "mailbox", w.id, "err", err)
	}
}

func (s *Service) emitInvalidate(tx *store.Tx, userID, mailboxID string) error {
	data := map[string]string{"mailboxId": mailboxID}
	if err := s.d.Changes.Upsert(tx, userID, entInvalidate, "threads", data); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entInvalidate, "counts", data)
}

func (w *worker) takeNewMail() []string {
	out := w.newMail
	w.newMail = nil
	return uniq(out)
}

// ensureWatch starts the Watch goroutine when the adapter supports it.
func (w *worker) ensureWatch(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.adapter == nil || !w.caps.Watch || w.watchCancel != nil {
		return
	}
	a := w.adapter
	wctx, cancel := context.WithCancel(ctx)
	w.watchCancel = cancel
	go func() {
		backoff := 5 * time.Second
		for wctx.Err() == nil {
			start := time.Now()
			err := a.Watch(wctx, func() {
				w.s.log.Debug("watch wake", "mailbox", w.id)
				w.mu.Lock()
				w.inboxFirst = true
				w.mu.Unlock()
				w.wake()
			})
			if wctx.Err() != nil {
				return
			}
			if errors.Is(err, provider.ErrNotSupported) || provider.IsAuthError(err) {
				return
			}
			if time.Since(start) > 5*time.Minute {
				backoff = 5 * time.Second
			}
			w.wake() // catch up on anything missed while disconnected
			t := time.NewTimer(jitter(backoff))
			select {
			case <-wctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			if backoff *= 2; backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}()
}

// syncNow runs steps until the adapter reports no more work (tests and
// synchronous resyncs).
func (s *Service) syncNow(ctx context.Context, mailboxID string) error {
	m, err := s.loadMailbox(ctx, s.d.Store.R, "", mailboxID)
	if err != nil {
		return err
	}
	w := s.getWorker(m.ID, m.UserID)
	for i := 0; i < 10000; i++ {
		more, err := w.step(ctx)
		if err != nil {
			var b time.Duration
			w.handleError(ctx, err, &b)
			return err
		}
		if !more {
			return nil
		}
	}
	return fmt.Errorf("sync did not finish")
}

// locked reports whether the user's data is locked (zero-access encryption,
// docs/dev/ZERO-ACCESS.md): their mailboxes wait for a device to unlock it,
// which wakes them (Run registers that).
func (s *Service) hostedReadOnly() bool {
	return s.d.Hosted != nil && s.d.Hosted.ReadOnly()
}

func (s *Service) locked(ctx context.Context, userID string) bool {
	return s.d.Vault != nil && s.d.Vault.Locked(ctx, userID)
}
