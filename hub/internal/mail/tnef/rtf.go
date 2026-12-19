package tnef

import (
	"encoding/binary"
	"errors"
	"strconv"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// ── compressed RTF (MS-OXRTFCP) ──────────────────────────────────────────────

const rtfPrebuf = "{\\rtf1\\ansi\\mac\\deff0\\deftab720{\\fonttbl;}{\\f0\\fnil \\froman \\fswiss \\fmodern \\fscript \\fdecor MS Sans SerifSymbolArialTimes New RomanCourier{\\colortbl\\red0\\green0\\blue0\r\n\\par \\pard\\plain\\f0\\fs20\\b\\i\\u\\tab\\tx"

const (
	compressed   = 0x75465A4C // "LZFu"
	uncompressed = 0x414C454D // "MELA"
	maxRTF       = 32 << 20
)

var errRTF = errors.New("tnef: bad compressed RTF")

func decompressRTF(b []byte) ([]byte, error) {
	if len(b) < 16 {
		return nil, errRTF
	}
	rawSize := int(binary.LittleEndian.Uint32(b[4:]))
	kind := binary.LittleEndian.Uint32(b[8:])
	data := b[16:]
	if rawSize < 0 || rawSize > maxRTF {
		return nil, errRTF
	}
	if kind == uncompressed {
		if rawSize > len(data) {
			rawSize = len(data)
		}
		return data[:rawSize], nil
	}
	if kind != compressed {
		return nil, errRTF
	}
	var dict [4096]byte
	copy(dict[:], rtfPrebuf)
	wp := len(rtfPrebuf)
	out := make([]byte, 0, min(rawSize, 1<<20))
	put := func(c byte) {
		out = append(out, c)
		dict[wp] = c
		wp = (wp + 1) & 4095
	}
	for i := 0; i < len(data); {
		ctrl := data[i]
		i++
		for bit := 0; bit < 8 && i < len(data); bit++ {
			if ctrl&(1<<bit) == 0 {
				put(data[i])
				i++
				continue
			}
			if i+1 >= len(data) {
				return out, nil
			}
			ref := int(data[i])<<8 | int(data[i+1])
			i += 2
			off, n := ref>>4, ref&15+2
			if off == wp {
				return out, nil // end marker
			}
			for k := 0; k < n; k++ {
				put(dict[(off+k)&4095])
			}
			if len(out) > maxRTF {
				return nil, errRTF
			}
		}
	}
	return out, nil
}

// ── RTF to text, and the HTML encapsulated in RTF (MS-OXRTFEX) ───────────────

// skipDestinations are groups whose content is not body text.
var skipDestinations = map[string]bool{
	"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true, "object": true,
	"header": true, "footer": true, "headerl": true, "headerr": true, "footerl": true, "footerr": true,
	"listtable": true, "listoverridetable": true, "rsidtbl": true, "generator": true, "xmlnstbl": true,
	"themedata": true, "colorschememapping": true, "datastore": true, "latentstyles": true, "filetbl": true,
	"revtbl": true, "pgdsctbl": true, "mmathPr": true, "fldinst": true,
}

type rtfState struct {
	skip    bool // inside a skipped destination
	htmlrtf bool // inside \htmlrtf (RTF-only text of encapsulated HTML)
	htmltag bool // inside {\*\htmltag…}: raw HTML
	uc      int  // characters to skip after \uN
}

// rtfContent converts RTF to text; when the RTF encapsulates HTML
// (\fromhtml1), html is that HTML.
func rtfContent(rtf []byte) (html, text string) {
	var tb, hb strings.Builder
	fromHTML := false
	cp := charmap.Windows1252
	stack := []rtfState{{uc: 1}}
	st := &stack[0]
	skipChars := 0
	emit := func(s string) {
		if skipChars > 0 {
			n := len([]rune(s))
			if n <= skipChars {
				skipChars -= n
				return
			}
			s = string([]rune(s)[skipChars:])
			skipChars = 0
		}
		if st.skip {
			return
		}
		if st.htmltag {
			hb.WriteString(s)
			return
		}
		if !st.htmlrtf {
			hb.WriteString(s)
		}
		if !st.htmltag {
			tb.WriteString(s)
		}
	}
	starDest := false
	for i := 0; i < len(rtf); i++ {
		c := rtf[i]
		switch c {
		case '{':
			if len(stack) > 512 {
				return "", ""
			}
			stack = append(stack, *st)
			st = &stack[len(stack)-1]
			starDest = false
		case '}':
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
				st = &stack[len(stack)-1]
			}
			starDest = false
		case '\\':
			if i+1 >= len(rtf) {
				break
			}
			n := rtf[i+1]
			switch {
			case n == '\\' || n == '{' || n == '}':
				emit(string(n))
				i++
			case n == '*':
				starDest = true
				i++
			case n == '\'':
				if i+3 < len(rtf) {
					if v, err := strconv.ParseUint(string(rtf[i+2:i+4]), 16, 8); err == nil {
						if r, err := cp.NewDecoder().Bytes([]byte{byte(v)}); err == nil {
							emit(string(r))
						}
					}
				}
				i += 3
			case n == '~':
				emit("\u00a0")
				i++
			case n == '\r' || n == '\n':
				emit("\n")
				i++
			case isAlpha(n):
				j := i + 1
				for j < len(rtf) && isAlpha(rtf[j]) {
					j++
				}
				word := string(rtf[i+1 : j])
				k := j
				if k < len(rtf) && (rtf[k] == '-' || isDigit(rtf[k])) {
					k++
					for k < len(rtf) && isDigit(rtf[k]) {
						k++
					}
				}
				param, hasParam := 0, k > j
				if hasParam {
					param, _ = strconv.Atoi(string(rtf[j:k]))
				}
				if k < len(rtf) && rtf[k] == ' ' {
					k++
				}
				i = k - 1
				switch word {
				case "fromhtml":
					fromHTML = true
				case "htmltag":
					st.htmltag = true
				case "htmlrtf":
					st.htmlrtf = !hasParam || param != 0
				case "par", "line":
					emit("\n")
				case "tab":
					emit("\t")
				case "uc":
					st.uc = param
				case "u":
					if param < 0 {
						param += 65536
					}
					emit(string(rune(param)))
					skipChars = st.uc
				case "ansicpg":
					if m := codepageFor(uint32(param)); m != nil {
						cp = m
					}
				default:
					if skipDestinations[word] || starDest && word != "htmltag" {
						st.skip = true
					}
				}
				starDest = false
			default:
				i++
			}
		case '\r', '\n':
		default:
			emit(string(c))
		}
	}
	text = strings.TrimSpace(tb.String())
	if fromHTML {
		html = strings.TrimSpace(hb.String())
	}
	return html, text
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
