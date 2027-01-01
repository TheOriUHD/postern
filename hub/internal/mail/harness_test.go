package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

const (
	userA = "usr_alice"
	userB = "usr_bob"
)

// ─── fakes ───

type fakeNotifier struct {
	mu   sync.Mutex
	list []core.Notification
}

func (f *fakeNotifier) Notify(_ context.Context, n core.Notification) {
	f.mu.Lock()
	f.list = append(f.list, n)
	f.mu.Unlock()
}

func (f *fakeNotifier) take() []core.Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.list
	f.list = nil
	return out
}

func (f *fakeNotifier) kinds() []string {
	var out []string
	for _, n := range f.take() {
		out = append(out, string(n.Kind))
	}
	return out
}

type fakeSettings struct {
	mu sync.Mutex
	v  map[string]map[string]any
}

func (f *fakeSettings) set(user, key string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.v[user] == nil {
		f.v[user] = map[string]any{}
	}
	f.v[user][key] = v
}

func (f *fakeSettings) AccountSetting(_ context.Context, userID, key string, dst any) (bool, error) {
	f.mu.Lock()
	v, ok := f.v[userID][key]
	f.mu.Unlock()
	if !ok {
		return false, nil
	}
	b, _ := json.Marshal(v)
	return true, json.Unmarshal(b, dst)
}

// fakeAuth authenticates by X-Test-User (X-Test-Admin: 1 for admins).
type fakeAuth struct{}

func (fakeAuth) Authenticate(r *http.Request) (*core.Principal, error) {
	u := r.Header.Get("X-Test-User")
	cookie := false
	if u == "" {
		if c, err := r.Cookie("test_user"); err == nil {
			u, cookie = c.Value, true
		}
	}
	if u == "" {
		return nil, nil
	}
	role := core.RoleMember
	if r.Header.Get("X-Test-Admin") == "1" {
		role = core.RoleAdmin
	}
	client := core.ClientWeb
	if c := r.Header.Get("X-Test-Client"); c != "" {
		client = c
	}
	// Sessions may read the credentials vault unless X-Test-Untrusted is set.
	trusted := r.Header.Get("X-Test-Untrusted") == ""
	return &core.Principal{UserID: u, DeviceID: "dev_" + u, Role: role, Client: client, ViaCookie: cookie, Trusted: trusted}, nil
}

type fakeAuto struct {
	mu       sync.Mutex
	calls    [][]string
	outcomes map[string]mailapi.RuleOutcome
	handled  []mailapi.Command
	result   any // HandleCommand's data when set
}

func (f *fakeAuto) OnNewMessages(_ context.Context, _ string, ids []string) (map[string]mailapi.RuleOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, ids)
	out := map[string]mailapi.RuleOutcome{}
	for _, id := range ids {
		if o, ok := f.outcomes[id]; ok {
			out[id] = o
		} else if o, ok := f.outcomes["*"]; ok {
			out[id] = o
		}
	}
	return out, nil
}

func (f *fakeAuto) HandleCommand(_ context.Context, _ string, c mailapi.Command) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handled = append(f.handled, c)
	if f.result != nil {
		return f.result, nil
	}
	return map[string]string{"handled": c.Type}, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// ─── environment ───

type testEnv struct {
	t        testing.TB
	ctx      context.Context
	s        *Service
	d        *deps.Deps
	notes    *fakeNotifier
	settings *fakeSettings
	auto     *fakeAuto
	clock    *clock
	srv      *api.Server
	http     *httptest.Server
}

func newTestEnv(t testing.TB, accounts ...*fakeprovider.Account) *testEnv {
	t.Helper()
	return newTestEnvWith(t, mailapi.Options{Mode: mailapi.ModeHub}, accounts...)
}

// newTestEnvWith builds the environment with explicit options (client mode).
func newTestEnvWith(t testing.TB, opts mailapi.Options, accounts ...*fakeprovider.Account) *testEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, BodyCacheDays: 30, MaxUploadMB: 5, PublicURL: ""}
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
	// An encrypted mail.db, as on a Hub.
	if err := v.OpenIndex(ctx, false); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{userA, userB} {
		if err := st.Tx(ctx, func(tx *store.Tx) error { return v.CreateUserKey(tx, u) }); err != nil {
			t.Fatal(err)
		}
	}
	notes := &fakeNotifier{}
	settings := &fakeSettings{v: map[string]map[string]any{}}
	d := &deps.Deps{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: st, Vault: v,
		Changes: changelog.New(st), Hooks: &core.Hooks{}, StartedAt: time.Now(), Auth: fakeAuth{}, Notifier: notes, Settings: settings}
	s, err := NewWithOptions(d, fakeprovider.Registry(accounts...), opts)
	if err != nil {
		t.Fatal(err)
	}
	ck := &clock{t: time.Now().UTC().Truncate(time.Millisecond)}
	s.now = ck.now
	s.sched.now = ck.now
	s.authServers = []string{"example.com"} // "mx.example.com" in the tests' Authentication-Results
	s.checkTimeout = 5 * time.Second
	auto := &fakeAuto{outcomes: map[string]mailapi.RuleOutcome{}}
	s.auto, s.cmds = auto, auto
	s.discover = func(ctx context.Context, email string) (provider.DiscoverResult, error) {
		return provider.DiscoverResult{}, provider.ErrNotSupported
	}
	srv := api.New(cfg, d.Log, fakeAuth{})
	s.Routes(srv)
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	t.Cleanup(s.stopAllWorkers)
	return &testEnv{t: t, ctx: ctx, s: s, d: d, notes: notes, settings: settings, auto: auto, clock: ck, srv: srv, http: hs}
}

// imapAccount returns an IMAP-like account with the standard folders.
func imapAccount(email string) *fakeprovider.Account {
	a := fakeprovider.New(email)
	a.AddFolder("INBOX", "Inbox", provider.RoleInbox)
	a.AddFolder("Sent", "Sent", provider.RoleSent)
	a.AddFolder("Archive", "Archive", provider.RoleArchive)
	a.AddFolder("Trash", "Trash", provider.RoleTrash)
	a.AddFolder("Junk", "Junk", provider.RoleSpam)
	a.AddFolder("Drafts", "Drafts", provider.RoleDrafts)
	return a
}

func gmailAccount(email string) *fakeprovider.Account {
	a := fakeprovider.NewGmail(email)
	a.AddFolder("INBOX", "Inbox", provider.RoleInbox)
	a.AddFolder("SENT", "Sent", provider.RoleSent)
	a.AddFolder("TRASH", "Trash", provider.RoleTrash)
	a.AddFolder("SPAM", "Spam", provider.RoleSpam)
	a.AddFolder("DRAFT", "Drafts", provider.RoleDrafts)
	return a
}

func (e *testEnv) addMailbox(userID string, a *fakeprovider.Account) *mailboxRow {
	e.t.Helper()
	kind := a.Kind
	m, err := e.s.createMailbox(e.ctx, userID, newMailbox{Kind: kind, Email: a.Email, DisplayName: "Me",
		Config: mailboxConfig{IMAP: &ServerConfig{Host: "imap.example.com", Port: 993, Security: "tls"}},
		Creds:  mailboxCreds{Password: "secret"}, Caps: a.Caps})
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

func (e *testEnv) sync(mailboxID string) {
	e.t.Helper()
	if err := e.s.syncNow(e.ctx, mailboxID); err != nil {
		e.t.Fatalf("sync: %v", err)
	}
}

// changesSince returns the raw (uncoalesced) change rows after seq.
func (e *testEnv) changesSince(userID string, seq int64) []changelog.Change {
	e.t.Helper()
	rows, err := e.d.Store.R.Query(`SELECT seq, entity, op, entity_id, COALESCE(data, '') FROM change_log WHERE user_id = ? AND seq > ? ORDER BY seq`, userID, seq)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []changelog.Change
	for rows.Next() {
		var c changelog.Change
		var data string
		if err := rows.Scan(&c.Seq, &c.Entity, &c.Op, &c.ID, &data); err != nil {
			e.t.Fatal(err)
		}
		c.Data = json.RawMessage(data)
		out = append(out, c)
	}
	return out
}

func (e *testEnv) head() int64 {
	h, err := e.d.Changes.Head(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return h
}

func countEntity(cs []changelog.Change, entity, op string) int {
	n := 0
	for _, c := range cs {
		if c.Entity == entity && (op == "" || c.Op == op) {
			n++
		}
	}
	return n
}

func (e *testEnv) threads(userID, view string) []mailapi.ThreadSummary {
	e.t.Helper()
	p, err := e.s.listThreads(e.ctx, userID, listQuery{View: view, Limit: 200})
	if err != nil {
		e.t.Fatalf("list %s: %v", view, err)
	}
	return p.Threads
}

func (e *testEnv) detail(userID, threadID string) mailapi.ThreadDetail {
	e.t.Helper()
	d, err := e.s.ThreadDetail(e.ctx, userID, threadID)
	if err != nil {
		e.t.Fatalf("detail: %v", err)
	}
	return d
}

func (e *testEnv) msgByHeader(userID, msgID string) *msgRow {
	e.t.Helper()
	ms, err := e.s.loadMessages(e.ctx, e.d.Store.R, `m.user_id = ? AND m.message_id_header = ? ORDER BY m.n`, userID, msgID)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(ms) == 0 {
		return nil
	}
	return ms[0]
}

func (e *testEnv) exec(userID string, cmds ...mailapi.Command) []mailapi.CommandResult {
	e.t.Helper()
	res, err := e.s.Exec(e.ctx, userID, "dev", cmds)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *testEnv) mustOK(res []mailapi.CommandResult) {
	e.t.Helper()
	for _, r := range res {
		if !r.OK {
			e.t.Fatalf("command %s failed: %+v", r.ID, r.Error)
		}
	}
}

// runOps executes queued provider operations for a mailbox.
func (e *testEnv) runOps(mailboxID string) {
	e.t.Helper()
	m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mailboxID)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.getWorker(m.ID, m.UserID).runOps(e.ctx); err != nil {
		e.t.Fatalf("runOps: %v", err)
	}
}

func (e *testEnv) opCount(mailboxID string) int {
	var n int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_ops WHERE mailbox_id = ?`, mailboxID).Scan(&n)
	return n
}

// do performs an HTTP request as userID ("" = anonymous).
func (e *testEnv) do(method, path, userID string, body any, hdr ...string) (*http.Response, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.http.URL+path, rd)
	if userID != "" {
		req.Header.Set("X-Test-User", userID)
	}
	if method != http.MethodGet {
		req.Header.Set("X-MC-Client", "web")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (e *testEnv) getJSON(path, userID string, dst any) int {
	e.t.Helper()
	resp, b := e.do(http.MethodGet, path, userID, nil)
	if dst != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(b, dst); err != nil {
			e.t.Fatalf("decode %s: %v (%s)", path, err, b)
		}
	}
	return resp.StatusCode
}

func addr(name, email string) *provider.Address { return &provider.Address{Name: name, Email: email} }

// msg builds a provider message.
func msg(id, subject string, from *provider.Address, at time.Time, opts ...func(*provider.Message)) provider.Message {
	m := provider.Message{MessageID: id, Subject: subject, From: from, To: []provider.Address{{Email: "me@example.com"}},
		Date: at, ReceivedAt: at, Snippet: "snippet of " + subject, Size: 1234}
	for _, o := range opts {
		o(&m)
	}
	return m
}

func replyTo(parent string, refs ...string) func(*provider.Message) {
	return func(m *provider.Message) {
		m.InReplyTo = parent
		m.References = append(refs, parent)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var _ = strings.Contains

func itoa(i int) string { return strconv.Itoa(i) }

func contextWithCancel(e *testEnv) (context.Context, context.CancelFunc) {
	return context.WithCancel(e.ctx)
}

func waitFor(t testing.TB, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func store_fmt(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

type corePrincipal = core.Principal
