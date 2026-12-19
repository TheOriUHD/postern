package automation

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"postern/hub/internal/mail/mailapi"
)

// Thunderbird: msgFilterRules.dat (ImapMail/<server>/ or Mail/<account>/ in
// the profile folder) and prefs.js (signatures of the identities).

// Thunderbird filter types (nsMsgFilterType, a bit set).
const (
	tbInbox        = 1
	tbManual       = 16
	tbPostPlugin   = 32
	tbPostOutgoing = 64
	tbPeriodic     = 256
)

type tbLine struct{ key, value string }

var tbLineRe = regexp.MustCompile(`^([A-Za-z]+)="(.*)"\s*$`)

// tbUnescape undoes the file's escaping of quotes and backslashes.
func tbUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func parseThunderbirdFilters(content string) (*parsedImport, error) {
	var lines []tbLine
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		m := tbLineRe.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		lines = append(lines, tbLine{key: m[1], value: tbUnescape(m[2])})
	}
	out := &parsedImport{}
	var cur *tbFilter
	var filters []*tbFilter
	sawHeader := false
	for _, l := range lines {
		switch l.key {
		case "version", "logging":
			sawHeader = true
		case "name":
			cur = &tbFilter{name: l.value, enabled: true}
			filters = append(filters, cur)
		default:
			if cur == nil {
				continue
			}
			switch l.key {
			case "enabled":
				cur.enabled = l.value == "yes"
			case "type":
				cur.typ, _ = strconv.Atoi(l.value)
			case "action":
				cur.actions = append(cur.actions, tbAction{name: l.value})
			case "actionValue":
				if n := len(cur.actions); n > 0 {
					cur.actions[n-1].value = l.value
				}
			case "condition":
				cur.condition = l.value
			}
		}
	}
	if !sawHeader && len(filters) == 0 {
		return nil, errors.New("This isn't a readable Thunderbird filter file (msgFilterRules.dat)")
	}
	for _, tf := range filters {
		out.Filters = append(out.Filters, tf.toFilter())
	}
	if len(filters) == 0 {
		out.Warnings = append(out.Warnings, importWarning{Message: "The file has no filters"})
	}
	return out, nil
}

type tbAction struct{ name, value string }

type tbFilter struct {
	name      string
	enabled   bool
	typ       int
	actions   []tbAction
	condition string
}

func (tf *tbFilter) toFilter() *importedFilter {
	f := &importedFilter{Name: tf.name, Enabled: tf.enabled, Match: mailapi.RuleMatchAll}
	if !tf.enabled {
		f.warn("It's turned off in Thunderbird, so it's imported turned off")
	}
	switch {
	case tf.typ&(tbInbox|tbPostPlugin) != 0:
		f.Trigger = mailapi.TriggerNewMail
	case tf.typ&tbPostOutgoing != 0:
		f.Trigger = mailapi.TriggerSend
	case tf.typ&tbPeriodic != 0:
		f.Trigger = mailapi.TriggerPeriodic
	case tf.typ&tbManual != 0:
		f.Trigger = mailapi.TriggerManual
	default:
		f.Trigger = mailapi.TriggerNewMail
	}
	if err := tbConditions(tf.condition, f); err != nil {
		f.Skip = err.Error()
		return f
	}
	if f.Trigger == mailapi.TriggerNewMail || f.Trigger == mailapi.TriggerSend {
		for _, c := range f.Conditions {
			if c.Kind == mailapi.CondAge && c.Op == "older" {
				f.Trigger = mailapi.TriggerPeriodic
				f.warn("It checks the age of mail, so it runs every hour on your Inbox instead of when mail arrives")
				break
			}
		}
	}
	for _, a := range tf.actions {
		tbApplyAction(a, f)
	}
	if !f.hasAction() {
		f.Skip = "Nothing in it that Postern can do"
	}
	return f
}

var tbTermSplitRe = regexp.MustCompile(`\)\s+(AND|OR)\s+\(`)

// tbConditions parses "AND (from,contains,x) AND (subject,is,y)", "OR (…)"
// or "ALL".
func tbConditions(cond string, f *importedFilter) error {
	cond = strings.TrimSpace(cond)
	if cond == "" || strings.EqualFold(cond, "ALL") {
		return nil
	}
	if strings.HasPrefix(cond, "OR ") {
		f.Match = mailapi.RuleMatchAny
	}
	cond = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(cond, "AND "), "OR "))
	if !strings.HasPrefix(cond, "(") || !strings.HasSuffix(cond, ")") {
		return errors.New("Its conditions can't be read")
	}
	inner := cond[1 : len(cond)-1]
	ops := tbTermSplitRe.FindAllStringSubmatch(inner, -1)
	for _, m := range ops {
		if m[1] == "OR" {
			f.Match = mailapi.RuleMatchAny
		}
	}
	for _, term := range tbTermSplitRe.Split(inner, -1) {
		if err := tbTerm(term, f); err != nil {
			return err
		}
	}
	return nil
}

// tbTerm adds one "(attrib,op,value)" term (without the parentheses).
func tbTerm(term string, f *importedFilter) error {
	attrib, rest := "", term
	if strings.HasPrefix(rest, `"`) {
		end := strings.Index(rest[1:], `"`)
		if end < 0 {
			return errors.New("Its conditions can't be read")
		}
		attrib = rest[1 : end+1]
		rest = strings.TrimPrefix(rest[end+2:], ",")
		attrib = "\x00" + attrib // a custom header
	} else {
		i := strings.IndexByte(rest, ',')
		if i < 0 {
			return errors.New("Its conditions can't be read")
		}
		attrib, rest = strings.ToLower(strings.TrimSpace(rest[:i])), rest[i+1:]
	}
	op, value, ok := strings.Cut(rest, ",")
	if !ok {
		return errors.New("Its conditions can't be read")
	}
	op = strings.ToLower(strings.TrimSpace(op))
	anyOf := f.Match == mailapi.RuleMatchAny
	// drop: a condition Postern can't check. Left out of an "any of" filter
	// it matches less; left out of an "all of" filter it would match more,
	// so the filter is skipped.
	drop := func(what string) error {
		if anyOf {
			f.warn("The condition %q was left out", what)
			return nil
		}
		return fmt.Errorf("Postern can't check the condition %q", what)
	}
	label := strings.TrimPrefix(attrib, "\x00") + " " + op + " " + value
	add := func(c mailapi.RuleCondition) { f.Conditions = append(f.Conditions, c) }
	exception := func(c mailapi.RuleCondition) error {
		if anyOf {
			return drop(label)
		}
		f.Exceptions = append(f.Exceptions, c)
		return nil
	}
	textual := func(kind, part string) error {
		mk := func(o, v string) mailapi.RuleCondition {
			if kind == mailapi.CondAddress {
				return addrCond(part, o, v)
			}
			return textCond(part, o, v)
		}
		switch op {
		case "contains":
			add(mk("contains", value))
		case "doesn't contain":
			add(mk("not_contains", value))
		case "is":
			if kind == mailapi.CondAddress && !strings.Contains(value, "@") {
				add(mk("contains", value))
			} else {
				add(mk("equals", value))
			}
		case "isn't":
			return exception(mk("equals", value))
		case "begins with":
			if kind == mailapi.CondAddress {
				add(mk("regex", "^"+regexp.QuoteMeta(value)))
			} else {
				add(mk("starts_with", value))
			}
		case "ends with":
			if kind == mailapi.CondAddress {
				add(mk("regex", regexp.QuoteMeta(value)+"$"))
			} else {
				add(mk("ends_with", value))
			}
		case "matches", "matches regex":
			add(mk("regex", value))
		default:
			return drop(label)
		}
		return nil
	}
	switch {
	case strings.HasPrefix(attrib, "\x00"):
		h := attrib[1:]
		switch op {
		case "contains":
			add(headerCond(h, "contains", value))
		case "is":
			add(headerCond(h, "equals", value))
		case "doesn't contain":
			return exception(headerCond(h, "contains", value))
		case "isn't":
			return exception(headerCond(h, "equals", value))
		case "begins with":
			add(headerCond(h, "regex", "^"+regexp.QuoteMeta(value)))
		case "ends with":
			add(headerCond(h, "regex", regexp.QuoteMeta(value)+"$"))
		default:
			return drop(label)
		}
	case attrib == "from":
		return textual(mailapi.CondAddress, "from")
	case attrib == "to":
		return textual(mailapi.CondAddress, "to")
	case attrib == "cc":
		return textual(mailapi.CondAddress, "cc")
	case attrib == "to or cc", attrib == "all addresses":
		return textual(mailapi.CondAddress, "any_recipient")
	case attrib == "subject":
		return textual(mailapi.CondText, "subject")
	case attrib == "body":
		return textual(mailapi.CondText, "body")
	case attrib == "age in days":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > 1000 {
			return drop(label)
		}
		switch op {
		case "is greater than":
			add(mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: n, Unit: "days"})
		case "is less than":
			add(mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "newer", Count: n, Unit: "days"})
		default:
			return drop(label)
		}
	case attrib == "size":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 {
			return drop(label)
		}
		switch op {
		case "is greater than":
			add(mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "gt", KB: n})
		case "is less than":
			add(mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "lt", KB: n})
		default:
			return drop(label)
		}
	case attrib == "date":
		d, err := time.Parse("2-Jan-2006", strings.TrimSpace(value))
		if err != nil {
			return drop(label)
		}
		switch op {
		case "is":
			add(mailapi.RuleCondition{Kind: mailapi.CondDateRange, From: d.Format(time.DateOnly), To: d.Format(time.DateOnly)})
		case "is before":
			add(mailapi.RuleCondition{Kind: mailapi.CondDateRange, To: d.AddDate(0, 0, -1).Format(time.DateOnly)})
		case "is after":
			add(mailapi.RuleCondition{Kind: mailapi.CondDateRange, From: d.AddDate(0, 0, 1).Format(time.DateOnly)})
		default:
			return drop(label)
		}
	case attrib == "has attachment status":
		v := strings.ToLower(strings.TrimSpace(value))
		has := v == "true" || v == "yes" || v == "1" || strings.Contains(v, "has")
		if op == "isn't" {
			has = !has
		}
		add(mailapi.RuleCondition{Kind: mailapi.CondHasAttachments, Flag: has})
	default:
		return drop(label)
	}
	return nil
}

// tbFolderPath turns a Thunderbird folder URI into a folder path
// ("imap://alice%40example.com@imap.example.com/INBOX/Clients" →
// "INBOX/Clients"); local folders give "".
func tbFolderPath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return "", false
	}
	if strings.EqualFold(u.Host, "Local Folders") || strings.HasPrefix(strings.ToLower(u.Host), "local%20folders") {
		return "", false
	}
	p := strings.Trim(u.Path, "/")
	return p, p != ""
}

func tbApplyAction(a tbAction, f *importedFilter) {
	switch strings.ToLower(a.name) {
	case "move to folder", "copy to folder":
		p, ok := tbFolderPath(a.value)
		if !ok {
			f.warn("“%s” into a Local Folders folder was left out (it isn't in your mailbox)", a.name)
			return
		}
		if strings.EqualFold(a.name, "move to folder") && f.MoveTo == "" {
			f.MoveTo = p
		} else {
			f.CopyTo = append(f.CopyTo, p)
		}
	case "mark read":
		f.Actions.MarkRead = true
	case "mark unread":
		f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepMarkUnread})
	case "mark flagged":
		f.Actions.Flag = true
	case "delete":
		f.Actions.Trash = true
	case "junkscore":
		if strings.TrimSpace(a.value) == "100" {
			f.Actions.Spam = true
		} else {
			f.warn("Marking mail as not junk was left out")
		}
	case "forward":
		if v := strings.TrimSpace(a.value); v != "" {
			f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepForward, To: []string{v}})
		}
	case "stop execution":
		f.Stop = true
	case "addtag", "label":
		f.warn("Adding the tag %q was left out: add a Postern tag to the rule yourself", a.value)
	case "change priority":
		f.warn("Changing the priority was left out")
	case "reply with template":
		f.warn("Replying with a template was left out")
	default:
		f.warn("The action “%s” was left out", a.name)
	}
}

// ─── prefs.js: signatures ───

var prefLineRe = regexp.MustCompile(`user_pref\(\s*"((?:[^"\\]|\\.)*)"\s*,\s*("(?:[^"\\]|\\.)*"|true|false|-?\d+)\s*\)\s*;`)

// jsString decodes a JavaScript string literal (with its quotes).
func jsString(lit string) string {
	s := lit[1 : len(lit)-1]
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			if i+4 < len(s) {
				if n, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
					r := rune(n)
					// a surrogate pair
					if r >= 0xD800 && r < 0xDC00 && i+10 < len(s) && s[i+5] == '\\' && s[i+6] == 'u' {
						if lo, err := strconv.ParseUint(s[i+7:i+11], 16, 32); err == nil && lo >= 0xDC00 && lo < 0xE000 {
							r = (r-0xD800)<<10 + (rune(lo) - 0xDC00) + 0x10000
							i += 6
						}
					}
					var buf [4]byte
					b.Write(buf[:utf8.EncodeRune(buf[:], r)])
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		case 'x':
			if i+2 < len(s) {
				if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
					var buf [4]byte
					b.Write(buf[:utf8.EncodeRune(buf[:], rune(n))])
					i += 2
					continue
				}
			}
			b.WriteByte('x')
		default:
			b.WriteByte(s[i]) // \" \' \\ \/
		}
	}
	return b.String()
}

func parseThunderbirdPrefs(content string) (*parsedImport, error) {
	type ident struct {
		email, name, sig, file string
		html, attach           bool
	}
	ids := map[string]*ident{}
	found := false
	for _, m := range prefLineRe.FindAllStringSubmatch(content, -1) {
		found = true
		key := jsString(`"` + m[1] + `"`)
		if !strings.HasPrefix(key, "mail.identity.") {
			continue
		}
		rest := strings.TrimPrefix(key, "mail.identity.")
		id, field, ok := strings.Cut(rest, ".")
		if !ok {
			continue
		}
		it := ids[id]
		if it == nil {
			it = &ident{}
			ids[id] = it
		}
		val := m[2]
		str := ""
		if strings.HasPrefix(val, `"`) {
			str = jsString(val)
		}
		switch field {
		case "useremail":
			it.email = strings.TrimSpace(str)
		case "fullName":
			it.name = strings.TrimSpace(str)
		case "htmlSigText":
			it.sig = str
		case "htmlSigFormat":
			it.html = val == "true"
		case "attach_signature":
			it.attach = val == "true"
		case "sig_file":
			it.file = str
		}
	}
	if !found {
		return nil, errors.New("This isn't a readable Thunderbird prefs.js")
	}
	out := &parsedImport{}
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		it := ids[k]
		if it.email == "" {
			continue
		}
		if it.attach && it.file != "" {
			out.Warnings = append(out.Warnings, importWarning{Name: it.email,
				Message: "The signature is kept in a file (" + it.file + "); paste it into the identity's signature yourself"})
			continue
		}
		sig := strings.TrimSpace(it.sig)
		if sig == "" {
			continue
		}
		if !it.html {
			sig = textToHTML(sig)
		}
		out.Signatures = append(out.Signatures, importSignature{Email: it.email, Name: it.name, HTML: sig})
	}
	if len(out.Signatures) == 0 && len(out.Warnings) == 0 {
		out.Warnings = append(out.Warnings, importWarning{Message: "No signatures were found"})
	}
	return out, nil
}
