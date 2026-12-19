package imap

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/sieve"
)

// fakeSieve is a ManageSieve server (RFC 5804) with scripts in memory.
type fakeSieve struct {
	t        *testing.T
	ln       net.Listener
	tlsConf  *tls.Config // nil = no STARTTLS
	ext      string      // SIEVE capability
	user     string
	pass     string
	mu       sync.Mutex
	scripts  map[string]string
	active   string
	puts     int
	commands []string
}

func newFakeSieve(t *testing.T, withTLS bool, ext string) *fakeSieve {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSieve{t: t, ln: ln, ext: "fileinto reject envelope vacation date relational imap4flags",
		user: "me@example.org", pass: "secret", scripts: map[string]string{}}
	if ext != "" {
		f.ext = ext
	}
	if withTLS {
		f.tlsConf = &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}}
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	prev := sieveAddr
	sieveAddr = func(string) string { return ln.Addr().String() }
	t.Cleanup(func() { sieveAddr = prev })
	return f
}

func selfSigned(t *testing.T) tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func (f *fakeSieve) caps(w io.Writer, afterTLS bool) {
	io.WriteString(w, "\"IMPLEMENTATION\" \"Fake Pigeonhole\"\r\n\"SIEVE\" \""+f.ext+"\"\r\n\"SASL\" \"PLAIN LOGIN\"\r\n")
	if f.tlsConf != nil && !afterTLS {
		io.WriteString(w, "\"STARTTLS\"\r\n")
	}
	io.WriteString(w, "\"VERSION\" \"1.0\"\r\nOK \"Fake ManageSieve ready.\"\r\n")
}

// readArg reads a quoted string or a {n+} literal from a command line.
func readArg(r *bufio.Reader, rest string) (string, string) {
	rest = strings.TrimLeft(rest, " ")
	if strings.HasPrefix(rest, "\"") {
		var b strings.Builder
		i := 1
		for ; i < len(rest) && rest[i] != '"'; i++ {
			if rest[i] == '\\' {
				i++
			}
			b.WriteByte(rest[i])
		}
		return b.String(), rest[i+1:]
	}
	if strings.HasPrefix(rest, "{") {
		end := strings.Index(rest, "}")
		n, _ := strconv.Atoi(strings.TrimSuffix(rest[1:end], "+"))
		buf := make([]byte, n)
		io.ReadFull(r, buf)
		tail, _ := r.ReadString('\n')
		return string(buf), strings.TrimRight(tail, "\r\n")
	}
	return "", rest
}

func (f *fakeSieve) serve(c net.Conn) {
	defer c.Close()
	var conn net.Conn = c
	r := bufio.NewReader(conn)
	f.caps(conn, false)
	authed := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd, rest, _ := strings.Cut(line, " ")
		cmd = strings.ToUpper(cmd)
		f.mu.Lock()
		f.commands = append(f.commands, cmd)
		f.mu.Unlock()
		switch {
		case cmd == "STARTTLS" && f.tlsConf != nil:
			io.WriteString(conn, "OK \"Begin TLS negotiation now.\"\r\n")
			tc := tls.Server(c, f.tlsConf)
			if tc.Handshake() != nil {
				return
			}
			conn, r = tc, bufio.NewReader(tc)
			f.caps(conn, true)
		case cmd == "AUTHENTICATE":
			mech, rest := readArg(r, rest)
			resp, _ := readArg(r, rest)
			raw, _ := base64.StdEncoding.DecodeString(resp)
			parts := strings.Split(string(raw), "\x00")
			if mech != "PLAIN" || len(parts) != 3 || parts[1] != f.user || parts[2] != f.pass {
				io.WriteString(conn, "NO \"Authentication failed.\"\r\n")
				continue
			}
			authed = true
			io.WriteString(conn, "OK \"Logged in.\"\r\n")
		case cmd == "LOGOUT":
			io.WriteString(conn, "OK \"Logout completed.\"\r\n")
			return
		case !authed:
			io.WriteString(conn, "NO \"Log in first.\"\r\n")
		case cmd == "LISTSCRIPTS":
			f.mu.Lock()
			for name := range f.scripts {
				if name == f.active {
					io.WriteString(conn, "\""+name+"\" ACTIVE\r\n")
				} else {
					io.WriteString(conn, "\""+name+"\"\r\n")
				}
			}
			f.mu.Unlock()
			io.WriteString(conn, "OK \"Listscripts completed.\"\r\n")
		case cmd == "GETSCRIPT":
			name, _ := readArg(r, rest)
			f.mu.Lock()
			body, ok := f.scripts[name]
			f.mu.Unlock()
			if !ok {
				io.WriteString(conn, "NO (NONEXISTENT) \"Script does not exist.\"\r\n")
				continue
			}
			io.WriteString(conn, "{"+strconv.Itoa(len(body))+"}\r\n"+body+"\r\nOK \"Getscript completed.\"\r\n")
		case cmd == "PUTSCRIPT":
			name, rest := readArg(r, rest)
			body, _ := readArg(r, rest)
			if strings.Contains(body, "BROKEN") || strings.Count(body, "vacation :days") > 1 {
				io.WriteString(conn, "NO \"line 3: error: unknown command 'BROKEN'.\"\r\n")
				continue
			}
			f.mu.Lock()
			f.scripts[name] = body
			f.puts++
			f.mu.Unlock()
			io.WriteString(conn, "OK \"Putscript completed.\"\r\n")
		case cmd == "SETACTIVE":
			name, _ := readArg(r, rest)
			f.mu.Lock()
			f.active = name
			f.mu.Unlock()
			io.WriteString(conn, "OK \"Setactive completed.\"\r\n")
		default:
			io.WriteString(conn, "NO \"Unknown command.\"\r\n")
		}
	}
}

func (f *fakeSieve) set(name, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts[name] = body
}

// snap returns the active script name, the number of scripts, the PUTSCRIPT
// count and the commands so far.
func (f *fakeSieve) snap() (string, int, int, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active, len(f.scripts), f.puts, append([]string(nil), f.commands...)
}

func (f *fakeSieve) script(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scripts[name]
}

func sieveAdapter(t *testing.T, sec provider.Security, pass string, now time.Time) *Adapter {
	ad, err := New(provider.Config{Kind: provider.KindIMAP, Email: "me@example.org",
		IMAP:  &provider.ServerConfig{Host: "localhost", Port: 993, Security: sec, InsecureSkipVerify: true},
		Creds: provider.Credentials{Password: pass}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	a := ad.(*Adapter)
	a.SetVacationAddresses([]string{"me@example.org", "alias@example.org"})
	return a
}

const usersScript = "require [\"fileinto\"];\r\n# sort lists\r\nif header :contains \"list-id\" \"go\" {\r\n  fileinto \"Lists\";\r\n}\r\n"

func TestManageSieveVacationEditsTheActiveScript(t *testing.T) {
	ctx := context.Background()
	f := newFakeSieve(t, true, "")
	f.set("mine", usersScript)
	f.mu.Lock()
	f.active = "mine"
	f.mu.Unlock()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	a := sieveAdapter(t, provider.SecurityTLS, "secret", now)
	v, err := a.GetVacation(ctx)
	if err != nil || v.Enabled {
		t.Fatalf("get before: %+v %v", v, err)
	}
	start, end := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC), time.Date(2027, 1, 9, 18, 0, 0, 0, time.UTC)
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Start: start, End: end, Subject: "Away", Message: "Back on the 10th."}); err != nil {
		t.Fatal(err)
	}
	got := f.script("mine")
	if !strings.HasPrefix(got, "require [\"fileinto\"];\r\n"+sieve.BeginMarker) || !strings.HasSuffix(got, "# sort lists\r\nif header :contains \"list-id\" \"go\" {\r\n  fileinto \"Lists\";\r\n}\r\n") {
		t.Fatalf("script:\n%s", got)
	}
	if !strings.Contains(got, `"le" "iso8601" "2027-01-09T18:00:00"`) || !strings.Contains(got, `:addresses ["me@example.org", "alias@example.org"]`) {
		t.Fatalf("block:\n%s", got)
	}
	if act, n, _, _ := f.snap(); act != "mine" || n != 1 {
		t.Fatalf("active %q scripts %d", act, n)
	}
	v, err = a.GetVacation(ctx)
	if err != nil || !v.Enabled || !v.Start.Equal(start) || !v.End.Equal(end) || v.Subject != "Away" || v.Message != "Back on the 10th." {
		t.Fatalf("get after: %+v %v", v, err)
	}
	// Off: the block stays (with the text), without the vacation action.
	if err := a.SetVacation(ctx, provider.Vacation{Subject: "Away", Message: "Back on the 10th."}); err != nil {
		t.Fatal(err)
	}
	if got := f.script("mine"); strings.Contains(got, "vacation :days") || sieve.Remove(got) != usersScript {
		t.Fatalf("off:\n%s", got)
	}
	// The same again changes nothing.
	_, _, puts, _ := f.snap()
	_ = a.SetVacation(ctx, provider.Vacation{Subject: "Away", Message: "Back on the 10th."})
	if _, _, p, _ := f.snap(); p != puts {
		t.Fatal("unchanged script written again")
	}
	// The servers' refusal comes back as an error.
	f.set("mine", usersScript + "BROKEN;\r\n")
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Message: "x"}); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("refused: %v", err)
	}
	// The user's own vacation rule is left alone.
	f.set("mine", "require \"vacation\";\r\nvacation \"I'm away\";\r\n")
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Message: "x"}); err == nil || !strings.Contains(err.Error(), "vacation rule of its own") {
		t.Fatalf("own vacation: %v", err)
	}
	// Server filters: the active script summarised.
	f.set("mine", usersScript)
	src, list, _, err := a.ServerFilters(ctx)
	if err != nil || src != "sieve" || len(list) != 1 || list[0].Name != "mine" || !list[0].Enabled || list[0].Summary != "1 rule; files into Lists" {
		t.Fatalf("filters: %s %+v %v", src, list, err)
	}
}

func TestManageSieveCreatesOwnScriptWithoutDates(t *testing.T) {
	ctx := context.Background()
	f := newFakeSieve(t, false, "fileinto vacation")
	f.set("old", "keep;")
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	a := sieveAdapter(t, provider.SecurityNone, "secret", now)
	// Nothing active and off: nothing is created.
	if err := a.SetVacation(ctx, provider.Vacation{Message: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, n, _, _ := f.snap(); n != 1 {
		t.Fatalf("off: %d scripts", n)
	}
	// Starting tomorrow on a server without "date": written off for now.
	v := provider.Vacation{Enabled: true, Start: now.Add(24 * time.Hour), Message: "Away"}
	if err := a.SetVacation(ctx, v); err != nil {
		t.Fatal(err)
	}
	if act, _, _, _ := f.snap(); act != ownScriptName || strings.Contains(f.script(ownScriptName), "vacation :days") || strings.Contains(f.script(ownScriptName), "currentdate") {
		t.Fatalf("before the range:\n%s", f.script(ownScriptName))
	}
	// At the range start the Hub writes it again: now on.
	a.now = func() time.Time { return now.Add(25 * time.Hour) }
	if err := a.SetVacation(ctx, v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.script(ownScriptName), "require [\"vacation\"];\r\nvacation :days 4 :addresses") {
		t.Fatalf("in the range:\n%s", f.script(ownScriptName))
	}
	_, _, _, cmds := f.snap()
	for _, c := range cmds {
		if c == "STARTTLS" {
			t.Fatal("STARTTLS on a plaintext mailbox")
		}
	}
}

func TestManageSieveNotSupported(t *testing.T) {
	ctx := context.Background()
	// Nobody listening.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	prev := sieveAddr
	sieveAddr = func(string) string { return addr }
	defer func() { sieveAddr = prev }()
	a := sieveAdapter(t, provider.SecurityTLS, "secret", time.Now())
	if _, err := a.GetVacation(ctx); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("no server: %v", err)
	}
	if src, list, _, err := a.ServerFilters(ctx); src != "none" || list != nil || err != nil {
		t.Fatalf("filters: %s %v %v", src, list, err)
	}
	// Plain server, TLS mailbox: no password in the clear.
	f := newFakeSieve(t, false, "")
	b := sieveAdapter(t, provider.SecurityTLS, "secret", time.Now())
	if _, err := b.GetVacation(ctx); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("no STARTTLS: %v", err)
	}
	_, _, _, cmds := f.snap()
	for _, c := range cmds {
		if c == "AUTHENTICATE" {
			t.Fatal("logged in without TLS")
		}
	}
	// Wrong password: not supported (the Hub answers instead), remembered.
	g := newFakeSieve(t, true, "")
	c := sieveAdapter(t, provider.SecurityStartTLS, "wrong", time.Now())
	if _, err := c.GetVacation(ctx); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("bad login: %v", err)
	}
	_, _, _, before := g.snap()
	_, _ = c.GetVacation(ctx)
	if _, _, _, after := g.snap(); len(after) != len(before) {
		t.Fatal("refused login probed again at once")
	}
	// OAuth mailbox (no password) and Gmail: never tried.
	d := sieveAdapter(t, provider.SecurityTLS, "", time.Now())
	if _, err := d.GetVacation(ctx); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("no password: %v", err)
	}
}
