package attext

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime/debug"
	"strings"
	"testing"
)

// buildPDF writes a minimal PDF whose objects are given in order (1-based).
// A value "stream:<dict>|<data>" becomes a stream object.
func buildPDF(objs []string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	for i, o := range objs {
		if o == "" {
			continue
		}
		fmt.Fprintf(&b, "%d 0 obj\n", i+1)
		if rest, ok := strings.CutPrefix(o, "stream:"); ok {
			dict, data, _ := strings.Cut(rest, "|")
			fmt.Fprintf(&b, "<< %s /Length %d >>\nstream\n%s\nendstream\n", dict, len(data), data)
		} else {
			b.WriteString(o + "\n")
		}
		b.WriteString("endobj\n")
	}
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")
	return b.Bytes()
}

func flate(s string) string {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

func TestPDFSimple(t *testing.T) {
	pdf := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 6 0 R] /Count 2 /Resources << /Font << /F1 5 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		"stream:/Filter /FlateDecode|" + flate("BT /F1 12 Tf 72 712 Td (Invoice number INV-4711) Tj 0 -14 Td [(Total) -250 (due:) 20 ( 42 EUR)] TJ ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Page /Parent 2 0 R /Contents [7 0 R 8 0 R] >>",
		"stream:|BT /F1 12 Tf (Second \\(page\\) caf\\351) Tj",
		"stream:|ET",
	})
	got := Extract("invoice.pdf", "application/pdf", pdf)
	for _, want := range []string{"Invoice number INV-4711", "Total due: 42 EUR", "Second (page) café"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Index(got, "Invoice") > strings.Index(got, "Second") {
		t.Errorf("pages out of order: %q", got)
	}
}

func TestPDFToUnicodeAndObjectStream(t *testing.T) {
	cmap := `/CIDInit /ProcSet findresource begin 12 dict begin begincmap
1 begincodespacerange <0000> <FFFF> endcodespacerange
2 beginbfchar <0001> <0048> <0002> <00FC> endbfchar
1 beginbfrange <0010> <0012> <0061> endbfrange
endcmap CMapName currentdict /CMap defineresource pop end end`
	// The font (object 5) lives only in the object stream (object 7).
	objStm := "5 0 << /Type /Font /Subtype /Type0 /BaseFont /ABC /Encoding /Identity-H /ToUnicode 6 0 R >>"
	pdf := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /C0 5 0 R >> >> /Contents 4 0 R >>",
		"stream:/Filter /FlateDecode|" + flate("BT /C0 10 Tf <00010002> Tj ( ) Tj <001000110012> Tj ET"),
		"",
		"stream:/Filter [/FlateDecode]|" + flate(cmap),
		"stream:/Type /ObjStm /N 1 /First 4 /Filter /FlateDecode|" + flate(objStm),
	})
	got := Extract("x.pdf", "application/pdf", pdf)
	if !strings.Contains(got, "Hü") || !strings.Contains(got, "abc") {
		t.Errorf("got %q", got)
	}
}

func TestPDFEncryptedAndBroken(t *testing.T) {
	if got := Extract("a.pdf", "application/pdf", []byte("%PDF-1.4\n1 0 obj << /Encrypt 2 0 R >> endobj")); got != "" {
		t.Errorf("encrypted: %q", got)
	}
	if got := Extract("a.pdf", "application/pdf", []byte("not a pdf at all")); got != "" {
		t.Errorf("garbage: %q", got)
	}
	pdf := buildPDF([]string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] >>",
		"<< /Type /Page /Contents 4 0 R >>", "stream:/Filter /FlateDecode|" + flate("BT (Hello) Tj ET")})
	for i := 0; i < len(pdf); i += 5 {
		Extract("a.pdf", "application/pdf", pdf[:i]) // must not panic or hang
	}
	if got := Extract("a.pdf", "application/pdf", pdf); got != "Hello" {
		t.Errorf("whole: %q", got)
	}
}

func zipOf(files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, _ := w.Create(name)
		f.Write([]byte(body))
	}
	w.Close()
	return b.Bytes()
}

func TestOffice(t *testing.T) {
	docx := zipOf(map[string]string{
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Contract</w:t></w:r><w:r><w:t xml:space="preserve"> for Müller</w:t></w:r></w:p><w:p><w:r><w:t>Second</w:t></w:r></w:p></w:body></w:document>`,
		"word/styles.xml":   `<x><w:t>IgnoredStyle</w:t></x>`,
	})
	got := Extract("c.docx", "", docx)
	if !strings.Contains(got, "Contract for Müller Second") || strings.Contains(got, "IgnoredStyle") {
		t.Errorf("docx: %q", got)
	}
	xlsx := zipOf(map[string]string{
		"xl/sharedStrings.xml":     `<sst><si><t>Budget</t></si><si><t>Travel</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c t="s"><v>0</v></c><c t="inlineStr"><is><t>Inline</t></is></c><c><v>12345</v></c></row></sheetData></worksheet>`,
	})
	got = Extract("b.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xlsx)
	if !strings.Contains(got, "Budget") || !strings.Contains(got, "Inline") || strings.Contains(got, "12345") {
		t.Errorf("xlsx: %q", got)
	}
	pptx := zipOf(map[string]string{
		"ppt/slides/slide10.xml": `<p:sld><a:p><a:r><a:t>Ten</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml":  `<p:sld><a:p><a:r><a:t>Two</a:t></a:r></a:p></p:sld>`,
	})
	if got = Extract("s.pptx", "", pptx); got != "Two Ten" {
		t.Errorf("pptx: %q", got)
	}
	odt := zipOf(map[string]string{"content.xml": `<office:document-content><text:p>Offen</text:p><text:p>Dokument</text:p></office:document-content>`})
	if got = Extract("d.odt", "", odt); got != "Offen Dokument" {
		t.Errorf("odt: %q", got)
	}
}

func TestTextAndLimits(t *testing.T) {
	if got := Extract("notes.txt", "text/plain", []byte("caf\xe9  au\n lait")); got != "café au lait" {
		t.Errorf("latin1: %q", got)
	}
	if got := Extract("p.html", "text/html", []byte("<p>Hello <b>world</b></p>")); !strings.Contains(got, "Hello world") {
		t.Errorf("html: %q", got)
	}
	if got := Extract("x.bin", "application/octet-stream", []byte("secret")); got != "" {
		t.Errorf("binary: %q", got)
	}
	big := strings.Repeat("word ", MaxText)
	if got := Extract("big.txt", "text/plain", []byte(big)); len(got) > MaxText {
		t.Errorf("not clipped: %d", len(got))
	}
}

func TestAttachedMessageIsRead(t *testing.T) {
	eml := "Subject: Inner subject\r\nFrom: c@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain; charset=utf-8\r\n\r\ninnerword\r\n--b\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=n.txt\r\n\r\nfileword\r\n--b--\r\n"
	got := Extract("x.eml", "message/rfc822", []byte(eml))
	for _, want := range []string{"Inner subject", "innerword", "n.txt", "fileword"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing in %q", want, got)
		}
	}
}

func TestPDFLexerStrayDelimiters(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))
	b := append(bytes.Repeat([]byte("}"), 1<<20), " foo"...)
	lx := &lexer{b: b}
	if tk := lx.next(); tk.kind != tkKeyword || tk.s != "foo" {
		t.Fatalf("got %+v", tk)
	}
	if tk := lx.next(); tk.kind != tkEOF {
		t.Fatalf("got %+v, want EOF", tk)
	}
}
