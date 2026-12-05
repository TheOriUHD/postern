package sanitize

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// CSS handling shared by inline style attributes and <style> blocks.
//
// Every declaration is decoded (CSS escapes, comments), checked against a
// property allow-list and a list of dangerous constructs, its url()
// references are rewritten (cid → attachment URL, remote → proxy or removed)
// and it is re-serialized. Anything that does not look plainly safe is
// dropped rather than repaired.

// allowedProps is the CSS property allow-list (vendor prefixes are stripped
// before the lookup, like bluemonday does).
var allowedProps = buildAllowedProps()

func buildAllowedProps() map[string]bool {
	m := map[string]bool{}
	for _, p := range strings.Fields(`
		color background background-color background-image background-repeat background-position
		background-position-x background-position-y background-size background-clip background-origin
		border border-top border-right border-bottom border-left
		border-color border-top-color border-right-color border-bottom-color border-left-color
		border-style border-top-style border-right-style border-bottom-style border-left-style
		border-width border-top-width border-right-width border-bottom-width border-left-width
		border-radius border-top-left-radius border-top-right-radius border-bottom-left-radius border-bottom-right-radius
		border-collapse border-spacing box-shadow box-sizing caption-side clear display direction empty-cells float
		font font-family font-size font-style font-variant font-weight font-stretch font-feature-settings
		height max-height min-height width max-width min-width
		letter-spacing line-height list-style list-style-type list-style-position
		margin margin-top margin-right margin-bottom margin-left
		padding padding-top padding-right padding-bottom padding-left
		opacity outline outline-color outline-style outline-width outline-offset
		overflow overflow-x overflow-y overflow-wrap word-wrap word-break word-spacing white-space
		position top right bottom left z-index
		table-layout text-align text-align-last text-decoration text-decoration-color text-decoration-line
		text-decoration-style text-indent text-shadow text-transform text-overflow text-size-adjust
		text-underline-position hyphens tab-size unicode-bidi vertical-align visibility
		flex flex-direction flex-wrap flex-flow flex-grow flex-shrink flex-basis order
		justify-content align-items align-self align-content gap row-gap column-gap
		column-count column-gap column-width columns object-fit object-position aspect-ratio
		transform transform-origin cursor mso-line-height-rule
	`) {
		m[p] = true
	}
	return m
}

var vendorPrefixes = []string{"-webkit-", "-moz-", "-ms-", "-o-", "mso-", "-xv-", "-atsc-", "-wap-", "-khtml-", "prince-", "-ah-", "-hp-", "-ro-", "-rim-", "-tc-"}

func baseProperty(prop string) string {
	for _, p := range vendorPrefixes {
		prop = strings.TrimPrefix(prop, p)
	}
	return prop
}

var propNameRe = regexp.MustCompile(`^-?[a-z][a-z0-9-]*$`)

// bannedValueTokens are rejected anywhere in a (lowercased, whitespace-free)
// declaration value.
var bannedValueTokens = []string{
	"expression(", "javascript:", "vbscript:", "livescript:", "behavior", "binding",
	"@import", "image-set(", "element(", "cross-fade(", "paint(", "var(", "attr(", "src(",
	"-o-link", "data:text", "data:application",
}

var positionValues = map[string]bool{"static": true, "relative": true, "inherit": true, "initial": true, "unset": true}

// asciiLower lowercases ASCII letters only, keeping byte offsets stable.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func isCSSSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// decodeCSSEscapes resolves CSS escapes (\6a, \", \\ and escaped newlines).
func decodeCSSEscapes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			break // trailing backslash: drop
		}
		j := i + 1
		if s[j] == '\n' || s[j] == '\r' || s[j] == '\f' {
			i = j
			continue
		}
		if isHex(s[j]) {
			k := j
			for k < len(s) && k-j < 6 && isHex(s[k]) {
				k++
			}
			n, _ := strconv.ParseUint(s[j:k], 16, 32)
			r := rune(n)
			if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
				r = utf8.RuneError
			}
			b.WriteRune(r)
			if k < len(s) && isCSSSpace(s[k]) {
				k++
			}
			i = k - 1
			continue
		}
		// \X → X (multi-byte runes are copied byte by byte by the loop).
		b.WriteByte(s[j])
		i = j
	}
	return b.String()
}

// stripCSSComments removes /* */ comments and the HTML CDO/CDC tokens
// outside strings.
func stripCSSComments(s string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			quote = c
			b.WriteByte(c)
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += end + 3
			b.WriteByte(' ')
		case c == '<' && strings.HasPrefix(s[i:], "<!--"):
			i += 3
		case c == '-' && strings.HasPrefix(s[i:], "-->"):
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// splitTopLevel splits s at sep outside strings and parentheses.
func splitTopLevel(s string, sep byte) []string {
	var out []string
	var quote byte
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// cleanDeclarations sanitizes a declaration list ("a: b; c: d") and returns
// the safe declarations joined with "; " ("" if none survive).
func (st *state) cleanDeclarations(block string) string {
	block = stripCSSComments(block)
	var out []string
	for _, decl := range splitTopLevel(block, ';') {
		prop, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		if p, v, ok := st.cleanDeclaration(prop, val); ok {
			out = append(out, p+": "+v)
		}
	}
	return strings.Join(out, "; ")
}

func (st *state) cleanDeclaration(propRaw, valRaw string) (string, string, bool) {
	prop := strings.TrimSpace(asciiLower(decodeCSSEscapes(propRaw)))
	if !propNameRe.MatchString(prop) || !allowedProps[baseProperty(prop)] {
		return "", "", false
	}
	val := strings.TrimSpace(decodeCSSEscapes(valRaw))
	if val == "" {
		return "", "", false
	}
	important := false
	if low := asciiLower(val); strings.HasSuffix(low, "important") {
		if i := strings.LastIndex(val, "!"); i >= 0 && strings.TrimSpace(low[i+1:]) == "important" {
			important = true
			val = strings.TrimSpace(val[:i])
		}
	}
	if !plainCSSValue(val) {
		return "", "", false
	}
	low := asciiLower(val)
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return -1
		}
		return r
	}, low)
	for _, t := range bannedValueTokens {
		if strings.Contains(compact, t) {
			return "", "", false
		}
	}
	if baseProperty(prop) == "position" && !positionValues[compact] {
		return "", "", false
	}
	if strings.Contains(compact, "url(") {
		var ok bool
		val, ok = st.rewriteCSSURLs(val)
		if !ok {
			return "", "", false
		}
	}
	if important {
		val += " !important"
	}
	return prop, val, true
}

// plainCSSValue rejects values with characters that have no business in a
// simple declaration value (after escape decoding) or unbalanced quotes.
func plainCSSValue(v string) bool {
	var quote byte
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c < 0x20 && c != '\t' {
			return false
		}
		switch c {
		case '\\', '<', '>', '{', '}', ';', 0x7f:
			return false
		case '"', '\'':
			if quote == 0 {
				quote = c
			} else if quote == c {
				quote = 0
			}
		}
	}
	return quote == 0 && utf8.ValidString(v)
}

// rewriteCSSURLs rewrites every url(...) in val. ok is false if any
// reference must be removed (the caller then drops the declaration).
func (st *state) rewriteCSSURLs(val string) (string, bool) {
	low := asciiLower(val)
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(low[i:], "url(")
		if j < 0 {
			b.WriteString(val[i:])
			break
		}
		j += i
		b.WriteString(val[i:j])
		k := j + 4
		for k < len(val) && isCSSSpace(val[k]) {
			k++
		}
		var arg string
		if k < len(val) && (val[k] == '"' || val[k] == '\'') {
			q := val[k]
			end := strings.IndexByte(val[k+1:], q)
			if end < 0 {
				return "", false
			}
			arg = val[k+1 : k+1+end]
			k = k + 1 + end + 1
			for k < len(val) && isCSSSpace(val[k]) {
				k++
			}
			if k >= len(val) || val[k] != ')' {
				return "", false
			}
		} else {
			end := strings.IndexByte(val[k:], ')')
			if end < 0 {
				return "", false
			}
			arg = strings.TrimSpace(val[k : k+end])
			k += end
			if strings.ContainsAny(arg, `"' `) {
				return "", false
			}
		}
		k++ // past ')'
		u, ok := st.resourceURL(arg)
		if !ok || strings.ContainsAny(u, "\"'()\\ \n\r\t<>") {
			return "", false
		}
		b.WriteString(`url("` + u + `")`)
		i = k
	}
	return b.String(), true
}

// cleanStylesheet sanitizes the contents of a <style> element. Only plain
// rules, @media and @supports survive; the result never contains '<'.
func (st *state) cleanStylesheet(css string) string {
	css = stripCSSComments(css)
	out := st.cleanRules(css, 0)
	return strings.ReplaceAll(out, "<", "")
}

func (st *state) cleanRules(s string, depth int) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		for i < len(s) && (isCSSSpace(s[i]) || s[i] == ';' || s[i] == '}') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '@' {
			j := i + 1
			for j < len(s) && (s[j] == '-' || (s[j] >= 'a' && s[j] <= 'z') || (s[j] >= 'A' && s[j] <= 'Z')) {
				j++
			}
			name := asciiLower(s[i+1 : j])
			end, term := scanUntil(s, j, ";{")
			prelude := s[j:end]
			if term != '{' {
				i = end + 1 // statement at-rule (@import, @charset, ...): dropped
				continue
			}
			body, next := readBlock(s, end)
			i = next
			if (name == "media" || name == "supports") && depth < 3 && safeSelector(prelude) {
				if inner := st.cleanRules(body, depth+1); inner != "" {
					b.WriteString("@" + name + " " + strings.TrimSpace(prelude) + "{" + inner + "}")
				}
			}
			continue
		}
		end, term := scanUntil(s, i, "{")
		if term != '{' {
			break
		}
		selector := strings.TrimSpace(s[i:end])
		body, next := readBlock(s, end)
		i = next
		if selector == "" || !safeSelector(selector) {
			continue
		}
		if decls := st.cleanDeclarations(body); decls != "" {
			b.WriteString(selector + "{" + decls + "}")
		}
	}
	return b.String()
}

// scanUntil returns the index of the first byte of stops at or after i
// (outside strings/parentheses) and that byte (0 at end of input).
func scanUntil(s string, i int, stops string) (int, byte) {
	var quote byte
	depth := 0
	for ; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch {
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth > 0 {
				depth--
			}
		case depth == 0 && strings.IndexByte(stops, c) >= 0:
			return i, c
		}
	}
	return len(s), 0
}

// readBlock reads the {...} block starting at s[open] == '{' and returns its
// contents and the index after the closing brace.
func readBlock(s string, open int) (string, int) {
	var quote byte
	depth := 0
	for i := open; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[open+1 : i], i + 1
			}
		}
	}
	if open+1 > len(s) {
		return "", len(s)
	}
	return s[open+1:], len(s)
}

func safeSelector(sel string) bool {
	if strings.ContainsAny(sel, "\\<{};") {
		return false
	}
	low := asciiLower(sel)
	// The web app may draw mail inside a shadow root in its own page: selectors
	// that reach the shadow host or other trees (:host, ::part, ::slotted) would
	// style the app's own element around the message.
	for _, t := range []string{"url(", "expression", "javascript", "@import", ":host", "::part", "::slotted", ":part(", ":slotted(", "/deep/", ">>>", "::shadow"} {
		if strings.Contains(low, t) {
			return false
		}
	}
	return utf8.ValidString(sel)
}
