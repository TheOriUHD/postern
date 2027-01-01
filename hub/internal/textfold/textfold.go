// Package textfold makes text comparable for search: without accents, however
// they were composed, and with Chinese, Japanese and Korean text split so
// that words inside a sentence are found.
package textfold

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// Fold drops accents and lowercases, so "Müller" (composed or not) and
// "muller" compare equal. ASCII is returned as it is: LIKE already ignores its
// case. The queries use it as the SQL function fold().
func Fold(s string) string {
	if ascii(s) {
		return s
	}
	d := norm.NFD.String(s)
	var b strings.Builder
	b.Grow(len(d))
	for _, r := range d {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	// Recompose what is left (Hangul decomposes too).
	return norm.NFC.String(b.String())
}

func wide(r rune) bool {
	return r >= 0x2e80 && (unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) || r == 'ー' || r == 'ｰ')
}

// Segment puts every Chinese, Japanese and Korean character on its own, for
// the full-text index and for queries against it: the tokenizer keeps a run of
// them as one word, so only its beginning would ever be found. A quoted phrase
// of the characters then finds them anywhere in a sentence.
func Segment(s string) string {
	if ascii(s) || strings.IndexFunc(s, wide) < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) * 2)
	space := true
	for _, r := range norm.NFC.String(s) {
		if wide(r) {
			if !space {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			b.WriteByte(' ')
			space = true
			continue
		}
		b.WriteRune(r)
		space = unicode.IsSpace(r)
	}
	return b.String()
}
