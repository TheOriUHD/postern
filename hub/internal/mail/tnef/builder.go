package tnef

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
)

// Builder writes a small TNEF stream: for tests, here and in the packages
// that expand winmail.dat.
type Builder struct{ buf bytes.Buffer }

// NewBuilder starts a stream.
func NewBuilder() *Builder {
	b := &Builder{}
	binary.Write(&b.buf, binary.LittleEndian, uint32(signature))
	binary.Write(&b.buf, binary.LittleEndian, uint16(0x0001))
	return b
}

func (b *Builder) attr(level byte, id uint32, data []byte) {
	b.buf.WriteByte(level)
	binary.Write(&b.buf, binary.LittleEndian, id)
	binary.Write(&b.buf, binary.LittleEndian, uint32(len(data)))
	b.buf.Write(data)
	var sum uint16
	for _, c := range data {
		sum += uint16(c)
	}
	binary.Write(&b.buf, binary.LittleEndian, sum)
}

type testProp struct {
	typ, id uint16
	val     []byte
}

func mapi(ps ...testProp) []byte {
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, uint32(len(ps)))
	for _, p := range ps {
		binary.Write(&out, binary.LittleEndian, p.typ)
		binary.Write(&out, binary.LittleEndian, p.id)
		if p.typ == ptLong {
			out.Write(p.val)
			continue
		}
		binary.Write(&out, binary.LittleEndian, uint32(1))
		binary.Write(&out, binary.LittleEndian, uint32(len(p.val)))
		out.Write(p.val)
		out.Write(make([]byte, pad4(len(p.val))-len(p.val)))
	}
	return out.Bytes()
}

func unicode(s string) []byte {
	var out bytes.Buffer
	for _, u := range utf16.Encode([]rune(s)) {
		binary.Write(&out, binary.LittleEndian, u)
	}
	out.Write([]byte{0, 0})
	return out.Bytes()
}

// File adds an attachment with an 8.3 title and a long name.
func (b *Builder) File(short, long, mime string, data []byte) *Builder {
	b.attr(lvlAttachment, attAttachRendData|0x00060000, make([]byte, 14))
	b.attr(lvlAttachment, attAttachTitle|0x00010000, append([]byte(short), 0))
	b.attr(lvlAttachment, attAttachData|0x00060000, data)
	b.attr(lvlAttachment, attAttachment|0x00060000, mapi(
		testProp{ptUnicode, prAttachLongName, unicode(long)},
		testProp{ptString8, prAttachMimeTag, append([]byte(mime), 0)},
		testProp{ptLong, 0x0E21, []byte{1, 0, 0, 0}},
	))
	return b
}

// RTF adds an uncompressed ("MELA") RTF body.
func (b *Builder) RTF(rtf string) *Builder {
	var v bytes.Buffer
	binary.Write(&v, binary.LittleEndian, uint32(len(rtf)+12))
	binary.Write(&v, binary.LittleEndian, uint32(len(rtf)))
	binary.Write(&v, binary.LittleEndian, uint32(uncompressed))
	binary.Write(&v, binary.LittleEndian, uint32(0))
	v.WriteString(rtf)
	b.attr(lvlMessage, attMAPIProps|0x00060000, mapi(testProp{ptBinary, prRTFCompressed, v.Bytes()}))
	return b
}

// Bytes returns the stream.
func (b *Builder) Bytes() []byte { return b.buf.Bytes() }
