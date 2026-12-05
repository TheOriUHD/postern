package mimebuild

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTMLToText converts an HTML body to readable plain text: paragraphs and
// line breaks, "- " / "1. " list items (nested lists indented), "> " quoted
// blockquotes, links as "text <url>", image alt text, "-- " before the
// Postern signature block, preformatted text kept verbatim.
func HTMLToText(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return strings.TrimSpace(src)
	}
	w := &textWriter{}
	w.walk(doc)
	return w.finish()
}

type listCtx struct {
	ordered bool
	n       int
}

type textWriter struct {
	out          strings.Builder
	hasContent   bool
	atLineStart  bool
	pendingNL    int
	pendingQuote int
	spacePending bool

	quote   int
	pre     int
	lists   []*listCtx
	indents []int  // widths of enclosing list item bullets
	bullet  string // bullet waiting for the next line start
}

func (w *textWriter) quotePrefix(level int) string {
	return strings.Repeat("> ", level)
}

// breakLine requests at least n line breaks (2 = blank line) before the next
// content.
func (w *textWriter) breakLine(n int) {
	if !w.hasContent {
		return
	}
	if w.pendingNL == 0 {
		w.pendingQuote = w.quote
	} else if w.quote < w.pendingQuote {
		w.pendingQuote = w.quote
	}
	if n > w.pendingNL {
		w.pendingNL = n
	}
	w.spacePending = false
}

// hardBreak adds one line break (<br>).
func (w *textWriter) hardBreak() {
	if !w.hasContent {
		return
	}
	if w.pendingNL == 0 {
		w.pendingQuote = w.quote
	} else if w.quote < w.pendingQuote {
		w.pendingQuote = w.quote
	}
	w.pendingNL++
	w.spacePending = false
}

func (w *textWriter) write(s string) {
	if s == "" {
		return
	}
	if w.pendingNL > 0 {
		w.out.WriteByte('\n')
		for i := 1; i < w.pendingNL && i < 3; i++ {
			w.out.WriteString(strings.TrimRight(w.quotePrefix(min(w.pendingQuote, w.quote)), " "))
			w.out.WriteByte('\n')
		}
		w.pendingNL = 0
		w.atLineStart = true
	}
	if !w.hasContent {
		w.atLineStart = true
	}
	if w.atLineStart {
		w.out.WriteString(w.quotePrefix(w.quote))
		indent := 0
		for _, n := range w.indents {
			indent += n
		}
		if w.bullet != "" {
			indent -= len(w.bullet)
			if indent < 0 {
				indent = 0
			}
			w.out.WriteString(strings.Repeat(" ", indent))
			w.out.WriteString(w.bullet)
			w.bullet = ""
		} else {
			w.out.WriteString(strings.Repeat(" ", indent))
		}
		w.atLineStart = false
		w.spacePending = false
	} else if w.spacePending {
		w.out.WriteByte(' ')
	}
	w.spacePending = false
	w.out.WriteString(s)
	w.hasContent = true
}

// text writes a text node, collapsing whitespace outside <pre>.
func (w *textWriter) text(s string) {
	s = strings.ReplaceAll(s, " ", " ")
	if w.pre > 0 {
		lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
		for i, l := range lines {
			if i > 0 {
				if w.hasContent {
					w.hardBreak()
				}
			}
			if l != "" {
				w.write(l)
			}
		}
		return
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		if s != "" && w.hasContent && !w.atLineStart {
			w.spacePending = true
		}
		return
	}
	if isSpace(s[0]) && w.hasContent && w.pendingNL == 0 {
		w.spacePending = true
	}
	w.write(strings.Join(fields, " "))
	if isSpace(s[len(s)-1]) {
		w.spacePending = true
	}
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// hasImageAlt reports whether n contains an image with alt text (which the
// text part shows).
func hasImageAlt(n *html.Node) bool {
	if n.Type == html.ElementNode && n.DataAtom == atom.Img {
		if alt, _ := attr(n, "alt"); strings.TrimSpace(alt) != "" {
			return true
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasImageAlt(c) {
			return true
		}
	}
	return false
}

func (w *textWriter) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.walk(c)
	}
}

func (w *textWriter) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		w.text(n.Data)
		return
	case html.DocumentNode:
		w.children(n)
		return
	case html.ElementNode:
	default:
		return
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Title, atom.Noscript, atom.Template, atom.Svg, atom.Object, atom.Iframe, atom.Select, atom.Button:
		return
	case atom.Br:
		w.hardBreak()
		return
	case atom.Hr:
		w.breakLine(2)
		w.write("----------")
		w.breakLine(2)
		return
	case atom.Img:
		if alt, ok := attr(n, "alt"); ok {
			if alt = strings.TrimSpace(alt); alt != "" {
				w.write("[" + alt + "]")
			}
		}
		return
	case atom.A:
		w.link(n)
		return
	case atom.Blockquote:
		w.breakLine(2)
		w.quote++
		w.children(n)
		w.breakLine(2)
		w.quote--
		return
	case atom.Pre:
		w.breakLine(2)
		w.pre++
		w.children(n)
		w.pre--
		w.breakLine(2)
		return
	case atom.Ul, atom.Ol:
		l := &listCtx{ordered: n.DataAtom == atom.Ol}
		if l.ordered {
			if s, ok := attr(n, "start"); ok {
				if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
					l.n = v - 1
				}
			}
		}
		if len(w.lists) == 0 {
			w.breakLine(2)
		} else {
			w.breakLine(1)
		}
		w.lists = append(w.lists, l)
		w.children(n)
		w.lists = w.lists[:len(w.lists)-1]
		if len(w.lists) == 0 {
			w.breakLine(2)
		} else {
			w.breakLine(1)
		}
		return
	case atom.Li:
		bullet := "- "
		if len(w.lists) > 0 {
			l := w.lists[len(w.lists)-1]
			if l.ordered {
				l.n++
				bullet = strconv.Itoa(l.n) + ". "
			}
		}
		w.breakLine(1)
		w.indents = append(w.indents, len(bullet))
		w.bullet = bullet
		w.children(n)
		w.bullet = ""
		w.indents = w.indents[:len(w.indents)-1]
		w.breakLine(1)
		return
	case atom.Td, atom.Th:
		if n.PrevSibling != nil && w.hasContent && w.pendingNL == 0 {
			w.spacePending = true
		}
		w.children(n)
		if w.hasContent && w.pendingNL == 0 {
			w.spacePending = true
		}
		return
	case atom.Tr:
		w.breakLine(1)
		w.children(n)
		w.breakLine(1)
		return
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Table, atom.Dl, atom.Figure, atom.Address:
		w.breakLine(2)
		w.children(n)
		w.breakLine(2)
		return
	case atom.Div, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Main, atom.Nav, atom.Aside,
		atom.Dt, atom.Dd, atom.Center, atom.Form, atom.Fieldset, atom.Caption, atom.Tbody, atom.Thead, atom.Tfoot:
		_, sig := attr(n, "data-mc-signature")
		if !sig {
			_, sig = attr(n, "data-signature") // older web clients
		}
		if sig && nodeText(n) == "" && !hasImageAlt(n) {
			// Emptied by the user: no signature, so no separator either.
			return
		}
		if sig {
			w.breakLine(2)
			w.write("-- ")
			w.hardBreak()
			w.children(n)
			w.breakLine(2)
			return
		}
		w.breakLine(1)
		w.children(n)
		w.breakLine(1)
		return
	}
	w.children(n)
}

func (w *textWriter) link(n *html.Node) {
	href, _ := attr(n, "href")
	href = strings.TrimSpace(href)
	label := nodeText(n)
	// Render the children (keeps images' alt text and formatting).
	w.children(n)
	lower := strings.ToLower(href)
	switch {
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		if label == "" || (label != href && !strings.Contains(label, href) && strings.TrimSuffix(href, "/") != strings.TrimSuffix(label, "/")) {
			w.spacePending = label != ""
			w.write("<" + href + ">")
		}
	case strings.HasPrefix(lower, "mailto:"):
		addr := href[len("mailto:"):]
		if i := strings.IndexByte(addr, '?'); i >= 0 {
			addr = addr[:i]
		}
		if label == "" || (!strings.EqualFold(label, addr) && !strings.Contains(strings.ToLower(label), strings.ToLower(addr))) {
			w.spacePending = label != ""
			w.write("<" + addr + ">")
		}
	}
}

func (w *textWriter) finish() string {
	lines := strings.Split(w.out.String(), "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(strings.ReplaceAll(l, ">", "")) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	s := strings.Join(out, "\n")
	s = strings.Trim(s, "\n")
	// Restore the conventional "-- " signature separator.
	s = strings.ReplaceAll("\n"+s, "\n--\n", "\n-- \n")[1:]
	return s
}
