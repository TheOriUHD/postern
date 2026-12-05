package imap

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

// env is an in-process devmail server plus helpers.
type env struct {
	t        *testing.T
	st       *devmail.Store
	user     *devmail.User
	imapAddr string
	smtpAddr string
	clock    *clock

	mu         sync.Mutex
	deliveries []devmail.Delivery
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

const testUser = "alice@example.test"
const testPass = "s3cret"

type envOpts struct {
	caps   goimap.CapSet
	delim  rune
	prefix string
	bare   bool // no standard folders
}

func newEnv(t *testing.T, o envOpts) *env {
	t.Helper()
	st := devmail.NewStore()
	if o.delim != 0 {
		st.Delim = o.delim
	}
	st.Prefix = o.prefix
	var u *devmail.User
	if o.bare {
		u = st.AddUser(testUser, testPass)
	} else {
		u = devmail.CreateAccount(st, testUser, testPass)
	}
	st.AddUser("bob@example.test", "bobpass")
	e := &env{t: t, st: st, user: u, clock: &clock{t: time.Now().Truncate(time.Second)}}
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{Caps: o.caps})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	e.imapAddr = ln.Addr().String()
	sln, ssrv, err := devmail.ServeSMTP(st, "127.0.0.1:0", devmail.SMTPOptions{OnDeliver: func(d devmail.Delivery) {
		e.mu.Lock()
		e.deliveries = append(e.deliveries, d)
		e.mu.Unlock()
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ssrv.Close() })
	e.smtpAddr = sln.Addr().String()
	return e
}

func hostPort(t *testing.T, addr string) (string, int) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(p)
	return h, n
}

func (e *env) config(mod ...func(*provider.Config)) provider.Config {
	ih, ip := hostPort(e.t, e.imapAddr)
	sh, sp := hostPort(e.t, e.smtpAddr)
	cfg := provider.Config{
		Kind:   provider.KindIMAP,
		Email:  testUser,
		IMAP:   &provider.ServerConfig{Host: ih, Port: ip, Security: provider.SecurityNone},
		SMTP:   &provider.ServerConfig{Host: sh, Port: sp, Security: provider.SecurityNone},
		Creds:  provider.Credentials{Password: testPass},
		Logger: slog.New(slog.NewTextHandler(testWriter{e.t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Now:    e.clock.Now,
	}
	for _, m := range mod {
		m(&cfg)
	}
	return cfg
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}

func (e *env) adapter(mod ...func(*provider.Config)) *Adapter {
	e.t.Helper()
	a, err := New(e.config(mod...))
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = a.Close() })
	return a.(*Adapter)
}

func (e *env) mbox(name string) *devmail.Mailbox {
	e.t.Helper()
	m, err := e.user.Mailbox(name)
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

var msgSeq int

// add appends a simple message and returns its UID.
func (e *env) add(folder, subject string, date time.Time, flags ...goimap.Flag) goimap.UID {
	msgSeq++
	raw := fmt.Sprintf("From: Sender %d <sender%d@example.org>\r\nTo: Alice <alice@example.test>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <m%d@example.org>\r\nList-Unsubscribe: <https://example.org/u/%d>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello number %d, this is the body of %q.\r\n",
		msgSeq, msgSeq, subject, date.Format(time.RFC1123Z), msgSeq, msgSeq, msgSeq, subject)
	return e.mbox(folder).Append([]byte(raw), flags, date)
}

// --- recording sink ---

type call struct {
	kind    string // folders | upsert | flags | delete | reset
	folders []provider.Folder
	msgs    []provider.Message
	flags   []provider.FlagUpdate
	refs    []provider.MessageRef
	folder  string
}

type recSink struct {
	mu      sync.Mutex
	calls   []call
	failOn  string
	failErr error
}

func (s *recSink) rec(c call) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failOn == c.kind {
		return s.failErr
	}
	s.calls = append(s.calls, c)
	return nil
}

func (s *recSink) Folders(ctx context.Context, f []provider.Folder, complete bool) error {
	return s.rec(call{kind: "folders", folders: f})
}
func (s *recSink) Upsert(ctx context.Context, m []provider.Message) error {
	return s.rec(call{kind: "upsert", msgs: m})
}
func (s *recSink) Flags(ctx context.Context, u []provider.FlagUpdate) error {
	return s.rec(call{kind: "flags", flags: u})
}
func (s *recSink) Delete(ctx context.Context, r []provider.MessageRef) error {
	return s.rec(call{kind: "delete", refs: r})
}
func (s *recSink) ResetFolder(ctx context.Context, f string) error {
	return s.rec(call{kind: "reset", folder: f})
}

func (s *recSink) take() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.calls
	s.calls = nil
	return c
}

func upserts(cs []call) []provider.Message {
	var out []provider.Message
	for _, c := range cs {
		if c.kind == "upsert" {
			out = append(out, c.msgs...)
		}
	}
	return out
}

func flagsOf(cs []call) []provider.FlagUpdate {
	var out []provider.FlagUpdate
	for _, c := range cs {
		if c.kind == "flags" {
			out = append(out, c.flags...)
		}
	}
	return out
}

func deletes(cs []call) []provider.MessageRef {
	var out []provider.MessageRef
	for _, c := range cs {
		if c.kind == "delete" {
			out = append(out, c.refs...)
		}
	}
	return out
}

// syncAll runs Sync until More is false and returns the final state.
func syncAll(t *testing.T, a *Adapter, state []byte, sink provider.Sink, opts provider.SyncOptions) []byte {
	t.Helper()
	for i := 0; i < 100; i++ {
		res, err := a.Sync(context.Background(), state, sink, opts)
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		if !json.Valid(res.State) {
			t.Fatalf("state is not JSON: %s", res.State)
		}
		state = res.State
		if !res.More {
			return state
		}
	}
	t.Fatal("sync did not converge")
	return nil
}

func uidOf(t *testing.T, ref provider.MessageRef) goimap.UID {
	t.Helper()
	_, u, err := parseRemoteID(ref.RemoteID)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

type staticToken string

func (s staticToken) Token() (*oauth2.Token, error) {
	return &oauth2.Token{AccessToken: string(s), Expiry: time.Now().Add(time.Hour)}, nil
}
