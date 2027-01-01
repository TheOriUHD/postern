package mailmime

// Charsets: what mail says about its bytes is often wrong. These rules read
// it the way browsers and other mail programs do.

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// latin1Labels are read as Windows-1252, as every browser does: senders
// (Outlook, web forms) put its quotes, dashes and € under these names.
var latin1Labels = map[string]bool{
	"iso-8859-1": true, "iso8859-1": true, "iso_8859-1": true, "latin1": true,
	"l1": true, "cp819": true, "iso-ir-100": true, "csisolatin1": true,
}

// toUTF8 reads bytes of unknown or wrongly declared encoding. Valid UTF-8 is
// taken as it is. Text that is mostly UTF-8 with a few damaged bytes (a cut
// line, a footer added on the way) keeps its letters and shows replacement
// characters for the damage. Anything else is Windows-1252.
func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	if mostlyUTF8(b) {
		return strings.ToValidUTF8(string(b), "�")
	}
	if d, err := charmap.Windows1252.NewDecoder().Bytes(b); err == nil {
		return string(d)
	}
	return strings.ToValidUTF8(string(b), "�")
}

// mostlyUTF8 reports more well-formed multi-byte characters than damaged
// places. Real Windows-1252 text almost never forms one by chance.
func mostlyUTF8(b []byte) bool {
	good, bad, inBad := 0, 0, false
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && n == 1 {
			if !inBad {
				bad++
			}
			inBad = true
		} else {
			inBad = false
			if n > 1 {
				good++
			}
		}
		i += n
	}
	return good > bad
}

// fixC1 turns the C1 control characters a Latin-1 decoder makes of
// Windows-1252 punctuation back into that punctuation. No text uses them.
func fixC1(s string) string {
	if !strings.ContainsFunc(s, isC1) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isC1(r) {
			if d := charmap.Windows1252.DecodeByte(byte(r)); d != utf8.RuneError {
				return d
			}
		}
		return r
	}, s)
}

func isC1(r rune) bool { return r >= 0x80 && r <= 0x9f }

// FixText repairs a header string another library decoded (IMAP ENVELOPE):
// raw 8-bit bytes and Latin-1 encoded words.
func FixText(s string) string {
	return fixC1(toUTF8([]byte(s)))
}
