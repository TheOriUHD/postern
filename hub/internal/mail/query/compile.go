package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"postern/hub/internal/textfold"
)

// Resolver looks up the user's named objects for operators that refer to
// them. Implementations scope every lookup to one user.
type Resolver interface {
	MailboxIDs(value string) []string     // mailbox: email or id → mailbox ids
	SpaceMailboxIDs(name string) []string // space: name (case-insensitive) → mailbox ids
	TagIDs(name string) []string          // tag: name or slug → tag ids
	FolderIDs(name string) []string       // in:"Folder name" → folder ids matching name or path
}

// Env is the context a query is compiled in.
type Env struct {
	Now      time.Time
	Location *time.Location // for before:/after: dates (nil = UTC)
	Resolver Resolver       // nil = every lookup returns nothing
}

// TimeLayout is the stored timestamp format (store.TimeLayout).
const TimeLayout = "2006-01-02T15:04:05.000Z"

// Compile returns a SQL boolean expression (no leading WHERE) plus positional
// ? args. The expression references the aliases m (mail_messages) and t
// (mail_threads, joined as t.id = m.thread_id). A nil Node compiles to "1".
func Compile(n Node, env Env) (expr string, args []any, err error) {
	if isNil(n) {
		return "1", nil, nil
	}
	if env.Now.IsZero() {
		env.Now = time.Now()
	}
	if env.Location == nil {
		env.Location = time.UTC
	}
	c := &compiler{env: env}
	expr, err = c.node(n)
	if err != nil {
		return "", nil, err
	}
	return expr, c.args, nil
}

func isNil(n Node) bool {
	switch v := n.(type) {
	case nil:
		return true
	case *And:
		return v == nil
	case *Or:
		return v == nil
	case *Not:
		return v == nil
	case *Term:
		return v == nil
	}
	return false
}

type compiler struct {
	env  Env
	args []any
}

func (c *compiler) arg(v any) string {
	c.args = append(c.args, v)
	return "?"
}

func (c *compiler) node(n Node) (string, error) {
	switch v := n.(type) {
	case And:
		return c.and(v.Children)
	case *And:
		return c.and(v.Children)
	case Or:
		return c.or(v.Children)
	case *Or:
		return c.or(v.Children)
	case Not:
		return c.not(v.Child)
	case *Not:
		return c.not(v.Child)
	case Term:
		return c.term(v)
	case *Term:
		return c.term(*v)
	case nil:
		return "1", nil
	}
	return "", fmt.Errorf("query: unsupported node %T", n)
}

func (c *compiler) not(child Node) (string, error) {
	if isNil(child) {
		return "1", nil
	}
	x, err := c.node(child)
	if err != nil {
		return "", err
	}
	return "NOT (" + x + ")", nil
}

// freeText returns the FTS5 expression for a free-text term ("" when the
// term contains nothing the tokenizer would index).
func freeText(n Node) (string, bool) {
	var t Term
	switch v := n.(type) {
	case Term:
		t = v
	case *Term:
		if v == nil {
			return "", false
		}
		t = *v
	default:
		return "", false
	}
	if t.Field != "" {
		return "", false
	}
	return ftsString(t), true
}

func ftsString(t Term) string {
	v := t.Value
	if !t.Quoted {
		v = strings.TrimRight(v, "*")
	}
	if !hasToken(v) {
		return ""
	}
	q := `"` + strings.ReplaceAll(textfold.Segment(v), `"`, `""`) + `"`
	if !t.Quoted {
		q += "*"
	}
	return q
}

// hasToken reports whether the unicode61 tokenizer would produce at least
// one token for s (letters, numbers, private-use characters).
func hasToken(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Co, r) {
			return true
		}
	}
	return false
}

const ftsClause = "m.n IN (SELECT rowid FROM mail_fts WHERE mail_fts MATCH ?)"

// DrivenByText reports whether every match of n must contain a free-text
// term: n is one, or an AND with one among its direct children. Such a query
// is best answered from the full-text index (the term's matches, then the
// other conditions on those rows) rather than by reading the user's messages.
func DrivenByText(n Node) bool {
	if s, ok := freeText(n); ok {
		return s != ""
	}
	if bodyText(n) {
		return true
	}
	var children []Node
	switch v := n.(type) {
	case And:
		children = v.Children
	case *And:
		if v != nil {
			children = v.Children
		}
	}
	for _, ch := range children {
		if s, ok := freeText(ch); ok && s != "" || bodyText(ch) {
			return true
		}
	}
	return false
}

// bodyText reports a body: term with indexable text.
func bodyText(n Node) bool {
	var t Term
	switch v := n.(type) {
	case Term:
		t = v
	case *Term:
		if v == nil {
			return false
		}
		t = *v
	default:
		return false
	}
	return t.Field == "body" && hasToken(t.Value)
}

// OnlyFrom reports whether n is a single from: term (answered from the
// sender index alone).
func OnlyFrom(n Node) bool {
	switch v := n.(type) {
	case Term:
		return v.Field == "from" && strings.TrimSpace(v.Value) != ""
	case *Term:
		return v != nil && v.Field == "from" && strings.TrimSpace(v.Value) != ""
	}
	return false
}

func (c *compiler) and(children []Node) (string, error) {
	// Merge AND-ed free-text terms into a single MATCH.
	var fts []string
	for _, ch := range children {
		if s, ok := freeText(ch); ok && s != "" {
			fts = append(fts, s)
		}
	}
	merge := len(fts) > 1
	emitted := false
	var parts []string
	for _, ch := range children {
		if merge {
			if s, ok := freeText(ch); ok {
				if s != "" && !emitted {
					c.arg(strings.Join(fts, " "))
					parts = append(parts, ftsClause)
					emitted = true
				}
				continue
			}
		}
		x, err := c.node(ch)
		if err != nil {
			return "", err
		}
		if x == "1" {
			continue
		}
		parts = append(parts, x)
	}
	switch len(parts) {
	case 0:
		return "1", nil
	case 1:
		return parts[0], nil
	}
	return "(" + strings.Join(parts, " AND ") + ")", nil
}

func (c *compiler) or(children []Node) (string, error) {
	var parts []string
	for _, ch := range children {
		x, err := c.node(ch)
		if err != nil {
			return "", err
		}
		parts = append(parts, x)
	}
	switch len(parts) {
	case 0:
		return "1", nil
	case 1:
		return parts[0], nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", nil
}

const esc = ` ESCAPE '\'`

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (c *compiler) like(col, pattern string) string {
	return col + " LIKE " + c.arg(pattern) + esc
}

// likeText is like for text people wrote: without regard to accents, however
// they were composed (fold is registered by the store). The column is only
// folded when it needs it, so an ASCII mailbox pays nothing.
func (c *compiler) likeText(col, pattern string) string {
	return "iif(length(CAST(" + col + " AS BLOB)) = length(" + col + "), " + col + ", fold(" + col + ")) LIKE " + c.arg(textfold.Fold(pattern)) + esc
}

// jsonFragments returns how v appears inside a JSON-encoded string (with and
// without HTML escaping of <, > and &).
func jsonFragments(v string) []string {
	b, _ := json.Marshal(v)
	a := string(b[1 : len(b)-1])
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	s := strings.TrimSpace(buf.String())
	s = s[1 : len(s)-1]
	if a == s {
		return []string{a}
	}
	return []string{a, s}
}

func (c *compiler) jsonLike(cols []string, v string) string {
	var parts []string
	domain := strings.HasPrefix(v, "@")
	if domain {
		v = strings.ToLower(v)
	}
	for _, col := range cols {
		for _, f := range jsonFragments(v) {
			p := "%" + escapeLike(f) + "%"
			if domain {
				// Addresses are JSON strings: the domain must end the value.
				p = "%" + escapeLike(f) + `"%`
			}
			parts = append(parts, c.likeText(col, p))
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func (c *compiler) in(col string, ids []string) string {
	seen := map[string]bool{}
	var ph []string
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ph = append(ph, c.arg(id))
	}
	if len(ph) == 0 {
		return "0"
	}
	return col + " IN (" + strings.Join(ph, ",") + ")"
}

func (c *compiler) resolve(f func(Resolver) []string) []string {
	if c.env.Resolver == nil {
		return nil
	}
	return f(c.env.Resolver)
}

func (c *compiler) term(t Term) (string, error) {
	if t.Field != "" && strings.TrimSpace(t.Value) == "" {
		return "1", nil
	}
	t, err := normalizeTerm(t)
	if err != nil {
		return "", err
	}
	v := t.Value
	switch t.Field {
	case "":
		s := ftsString(t)
		if s == "" {
			return "1", nil
		}
		c.arg(s)
		return ftsClause, nil
	case "from":
		if strings.HasPrefix(v, "@") {
			return c.like("m.from_email", "%"+escapeLike(strings.ToLower(v))), nil
		}
		p := "%" + escapeLike(v) + "%"
		return "(" + c.like("m.from_email", p) + " OR " + c.likeText("m.from_name", p) + ")", nil
	case "to":
		return c.jsonLike([]string{"m.to_json", "m.cc_json", "m.bcc_json"}, v), nil
	case "cc":
		return c.jsonLike([]string{"m.cc_json"}, v), nil
	case "bcc":
		return c.jsonLike([]string{"m.bcc_json"}, v), nil
	case "subject":
		return c.likeText("m.subject", "%"+escapeLike(v)+"%"), nil
	case "body":
		ft := ftsString(Term{Value: v, Quoted: t.Quoted})
		if ft == "" {
			return "1", nil
		}
		c.arg("body : " + ft)
		return ftsClause, nil
	case "filename":
		return c.likeText("m.attachment_names", "%"+escapeLike(strings.ToLower(v))+"%"), nil
	case "list":
		l := strings.ToLower(strings.TrimSpace(v))
		l = strings.TrimSuffix(strings.TrimPrefix(l, "<"), ">")
		return c.like("m.list_id", "%"+escapeLike(l)+"%"), nil
	case "has":
		switch v {
		case "attachment":
			return "m.has_attachments = 1", nil
		case "invite":
			return "m.has_invite = 1", nil
		case "link":
			return "m.has_link = 1", nil
		}
		if pats, ok := attachmentKinds[v]; ok {
			var ors []string
			for _, p := range pats {
				if strings.HasPrefix(p, ".") {
					ors = append(ors, c.like("a.filename", "%"+escapeLike(p)))
				} else {
					ors = append(ors, c.like("a.content_type", escapeLike(p)+"%"))
				}
			}
			return "(m.has_attachments = 1 AND EXISTS (SELECT 1 FROM mail_attachments a WHERE a.message_id = m.id AND a.inline = 0 AND (" +
				strings.Join(ors, " OR ") + ")))", nil
		}
	case "is":
		switch v {
		case "unread":
			return "m.seen = 0", nil
		case "read":
			return "m.seen = 1", nil
		case "starred":
			return "m.flagged = 1", nil
		case "answered":
			return "m.answered = 1", nil
		case "draft":
			return "m.draft = 1", nil
		case "pinned":
			return "t.pinned = 1", nil
		case "muted":
			return "t.muted = 1", nil
		case "vip":
			return "t.is_vip = 1", nil
		case "snoozed":
			return "t.snoozed_until IS NOT NULL", nil
		}
	case "in":
		switch v {
		case "inbox":
			return "m.in_inbox = 1", nil
		case "sent":
			return "m.in_sent = 1", nil
		case "archive":
			return "m.in_archive = 1", nil
		case "trash":
			return "m.in_trash = 1", nil
		case "spam":
			return "m.in_spam = 1", nil
		case "drafts":
			return "(m.in_drafts = 1 OR m.draft = 1)", nil
		case "all":
			return "(m.in_trash = 0 AND m.in_spam = 0)", nil
		}
		ids := c.resolve(func(r Resolver) []string { return r.FolderIDs(v) })
		x := c.in("mf.folder_id", ids)
		if x == "0" {
			return "0", nil
		}
		return "EXISTS (SELECT 1 FROM mail_message_folders mf WHERE mf.message_id = m.id AND " + x + ")", nil
	case "mailbox":
		return c.in("m.mailbox_id", c.resolve(func(r Resolver) []string { return r.MailboxIDs(v) })), nil
	case "space":
		return c.in("m.mailbox_id", c.resolve(func(r Resolver) []string { return r.SpaceMailboxIDs(v) })), nil
	case "tag":
		ids := c.resolve(func(r Resolver) []string { return r.TagIDs(v) })
		x := c.in("mt.tag_id", ids)
		if x == "0" {
			return "0", nil
		}
		return "EXISTS (SELECT 1 FROM mail_message_tags mt WHERE mt.message_id = m.id AND " + x + ")", nil
	case "category":
		return "(CASE WHEN m.category_override <> '' THEN m.category_override ELSE m.category END) = " + c.arg(v), nil
	case "before", "after":
		d, err := parseDate(v, c.env.Location)
		if err != nil {
			return "", errf("Invalid date %q for %s: (use YYYY-MM-DD)", v, t.Field)
		}
		op := "<"
		if t.Field == "after" {
			op = ">="
		}
		return "m.received_at " + op + " " + c.arg(d.UTC().Format(TimeLayout)), nil
	case "older_than", "newer_than":
		n, unit, err := parseRelative(v)
		if err != nil {
			return "", errf("Invalid age %q for %s: (use e.g. 7d, 2w, 3m or 1y)", v, t.Field)
		}
		at := relativeTime(c.env.Now, n, unit)
		op := "<"
		if t.Field == "newer_than" {
			op = ">="
		}
		return "m.received_at " + op + " " + c.arg(at.UTC().Format(TimeLayout)), nil
	case "larger", "smaller":
		size, err := parseSize(strings.ToLower(v))
		if err != nil {
			return "", errf("Invalid size %q for %s: (use e.g. 500K or 5M)", v, t.Field)
		}
		op := ">"
		if t.Field == "smaller" {
			op = "<"
		}
		return "m.size " + op + " " + c.arg(size), nil
	}
	return "", errf("Unsupported search term %q", t.String())
}

// attachmentKinds maps has: values to file name endings (".x") and content
// type prefixes. LIKE is case-insensitive for ASCII.
var attachmentKinds = map[string][]string{
	"pdf":          {".pdf", "application/pdf"},
	"document":     {".doc", ".docx", ".odt", ".rtf", ".pages", "application/msword", "application/vnd.openxmlformats-officedocument.wordprocessingml", "application/vnd.oasis.opendocument.text", "application/rtf"},
	"spreadsheet":  {".xls", ".xlsx", ".ods", ".csv", ".numbers", "application/vnd.ms-excel", "application/vnd.openxmlformats-officedocument.spreadsheetml", "application/vnd.oasis.opendocument.spreadsheet", "text/csv"},
	"presentation": {".ppt", ".pptx", ".odp", ".key", "application/vnd.ms-powerpoint", "application/vnd.openxmlformats-officedocument.presentationml", "application/vnd.oasis.opendocument.presentation"},
	"image":        {"image/", ".jpg", ".jpeg", ".png", ".gif", ".heic", ".webp"},
	// Attachments view kinds (not has: values).
	"archive": {".zip", ".rar", ".7z", ".tar", ".gz", ".tgz", ".bz2", "application/zip", "application/x-zip", "application/x-7z", "application/x-rar", "application/gzip", "application/x-tar"},
	"audio":   {"audio/", ".mp3", ".m4a", ".wav", ".aac", ".flac", ".ogg"},
	"video":   {"video/", ".mp4", ".mov", ".m4v", ".avi", ".mkv", ".webm"},
}

// AttachmentKinds lists the kinds of AttachmentKindPatterns in the order a
// file is classified (the first that matches wins).
var AttachmentKinds = []string{"pdf", "document", "spreadsheet", "presentation", "image", "archive", "audio", "video"}

// AttachmentKindPatterns returns the file name endings (".x") and content
// type prefixes of an attachment kind (nil for an unknown kind).
func AttachmentKindPatterns(kind string) []string { return attachmentKinds[kind] }

// AttachmentKind classifies a file: one of AttachmentKinds, or "other".
func AttachmentKind(filename, contentType string) string {
	name, ct := strings.ToLower(filename), strings.ToLower(contentType)
	for _, k := range AttachmentKinds {
		for _, p := range attachmentKinds[k] {
			if strings.HasPrefix(p, ".") && strings.HasSuffix(name, p) || !strings.HasPrefix(p, ".") && strings.HasPrefix(ct, p) {
				return k
			}
		}
	}
	return "other"
}

var dateLayouts = []string{"2006-01-02", "2006/01/02", "2006-1-2", "2006/1/2", "2006.01.02"}

// parseDate parses a calendar date (midnight in loc) or Unix seconds.
func parseDate(v string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	v = strings.TrimSpace(v)
	for _, l := range dateLayouts {
		if t, err := time.ParseInLocation(l, v, loc); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if len(v) >= 9 && len(v) <= 11 {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0), nil
		}
	}
	return time.Time{}, errf("invalid date")
}

var relRe = regexp.MustCompile(`^(\d{1,6})([hdwmy]?)$`)

// parseRelative parses "7d", "2w", "3m", "1y", "12h" (bare numbers are days).
func parseRelative(v string) (int, byte, error) {
	m := relRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(v)))
	if m == nil {
		return 0, 0, errf("invalid age")
	}
	n, _ := strconv.Atoi(m[1])
	unit := byte('d')
	if m[2] != "" {
		unit = m[2][0]
	}
	return n, unit, nil
}

func relativeTime(now time.Time, n int, unit byte) time.Time {
	now = now.UTC()
	switch unit {
	case 'h':
		return now.Add(-time.Duration(n) * time.Hour)
	case 'w':
		return now.AddDate(0, 0, -7*n)
	case 'm':
		return now.AddDate(0, -n, 0)
	case 'y':
		return now.AddDate(-n, 0, 0)
	}
	return now.AddDate(0, 0, -n)
}

var sizeRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*([kmg]?)(?:i?b)?$`)

// parseSize parses "500", "100K", "5M", "1.5G", "5MB" (1024-based).
func parseSize(v string) (int64, error) {
	m := sizeRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(v)))
	if m == nil {
		return 0, errf("invalid size")
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, errf("invalid size")
	}
	switch m[2] {
	case "k":
		f *= 1 << 10
	case "m":
		f *= 1 << 20
	case "g":
		f *= 1 << 30
	}
	if f > math.MaxInt64/2 {
		return 0, errf("size too large")
	}
	return int64(f), nil
}
