package smimesign

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/asn1"
	"errors"
	"hash"
	"math/big"
	"unicode/utf16"
)

// Certificate files written by Java software (Bouncy Castle; Actalis hands
// these out) are BER: indefinite lengths and strings cut into pieces. The
// PKCS#12 decoder reads only DER. berToDER rewrites such a file. Its checksum
// covers the encoding, so it is checked against the original bytes first and
// then made again for the rewritten ones.

var errBER = errors.New("smimesign: not a BER certificate file")

const (
	tagOctets         = 0x04
	tagOID            = 0x06
	tagOctetPieces    = 0x24
	tagSequence       = 0x30
	tagContext0       = 0x80 // [0], a plain value
	tagContext0Nested = 0xa0 // [0], holding others

	maxBERDepth      = 32
	maxMACIterations = 10_000_000
)

type berNode struct {
	tag        byte
	kids       []berNode // constructed
	val        []byte    // primitive
	indefinite bool      // this node or one inside it has an indefinite length
}

func (n berNode) nested() bool { return n.tag&0x20 != 0 }

// parseBER reads one value and returns what follows it.
func parseBER(b []byte, depth int) (berNode, []byte, error) {
	if depth > maxBERDepth || len(b) < 2 || b[0]&0x1f == 0x1f {
		return berNode{}, nil, errBER
	}
	n := berNode{tag: b[0]}
	l := int(b[1])
	b = b[2:]
	if l == 0x80 {
		if !n.nested() {
			return berNode{}, nil, errBER
		}
		n.indefinite = true
		for !bytes.HasPrefix(b, []byte{0, 0}) {
			k, rest, err := parseBER(b, depth+1)
			if err != nil {
				return berNode{}, nil, err
			}
			n.kids, b = append(n.kids, k), rest
		}
		return n, b[2:], nil
	}
	if l > 0x80 {
		c := l - 0x80
		if c > 4 || c > len(b) {
			return berNode{}, nil, errBER
		}
		l = 0
		for _, x := range b[:c] {
			l = l<<8 | int(x)
		}
		b = b[c:]
	}
	if l < 0 || l > len(b) {
		return berNode{}, nil, errBER
	}
	body, rest := b[:l], b[l:]
	if !n.nested() {
		n.val = body
		return n, rest, nil
	}
	for len(body) > 0 {
		k, r, err := parseBER(body, depth+1)
		if err != nil {
			return berNode{}, nil, err
		}
		n.kids, body = append(n.kids, k), r
		n.indefinite = n.indefinite || k.indefinite
	}
	return n, rest, nil
}

func parseWholeBER(b []byte) (berNode, error) {
	n, rest, err := parseBER(b, 0)
	if err == nil && len(rest) > 0 {
		err = errBER
	}
	return n, err
}

// octets joins a string that may come in pieces.
func (n berNode) octets() ([]byte, bool) {
	if !n.nested() {
		return n.val, n.tag == tagOctets
	}
	return joinOctets(n.kids)
}

func joinOctets(kids []berNode) ([]byte, bool) {
	var out []byte
	for _, k := range kids {
		if k.tag != tagOctets && k.tag != tagOctetPieces {
			return nil, false
		}
		b, ok := k.octets()
		if !ok {
			return nil, false
		}
		out = append(out, b...)
	}
	return out, true
}

func (n berNode) der() []byte {
	switch {
	case !n.nested():
		return tlv(n.tag, n.val)
	case n.tag == tagOctetPieces:
		if b, ok := n.octets(); ok {
			return tlv(tagOctets, b)
		}
	}
	var out []byte
	for i, k := range n.kids {
		// EncryptedContentInfo {type, algorithm, [0] IMPLICIT OCTET STRING}, in pieces.
		if n.tag == tagSequence && i == 2 && len(n.kids) == 3 && n.kids[0].tag == tagOID && k.tag == tagContext0Nested {
			if b, ok := joinOctets(k.kids); ok {
				out = append(out, tlv(tagContext0, b)...)
				continue
			}
		}
		out = append(out, k.der()...)
	}
	return tlv(n.tag, out)
}

func tlv(tag byte, body []byte) []byte {
	out := []byte{tag}
	if l := len(body); l < 0x80 {
		out = append(out, byte(l))
	} else {
		lb := big.NewInt(int64(l)).Bytes()
		out = append(append(out, 0x80|byte(len(lb))), lb...)
	}
	return append(out, body...)
}

// berToDER rewrites a BER .p12 file. ErrPassword when the password doesn't
// fit, errBER when it isn't such a file.
func berToDER(data []byte, password string) ([]byte, error) {
	root, err := parseWholeBER(data)
	if err != nil || root.tag != tagSequence || len(root.kids) != 3 {
		return nil, errBER
	}
	// PFX {version, authSafe {type, [0] {OCTET STRING}}, macData}
	safe := root.kids[1]
	if len(safe.kids) != 2 || len(safe.kids[1].kids) != 1 {
		return nil, errBER
	}
	content, ok := safe.kids[1].kids[0].octets()
	if !ok {
		return nil, errBER
	}
	inner, err := parseWholeBER(content)
	if err != nil || !root.indefinite && !inner.indefinite {
		return nil, errBER
	}
	for _, info := range inner.kids {
		// ContentInfo {type data, [0] {OCTET STRING}}: the string holds BER of its own.
		if len(info.kids) != 2 || len(info.kids[1].kids) != 1 {
			continue
		}
		if b, ok := info.kids[1].kids[0].octets(); ok {
			if bags, err := parseWholeBER(b); err == nil && bags.indefinite {
				info.kids[1].kids[0] = berNode{tag: tagOctets, val: bags.der()}
			}
		}
	}

	var mac struct {
		Mac struct {
			Algorithm struct {
				OID    asn1.ObjectIdentifier
				Params asn1.RawValue `asn1:"optional"`
			}
			Digest []byte
		}
		Salt       []byte
		Iterations int `asn1:"optional,default:1"`
	}
	if rest, err := asn1.Unmarshal(root.kids[2].der(), &mac); err != nil || len(rest) > 0 {
		return nil, errBER
	}
	newHash := macHash(mac.Mac.Algorithm.OID)
	if newHash == nil || mac.Iterations < 1 || mac.Iterations > maxMACIterations {
		return nil, errBER
	}
	key := pkcs12Key(newHash, bmpPassword(password), mac.Salt, mac.Iterations)
	sum := func(b []byte) []byte {
		h := hmac.New(newHash, key)
		h.Write(b)
		return h.Sum(nil)
	}
	if !hmac.Equal(sum(content), mac.Mac.Digest) {
		return nil, ErrPassword
	}
	innerDER := inner.der()
	mac.Mac.Digest = sum(innerDER)
	macDER, err := asn1.Marshal(mac)
	if err != nil {
		return nil, errBER
	}
	safeDER := append(safe.kids[0].der(), tlv(tagContext0Nested, tlv(tagOctets, innerDER))...)
	out := append(root.kids[0].der(), tlv(tagSequence, safeDER)...)
	return tlv(tagSequence, append(out, macDER...)), nil
}

func macHash(oid asn1.ObjectIdentifier) func() hash.Hash {
	switch oid.String() {
	case "1.3.14.3.2.26":
		return sha1.New
	case "2.16.840.1.101.3.4.2.1":
		return sha256.New
	case "2.16.840.1.101.3.4.2.3":
		return sha512.New
	}
	return nil
}

// bmpPassword is the password as PKCS#12 wants it: UTF-16, big endian, with a
// final zero.
func bmpPassword(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u>>8), byte(u))
	}
	return append(out, 0, 0)
}

// pkcs12Key derives the checksum key (RFC 7292, appendix B.2 with ID 3). The
// key is one hash long, so the steps for longer output aren't needed.
func pkcs12Key(newHash func() hash.Hash, password, salt []byte, iterations int) []byte {
	h := newHash()
	v := h.BlockSize()
	fill := func(b []byte) []byte {
		if len(b) == 0 {
			return nil
		}
		n := (len(b) + v - 1) / v * v
		return bytes.Repeat(b, n/len(b)+1)[:n]
	}
	h.Write(bytes.Repeat([]byte{3}, v))
	h.Write(fill(salt))
	h.Write(fill(password))
	key := h.Sum(nil)
	for range iterations - 1 {
		h.Reset()
		h.Write(key)
		key = h.Sum(key[:0])
	}
	return key
}
