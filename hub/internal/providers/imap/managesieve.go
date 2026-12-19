package imap

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/provider"
)

// A small ManageSieve client (RFC 5804): enough to read and replace the
// user's Sieve scripts for the out-of-office responder and the read-only
// server filters list (managesieve_vacation.go).
//
// It connects to port 4190 on the IMAP host, upgrades with STARTTLS (a
// mailbox whose IMAP is not plaintext never sends its password in the clear
// here either) and logs in with AUTHENTICATE PLAIN and the mailbox's IMAP
// credentials, so it only works for password mailboxes. Whether a host has
// ManageSieve is probed with a short timeout and remembered (sieveProbes).

const (
	sievePort        = 4190
	sieveDialTimeout = 5 * time.Second
	sieveOpTimeout   = 30 * time.Second
	sieveMaxLiteral  = 1 << 20 // scripts are small; servers cap them far lower
	sieveNoTTL       = 6 * time.Hour
	sieveYesTTL      = 24 * time.Hour
	sieveAuthFailTTL = 30 * time.Minute
)

// sieveAddr is where ManageSieve is tried (tests point it at a fake).
var sieveAddr = func(imapHost string) string { return net.JoinHostPort(imapHost, strconv.Itoa(sievePort)) }

// errNoSieve wraps provider.ErrNotSupported with the reason.
type errNoSieve struct{ why string }

func (e *errNoSieve) Error() string { return "managesieve: " + e.why }
func (e *errNoSieve) Unwrap() error { return provider.ErrNotSupported }

// sieveProbe remembers what a host told us.
type sieveProbe struct {
	ok  bool
	why string
	at  time.Time
	ttl time.Duration
}

var (
	sieveProbeMu sync.Mutex
	sieveProbes  = map[string]sieveProbe{} // addr + "\x00" + user
)

func probeKey(addr, user string) string { return addr + "\x00" + strings.ToLower(user) }

func knownNoSieve(key string, now time.Time) (string, bool) {
	sieveProbeMu.Lock()
	defer sieveProbeMu.Unlock()
	p, ok := sieveProbes[key]
	if !ok || now.Sub(p.at) > p.ttl {
		return "", false
	}
	return p.why, !p.ok
}

func knownSieve(key string, now time.Time) bool {
	sieveProbeMu.Lock()
	defer sieveProbeMu.Unlock()
	p, ok := sieveProbes[key]
	return ok && p.ok && now.Sub(p.at) <= p.ttl
}

func noteSieve(key string, ok bool, why string, ttl time.Duration, now time.Time) {
	sieveProbeMu.Lock()
	sieveProbes[key] = sieveProbe{ok: ok, why: why, at: now, ttl: ttl}
	sieveProbeMu.Unlock()
}

// sieveCaps are the server's capabilities.
type sieveCaps struct {
	Implementation string
	Extensions     map[string]bool // SIEVE: lowercased extension names
	SASL           []string
	StartTLS       bool
	Version        string
	MaxRedirects   int
}

func (c *sieveCaps) has(ext ...string) bool {
	for _, e := range ext {
		if !c.Extensions[e] {
			return false
		}
	}
	return true
}

// sieveConn is one logged-in ManageSieve connection.
type sieveConn struct {
	conn net.Conn
	r    *bufio.Reader
	caps sieveCaps
}

// openSieve connects and logs in. Hosts without ManageSieve (refused,
// silent, no STARTTLS, no PLAIN, login refused) give an error wrapping
// provider.ErrNotSupported and are remembered for a while.
func (a *Adapter) openSieve(ctx context.Context) (*sieveConn, error) {
	if a.cfg.IMAP == nil || a.cfg.IMAP.Host == "" {
		return nil, &errNoSieve{"no IMAP host"}
	}
	if a.gmail {
		return nil, &errNoSieve{"Gmail has no ManageSieve"}
	}
	if a.cfg.Creds.Password == "" {
		return nil, &errNoSieve{"ManageSieve needs the mailbox password"}
	}
	addr := sieveAddr(a.cfg.IMAP.Host)
	key := probeKey(addr, a.user)
	now := a.now()
	if why, no := knownNoSieve(key, now); no {
		return nil, &errNoSieve{why}
	}
	probed := knownSieve(key, now)
	c, err := a.dialSieve(ctx, addr, probed)
	if err != nil {
		var ns *errNoSieve
		if errors.As(err, &ns) {
			ttl := sieveNoTTL
			if strings.Contains(ns.why, "login") {
				ttl = sieveAuthFailTTL
			}
			noteSieve(key, false, ns.why, ttl, now)
		}
		return nil, err
	}
	noteSieve(key, true, "", sieveYesTTL, now)
	return c, nil
}

// dialSieve opens the connection. Until a host has answered once (probed),
// failing to connect or a silent server means "no ManageSieve".
func (a *Adapter) dialSieve(ctx context.Context, addr string, probed bool) (*sieveConn, error) {
	dctx, cancel := context.WithTimeout(ctx, sieveDialTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	if err != nil {
		if probed && ctx.Err() == nil {
			return nil, fmt.Errorf("managesieve: connect: %w", err)
		}
		return nil, &errNoSieve{"no ManageSieve server on " + addr}
	}
	deadline := time.Now().Add(sieveOpTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = raw.SetDeadline(deadline)
	c := &sieveConn{conn: raw, r: bufio.NewReader(raw)}
	ok := false
	defer func() {
		if !ok {
			_ = raw.Close()
		}
	}()
	greetDeadline := time.Now().Add(sieveDialTimeout)
	if greetDeadline.Before(deadline) {
		_ = raw.SetReadDeadline(greetDeadline)
	}
	if err := c.readCaps(); err != nil {
		if probed {
			return nil, err
		}
		return nil, &errNoSieve{"the server on " + addr + " does not speak ManageSieve"}
	}
	_ = raw.SetDeadline(deadline)
	plain := a.cfg.IMAP.Security == provider.SecurityNone
	if !plain {
		if !c.caps.StartTLS {
			return nil, &errNoSieve{"ManageSieve offers no STARTTLS"}
		}
		if _, err := c.command("STARTTLS"); err != nil {
			return nil, err
		}
		tc := tls.Client(raw, &tls.Config{
			ServerName:         a.cfg.IMAP.Host,
			InsecureSkipVerify: a.cfg.IMAP.InsecureSkipVerify, //nolint:gosec // explicit, user-confirmed per mailbox
			MinVersion:         tls.VersionTLS12,
		})
		if err := tc.HandshakeContext(ctx); err != nil {
			return nil, fmt.Errorf("managesieve: TLS: %w", err)
		}
		c.conn, c.r = tc, bufio.NewReader(tc)
		// RFC 5804 §2.2: the server sends its capabilities again.
		if err := c.readCaps(); err != nil {
			return nil, err
		}
	}
	hasPlain := false
	for _, m := range c.caps.SASL {
		if strings.EqualFold(m, "PLAIN") {
			hasPlain = true
		}
	}
	if !hasPlain {
		return nil, &errNoSieve{"ManageSieve offers no PLAIN login"}
	}
	resp := base64.StdEncoding.EncodeToString([]byte("\x00" + a.user + "\x00" + a.cfg.Creds.Password))
	if _, err := c.command(`AUTHENTICATE "PLAIN" ` + sieveQuote(resp)); err != nil {
		var se *sieveError
		if errors.As(err, &se) && se.status == "NO" {
			return nil, &errNoSieve{"ManageSieve refused the login: " + se.msg}
		}
		return nil, err
	}
	ok = true
	return c, nil
}

func (c *sieveConn) Close() error {
	_ = c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.WriteString(c.conn, "LOGOUT\r\n")
	return c.conn.Close()
}

// sieveError is a NO or BYE answer.
type sieveError struct {
	status, code, msg string
}

func (e *sieveError) Error() string {
	s := "managesieve: " + e.status
	if e.code != "" {
		s += " " + e.code
	}
	if e.msg != "" {
		s += ": " + e.msg
	}
	return s
}

type sieveTok struct {
	s    string
	atom bool
}

// readLine reads one response line as tokens (quoted strings and literals
// decoded; a parenthesised response code is one atom).
func (c *sieveConn) readLine() ([]sieveTok, error) {
	var out []sieveTok
	for {
		b, err := c.r.ReadByte()
		if err != nil {
			return nil, err
		}
		switch {
		case b == ' ' || b == '\t':
		case b == '\r':
		case b == '\n':
			return out, nil
		case b == '"':
			var sb strings.Builder
			for {
				b, err := c.r.ReadByte()
				if err != nil {
					return nil, err
				}
				if b == '"' {
					break
				}
				if b == '\\' {
					if b, err = c.r.ReadByte(); err != nil {
						return nil, err
					}
				}
				sb.WriteByte(b)
				if sb.Len() > sieveMaxLiteral {
					return nil, errors.New("managesieve: string too long")
				}
			}
			out = append(out, sieveTok{s: sb.String()})
		case b == '{':
			spec, err := c.r.ReadString('}')
			if err != nil {
				return nil, err
			}
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(spec, "}"), "+"))
			if err != nil || n < 0 || n > sieveMaxLiteral {
				return nil, fmt.Errorf("managesieve: bad literal {%s", spec)
			}
			if line, err := c.r.ReadString('\n'); err != nil || strings.TrimSpace(line) != "" {
				return nil, errors.New("managesieve: bad literal")
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(c.r, buf); err != nil {
				return nil, err
			}
			out = append(out, sieveTok{s: string(buf)})
		case b == '(':
			var sb strings.Builder
			depth, inQ := 1, false
			for depth > 0 {
				b, err := c.r.ReadByte()
				if err != nil {
					return nil, err
				}
				switch {
				case b == '"':
					inQ = !inQ
				case b == '(' && !inQ:
					depth++
				case b == ')' && !inQ:
					depth--
				}
				if depth > 0 {
					sb.WriteByte(b)
				}
			}
			out = append(out, sieveTok{s: sb.String(), atom: true})
		default:
			var sb strings.Builder
			sb.WriteByte(b)
			for {
				p, err := c.r.Peek(1)
				if err != nil || p[0] == ' ' || p[0] == '\r' || p[0] == '\n' {
					break
				}
				_, _ = c.r.ReadByte()
				sb.WriteByte(p[0])
			}
			out = append(out, sieveTok{s: sb.String(), atom: true})
		}
	}
}

// readResponse reads data lines up to the final OK / NO / BYE. NO and BYE
// become *sieveError.
func (c *sieveConn) readResponse() ([][]sieveTok, error) {
	var data [][]sieveTok
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, fmt.Errorf("managesieve: read: %w", err)
		}
		if len(line) == 0 {
			continue
		}
		if line[0].atom {
			switch st := strings.ToUpper(line[0].s); st {
			case "OK", "NO", "BYE":
				if st == "OK" {
					return data, nil
				}
				se := &sieveError{status: st}
				for _, t := range line[1:] {
					if t.atom {
						se.code = t.s
					} else {
						se.msg = t.s
					}
				}
				return data, se
			}
		}
		data = append(data, line)
		if len(data) > 10000 {
			return nil, errors.New("managesieve: response too long")
		}
	}
}

// readCaps reads a capability listing (greeting, after STARTTLS).
func (c *sieveConn) readCaps() error {
	data, err := c.readResponse()
	if err != nil {
		return err
	}
	caps := sieveCaps{Extensions: map[string]bool{}}
	seen := false
	for _, l := range data {
		if len(l) == 0 || l[0].atom {
			continue
		}
		seen = true
		val := ""
		if len(l) > 1 {
			val = l[1].s
		}
		switch strings.ToUpper(l[0].s) {
		case "IMPLEMENTATION":
			caps.Implementation = val
		case "SIEVE":
			for _, e := range strings.Fields(val) {
				caps.Extensions[strings.ToLower(e)] = true
			}
		case "SASL":
			caps.SASL = strings.Fields(val)
		case "STARTTLS":
			caps.StartTLS = true
		case "VERSION":
			caps.Version = val
		case "MAXREDIRECTS":
			caps.MaxRedirects, _ = strconv.Atoi(val)
		}
	}
	if !seen {
		return errors.New("managesieve: no capabilities")
	}
	c.caps = caps
	return nil
}

// command sends one command line and reads its response.
func (c *sieveConn) command(line string) ([][]sieveTok, error) {
	if _, err := io.WriteString(c.conn, line+"\r\n"); err != nil {
		return nil, fmt.Errorf("managesieve: write: %w", err)
	}
	return c.readResponse()
}

// sieveQuote is a ManageSieve quoted string (no CR/LF; use a literal for
// those).
func sieveQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// sieveLiteral is a non-synchronising literal.
func sieveLiteral(s string) string {
	return "{" + strconv.Itoa(len(s)) + "+}\r\n" + s
}

type sieveScript struct {
	Name   string
	Active bool
}

func (c *sieveConn) listScripts() ([]sieveScript, error) {
	data, err := c.command("LISTSCRIPTS")
	if err != nil {
		return nil, err
	}
	var out []sieveScript
	for _, l := range data {
		if len(l) == 0 || l[0].atom {
			continue
		}
		s := sieveScript{Name: l[0].s}
		if len(l) > 1 && l[1].atom && strings.EqualFold(l[1].s, "ACTIVE") {
			s.Active = true
		}
		out = append(out, s)
	}
	return out, nil
}

func (c *sieveConn) getScript(name string) (string, error) {
	data, err := c.command("GETSCRIPT " + sieveQuote(name))
	if err != nil {
		return "", err
	}
	for _, l := range data {
		if len(l) > 0 && !l[0].atom {
			return l[0].s, nil
		}
	}
	return "", errors.New("managesieve: GETSCRIPT returned no script")
}

// putScript stores a script (the server checks it and refuses broken ones
// with NO and its reason).
func (c *sieveConn) putScript(name, body string) error {
	_, err := c.command("PUTSCRIPT " + sieveQuote(name) + " " + sieveLiteral(body))
	return err
}

func (c *sieveConn) setActive(name string) error {
	_, err := c.command("SETACTIVE " + sieveQuote(name))
	return err
}
