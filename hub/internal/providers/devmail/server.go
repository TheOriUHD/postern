package devmail

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-smtp"
)

// Options configures a full devmail environment.
type Options struct {
	IMAPAddr string // default 127.0.0.1:1143
	SMTPAddr string // default 127.0.0.1:1025
	HTTPAddr string // default 127.0.0.1:1080; "-" disables the HTTP API
	Seed     bool   // seed the default accounts with the demo corpus
	// SeedPerAccount and SeedDays tune the corpus size (0 = defaults: about
	// 150 messages per account over 60 days).
	SeedPerAccount int
	SeedDays       float64
	// Trickle delivers a new message to a random account at this interval
	// (0 = off).
	Trickle time.Duration
	Logger  *log.Logger // nil = discard
	Now     func() time.Time
	IMAP    IMAPOptions
}

// Server is a running devmail environment.
type Server struct {
	Store    *Store
	IMAPAddr string // actual listen addresses
	SMTPAddr string
	HTTPAddr string

	opts    Options
	log     *log.Logger
	imapLn  net.Listener
	imapSrv *imapserver.Server
	smtpLn  net.Listener
	smtpSrv *smtp.Server
	httpSrv *http.Server
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	seedMu  sync.Mutex
}

// Start creates the store, seeds it and starts all listeners.
func Start(opts Options) (*Server, error) {
	if opts.IMAPAddr == "" {
		opts.IMAPAddr = "127.0.0.1:1143"
	}
	if opts.SMTPAddr == "" {
		opts.SMTPAddr = "127.0.0.1:1025"
	}
	if opts.HTTPAddr == "" {
		opts.HTTPAddr = "127.0.0.1:1080"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	if opts.IMAP.Logger == nil {
		opts.IMAP.Logger = logger
	}
	s := &Server{Store: NewStore(), opts: opts, log: logger}
	s.populate()

	var err error
	if s.imapLn, s.imapSrv, err = ServeIMAP(s.Store, opts.IMAPAddr, opts.IMAP); err != nil {
		return nil, fmt.Errorf("devmail: imap listen: %w", err)
	}
	s.IMAPAddr = s.imapLn.Addr().String()
	if s.smtpLn, s.smtpSrv, err = ServeSMTP(s.Store, opts.SMTPAddr, SMTPOptions{Logger: logger}); err != nil {
		s.Close()
		return nil, fmt.Errorf("devmail: smtp listen: %w", err)
	}
	s.SMTPAddr = s.smtpLn.Addr().String()
	if opts.HTTPAddr != "-" {
		ln, err := net.Listen("tcp", opts.HTTPAddr)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("devmail: http listen: %w", err)
		}
		s.HTTPAddr = ln.Addr().String()
		s.httpSrv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = s.httpSrv.Serve(ln) }()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if opts.Trickle > 0 {
		s.wg.Add(1)
		go s.trickle(ctx, opts.Trickle)
	}
	return s, nil
}

func (s *Server) populate() {
	s.seedMu.Lock()
	defer s.seedMu.Unlock()
	s.Store.Reset()
	if s.opts.Seed {
		Seed(s.Store, SeedOptions{Now: s.opts.Now(), PerAccount: s.opts.SeedPerAccount, FillDays: s.opts.SeedDays})
		return
	}
	for _, a := range DefaultAccounts {
		CreateAccount(s.Store, a, DefaultPassword, accountFolders[a]...)
	}
}

func (s *Server) trickle(ctx context.Context, every time.Duration) {
	defer s.wg.Done()
	rnd := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 99))
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			acct, subj := s.Store.TrickleMessage(rnd, s.opts.Now())
			s.log.Printf("devmail: trickle delivered %q to %s", subj, acct)
		}
	}
}

// Close stops every listener.
func (s *Server) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.httpSrv.Shutdown(ctx)
		cancel()
	}
	if s.imapSrv != nil {
		_ = s.imapSrv.Close()
	}
	if s.smtpSrv != nil {
		_ = s.smtpSrv.Close()
	}
	s.wg.Wait()
	return nil
}

// Banner describes the connection settings.
func (s *Server) Banner() string {
	host, imapPort, _ := net.SplitHostPort(s.IMAPAddr)
	_, smtpPort, _ := net.SplitHostPort(s.SMTPAddr)
	var b strings.Builder
	b.WriteString("\n  devmail — local test mail server (in-memory, plaintext, DO NOT expose)\n\n")
	fmt.Fprintf(&b, "  IMAP   %s  port %s  security: none  auth: PLAIN/LOGIN/XOAUTH2\n", host, imapPort)
	fmt.Fprintf(&b, "  SMTP   %s  port %s  security: none  auth: PLAIN/LOGIN (optional)\n", host, smtpPort)
	if s.HTTPAddr != "" {
		fmt.Fprintf(&b, "  HTTP   http://%s  (POST /send, GET /accounts, GET /messages?account=&folder=, POST /flags, POST /reset)\n", s.HTTPAddr)
	}
	b.WriteString("\n  Accounts (password \"" + DefaultPassword + "\"):\n")
	for _, u := range s.Store.Users() {
		n := 0
		for _, name := range u.MailboxNames() {
			if m, err := u.Mailbox(name); err == nil {
				n += m.Len()
			}
		}
		fmt.Fprintf(&b, "    %-20s %4d messages\n", u.Email, n)
	}
	b.WriteString("\n  In the Hub (POSTERN_DEV=1) add a mailbox with one of these addresses; autodiscovery\n  maps *.test to this server. Manual settings: IMAP " + s.IMAPAddr + " / SMTP " + s.SMTPAddr + ", security none.\n")
	if s.opts.Trickle > 0 {
		fmt.Fprintf(&b, "  Trickle: a new message every %s\n", s.opts.Trickle)
	}
	return b.String()
}

// --- HTTP control API ---

// SendRequest is the body of POST /send.
type SendRequest struct {
	From      string   `json:"from"`
	To        []string `json:"to"`
	Cc        []string `json:"cc,omitempty"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text,omitempty"`
	HTML      string   `json:"html,omitempty"`
	InReplyTo string   `json:"inReplyTo,omitempty"`
}

// Handler returns the HTTP control API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /send", s.handleSend)
	mux.HandleFunc("GET /accounts", s.handleAccounts)
	mux.HandleFunc("GET /messages", s.handleMessages)
	mux.HandleFunc("POST /flags", s.handleFlags)
	mux.HandleFunc("POST /reset", func(w http.ResponseWriter, r *http.Request) {
		if !jsonOrEmpty(r) {
			httpError(w, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
			return
		}
		s.populate()
		writeJSON(w, map[string]any{"ok": true, "seeded": s.opts.Seed})
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, s.Banner())
	})
	return mux
}

// jsonOrEmpty requires JSON for state-changing requests so a web page
// cannot drive the API with a simple (non-preflighted) cross-origin POST.
func jsonOrEmpty(r *http.Request) bool {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return ct == "application/json"
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func parseAddr(s string) (mail.Address, error) {
	a, err := mail.ParseAddress(s)
	if err != nil {
		return mail.Address{}, err
	}
	return *a, nil
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if !jsonOrEmpty(r) {
		httpError(w, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
		return
	}
	var req SendRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 10<<20)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	from, err := parseAddr(req.From)
	if err != nil {
		httpError(w, http.StatusBadRequest, "invalid from")
		return
	}
	if len(req.To) == 0 {
		httpError(w, http.StatusBadRequest, "to is required")
		return
	}
	var to, cc []mail.Address
	var rcpts []string
	for _, l := range []struct {
		in  []string
		out *[]mail.Address
	}{{req.To, &to}, {req.Cc, &cc}} {
		for _, t := range l.in {
			a, err := parseAddr(t)
			if err != nil {
				httpError(w, http.StatusBadRequest, "invalid recipient "+t)
				return
			}
			*l.out = append(*l.out, a)
			rcpts = append(rcpts, a.Address)
		}
	}
	if req.Text == "" && req.HTML == "" {
		req.Text = "(no content)"
	}
	now := s.opts.Now()
	raw, id := NewMessage(from, to, cc, req.Subject, req.Text, req.HTML, req.InReplyTo, now)
	d := s.Store.Deliver(from.Address, rcpts, raw, now)
	if u := s.Store.User(from.Address); u != nil {
		if sent := u.MailboxByRole(imap.MailboxAttrSent); sent != nil {
			sent.Append(raw, []imap.Flag{imap.FlagSeen}, now)
		}
	}
	writeJSON(w, map[string]any{"messageId": id, "delivered": nonNil(d.To), "dropped": nonNil(d.External)})
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

type accountJSON struct {
	Email     string        `json:"email"`
	Mailboxes []mailboxJSON `json:"mailboxes"`
}

type mailboxJSON struct {
	Name        string   `json:"name"`
	SpecialUse  []string `json:"specialUse"`
	Messages    int      `json:"messages"`
	Unseen      int      `json:"unseen"`
	UIDValidity uint32   `json:"uidValidity"`
	UIDNext     uint32   `json:"uidNext"`
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	out := []accountJSON{}
	for _, u := range s.Store.Users() {
		a := accountJSON{Email: u.Email, Mailboxes: []mailboxJSON{}}
		for _, name := range u.MailboxNames() {
			m, err := u.Mailbox(name)
			if err != nil {
				continue
			}
			st := m.StatusData(&imap.StatusOptions{NumMessages: true, NumUnseen: true, UIDNext: true, UIDValidity: true})
			su := []string{}
			for _, at := range m.SpecialUse() {
				su = append(su, string(at))
			}
			a.Mailboxes = append(a.Mailboxes, mailboxJSON{
				Name: name, SpecialUse: su, Messages: int(*st.NumMessages), Unseen: int(*st.NumUnseen),
				UIDValidity: st.UIDValidity, UIDNext: uint32(st.UIDNext),
			})
		}
		out = append(out, a)
	}
	writeJSON(w, out)
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	u := s.Store.User(r.URL.Query().Get("account"))
	if u == nil {
		httpError(w, http.StatusNotFound, "unknown account")
		return
	}
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	m, err := u.Mailbox(folder)
	if err != nil {
		httpError(w, http.StatusNotFound, "unknown folder")
		return
	}
	writeJSON(w, m.Messages())
}

// FlagsRequest is the body of POST /flags (simulates another client).
type FlagsRequest struct {
	Account string   `json:"account"`
	Folder  string   `json:"folder"`
	UID     uint32   `json:"uid"`
	Add     []string `json:"add,omitempty"`
	Remove  []string `json:"remove,omitempty"`
	Expunge bool     `json:"expunge,omitempty"`
}

func (s *Server) handleFlags(w http.ResponseWriter, r *http.Request) {
	if !jsonOrEmpty(r) {
		httpError(w, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
		return
	}
	var req FlagsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	u := s.Store.User(req.Account)
	if u == nil {
		httpError(w, http.StatusNotFound, "unknown account")
		return
	}
	m, err := u.Mailbox(req.Folder)
	if err != nil {
		httpError(w, http.StatusNotFound, "unknown folder")
		return
	}
	toFlags := func(l []string) []imap.Flag {
		out := make([]imap.Flag, len(l))
		for i, f := range l {
			out[i] = imap.Flag(f)
		}
		return out
	}
	ok := true
	if len(req.Add) > 0 {
		ok = m.SetFlags(imap.UID(req.UID), imap.StoreFlagsAdd, toFlags(req.Add)...)
	}
	if ok && len(req.Remove) > 0 {
		ok = m.SetFlags(imap.UID(req.UID), imap.StoreFlagsDel, toFlags(req.Remove)...)
	}
	if ok && req.Expunge {
		ok = m.ExpungeUIDs(imap.UID(req.UID)) == 1
	}
	if !ok {
		httpError(w, http.StatusNotFound, "unknown uid")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
