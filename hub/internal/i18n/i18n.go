// Package i18n localises the text the Hub writes itself: notifications, the
// security warnings shown above a message, the "On … wrote:" line of a reply
// and the header of a forwarded message.
//
// Strings are written in English and used as keys (gettext style, like the
// apps): T(l, "Reconnect %s", email). A language without a translation falls
// back to English. Translate turns text that was already rendered in English
// (a stored warning, a notification built deep inside the mail code) into the
// user's language by matching it against the same catalog, so the code that
// writes the English needs no language of its own.
//
// The language comes from the account's "language" setting; "system" means
// the language of the device or browser (its Accept-Language header, or the
// one the user's devices sent last). The Hub has German and English.
package i18n

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"golang.org/x/text/language"
)

// Lang is a language the Hub has text for.
type Lang string

const (
	EN Lang = "en"
	DE Lang = "de"
)

// Locale is a language plus how dates are written.
type Locale struct {
	Lang Lang
	// Region is the upper-case region of the tag ("US", "DE"), "" when none.
	Region string
	// Hour12 writes times with AM/PM (US English, or the user's "12h" setting).
	Hour12 bool
}

// English is the fallback locale.
var English = Locale{Lang: EN}

var supported = []language.Tag{language.English, language.German}

var matcher = language.NewMatcher(supported)

// ParseTag reads one BCP 47 tag ("de-AT", "en_US", "de"). Unknown or empty
// tags give English.
func ParseTag(tag string) Locale {
	tag = strings.TrimSpace(strings.ReplaceAll(tag, "_", "-"))
	if tag == "" {
		return English
	}
	t, err := language.Parse(tag)
	if err != nil {
		return English
	}
	return fromTag(t)
}

// ParseAcceptLanguage reads an Accept-Language header ("de-DE,de;q=0.9,en;q=0.8")
// and picks the first language the Hub has text for. Unknown or empty headers
// give English.
func ParseAcceptLanguage(header string) Locale {
	header = strings.TrimSpace(header)
	if header == "" {
		return English
	}
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(tags) == 0 {
		return English
	}
	// The first tag the Hub speaks wins; its region decides the date style.
	for _, t := range tags {
		if l, ok := fromTagOK(t); ok {
			return l
		}
	}
	return English
}

func fromTag(t language.Tag) Locale {
	l, _ := fromTagOK(t)
	return l
}

// fromTagOK maps a tag to the closest language the Hub has text for; ok is
// false when there is none (the locale is then English).
func fromTagOK(t language.Tag) (Locale, bool) {
	_, idx, conf := matcher.Match(t)
	if conf < language.High {
		return English, false
	}
	l := Locale{Lang: EN}
	if supported[idx] == language.German {
		l.Lang = DE
	}
	if r, conf := t.Region(); conf == language.Exact {
		l.Region = r.String()
	}
	l.Hour12 = l.Lang == EN && l.Region == "US"
	return l, true
}

// Resolve picks the locale for one user: setting is AccountSettings.language
// ("system" or a tag), device is what the device sent (an Accept-Language
// header or a single tag). timeFormat is AccountSettings.timeFormat
// ("system", "12h" or "24h").
func Resolve(setting, device, timeFormat string) Locale {
	var l Locale
	switch s := strings.TrimSpace(setting); s {
	case "", "system":
		l = ParseAcceptLanguage(device)
	default:
		l = ParseTag(s)
		// A language chosen in the app keeps the device's region for dates
		// when they speak the same language ("en" + an en-US device → 12-hour).
		if d := ParseAcceptLanguage(device); d.Lang == l.Lang && l.Region == "" {
			l.Region, l.Hour12 = d.Region, d.Hour12
		}
	}
	switch timeFormat {
	case "12h":
		l.Hour12 = true
	case "24h":
		l.Hour12 = false
	}
	return l
}

// T returns the translation of format in l, formatted with args like
// fmt.Sprintf. Without args the text is returned as is (no % handling).
func T(l Lang, format string, args ...any) string {
	if l != EN {
		if tr, ok := catalogs[l][format]; ok {
			format = tr
		}
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// Translate returns s, which the Hub rendered in English from a catalog
// entry, in language l. The arguments of the entry stay as they were, unless
// an argument is itself a catalog entry ("The provider rejected archiving: …").
// Text that matches no entry (a subject, a sender's name) is returned unchanged.
func Translate(l Lang, s string) string {
	if l == EN || s == "" {
		return s
	}
	cat := catalogs[l]
	if tr, ok := cat[s]; ok {
		return tr
	}
	for _, p := range patternsFor(l) {
		m := p.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		// A translation without arguments leaves out the English detail.
		if !strings.Contains(p.target, "%") {
			return p.target
		}
		args := make([]any, len(m)-1)
		for i, a := range m[1:] {
			if tr, ok := cat[a]; ok {
				a = tr
			} else if p.nested {
				a = Translate(l, a)
			}
			args[i] = a
		}
		return fmt.Sprintf(p.target, args...)
	}
	// "steps.0.to: Add at least one recipient": the rule editor's field path
	// means nothing in a translated sentence.
	if m := fieldPathRe.FindStringSubmatch(s); m != nil {
		if tr := Translate(l, m[1]); tr != m[1] {
			return tr
		}
	}
	return s
}

var (
	// verbRe finds the arguments of a catalog entry.
	verbRe      = regexp.MustCompile(`%(?:\[\d+\])?[sdqv]`)
	fieldPathRe = regexp.MustCompile(`(?s)^(?:(?:steps|conditions|exceptions)(?:\.[A-Za-z0-9_]+)*|match|mode): (.+)$`)
)

// nestedArgs lists entries whose argument is another message (never user
// content), translated too.
var nestedArgs = map[string]bool{"Invalid query: %s": true, "Invalid query: %v": true, "Invalid search: %v": true}

type pattern struct {
	re     *regexp.Regexp
	target string
	lit    int  // length of the fixed text
	nested bool // the arguments are messages of the Hub themselves
}

var (
	patMu    sync.Mutex
	patCache = map[Lang][]pattern{}
)

// patternsFor compiles the catalog entries with arguments (%s, %d, %q, %v)
// into regular expressions, most fixed text first so the most specific entry
// wins. Translate passes every argument as a string.
func patternsFor(l Lang) []pattern {
	patMu.Lock()
	defer patMu.Unlock()
	if ps, ok := patCache[l]; ok {
		return ps
	}
	var ps []pattern
	for en, tr := range catalogs[l] {
		verbs := verbRe.FindAllString(en, -1)
		if len(verbs) == 0 {
			continue
		}
		var b strings.Builder
		b.WriteString("(?s)^")
		lit := 0
		for i, part := range verbRe.Split(en, -1) {
			if i > 0 {
				switch verbs[i-1][len(verbs[i-1])-1] {
				case 'd':
					b.WriteString(`(-?\d+)`)
				case 'q':
					b.WriteString(`"(.*?)"`)
				default:
					b.WriteString("(.+?)")
				}
			}
			lit += len(part)
			b.WriteString(regexp.QuoteMeta(part))
		}
		b.WriteString("$")
		target := verbRe.ReplaceAllStringFunc(tr, func(v string) string { return v[:len(v)-1] + "s" })
		ps = append(ps, pattern{re: regexp.MustCompile(b.String()), target: target, lit: lit, nested: nestedArgs[en]})
	}
	// Longer literal text first: "Snoozed conversation" before "Snoozed: %s".
	sortPatterns(ps)
	patCache[l] = ps
	return ps
}

func sortPatterns(ps []pattern) {
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].lit != ps[j].lit {
			return ps[i].lit > ps[j].lit
		}
		return ps[i].re.String() < ps[j].re.String()
	})
}
