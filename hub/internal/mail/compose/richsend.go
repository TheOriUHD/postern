package compose

import (
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"postern/hub/internal/mail/mailapi"
)

// What the Hub does to a rich draft at send (COMPOSE-HTML.md §6): the
// user's text (everything before the signature block, the quote or the
// forward block) gets the identity's compose font and borders on its bare
// tables. The signature and the quote are sent as they are.

// composeFontStyle is the style of the §5 wrapper for an identity ("" when
// it has neither a compose font nor a size).
func composeFontStyle(ident mailapi.Identity) string {
	var decl []string
	if stack, ok := mailapi.ComposeFontStacks[ident.ComposeFont]; ok {
		decl = append(decl, "font-family:"+stack)
	}
	if ident.ComposeFontSize > 0 && mailapi.ValidComposeFontSize(ident.ComposeFontSize) {
		decl = append(decl, "font-size:"+strconv.Itoa(ident.ComposeFontSize)+"px")
	}
	return strings.Join(decl, ";")
}

// prepareRichHTML applies the compose font wrapper and the table styles to
// the user's text of a draft's HTML.
func prepareRichHTML(h string, ident mailapi.Identity) string {
	off := userTextEnd(h)
	if off < 0 {
		// The first marker sits inside another element: cutting there would
		// break the nesting, so the draft goes out as written.
		return h
	}
	body, rest := h[:off], h[off:]
	body = styleTables(body)
	if style := composeFontStyle(ident); style != "" && strings.TrimSpace(body) != "" {
		lead := len(body) - len(strings.TrimLeft(body, " \t\r\n"))
		trail := len(strings.TrimRight(body, " \t\r\n"))
		body = body[:lead] + `<div style="` + attrEscaper.Replace(style) + `">` + body[lead:trail] + `</div>` + body[trail:]
	}
	return body + rest
}

// isTailMarker reports whether a start tag opens the signature block, the
// quoted original or the forward block: the markers draftHtml.ts and
// DraftHTML split a draft at (data-mc-signature / data-signature,
// data-quote / data-mc-tail, class mc-quote / mc-forward / gmail_quote).
func isTailMarker(attrs []xhtml.Attribute) bool {
	for _, a := range attrs {
		switch strings.ToLower(a.Key) {
		case "data-mc-signature", "data-signature", "data-quote", "data-mc-tail":
			return true
		case "class":
			for _, c := range strings.Fields(a.Val) {
				switch c {
				case "mc-quote", "mc-forward", "gmail_quote":
					return true
				}
			}
		}
	}
	return false
}

var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true}

// Elements whose start closes an open <p> (HTML's implied end tag).
var closesP = map[string]bool{"address": true, "article": true, "aside": true, "blockquote": true, "div": true, "dl": true,
	"fieldset": true, "footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"header": true, "hr": true, "main": true, "nav": true, "ol": true, "p": true, "pre": true, "section": true, "table": true, "ul": true}

// userTextEnd returns the byte offset where the user's text ends: the start
// of the first top-level element carrying a tail marker, len(h) when there is
// none, and -1 when the first marker is nested inside another element.
func userTextEnd(h string) int {
	z := xhtml.NewTokenizer(strings.NewReader(h))
	var stack []string
	off := 0
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return len(h)
		}
		raw := len(z.Raw())
		start := off
		off += raw
		switch tt {
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tok := z.Token()
			name := tok.Data
			if len(stack) > 0 && stack[len(stack)-1] == "p" && closesP[name] {
				stack = stack[:len(stack)-1]
			}
			if isTailMarker(tok.Attr) {
				if len(stack) == 0 {
					return start
				}
				return -1
			}
			if tt == xhtml.StartTagToken && !voidElements[name] {
				stack = append(stack, name)
			}
		case xhtml.EndTagToken:
			tok := z.Token()
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i] == tok.Data {
					stack = stack[:i]
					break
				}
			}
		}
	}
}

// attrEscaper escapes a double-quoted attribute value (single quotes, as in
// font stacks, stay as they are).
var attrEscaper = strings.NewReplacer("&", "&amp;", `"`, "&quot;")

const cellStyle = "border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top"

// styleTables gives bare tables visible borders (COMPOSE-HTML.md §6):
// a <table> without a style gets border-collapse, and its cells without a
// border declaration get a border, padding and top alignment after their
// own declarations (text-align stays first). Everything else is copied
// byte for byte.
func styleTables(h string) string {
	if !strings.Contains(strings.ToLower(h), "<table") {
		return h
	}
	z := xhtml.NewTokenizer(strings.NewReader(h))
	var b strings.Builder
	// One entry per open table: whether its cells are styled.
	var tables []bool
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return b.String()
		}
		raw := string(z.Raw())
		switch tt {
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tok := z.Token()
			switch tok.Data {
			case "table":
				bare := attrIndex(tok.Attr, "style") < 0
				if tt == xhtml.StartTagToken {
					tables = append(tables, bare)
				}
				if bare {
					tok.Attr = append(tok.Attr, xhtml.Attribute{Key: "style", Val: "border-collapse:collapse"})
					raw = renderStartTag(tok, tt == xhtml.SelfClosingTagToken)
				}
			case "td", "th":
				if len(tables) > 0 && tables[len(tables)-1] {
					i := attrIndex(tok.Attr, "style")
					cur := ""
					if i >= 0 {
						cur = tok.Attr[i].Val
					}
					if !hasBorderDecl(cur) {
						v := strings.TrimRight(strings.TrimSpace(cur), ";")
						if v != "" {
							v += ";"
						}
						v += cellStyle
						if i >= 0 {
							tok.Attr[i].Val = v
						} else {
							tok.Attr = append(tok.Attr, xhtml.Attribute{Key: "style", Val: v})
						}
						raw = renderStartTag(tok, tt == xhtml.SelfClosingTagToken)
					}
				}
			}
		case xhtml.EndTagToken:
			if name, _ := z.TagName(); string(name) == "table" && len(tables) > 0 {
				tables = tables[:len(tables)-1]
			}
		}
		b.WriteString(raw)
	}
}

func attrIndex(attrs []xhtml.Attribute, key string) int {
	for i, a := range attrs {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return i
		}
	}
	return -1
}

// hasBorderDecl reports whether a style attribute sets a border.
func hasBorderDecl(style string) bool {
	for _, d := range strings.Split(style, ";") {
		k, _, ok := strings.Cut(d, ":")
		if ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(k)), "border") && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(k)), "border-collapse") {
			return true
		}
	}
	return false
}

// renderStartTag writes a start tag with its attributes in their order.
func renderStartTag(tok xhtml.Token, selfClosing bool) string {
	var b strings.Builder
	b.WriteString("<" + tok.Data)
	for _, a := range tok.Attr {
		b.WriteString(" ")
		if a.Namespace != "" {
			b.WriteString(a.Namespace + ":")
		}
		b.WriteString(a.Key + `="` + attrEscaper.Replace(a.Val) + `"`)
	}
	if selfClosing {
		b.WriteString(" /")
	}
	b.WriteString(">")
	return b.String()
}
