// Package tnef decodes TNEF (winmail.dat, application/ms-tnef), the format
// Outlook wraps attachments and rich text in when it mails a recipient it
// believes runs Outlook too: the attached files, and the message body (plain
// text, HTML, or compressed RTF converted to text or its encapsulated HTML).
//
// The decoder checks every length against the data: hostile input yields an
// error or a partial result, never a panic or a large allocation.
package tnef

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

// Attachment is a file inside the TNEF stream.
type Attachment struct {
	Name      string // long file name when present, else the 8.3 one
	MimeType  string // as Outlook recorded it, may be ""
	ContentID string
	Data      []byte
}

// Data is the decoded content.
type Data struct {
	Attachments []Attachment
	Text        string // plain text body
	HTML        string // HTML body (PR_HTML or HTML encapsulated in RTF)
	RTFText     string // the RTF body converted to text
}

// ErrNotTNEF is returned for data without the TNEF signature.
var ErrNotTNEF = errors.New("tnef: not a TNEF stream")

const (
	signature = 0x223E9F78

	lvlMessage    = 1
	lvlAttachment = 2

	attBody           = 0x800C
	attAttachData     = 0x800F
	attAttachTitle    = 0x8010
	attAttachRendData = 0x9002
	attMAPIProps      = 0x9003
	attAttachment     = 0x9005
	attOEMCodepage    = 0x9007

	prBody            = 0x1000
	prRTFCompressed   = 0x1009
	prHTML            = 0x1013
	prAttachDataBin   = 0x3701
	prAttachFilename  = 0x3704
	prAttachLongName  = 0x3707
	prAttachMimeTag   = 0x370E
	prAttachContentID = 0x3712
	prDisplayName     = 0x3001

	maxAttachments = 500
)

// Decode parses a TNEF stream.
func Decode(b []byte) (*Data, error) {
	if len(b) < 6 || binary.LittleEndian.Uint32(b) != signature {
		return nil, ErrNotTNEF
	}
	out := &Data{}
	var att *Attachment
	codepage := charmap.Windows1252
	var rtf []byte
	off := 6
	for off+9 <= len(b) {
		level := b[off]
		id := binary.LittleEndian.Uint32(b[off+1:])
		n := int(binary.LittleEndian.Uint32(b[off+5:]))
		off += 9
		if n < 0 || n > len(b)-off {
			break // truncated
		}
		data := b[off : off+n]
		off += n + 2 // data and checksum
		name := id & 0xFFFF
		switch {
		case name == attAttachRendData:
			if len(out.Attachments) >= maxAttachments {
				return out, nil
			}
			out.Attachments = append(out.Attachments, Attachment{})
			att = &out.Attachments[len(out.Attachments)-1]
		case level == lvlAttachment && att != nil && name == attAttachTitle:
			if att.Name == "" {
				att.Name = cString(data, codepage)
			}
		case level == lvlAttachment && att != nil && name == attAttachData:
			att.Data = data
		case level == lvlAttachment && att != nil && name == attAttachment:
			for _, p := range props(data) {
				switch p.id {
				case prAttachLongName:
					if s := p.str(codepage); s != "" {
						att.Name = s
					}
				case prAttachFilename, prDisplayName:
					if s := p.str(codepage); s != "" && att.Name == "" {
						att.Name = s
					}
				case prAttachMimeTag:
					att.MimeType = strings.ToLower(p.str(codepage))
				case prAttachContentID:
					att.ContentID = p.str(codepage)
				case prAttachDataBin:
					if p.typ == ptBinary && att.Data == nil {
						att.Data = p.val
					}
				}
			}
		case level == lvlMessage && name == attOEMCodepage && len(data) >= 4:
			if cp := codepageFor(binary.LittleEndian.Uint32(data)); cp != nil {
				codepage = cp
			}
		case level == lvlMessage && name == attBody:
			if out.Text == "" {
				out.Text = cString(data, codepage)
			}
		case level == lvlMessage && name == attMAPIProps:
			for _, p := range props(data) {
				switch p.id {
				case prBody:
					if s := p.str(codepage); s != "" {
						out.Text = s
					}
				case prHTML:
					if p.typ == ptBinary || p.typ == ptString8 || p.typ == ptUnicode {
						out.HTML = p.str(codepage)
					}
				case prRTFCompressed:
					rtf = p.val
				}
			}
		}
	}
	if len(rtf) > 0 {
		if raw, err := decompressRTF(rtf); err == nil {
			html, text := rtfContent(raw)
			if out.HTML == "" {
				out.HTML = html
			}
			out.RTFText = text
		}
	}
	// Attachments without data (embedded messages, OLE objects) are left out.
	kept := out.Attachments[:0]
	for _, a := range out.Attachments {
		if a.Data != nil {
			kept = append(kept, a)
		}
	}
	out.Attachments = kept
	return out, nil
}

func cString(b []byte, cp *charmap.Charmap) string {
	if i := indexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return decode8(b, cp)
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func decode8(b []byte, cp *charmap.Charmap) string {
	if s, err := cp.NewDecoder().Bytes(b); err == nil {
		return strings.TrimSpace(string(s))
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), "�"))
}

func codepageFor(cp uint32) *charmap.Charmap {
	switch cp {
	case 1250:
		return charmap.Windows1250
	case 1251:
		return charmap.Windows1251
	case 1252:
		return charmap.Windows1252
	case 1253:
		return charmap.Windows1253
	case 1254:
		return charmap.Windows1254
	case 1257:
		return charmap.Windows1257
	case 28591:
		return charmap.ISO8859_1
	case 28592:
		return charmap.ISO8859_2
	case 28605:
		return charmap.ISO8859_15
	}
	return nil
}

// ── MAPI properties ──────────────────────────────────────────────────────────

const (
	ptShort    = 0x0002
	ptLong     = 0x0003
	ptFloat    = 0x0004
	ptDouble   = 0x0005
	ptCurrency = 0x0006
	ptAppTime  = 0x0007
	ptError    = 0x000A
	ptBoolean  = 0x000B
	ptObject   = 0x000D
	ptI8       = 0x0014
	ptString8  = 0x001E
	ptUnicode  = 0x001F
	ptSysTime  = 0x0040
	ptCLSID    = 0x0048
	ptBinary   = 0x0102
	mvFlag     = 0x1000
	maxProps   = 4096
	maxValues  = 4096
)

type prop struct {
	typ uint16
	id  uint16
	val []byte // the first value
}

func (p prop) str(cp *charmap.Charmap) string {
	switch p.typ {
	case ptUnicode:
		return utf16String(p.val)
	default:
		return cString(p.val, cp)
	}
}

func utf16String(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return strings.TrimSpace(string(utf16.Decode(u)))
}

func fixedSize(t uint16) int {
	switch t {
	case ptShort, ptLong, ptFloat, ptError, ptBoolean:
		return 4
	case ptDouble, ptCurrency, ptAppTime, ptI8, ptSysTime:
		return 8
	case ptCLSID:
		return 16
	}
	return -1
}

func pad4(n int) int { return (n + 3) &^ 3 }

// props parses a MAPI property list (MS-OXTNEF 2.1.3.4), stopping at the
// first thing that does not fit.
func props(b []byte) []prop {
	if len(b) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(b))
	off := 4
	var out []prop
	for i := 0; i < count && i < maxProps; i++ {
		if off+4 > len(b) {
			break
		}
		typ := binary.LittleEndian.Uint16(b[off:])
		id := binary.LittleEndian.Uint16(b[off+2:])
		off += 4
		if id >= 0x8000 { // named property: GUID, kind, id or name
			if off+20 > len(b) {
				break
			}
			kind := binary.LittleEndian.Uint32(b[off+16:])
			off += 20
			if kind == 0 {
				off += 4
			} else {
				if off+4 > len(b) {
					break
				}
				n := int(binary.LittleEndian.Uint32(b[off:]))
				off += 4
				if n < 0 || n > len(b)-off {
					break
				}
				off += pad4(n)
			}
			if off > len(b) {
				break
			}
		}
		base := typ &^ mvFlag
		multi := typ&mvFlag != 0
		size := fixedSize(base)
		values := 1
		if multi || size < 0 {
			if off+4 > len(b) {
				break
			}
			values = int(binary.LittleEndian.Uint32(b[off:]))
			off += 4
			if values < 0 || values > maxValues {
				break
			}
		}
		var first []byte
		ok := true
		for v := 0; v < values; v++ {
			n := size
			if size < 0 {
				if base != ptString8 && base != ptUnicode && base != ptBinary && base != ptObject {
					ok = false
					break
				}
				if off+4 > len(b) {
					ok = false
					break
				}
				n = int(binary.LittleEndian.Uint32(b[off:]))
				off += 4
			}
			if n < 0 || n > len(b)-off {
				ok = false
				break
			}
			if v == 0 {
				first = b[off : off+n]
			}
			if size < 0 {
				off += pad4(n)
			} else {
				off += n
			}
			if off > len(b) {
				off = len(b)
			}
		}
		if !ok {
			break
		}
		out = append(out, prop{typ: base, id: id, val: first})
	}
	return out
}
