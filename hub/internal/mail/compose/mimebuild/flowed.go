package mimebuild

import (
	"strings"
	"unicode/utf8"
)

// FlowedWidth is the length format=flowed text is wrapped at (RFC 3676 §4.2
// recommends 72 characters).
const FlowedWidth = 72

// FlowedContentType is the Content-Type of a plain-text message sent as
// format=flowed (COMPOSE-HTML.md §7).
const FlowedContentType = "text/plain; charset=utf-8; format=flowed; delsp=no"

// EncodeFlowed turns plain text (lines separated by "\n") into RFC 3676
// format=flowed text with delsp=no:
//
//   - trailing spaces are removed from every line, so only the soft breaks
//     added here end in a space;
//   - lines longer than FlowedWidth are wrapped at spaces: every piece but the
//     last keeps the space it was broken at (a soft break);
//   - quoted lines (starting with ">") are never wrapped;
//   - the signature separator "-- " is written as it is;
//   - lines starting with a space or "From ", and wrapped pieces starting
//     with ">", are space-stuffed.
func EncodeFlowed(text string) string {
	text = normalizeNewlines(text)
	lines := strings.Split(text, "\n")
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		if line == "-- " {
			b.WriteString(line)
			continue
		}
		line = strings.TrimRight(line, " ")
		if strings.HasPrefix(line, ">") {
			b.WriteString(line)
			continue
		}
		for j, piece := range wrapFlowed(line) {
			if j > 0 {
				b.WriteByte('\n')
			}
			if strings.HasPrefix(piece, " ") || strings.HasPrefix(piece, "From ") || (j > 0 && strings.HasPrefix(piece, ">")) {
				b.WriteByte(' ')
			}
			b.WriteString(piece)
		}
	}
	return b.String()
}

// wrapFlowed splits a line into pieces of at most FlowedWidth characters
// (a stuffing space included), breaking after a space. A word longer than
// that stays whole.
func wrapFlowed(line string) []string {
	var out []string
	for {
		// One character is kept free for a stuffing space.
		limit := FlowedWidth - 1
		if utf8.RuneCountInString(line) <= limit {
			return append(out, line)
		}
		cut := -1 // byte index just after the space to break at
		n := 0
		for i, r := range line {
			if n >= limit {
				break
			}
			if r == ' ' && i > 0 {
				cut = i + 1
			}
			n++
		}
		if cut < 0 {
			// No space in the first limit characters: break at the next one.
			k := strings.IndexByte(line[1:], ' ')
			if k < 0 {
				return append(out, line)
			}
			cut = k + 2
		}
		if cut >= len(line) {
			return append(out, line)
		}
		out = append(out, line[:cut])
		line = line[cut:]
	}
}
