package mailmime

// testdata/corpus holds small made-up messages written the way real senders
// write them (Outlook, Apple Mail, list servers, broken ones). Each must parse
// to what a careful reader expects.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCorpus(t *testing.T) {
	files, err := filepath.Glob("testdata/corpus/*.eml")
	if err != nil || len(files) < 60 {
		t.Fatalf("corpus: %d files, %v", len(files), err)
	}
	// What the body must say (and what it must not).
	text := map[string]string{
		"C02": "Siehe Anhang Vertrag.", "C03": "zauberwort", "C05": "wordafter",
		"C07":  "should be joined back into one line by the reader because every soft line ends with a space.",
		"C07b": "Donaudampfschiff fahrtgesellschaft",
		"C10":  "Price: 10 € – “quoted” … it’s fine, Größe", "C11": "こんにちは世界", "C12": "这是一封中文邮件",
		"C13": "Привет, мир!", "C14": "äöü", "C15": "Grüße aus Köln – ohne", "C16": "Grüße aus Köln – falsch",
		"C16b": "Grüße – deklariert als ASCII ✓", "C16c": "Grüße unbekannt", "C16d": "Preis 5 € für Müller",
		"C44": "could not be delivered", "C50": "signedwort", "C50b": "signedwort",
		"C52": "Fußgängerzone",
	}
	// The files a reader sees listed.
	listed := map[string][]string{
		"C01": nil, "C02": {"Vertrag Überblick.pdf", "notiz.txt"}, "C04": {"IMG_0001.png", "IMG_0002.png"},
		"C37": nil, "C43": {"photo.png", "named-with-cid-unreferenced.png", "doc.pdf"}, "C43b": {"important-scan.png"},
		"C43c": {"IMG_7777.png"}, "C43d": nil, "C44": {"original subject.eml"}, "C44b": nil, "C44c": nil,
		"C50b": nil, "C50c": {"smime.p7m"}, "C51": {"encrypted.asc"},
	}
	encrypted := map[string]string{"C50c": "smime", "C51": "pgp", "C51d": "pgp"}
	signed := map[string]bool{"C50": true, "C50b": true, "C51b": true}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".eml")
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Parse(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		body := p.Text
		if body == "" {
			body = HTMLToText(p.HTML)
		}
		if want := text[name]; want != "" && !strings.Contains(body, want) {
			t.Errorf("%s: text %q lacks %q", name, body, want)
		}
		var names []string
		for _, a := range p.Attachments {
			if _, _, err := OpenPart(raw, a.Index); err != nil {
				t.Errorf("%s: %s does not open: %v", name, a.Filename, err)
			}
			if !a.Inline {
				names = append(names, a.Filename)
			}
			if strings.ContainsRune(a.Filename, '\u202e') {
				t.Errorf("%s: override kept in %q", name, a.Filename)
			}
		}
		if want, ok := listed[name]; ok && !slices.Equal(names, want) {
			t.Errorf("%s: listed %q, want %q", name, names, want)
		}
		if p.Encrypted != encrypted[name] {
			t.Errorf("%s: encrypted %q", name, p.Encrypted)
		}
		if p.Signed != signed[name] {
			t.Errorf("%s: signed %v", name, p.Signed)
		}
	}
}
