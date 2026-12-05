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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// gmSide is a minimal second IMAP connection used only to fetch Gmail's
// X-GM-THRID, which go-imap v2 cannot request. It speaks a tiny subset
// (AUTHENTICATE, EXAMINE, UID FETCH) and is dropped on any error.
type gmSide struct {
	mu       sync.Mutex
	conn     net.Conn
	r        *bufio.Reader
	tag      int
	selected string
	uv       uint32
}

const gmCmdTimeout = 30 * time.Second

func (g *gmSide) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.conn != nil {
		_, _ = io.WriteString(g.conn, "Z LOGOUT\r\n")
		_ = g.conn.Close()
		g.conn = nil
	}
}

// gmailThreadIDs returns X-GM-THRID (decimal) by UID; best effort.
func (a *Adapter) gmailThreadIDs(ctx context.Context, folder string, uv uint32, uids []goimap.UID) (map[goimap.UID]string, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	a.mu.Lock()
	g := a.gm
	if g == nil {
		g = &gmSide{}
		a.gm = g
	}
	a.mu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	ids, err := g.fetchThreadIDs(ctx, a, folder, uv, uids)
	if err != nil && g.conn != nil {
		_ = g.conn.Close()
		g.conn = nil
	}
	return ids, err
}

func (g *gmSide) fetchThreadIDs(ctx context.Context, a *Adapter, folder string, uv uint32, uids []goimap.UID) (map[goimap.UID]string, error) {
	if g.conn == nil {
		if err := g.connect(ctx, a); err != nil {
			return nil, err
		}
	}
	stop := context.AfterFunc(ctx, func() { _ = g.conn.Close() })
	defer stop()
	if g.selected != folder {
		lines, err := g.cmd("EXAMINE " + quoteMailbox(folder))
		if err != nil {
			return nil, err
		}
		g.selected, g.uv = folder, 0
		for _, l := range lines {
			if m := reUIDValidity.FindStringSubmatch(l); m != nil {
				v, _ := strconv.ParseUint(m[1], 10, 32)
				g.uv = uint32(v)
			}
		}
	}
	if g.uv != uv {
		return nil, errors.New("imap: X-GM-THRID: UIDVALIDITY mismatch")
	}
	lines, err := g.cmd("UID FETCH " + goimap.UIDSetNum(uids...).String() + " (UID X-GM-THRID)")
	if err != nil {
		return nil, err
	}
	out := map[goimap.UID]string{}
	for _, l := range lines {
		if !strings.Contains(l, " FETCH ") {
			continue
		}
		um := reFetchUID.FindStringSubmatch(l)
		tm := reThrID.FindStringSubmatch(l)
		if um == nil || tm == nil {
			continue
		}
		u, _ := strconv.ParseUint(um[1], 10, 32)
		out[goimap.UID(u)] = tm[1]
	}
	return out, nil
}

var (
	reUIDValidity = regexp.MustCompile(`(?i)\[UIDVALIDITY (\d+)\]`)
	reFetchUID    = regexp.MustCompile(`(?i)\bUID (\d+)`)
	reThrID       = regexp.MustCompile(`(?i)\bX-GM-THRID (\d+)`)
)

func (g *gmSide) connect(ctx context.Context, a *Adapter) error {
	sc := a.cfg.IMAP
	addr, sec := serverAddr(sc, 993, 143)
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	raw, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(dctx, "tcp", addr)
	if err != nil {
		return err
	}
	var conn net.Conn = raw
	switch sec {
	case provider.SecurityTLS:
		tc := tls.Client(raw, tlsConfig(sc))
		if err := tc.HandshakeContext(dctx); err != nil {
			_ = raw.Close()
			return err
		}
		conn = tc
	case provider.SecurityNone:
	default:
		// STARTTLS is not used by Gmail; keep the side channel simple.
		_ = raw.Close()
		return errors.New("imap: X-GM-THRID side channel requires implicit TLS")
	}
	g.conn, g.r, g.tag, g.selected = conn, bufio.NewReader(conn), 0, ""
	_ = conn.SetDeadline(time.Now().Add(gmCmdTimeout))
	greet, err := g.readLine()
	if err != nil {
		_ = conn.Close()
		g.conn = nil
		return err
	}
	if !strings.HasPrefix(greet, "* OK") {
		_ = conn.Close()
		g.conn = nil
		return errors.New("imap: unexpected greeting on side channel")
	}
	var ir string
	creds := a.cfg.Creds
	if creds.OAuth != nil {
		tok, err := restutil.AccessToken(creds.OAuth)
		if err != nil {
			_ = conn.Close()
			g.conn = nil
			return err
		}
		ir = "XOAUTH2 " + base64.StdEncoding.EncodeToString([]byte("user="+a.user+"\x01auth=Bearer "+tok+"\x01\x01"))
	} else {
		ir = "PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00"+a.user+"\x00"+creds.Password))
	}
	if _, err := g.cmd("AUTHENTICATE " + ir); err != nil {
		_ = conn.Close()
		g.conn = nil
		return err
	}
	return nil
}

// cmd sends a tagged command and returns the untagged lines.
func (g *gmSide) cmd(command string) ([]string, error) {
	g.tag++
	tag := "G" + strconv.Itoa(g.tag)
	_ = g.conn.SetDeadline(time.Now().Add(gmCmdTimeout))
	if _, err := io.WriteString(g.conn, tag+" "+command+"\r\n"); err != nil {
		return nil, err
	}
	var lines []string
	for {
		l, err := g.readLine()
		if err != nil {
			return nil, err
		}
		switch {
		case strings.HasPrefix(l, tag+" "):
			rest := strings.TrimPrefix(l, tag+" ")
			if strings.HasPrefix(strings.ToUpper(rest), "OK") {
				return lines, nil
			}
			return nil, fmt.Errorf("imap side channel: %s", strings.TrimSpace(rest))
		case strings.HasPrefix(l, "+"):
			// Continuation (e.g. XOAUTH2 error challenge): answer empty.
			if _, err := io.WriteString(g.conn, "\r\n"); err != nil {
				return nil, err
			}
		default:
			lines = append(lines, l)
		}
	}
}

var reLiteral = regexp.MustCompile(`\{(\d+)\+?\}\r?\n$`)

// readLine reads one response line, inlining literals.
func (g *gmSide) readLine() (string, error) {
	var b strings.Builder
	for {
		l, err := g.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		b.WriteString(l)
		m := reLiteral.FindStringSubmatch(l)
		if m == nil {
			return strings.TrimRight(b.String(), "\r\n"), nil
		}
		n, _ := strconv.Atoi(m[1])
		if n > 1<<20 {
			return "", errors.New("imap side channel: literal too large")
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(g.r, buf); err != nil {
			return "", err
		}
		b.Write(buf)
	}
}

// quoteMailbox encodes a mailbox name as a quoted modified-UTF-7 string.
func quoteMailbox(name string) string {
	if strings.EqualFold(name, "INBOX") {
		return "INBOX"
	}
	enc := encodeUTF7(name)
	enc = strings.ReplaceAll(enc, `\`, `\\`)
	enc = strings.ReplaceAll(enc, `"`, `\"`)
	return `"` + enc + `"`
}

// encodeUTF7 implements RFC 3501 modified UTF-7.
func encodeUTF7(s string) string {
	var b strings.Builder
	var pending []rune
	flush := func() {
		if len(pending) == 0 {
			return
		}
		u := utf16.Encode(pending)
		buf := make([]byte, 0, len(u)*2)
		for _, c := range u {
			buf = append(buf, byte(c>>8), byte(c))
		}
		enc := base64.RawStdEncoding.EncodeToString(buf)
		b.WriteByte('&')
		b.WriteString(strings.ReplaceAll(enc, "/", ","))
		b.WriteByte('-')
		pending = pending[:0]
	}
	for _, r := range s {
		if r >= 0x20 && r <= 0x7e {
			flush()
			if r == '&' {
				b.WriteString("&-")
			} else {
				b.WriteRune(r)
			}
			continue
		}
		pending = append(pending, r)
	}
	flush()
	return b.String()
}
