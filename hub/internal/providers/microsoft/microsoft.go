// Package microsoft implements the provider adapter for Microsoft 365 and
// Outlook.com mailboxes via Microsoft Graph (REST, OAuth bearer tokens).
//
// Design notes (read before changing):
//
//   - Every request sends `Prefer: IdType="ImmutableId"`, so message IDs stay
//     stable across folder moves. MessageRef.RemoteID is the immutable ID and
//     MessageRef.FolderRemoteID is always empty (Graph is not Labels-capable:
//     every message lives in exactly one folder, Message.FolderRemoteIDs is
//     [parentFolderId]).
//
//   - Folders come from /me/mailFolders (recursively through childFolders).
//     Roles are resolved by asking Graph for the well-known folder names
//     (inbox, sentitems, drafts, archive, deleteditems, junkemail, ...) once
//     and caching the IDs in the sync state. Outbox, Conversation History and
//     Sync Issues (with their subtrees) are not reported: they hold transient
//     or non-mail items. The folder list is refreshed on the first Sync and
//     then every folderRefreshInterval (or when a folder vanishes).
//
//   - Messages sync per folder with /me/mailFolders/{id}/messages/delta. The
//     initial round is ordered `receivedDateTime desc` (newest first) and
//     optionally filtered with `receivedDateTime ge BackfillBefore`; it is
//     paged with `Prefer: odata.maxpagesize`, one page per folder per Sync
//     call (More=true until every folder has a deltaLink). Later rounds
//     follow the stored deltaLink. Changed items are reported with Upsert
//     (Graph returns the whole selected object); `@removed` items are
//     verified with a GET first: if the message still exists in another
//     synced folder it was moved, the destination folder's delta reports it,
//     and no Delete is emitted (this avoids deleting a message whose move was
//     seen in two different Sync steps). A 410 / SyncStateNotFound on a
//     deltaLink restarts that folder's delta round from scratch (no Delete,
//     no ResetFolder: immutable IDs stay valid).
//
//   - Graph's delta query does not return internetMessageHeaders, so the
//     adapter enriches messages with a $batch GET of internetMessageHeaders
//     (In-Reply-To, References, List-Unsubscribe, List-Unsubscribe-Post,
//     List-Id, Authentication-Results, Auto-Submitted, Precedence,
//     X-Auto-Response-Suppress). During backfill only messages received in
//     the last headerWindow are enriched; in incremental rounds new messages
//     (newer than the folder's high-water mark) and every message of small
//     pages are enriched. Upserts of other (older, already-known) messages
//     carry Headers == nil, InReplyTo == "" and References == nil.
//
//   - Graph exposes no "answered" state and no message size in v1.0:
//     Message.Answered is always false, Message.Size is 0 and OpSetAnswered
//     returns provider.ErrNotSupported.
//
//   - Keywords/tags map to Outlook categories.
//
//   - Send uses POST /me/sendMail with the base64-encoded MIME message.
//     Graph takes recipients from the MIME headers, so envelope recipients
//     missing from To/Cc (i.e. Bcc) are added as a Bcc header before
//     submission; Exchange strips it for the other recipients and keeps it in
//     Sent Items. Graph saves the sent copy (ServerSavesSent). MIME submissions
//     are limited to 4 MB of base64 by Graph; larger messages fail with a
//     PermanentError (upload sessions are not implemented).
//
//   - Watch: Graph webhooks need a publicly reachable Hub, so Watch is an
//     IMAP IDLE "doorbell" on INBOX instead: one connection to
//     outlook.office365.com:993 (TLS, SASL XOAUTH2) with a token for
//     https://outlook.office.com/IMAP.AccessAsUser.All from
//     provider.Credentials.IMAPOAuth (minted from the same refresh token, see
//     IMAPTokenSource). It only wakes the engine, which then runs a normal
//     delta step. Without IMAPOAuth Caps.Watch is false. If IMAP is disabled
//     for the mailbox or tenant, Watch returns provider.ErrNotSupported,
//     Caps.Watch turns false and the engine keeps polling every PollInterval.
//
// Errors: 401 → *provider.AuthError; 403 → *provider.AuthError (missing
// consent / access denied) except throttling codes (→ RateLimitError) and a
// few known non-auth codes (quota, size, send-as → PermanentError); 429/503
// → *provider.RateLimitError honouring Retry-After; 404/410 and other 4xx →
// *provider.PermanentError; 5xx and network errors are returned as plain
// (retryable) errors.
package microsoft

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/imap"
	"postern/hub/internal/providers/internal/restutil"
)

// Kind is the provider kind implemented by this package.
const Kind = provider.KindMicrosoft

// Scopes are the delegated Microsoft Graph permissions the Hub requests:
// read/write mail (sync, flags, moves, folders), send mail, read the
// signed-in user's profile (address), offline_access for a refresh token,
// plus openid/email so the ID token names the account.
var Scopes = []string{
	"https://graph.microsoft.com/Mail.ReadWrite",
	"https://graph.microsoft.com/Mail.Send",
	"https://graph.microsoft.com/User.Read",
	"offline_access",
	"openid",
	"email",
}

// IMAPScope is the delegated permission for IMAP (the Watch doorbell). It
// belongs to another resource (outlook.office.com) than the Graph scopes, so
// Microsoft issues its tokens separately: request it at consent time (device
// code request) next to Scopes, then mint IMAP tokens from the same refresh
// token with IMAPScopes (IMAPTokenSource).
const IMAPScope = "https://outlook.office.com/IMAP.AccessAsUser.All"

// IMAPScopes are the scopes of an IMAP token refresh.
var IMAPScopes = []string{IMAPScope, "offline_access"}

// doorbellServer is Outlook's IMAP endpoint used by Watch.
var doorbellServer = provider.ServerConfig{Host: "outlook.office365.com", Port: 993, Security: provider.SecurityTLS}

// DefaultBaseURL is the Graph v1.0 endpoint.
const DefaultBaseURL = "https://graph.microsoft.com/v1.0"

const (
	pollInterval          = 45 * time.Second
	folderRefreshInterval = 10 * time.Minute
	headerWindow          = 30 * 24 * time.Hour
	defaultBatchSize      = 200
	maxPageSize           = 500 // Graph caps message delta pages at a few hundred
	maxIncrementalPages   = 10  // pages followed per folder per incremental step
	smallPageEnrichAll    = 50  // incremental pages up to this size are fully enriched
	batchLimit            = 20  // Graph JSON $batch limit
	maxRawSize            = 150 << 20
	maxSendBase64         = 4 << 20
	requestTimeout        = 60 * time.Second
)

// Adapter is a Microsoft Graph mailbox. It is not safe for concurrent use
// (see provider.Adapter).
type Adapter struct {
	cfg     provider.Config
	base    string // base URL without trailing slash, e.g. https://graph.microsoft.com/v1.0
	origin  string // scheme://host of base, used to validate next/delta links
	http    *http.Client
	ownHTTP bool
	log     *slog.Logger
	now     func() time.Time

	mu        sync.Mutex
	folders   map[string]folderInfo // last listing, by ID
	wellKnown map[string]string     // well-known name → folder ID

	doorbell provider.ServerConfig // IMAP endpoint for Watch (tests point it at devmail)
	noWatch  atomic.Bool           // set when Watch found IMAP unusable

	// root replaces "/me" in every API path: "/me", or "/users/{address}"
	// for a shared or delegated mailbox (Config.GraphUser).
	root string
}

var _ provider.Adapter = (*Adapter)(nil)

// New constructs a Graph adapter. It performs no I/O.
func New(cfg provider.Config) (provider.Adapter, error) {
	return newAdapter(cfg, DefaultBaseURL)
}

func newAdapter(cfg provider.Config, baseURL string) (*Adapter, error) {
	if cfg.Kind != "" && cfg.Kind != Kind {
		return nil, errors.New("microsoft: wrong provider kind " + string(cfg.Kind))
	}
	if cfg.Creds.OAuth == nil {
		return nil, errors.New("microsoft: OAuth credentials required")
	}
	base := strings.TrimRight(baseURL, "/")
	origin := base
	if i := strings.Index(base, "://"); i >= 0 {
		if j := strings.IndexByte(base[i+3:], '/'); j >= 0 {
			origin = base[:i+3+j]
		}
	}
	a := &Adapter{
		cfg:    cfg,
		base:   base,
		origin: origin,
		log:    cfg.Logger,
		now:    cfg.Now,

		doorbell: doorbellServer,
		root:     "/me",
	}
	if u := strings.TrimSpace(cfg.GraphUser); u != "" {
		a.root = "/users/" + url.PathEscape(u)
	}
	if cfg.HTTPClient != nil {
		a.http = cfg.HTTPClient
	} else {
		a.http = restutil.NewHTTPClient()
		a.ownHTTP = true
	}
	if a.log == nil {
		a.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if a.now == nil {
		a.now = time.Now
	}
	return a, nil
}

// Kind implements provider.Adapter.
func (a *Adapter) Kind() provider.Kind { return Kind }

// Caps implements provider.Adapter.
func (a *Adapter) Caps() provider.Caps {
	return provider.Caps{
		Labels:          false,
		ServerSavesSent: true,
		// The IMAP doorbell signs in as the user: it can't watch a shared mailbox (polled).
		Watch:        a.cfg.Creds.IMAPOAuth != nil && !a.noWatch.Load() && a.root == "/me",
		PollInterval: pollInterval,
		Threads:      true,
		Keywords:     true,
		FolderCreate: true,
	}
}

// Check validates the token and mail access with a cheap request.
func (a *Adapter) Check(ctx context.Context) error {
	var out struct {
		ID string `json:"id"`
	}
	return a.getJSON(ctx, "/me/mailFolders/inbox?$select=id", &out)
}

// Watch is the IMAP IDLE doorbell on INBOX (see the package doc). It blocks
// until ctx ends, reconnecting by itself; it returns
// provider.ErrNotSupported without Creds.IMAPOAuth, and (turning Caps.Watch
// false) when Outlook rejects IMAP for this mailbox.
func (a *Adapter) Watch(ctx context.Context, wake func()) error {
	ts := a.cfg.Creds.IMAPOAuth
	if ts == nil || a.noWatch.Load() || a.root != "/me" {
		return provider.ErrNotSupported
	}
	user := a.cfg.Creds.Username
	if user == "" {
		user = a.cfg.Email
	}
	err := imap.WatchInbox(ctx, imap.DoorbellConfig{
		Server:   a.doorbell,
		Username: user,
		Token:    ts,
		Logger:   a.log.With("doorbell", "outlook-imap"),
	}, wake)
	if errors.Is(err, provider.ErrNotSupported) {
		a.noWatch.Store(true)
	}
	return err
}

// Close releases idle HTTP connections of the adapter's own client.
func (a *Adapter) Close() error {
	if a.ownHTTP {
		a.http.CloseIdleConnections()
	}
	return nil
}
