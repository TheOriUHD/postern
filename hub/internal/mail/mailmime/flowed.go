package mailmime

import "strings"

// unflow undoes format=flowed (RFC 3676): soft line breaks (a line ending in
// a space) are joined, space stuffing is removed and quote marks are kept.
// text has "\n" line ends.
func unflow(text string, delSp bool) string {
	var b strings.Builder
	b.Grow(len(text))
	open := false // the previous line goes on
	openDepth := 0
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		depth := 0
		for depth < len(line) && line[depth] == '>' {
			depth++
		}
		rest := strings.TrimPrefix(line[depth:], " ")
		sig := rest == "-- "
		soft := !sig && strings.HasSuffix(rest, " ")
		if soft && delSp {
			rest = rest[:len(rest)-1]
		}
		if !(open && depth == openDepth && !sig) {
			if i > 0 {
				b.WriteByte('\n')
			}
			if depth > 0 {
				b.WriteString(line[:depth])
				if rest != "" {
					b.WriteByte(' ')
				}
			}
		}
		b.WriteString(rest)
		open, openDepth = soft, depth
	}
	return b.String()
}
