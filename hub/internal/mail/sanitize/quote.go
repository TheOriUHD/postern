package sanitize

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Quoted history: the sanitizer marks where the trailing quoted history of a
// reply starts, so the apps can fold it behind one toggle. In HTML exactly one
// element gets the attribute data-quote: the quote itself when it is one
// element (Gmail's .gmail_quote, a lone blockquote), otherwise a <div
// data-quote=""> that the sanitizer wraps around the header line ("On …
// wrote:", "Am … schrieb …:", Outlook's From/Sent block) and everything after
// it. Text bodies get the index of the first quoted line (QuoteLine).
//
// Nothing is marked when the quote would be everything there is to see (a
// forward without a note), when the reply is written between the quoted
// parts (only a trailing quote folds), or inside a signature.

// headerKind tells what a quote header introduces.
type headerKind int

const (
	noHeader headerKind = iota
	// wroteHeader ("On … wrote:", "Am … schrieb …:") introduces quoted
	// lines (blockquote, "> " lines): what follows must be quoted.
	wroteHeader
	// blockHeader (Outlook's separator and From/Sent block, forwarded
	// message markers) introduces a quote that is not marked up as one:
	// everything after it belongs to it.
	blockHeader
)

var (
	// "On Tue, 3 Mar 2026 at 10:00, Ann <ann@x.com> wrote:", "Am 3. März 2026
	// um 10:00 schrieb Ann <ann@x.com>:", "Le … a écrit :".
	reWrote = regexp.MustCompile(`(?is)^\s*(on|am|le|el|il|op)\s.{4,500}?\b(wrote|schrieb|a écrit|escribió|ha scritto|schreef)\b[^\n]{0,200}?:\s*$`)
	// Thunderbird's older German form: "Ann <ann@x.com> schrieb am 03.03.2026 um 10:00:".
	reWroteOn = regexp.MustCompile(`(?is)^\s*\S.{0,300}?\b(schrieb am|wrote on)\b.{0,120}?\d.{0,120}?:\s*$`)
	// A bare "Ann <ann@x.com> wrote:" (address or digits, so prose like
	// "my friend wrote:" does not count).
	reWroteBare = regexp.MustCompile(`(?is)^\s*\S[^\n]{0,200}?(@|\d)[^\n]{0,200}?\b(wrote|schrieb)\s*:\s*$`)
	// "-----Original Message-----", "-----Ursprüngliche Nachricht-----".
	reOriginal = regexp.MustCompile(`(?i)^\s*-{2,}\s*(original message|ursprüngliche nachricht|originalnachricht|original-nachricht|message d'origine|mensaje original)\s*-{2,}`)
	// Forwarded messages.
	reForward = regexp.MustCompile(`(?i)^\s*(-{3,}\s*(forwarded message|weitergeleitete nachricht|message transféré)\s*-{3,}|(begin forwarded message|anfang der weitergeleiteten nachricht)\s*:)`)
	// Outlook's header block: "From: … Sent: … To: … Subject: …".
	reFromLine   = regexp.MustCompile(`(?i)^\s*\*?(from|von|de)\s*:\*?\s*\S`)
	reSentLine   = regexp.MustCompile(`(?i)^\s*\*?(sent|gesendet|date|datum|envoyé)\s*:\*?\s*\S`)
	reFromSent   = regexp.MustCompile(`(?is)^\s*(_{5,}\s*)?\*?(from|von)\s*:\*?\s*\S.{0,400}?\b(sent|gesendet|date|datum)\s*:\*?\s*\S`)
	reUnderscore = regexp.MustCompile(`^\s*_{10,}\s*$`)
)

// blockHeaderKind classifies the visible text of an element as a quote header.
func blockHeaderKind(text string) headerKind {
	t := strings.TrimSpace(text)
	if t == "" || len(t) > 1500 {
		return noHeader
	}
	switch {
	case reOriginal.MatchString(t), reForward.MatchString(t), reFromSent.MatchString(t):
		return blockHeader
	case len(t) <= 600 && (reWrote.MatchString(t) || reWroteOn.MatchString(t) || reWroteBare.MatchString(t)):
		return wroteHeader
	}
	return noHeader
}

// ── text bodies ──────────────────────────────────────────────────────────────

// QuoteLine returns the 0-based index of the first line (text split on "\n")
// of the trailing quoted history of a plain-text body: its header line ("On …
// wrote:", "Am … schrieb …:", an Outlook separator or From/Sent block) or the
// first line of a trailing run of "> " lines. -1 when there is none, or when
// it would be all of the text.
func QuoteLine(text string) int {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" || lines[i] == "-- " {
			continue // a signature delimiter never starts the quote
		}
		if kind, n := textHeaderAt(lines, i); kind != noHeader {
			if kind == wroteHeader && !onlyQuotedAfter(lines, i+n) {
				continue // the answer is written between the quoted parts
			}
			if !contentBefore(lines, i) {
				return -1 // a forward without a note: the quote is everything
			}
			return i
		}
		if strings.HasPrefix(l, ">") {
			if onlyQuotedAfter(lines, i) {
				if !contentBefore(lines, i) {
					return -1
				}
				return i
			}
			for i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), ">") {
				i++ // an interleaved quote: skip it
			}
		}
	}
	return -1
}

// textHeaderAt reports a quote header starting at line i and how many lines
// it spans (mail clients wrap a long "On … wrote:" line).
func textHeaderAt(lines []string, i int) (headerKind, int) {
	l := strings.TrimSpace(lines[i])
	if reOriginal.MatchString(l) || reForward.MatchString(l) {
		return blockHeader, 1
	}
	if reUnderscore.MatchString(l) {
		if j := nextNonBlank(lines, i+1); j >= 0 && reFromLine.MatchString(lines[j]) && sentWithin(lines, j) {
			return blockHeader, 1
		}
		return noHeader, 0
	}
	if reFromLine.MatchString(l) && sentWithin(lines, i) {
		return blockHeader, 1
	}
	if strings.HasPrefix(l, ">") {
		return noHeader, 0
	}
	joined := l
	for n := 1; n <= 3 && i+n <= len(lines); n++ {
		if n > 1 {
			next := strings.TrimSpace(lines[i+n-1])
			if next == "" || strings.HasPrefix(next, ">") {
				break
			}
			joined += " " + next
		}
		if len(joined) > 600 {
			break
		}
		if reWrote.MatchString(joined) || reWroteOn.MatchString(joined) || reWroteBare.MatchString(joined) {
			return wroteHeader, n
		}
	}
	return noHeader, 0
}

// sentWithin reports a "Sent:"/"Date:" line among the few lines after a
// "From:" line at i.
func sentWithin(lines []string, i int) bool {
	for j := i + 1; j < len(lines) && j <= i+5; j++ {
		if reSentLine.MatchString(lines[j]) {
			return true
		}
	}
	return false
}

func nextNonBlank(lines []string, i int) int {
	for ; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "" {
			return i
		}
	}
	return -1
}

// onlyQuotedAfter reports whether every non-blank line from i on starts with
// ">" (and there is at least one).
func onlyQuotedAfter(lines []string, i int) bool {
	seen := false
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if !strings.HasPrefix(l, ">") {
			return false
		}
		seen = true
	}
	return seen
}

func contentBefore(lines []string, i int) bool {
	for _, l := range lines[:i] {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}

// ── HTML bodies ──────────────────────────────────────────────────────────────

// quoteCand is a possible start of the quoted history, found before the
// sanitizing walk (which drops the ids and attributes that identify it).
type quoteCand struct {
	start  *html.Node // first node of the quote
	header *html.Node // the header element ("On … wrote:"), or nil
	kind   headerKind
	self   bool // start is the whole quote (gmail_quote): mark it, don't wrap
}

// findQuoteCands lists the candidates in document order.
func findQuoteCands(body *html.Node) []quoteCand {
	var out []quoteCand
	var rec func(n *html.Node) bool
	rec = func(n *html.Node) bool {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.Namespace != "" || dropElements[strings.ToLower(c.Data)] {
				continue
			}
			if isSignature(c) {
				continue
			}
			if cand, ok := quoteCandidate(c); ok {
				out = append(out, cand)
				if len(out) >= 16 {
					return false
				}
				if cand.self || cand.kind == blockHeader {
					continue // a quote's own inner quotes are part of it
				}
			}
			if !rec(c) {
				return false
			}
		}
		return true
	}
	rec(body)
	return out
}

func quoteCandidate(n *html.Node) (quoteCand, bool) {
	cls := " " + strings.ToLower(attr(n, "class")) + " "
	id := strings.ToLower(attr(n, "id"))
	switch {
	case strings.Contains(cls, " gmail_quote ") || strings.Contains(cls, " gmail_quote_container ") ||
		strings.Contains(cls, " yahoo_quoted ") || strings.Contains(cls, " protonmail_quote "):
		return quoteCand{start: n, kind: blockHeader, self: true}, true
	case id == "appendonsend" || id == "divrplyfwdmsg" || id == "mail-editor-reference-message-container" ||
		id == "olk_src_body_section" || strings.Contains(cls, " outlookmessageheader "):
		return quoteCand{start: n, header: n, kind: blockHeader}, true
	case strings.Contains(cls, " moz-cite-prefix "):
		return quoteCand{start: n, header: n, kind: wroteHeader}, true
	case n.DataAtom == atom.Blockquote:
		if h := prevMeaningful(n); h != nil && h.Type == html.ElementNode && blockHeaderKind(visibleText(h)) == wroteHeader {
			return quoteCand{start: h, header: h, kind: wroteHeader}, true
		}
		if strings.EqualFold(attr(n, "type"), "cite") {
			return quoteCand{start: n, kind: wroteHeader, self: true}, true
		}
		return quoteCand{}, false
	}
	if !headerElements[n.DataAtom] {
		return quoteCand{}, false
	}
	switch blockHeaderKind(visibleText(n)) {
	case blockHeader:
		return quoteCand{start: n, header: n, kind: blockHeader}, true
	case wroteHeader:
		return quoteCand{start: n, header: n, kind: wroteHeader}, true
	}
	return quoteCand{}, false
}

// headerElements may hold a quote header line.
var headerElements = map[atom.Atom]bool{
	atom.Div: true, atom.P: true, atom.Span: true, atom.Font: true, atom.Table: true,
	atom.B: true, atom.Strong: true, atom.Section: true, atom.Header: true,
}

// isSignature reports a signature block, which never folds.
func isSignature(n *html.Node) bool {
	cls := " " + strings.ToLower(attr(n, "class")) + " "
	if strings.Contains(cls, " gmail_signature ") || strings.Contains(cls, " moz-signature ") ||
		strings.Contains(cls, " signature ") || strings.EqualFold(attr(n, "data-smartmail"), "gmail_signature") {
		return true
	}
	id := strings.ToLower(attr(n, "id"))
	return id == "signature" || id == "appendonsend_signature" || strings.HasPrefix(id, "x_signature")
}

// markQuote applies the first candidate that is a trailing quote after the
// sanitizing walk: it adds data-quote to one element (wrapping when needed).
func markQuote(body *html.Node, cands []quoteCand) {
	for _, c := range cands {
		if !attached(c.start, body) || (c.header != nil && !attached(c.header, body)) {
			continue
		}
		start := c.start
		if !c.self {
			// "<div><div>On … wrote:</div><blockquote>…</div>": the
			// wrapper starts with the header, so it is the quote.
			for start.Parent != body && prevMeaningful(start) == nil && start.Parent.Type == html.ElementNode {
				start = start.Parent
			}
		}
		if c.self && nextMeaningful(start) != nil {
			continue // more is written after this quote
		}
		if !trailing(start, body) || !prevMeaningfulInBody(start, body) {
			continue
		}
		if c.kind == wroteHeader && c.header != nil && !onlyBlockquotesAfter(c.header, start) {
			continue
		}
		if c.self || nextMeaningful(start) == nil && start.Type == html.ElementNode && start.DataAtom != atom.Span && start.DataAtom != atom.B && start.DataAtom != atom.Strong && start.DataAtom != atom.Font {
			start.Attr = append(start.Attr, html.Attribute{Key: "data-quote", Val: ""})
			return
		}
		wrap := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "data-quote", Val: ""}}}
		parent := start.Parent
		parent.InsertBefore(wrap, start)
		for n := start; n != nil; {
			next := n.NextSibling
			parent.RemoveChild(n)
			wrap.AppendChild(n)
			n = next
		}
		return
	}
	markTextQuote(body)
}

// markTextQuote handles a text body shown as HTML (one pre-wrap text block):
// the quoted lines of its last text node go into a <div data-quote="">.
func markTextQuote(body *html.Node) {
	last := lastMeaningfulText(body)
	if last == nil || last.Parent == nil || last.Parent.Type != html.ElementNode {
		return
	}
	if !strings.Contains(strings.ReplaceAll(strings.ToLower(attr(last.Parent, "style")), " ", ""), "white-space:pre") {
		return
	}
	i := QuoteLine(last.Data)
	if i <= 0 {
		return
	}
	lines := strings.SplitAfter(last.Data, "\n")
	head, tail := strings.Join(lines[:i], ""), strings.Join(lines[i:], "")
	last.Data = head
	wrap := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "data-quote", Val: ""}}}
	wrap.AppendChild(&html.Node{Type: html.TextNode, Data: tail})
	last.Parent.InsertBefore(wrap, last.NextSibling)
}

func lastMeaningfulText(n *html.Node) *html.Node {
	for c := n.LastChild; c != nil; c = c.PrevSibling {
		if c.Type == html.TextNode {
			if strings.TrimSpace(c.Data) != "" {
				return c
			}
			continue
		}
		if c.Type == html.ElementNode {
			if t := lastMeaningfulText(c); t != nil {
				return t
			}
			if meaningful(c) {
				return nil // an image after the text
			}
		}
	}
	return nil
}

// prevMeaningfulInBody reports something visible before n (else a quote
// starting at n would be everything: a forward without a note).
func prevMeaningfulInBody(n, body *html.Node) bool {
	for p := n; p != nil && p != body; p = p.Parent {
		if prevMeaningful(p) != nil {
			return true
		}
	}
	return false
}

func attached(n, root *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p == root {
			return true
		}
	}
	return false
}

// trailing reports that nothing visible follows start at any level up to body.
func trailing(start, body *html.Node) bool {
	for n := start; n != nil && n != body; n = n.Parent {
		if n != start && n.Type == html.ElementNode && n.DataAtom == atom.Blockquote {
			return false // inside a quote of its own
		}
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if n != start && meaningful(s) {
				return false
			}
		}
	}
	return true
}

// onlyBlockquotesAfter checks what follows a "wrote:" header up to the level
// of start: blockquotes (at least one) and nothing else visible.
func onlyBlockquotesAfter(header, start *html.Node) bool {
	quotes := 0
	for n := header; n != nil; n = n.Parent {
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			switch {
			case s.Type == html.ElementNode && s.DataAtom == atom.Blockquote:
				quotes++
			case s.Type == html.ElementNode && onlyBlockquotes(s):
				quotes++
			case meaningful(s):
				return false
			}
		}
		if n == start {
			break
		}
	}
	return quotes > 0
}

// onlyBlockquotes reports an element whose visible content is blockquotes.
func onlyBlockquotes(n *html.Node) bool {
	found := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.ElementNode && c.DataAtom == atom.Blockquote:
			found = true
		case c.Type == html.ElementNode && onlyBlockquotes(c):
			found = true
		case meaningful(c):
			return false
		}
	}
	return found
}

func prevMeaningful(n *html.Node) *html.Node {
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if meaningful(s) {
			return s
		}
	}
	return nil
}

func nextMeaningful(n *html.Node) *html.Node {
	for s := n.NextSibling; s != nil; s = s.NextSibling {
		if meaningful(s) {
			return s
		}
	}
	return nil
}

// meaningful reports visible content: text or an image.
func meaningful(n *html.Node) bool {
	switch n.Type {
	case html.TextNode:
		return strings.TrimSpace(strings.ReplaceAll(n.Data, "\u00a0", " ")) != ""
	case html.ElementNode:
		if n.Namespace != "" || dropElements[strings.ToLower(n.Data)] {
			return false
		}
		if n.DataAtom == atom.Img {
			return true
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if meaningful(c) {
				return true
			}
		}
	}
	return false
}

// visibleText is an element's text with <br> and block ends as line breaks.
func visibleText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(strings.ReplaceAll(n.Data, "\u00a0", " "))
			return
		case html.ElementNode:
			if n.Namespace != "" || dropElements[strings.ToLower(n.Data)] {
				return
			}
			if n.DataAtom == atom.Br {
				b.WriteString("\n")
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
		if n.Type == html.ElementNode && (n.DataAtom == atom.Div || n.DataAtom == atom.P) {
			b.WriteString("\n")
		}
	}
	rec(n)
	return b.String()
}
