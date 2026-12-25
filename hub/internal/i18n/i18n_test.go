package i18n

import (
	"strings"
	"testing"
	"time"
)

func TestParseAcceptLanguage(t *testing.T) {
	cases := []struct {
		in     string
		lang   Lang
		region string
		h12    bool
	}{
		{"", EN, "", false},
		{"de-DE,de;q=0.9,en;q=0.8", DE, "DE", false},
		{"de", DE, "", false},
		{"de-AT", DE, "AT", false},
		{"en-US,en;q=0.9", EN, "US", true},
		{"en-GB", EN, "GB", false},
		{"fr-FR,de;q=0.8,en;q=0.5", DE, "", false}, // French is not there yet: German is next
		{"fr-FR", EN, "", false},
		{"garbage;;;", EN, "", false},
	}
	for _, c := range cases {
		l := ParseAcceptLanguage(c.in)
		if l.Lang != c.lang || l.Region != c.region || l.Hour12 != c.h12 {
			t.Errorf("ParseAcceptLanguage(%q) = %+v, want %s/%s/%v", c.in, l, c.lang, c.region, c.h12)
		}
	}
}

func TestResolve(t *testing.T) {
	if l := Resolve("system", "de-CH,en;q=0.5", "system"); l.Lang != DE {
		t.Errorf("system + German device = %+v", l)
	}
	if l := Resolve("de", "en-US", "system"); l.Lang != DE || l.Hour12 {
		t.Errorf("German account on a US device = %+v", l)
	}
	if l := Resolve("en", "en-US", "system"); l.Lang != EN || !l.Hour12 || l.Region != "US" {
		t.Errorf("English account on a US device = %+v (keeps the US date style)", l)
	}
	if l := Resolve("en", "de-DE", "system"); l.Lang != EN || l.Hour12 || l.Region != "" {
		t.Errorf("English account on a German device = %+v", l)
	}
	if l := Resolve("en-US", "", "24h"); l.Hour12 {
		t.Errorf("24h setting ignored: %+v", l)
	}
	if l := Resolve("de", "", "12h"); !l.Hour12 {
		t.Errorf("12h setting ignored: %+v", l)
	}
	if l := Resolve("", "", ""); l != English {
		t.Errorf("empty = %+v", l)
	}
	if l := Resolve("pt-BR", "de-DE", "system"); l.Lang != EN {
		t.Errorf("a language the Hub lacks falls back to English, got %+v", l)
	}
}

func TestT(t *testing.T) {
	if got := T(DE, "Reconnect %s", "a@b.test"); got != "a@b.test erneut verbinden" {
		t.Errorf("T = %q", got)
	}
	if got := T(EN, "Reconnect %s", "a@b.test"); got != "Reconnect a@b.test" {
		t.Errorf("T en = %q", got)
	}
	if got := T(DE, "Not in the catalog %s", "x"); got != "Not in the catalog x" {
		t.Errorf("fallback = %q", got)
	}
	// Without arguments the text is not run through Sprintf.
	if got := T(DE, "100% sure"); got != "100% sure" {
		t.Errorf("no-arg = %q", got)
	}
}

func TestTranslate(t *testing.T) {
	cases := map[string]string{
		"New mail":                                                    "Neue E-Mail",
		"Snoozed: Ada Lovelace":                                       "Zurückgestellt: Ada Lovelace",
		"Snoozed conversation":                                        "Zurückgestellte Konversation",
		"No reply yet: Quarterly numbers":                             "Noch keine Antwort: Quarterly numbers",
		"Change undone for a@b.test":                                  "Änderung für a@b.test rückgängig gemacht",
		"The provider rejected archiving: 500 oops":                   "Der Anbieter hat das Archivieren abgelehnt: 500 oops",
		"The sender's domain paypa1.com looks similar to paypal.com.": "Die Domain des Absenders, paypa1.com, sieht aus wie paypal.com.",
		"This is the first message from x@y.test. Be careful with links and attachments.": "Das ist die erste Nachricht von x@y.test. Sei vorsichtig mit Links und Anhängen.",
		"A link shows bank.com but leads to evil.test.":                                   "Ein Link zeigt bank.com, führt aber zu evil.test.",
		// Not Hub text: unchanged.
		"Lunch on Friday?": "Lunch on Friday?",
		"":                 "",
	}
	for in, want := range cases {
		if got := Translate(DE, in); got != want {
			t.Errorf("Translate(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Translate(EN, "Snoozed: Ada"); got != "Snoozed: Ada" {
		t.Errorf("English changed: %q", got)
	}
}

// Every translation keeps the arguments of its English text.
func TestCatalogArgs(t *testing.T) {
	for lang, cat := range catalogs {
		for en, tr := range cat {
			// Same arguments, unless the translation drops some ("%[1]s", or none).
			want, got := len(verbRe.FindAllString(en, -1)), len(verbRe.FindAllString(tr, -1))
			if got != want && got != 0 && !strings.Contains(tr, "%[") {
				t.Errorf("%s: %q → %q: arguments differ", lang, en, tr)
			}
			if got > want || strings.Count(tr, "%") != got {
				t.Errorf("%s: %q → %q: arguments differ", lang, en, tr)
			}
			if strings.TrimSpace(tr) == "" {
				t.Errorf("%s: %q has no translation", lang, en)
			}
		}
	}
}

func TestDateTime(t *testing.T) {
	ts := time.Date(2026, 3, 2, 15, 4, 0, 0, time.UTC)
	berlin := LoadZone("Europe/Berlin")
	ny := LoadZone("America/New_York")
	cases := []struct {
		l    Locale
		zone *time.Location
		want string
	}{
		{English, nil, "Mon, 2 Mar 2026 at 15:04"},
		{Locale{Lang: EN, Region: "US", Hour12: true}, ny, "Mon, Mar 2, 2026 at 10:04 AM"},
		{Locale{Lang: DE}, berlin, "Mo., 2. März 2026 um 16:04"},
		{Locale{Lang: DE, Hour12: true}, nil, "Mo., 2. März 2026 um 3:04 PM"},
	}
	for _, c := range cases {
		if got := c.l.DateTime(ts, c.zone); got != c.want {
			t.Errorf("%+v: %q, want %q", c.l, got, c.want)
		}
	}
	if LoadZone("Not/AZone") != nil || LoadZone("") != nil || LoadZone("Local") != nil {
		t.Error("LoadZone accepted a bad zone")
	}
	if CleanZone(" Europe/Berlin ") != "Europe/Berlin" || CleanZone("../etc/passwd") != "" {
		t.Error("CleanZone")
	}
}

// Rule history, import and signature texts are translated when they are read,
// with the parts that vary kept.
func TestRuleTextsGerman(t *testing.T) {
	for en, want := range map[string]string{
		"Already replied to a@b.de in the last 24 hours": "a@b.de hat in den letzten 24 Stunden schon eine Antwort bekommen",
		"Queued (out_12)": "Eingereiht",
		"The Gmail category \"social\" is imported as Postern's \"notifications\"": "Die Gmail-Kategorie „social“ wird als Kategorie „notifications“ von Postern importiert",
		"The folder “Work/A” will be created":                                      "Der Ordner „Work/A“ wird erstellt",
		"the certificate is for a@b.de, the message is from c@d.de":                "Das Zertifikat gehört zu a@b.de, die Nachricht kommt von c@d.de",
		"3 times": "3-mal",
		"The sender calls itself DHL, but x7kqz2.top doesn't belong to DHL.": "Der Absender nennt sich DHL, aber x7kqz2.top gehört nicht zu DHL.",
	} {
		if got := Translate(DE, en); got != want {
			t.Errorf("%q → %q, want %q", en, got, want)
		}
	}
}
