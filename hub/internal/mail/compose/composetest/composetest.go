// Package composetest provides test doubles for mail-compose and
// mail-automation: an in-memory mailapi.Core, a provider.Adapter that records
// Send calls, a controllable clock, an authenticator and a ready-to-use
// store/vault/changelog environment. Test-only; never imported by
// production code.
package composetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// Env is a store + vault + change log with users that have data keys.
type Env struct {
	Deps     *deps.Deps
	Settings *Settings
	Dir      string
}

// NewEnv opens a fresh database in a temp dir and creates data keys for users.
func NewEnv(t testing.TB, users ...string) *Env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, MaxUploadMB: 1}
	cfg.KeyFile = filepath.Join(dir, "hub.key")
	st, err := store.Open(ctx, cfg.DBPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Open(cfg.KeyFile, "", st)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.OpenIndex(ctx, false); err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if err := st.Tx(ctx, func(tx *store.Tx) error { return v.CreateUserKey(tx, u) }); err != nil {
			t.Fatal(err)
		}
	}
	settings := &Settings{Values: map[string]map[string]any{}}
	d := &deps.Deps{
		Config:    cfg,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:     st,
		Vault:     v,
		Changes:   changelog.New(st),
		Hooks:     &core.Hooks{},
		StartedAt: time.Now(),
		Settings:  settings,
	}
	return &Env{Deps: d, Settings: settings, Dir: dir}
}

// Changes returns the user's coalesced change feed since cursor 0.
func (e *Env) Changes(t testing.TB, userID string) []changelog.Change {
	t.Helper()
	ch, _, _, err := e.Deps.Changes.Since(context.Background(), userID, 0, 5000)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// LastChange returns the latest change for entity/id (nil if none).
func (e *Env) LastChange(t testing.TB, userID, entity, id string) *changelog.Change {
	t.Helper()
	var last *changelog.Change
	for _, c := range e.Changes(t, userID) {
		if c.Entity == entity && c.ID == id {
			c := c
			last = &c
		}
	}
	return last
}

// Settings is a core.SettingsReader backed by a map (userID → key → value).
type Settings struct {
	mu     sync.Mutex
	Values map[string]map[string]any
}

// Set stores a setting value.
func (s *Settings) Set(userID, key string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Values[userID] == nil {
		s.Values[userID] = map[string]any{}
	}
	s.Values[userID][key] = v
}

// AccountSetting implements core.SettingsReader.
func (s *Settings) AccountSetting(_ context.Context, userID, key string, dst any) (bool, error) {
	s.mu.Lock()
	v, ok := s.Values[userID][key]
	s.mu.Unlock()
	if !ok {
		return false, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(b, dst)
}

// Auth authenticates requests by the X-Test-User header (device "dev_test").
type Auth struct{}

// Authenticate implements core.Authenticator.
func (Auth) Authenticate(r *http.Request) (*core.Principal, error) {
	u := r.Header.Get("X-Test-User")
	if u == "" {
		return nil, nil
	}
	return &core.Principal{UserID: u, DeviceID: "dev_test", Role: core.RoleMember, Client: core.ClientWeb}, nil
}

// Clock is a manually advanced clock implementing compose.Clock.
type Clock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	at time.Time
	ch chan time.Time
}

// NewClock returns a clock at t.
func NewClock(t time.Time) *Clock { return &Clock{now: t} }

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Until fires once the fake time reaches t.
func (c *Clock) Until(t time.Time) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if !t.After(c.now) {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, waiter{at: t, ch: ch})
	return ch
}

// Advance moves time forward and fires due waiters.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	kept := c.waiters[:0]
	var fire []waiter
	for _, w := range c.waiters {
		if !w.at.After(now) {
			fire = append(fire, w)
		} else {
			kept = append(kept, w)
		}
	}
	c.waiters = kept
	c.mu.Unlock()
	for _, w := range fire {
		w.ch <- now
	}
}

// Waiters reports how many timers are pending.
func (c *Clock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// Adapter records Send calls.
type Adapter struct {
	mu       sync.Mutex
	Sent     []provider.OutgoingMessage
	SendErrs []error // returned in order by successive Send calls (nil = success)
	// OnSend, if set, runs before Send returns (e.g. to block).
	OnSend func(msg provider.OutgoingMessage) error
	Caps_  provider.Caps

	// Found is what the Sent folder holds (FindSent); FindErr fails the lookup.
	Found   []provider.SentMatch
	FindErr error
	Finds   int
	// CopyErr is reported by successful sends (SendResult.CopyErr); ImportErrs
	// are returned in order by Import, which otherwise records the copy.
	CopyErr    error
	ImportErrs []error
	Imported   []Import
	Created    []string
}

// Import is a message stored with Adapter.Import.
type Import struct {
	Folder string
	Raw    []byte
}

// FindSent implements provider.SentFinder.
func (a *Adapter) FindSent(context.Context, string, string) ([]provider.SentMatch, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Finds++
	return a.Found, a.FindErr
}

// SetFound changes what the Sent folder holds.
func (a *Adapter) SetFound(m ...provider.SentMatch) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Found = m
}

// Import implements provider.Importer.
func (a *Adapter) Import(_ context.Context, folder string, raw []byte, _ provider.ImportOptions) (*provider.MessageRef, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ImportErrs) > 0 {
		err := a.ImportErrs[0]
		a.ImportErrs = a.ImportErrs[1:]
		return nil, err
	}
	a.Imported = append(a.Imported, Import{Folder: folder, Raw: raw})
	return nil, nil
}

// Copies returns the stored copies.
func (a *Adapter) Copies() []Import {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Import(nil), a.Imported...)
}

// SentCount returns the number of successful and failed Send calls.
func (a *Adapter) SentCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Sent)
}

// Messages returns a copy of the recorded messages.
func (a *Adapter) Messages() []provider.OutgoingMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]provider.OutgoingMessage(nil), a.Sent...)
}

func (a *Adapter) Kind() provider.Kind         { return provider.KindIMAP }
func (a *Adapter) Caps() provider.Caps         { return a.Caps_ }
func (a *Adapter) Check(context.Context) error { return nil }
func (a *Adapter) Sync(context.Context, []byte, provider.Sink, provider.SyncOptions) (provider.SyncResult, error) {
	return provider.SyncResult{}, nil
}
func (a *Adapter) Watch(context.Context, func()) error { return provider.ErrNotSupported }
func (a *Adapter) FetchRaw(context.Context, provider.MessageRef) ([]byte, error) {
	return nil, provider.ErrNotSupported
}
func (a *Adapter) Apply(context.Context, provider.Operation) (provider.OperationResult, error) {
	return provider.OperationResult{}, nil
}
func (a *Adapter) CreateFolder(_ context.Context, name, _ string) (provider.Folder, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Created = append(a.Created, name)
	return provider.Folder{RemoteID: name, Name: name}, nil
}
func (a *Adapter) Close() error { return nil }

// Send records msg and returns the next queued error.
func (a *Adapter) Send(_ context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	if a.OnSend != nil {
		if err := a.OnSend(msg); err != nil {
			return provider.SendResult{}, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Sent = append(a.Sent, msg)
	if len(a.SendErrs) > 0 {
		err := a.SendErrs[0]
		a.SendErrs = a.SendErrs[1:]
		if err != nil {
			return provider.SendResult{}, err
		}
	}
	if a.CopyErr != nil {
		return provider.SendResult{CopyErr: a.CopyErr}, nil
	}
	return provider.SendResult{Ref: &provider.MessageRef{RemoteID: "sent-" + msg.From.Email}}, nil
}

// Core is an in-memory mailapi.Core.
type Core struct {
	mu sync.Mutex

	identities  map[string][]mailapi.Identity // userID → identities
	messages    map[string]ownedMessage       // messageID → message
	threads     map[string]ownedThread
	attachments map[string]ownedAttachment
	folders     map[string]map[provider.FolderRole][2]string // mailboxID → role → {id, remote}
	mailboxes   map[string]string                            // mailboxID → email
	sentIDs     map[string]bool                              // MarkSent

	Adapter        *Adapter
	WithAdapterErr error

	ExecCalls     []ExecCall
	ContentCalls  int
	SentInfos     []mailapi.SentInfo
	Notifications []core.Notification
	InviteStatus  map[string]string

	// MatchFunc implements MatchMessage (default: simple query matcher).
	MatchFunc func(query string, msg mailapi.Message) (bool, error)
	// RuleMessageFunc adjusts what RuleMessages returns (tests).
	RuleMessageFunc func(*mailapi.RuleMessage)
	// ExecFunc decides a command's result (default: OK).
	ExecFunc func(cmd mailapi.Command) mailapi.CommandResult
	// ContentErr makes MessageContent fail (body not fetchable).
	ContentErr error
	// SearchFunc implements SearchThreads (default: MatchFunc over stored messages).
	SearchFunc func(userID, query string, mailboxIDs []string, limit int) (int, []mailapi.ThreadSummary, []string, error)
}

type ownedMessage struct {
	userID  string
	content mailapi.Content
}

type ownedThread struct {
	userID string
	detail mailapi.ThreadDetail
}

type ownedAttachment struct {
	userID string
	meta   mailapi.AttachmentMeta
	data   []byte
}

// ExecCall is one recorded Core.Exec call.
type ExecCall struct {
	UserID, DeviceID string
	Commands         []mailapi.Command
}

var _ mailapi.Core = (*Core)(nil)

// NewCore returns an empty fake Core with a recording adapter.
func NewCore() *Core {
	return &Core{
		identities:   map[string][]mailapi.Identity{},
		messages:     map[string]ownedMessage{},
		threads:      map[string]ownedThread{},
		attachments:  map[string]ownedAttachment{},
		folders:      map[string]map[provider.FolderRole][2]string{},
		mailboxes:    map[string]string{},
		Adapter:      &Adapter{},
		InviteStatus: map[string]string{},
	}
}

// AddMailbox registers a mailbox address.
func (c *Core) AddMailbox(mailboxID, email string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mailboxes[mailboxID] = email
}

// AddIdentity registers an identity for a user.
func (c *Core) AddIdentity(userID string, id mailapi.Identity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Like the real store: an identity without a signature list is one
	// from before several signatures.
	id.NormalizeSignatures(id.Signatures == nil)
	c.identities[userID] = append(c.identities[userID], id)
}

// RemoveIdentity deletes an identity.
func (c *Core) RemoveIdentity(userID, identityID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.identities[userID]
	out := l[:0]
	for _, id := range l {
		if id.ID != identityID {
			out = append(out, id)
		}
	}
	c.identities[userID] = out
}

// AddMessage stores a message (with content) for a user and adds it to its thread.
func (c *Core) AddMessage(userID string, content mailapi.Content) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := content.Message
	fill(&m)
	content.Message = m
	c.messages[m.ID] = ownedMessage{userID: userID, content: content}
	if m.ThreadID != "" {
		t := c.threads[m.ThreadID]
		t.userID = userID
		t.detail.Thread.ID = m.ThreadID
		t.detail.Thread.Subject = m.Subject
		t.detail.Messages = append(t.detail.Messages, m)
		sort.SliceStable(t.detail.Messages, func(i, j int) bool { return t.detail.Messages[i].Date < t.detail.Messages[j].Date })
		t.detail.Thread.MessageCount = len(t.detail.Messages)
		c.threads[m.ThreadID] = t
	}
}

func fill(m *mailapi.Message) {
	if m.FolderIDs == nil {
		m.FolderIDs = []string{}
	}
	for _, p := range []*[]mailapi.Address{&m.To, &m.Cc, &m.Bcc, &m.ReplyTo} {
		if *p == nil {
			*p = []mailapi.Address{}
		}
	}
	if m.TagIDs == nil {
		m.TagIDs = []string{}
	}
	if m.Attachments == nil {
		m.Attachments = []mailapi.Attachment{}
	}
	if m.References == nil {
		m.References = []string{}
	}
	if m.Warnings == nil {
		m.Warnings = []mailapi.SecurityWarning{}
	}
	if m.BodyState == "" {
		m.BodyState = "available"
	}
}

// AddAttachment stores attachment bytes for a user.
func (c *Core) AddAttachment(userID, id string, meta mailapi.AttachmentMeta, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	meta.Size = int64(len(data))
	c.attachments[id] = ownedAttachment{userID: userID, meta: meta, data: data}
}

// SetFolder registers a folder role for a mailbox.
func (c *Core) SetFolder(mailboxID string, role provider.FolderRole, folderID, remoteID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.folders[mailboxID] == nil {
		c.folders[mailboxID] = map[provider.FolderRole][2]string{}
	}
	c.folders[mailboxID][role] = [2]string{folderID, remoteID}
}

// Identity implements mailapi.Core.
func (c *Core) Identity(_ context.Context, userID, identityID string) (mailapi.Identity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.identities[userID] {
		if id.ID == identityID {
			return id, nil
		}
	}
	return mailapi.Identity{}, mailapi.ErrNotFound
}

// Identities implements mailapi.Core.
func (c *Core) Identities(_ context.Context, userID string) ([]mailapi.Identity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]mailapi.Identity{}, c.identities[userID]...), nil
}

// Message implements mailapi.Core.
func (c *Core) Message(_ context.Context, userID, messageID string) (mailapi.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.messages[messageID]
	if !ok || m.userID != userID {
		return mailapi.Message{}, mailapi.ErrNotFound
	}
	return m.content.Message, nil
}

// MessageContent implements mailapi.Core.
func (c *Core) MessageContent(_ context.Context, userID, messageID string) (*mailapi.Content, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ContentCalls++
	if c.ContentErr != nil {
		return nil, c.ContentErr
	}
	m, ok := c.messages[messageID]
	if !ok || m.userID != userID {
		return nil, mailapi.ErrNotFound
	}
	cc := m.content
	return &cc, nil
}

// ForwardContent uses the same pre-rendered fixture as MessageContent.
func (c *Core) ForwardContent(ctx context.Context, userID, messageID string) (*mailapi.Content, error) {
	return c.MessageContent(ctx, userID, messageID)
}

// OpenAttachment implements mailapi.Core.
func (c *Core) OpenAttachment(_ context.Context, userID, attachmentID string) (io.ReadCloser, mailapi.AttachmentMeta, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.attachments[attachmentID]
	if !ok || a.userID != userID {
		return nil, mailapi.AttachmentMeta{}, mailapi.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(a.data)), a.meta, nil
}

// ThreadDetail implements mailapi.Core.
func (c *Core) ThreadDetail(_ context.Context, userID, threadID string) (mailapi.ThreadDetail, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.threads[threadID]
	if !ok || t.userID != userID {
		return mailapi.ThreadDetail{}, mailapi.ErrNotFound
	}
	d := t.detail
	d.Messages = append([]mailapi.Message{}, d.Messages...)
	return d, nil
}

// SetInviteStatus implements mailapi.Core.
func (c *Core) SetInviteStatus(_ context.Context, userID, messageID, status string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.messages[messageID]
	if !ok || m.userID != userID {
		return mailapi.ErrNotFound
	}
	c.InviteStatus[messageID] = status
	return nil
}

// FolderByRole implements mailapi.Core.
func (c *Core) FolderByRole(_ context.Context, _, mailboxID string, role provider.FolderRole) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.folders[mailboxID][role]
	if !ok {
		return "", "", mailapi.ErrNotFound
	}
	return f[0], f[1], nil
}

// MailboxEmail implements mailapi.Core.
func (c *Core) MailboxEmail(_ context.Context, _, mailboxID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.mailboxes[mailboxID]
	if !ok {
		return "", mailapi.ErrNotFound
	}
	return e, nil
}

// WithAdapter implements mailapi.Core.
func (c *Core) WithAdapter(_ context.Context, _, mailboxID string, fn func(a provider.Adapter, caps provider.Caps) error) error {
	c.mu.Lock()
	err := c.WithAdapterErr
	_, known := c.mailboxes[mailboxID]
	a := c.Adapter
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if !known {
		return mailapi.ErrNotFound
	}
	return fn(a, a.Caps_)
}

// Exec implements mailapi.Core (records the commands, all succeed).
func (c *Core) Exec(_ context.Context, userID, deviceID string, cmds []mailapi.Command) ([]mailapi.CommandResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ExecCalls = append(c.ExecCalls, ExecCall{UserID: userID, DeviceID: deviceID, Commands: append([]mailapi.Command(nil), cmds...)})
	out := make([]mailapi.CommandResult, len(cmds))
	for i, cmd := range cmds {
		out[i] = mailapi.CommandResult{ID: cmd.ID, OK: true}
		if c.ExecFunc != nil {
			out[i] = c.ExecFunc(cmd)
		}
	}
	return out, nil
}

// Commands returns all executed commands (flattened).
func (c *Core) Commands() []mailapi.Command {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []mailapi.Command
	for _, e := range c.ExecCalls {
		out = append(out, e.Commands...)
	}
	return out
}

// OnSent implements mailapi.Core.
func (c *Core) OnSent(_ context.Context, _ string, info mailapi.SentInfo) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.SentInfos = append(c.SentInfos, info)
	return nil
}

// MarkSent records a Message-ID as already sent (mailapi.SentLookup).
func (c *Core) MarkSent(messageIDHeader string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sentIDs == nil {
		c.sentIDs = map[string]bool{}
	}
	c.sentIDs[strings.ToLower(strings.Trim(messageIDHeader, "<>"))] = true
}

// MessageSent implements mailapi.SentLookup.
func (c *Core) MessageSent(_ context.Context, _, messageIDHeader string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sentIDs[strings.ToLower(strings.Trim(messageIDHeader, "<>"))]
}

// Sent returns recorded OnSent calls.
func (c *Core) Sent() []mailapi.SentInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]mailapi.SentInfo(nil), c.SentInfos...)
}

// Notify implements mailapi.Core.
func (c *Core) Notify(_ context.Context, n core.Notification) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Notifications = append(c.Notifications, n)
}

// Notified returns recorded notifications.
func (c *Core) Notified() []core.Notification {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]core.Notification(nil), c.Notifications...)
}

// ErrBadQuery is returned by the default matcher for unparsable queries.
var ErrBadQuery = errors.New("search: unbalanced parenthesis")

// SimpleMatch is a tiny query matcher: space-separated terms ANDed;
// "from:x", "to:x", "subject:x" are substring matches; other words match the
// subject; a "(" without ")" is a parse error.
func SimpleMatch(query string, m mailapi.Message) (bool, error) {
	if strings.Count(query, "(") != strings.Count(query, ")") {
		return false, ErrBadQuery
	}
	for _, term := range strings.Fields(query) {
		k, v, ok := strings.Cut(term, ":")
		v = strings.ToLower(v)
		var hay string
		if !ok {
			v, hay = strings.ToLower(term), strings.ToLower(m.Subject)
		} else {
			switch k {
			case "from":
				hay = strings.ToLower(m.From.Email + " " + m.From.Name)
			case "to":
				for _, a := range append(append([]mailapi.Address{}, m.To...), m.Cc...) {
					hay += strings.ToLower(a.Email) + " "
				}
			case "subject":
				hay = strings.ToLower(m.Subject)
			default:
				return false, errors.New("unknown operator " + k)
			}
		}
		if !strings.Contains(hay, v) {
			return false, nil
		}
	}
	return true, nil
}

// MatchMessage implements mailapi.Core.
func (c *Core) MatchMessage(_ context.Context, userID, query, messageID string) (bool, error) {
	c.mu.Lock()
	m, ok := c.messages[messageID]
	f := c.MatchFunc
	c.mu.Unlock()
	if !ok || m.userID != userID {
		return false, mailapi.ErrNotFound
	}
	if f == nil {
		f = SimpleMatch
	}
	return f(query, m.content.Message)
}

// SearchThreads implements mailapi.Core.
func (c *Core) SearchThreads(_ context.Context, userID, query string, mailboxIDs []string, limit int) (int, []mailapi.ThreadSummary, []string, error) {
	c.mu.Lock()
	sf, mf := c.SearchFunc, c.MatchFunc
	var msgs []mailapi.Message
	for _, m := range c.messages {
		if m.userID == userID {
			msgs = append(msgs, m.content.Message)
		}
	}
	threads := map[string]mailapi.ThreadSummary{}
	for id, t := range c.threads {
		threads[id] = t.detail.Thread
	}
	c.mu.Unlock()
	if sf != nil {
		return sf(userID, query, mailboxIDs, limit)
	}
	if mf == nil {
		mf = SimpleMatch
	}
	if _, err := mf(query, mailapi.Message{}); errors.Is(err, ErrBadQuery) {
		return 0, nil, nil, err
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].ID < msgs[j].ID })
	inScope := func(mb string) bool {
		if len(mailboxIDs) == 0 {
			return true
		}
		for _, id := range mailboxIDs {
			if id == mb {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	var sum []mailapi.ThreadSummary
	var mids []string
	for _, m := range msgs {
		ok, err := mf(query, m)
		if err != nil {
			return 0, nil, nil, err
		}
		if !ok || !inScope(m.MailboxID) {
			continue
		}
		mids = append(mids, m.ID)
		if !seen[m.ThreadID] {
			seen[m.ThreadID] = true
			t := threads[m.ThreadID]
			t.ID = m.ThreadID
			sum = append(sum, t)
		}
	}
	total := len(sum)
	if limit >= 0 && len(sum) > limit {
		sum = sum[:limit]
	}
	return total, sum, mids, nil
}

// RuleMessages implements mailapi.Core. Headers are the stored content
// headers (FullHeaders when BodyState is "available"); messages whose
// BodyState is "available" carry nothing extra: the body comes through
// MessageContent, as in mail-core.
func (c *Core) RuleMessages(_ context.Context, userID string, messageIDs []string) ([]mailapi.RuleMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []mailapi.RuleMessage{}
	for _, id := range messageIDs {
		m, ok := c.messages[id]
		if !ok || m.userID != userID {
			continue
		}
		rm := mailapi.RuleMessage{Message: m.content.Message, ReceivedAt: m.content.Message.Date, Headers: map[string][]string{},
			HasAttachments: len(m.content.Message.Attachments) > 0, InInbox: true}
		for k, v := range m.content.Headers {
			rm.Headers[k] = v
		}
		if c.RuleMessageFunc != nil {
			c.RuleMessageFunc(&rm)
		}
		out = append(out, rm)
	}
	return out, nil
}

// RecentMessageIDs implements mailapi.Core (newest Date first, then id).
func (c *Core) RecentMessageIDs(_ context.Context, userID string, mailboxIDs []string, limit int) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msgs []mailapi.Message
	for _, m := range c.messages {
		if m.userID != userID {
			continue
		}
		if len(mailboxIDs) > 0 {
			in := false
			for _, id := range mailboxIDs {
				in = in || id == m.content.Message.MailboxID
			}
			if !in {
				continue
			}
		}
		msgs = append(msgs, m.content.Message)
	}
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].Date != msgs[j].Date {
			return msgs[i].Date > msgs[j].Date
		}
		return msgs[i].ID > msgs[j].ID
	})
	out := []string{}
	for _, m := range msgs {
		if len(out) == limit {
			break
		}
		out = append(out, m.ID)
	}
	return out, nil
}
