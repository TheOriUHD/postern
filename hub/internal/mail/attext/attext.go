// Package attext pulls the searchable text out of attachments: PDF, Office
// Open XML (Word, Excel, PowerPoint), OpenDocument, and plain text, CSV and
// HTML. The text goes into the full-text index next to the attachment names,
// so a search finds an invoice number that only appears inside the PDF.
//
// Everything is best effort and bounded: hostile or broken files yield less
// text or none, never an error the caller has to handle, and never more than
// MaxText bytes.
package attext

import (
	"path"
	"strings"
	"unicode/utf8"

	"postern/hub/internal/mail/mailmime"
)

const (
	// MaxInput is the largest attachment that is read at all.
	MaxInput = 25 << 20
	// MaxText is the most text kept from one attachment.
	MaxText = 64 << 10
	// maxUnpacked bounds what is inflated from one zip entry or PDF stream.
	maxUnpacked = 16 << 20
	// maxTotalUnpacked bounds what is inflated from one file altogether.
	maxTotalUnpacked = 64 << 20
)

// Kind of extractor for a file, "" when none applies.
func Kind(filename, contentType string) string {
	ct := strings.ToLower(contentType)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	ext := strings.ToLower(path.Ext(filename))
	switch {
	case ct == "application/pdf" || ext == ".pdf":
		return "pdf"
	case ext == ".docx" || ext == ".docm" || ext == ".dotx" || strings.Contains(ct, "wordprocessingml"):
		return "docx"
	case ext == ".xlsx" || ext == ".xlsm" || strings.Contains(ct, "spreadsheetml"):
		return "xlsx"
	case ext == ".pptx" || ext == ".ppsx" || strings.Contains(ct, "presentationml"):
		return "pptx"
	case ext == ".odt" || ext == ".ods" || ext == ".odp" || strings.HasPrefix(ct, "application/vnd.oasis.opendocument."):
		return "odf"
	case ct == "text/html" || ext == ".html" || ext == ".htm":
		return "html"
	case ct == "text/plain" || ct == "text/csv" || ct == "text/markdown" || ct == "text/tab-separated-values" ||
		ext == ".txt" || ext == ".csv" || ext == ".md" || ext == ".tsv" || ext == ".log":
		return "text"
	}
	return ""
}

// Extract returns the text of an attachment ("" when the type is not
// supported, the file is too large, encrypted or unreadable).
func Extract(filename, contentType string, data []byte) (out string) {
	if len(data) == 0 || len(data) > MaxInput {
		return ""
	}
	defer func() {
		if recover() != nil { // a parser bug must never break storing the message
			out = ""
		}
	}()
	var text string
	switch Kind(filename, contentType) {
	case "pdf":
		text = pdfText(data)
	case "docx":
		text = zipXMLText(data, func(n string) bool {
			return n == "word/document.xml" || strings.HasPrefix(n, "word/header") || strings.HasPrefix(n, "word/footer") ||
				n == "word/footnotes.xml" || n == "word/endnotes.xml"
		})
	case "xlsx":
		text = zipXMLText(data, func(n string) bool {
			return n == "xl/sharedStrings.xml" || strings.HasPrefix(n, "xl/worksheets/sheet")
		})
	case "pptx":
		text = zipXMLText(data, func(n string) bool {
			return strings.HasPrefix(n, "ppt/slides/slide") || strings.HasPrefix(n, "ppt/notesSlides/notesSlide")
		})
	case "odf":
		text = zipXMLText(data, func(n string) bool { return n == "content.xml" })
	case "html":
		text = mailmime.HTMLToText(validUTF8(data))
	case "text":
		text = validUTF8(data)
	}
	return clip(collapse(text), MaxText)
}

func validUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	// Latin-1 is the likeliest legacy encoding of a text attachment.
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// collapse squeezes runs of white space (the index only needs words).
func collapse(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if r == utf8.RuneError || r == 0 {
			r = ' '
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v' || r == 0xa0 {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// clip cuts s to at most n bytes on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
