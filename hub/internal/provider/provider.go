// Package provider defines the contract between the Hub's sync engine
// (internal/mail) and the per-provider adapters (internal/providers/...).
//
// The sync engine owns storage, threading, the change log and scheduling. An
// adapter only talks to one remote account and translates between the remote
// protocol (IMAP/SMTP, Gmail API, Microsoft Graph, JMAP) and the types below.
//
// Adapters are NOT safe for concurrent use: the sync engine serializes calls
// per mailbox, except Watch, which runs on its own goroutine and must use its
// own connection.
package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/oauth2"

	"postern/hub/internal/core"
)

// Address is an email address with an optional display name.
type Address = core.Address

// Kind identifies an adapter implementation (protocol ProviderKind).
type Kind string

const (
	KindIMAP      Kind = "imap"      // IMAP + SMTP (iCloud, Yahoo, Fastmail-IMAP, Gmail with app password, any server)
	KindGmail     Kind = "gmail"     // Gmail REST API with OAuth
	KindMicrosoft Kind = "microsoft" // Microsoft Graph with OAuth
	KindJMAP      Kind = "jmap"      // JMAP (RFC 8620/8621), e.g. Fastmail
)

// Security is the transport security for IMAP/SMTP.
type Security string

const (
	SecurityTLS      Security = "tls"      // implicit TLS (IMAPS 993, SMTPS 465)
	SecurityStartTLS Security = "starttls" // STARTTLS upgrade (IMAP 143, submission 587)
	SecurityNone     Security = "none"     // plaintext; only for localhost/testing
)

// ServerConfig is a host/port/security triple.
type ServerConfig struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security Security `json:"security"`
	// InsecureSkipVerify disables certificate verification (self-signed
	// servers on a LAN). Off by default; the UI warns when enabling it.
	InsecureSkipVerify bool `json:"insecureSkipVerify,omitempty"`
}

// Credentials are decrypted by the Hub just before constructing an adapter.
// Never log them.
type Credentials struct {
	Username string // IMAP/SMTP login (defaults to Config.Email when empty)
	Password string // password or app-specific password
	Token    string // JMAP API token
	// OAuth supplies access tokens (Gmail, Microsoft, IMAP/SMTP XOAUTH2). The
	// Hub persists refreshed tokens; adapters just call Token().
	OAuth oauth2.TokenSource
	// IMAPOAuth supplies tokens for the IMAP IDLE "doorbell" when the provider
	// needs a different audience than its API (Microsoft: scope
	// https://outlook.office.com/IMAP.AccessAsUser.All). Nil means use OAuth
	// (Gmail's https://mail.google.com/ token works for both).
	IMAPOAuth oauth2.TokenSource
}

// Config configures one adapter instance (one remote account).
type Config struct {
	Kind           Kind
	Email          string
	IMAP           *ServerConfig // KindIMAP
	SMTP           *ServerConfig // KindIMAP
	JMAPSessionURL string        // KindJMAP
	Creds          Credentials
	Logger         *slog.Logger
	HTTPClient     *http.Client // optional; adapters fall back to a client with sane timeouts
	// Now is used for testability; nil means time.Now.
	Now func() time.Time
	// QuotaShare is the fraction (0..1] of the provider's per-user API quota
	// this engine may use; the rest is left to the other engines (Hub,
	// phone, desktop) syncing the same account with the same API project.
	// 0 means the adapter's default. Only quota-metered APIs (Gmail) use it.
	QuotaShare float64
	// GraphUser (Microsoft): open the shared or delegated mailbox of this
	// address (/users/{GraphUser}) with the signed-in user's token instead of
	// their own (/me). Email is then that address too.
	GraphUser string
}

type backgroundKey struct{}

// Background marks ctx as work nobody is waiting for (bodies fetched ahead,
// read-ahead). Adapters with a request budget serve such calls after the
// ones a person is waiting for. Sync is always background work.
func Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

type fetchLimitKey struct{}

// WithFetchLimit asks FetchRaw to give up with ErrTooLarge instead of
// downloading a message larger than n bytes (bodies fetched ahead of time on
// a small Hub; size unknown beforehand, e.g. Graph).
func WithFetchLimit(ctx context.Context, n int64) context.Context {
	return context.WithValue(ctx, fetchLimitKey{}, n)
}

// FetchLimit returns the limit set with WithFetchLimit (0 = none).
func FetchLimit(ctx context.Context) int64 {
	n, _ := ctx.Value(fetchLimitKey{}).(int64)
	return n
}

// ErrTooLarge: the message is larger than the context's FetchLimit. It is
// neither permanent nor a reason to retry: fetch it when someone opens it.
var ErrTooLarge = errors.New("provider: message larger than the fetch limit")

// IsBackground reports whether ctx was marked with Background.
func IsBackground(ctx context.Context) bool {
	b, _ := ctx.Value(backgroundKey{}).(bool)
	return b
}

// Factory constructs an adapter. It must not perform network I/O; connections
// are established lazily (Check, Sync, ...).
type Factory func(cfg Config) (Adapter, error)

// Registry maps kinds to factories. internal/providers.Registry() returns the
// full set.
type Registry map[Kind]Factory

// New constructs an adapter for cfg.Kind.
func (r Registry) New(cfg Config) (Adapter, error) {
	f, ok := r[cfg.Kind]
	if !ok {
		return nil, fmt.Errorf("provider: no adapter for kind %q", cfg.Kind)
	}
	return f(cfg)
}

// FolderRole is the special-use role of a folder (protocol FolderRole).
type FolderRole string

const (
	RoleInbox     FolderRole = "inbox"
	RoleSent      FolderRole = "sent"
	RoleDrafts    FolderRole = "drafts"
	RoleArchive   FolderRole = "archive"
	RoleTrash     FolderRole = "trash"
	RoleSpam      FolderRole = "spam"
	RoleAll       FolderRole = "all"       // Gmail "All Mail"
	RoleImportant FolderRole = "important" // Gmail "Important"
	RoleStarred   FolderRole = "starred"   // Gmail "Starred" (virtual)
	RoleCustom    FolderRole = "custom"
)

// Folder is a remote folder, Gmail label or JMAP mailbox.
type Folder struct {
	// RemoteID is stable for the folder's lifetime: IMAP mailbox name (raw,
	// as sent by the server), Gmail label ID, Graph folder ID, JMAP mailbox ID.
	RemoteID       string
	Name           string // display name of the last path component (decoded)
	Path           string // full display path joined with "/", e.g. "Clients/Acme"
	ParentRemoteID string // "" for top level
	Role           FolderRole
	Selectable     bool // false for container-only IMAP folders (\Noselect)
	Total          int  // -1 if unknown
	Unread         int  // -1 if unknown
}

// Caps describes adapter capabilities the sync engine adapts to.
type Caps struct {
	// Labels: a message can be in several folders at once (Gmail labels, JMAP
	// mailboxes). When false (IMAP, Graph) every message is in exactly one
	// folder and a move changes its location.
	Labels bool
	// ServerSavesSent: the provider stores a copy of sent mail itself. When
	// false the engine passes SentFolderRemoteID and the adapter APPENDs.
	ServerSavesSent bool
	// Watch: Watch delivers push notifications (IMAP IDLE, JMAP EventSource).
	// When false the engine polls (PollInterval).
	Watch bool
	// PollInterval suggests how often to call Sync when idle (0 = default).
	PollInterval time.Duration
	// Threads: messages carry ProviderThreadID.
	Threads bool
	// Keywords: custom keywords/categories are supported (used for tags).
	Keywords bool
	// FolderCreate: CreateFolder is supported.
	FolderCreate bool
}

// MessageRef identifies a message at the provider.
type MessageRef struct {
	// RemoteID: IMAP "<uidvalidity>:<uid>"; Gmail message ID; Graph immutable
	// ID; JMAP Email id.
	RemoteID string `json:"remoteId"`
	// FolderRemoteID is required for IMAP (a UID is only meaningful within a
	// folder) and empty for other kinds.
	FolderRemoteID string `json:"folderRemoteId,omitempty"`
}

// Key returns a string that uniquely identifies the ref within a mailbox.
func (r MessageRef) Key() string {
	if r.FolderRemoteID == "" {
		return r.RemoteID
	}
	return r.FolderRemoteID + "\x00" + r.RemoteID
}

// Message is the metadata of a remote message.
type Message struct {
	Ref MessageRef
	// FolderRemoteIDs lists every folder/label the message is in. For IMAP it
	// is exactly [Ref.FolderRemoteID].
	FolderRemoteIDs []string

	ProviderThreadID string   // Gmail threadId, Graph conversationId, JMAP threadId, IMAP X-GM-THRID
	MessageID        string   // Message-ID header without angle brackets
	InReplyTo        string   // first In-Reply-To id, without angle brackets
	References       []string // References header ids, oldest first, without angle brackets

	From    *Address
	To      []Address
	Cc      []Address
	Bcc     []Address
	ReplyTo []Address
	Subject string // decoded

	Date       time.Time // Date header (falls back to ReceivedAt)
	ReceivedAt time.Time // server internal date

	Seen     bool
	Flagged  bool
	Answered bool
	Draft    bool
	Keywords []string // custom keywords / categories (not system flags)

	Size           int64
	Snippet        string // provider preview text if available (engine derives one otherwise)
	HasAttachments bool

	// Headers contains (at least, when available) List-Unsubscribe,
	// List-Unsubscribe-Post, List-Id, Authentication-Results, Auto-Submitted,
	// Precedence, X-Auto-Response-Suppress. Keys are canonical MIME header keys.
	Headers textproto.MIMEHeader

	// Raw optionally carries the full RFC 5322 message when the adapter
	// already downloaded it during sync (saves a FetchRaw round trip).
	Raw []byte
}

// FlagUpdate reports a change of state for a known message.
type FlagUpdate struct {
	Ref      MessageRef
	Seen     bool
	Flagged  bool
	Answered bool
	Draft    bool
	// FolderRemoteIDs: nil = unchanged; non-nil = complete new membership
	// (Labels-capable providers only).
	FolderRemoteIDs []string
	// Keywords: nil = unchanged; non-nil = complete new keyword set.
	Keywords []string
}

// Sink receives sync results. The engine processes calls in order; an error
// aborts the Sync step (the adapter returns it and must not advance state).
type Sink interface {
	// Folders reports the folder list. complete=true means it is the full
	// list and folders missing from it were deleted remotely.
	Folders(ctx context.Context, folders []Folder, complete bool) error
	// Upsert reports new messages or full metadata for changed ones.
	Upsert(ctx context.Context, msgs []Message) error
	// Flags reports state-only changes for known messages.
	Flags(ctx context.Context, updates []FlagUpdate) error
	// Delete reports messages that no longer exist at that location
	// (expunged, or moved away for IMAP).
	Delete(ctx context.Context, refs []MessageRef) error
	// ResetFolder reports that every known ref in the folder is invalid (IMAP
	// UIDVALIDITY changed). The engine keeps user-visible data and reconciles
	// by Message-ID as the folder is re-synced; it never mass-deletes.
	ResetFolder(ctx context.Context, folderRemoteID string) error
}

// SyncOptions tunes one Sync step.
type SyncOptions struct {
	// BatchSize is the preferred number of messages per Upsert call (default 200).
	BatchSize int
	// BackfillBefore: during initial sync, adapters fetch history newest-first
	// and stop at this date (zero = all history).
	BackfillBefore time.Time
	// Folders limits the step to these folder RemoteIDs (nil = all). Used for
	// quick refreshes of a single folder after a Watch wake-up.
	Folders []string
	// StartedAt is the engine's clock at the start of this step. An adapter
	// that begins a full listing (first sync, expired cursor) records it and
	// returns it in SyncResult.Relisted once the listing is complete. Zero:
	// the engine does not want relist reports.
	StartedAt time.Time
}

// Relist reports a full listing that completed: every message that exists
// in its scope was reported (Upsert) since Since, so local messages of that
// scope the listing did not touch no longer exist at the provider.
type Relist struct {
	// Since is SyncOptions.StartedAt of the step that began the listing.
	Since time.Time
	// Folders limits the scope to these folder RemoteIDs (nil = the whole
	// account).
	Folders []string
	// After is the lower bound of the listing window (zero = all history):
	// older messages were not listed.
	After time.Time
}

// SyncResult is returned by Sync.
type SyncResult struct {
	// State is the adapter's new opaque cursor, persisted by the engine and
	// passed back on the next call. Must be valid JSON.
	State []byte
	// More means there is more work (backfill in progress): call Sync again
	// soon rather than waiting for the poll interval.
	More bool
	// Progress is the estimated backfill progress in [0,1] (1 = done).
	Progress float64
	// Relisted lists full listings that completed in this step (see Relist).
	// Only reported when the listing began with a non-zero
	// SyncOptions.StartedAt and nothing in its scope was skipped.
	Relisted []Relist
}

// OpKind is a high-level mutation. Adapters implement each natively, e.g.
// OpArchive removes the INBOX label on Gmail, moves to the Archive folder on
// IMAP/Graph and moves to the archive-role mailbox on JMAP.
type OpKind string

const (
	OpSetSeen       OpKind = "set_seen"     // Value
	OpSetFlagged    OpKind = "set_flagged"  // Value
	OpSetAnswered   OpKind = "set_answered" // Value
	OpArchive       OpKind = "archive"
	OpMoveToInbox   OpKind = "move_to_inbox" // unarchive / restore from trash / not spam
	OpTrash         OpKind = "trash"
	OpSpam          OpKind = "spam"
	OpNotSpam       OpKind = "not_spam"
	OpMove          OpKind = "move"         // to TargetFolderRemoteID (from SourceFolderRemoteID if Labels)
	OpAddLabel      OpKind = "add_label"    // Labels caps only: TargetFolderRemoteID
	OpRemoveLabel   OpKind = "remove_label" // Labels caps only: TargetFolderRemoteID
	OpAddKeyword    OpKind = "add_keyword"  // Keyword
	OpRemoveKeyword OpKind = "remove_keyword"
	OpDelete        OpKind = "delete" // permanent deletion
)

// Operation is a mutation applied to one or more messages of the account.
type Operation struct {
	Kind                 OpKind
	Refs                 []MessageRef
	Value                bool
	TargetFolderRemoteID string
	SourceFolderRemoteID string
	Keyword              string
	// Retry: this operation was begun before and its outcome is unknown. An
	// adapter whose move is a copy and a delete looks in the target first.
	Retry bool
}

// OperationResult reports identity changes caused by an operation.
type OperationResult struct {
	// Moved maps MessageRef.Key() of the old ref to the new ref when the
	// operation changed a message's identity (IMAP MOVE yields a new UID).
	// Optional: the engine reconciles on the next Sync otherwise.
	Moved map[string]MessageRef
}

// OutgoingMessage is a fully built message to send.
type OutgoingMessage struct {
	From       Address
	Recipients []string // envelope recipients: To + Cc + Bcc
	Raw        []byte   // RFC 5322 bytes built by the engine (no Bcc header)
	// SentFolderRemoteID is where to APPEND a copy when !Caps.ServerSavesSent.
	SentFolderRemoteID string
	// Delegation (Microsoft): "sendAs" sends from the mailbox of From (it may
	// be a shared mailbox the user may send as); "onBehalf" sends from the
	// signed-in user's own mailbox with From = the other address and Sender =
	// the user (the raw message carries both headers). "" = an own address.
	Delegation string
}

// SendResult describes the sent copy if known.
type SendResult struct {
	Ref *MessageRef
	// CopyErr: the message went out, but its copy for the Sent folder could
	// not be stored (only adapters that file it themselves).
	CopyErr error
}

// Adapter is one connected remote account.
type Adapter interface {
	Kind() Kind
	Caps() Caps

	// Check validates credentials and connectivity quickly (used when adding
	// a mailbox and by `hub doctor`). Returns *AuthError for bad credentials.
	Check(ctx context.Context) error

	// Sync performs one incremental step. state is nil on the first call.
	// The first call must report the folder list before messages. Adapters
	// fetch newest messages first so the inbox fills quickly.
	Sync(ctx context.Context, state []byte, sink Sink, opts SyncOptions) (SyncResult, error)

	// Watch blocks until ctx is cancelled or the connection fails, calling
	// wake() whenever the remote may have changed. Must use its own
	// connection. Returns ErrNotSupported when Caps().Watch is false.
	Watch(ctx context.Context, wake func()) error

	// FetchRaw downloads the full RFC 5322 message.
	FetchRaw(ctx context.Context, ref MessageRef) ([]byte, error)

	// Apply performs a mutation.
	Apply(ctx context.Context, op Operation) (OperationResult, error)

	// Send submits a message for delivery.
	Send(ctx context.Context, msg OutgoingMessage) (SendResult, error)

	// CreateFolder creates a folder (ErrNotSupported if !Caps.FolderCreate).
	CreateFolder(ctx context.Context, name, parentRemoteID string) (Folder, error)

	// Close releases connections.
	Close() error
}

// Refresher is implemented by adapters that can read the metadata of given
// messages again (Graph). Refresh reports them through sink.Upsert, and the
// ones that no longer exist through sink.Delete. The engine uses it to repair
// rows that were stored incomplete.
type Refresher interface {
	Refresh(ctx context.Context, refs []MessageRef, sink Sink) error
}

// PartialFetcher is implemented by adapters that can download a message
// without its large attachments (IMAP: BODYSTRUCTURE plus the needed BODY[]
// sections). The mail engine stores what FetchText returns as the message's
// source and fetches an omitted part with FetchPart when it is opened.
type PartialFetcher interface {
	// FetchText returns the message with the bodies of large attachment
	// parts left empty (their MIME headers and the tree are kept), and which
	// parts those are. omitted is empty when the whole message was fetched
	// (a small or unusual message: signed, encrypted, a single part).
	FetchText(ctx context.Context, ref MessageRef) (raw []byte, omitted []OmittedPart, err error)
	// FetchPart returns the transfer-decoded body of one part.
	FetchPart(ctx context.Context, ref MessageRef, section string) ([]byte, error)
}

// Importer is implemented by adapters that can store a given RFC 5322
// message in a folder with its flags and received time: IMAP APPEND, Gmail
// messages.import, JMAP Email/import, Graph MIME create. Rules use it to put
// captured mail back into a mailbox and to copy a message into a folder.
type Importer interface {
	// Import stores raw in the folder (Gmail: with that label). The returned
	// ref is nil when the provider does not report it; the next sync of the
	// folder picks the message up either way.
	Import(ctx context.Context, folderRemoteID string, raw []byte, opt ImportOptions) (*MessageRef, error)
}

// FolderManager is implemented by adapters that can rename, move and delete
// folders (IMAP RENAME/DELETE, Gmail labels, Graph mailFolders, JMAP
// Mailbox/set). The engine only calls it for custom folders (Role ==
// RoleCustom); adapters refuse system folders themselves as well.
type FolderManager interface {
	// ListFolders returns the complete folder list as Sync reports it.
	ListFolders(ctx context.Context) ([]Folder, error)
	// UpdateFolder renames the folder and/or moves it under another parent
	// ("" = top level). Subfolders go with it. It returns the folder as it
	// is now; IMAP folders get a new RemoteID (their name), so do their
	// subfolders.
	UpdateFolder(ctx context.Context, remoteID, name, parentRemoteID string) (Folder, error)
	// DeleteFolder deletes the folder and its subfolders. What happens to
	// the mail inside depends on the provider (FolderDeleteMail).
	DeleteFolder(ctx context.Context, remoteID string) error
	// FolderDeleteMail tells what DeleteFolder does with the mail inside:
	// FolderMailToTrash or FolderMailKept.
	FolderDeleteMail() string
}

// What DeleteFolder does with the mail inside a folder.
const (
	// FolderMailToTrash: the mail moves to the trash (IMAP, JMAP: moved
	// first; Graph: the folder goes to Deleted Items with its mail).
	FolderMailToTrash = "trash"
	// FolderMailKept: only the label goes; the mail keeps its other labels
	// and stays in All Mail (Gmail).
	FolderMailKept = "keep"
)

// ImportOptions are the state an imported message gets.
type ImportOptions struct {
	Seen, Flagged, Answered bool
	// Received is the internal (received) date; zero = now. Providers that
	// cannot set it (Graph) use the time of the import, Gmail uses the Date
	// header.
	Received time.Time
}

// SearchQuery is what a server-side search looks for: every field must
// match (words of Text anywhere in the message; From, To and Subject as
// substrings of those fields; received in [After, Before)). Zero fields are
// ignored.
type SearchQuery struct {
	Text    []string
	From    []string
	To      []string
	Subject []string
	After   time.Time
	Before  time.Time
}

// Empty reports a query with nothing to search for.
func (q SearchQuery) Empty() bool {
	return len(q.Text) == 0 && len(q.From) == 0 && len(q.To) == 0 && len(q.Subject) == 0
}

// Searcher is implemented by adapters that can search at the provider (IMAP
// SEARCH, Gmail q, Graph $search, JMAP Email/query), for mail the engine has
// not downloaded. Search reports up to limit matches, newest first, through
// sink.Upsert (so messages the engine did not know are stored) and returns
// their refs.
type Searcher interface {
	Search(ctx context.Context, q SearchQuery, limit int, sink Sink) ([]MessageRef, error)
}

// SentFinder is implemented by adapters that can look up, at the provider
// and at the time of the call, the copies of a sent message (by Message-ID)
// that belong to the Sent folder. Rule mail uses it to decide whether a send
// whose outcome is unknown (a crash or a timeout while it was in flight)
// went out, and to clean up the Sent copy of a redirect without touching a
// delivered copy of the same message in another folder.
type SentFinder interface {
	// FindSent returns the copies of the message with this Message-ID
	// (without angle brackets) in the Sent folder sentFolderRemoteID, and
	// copies that are still waiting to be submitted (Pending). Received
	// copies of the same message elsewhere are not returned.
	FindSent(ctx context.Context, sentFolderRemoteID, messageIDHeader string) ([]SentMatch, error)
}

// SentMatch is one copy found by SentFinder.
type SentMatch struct {
	// Ref addresses the copy (FolderRemoteID is the Sent folder where the
	// provider has per-folder references).
	Ref MessageRef
	// Pending: the copy exists, but the send it belongs to may not have been
	// completed (IMAP: stored in Sent before the SMTP submission and not yet
	// marked \Seen; JMAP: still a $draft). It proves nothing either way.
	Pending bool
	// Elsewhere: the same message (not a copy: one message with several
	// labels or mailboxes) is also in another folder, such as the inbox
	// after a delivery to the user's own address. It must not be deleted;
	// only its Sent membership may be removed.
	Elsewhere bool
}

// ErrMaybeSent is wrapped by Send errors whose outcome is unknown: the
// message was handed to the provider but no answer came back. Such a send
// must not simply be repeated.
var ErrMaybeSent = errors.New("provider: the message may have been sent")

type maybeSentError struct{ err error }

func (e *maybeSentError) Error() string        { return e.err.Error() }
func (e *maybeSentError) Unwrap() error        { return e.err }
func (e *maybeSentError) Is(target error) bool { return target == ErrMaybeSent }

// MaybeSent marks err as a send failure with an unknown outcome (ErrMaybeSent).
func MaybeSent(err error) error {
	if err == nil {
		return nil
	}
	return &maybeSentError{err: err}
}

// NotSentError marks a Send failure that happened before the message was
// handed over (connection, authentication, envelope refused, the data not
// completely written): repeating the send cannot duplicate it.
type NotSentError struct{ Err error }

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

// NotSent wraps err as a NotSentError (nil stays nil).
func NotSent(err error) error {
	if err == nil {
		return nil
	}
	return &NotSentError{Err: err}
}

// IsNotSent reports whether err is (or wraps) a *NotSentError.
func IsNotSent(err error) bool {
	var n *NotSentError
	return errors.As(err, &n)
}

// SendInDoubt reports whether a failed Send may still have delivered the
// message: anything but a failure known to have happened before the message
// was handed over (connection refused, authentication, a refusal by the
// provider). Such a send is only repeated once the Sent folder shows that it
// did not go out.
func SendInDoubt(err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrMaybeSent):
		return true
	case IsNotSent(err), IsAuthError(err), IsPermanent(err), errors.Is(err, ErrNotSupported):
		return false
	}
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return false
	}
	var dns *net.DNSError
	return !errors.As(err, &dns)
}

// RecipientError marks a send refused because of one recipient. Nothing went
// out, to nobody.
type RecipientError struct {
	Address string
	Err     error
}

func (e *RecipientError) Error() string {
	return "recipient " + e.Address + " refused: " + e.Err.Error()
}
func (e *RecipientError) Unwrap() error { return e.Err }

// ASCIIAddress writes the domain of an address the way every mail server
// understands it ("info@müller.example" → "info@xn--mller-kva.example").
// Other addresses, and domains that cannot be converted, stay as they are.
func ASCIIAddress(addr string) string {
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return addr
	}
	domain := addr[at+1:]
	for i := 0; i < len(domain); i++ {
		if domain[i] >= 0x80 {
			if a, err := idna.Lookup.ToASCII(domain); err == nil && a != "" {
				return addr[:at+1] + a
			}
			break
		}
	}
	return addr
}

// WithBcc returns raw with a Bcc header naming the envelope recipients that
// its To and Cc do not: for the sender's own copy, never for what is sent.
func WithBcc(raw []byte, recipients []string) []byte {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return raw
	}
	have := map[string]bool{}
	for _, k := range []string{"To", "Cc", "Bcc"} {
		if msg.Header.Get(k) == "" {
			continue
		}
		list, err := msg.Header.AddressList(k)
		if err != nil {
			if k == "To" && strings.HasSuffix(strings.TrimSpace(msg.Header.Get(k)), ":;") {
				continue // undisclosed-recipients
			}
			return raw // can't tell who is listed: better none than a wrong one
		}
		for _, a := range list {
			have[strings.ToLower(ASCIIAddress(a.Address))] = true
		}
	}
	var bcc []string
	for _, r := range recipients {
		r = strings.Trim(strings.TrimSpace(r), "<>")
		if k := strings.ToLower(ASCIIAddress(r)); r != "" && !have[k] {
			have[k] = true
			bcc = append(bcc, (&mail.Address{Address: r}).String())
		}
	}
	if len(bcc) == 0 {
		return raw
	}
	return append([]byte("Bcc: "+strings.Join(bcc, ",\r\n ")+"\r\n"), raw...)
}

// OmittedPart is a part whose body FetchText left out.
type OmittedPart struct {
	// Index is the part's depth-first position in the MIME tree, root = 0,
	// not descending into message/rfc822 parts (mailmime.Part.Index).
	Index int
	// Section is the provider's address of the part (IMAP: "2.1").
	Section string
	// Size estimates the decoded size in bytes.
	Size int64
}

// ErrNotSupported is returned for unsupported operations.
var ErrNotSupported = errors.New("provider: not supported")

// ErrGone is wrapped (inside a *PermanentError) by Apply when none of the
// operation's messages exist any more at the provider.
var ErrGone = errors.New("provider: message no longer exists")

// ErrFolderExists is wrapped (inside a *PermanentError) by folder operations
// when a folder with that name already exists in that place.
var ErrFolderExists = errors.New("provider: a folder with that name already exists")

// TokenInvalidator is an OAuth token source that can drop its cached access
// token: the next Token() gets a new one with the refresh token. Adapters
// use it when the provider rejects an access token before it expires (after
// a sleep, a clock jump, or a token the provider revoked on its side).
type TokenInvalidator interface{ InvalidateToken() }

// AuthError means the provider rejected the credentials. The engine marks the
// mailbox auth_error; OAuth mailboxes are tried again now and then (a sign-in
// that works again recovers by itself), others wait for new credentials.
type AuthError struct{ Err error }

func (e *AuthError) Error() string { return "authentication failed: " + e.Err.Error() }
func (e *AuthError) Unwrap() error { return e.Err }

// RateLimitError asks the engine to back off.
type RateLimitError struct {
	RetryAfter time.Duration
	Err        error
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited (retry after %s): %v", e.RetryAfter, e.Err)
}
func (e *RateLimitError) Unwrap() error { return e.Err }

// PermanentError marks an operation that will never succeed (e.g. message
// was deleted remotely); the engine reverts its optimistic change.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return "permanent failure: " + e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// IsAuthError reports whether err is (or wraps) an *AuthError.
func IsAuthError(err error) bool {
	var a *AuthError
	return errors.As(err, &a)
}

// IsPermanent reports whether err is (or wraps) a *PermanentError.
func IsPermanent(err error) bool {
	var p *PermanentError
	return errors.As(err, &p)
}

// RetryAfter returns the requested backoff if err is a *RateLimitError.
func RetryAfter(err error) (time.Duration, bool) {
	var r *RateLimitError
	if errors.As(err, &r) {
		return r.RetryAfter, true
	}
	return 0, false
}

// AuthMethod is how a mailbox can be connected (protocol AuthMethod).
type AuthMethod string

const (
	AuthOAuth       AuthMethod = "oauth"        // browser redirect (Google)
	AuthOAuthDevice AuthMethod = "oauth_device" // device code (Microsoft)
	AuthPassword    AuthMethod = "password"     // password / app password (IMAP+SMTP)
	AuthToken       AuthMethod = "token"        // API token (JMAP)
)

// DiscoverResult is what autodiscovery learned about an address.
type DiscoverResult struct {
	Email          string
	Kind           Kind         // recommended adapter kind
	Label          string       // "Gmail", "Outlook", "iCloud", "Yahoo", "Fastmail", "IMAP", ...
	AuthMethods    []AuthMethod // in order of preference
	IMAP           *ServerConfig
	SMTP           *ServerConfig
	JMAPSessionURL string
	AppPasswordURL string // where the user creates an app password, if relevant
	GuideURL       string // step-by-step guide for what has to be done at the provider first
	UsernameHint   string // e.g. full address vs local part
	Help           string // short, user-facing guidance
	Source         string // "builtin", "ispdb", "autoconfig", "autodiscover", "srv", "mx", "guess"
}
