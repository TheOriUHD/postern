package attext

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// A small PDF text reader: enough of the file format to find the pages, their
// fonts' ToUnicode maps and content streams, and the text-showing operators.
// Flate is the only stream filter it undoes (it covers nearly all text);
// encrypted files are skipped.

type (
	pdfName string
	pdfOp   string
	pdfRef  struct{ num, gen int }
	pdfDict map[pdfName]any
)

type pdfStream struct {
	dict pdfDict
	raw  []byte
}

type pdfDoc struct {
	objs    map[int]any // object number → value (pdfDict, pdfStream, …)
	inflate int64       // bytes inflated so far
	cmaps   map[pdfRef]*cmap
}

var objRe = regexp.MustCompile(`(\d+)[ \t\r\n\f\x00]+(\d+)[ \t\r\n\f\x00]+obj\b`)

func pdfText(data []byte) string {
	if !bytes.HasPrefix(bytes.TrimLeft(data[:min(len(data), 1024)], " \t\r\n\x00"), []byte("%PDF")) {
		return ""
	}
	if bytes.Contains(data, []byte("/Encrypt")) {
		return ""
	}
	d := &pdfDoc{objs: map[int]any{}, cmaps: map[pdfRef]*cmap{}}
	d.load(data)
	var b strings.Builder
	for _, page := range d.pages() {
		if b.Len() >= MaxText {
			break
		}
		fonts := d.pageFonts(page)
		for _, content := range d.pageContents(page) {
			d.showText(content, fonts, &b)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// load indexes every "n g obj" of the file and the objects inside object
// streams. A later definition wins (incremental updates append).
func (d *pdfDoc) load(data []byte) {
	for _, m := range objRe.FindAllSubmatchIndex(data, -1) {
		num, _ := strconv.Atoi(string(data[m[2]:m[3]]))
		lx := &lexer{b: data, i: m[1]}
		p := parser{lx: lx}
		v := p.value()
		if dict, ok := v.(pdfDict); ok {
			save := lx.i
			if t := lx.next(); t.kind == tkKeyword && t.s == "stream" {
				v = pdfStream{dict: dict, raw: streamBytes(data, lx.i, dict)}
			} else {
				lx.i = save
			}
		}
		d.objs[num] = v
	}
	for _, v := range d.objs {
		s, ok := v.(pdfStream)
		if !ok || s.dict["Type"] != pdfName("ObjStm") {
			continue
		}
		body := d.decode(s)
		n, _ := s.dict["N"].(float64)
		first, _ := s.dict["First"].(float64)
		if body == nil || n <= 0 || n > 1e5 || int(first) > len(body) {
			continue
		}
		hp := parser{lx: &lexer{b: body[:int(first)]}}
		for k := 0; k < int(n); k++ {
			num, ok1 := hp.value().(float64)
			off, ok2 := hp.value().(float64)
			if !ok1 || !ok2 {
				break
			}
			at := int(first) + int(off)
			if at < 0 || at >= len(body) {
				continue
			}
			if _, defined := d.objs[int(num)]; defined {
				continue
			}
			p := parser{lx: &lexer{b: body, i: at}}
			d.objs[int(num)] = p.value()
		}
	}
}

// streamBytes returns the raw data of a stream that starts at i (just past
// the "stream" keyword).
func streamBytes(data []byte, i int, dict pdfDict) []byte {
	if i < len(data) && data[i] == '\r' {
		i++
	}
	if i < len(data) && data[i] == '\n' {
		i++
	}
	if n, ok := dict["Length"].(float64); ok && n >= 0 && i+int(n) <= len(data) {
		end := i + int(n)
		rest := bytes.TrimLeft(data[end:min(len(data), end+32)], " \t\r\n")
		if bytes.HasPrefix(rest, []byte("endstream")) {
			return data[i:end]
		}
	}
	if k := bytes.Index(data[i:], []byte("endstream")); k >= 0 {
		return bytes.TrimRight(data[i:i+k], "\r\n")
	}
	return nil
}

func (d *pdfDoc) resolve(v any) any {
	for depth := 0; depth < 16; depth++ {
		r, ok := v.(pdfRef)
		if !ok {
			return v
		}
		v = d.objs[r.num]
	}
	return nil
}

func (d *pdfDoc) dict(v any) pdfDict {
	switch x := d.resolve(v).(type) {
	case pdfDict:
		return x
	case pdfStream:
		return x.dict
	}
	return nil
}

// decode undoes the stream's filters (Flate only); nil when it can't.
func (d *pdfDoc) decode(s pdfStream) []byte {
	var filters []any
	switch f := d.resolve(s.dict["Filter"]).(type) {
	case nil:
		return s.raw
	case pdfName:
		filters = []any{f}
	case []any:
		filters = f
	}
	out := s.raw
	for _, f := range filters {
		if name, _ := d.resolve(f).(pdfName); name != "FlateDecode" && name != "Fl" {
			return nil
		}
		budget := int64(maxTotalUnpacked) - d.inflate
		if budget <= 0 {
			return nil
		}
		zr, err := zlib.NewReader(bytes.NewReader(out))
		if err != nil {
			return nil
		}
		lim := min(budget, maxUnpacked)
		// A truncated or slightly broken stream still yields what inflated.
		res, _ := io.ReadAll(io.LimitReader(zr, lim))
		zr.Close()
		d.inflate += int64(len(res))
		out = res
	}
	return out
}

// pages returns the page dictionaries in document order (the page tree from
// the catalog), or every /Type /Page object when there is no usable tree.
func (d *pdfDoc) pages() []pdfDict {
	var out []pdfDict
	seen := map[int]bool{}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 32 || len(out) > 5000 {
			return
		}
		if r, ok := v.(pdfRef); ok {
			if seen[r.num] {
				return
			}
			seen[r.num] = true
		}
		n := d.dict(v)
		if n == nil {
			return
		}
		switch n["Type"] {
		case pdfName("Pages"):
			kids, _ := d.resolve(n["Kids"]).([]any)
			for _, k := range kids {
				walk(k, depth+1)
			}
		case pdfName("Page"):
			out = append(out, n)
		}
	}
	for _, v := range d.objs {
		if c := d.dict(v); c != nil && c["Type"] == pdfName("Catalog") {
			walk(c["Pages"], 0)
			break
		}
	}
	if len(out) > 0 {
		return out
	}
	nums := make([]int, 0, len(d.objs))
	for n := range d.objs {
		nums = append(nums, n)
	}
	sortInts(nums)
	for _, n := range nums {
		if p := d.dict(d.objs[n]); p != nil && p["Type"] == pdfName("Page") {
			out = append(out, p)
		}
	}
	return out
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

type pdfFont struct {
	cm      *cmap
	type0   bool // composite font: two-byte codes, unreadable without a cmap
	winAnsi bool
}

// pageFonts maps the page's font resource names to their decoding, with
// resources inherited from parent page-tree nodes.
func (d *pdfDoc) pageFonts(page pdfDict) map[pdfName]*pdfFont {
	n := page
	var res pdfDict
	for depth := 0; n != nil && depth < 32; depth++ {
		if res = d.dict(n["Resources"]); res != nil {
			break
		}
		n = d.dict(n["Parent"])
	}
	out := map[pdfName]*pdfFont{}
	fonts := d.dict(res["Font"])
	for name, ref := range fonts {
		f := d.dict(ref)
		if f == nil {
			continue
		}
		pf := &pdfFont{type0: f["Subtype"] == pdfName("Type0")}
		if enc, ok := d.resolve(f["Encoding"]).(pdfName); ok && enc == "WinAnsiEncoding" {
			pf.winAnsi = true
		}
		if r, ok := f["ToUnicode"].(pdfRef); ok {
			pf.cm = d.cmapAt(r)
		}
		out[name] = pf
	}
	return out
}

func (d *pdfDoc) cmapAt(r pdfRef) *cmap {
	if cm, ok := d.cmaps[r]; ok {
		return cm
	}
	var cm *cmap
	if s, ok := d.resolve(r).(pdfStream); ok {
		if body := d.decode(s); body != nil {
			cm = parseCMap(body)
		}
	}
	d.cmaps[r] = cm
	return cm
}

func (d *pdfDoc) pageContents(page pdfDict) [][]byte {
	var out [][]byte
	add := func(v any) {
		if s, ok := d.resolve(v).(pdfStream); ok {
			if b := d.decode(s); b != nil {
				out = append(out, b)
			}
		}
	}
	switch c := d.resolve(page["Contents"]).(type) {
	case []any:
		// One page's content may be split anywhere, even inside a token.
		var all []byte
		for _, v := range c {
			if s, ok := d.resolve(v).(pdfStream); ok {
				if b := d.decode(s); b != nil {
					all = append(append(all, b...), '\n')
				}
			}
		}
		if all != nil {
			out = append(out, all)
		}
	case pdfStream:
		add(c)
	}
	return out
}

// showText runs the text operators of a content stream.
func (d *pdfDoc) showText(content []byte, fonts map[pdfName]*pdfFont, b *strings.Builder) {
	lx := &lexer{b: content}
	p := parser{lx: lx}
	var ops []any
	var font *pdfFont
	show := func(s []byte) {
		b.WriteString(decodeText(s, font))
	}
	for b.Len() < MaxText {
		t := p.peek()
		if t.kind == tkEOF {
			return
		}
		if t.kind != tkKeyword || t.s == "true" || t.s == "false" || t.s == "null" {
			ops = append(ops, p.value())
			if len(ops) > 64 {
				ops = ops[len(ops)-64:]
			}
			continue
		}
		p.take()
		switch t.s {
		case "Tf":
			if len(ops) >= 2 {
				if name, ok := ops[len(ops)-2].(pdfName); ok {
					font = fonts[name]
				}
			}
		case "Tj":
			if len(ops) >= 1 {
				if s, ok := ops[len(ops)-1].([]byte); ok {
					show(s)
				}
			}
		case "'", `"`:
			b.WriteByte('\n')
			if len(ops) >= 1 {
				if s, ok := ops[len(ops)-1].([]byte); ok {
					show(s)
				}
			}
		case "TJ":
			if len(ops) >= 1 {
				if arr, ok := ops[len(ops)-1].([]any); ok {
					for _, el := range arr {
						switch x := el.(type) {
						case []byte:
							show(x)
						case float64:
							if x < -180 {
								b.WriteByte(' ')
							}
						}
					}
				}
			}
		case "T*":
			b.WriteByte('\n')
		case "Td", "TD":
			if len(ops) >= 1 {
				if ty, ok := ops[len(ops)-1].(float64); ok && ty != 0 {
					b.WriteByte('\n')
					break
				}
			}
			b.WriteByte(' ')
		case "Tm", "ET":
			b.WriteByte(' ')
		case "BI":
			// Inline image: its data is binary, up to "EI".
			if k := bytes.Index(content[lx.i:], []byte("EI")); k >= 0 {
				for k >= 0 {
					end := lx.i + k
					if (end == 0 || isSpace(content[end-1])) && (end+2 >= len(content) || isSpace(content[end+2]) || isDelim(content[end+2])) {
						lx.i = end + 2
						break
					}
					next := bytes.Index(content[end+2:], []byte("EI"))
					if next < 0 {
						lx.i = len(content)
						break
					}
					k = end + 2 + next - lx.i
				}
			} else {
				lx.i = len(content)
			}
			p.buf = nil
		}
		ops = ops[:0]
	}
}

func decodeText(s []byte, f *pdfFont) string {
	if f != nil && f.cm != nil {
		return f.cm.decode(s)
	}
	if f != nil && f.type0 {
		return "" // CIDs without a map say nothing
	}
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 0x20 && c < 0x7f, c >= 0xa0:
			b.WriteRune(rune(c))
		case c >= 0x80 && c < 0xa0 && f != nil && f.winAnsi:
			if r := winAnsi[c-0x80]; r != 0 {
				b.WriteRune(r)
			}
		case c == '\t' || c == '\n' || c == '\r':
			b.WriteByte(' ')
		}
	}
	return b.String()
}

var winAnsi = [32]rune{0x20ac, 0, 0x201a, 0x0192, 0x201e, 0x2026, 0x2020, 0x2021, 0x02c6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017d, 0,
	0, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014, 0x02dc, 0x2122, 0x0161, 0x203a, 0x0153, 0, 0x017e, 0x0178}

// ─── ToUnicode CMaps ───

type cmap struct {
	width int // bytes per code (1 or 2)
	m     map[int]string
}

func parseCMap(body []byte) *cmap {
	cm := &cmap{width: 0, m: map[int]string{}}
	p := parser{lx: &lexer{b: body}}
	var ops []any
	mode := ""
	for len(cm.m) < 1<<17 {
		t := p.peek()
		if t.kind == tkEOF {
			break
		}
		if t.kind == tkKeyword {
			p.take()
			switch t.s {
			case "begincodespacerange", "beginbfchar", "beginbfrange":
				mode = t.s
			case "endcodespacerange", "endbfchar", "endbfrange":
				mode = ""
			}
			ops = ops[:0]
			continue
		}
		ops = append(ops, p.value())
		switch mode {
		case "begincodespacerange":
			if len(ops) == 2 {
				if lo, ok := ops[0].([]byte); ok && len(lo) > cm.width {
					cm.width = len(lo)
				}
				ops = ops[:0]
			}
		case "beginbfchar":
			if len(ops) == 2 {
				src, _ := ops[0].([]byte)
				dst, _ := ops[1].([]byte)
				if len(src) > 0 {
					cm.noteWidth(len(src))
					cm.m[codeOf(src)] = utf16be(dst)
				}
				ops = ops[:0]
			}
		case "beginbfrange":
			if len(ops) == 3 {
				lo, _ := ops[0].([]byte)
				hi, _ := ops[1].([]byte)
				if len(lo) > 0 && len(hi) > 0 {
					cm.noteWidth(len(lo))
					a, z := codeOf(lo), codeOf(hi)
					if z-a <= 0xffff && z >= a {
						switch dst := ops[2].(type) {
						case []byte:
							base := []rune(utf16be(dst))
							for c := a; c <= z && len(base) > 0; c++ {
								r := append([]rune(nil), base...)
								r[len(r)-1] += rune(c - a)
								cm.m[c] = string(r)
							}
						case []any:
							for k, el := range dst {
								if s, ok := el.([]byte); ok && a+k <= z {
									cm.m[a+k] = utf16be(s)
								}
							}
						}
					}
				}
				ops = ops[:0]
			}
		default:
			if len(ops) > 8 {
				ops = ops[:0]
			}
		}
	}
	if cm.width == 0 {
		cm.width = 1
	}
	if cm.width > 2 {
		cm.width = 2
	}
	return cm
}

func (cm *cmap) noteWidth(n int) {
	if n > cm.width && n <= 2 {
		cm.width = n
	}
}

func (cm *cmap) decode(s []byte) string {
	var b strings.Builder
	for i := 0; i+cm.width <= len(s); i += cm.width {
		c := codeOf(s[i : i+cm.width])
		if t, ok := cm.m[c]; ok {
			b.WriteString(t)
		} else if cm.width == 1 && c >= 0x20 && c < 0x7f {
			b.WriteByte(byte(c))
		}
	}
	return b.String()
}

func codeOf(b []byte) int {
	c := 0
	for _, x := range b[:min(len(b), 4)] {
		c = c<<8 | int(x)
	}
	return c
}

func utf16be(b []byte) string {
	if len(b)%2 == 1 {
		b = append([]byte{0}, b...)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(u))
}

// ─── lexer and parser ───

type tokKind int

const (
	tkEOF tokKind = iota
	tkNumber
	tkName
	tkString
	tkKeyword
	tkArrayOpen
	tkArrayClose
	tkDictOpen
	tkDictClose
)

type tok struct {
	kind tokKind
	s    string
	num  float64
	str  []byte
}

type lexer struct {
	b []byte
	i int
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func isDelim(c byte) bool {
	return strings.IndexByte("()<>[]{}/%", c) >= 0
}

func (l *lexer) next() tok {
	for {
		for l.i < len(l.b) {
			c := l.b[l.i]
			if isSpace(c) {
				l.i++
				continue
			}
			if c == '%' {
				for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
					l.i++
				}
				continue
			}
			break
		}
		if l.i >= len(l.b) {
			return tok{kind: tkEOF}
		}
		c := l.b[l.i]
		switch {
		case c == '[':
			l.i++
			return tok{kind: tkArrayOpen}
		case c == ']':
			l.i++
			return tok{kind: tkArrayClose}
		case c == '<' && l.i+1 < len(l.b) && l.b[l.i+1] == '<':
			l.i += 2
			return tok{kind: tkDictOpen}
		case c == '>' && l.i+1 < len(l.b) && l.b[l.i+1] == '>':
			l.i += 2
			return tok{kind: tkDictClose}
		case c == '<':
			return tok{kind: tkString, str: l.hexString()}
		case c == '(':
			return tok{kind: tkString, str: l.literal()}
		case c == '/':
			l.i++
			start := l.i
			for l.i < len(l.b) && !isSpace(l.b[l.i]) && !isDelim(l.b[l.i]) {
				l.i++
			}
			return tok{kind: tkName, s: unescapeName(string(l.b[start:l.i]))}
		case c == '{' || c == '}' || c == ')' || c == '>':
			l.i++
			continue
		}
		break
	}
	c := l.b[l.i]
	start := l.i
	for l.i < len(l.b) && !isSpace(l.b[l.i]) && !isDelim(l.b[l.i]) {
		l.i++
	}
	w := string(l.b[start:l.i])
	if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' {
		if f, err := strconv.ParseFloat(w, 64); err == nil {
			return tok{kind: tkNumber, num: f}
		}
	}
	return tok{kind: tkKeyword, s: w}
}

func unescapeName(s string) string {
	if !strings.Contains(s, "#") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (l *lexer) hexString() []byte {
	l.i++ // <
	var out []byte
	var hi int = -1
	for l.i < len(l.b) && l.b[l.i] != '>' {
		c := l.b[l.i]
		l.i++
		var v int
		switch {
		case c >= '0' && c <= '9':
			v = int(c - '0')
		case c >= 'a' && c <= 'f':
			v = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = int(c-'A') + 10
		default:
			continue
		}
		if hi < 0 {
			hi = v
		} else {
			out = append(out, byte(hi<<4|v))
			hi = -1
		}
	}
	if hi >= 0 {
		out = append(out, byte(hi<<4))
	}
	l.i++ // >
	return out
}

func (l *lexer) literal() []byte {
	l.i++ // (
	depth := 1
	var out []byte
	for l.i < len(l.b) {
		c := l.b[l.i]
		l.i++
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return out
			}
		case '\\':
			if l.i >= len(l.b) {
				return out
			}
			e := l.b[l.i]
			l.i++
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '\r':
				if l.i < len(l.b) && l.b[l.i] == '\n' {
					l.i++
				}
			case '\n':
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && l.i < len(l.b) && l.b[l.i] >= '0' && l.b[l.i] <= '7'; k++ {
						v = v*8 + int(l.b[l.i]-'0')
						l.i++
					}
					out = append(out, byte(v))
				} else {
					out = append(out, e)
				}
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

type parser struct {
	lx  *lexer
	buf []tok
}

func (p *parser) peek() tok {
	if len(p.buf) == 0 {
		p.buf = append(p.buf, p.lx.next())
	}
	return p.buf[0]
}

func (p *parser) take() tok {
	t := p.peek()
	p.buf = p.buf[1:]
	return t
}

func (p *parser) peekN(n int) tok {
	for len(p.buf) <= n {
		p.buf = append(p.buf, p.lx.next())
	}
	return p.buf[n]
}

// value parses one object; references "n g R" become pdfRef.
func (p *parser) value() any {
	return p.valueDepth(0)
}

func (p *parser) valueDepth(depth int) any {
	t := p.take()
	if depth > 64 {
		return nil
	}
	switch t.kind {
	case tkNumber:
		if a := p.peekN(0); a.kind == tkNumber {
			if b := p.peekN(1); b.kind == tkKeyword && b.s == "R" {
				p.take()
				p.take()
				return pdfRef{num: int(t.num), gen: int(a.num)}
			}
		}
		return t.num
	case tkName:
		return pdfName(t.s)
	case tkString:
		return t.str
	case tkArrayOpen:
		var arr []any
		for len(arr) < 1<<16 {
			n := p.peek()
			if n.kind == tkArrayClose {
				p.take()
				break
			}
			if n.kind == tkEOF || n.kind == tkDictClose {
				break
			}
			arr = append(arr, p.valueDepth(depth+1))
		}
		return arr
	case tkDictOpen:
		d := pdfDict{}
		for len(d) < 1<<12 {
			k := p.peek()
			if k.kind == tkDictClose {
				p.take()
				break
			}
			if k.kind != tkName {
				if k.kind == tkEOF || k.kind == tkArrayClose {
					break
				}
				p.take()
				continue
			}
			p.take()
			if v := p.peek(); v.kind == tkDictClose {
				continue
			}
			d[pdfName(k.s)] = p.valueDepth(depth + 1)
		}
		return d
	case tkKeyword:
		switch t.s {
		case "true":
			return true
		case "false":
			return false
		case "null":
			return nil
		}
		return pdfOp(t.s)
	}
	return nil
}
