package imap

import (
	"bufio"
	"net"
	"regexp"
	"strconv"
)

// quoteFilter repairs FETCH responses whose quoted strings contain quotes that
// aren't escaped. iCloud sends display names that way (""Doe, Jane"" for a
// name that has quotes of its own), which RFC 9051 forbids and which makes the
// IMAP library drop the connection. Everything else passes through unchanged.
//
// Inside a message's data (two or more parentheses deep) a string really ends
// only where the grammar lets something follow it: a closing parenthesis, or a
// space and the next value. Any other quote gets its missing backslash.
type quoteFilter struct {
	net.Conn
	br  *bufio.Reader
	out []byte // ready for the caller

	head    []byte // start of the current line, until it's known what it is
	inHead  bool
	fetch   bool // the line is a FETCH response
	depth   int
	quoted  bool
	escaped bool
	tail    []byte // the last bytes outside strings: finds "{123}\r\n"
	literal int64  // bytes of a literal still to pass
}

func newQuoteFilter(c net.Conn) net.Conn {
	return &quoteFilter{Conn: c, br: bufio.NewReaderSize(c, 32<<10), inHead: true}
}

var (
	fetchHead   = regexp.MustCompile(`(?i)^\* [0-9]+ FETCH \($`)
	literalTail = regexp.MustCompile(`\{([0-9]+)\+?\}\r?\n$`)
)

const maxFetchHead = 32

func (f *quoteFilter) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(f.out) == 0 {
		if f.literal > 0 {
			if int64(len(p)) > f.literal {
				p = p[:f.literal]
			}
			n, err := f.br.Read(p)
			f.literal -= int64(n)
			return n, err
		}
		f.out = make([]byte, 0, 4<<10)
		// Block for one byte only, then take what has already arrived.
		for first := true; first || (f.br.Buffered() > 0 && len(f.out) < 4<<10 && f.literal == 0); first = false {
			b, err := f.br.ReadByte()
			if err != nil {
				if first {
					return 0, err
				}
				break
			}
			f.step(b)
		}
	}
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

func (f *quoteFilter) step(b byte) {
	if f.quoted {
		switch {
		case f.escaped:
			f.escaped = false
		case b == '\\':
			f.escaped = true
		case b == '"':
			if f.depth >= 2 && !f.endsString() {
				f.out = append(f.out, '\\')
			} else {
				f.quoted = false
			}
		case b == '\n':
			// Strings never span lines: the response is broken, start over.
			f.quoted = false
			f.newLine()
		}
		f.out = append(f.out, b)
		return
	}
	f.out = append(f.out, b)
	if f.inHead {
		f.head = append(f.head, b)
		switch {
		case b == '(':
			f.inHead, f.fetch = false, fetchHead.Match(f.head)
			if f.fetch {
				f.depth = 1
			}
			return
		case b == '\n':
			f.newLine()
			return
		case len(f.head) > maxFetchHead:
			f.inHead = false
		}
		return
	}
	if !f.fetch {
		if b == '\n' {
			f.newLine()
		}
		return
	}
	switch b {
	case '"':
		f.quoted = true
		f.tail = f.tail[:0]
		return
	case '(':
		f.depth++
	case ')':
		f.depth--
	case '\n':
		if m := literalTail.FindSubmatch(append(f.tail, b)); m != nil {
			// The literal's bytes follow, then the same response goes on.
			f.literal, _ = strconv.ParseInt(string(m[1]), 10, 64)
			f.tail = f.tail[:0]
			return
		}
		f.newLine()
		return
	}
	if len(f.tail) >= 24 {
		f.tail = append(f.tail[:0], f.tail[12:]...)
	}
	f.tail = append(f.tail, b)
}

func (f *quoteFilter) newLine() {
	f.head, f.tail = f.head[:0], f.tail[:0]
	f.inHead, f.fetch, f.depth, f.escaped = true, false, 0, false
}

// endsString reports whether a quote just read ends its string.
func (f *quoteFilter) endsString() bool {
	next, err := f.br.Peek(1)
	if err != nil {
		return true
	}
	switch next[0] {
	case ')', '\r', '\n':
		return true
	case ' ':
	default:
		return false
	}
	if next, err = f.br.Peek(2); err != nil {
		return true
	}
	switch c := next[1]; {
	case c == '"', c == '(', c == ')', c == '{', c >= '0' && c <= '9':
		return true
	case c == 'N', c == 'n':
		// A value NIL, not a word that starts with N.
		next, err = f.br.Peek(5)
		if err != nil {
			return true
		}
		return next[2]|0x20 == 'i' && next[3]|0x20 == 'l' && (next[4] == ' ' || next[4] == ')')
	}
	return false
}
