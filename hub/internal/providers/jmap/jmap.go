// Package jmap implements provider.Adapter for JMAP servers (RFC 8620 core,
// RFC 8621 mail, submission), e.g. Fastmail, Stalwart, Cyrus.
//
// It is a small hand-written client on net/http + encoding/json (no go-jmap):
// the adapter needs only a handful of methods, exact control over request
// shapes (back-references, patch objects, onSuccessUpdateEmail) and error
// mapping, and must be testable against an httptest fake.
//
// # Session
//
// The Session resource at Config.JMAPSessionURL is fetched lazily and cached
// (apiUrl, downloadUrl, uploadUrl, eventSourceUrl, the primary mail and
// submission accounts and the core limits maxObjectsInGet/maxObjectsInSet/
// maxCallsInRequest/maxSizeUpload). It is re-fetched when an API response
// carries a different sessionState, after 401/404 from the API endpoint and
// after an accountNotFound method error. Plain http is only accepted for
// loopback hosts; everything else must be https.
//
// Authentication: Bearer Creds.Token (API token), else Bearer from
// Creds.OAuth, else HTTP Basic with Username (or Email) and Password.
//
// # Sync
//
// Labels-style: an Email may be in several mailboxes; FolderRemoteIDs is the
// full mailboxIds set and FlagUpdate.FolderRemoteIDs/Keywords are always
// complete (never nil) for updated emails. Each Sync step:
//
//  1. Folders: the first call reports Mailbox/get (complete=true) before any
//     message. Later calls ask Mailbox/changes; whenever anything changed (or
//     the server cannot calculate changes) the full list is re-reported with
//     complete=true.
//  2. Incremental: Email/changes from the saved Email state with
//     back-referenced Email/get for created (full metadata → Upsert) and
//     updated (keywords+mailboxIds → Flags) ids; destroyed → Delete. Up to
//     maxChangeRounds pages per step, then More=true.
//  3. Backfill: one page of Email/query (receivedAt descending, optional
//     {after: BackfillBefore}, anchor paging with position fallback,
//     calculateTotal) + Email/get. The Email state is captured from the first
//     page's Email/get, i.e. before any history was fetched, so mail arriving
//     during a long backfill is caught by step 2. Progress = fetched/total.
//     Extending BackfillBefore further into the past later resumes the
//     backfill from the last anchor.
//
// Email/changes → cannotCalculateChanges restarts the backfill with a fresh
// Email state. Nothing is deleted: every message is re-Upserted (idempotent),
// but messages destroyed during the gap are not reported as deleted (no
// full id-set reconciliation, to keep the state small).
//
// SyncOptions.Folders is ignored: JMAP changes are account-wide and cheap.
//
// The state is a small JSON object (a few hundred bytes): mail account id,
// Mailbox and Email state strings and the backfill cursor.
//
// Message mapping: Seen/Flagged/Answered/Draft come from $seen/$flagged/
// $answered/$draft; Keywords holds every other keyword set to true (lowercase
// as the server reports them, including other "$" keywords such as
// $forwarded, $junk, $notjunk — the engine should not show "$"-prefixed
// keywords as user tags). ProviderThreadID = threadId, Snippet = preview,
// MessageID = first messageId. List-Unsubscribe is fetched asRaw and the
// other selected headers asText. Message.Raw is never filled; use FetchRaw.
//
// # Apply
//
// Email/set with PatchObjects: keywords/<kw>: true|null and
// mailboxIds/<id>: true|null. Archive removes inbox (and the source folder,
// if given) and adds the archive-role mailbox, creating "Archive" (role
// archive; retried without role) when missing; trash and spam replace
// mailboxIds with the trash/junk mailbox (created when missing) and spam also
// sets $junk/clears $notjunk; move_to_inbox/not_spam add inbox and drop
// archive/trash/junk membership. Updates are chunked by maxObjectsInSet.
// notFound for every ref → *provider.PermanentError; notFound for some refs
// is ignored (the next Sync reports them destroyed). Ids never change, so
// OperationResult.Moved is always empty.
//
// # Send
//
// Upload the raw message (uploadUrl) → Email/import into Drafts with $draft
// and $seen → EmailSubmission/set with the identity matching From (exact,
// then "*@domain", then the first identity), an explicit envelope, and
// onSuccessUpdateEmail moving the Email from Drafts to Sent and clearing
// $draft (Caps.ServerSavesSent). A failed submission destroys the imported
// draft again. SendResult.Ref is the Email id.
//
// # Watch
//
// EventSource push (eventSourceUrl with types=*, closeafter=no, ping=60) on
// its own streaming request; wake() is called once after connecting and on
// every "state" event (not on pings). A stream silent for more than three
// ping intervals is treated as dead. Watch returns when ctx is cancelled or
// the stream ends; the engine reconnects.
package jmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Kind is the provider kind implemented by this package.
const Kind = provider.KindJMAP

// PollInterval is the suggested poll interval; push (Watch) is primary.
const PollInterval = 5 * time.Minute

var _ provider.Adapter = (*Adapter)(nil)

// Adapter is one JMAP account. Not safe for concurrent use except Watch.
type Adapter struct {
	cfg        provider.Config
	sessionURL *url.URL
	http       *http.Client
	ownsHTTP   bool
	log        *slog.Logger
	now        func() time.Time

	sessMu    sync.Mutex
	sess      *session
	sessStale bool
	staleFor  string // API sessionState that last triggered a refresh

	// Accessed only from the serialized (non-Watch) methods.
	mailboxes  map[string]*mailbox
	identities []identity
}

// New constructs a JMAP adapter. It performs no I/O.
func New(cfg provider.Config) (provider.Adapter, error) {
	return newAdapter(cfg)
}

func newAdapter(cfg provider.Config) (*Adapter, error) {
	if cfg.JMAPSessionURL == "" {
		return nil, errors.New("jmap: JMAPSessionURL is required")
	}
	u, err := url.Parse(cfg.JMAPSessionURL)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return nil, fmt.Errorf("jmap: invalid session URL")
	}
	if err := checkScheme(u); err != nil {
		return nil, fmt.Errorf("jmap: session URL: %w", err)
	}
	a := &Adapter{
		cfg:        cfg,
		sessionURL: u,
		http:       cfg.HTTPClient,
		log:        cfg.Logger,
		now:        cfg.Now,
	}
	if a.http == nil {
		a.http = restutil.NewHTTPClient()
		a.ownsHTTP = true
	}
	if a.log == nil {
		a.log = slog.Default()
	}
	a.log = a.log.With("provider", "jmap")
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
		Labels:          true,
		ServerSavesSent: true,
		Watch:           true,
		PollInterval:    PollInterval,
		Threads:         true,
		Keywords:        true,
		FolderCreate:    true,
	}
}

// Check fetches the session and performs a trivial Mailbox/get.
func (a *Adapter) Check(ctx context.Context) error {
	if _, err := a.getSession(ctx, true); err != nil {
		return err
	}
	rs, err := a.call(ctx, usingMail, invocation{"Mailbox/get", obj{"accountId": accountPlaceholder, "ids": []string{}}, "c"})
	if err != nil {
		return err
	}
	return rs.get("c", "Mailbox/get", nil)
}

// Close releases idle connections.
func (a *Adapter) Close() error {
	if a.ownsHTTP {
		a.http.CloseIdleConnections()
	}
	return nil
}

// --- Mailboxes ---------------------------------------------------------------

type mailbox struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ParentID     string `json:"parentId"`
	Role         string `json:"role"`
	SortOrder    int    `json:"sortOrder"`
	TotalEmails  int    `json:"totalEmails"`
	UnreadEmails int    `json:"unreadEmails"`
	MyRights     *struct {
		MayReadItems bool `json:"mayReadItems"`
	} `json:"myRights"`
}

type mailboxGetResponse struct {
	State    string     `json:"state"`
	List     []*mailbox `json:"list"`
	NotFound []string   `json:"notFound"`
}

type changesResponse struct {
	OldState       string   `json:"oldState"`
	NewState       string   `json:"newState"`
	HasMoreChanges bool     `json:"hasMoreChanges"`
	Created        []string `json:"created"`
	Updated        []string `json:"updated"`
	Destroyed      []string `json:"destroyed"`
}

func (c *changesResponse) empty() bool {
	return len(c.Created) == 0 && len(c.Updated) == 0 && len(c.Destroyed) == 0 && !c.HasMoreChanges
}

func mapRole(role string) provider.FolderRole {
	switch strings.ToLower(role) {
	case "inbox":
		return provider.RoleInbox
	case "sent":
		return provider.RoleSent
	case "drafts":
		return provider.RoleDrafts
	case "archive":
		return provider.RoleArchive
	case "trash":
		return provider.RoleTrash
	case "junk", "spam":
		return provider.RoleSpam
	case "all":
		return provider.RoleAll
	case "important":
		return provider.RoleImportant
	case "flagged":
		return provider.RoleStarred
	default:
		return provider.RoleCustom
	}
}

// loadMailboxes fetches all mailboxes and refreshes the cache.
func (a *Adapter) loadMailboxes(ctx context.Context) (string, error) {
	rs, err := a.call(ctx, usingMail, invocation{"Mailbox/get", obj{"accountId": accountPlaceholder, "ids": nil}, "m"})
	if err != nil {
		return "", err
	}
	var r mailboxGetResponse
	if err := rs.get("m", "Mailbox/get", &r); err != nil {
		return "", err
	}
	a.mailboxes = make(map[string]*mailbox, len(r.List))
	for _, m := range r.List {
		if m != nil && m.ID != "" {
			a.mailboxes[m.ID] = m
		}
	}
	return r.State, nil
}

func (a *Adapter) ensureMailboxes(ctx context.Context) error {
	if a.mailboxes != nil {
		return nil
	}
	_, err := a.loadMailboxes(ctx)
	return err
}

// roleMailbox returns the id of the mailbox with the given JMAP role.
func (a *Adapter) roleMailbox(role string) string {
	var ids []string
	for id, m := range a.mailboxes {
		if strings.EqualFold(m.Role, role) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	return ids[0]
}

func (a *Adapter) mailboxPath(id string) string {
	var parts []string
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		m, ok := a.mailboxes[id]
		if !ok {
			break
		}
		parts = append(parts, m.Name)
		id = m.ParentID
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, "/")
}

func (a *Adapter) toFolder(m *mailbox) provider.Folder {
	parent := m.ParentID
	if _, ok := a.mailboxes[parent]; !ok {
		parent = ""
	}
	selectable := true
	if m.MyRights != nil {
		selectable = m.MyRights.MayReadItems
	}
	return provider.Folder{
		RemoteID:       m.ID,
		Name:           m.Name,
		Path:           a.mailboxPath(m.ID),
		ParentRemoteID: parent,
		Role:           mapRole(m.Role),
		Selectable:     selectable,
		Total:          m.TotalEmails,
		Unread:         m.UnreadEmails,
	}
}

func (a *Adapter) folders() []provider.Folder {
	out := make([]provider.Folder, 0, len(a.mailboxes))
	for _, m := range a.mailboxes {
		out = append(out, a.toFolder(m))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].RemoteID < out[j].RemoteID
	})
	return out
}

// --- Emails ------------------------------------------------------------------

var textHeaders = []string{
	"List-Unsubscribe-Post",
	"List-Id",
	"Authentication-Results",
	"Auto-Submitted",
	"Precedence",
	"X-Auto-Response-Suppress",
	"X-Postern-Id",
}

var emailProps = func() []string {
	p := []string{
		"id", "blobId", "threadId", "mailboxIds", "keywords", "size", "receivedAt",
		"messageId", "inReplyTo", "references", "sender", "from", "to", "cc", "bcc",
		"replyTo", "subject", "sentAt", "hasAttachment", "preview",
		// RFC 8621 §4.1.2.2 excludes RFC 2369 headers from asText.
		"header:List-Unsubscribe:asRaw",
	}
	for _, h := range textHeaders {
		p = append(p, "header:"+h+":asText")
	}
	return p
}()

var flagProps = []string{"id", "keywords", "mailboxIds"}

type emailAddress struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type email struct {
	ID            string          `json:"id"`
	BlobID        string          `json:"blobId"`
	ThreadID      string          `json:"threadId"`
	MailboxIDs    map[string]bool `json:"mailboxIds"`
	Keywords      map[string]bool `json:"keywords"`
	Size          int64           `json:"size"`
	ReceivedAt    string          `json:"receivedAt"`
	MessageID     []string        `json:"messageId"`
	InReplyTo     []string        `json:"inReplyTo"`
	References    []string        `json:"references"`
	Sender        []emailAddress  `json:"sender"`
	From          []emailAddress  `json:"from"`
	To            []emailAddress  `json:"to"`
	Cc            []emailAddress  `json:"cc"`
	Bcc           []emailAddress  `json:"bcc"`
	ReplyTo       []emailAddress  `json:"replyTo"`
	Subject       string          `json:"subject"`
	SentAt        string          `json:"sentAt"`
	HasAttachment bool            `json:"hasAttachment"`
	Preview       string          `json:"preview"`

	headers textproto.MIMEHeader
}

// UnmarshalJSON decodes the standard properties plus any
// "header:<Name>[:form]" properties (matched case-insensitively).
func (e *email) UnmarshalJSON(b []byte) error {
	type plain email
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k, v := range all {
		if len(k) < 7 || !strings.EqualFold(k[:7], "header:") {
			continue
		}
		name := k[7:]
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		var s *string
		if json.Unmarshal(v, &s) != nil || s == nil {
			continue
		}
		// The raw form (List-Unsubscribe) keeps the header's folding: unfold it
		// (RFC 5322 §2.2.3), as the other forms already are.
		val := strings.TrimSpace(strings.ReplaceAll(*s, "\r\n", ""))
		if val == "" {
			continue
		}
		if e.headers == nil {
			e.headers = textproto.MIMEHeader{}
		}
		e.headers.Add(textproto.CanonicalMIMEHeaderKey(name), val)
	}
	return nil
}

type emailGetResponse struct {
	State    string   `json:"state"`
	List     []*email `json:"list"`
	NotFound []string `json:"notFound"`
}

func toAddr(l []emailAddress) []provider.Address {
	if len(l) == 0 {
		return nil
	}
	out := make([]provider.Address, 0, len(l))
	for _, x := range l {
		if strings.TrimSpace(x.Email) == "" {
			continue
		}
		out = append(out, provider.Address{Name: x.Name, Email: x.Email})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// systemKeywords map to Message booleans and are excluded from Keywords.
var systemKeywords = map[string]bool{"$seen": true, "$flagged": true, "$answered": true, "$draft": true}

func hasKeyword(kw map[string]bool, k string) bool {
	for key, v := range kw {
		if v && strings.EqualFold(key, k) {
			return true
		}
	}
	return false
}

// userKeywords returns the non-system keywords (sorted, never nil).
func userKeywords(kw map[string]bool) []string {
	out := make([]string, 0, len(kw))
	for k, v := range kw {
		if v && !systemKeywords[strings.ToLower(k)] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// mailboxList returns the mailbox ids (sorted, never nil).
func mailboxList(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for id, v := range m {
		if v {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (e *email) toMessage() provider.Message {
	m := provider.Message{
		Ref:              provider.MessageRef{RemoteID: e.ID},
		FolderRemoteIDs:  mailboxList(e.MailboxIDs),
		ProviderThreadID: e.ThreadID,
		References:       e.References,
		To:               toAddr(e.To),
		Cc:               toAddr(e.Cc),
		Bcc:              toAddr(e.Bcc),
		ReplyTo:          toAddr(e.ReplyTo),
		Subject:          e.Subject,
		ReceivedAt:       parseTime(e.ReceivedAt),
		Seen:             hasKeyword(e.Keywords, "$seen"),
		Flagged:          hasKeyword(e.Keywords, "$flagged"),
		Answered:         hasKeyword(e.Keywords, "$answered"),
		Draft:            hasKeyword(e.Keywords, "$draft"),
		Keywords:         userKeywords(e.Keywords),
		Size:             e.Size,
		Snippet:          e.Preview,
		HasAttachments:   e.HasAttachment,
		Headers:          e.headers,
	}
	if len(e.MessageID) > 0 {
		m.MessageID = e.MessageID[0]
	}
	if len(e.InReplyTo) > 0 {
		m.InReplyTo = e.InReplyTo[0]
	}
	if from := toAddr(e.From); len(from) > 0 {
		m.From = &from[0]
	} else if sender := toAddr(e.Sender); len(sender) > 0 {
		m.From = &sender[0]
	}
	m.Date = parseTime(e.SentAt)
	if m.Date.IsZero() {
		m.Date = m.ReceivedAt
	}
	if m.Headers == nil {
		m.Headers = textproto.MIMEHeader{}
	}
	return m
}

func (e *email) toFlagUpdate() provider.FlagUpdate {
	return provider.FlagUpdate{
		Ref:             provider.MessageRef{RemoteID: e.ID},
		Seen:            hasKeyword(e.Keywords, "$seen"),
		Flagged:         hasKeyword(e.Keywords, "$flagged"),
		Answered:        hasKeyword(e.Keywords, "$answered"),
		Draft:           hasKeyword(e.Keywords, "$draft"),
		FolderRemoteIDs: mailboxList(e.MailboxIDs),
		Keywords:        userKeywords(e.Keywords),
	}
}

// orderByIDs returns the emails in the order of ids (Email/get does not
// guarantee order), skipping ids that were not returned.
func orderByIDs(list []*email, ids []string) []*email {
	byID := make(map[string]*email, len(list))
	for _, e := range list {
		if e != nil {
			byID[e.ID] = e
		}
	}
	out := make([]*email, 0, len(ids))
	for _, id := range ids {
		if e, ok := byID[id]; ok {
			out = append(out, e)
			delete(byID, id)
		}
	}
	return out
}
