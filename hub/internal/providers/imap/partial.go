package imap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/textproto"
	"strconv"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// Text first, attachments on demand (data-path.md D-010).
//
// FetchText asks for the message's structure and size. A large message is
// then fetched without the bodies of its large attachment parts: the
// message header, every part's MIME header and the bodies of the parts that
// are kept, put back together with the message's own boundaries. The result
// is a well-formed message with the same MIME tree, so it parses exactly
// like the original, only the omitted parts are empty. FetchPart downloads
// one of them later.
//
// Anything unusual is fetched whole, as before: small messages (one round
// trip is cheaper), a single-part message, signed or encrypted mail (the
// exact bytes matter), a structure without boundaries, very many parts.

const (
	// partialMinSize: messages up to this size are fetched whole.
	partialMinSize = 256 << 10
	// omitMinSize: only parts larger than this are left out.
	omitMinSize = 32 << 10
	// partialMaxNodes bounds the sections asked for in one FETCH.
	partialMaxNodes = 200
)

var _ provider.PartialFetcher = (*Adapter)(nil)

var errWhole = errors.New("imap: fetch the whole message")

// FetchText implements provider.PartialFetcher.
func (a *Adapter) FetchText(ctx context.Context, ref provider.MessageRef) ([]byte, []provider.OmittedPart, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	uv, uid, err := parseRemoteID(ref.RemoteID)
	if err != nil {
		return nil, nil, &provider.PermanentError{Err: err}
	}
	var raw []byte
	var omitted []provider.OmittedPart
	err = a.do(ctx, func(c *imapclient.Client) error {
		if err := a.selectRef(c, ref, uv); err != nil {
			return err
		}
		buf, err := fetchOne(c, uid, &goimap.FetchOptions{UID: true, RFC822Size: true,
			BodyStructure: &goimap.FetchItemBodyStructure{Extended: true}})
		if err != nil {
			return err
		}
		plan, perr := planPartial(buf.BodyStructure, buf.RFC822Size)
		if perr == nil {
			raw, omitted, perr = fetchPlanned(c, uid, plan)
		}
		if perr == nil {
			return nil
		}
		if !errors.Is(perr, errWhole) {
			return perr
		}
		raw, omitted = nil, nil
		sec := &goimap.FetchItemBodySection{Peek: true}
		whole, err := fetchOne(c, uid, &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{sec}})
		if err != nil {
			return err
		}
		if raw = whole.FindBodySection(sec); raw == nil {
			return &provider.PermanentError{Err: errGone}
		}
		return nil
	})
	return raw, omitted, err
}

// FetchPart implements provider.PartialFetcher.
func (a *Adapter) FetchPart(ctx context.Context, ref provider.MessageRef, section string) ([]byte, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	uv, uid, err := parseRemoteID(ref.RemoteID)
	if err != nil {
		return nil, &provider.PermanentError{Err: err}
	}
	path, err := parseSection(section)
	if err != nil {
		return nil, &provider.PermanentError{Err: err}
	}
	var out []byte
	err = a.do(ctx, func(c *imapclient.Client) error {
		if err := a.selectRef(c, ref, uv); err != nil {
			return err
		}
		hs := &goimap.FetchItemBodySection{Peek: true, Part: path, Specifier: goimap.PartSpecifierMIME}
		bs := &goimap.FetchItemBodySection{Peek: true, Part: path}
		buf, err := fetchOne(c, uid, &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{hs, bs}})
		if err != nil {
			return err
		}
		body, mh := buf.FindBodySection(bs), buf.FindBodySection(hs)
		if body == nil || len(body) == 0 && len(mh) == 0 {
			return &provider.PermanentError{Err: errors.New("imap: no such part " + section)}
		}
		h, _ := readHeader(mh)
		out = decodeTransfer(h.Get("Content-Transfer-Encoding"), body)
		return nil
	})
	return out, err
}

// selectRef selects the message's folder and checks that its identity still
// holds.
func (a *Adapter) selectRef(c *imapclient.Client, ref provider.MessageRef, uv uint32) error {
	sel, err := a.selectFolder(c, ref.FolderRemoteID, true)
	if err != nil {
		return err
	}
	if sel.UIDValidity != uv {
		return &provider.PermanentError{Err: errors.New("imap: UIDVALIDITY changed; message identity is stale")}
	}
	return nil
}

func fetchOne(c *imapclient.Client, uid goimap.UID, opts *goimap.FetchOptions) (*imapclient.FetchMessageBuffer, error) {
	bufs, err := c.Fetch(goimap.UIDSetNum(uid), opts).Collect()
	if err != nil {
		return nil, mapError(err)
	}
	for _, b := range bufs {
		if b.UID == uid {
			return b, nil
		}
	}
	return nil, &provider.PermanentError{Err: errGone}
}

// partNode is one entity of the planned tree.
type partNode struct {
	path     []int // nil for the root
	index    int   // depth-first, root = 0 (mailmime.Part.Index)
	multi    bool
	children []*partNode
	omit     bool
	size     int64 // decoded estimate (omitted parts)
}

// planPartial decides whether a partial fetch is worth it and which parts it
// leaves out. errWhole means "fetch everything".
func planPartial(bs goimap.BodyStructure, size int64) (*partNode, error) {
	root, ok := bs.(*goimap.BodyStructureMultiPart)
	if !ok || size <= partialMinSize {
		return nil, errWhole
	}
	next, anyOmit := 0, false
	var build func(b goimap.BodyStructure, path []int) (*partNode, error)
	build = func(b goimap.BodyStructure, path []int) (*partNode, error) {
		n := &partNode{path: path, index: next}
		next++
		if next > partialMaxNodes {
			return nil, errWhole
		}
		switch p := b.(type) {
		case *goimap.BodyStructureMultiPart:
			switch strings.ToLower(p.Subtype) {
			case "signed", "encrypted":
				return nil, errWhole
			}
			if len(p.Children) == 0 {
				return nil, errWhole
			}
			n.multi = true
			for i, ch := range p.Children {
				cp := append(append([]int(nil), path...), i+1)
				c, err := build(ch, cp)
				if err != nil {
					return nil, err
				}
				n.children = append(n.children, c)
			}
		case *goimap.BodyStructureSinglePart:
			mt := p.MediaType()
			if mt == "application/pkcs7-mime" || mt == "application/x-pkcs7-mime" || mt == "application/pgp-encrypted" {
				return nil, errWhole
			}
			disp := ""
			if d := p.Disposition(); d != nil {
				disp = strings.ToLower(d.Value)
			}
			isText := strings.HasPrefix(mt, "text/")
			if int64(p.Size) > omitMinSize && (!isText || disp == "attachment") && mt != "text/calendar" {
				n.omit, anyOmit = true, true
				n.size = decodedSize(p.Encoding, int64(p.Size))
			}
		default:
			return nil, errWhole
		}
		return n, nil
	}
	n, err := build(root, nil)
	if err != nil {
		return nil, err
	}
	if !anyOmit {
		return nil, errWhole
	}
	return n, nil
}

// fetchPlanned downloads the headers and kept bodies of plan in one FETCH and
// puts the message back together.
func fetchPlanned(c *imapclient.Client, uid goimap.UID, plan *partNode) ([]byte, []provider.OmittedPart, error) {
	type secs struct{ hdr, body *goimap.FetchItemBodySection }
	want := map[*partNode]secs{}
	var list []*goimap.FetchItemBodySection
	var walk func(n *partNode)
	walk = func(n *partNode) {
		var s secs
		if n.path == nil {
			s.hdr = &goimap.FetchItemBodySection{Peek: true, Specifier: goimap.PartSpecifierHeader}
		} else {
			s.hdr = &goimap.FetchItemBodySection{Peek: true, Part: n.path, Specifier: goimap.PartSpecifierMIME}
		}
		list = append(list, s.hdr)
		if !n.multi && !n.omit {
			s.body = &goimap.FetchItemBodySection{Peek: true, Part: n.path}
			list = append(list, s.body)
		}
		want[n] = s
		for _, ch := range n.children {
			walk(ch)
		}
	}
	walk(plan)
	buf, err := fetchOne(c, uid, &goimap.FetchOptions{UID: true, BodySection: list})
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	var omitted []provider.OmittedPart
	var write func(n *partNode) error
	write = func(n *partNode) error {
		s := want[n]
		hdr := buf.FindBodySection(s.hdr)
		if hdr == nil {
			return errWhole
		}
		out.Write(hdr)
		if !bytes.HasSuffix(hdr, []byte("\r\n\r\n")) && !bytes.HasSuffix(hdr, []byte("\n\n")) {
			out.WriteString("\r\n")
		}
		switch {
		case n.multi:
			h, err := readHeader(hdr)
			if err != nil {
				return errWhole
			}
			_, params, err := mime.ParseMediaType(h.Get("Content-Type"))
			b := params["boundary"]
			if err != nil || b == "" {
				return errWhole
			}
			for _, ch := range n.children {
				out.WriteString("\r\n--" + b + "\r\n")
				if err := write(ch); err != nil {
					return err
				}
			}
			out.WriteString("\r\n--" + b + "--\r\n")
		case n.omit:
			omitted = append(omitted, provider.OmittedPart{Index: n.index, Section: sectionString(n.path), Size: n.size})
		default:
			body := buf.FindBodySection(s.body)
			if body == nil {
				return errWhole
			}
			out.Write(body)
		}
		return nil
	}
	if err := write(plan); err != nil {
		return nil, nil, err
	}
	return out.Bytes(), omitted, nil
}

func sectionString(path []int) string {
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ".")
}

func parseSection(s string) ([]int, error) {
	if s == "" {
		return nil, errors.New("imap: empty section")
	}
	var out []int
	for _, f := range strings.Split(s, ".") {
		n, err := strconv.Atoi(f)
		if err != nil || n <= 0 {
			return nil, errors.New("imap: bad section " + strconv.Quote(s))
		}
		out = append(out, n)
	}
	return out, nil
}

func readHeader(b []byte) (textproto.MIMEHeader, error) {
	if len(b) == 0 {
		return textproto.MIMEHeader{}, nil
	}
	if !bytes.HasSuffix(b, []byte("\n\n")) && !bytes.HasSuffix(b, []byte("\r\n\r\n")) {
		b = append(append([]byte(nil), b...), "\r\n\r\n"...)
	}
	return textproto.NewReader(bufio.NewReader(bytes.NewReader(b))).ReadMIMEHeader()
}

// decodedSize estimates a part's size after transfer decoding.
func decodedSize(enc string, n int64) int64 {
	if strings.EqualFold(strings.TrimSpace(enc), "base64") {
		return n * 57 / 78 // 76 characters and CRLF per 57 bytes
	}
	return n
}

// decodeTransfer undoes a Content-Transfer-Encoding, tolerating sloppy input.
func decodeTransfer(enc string, body []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, body)
		clean = bytes.TrimRight(clean, "=")
		out, err := base64.RawStdEncoding.DecodeString(string(clean))
		if err != nil {
			return body
		}
		return out
	case "quoted-printable":
		out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
		if err != nil && len(out) == 0 {
			return body
		}
		return out
	}
	return body
}
