package mailmime

import "testing"

func FuzzParse(f *testing.F) {
	f.Add([]byte("Content-Type: multipart/mixed; boundary=a\r\n\r\n--a\r\nContent-Type: text/plain\r\n\r\nx\r\n--a--\r\n"))
	f.Add([]byte("Subject: =?utf-8?b?w4Q=?=\r\n\r\nbody"))
	f.Add([]byte("Content-Type: text/plain; charset=iso-2022-jp\r\nContent-Transfer-Encoding: base64\r\n\r\n$$$"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		p, err := Parse(raw)
		if err != nil {
			return
		}
		for _, a := range p.Attachments {
			if _, _, err := OpenPart(raw, a.Index); err != nil {
				t.Fatalf("OpenPart(%d): %v", a.Index, err)
			}
		}
		_ = Snippet(p.Text, 140)
		_ = HTMLToText(p.HTML)
		if p.ICS != "" {
			_, _ = ParseInvite(p.ICS, nil)
		}
	})
}
