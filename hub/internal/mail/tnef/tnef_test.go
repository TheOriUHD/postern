package tnef

import (
	"testing"
)

func TestDecodeAttachments(t *testing.T) {
	raw := NewBuilder().
		File("REPORT~1.PDF", "Quarterly report.pdf", "application/pdf", []byte("%PDF-1.4 test")).
		File("NOTES.TXT", "", "", []byte("hello")).
		RTF(`{\rtf1\ansi\ansicpg1252\deff0{\fonttbl{\f0 Arial;}}\pard Hello M\'fcller,\par see attached.\par}`).
		Bytes()
	d, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Attachments) != 2 {
		t.Fatalf("attachments: %+v", d.Attachments)
	}
	a := d.Attachments[0]
	if a.Name != "Quarterly report.pdf" || a.MimeType != "application/pdf" || string(a.Data) != "%PDF-1.4 test" {
		t.Errorf("first: %+v", a)
	}
	if d.Attachments[1].Name != "NOTES.TXT" || string(d.Attachments[1].Data) != "hello" {
		t.Errorf("second: %+v", d.Attachments[1])
	}
	if d.RTFText != "Hello Müller,\nsee attached." || d.HTML != "" {
		t.Errorf("rtf text %q html %q", d.RTFText, d.HTML)
	}
}

func TestEncapsulatedHTML(t *testing.T) {
	rtf := `{\rtf1\ansi\fromhtml1 {\*\htmltag19 <html>}{\*\htmltag50 <body>}\htmlrtf {\htmlrtf0 Hi {\*\htmltag84 <b>}\htmlrtf\b \htmlrtf0 there{\*\htmltag92 </b>}\htmlrtf}\htmlrtf0 {\*\htmltag58 </body>}{\*\htmltag27 </html>}}`
	d, err := Decode(NewBuilder().RTF(rtf).Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if d.HTML != "<html><body>Hi <b>there</b></body></html>" {
		t.Errorf("html %q", d.HTML)
	}
}

// The example of MS-OXRTFCP 3.1.1.
func TestDecompressRTF(t *testing.T) {
	in := []byte{0x2d, 0x00, 0x00, 0x00, 0x2b, 0x00, 0x00, 0x00, 0x4c, 0x5a, 0x46, 0x75, 0xf1, 0xc5, 0xc7, 0xa7,
		0x03, 0x00, 0x0a, 0x00, 0x72, 0x63, 0x70, 0x67, 0x31, 0x32, 0x35, 0x42, 0x32, 0x0a, 0xf3, 0x20,
		0x68, 0x65, 0x6c, 0x09, 0x00, 0x20, 0x62, 0x77, 0x05, 0xb0, 0x6c, 0x64, 0x7d, 0x0a, 0x80, 0x0f, 0xa0}
	out, err := decompressRTF(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "{\\rtf1\\ansi\\ansicpg1252\\pard hello world}\r\n" {
		t.Errorf("got %q", out)
	}
}

func TestHostileInput(t *testing.T) {
	good := NewBuilder().File("A.TXT", "a.txt", "text/plain", []byte("abc")).RTF(`{\rtf1 x}`).Bytes()
	if _, err := Decode([]byte("not tnef")); err != ErrNotTNEF {
		t.Errorf("not tnef: %v", err)
	}
	// Every truncation and a flipped byte at every position: no panic.
	for i := 0; i < len(good); i++ {
		Decode(good[:i])
		bad := append([]byte(nil), good...)
		bad[i] ^= 0xff
		Decode(bad)
	}
	decompressRTF([]byte{0, 0, 0, 0, 0xff, 0xff, 0xff, 0x7f, 0x4c, 0x5a, 0x46, 0x75, 0, 0, 0, 0, 0xff, 0xff})
	rtfContent([]byte(`{\u-3000?{{{{\'zz\`))
}
