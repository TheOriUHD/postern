package mailmime

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTMLToText converts HTML to readable plain text: block elements become
// line breaks, list items get bullets, script/style/head content is dropped
// and runs of blank lines are collapsed.
func HTMLToText(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}
	z := html.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	skip := 0 // depth inside script/style/head/title/template
	pre := 0
	pendingSpace := false
	atLineStart := true

	newline := func() {
		pendingSpace = false
		b.WriteByte('\n')
		atLineStart = true
	}
	write := func(s string) {
		if s == "" {
			return
		}
		if pendingSpace && !atLineStart {
			b.WriteByte(' ')
		}
		pendingSpace = false
		b.WriteString(s)
		atLineStart = false
	}

	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return cleanText(b.String())
		case html.TextToken:
			if skip > 0 {
				continue
			}
			t := string(z.Text())
			if pre > 0 {
				b.WriteString(t)
				atLineStart = strings.HasSuffix(t, "\n")
				continue
			}
			t = strings.Map(func(r rune) rune {
				if r == '\u00a0' {
					return ' '
				}
				return r
			}, t)
			lead := len(t) > 0 && unicode.IsSpace(rune(t[0]))
			trail := len(t) > 0 && unicode.IsSpace(rune(t[len(t)-1]))
			words := strings.Fields(t)
			if len(words) == 0 {
				if len(t) > 0 {
					pendingSpace = true
				}
				continue
			}
			if lead {
				pendingSpace = true
			}
			write(strings.Join(words, " "))
			if trail {
				pendingSpace = true
			}
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, hasAttr := z.TagName()
			a := atom.Lookup(name)
			end := tt == html.EndTagToken
			switch a {
			case atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript:
				if tt == html.StartTagToken {
					skip++
				} else if end && skip > 0 {
					skip--
				}
				continue
			}
			if skip > 0 {
				continue
			}
			switch a {
			case atom.Br:
				newline()
			case atom.Pre:
				if end {
					pre--
				} else if tt == html.StartTagToken {
					pre++
				}
				newline()
			case atom.P, atom.Div, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
				atom.Table, atom.Tr, atom.Ul, atom.Ol, atom.Blockquote, atom.Section, atom.Article,
				atom.Header, atom.Footer, atom.Center, atom.Dl, atom.Dt, atom.Dd, atom.Form, atom.Address,
				atom.Figure, atom.Main, atom.Nav, atom.Aside:
				if !atLineStart {
					newline()
				}
				if a == atom.P || a == atom.H1 || a == atom.H2 || a == atom.H3 || a == atom.Table || a == atom.Blockquote {
					newline()
				}
			case atom.Li:
				if !end {
					if !atLineStart {
						newline()
					}
					write("• ")
					pendingSpace = false
				} else if !atLineStart {
					newline()
				}
			case atom.Hr:
				newline()
				write("———")
				newline()
			case atom.Td, atom.Th:
				if !end {
					pendingSpace = true
				}
			case atom.Img:
				if !end && hasAttr {
					for {
						k, v, more := z.TagAttr()
						if string(k) == "alt" {
							if alt := strings.TrimSpace(string(v)); alt != "" {
								write(alt)
							}
						}
						if !more {
							break
						}
					}
				}
			}
		}
	}
}

var blankRuns = regexp.MustCompile(`\n{3,}`)

func cleanText(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}
	s = strings.Join(lines, "\n")
	s = blankRuns.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// invisible characters used as preheader padding by newsletters.
var invisible = strings.NewReplacer(
	"\u200b", "", "\u200c", "", "\u200d", "", "\u2060", "", "\ufeff", "", "\u00ad", "", "\u034f", "",
	"\u00a0", " ", "\u2007", " ", "\u202f", " ",
)

var (
	wroteLine     = regexp.MustCompile(`(?i)^(on\s.+\swrote:|am\s.+\sschrieb.*:|le\s.+\sa\s[ée]crit\s?:|el\s.+\sescribi[óo]:|il\s.+\sha\sscritto:|op\s.+\sschreef.*:)$`)
	originalLine  = regexp.MustCompile(`(?i)^-{2,}\s*(original message|ursprüngliche nachricht|message d'origine|forwarded message|weitergeleitete nachricht)\s*-{2,}$`)
	underscoreSep = regexp.MustCompile(`^_{10,}$`)
)

// Snippet returns up to max runes of meaningful text from a plain-text body:
// quoted lines are skipped and the text stops at a signature delimiter or a
// reply header ("On … wrote:").
func Snippet(text string, max int) string {
	if max <= 0 {
		return ""
	}
	text = invisible.Replace(strings.ReplaceAll(text, "\r\n", "\n"))
	lines := strings.Split(text, "\n")
	var words []string
	n := 0
	for i := 0; i < len(lines); i++ {
		raw := strings.TrimRight(lines[i], " \t")
		line := strings.TrimSpace(raw)
		if raw == "-- " || line == "--" || line == "-- " {
			break
		}
		if strings.HasPrefix(line, ">") {
			continue
		}
		if wroteLine.MatchString(line) || originalLine.MatchString(line) || underscoreSep.MatchString(line) {
			break
		}
		// "On Mon, … Alice <" / "alice@example.com> wrote:" split across two lines.
		if i+1 < len(lines) {
			joined := line + " " + strings.TrimSpace(lines[i+1])
			if (strings.HasPrefix(strings.ToLower(line), "on ") || strings.HasPrefix(strings.ToLower(line), "am ")) &&
				wroteLine.MatchString(joined) && len(line) < 200 {
				break
			}
		}
		for _, w := range strings.Fields(line) {
			words = append(words, w)
			n += len([]rune(w)) + 1
		}
		if n > max+1 {
			break
		}
	}
	s := strings.Join(words, " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	// Prefer a word boundary when it does not lose too much.
	if i := strings.LastIndexByte(cut, ' '); i > 0 && len([]rune(cut[:i])) >= max*4/5 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}
