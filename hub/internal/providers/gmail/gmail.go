// Package gmail implements provider.Adapter on top of the Gmail REST API
// (https://developers.google.com/gmail/api/reference/rest) with plain
// net/http + encoding/json. Access tokens come from
// provider.Credentials.OAuth (the Hub persists refreshed tokens).
//
// # Model
//
//   - Labels are folders (Caps.Labels): a message may be in several folders.
//     System labels map to roles: INBOX→inbox, SENT→sent, DRAFT→drafts,
//     SPAM→spam, TRASH→trash, STARRED→starred, IMPORTANT→important. User
//     labels are custom folders; "a/b" nests under the label named "a" when
//     it exists. UNREAD, CHAT and CATEGORY_* labels are not reported as
//     folders (UNREAD is the Seen flag; categories are tabs, not folders;
//     CHAT is legacy Hangouts history, which is also excluded from backfill).
//   - Message.FolderRemoteIDs / FlagUpdate.FolderRemoteIDs list only labels
//     that are reported folders. An archived message with no user labels has
//     an empty (non-nil) list: it only lives in "All Mail", which the API
//     does not expose as a label.
//   - Seen = !UNREAD, Flagged = STARRED, Draft = DRAFT. Gmail has no
//     answered state: Answered is always false and OpSetAnswered is a
//     successful no-op. Custom keywords are not supported (Caps.Keywords is
//     false); use labels instead.
//   - ProviderThreadID is the Gmail threadId. Message IDs are stable, so
//     OperationResult.Moved is always empty.
//   - Gmail stores sent mail itself (Caps.ServerSavesSent).
//
// # Sync
//
// State is a small JSON object: {"v":1,"historyId":"…","labels":"<hash>",
// "backfill":{"pageToken":"…","fetched":N,"total":N,"q":"…"}} (well under
// 1 KiB). On the first call the label list is reported (complete=true), the
// current historyId is captured from users.getProfile BEFORE the backfill
// starts, and the first page of messages.list (newest first, spam and trash
// included, `after:YYYY/MM/DD` when SyncOptions.BackfillBefore is set) is
// fetched. Each further call while the backfill is running first applies
// history.list increments (so new mail shows up immediately) and then
// fetches one more page; SyncResult.More is true until the last page. Message
// metadata is fetched through the Gmail batch endpoint (≤25 messages.get
// format=metadata calls per HTTP request) with retries for rate-limited
// parts. Every call is paced by the Google user's quota budget (quota.go).
//
// Increments come from history.list (messageAdded, messageDeleted,
// labelAdded, labelRemoved), coalesced per message: added messages are
// fetched and Upserted, label changes become Flags with the complete new
// folder membership (a label change that adds INBOX is fetched and Upserted
// instead, so an old message moved back to the inbox appears even if it was
// outside the backfill window), deletions become Delete. If history.list
// answers 404 (the historyId expired) the adapter restarts a full backfill
// with a fresh historyId. It never emits deletes for that resync: Upsert is
// idempotent by RemoteID and the engine keeps messages it doesn't see again.
//
// The label list is fetched on every Sync step (one cheap call) and reported
// again only when its structure changed. Folder counts (Total/Unread) are
// filled from labels.get for the system-role labels when the list is
// reported; user labels report -1. SyncOptions.Folders is ignored: Gmail
// history is account-wide, so a full incremental step is as cheap.
//
// Live updates: Pub/Sub push needs a publicly reachable Hub, so Watch is an
// IMAP IDLE "doorbell" instead: one connection to imap.gmail.com:993 (TLS,
// SASL XOAUTH2 with the same access token; the https://mail.google.com/
// scope covers IMAP) that only wakes the engine when INBOX changes, after
// which a normal history.list step runs. If IMAP is unavailable for the
// account (e.g. disabled by a Workspace admin) Watch returns
// provider.ErrNotSupported, Caps.Watch turns false and the engine keeps
// polling every PollInterval (10 s).
//
// # Errors
//
// 401 and permission 403s → *provider.AuthError; 403 rateLimitExceeded /
// userRateLimitExceeded and 429 pause the quota budget (Retry-After is
// honoured) and are retried; only a lasting throttle reaches the engine as
// *provider.RateLimitError; 404 and other 4xx → *provider.PermanentError; 5xx and network
// failures are plain (retryable) errors. Tokens and message contents are
// never logged.
package gmail

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emersion/go-message/charset"
	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/imap"
	"postern/hub/internal/providers/internal/restutil"
)

// Kind is the provider kind implemented by this package.
const Kind = provider.KindGmail

// Scopes are the OAuth scopes the Hub must request for this adapter.
//
// "https://mail.google.com/" (full mailbox access) is required because it is
// the only scope that allows permanent deletion (messages.batchDelete);
// gmail.modify can read, label, trash and send but cannot delete for good.
// It also covers sending (messages.send) and label management.
var Scopes = []string{"https://mail.google.com/"}

const (
	defaultBaseURL = "https://gmail.googleapis.com"
	apiPrefix      = "/gmail/v1/users/me"
	batchPath      = "/batch/gmail/v1"
	uploadSendPath = "/upload/gmail/v1/users/me/messages/send"

	// Gmail's IMAP announces new mail 10-20 s late, so the doorbell alone
	// is slow; an idle step is one history.list (2 quota units), so a short
	// poll costs about 12 of the 15,000 units per minute.
	pollInterval     = 10 * time.Second
	defaultBatchSize = 200
	maxBatchSize     = 500 // messages.list maxResults limit
	// Calls per batch request. Google allows 50 but answers large batches
	// with "too many concurrent requests" (the parts run in parallel); 25
	// also keeps each request's units small, so pacing stays smooth.
	batchGetChunk   = 25
	maxBatchRetries = 3
	modifyChunk     = 1000 // batchModify / batchDelete id limit
	maxHistoryPages = 10
	historyPageSize = 500
	inlineSendLimit = 4 << 20 // larger messages use the media upload endpoint
	sendTimeout     = 3 * time.Minute
	rawFetchTimeout = 3 * time.Minute
)

// doorbellServer is Gmail's IMAP endpoint used by Watch.
var doorbellServer = provider.ServerConfig{Host: "imap.gmail.com", Port: 993, Security: provider.SecurityTLS}

// System label IDs.
const (
	labelInbox     = "INBOX"
	labelSent      = "SENT"
	labelDraft     = "DRAFT"
	labelSpam      = "SPAM"
	labelTrash     = "TRASH"
	labelStarred   = "STARRED"
	labelImportant = "IMPORTANT"
	labelUnread    = "UNREAD"
	labelChat      = "CHAT"
)

// Adapter is a Gmail API account. Not safe for concurrent use (see package
// provider).
type Adapter struct {
	email     string
	ts        oauth2.TokenSource
	baseURL   string
	client    *http.Client
	ownClient bool
	log       *slog.Logger
	now       func() time.Time
	sleep     func(context.Context, time.Duration) error
	dec       *mime.WordDecoder

	quota *userQuota // the Google user's request budget, shared in the process (quota.go)

	doorbell provider.ServerConfig // IMAP endpoint for Watch (tests point it at devmail)
	noWatch  atomic.Bool           // set when Watch found IMAP unusable

	// The label list as last read (labels.go: syncLabels).
	labelMu     sync.Mutex
	labels      []apiLabel
	labelsAt    time.Time
	labelsKnown map[string]bool
	labelsStale bool
}

var _ provider.Adapter = (*Adapter)(nil)

// New constructs a Gmail adapter. It performs no I/O.
func New(cfg provider.Config) (provider.Adapter, error) {
	return newAdapter(cfg, defaultBaseURL), nil
}

func newAdapter(cfg provider.Config, baseURL string) *Adapter {
	a := &Adapter{
		email:   cfg.Email,
		ts:      cfg.Creds.OAuth,
		baseURL: baseURL,
		client:  cfg.HTTPClient,
		log:     cfg.Logger,
		now:     cfg.Now,
		sleep:   sleepCtx,
		dec:     &mime.WordDecoder{CharsetReader: charset.Reader},
		quota:   quotaFor(cfg.Email, cfg.QuotaShare),

		doorbell: doorbellServer,
	}
	if a.client == nil {
		a.client = restutil.NewHTTPClient()
		a.ownClient = true
	}
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
	if a.now == nil {
		a.now = time.Now
	}
	return a
}

// Kind implements provider.Adapter.
func (a *Adapter) Kind() provider.Kind { return Kind }

// Caps implements provider.Adapter.
func (a *Adapter) Caps() provider.Caps {
	return provider.Caps{
		Labels:          true,
		ServerSavesSent: true,
		Watch:           a.ts != nil && !a.noWatch.Load(),
		PollInterval:    pollInterval,
		Threads:         true,
		Keywords:        false,
		FolderCreate:    true,
	}
}

// Check validates the token and API access with users.getProfile.
func (a *Adapter) Check(ctx context.Context) error {
	_, err := a.profile(ctx)
	return err
}

// Watch is the IMAP IDLE doorbell on INBOX (see the package doc). It blocks
// until ctx ends, reconnecting by itself; it returns
// provider.ErrNotSupported (and Caps.Watch turns false) when Gmail rejects
// IMAP for this account.
func (a *Adapter) Watch(ctx context.Context, wake func()) error {
	if a.ts == nil || a.noWatch.Load() {
		return provider.ErrNotSupported
	}
	err := imap.WatchInbox(ctx, imap.DoorbellConfig{
		Server:   a.doorbell,
		Username: a.email,
		Token:    a.ts,
		Logger:   a.log.With("doorbell", "gmail-imap"),
	}, wake)
	if errors.Is(err, provider.ErrNotSupported) {
		a.noWatch.Store(true)
	}
	return err
}

// Close releases idle HTTP connections of the adapter's own client.
func (a *Adapter) Close() error {
	if a.ownClient {
		a.client.CloseIdleConnections()
	}
	return nil
}

type profileResp struct {
	EmailAddress  string `json:"emailAddress"`
	MessagesTotal int    `json:"messagesTotal"`
	ThreadsTotal  int    `json:"threadsTotal"`
	HistoryID     string `json:"historyId"`
}

func (a *Adapter) profile(ctx context.Context) (*profileResp, error) {
	var p profileResp
	if err := a.call(ctx, http.MethodGet, "/profile", nil, nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
