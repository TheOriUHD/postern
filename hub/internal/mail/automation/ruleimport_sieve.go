package automation

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"postern/hub/internal/mail/mailapi"
)

// Sieve scripts (RFC 5228 and the common extensions fileinto, copy,
// imap4flags, envelope, regex, body, vacation): each if / elsif / else
// branch becomes a rule. A branch only runs when the earlier ones of its if
// did not: the earlier tests become exceptions where that can be said.

// ─── tokens ───

type sieveTokKind int

const (
	stIdent sieveTokKind = iota
	stTag                // :contains
	stString
	stNumber
	stPunct // [ ] ( ) { } , ;
	stEOF
)

type sieveTok struct {
	kind sieveTokKind
	s    string
	n    int64
	line int
	// comment is the last comment line before the token (rule names).
	comment string
}

func sieveLex(src string) ([]sieveTok, error) {
	var out []sieveTok
	i, line := 0, 1
	comment := ""
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				j = len(src) - i
			}
			comment = strings.TrimSpace(src[i+1 : i+j])
			i += j
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				return nil, fmt.Errorf("line %d: a comment isn't closed", line)
			}
			line += strings.Count(src[i:i+2+j], "\n")
			i += j + 4
		case c == '"':
			var b strings.Builder
			j := i + 1
			for ; j < len(src) && src[j] != '"'; j++ {
				if src[j] == '\\' && j+1 < len(src) {
					j++
				}
				if src[j] == '\n' {
					line++
				}
				b.WriteByte(src[j])
			}
			if j >= len(src) {
				return nil, fmt.Errorf("line %d: a string isn't closed", line)
			}
			out = append(out, sieveTok{kind: stString, s: b.String(), line: line, comment: comment})
			comment = ""
			i = j + 1
		case strings.HasPrefix(src[i:], "text:"):
			// multi-line string: up to a line with a single "."
			nl := strings.IndexByte(src[i:], '\n')
			if nl < 0 {
				return nil, fmt.Errorf("line %d: text: isn't closed", line)
			}
			rest := src[i+nl+1:]
			var b strings.Builder
			end := -1
			pos := 0
			for pos <= len(rest) {
				k := strings.IndexByte(rest[pos:], '\n')
				var l string
				if k < 0 {
					l = rest[pos:]
				} else {
					l = rest[pos : pos+k]
				}
				if strings.TrimRight(l, "\r") == "." {
					end = pos + len(l)
					break
				}
				l = strings.TrimRight(l, "\r")
				if strings.HasPrefix(l, "..") {
					l = l[1:]
				}
				b.WriteString(l + "\n")
				if k < 0 {
					break
				}
				pos += k + 1
			}
			if end < 0 {
				return nil, fmt.Errorf("line %d: text: isn't closed", line)
			}
			line += strings.Count(src[i:i+nl+1+end], "\n")
			out = append(out, sieveTok{kind: stString, s: b.String(), line: line, comment: comment})
			comment = ""
			i += nl + 1 + end
		case c == ':':
			j := i + 1
			for j < len(src) && (isSieveIdent(rune(src[j]))) {
				j++
			}
			out = append(out, sieveTok{kind: stTag, s: strings.ToLower(src[i+1 : j]), line: line, comment: comment})
			comment = ""
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(src) && src[j] >= '0' && src[j] <= '9' {
				j++
			}
			n, _ := strconv.ParseInt(src[i:j], 10, 64)
			if j < len(src) {
				switch src[j] {
				case 'K', 'k':
					n *= 1 << 10
					j++
				case 'M', 'm':
					n *= 1 << 20
					j++
				case 'G', 'g':
					n *= 1 << 30
					j++
				}
			}
			out = append(out, sieveTok{kind: stNumber, n: n, line: line, comment: comment})
			comment = ""
			i = j
		case strings.ContainsRune("[](){},;", rune(c)):
			out = append(out, sieveTok{kind: stPunct, s: string(c), line: line, comment: comment})
			comment = ""
			i++
		case isSieveIdent(rune(c)):
			j := i
			for j < len(src) && isSieveIdent(rune(src[j])) {
				j++
			}
			out = append(out, sieveTok{kind: stIdent, s: strings.ToLower(src[i:j]), line: line, comment: comment})
			comment = ""
			i = j
		default:
			return nil, fmt.Errorf("line %d: unexpected %q", line, string(c))
		}
	}
	out = append(out, sieveTok{kind: stEOF, line: line})
	return out, nil
}

func isSieveIdent(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// ─── syntax tree ───

type sieveArg struct {
	tag     string
	strs    []string
	num     int64
	isNum   bool
	isStr   bool
	isList  bool
	singleS string
}

type sieveTest struct {
	name  string
	args  []sieveArg
	tests []*sieveTest
}

type sieveCmd struct {
	name    string
	args    []sieveArg
	test    *sieveTest
	block   []*sieveCmd
	line    int
	comment string
}

type sieveParser struct {
	toks []sieveTok
	pos  int
}

func (p *sieveParser) peek() sieveTok { return p.toks[p.pos] }
func (p *sieveParser) next() sieveTok {
	t := p.toks[p.pos]
	if t.kind != stEOF {
		p.pos++
	}
	return t
}

func (p *sieveParser) punct(s string) bool {
	if t := p.peek(); t.kind == stPunct && t.s == s {
		p.pos++
		return true
	}
	return false
}

func (p *sieveParser) commands(inBlock bool) ([]*sieveCmd, error) {
	var out []*sieveCmd
	for {
		t := p.peek()
		if t.kind == stEOF {
			if inBlock {
				return nil, fmt.Errorf("line %d: a block isn't closed", t.line)
			}
			return out, nil
		}
		if inBlock && t.kind == stPunct && t.s == "}" {
			p.pos++
			return out, nil
		}
		if t.kind != stIdent {
			return nil, fmt.Errorf("line %d: expected a command", t.line)
		}
		p.pos++
		cmd := &sieveCmd{name: t.s, line: t.line, comment: t.comment}
		args, err := p.arguments()
		if err != nil {
			return nil, err
		}
		cmd.args = args
		if cmd.name == "if" || cmd.name == "elsif" {
			if cmd.test, err = p.test(); err != nil {
				return nil, err
			}
		}
		switch {
		case p.punct(";"):
		case p.punct("{"):
			if cmd.block, err = p.commands(true); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("line %d: expected ; after %s", p.peek().line, cmd.name)
		}
		out = append(out, cmd)
	}
}

func (p *sieveParser) arguments() ([]sieveArg, error) {
	var out []sieveArg
	for {
		t := p.peek()
		switch {
		case t.kind == stTag:
			p.pos++
			out = append(out, sieveArg{tag: t.s})
		case t.kind == stNumber:
			p.pos++
			out = append(out, sieveArg{num: t.n, isNum: true})
		case t.kind == stString:
			p.pos++
			out = append(out, sieveArg{strs: []string{t.s}, isStr: true, singleS: t.s})
		case t.kind == stPunct && t.s == "[":
			p.pos++
			var list []string
			for {
				st := p.next()
				if st.kind != stString {
					return nil, fmt.Errorf("line %d: expected a string in a list", st.line)
				}
				list = append(list, st.s)
				if p.punct(",") {
					continue
				}
				if p.punct("]") {
					break
				}
				return nil, fmt.Errorf("line %d: expected , or ]", p.peek().line)
			}
			out = append(out, sieveArg{strs: list, isStr: true, isList: true})
		default:
			return out, nil
		}
	}
}

func (p *sieveParser) test() (*sieveTest, error) {
	t := p.next()
	if t.kind != stIdent {
		return nil, fmt.Errorf("line %d: expected a test", t.line)
	}
	st := &sieveTest{name: t.s}
	args, err := p.arguments()
	if err != nil {
		return nil, err
	}
	st.args = args
	switch {
	case p.punct("("):
		for {
			sub, err := p.test()
			if err != nil {
				return nil, err
			}
			st.tests = append(st.tests, sub)
			if p.punct(",") {
				continue
			}
			if p.punct(")") {
				break
			}
			return nil, fmt.Errorf("line %d: expected , or )", p.peek().line)
		}
	case st.name == "not":
		sub, err := p.test()
		if err != nil {
			return nil, err
		}
		st.tests = []*sieveTest{sub}
	}
	return st, nil
}

// ─── to rules ───

// sieveCond is a test turned into conditions: all of / any of a flat list,
// plus exceptions (not … inside an all-of).
type sieveCond struct {
	match string // all | any
	conds []mailapi.RuleCondition
	excs  []mailapi.RuleCondition
	never bool // "false"
}

var errSieveComplex = errors.New("Its conditions mix “all of” and “any of” in a way Postern rules can't express")

func parseSieveScript(content string) (*parsedImport, error) {
	toks, err := sieveLex(content)
	if err != nil {
		return nil, fmt.Errorf("The Sieve script can't be read: %v", err)
	}
	p := &sieveParser{toks: toks}
	cmds, err := p.commands(false)
	if err != nil {
		return nil, fmt.Errorf("The Sieve script can't be read: %v", err)
	}
	out := &parsedImport{}
	n := 0
	var prev []sieveCond // earlier branches of the current if
	for _, c := range cmds {
		switch c.name {
		case "require":
			continue
		case "if":
			prev = nil
		case "elsif", "else":
			if prev == nil {
				return nil, fmt.Errorf("The Sieve script can't be read: line %d: %s without if", c.line, c.name)
			}
		default:
			prev = nil
			n++
			f := &importedFilter{Name: fmt.Sprintf("Sieve rule %d", n), Enabled: true, Trigger: mailapi.TriggerNewMail}
			switch c.name {
			case "keep", "stop", "discard", "fileinto", "redirect", "addflag", "setflag":
				f.Skip = "It applies to all mail"
			case "vacation":
				f.Skip = "Out-of-office replies (vacation) are set under Settings → Out of office"
			default:
				f.Skip = fmt.Sprintf("The Sieve command “%s” isn't supported", c.name)
			}
			out.Filters = append(out.Filters, f)
			continue
		}
		n++
		f := sieveBranch(n, c, prev)
		out.Filters = append(out.Filters, f)
		var sc sieveCond
		if c.test != nil {
			sc, err = sieveTestConds(c.test, f)
		}
		if c.name == "else" || err != nil {
			prev = append(prev, sieveCond{never: true})
		} else {
			prev = append(prev, sc)
		}
		err = nil
	}
	return out, nil
}

// sieveName: a Roundcube-style "# rule:[Name]" comment, or a numbered name.
var sieveRuleNameRe = regexp.MustCompile(`^rule:\s*\[(.*)\]\s*$`)

func sieveBranch(n int, c *sieveCmd, prev []sieveCond) *importedFilter {
	f := &importedFilter{Enabled: true, Trigger: mailapi.TriggerNewMail, Match: mailapi.RuleMatchAll}
	if m := sieveRuleNameRe.FindStringSubmatch(c.comment); m != nil && strings.TrimSpace(m[1]) != "" {
		f.Name = strings.TrimSpace(m[1])
	} else if c.name == "if" {
		f.Name = fmt.Sprintf("Sieve rule %d", n)
	} else {
		f.Name = fmt.Sprintf("Sieve rule %d (%s)", n, c.name)
	}
	if c.test != nil {
		if c.test.name == "false" && c.name == "if" {
			f.Skip = "It's turned off in the script"
			return f
		}
		sc, err := sieveTestConds(c.test, f)
		if err != nil {
			f.Skip = err.Error()
			return f
		}
		if sc.never {
			f.Skip = "It never matches"
			return f
		}
		f.Match, f.Conditions, f.Exceptions = sc.match, sc.conds, sc.excs
	}
	// Earlier branches of the same if: this one runs only when they didn't
	// match. That is "none of their conditions" when each was a single
	// condition or an any-of.
	for _, p := range prev {
		switch {
		case p.never:
			f.warn("An earlier branch of the same “if” can't be ruled out: this rule may also act on mail that branch handled")
		case p.match == mailapi.RuleMatchAny || len(p.conds) <= 1:
			if len(p.excs) > 0 {
				f.warn("An earlier branch of the same “if” can't be ruled out: this rule may also act on mail that branch handled")
				continue
			}
			f.Exceptions = append(f.Exceptions, p.conds...)
		default:
			f.warn("An earlier branch of the same “if” can't be ruled out: this rule may also act on mail that branch handled")
		}
	}
	if len(f.Conditions) == 0 && len(f.Exceptions) > 0 {
		// "else": everything the earlier branches didn't take, which a rule
		// can only say as "not" of each.
		ok := true
		for _, e := range f.Exceptions {
			if n, can := negate(e); can {
				f.Conditions = append(f.Conditions, n)
			} else {
				ok = false
			}
		}
		if ok {
			f.Exceptions, f.Match = nil, mailapi.RuleMatchAll
		} else {
			f.Conditions = nil
		}
	}
	sieveActions(c.block, f)
	if f.Skip == "" && !f.hasAction() {
		f.Skip = "Nothing in it that Postern can do"
		for _, b := range c.block {
			if b.name == "vacation" {
				f.Skip = "Out-of-office replies (vacation) are set under Settings → Out of office"
			}
		}
	}
	if f.Skip == "" && len(f.Conditions) == 0 && len(f.Exceptions) == 0 {
		f.Skip = "It applies to all mail"
	}
	return f
}

// sieveTestConds flattens a test into one all-of / any-of list.
func sieveTestConds(t *sieveTest, f *importedFilter) (sieveCond, error) {
	switch t.name {
	case "true":
		return sieveCond{match: mailapi.RuleMatchAll}, nil
	case "false":
		return sieveCond{never: true}, nil
	case "allof", "anyof":
		want := mailapi.RuleMatchAll
		if t.name == "anyof" {
			want = mailapi.RuleMatchAny
		}
		out := sieveCond{match: want}
		for _, sub := range t.tests {
			sc, err := sieveTestConds(sub, f)
			if err != nil {
				return out, err
			}
			if sc.never {
				if want == mailapi.RuleMatchAll {
					return sieveCond{never: true}, nil
				}
				continue
			}
			switch {
			case len(sc.excs) > 0 && want == mailapi.RuleMatchAll && len(sc.conds) == 0:
				out.excs = append(out.excs, sc.excs...)
			case len(sc.excs) > 0:
				return out, errSieveComplex
			case len(sc.conds) <= 1 || sc.match == want:
				out.conds = append(out.conds, sc.conds...)
			default:
				return out, errSieveComplex
			}
		}
		return out, nil
	case "not":
		if len(t.tests) != 1 {
			return sieveCond{}, errSieveComplex
		}
		sc, err := sieveTestConds(t.tests[0], f)
		if err != nil {
			return sc, err
		}
		if sc.never {
			return sieveCond{match: mailapi.RuleMatchAll}, nil
		}
		if len(sc.excs) > 0 {
			return sc, errSieveComplex
		}
		if len(sc.conds) == 1 {
			if n, ok := negate(sc.conds[0]); ok {
				return sieveCond{match: mailapi.RuleMatchAll, conds: []mailapi.RuleCondition{n}}, nil
			}
		}
		if sc.match == mailapi.RuleMatchAny || len(sc.conds) == 1 {
			// not anyof(a, b) = none of them
			return sieveCond{match: mailapi.RuleMatchAll, excs: sc.conds}, nil
		}
		// not allof(a, b) = any of (not a, not b)
		out := sieveCond{match: mailapi.RuleMatchAny}
		for _, c := range sc.conds {
			n, ok := negate(c)
			if !ok {
				return out, errSieveComplex
			}
			out.conds = append(out.conds, n)
		}
		return out, nil
	}
	conds, err := sieveLeaf(t, f)
	if err != nil {
		return sieveCond{}, err
	}
	m := mailapi.RuleMatchAll
	if len(conds) > 1 {
		m = mailapi.RuleMatchAny
	}
	return sieveCond{match: m, conds: conds}, nil
}

// sieveMatch reads the match type and comparator of a test.
func sieveMatch(args []sieveArg, f *importedFilter) (match string, rest []sieveArg) {
	match = "is"
	skipNext := false
	for i, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		switch a.tag {
		case "is", "contains", "matches", "regex", "value", "count":
			match = a.tag
		case "comparator":
			if i+1 < len(args) && args[i+1].isStr && strings.EqualFold(args[i+1].singleS, "i;octet") {
				f.warn("Case-sensitive comparisons are imported as case-insensitive")
			}
			skipNext = true
		case "all", "localpart", "domain", "user", "detail", "over", "under", "copy", "mime", "anychild", "raw", "text",
			"content", "create", "flags":
			rest = append(rest, a)
		case "":
			rest = append(rest, a)
		default:
			rest = append(rest, a)
		}
	}
	return match, rest
}

var sieveAddressParts = map[string]string{"from": "from", "to": "to", "cc": "cc", "reply-to": "reply_to", "sender": "from",
	"resent-from": "from", "bcc": "any_recipient"}

// sieveLeaf turns a header / address / envelope / exists / size / body test
// into conditions (several = any of).
func sieveLeaf(t *sieveTest, f *importedFilter) ([]mailapi.RuleCondition, error) {
	match, args := sieveMatch(t.args, f)
	if match == "value" || match == "count" {
		return nil, errors.New("Relational comparisons (:value, :count) aren't supported")
	}
	var strs [][]string
	part := ""
	var num int64
	hasNum := false
	for _, a := range args {
		switch {
		case a.isStr:
			strs = append(strs, a.strs)
		case a.isNum:
			num, hasNum = a.num, true
		case a.tag != "":
			part = a.tag
		}
	}
	textOp := func(v string) (string, string, error) {
		switch match {
		case "is":
			return "equals", v, nil
		case "contains":
			return "contains", v, nil
		case "matches":
			if !strings.ContainsAny(v, "*?") {
				return "equals", strings.ReplaceAll(v, "\\", ""), nil
			}
			if t := strings.Trim(v, "*"); !strings.ContainsAny(t, "*?\\") && strings.HasPrefix(v, "*") && strings.HasSuffix(v, "*") {
				return "contains", t, nil
			}
			return "regex", globToRegex(v), nil
		case "regex":
			return "regex", v, nil
		}
		return "", "", fmt.Errorf("The match type :%s isn't supported", match)
	}
	switch t.name {
	case "exists":
		if len(strs) != 1 {
			return nil, errors.New("An “exists” test can't be read")
		}
		var out []mailapi.RuleCondition
		for _, h := range strs[0] {
			out = append(out, headerCond(h, "exists", ""))
		}
		if len(out) > 1 {
			return nil, errors.New("“exists” with several headers isn't supported")
		}
		return out, nil
	case "size":
		if !hasNum {
			return nil, errors.New("A “size” test can't be read")
		}
		kb := int((num + 1023) / 1024)
		if kb < 1 {
			kb = 1
		}
		op := "gt"
		if part == "under" {
			op = "lt"
		}
		return []mailapi.RuleCondition{{Kind: mailapi.CondSize, Op: op, KB: kb}}, nil
	case "body":
		if len(strs) < 1 {
			return nil, errors.New("A “body” test can't be read")
		}
		var out []mailapi.RuleCondition
		for _, v := range strs[len(strs)-1] {
			op, val, err := textOp(v)
			if err != nil {
				return nil, err
			}
			out = append(out, textCond("body", op, val))
		}
		return out, nil
	case "header", "address", "envelope":
		if len(strs) != 2 {
			return nil, fmt.Errorf("A “%s” test can't be read", t.name)
		}
		if t.name == "envelope" {
			f.warn("Envelope tests are checked against the message's From and To headers")
		}
		var out []mailapi.RuleCondition
		for _, h := range strs[0] {
			lh := strings.ToLower(strings.TrimSpace(h))
			for _, v := range strs[1] {
				c, err := sieveHeaderCond(t.name, lh, h, part, v, textOp)
				if err != nil {
					return nil, err
				}
				out = append(out, c)
			}
		}
		return out, nil
	case "currentdate", "date":
		return nil, errors.New("Date tests aren't supported")
	case "spamtest", "virustest":
		return nil, errors.New("Spam and virus scores aren't supported")
	}
	return nil, fmt.Errorf("The Sieve test “%s” isn't supported", t.name)
}

func sieveHeaderCond(test, lh, h, part, v string, textOp func(string) (string, string, error)) (mailapi.RuleCondition, error) {
	op, val, err := textOp(v)
	if err != nil {
		return mailapi.RuleCondition{}, err
	}
	if test == "envelope" {
		switch lh {
		case "from":
			lh = "from"
		case "to":
			lh = "bcc" // any recipient
		default:
			return mailapi.RuleCondition{}, fmt.Errorf("The envelope part %q isn't supported", h)
		}
	}
	if ap, ok := sieveAddressParts[lh]; ok {
		switch part {
		case "domain":
			if op == "equals" {
				return addrCond(ap, "domain", val), nil
			}
			if op == "regex" {
				return addrCond(ap, "regex", "@"+strings.TrimPrefix(val, "^")), nil
			}
			return addrCond(ap, "contains", "@"+val), nil
		case "localpart", "user":
			if op == "equals" {
				return addrCond(ap, "regex", "^"+regexp.QuoteMeta(val)+"@"), nil
			}
			return addrCond(ap, "contains", val), nil
		}
		if op == "equals" && !strings.Contains(val, "@") {
			op = "contains"
		}
		if op == "equals" || op == "contains" || op == "regex" {
			return addrCond(ap, op, val), nil
		}
		return addrCond(ap, "regex", "^"+regexp.QuoteMeta(val)+"$"), nil
	}
	if lh == "subject" {
		return textCond("subject", op, val), nil
	}
	switch op {
	case "equals":
		return headerCond(h, "equals", val), nil
	case "contains":
		return headerCond(h, "contains", val), nil
	case "regex":
		return headerCond(h, "regex", val), nil
	}
	return headerCond(h, "regex", "^"+regexp.QuoteMeta(val)+"$"), nil
}

// sieveActions maps a branch's commands to actions.
func sieveActions(block []*sieveCmd, f *importedFilter) {
	keep := false
	var files []struct {
		path string
		copy bool
	}
	for _, c := range block {
		hasTag := func(tag string) bool {
			for _, a := range c.args {
				if a.tag == tag {
					return true
				}
			}
			return false
		}
		strArg := func() []string {
			var out []string
			for _, a := range c.args {
				if a.isStr {
					out = append(out, a.strs...)
				}
			}
			return out
		}
		switch c.name {
		case "fileinto":
			if ps := strArg(); len(ps) > 0 {
				files = append(files, struct {
					path string
					copy bool
				}{ps[0], hasTag("copy")})
			}
		case "keep":
			keep = true
		case "discard":
			f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepDelete})
			f.warn("Sieve “discard” throws mail away; it's imported as Move to Trash")
		case "stop":
			f.Stop = true
		case "redirect":
			to := strArg()
			if len(to) == 0 {
				continue
			}
			if hasTag("copy") {
				f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepForward, To: to[:1], AsAttachment: true})
				f.warn("“redirect :copy” is imported as Forward as attachment")
			} else {
				f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepRedirect, To: to[:1]})
			}
		case "addflag", "setflag":
			for _, fl := range strArg() {
				for _, one := range strings.Fields(fl) {
					switch strings.ToLower(one) {
					case `\seen`:
						f.Actions.MarkRead = true
					case `\flagged`:
						f.Actions.Flag = true
					default:
						f.warn("The flag %s was left out", one)
					}
				}
			}
		case "removeflag":
			for _, fl := range strArg() {
				for _, one := range strings.Fields(fl) {
					switch strings.ToLower(one) {
					case `\seen`:
						f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepMarkUnread})
					case `\flagged`:
						f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepUnflag})
					default:
						f.warn("Removing the flag %s was left out", one)
					}
				}
			}
		case "vacation":
			f.warn("The out-of-office reply (vacation) was left out: set it under Settings → Out of office")
		case "reject", "ereject":
			f.warn("Rejecting mail isn't possible in Postern and was left out")
		case "if", "elsif", "else":
			f.warn("A condition inside this rule was left out (nested “if”)")
		case "require":
		default:
			f.warn("The Sieve command “%s” was left out", c.name)
		}
	}
	terminal := false
	for _, st := range f.Steps {
		terminal = terminal || st.Type == mailapi.StepRedirect || st.Type == mailapi.StepDelete
	}
	for i, fi := range files {
		if i == 0 && !fi.copy && !keep && !terminal {
			f.MoveTo = fi.path
			continue
		}
		f.CopyTo = append(f.CopyTo, fi.path)
	}
}
