// Package rulematch is the rule matcher shared by the Hub and device engines
// (docs/dev/RULES-PLAN.md §3.1): validation and compilation of a rule's
// structured conditions and exceptions, and their evaluation against one
// message. It does no I/O; the search-query part of a rule is matched by
// mail-core (Core.MatchMessage).
//
// Evaluation is three-valued: a condition that needs the message body
// (text body / attachment_name, or a header the row does not keep) is
// Unknown until the body is loaded. Callers evaluate without the body first
// and load it only when the result is Unknown, so rules that do not need it
// are never delayed.
package rulematch

import (
	"errors"
	"fmt"
	"net/mail"
	"net/textproto"
	"net/url"
	"regexp"
	"regexp/syntax"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// Limits (MailManager's).
const (
	MaxConditions   = 20
	MaxSteps        = 10
	MaxValueLen     = 500
	MaxHeaderName   = 100
	MaxSizeKB       = 1_000_000
	MaxRecipients   = 5
	MaxSubjectPfx   = 50
	MaxComment      = 5000
	MaxReplyText    = 10_000
	MaxNotifyText   = 500
	MaxWebhookURLLn = 2000
)

// ValidationError is a rule validation failure with the offending field
// ("conditions.0.value", "steps.1.to", …).
type ValidationError struct {
	Path    string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Path == "" {
		return e.Message
	}
	return e.Path + ": " + e.Message
}

func verr(path, format string, args ...any) error {
	return &ValidationError{Path: path, Message: fmt.Sprintf(format, args...)}
}

var (
	addressParts = set("from", "to", "cc", "reply_to", "any_recipient")
	addressOps   = set("contains", "not_contains", "equals", "domain", "regex")
	textParts    = set("subject", "body", "attachment_name")
	textOps      = set("contains", "not_contains", "equals", "starts_with", "ends_with", "regex")
	headerOps    = set("exists", "not_exists", "contains", "equals", "regex")
	sizeOps      = set("gt", "lt")
	headerNameRe = regexp.MustCompile(`^[!-9;-~]+$`)
	timeOfDayRe  = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	ageOps       = set("older", "newer")
	ageUnits     = set("hours", "days", "weeks", "months")
)

// MaxAgeCount bounds an age condition's count.
const MaxAgeCount = 1000

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// NormalizeCondition trims values and lower-cases header-insensitive parts.
func NormalizeCondition(c *mailapi.RuleCondition) {
	c.Kind = strings.TrimSpace(c.Kind)
	c.Part, c.Op = strings.TrimSpace(c.Part), strings.TrimSpace(c.Op)
	c.Value = strings.TrimSpace(c.Value)
	c.Name = strings.TrimSpace(c.Name)
	c.From, c.To = strings.TrimSpace(c.From), strings.TrimSpace(c.To)
	if c.Kind == mailapi.CondReceivedTime {
		seen := map[int]bool{}
		days := []int{}
		for _, d := range c.Days {
			if !seen[d] {
				seen[d] = true
				days = append(days, d)
			}
		}
		c.Days = days
	}
}

// ValidateCondition checks one condition; path prefixes error paths.
func ValidateCondition(path string, c mailapi.RuleCondition) error {
	needValue := func() error {
		if c.Value == "" {
			return verr(path+".value", "Enter a value")
		}
		if len(c.Value) > MaxValueLen {
			return verr(path+".value", "At most %d characters", MaxValueLen)
		}
		if c.Op == "regex" {
			if _, err := compileRegex(c.Value); err != nil {
				return verr(path+".value", "Not a valid regular expression: %s", regexReason(err))
			}
		}
		return nil
	}
	switch c.Kind {
	case mailapi.CondAddress:
		if !addressParts[c.Part] {
			return verr(path+".part", "Unknown address part %q", c.Part)
		}
		if !addressOps[c.Op] {
			return verr(path+".op", "Unknown operator %q", c.Op)
		}
		return needValue()
	case mailapi.CondText:
		if !textParts[c.Part] {
			return verr(path+".part", "Unknown text part %q", c.Part)
		}
		if !textOps[c.Op] {
			return verr(path+".op", "Unknown operator %q", c.Op)
		}
		return needValue()
	case mailapi.CondHeader:
		if c.Name == "" {
			return verr(path+".name", "Enter a header name")
		}
		if len(c.Name) > MaxHeaderName || !headerNameRe.MatchString(c.Name) {
			return verr(path+".name", "Invalid header name")
		}
		if !headerOps[c.Op] {
			return verr(path+".op", "Unknown operator %q", c.Op)
		}
		if c.Op == "exists" || c.Op == "not_exists" {
			if len(c.Value) > MaxValueLen {
				return verr(path+".value", "At most %d characters", MaxValueLen)
			}
			return nil
		}
		return needValue()
	case mailapi.CondHasAttachments, mailapi.CondIsReply, mailapi.CondIsAutomated:
		return nil
	case mailapi.CondSize:
		if !sizeOps[c.Op] {
			return verr(path+".op", "Unknown operator %q", c.Op)
		}
		if c.KB < 1 || c.KB > MaxSizeKB {
			return verr(path+".kb", "Enter a size between 1 and %d KB", MaxSizeKB)
		}
		return nil
	case mailapi.CondAge:
		if !ageOps[c.Op] {
			return verr(path+".op", "Choose older or newer")
		}
		if c.Count < 1 || c.Count > MaxAgeCount {
			return verr(path+".count", "Enter a number between 1 and %d", MaxAgeCount)
		}
		if !ageUnits[c.Unit] {
			return verr(path+".unit", "Choose hours, days, weeks or months")
		}
		return nil
	case mailapi.CondDateRange:
		if c.From == "" && c.To == "" {
			return verr(path, "Enter a start date, an end date or both")
		}
		var from, to time.Time
		var err error
		if c.From != "" {
			if from, err = time.Parse(time.DateOnly, c.From); err != nil {
				return verr(path+".from", "Use YYYY-MM-DD")
			}
		}
		if c.To != "" {
			if to, err = time.Parse(time.DateOnly, c.To); err != nil {
				return verr(path+".to", "Use YYYY-MM-DD")
			}
		}
		if c.From != "" && c.To != "" && to.Before(from) {
			return verr(path+".to", "The end date is before the start date")
		}
		return nil
	case mailapi.CondReceivedTime:
		if len(c.Days) == 0 {
			return verr(path+".days", "Pick at least one day")
		}
		for _, d := range c.Days {
			if d < 0 || d > 6 {
				return verr(path+".days", "Days are 0 (Sunday) to 6 (Saturday)")
			}
		}
		if !timeOfDayRe.MatchString(c.From) {
			return verr(path+".from", "Use HH:MM")
		}
		if !timeOfDayRe.MatchString(c.To) {
			return verr(path+".to", "Use HH:MM")
		}
		return nil
	case "":
		return verr(path+".kind", "A condition needs a kind")
	default:
		return verr(path+".kind", "Unknown condition kind %q", c.Kind)
	}
}

func regexReason(err error) string {
	var se *syntax.Error
	if errors.As(err, &se) {
		return string(se.Code)
	}
	return err.Error()
}

// compileRegex compiles a user pattern: Go RE2 (linear time, no
// backtracking), case-insensitive like MailManager.
func compileRegex(p string) (*regexp.Regexp, error) { return regexp.Compile("(?i)" + p) }

// ─── steps ───

var stepTypes = set(mailapi.StepRedirect, mailapi.StepForward, mailapi.StepReply, mailapi.StepCapture, mailapi.StepCopy,
	mailapi.StepDelete, mailapi.StepMarkUnread, mailapi.StepUnflag, mailapi.StepWebhook, mailapi.StepNotifyMessage)

// Step keys (StepKey): the StepRunner registry key. It is the step type,
// except a permanent delete, which has its own runner.
const KeyDeletePermanent = "delete.permanent"

// StepKey is the runner registry key of a step.
func StepKey(s mailapi.RuleStep) string {
	if s.Type == mailapi.StepDelete && s.Permanent {
		return KeyDeletePermanent
	}
	return s.Type
}

// IsSending reports steps that send mail.
func IsSending(s mailapi.RuleStep) bool {
	return s.Type == mailapi.StepRedirect || s.Type == mailapi.StepForward || s.Type == mailapi.StepReply
}

// IsTerminal reports steps after which the message is no longer in its
// folder (at most one per rule, counting a legacy location action).
func IsTerminal(s mailapi.RuleStep) bool {
	return s.Type == mailapi.StepRedirect || s.Type == mailapi.StepCapture || s.Type == mailapi.StepDelete
}

// IsHubOnly reports steps only the Hub may execute (RULES-PLAN.md §2.1):
// anything that sends, removes for good or calls out. Device engines skip
// them; the Hub runs them for the same mail.
func IsHubOnly(s mailapi.RuleStep) bool {
	switch s.Type {
	case mailapi.StepRedirect, mailapi.StepForward, mailapi.StepReply, mailapi.StepCapture, mailapi.StepCopy,
		mailapi.StepWebhook, mailapi.StepNotifyMessage:
		return true
	case mailapi.StepDelete:
		return s.Permanent
	}
	return false
}

// HasSending reports whether any step sends mail.
func HasSending(steps []mailapi.RuleStep) bool {
	for _, s := range steps {
		if IsSending(s) {
			return true
		}
	}
	return false
}

// LegacyLocation reports whether the legacy actions change the location
// (archive, trash, spam, move) — counted as one terminal action.
func LegacyLocation(a mailapi.RuleActions) bool {
	return a.Archive || a.Trash || a.Spam || a.MoveToFolderID != ""
}

// HasLegacyAction reports whether the legacy actions do anything.
func HasLegacyAction(a mailapi.RuleActions) bool {
	return a.Archive || a.MarkRead || a.Flag || a.Trash || a.Spam || len(a.AddTagIDs) > 0 || a.MoveToFolderID != "" ||
		a.Category != "" || a.Notify != "" || a.Color != nil
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && strings.EqualFold(a.Address, s) && strings.Contains(s, "@")
}

// NormalizeStep trims fields and lower-cases recipients.
func NormalizeStep(s *mailapi.RuleStep) {
	s.Type = strings.TrimSpace(s.Type)
	to := make([]string, 0, len(s.To))
	seen := map[string]bool{}
	for _, a := range s.To {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" && !seen[a] {
			seen[a] = true
			to = append(to, a)
		}
	}
	if len(to) == 0 {
		to = nil
	}
	s.To = to
	s.Text = strings.TrimSpace(s.Text)
	s.URL = strings.TrimSpace(s.URL)
	s.FolderID = strings.TrimSpace(s.FolderID)
	if s.Type != mailapi.StepRedirect || s.From == mailapi.RedirectFromMailbox {
		s.From = "" // the default; only a redirect has a sender choice
	}
	if s.Type == mailapi.StepRedirect && s.SubjectPrefix == nil {
		p := mailapi.DefaultRedirectPrefix
		s.SubjectPrefix = &p
	}
}

// ValidateStep checks one step.
func ValidateStep(path string, s mailapi.RuleStep) error {
	if !stepTypes[s.Type] {
		if s.Type == "" {
			return verr(path+".type", "A step needs a type")
		}
		return verr(path+".type", "Unknown step type %q", s.Type)
	}
	recipients := func() error {
		if len(s.To) == 0 {
			return verr(path+".to", "Add at least one recipient")
		}
		if len(s.To) > MaxRecipients {
			return verr(path+".to", "At most %d recipients", MaxRecipients)
		}
		for _, a := range s.To {
			if !validEmail(a) {
				return verr(path+".to", "%q is not a valid email address", a)
			}
		}
		return nil
	}
	switch s.Type {
	case mailapi.StepRedirect:
		if s.SubjectPrefix != nil && len(*s.SubjectPrefix) > MaxSubjectPfx {
			return verr(path+".subjectPrefix", "At most %d characters", MaxSubjectPfx)
		}
		if s.From != "" && s.From != mailapi.RedirectFromMailbox && s.From != mailapi.RedirectFromOriginal {
			return verr(path+".from", "from must be %q or %q", mailapi.RedirectFromMailbox, mailapi.RedirectFromOriginal)
		}
		return recipients()
	case mailapi.StepForward:
		if len(s.Comment) > MaxComment {
			return verr(path+".comment", "At most %d characters", MaxComment)
		}
		return recipients()
	case mailapi.StepReply:
		if s.Text == "" {
			return verr(path+".text", "Enter the reply text")
		}
		if len(s.Text) > MaxReplyText {
			return verr(path+".text", "At most %d characters", MaxReplyText)
		}
	case mailapi.StepCopy:
		if s.FolderID == "" {
			return verr(path+".folderId", "Choose a folder")
		}
	case mailapi.StepWebhook:
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s.URL) > MaxWebhookURLLn {
			return verr(path+".url", "Enter an http(s) URL")
		}
	case mailapi.StepNotifyMessage:
		if len(s.Message) > MaxNotifyText {
			return verr(path+".message", "At most %d characters", MaxNotifyText)
		}
	}
	return nil
}

// ValidateRule checks the structured parts of a rule (conditions,
// exceptions, match, mode, steps, the terminal-action rule and conflicting
// actions). It normalizes them in place. Query, mailboxes, tags and the
// "at least one action" rule are checked by the caller.
func ValidateRule(r *mailapi.Rule) error {
	if r.Match == "" {
		r.Match = mailapi.RuleMatchAll
	}
	if r.Match != mailapi.RuleMatchAll && r.Match != mailapi.RuleMatchAny {
		return verr("match", "match must be \"all\" or \"any\"")
	}
	if r.Mode != mailapi.RuleModeLive && r.Mode != mailapi.RuleModeTest {
		return verr("mode", "mode must be \"live\" or \"test\"")
	}
	for _, list := range []struct {
		name  string
		conds []mailapi.RuleCondition
	}{{"conditions", r.Conditions}, {"exceptions", r.Exceptions}} {
		if len(list.conds) > MaxConditions {
			return verr(list.name, "At most %d", MaxConditions)
		}
		for i := range list.conds {
			NormalizeCondition(&list.conds[i])
			path := fmt.Sprintf("%s.%d", list.name, i)
			if err := ValidateCondition(path, list.conds[i]); err != nil {
				return err
			}
			if c := list.conds[i]; c.Kind == mailapi.CondAge && c.Op == "older" && list.name == "conditions" &&
				(r.Trigger == "" || r.Trigger == mailapi.TriggerNewMail || r.Trigger == mailapi.TriggerSend) {
				return verr(path, "Mail is never older than that when it arrives or is sent: let the rule run every so often (periodic) or only when you run it")
			}
		}
	}
	if len(r.Steps) > MaxSteps {
		return verr("steps", "At most %d steps", MaxSteps)
	}
	terminal := 0
	if LegacyLocation(r.Actions) {
		terminal++
	}
	for i := range r.Steps {
		NormalizeStep(&r.Steps[i])
		if err := ValidateStep(fmt.Sprintf("steps.%d", i), r.Steps[i]); err != nil {
			return err
		}
		if IsTerminal(r.Steps[i]) {
			terminal++
		}
		switch r.Steps[i].Type {
		case mailapi.StepMarkUnread:
			if r.Actions.MarkRead {
				return verr(fmt.Sprintf("steps.%d", i), "A rule can't mark mail both read and unread")
			}
		case mailapi.StepUnflag:
			if r.Actions.Flag {
				return verr(fmt.Sprintf("steps.%d", i), "A rule can't both flag and unflag mail")
			}
		}
	}
	if terminal > 1 {
		return verr("steps", "A rule can contain only one of Redirect, Capture, Delete or a move (Archive, Trash, Spam, Move to folder)")
	}
	return nil
}

// ─── compiled rules ───

// Tri is a three-valued match result.
type Tri int8

const (
	False Tri = iota
	True
	Unknown // needs the message body
)

func triOf(b bool) Tri {
	if b {
		return True
	}
	return False
}

// storedHeaders are kept with every message row by every adapter (IMAP
// header fetch, Gmail metadata, Graph internetMessageHeaders, JMAP), plus
// the ones Input synthesizes from row fields. A header condition on any
// other header needs the full header block, which comes with the body.
var storedHeaders = set("List-Unsubscribe", "List-Unsubscribe-Post", "List-Id", "Authentication-Results", "Auto-Submitted",
	"Precedence", "X-Auto-Response-Suppress", "X-Postern-Id", "Message-Id", "In-Reply-To", "References", "From", "To", "Cc", "Reply-To", "Subject")

type compiledCond struct {
	c         mailapi.RuleCondition
	value     string // lower-cased value
	header    string // canonical header name
	re        *regexp.Regexp
	from, to  string
	days      [7]bool
	needsBody bool
	// age: the span (hours, or months); date_range: the day bounds.
	ageHours, ageMonths int
	dayFrom, dayTo      string
}

// Compiled is a rule's conditions and exceptions ready to evaluate. It is
// immutable and safe for concurrent use.
type Compiled struct {
	matchAny   bool
	conds      []compiledCond
	exceptions []compiledCond
	// NeedsBody: some condition can be Unknown without the body.
	NeedsBody bool
}

// Compile compiles a validated rule's conditions (regexes once).
func Compile(r *mailapi.Rule) (*Compiled, error) {
	out := &Compiled{matchAny: r.Match == mailapi.RuleMatchAny}
	var err error
	if out.conds, err = compileList(r.Conditions); err != nil {
		return nil, err
	}
	if out.exceptions, err = compileList(r.Exceptions); err != nil {
		return nil, err
	}
	for _, l := range [][]compiledCond{out.conds, out.exceptions} {
		for _, c := range l {
			out.NeedsBody = out.NeedsBody || c.needsBody
		}
	}
	return out, nil
}

func compileList(in []mailapi.RuleCondition) ([]compiledCond, error) {
	out := make([]compiledCond, 0, len(in))
	for _, c := range in {
		cc := compiledCond{c: c, value: strings.ToLower(strings.TrimSpace(c.Value))}
		if c.Op == "regex" && c.Value != "" {
			re, err := compileRegex(c.Value)
			if err != nil {
				return nil, err
			}
			cc.re = re
		}
		switch c.Kind {
		case mailapi.CondText:
			cc.needsBody = c.Part == "body" || c.Part == "attachment_name"
		case mailapi.CondHeader:
			cc.header = textproto.CanonicalMIMEHeaderKey(c.Name)
			cc.needsBody = !storedHeaders[cc.header]
		case mailapi.CondAddress:
			if c.Op == "domain" {
				cc.value = strings.TrimPrefix(cc.value, "@")
			}
		case mailapi.CondAge:
			switch c.Unit {
			case "hours":
				cc.ageHours = c.Count
			case "days":
				cc.ageHours = 24 * c.Count
			case "weeks":
				cc.ageHours = 7 * 24 * c.Count
			case "months":
				cc.ageMonths = c.Count
			}
		case mailapi.CondDateRange:
			cc.dayFrom, cc.dayTo = c.From, c.To
		case mailapi.CondReceivedTime:
			cc.from, cc.to = c.From, c.To
			for _, d := range c.Days {
				if d >= 0 && d <= 6 {
					cc.days[d] = true
				}
			}
		}
		out = append(out, cc)
	}
	return out, nil
}

// Input is one message as the matcher sees it.
type Input struct {
	From            mailapi.Address
	To, Cc, ReplyTo []mailapi.Address
	Subject         string
	InReplyTo       string
	Headers         map[string][]string // canonical keys
	FullHeaders     bool
	HasAttachments  bool
	Size            int64
	Received        time.Time
	Location        *time.Location // received_time / date_range zone (nil = UTC)
	// Now is when the rule runs (age conditions; zero = time.Now()).
	Now             time.Time
	BodyLoaded      bool
	Text            string
	AttachmentNames []string
}

// NewInput builds an Input from a stored message (no body).
func NewInput(m *mailapi.RuleMessage, loc *time.Location) *Input {
	in := &Input{
		From: m.Message.From, To: m.Message.To, Cc: m.Message.Cc, ReplyTo: m.Message.ReplyTo,
		Subject: m.Message.Subject, InReplyTo: m.Message.InReplyTo, Headers: m.Headers, FullHeaders: m.FullHeaders,
		HasAttachments: m.HasAttachments || len(m.Message.Attachments) > 0, Size: m.Message.Size, Location: loc,
	}
	in.Received = parseTime(m.ReceivedAt)
	if in.Received.IsZero() {
		in.Received = parseTime(m.Message.Date)
	}
	if in.Headers == nil {
		in.Headers = map[string][]string{}
	}
	return in
}

// SetBody adds the body (and the full header block when known).
func (in *Input) SetBody(c *mailapi.Content) {
	in.BodyLoaded = true
	if c == nil {
		return
	}
	in.Text = c.Text
	names := make([]string, 0, len(c.Message.Attachments))
	for _, a := range c.Message.Attachments {
		if a.Filename != "" && !a.Inline {
			names = append(names, a.Filename)
		}
	}
	in.AttachmentNames = names
	if len(c.Message.Attachments) > 0 {
		in.HasAttachments = true
	}
	if len(c.Headers) > 0 {
		h := make(map[string][]string, len(c.Headers)+len(in.Headers))
		for k, v := range in.Headers {
			h[k] = v
		}
		for k, v := range c.Headers {
			h[textproto.CanonicalMIMEHeaderKey(k)] = v
		}
		in.Headers, in.FullHeaders = h, true
	}
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// Eval evaluates the conditions and exceptions: True when the conditions
// match (all/any; an empty list matches) and no exception does.
func (c *Compiled) Eval(in *Input) Tri {
	cond := True
	if len(c.conds) > 0 {
		cond = c.combine(c.conds, in, c.matchAny)
	}
	if cond == False {
		return False
	}
	exc := False
	for i := range c.exceptions {
		switch c.exceptions[i].eval(in) {
		case True:
			return False
		case Unknown:
			exc = Unknown
		}
	}
	if cond == Unknown || exc == Unknown {
		return Unknown
	}
	return True
}

func (c *Compiled) combine(list []compiledCond, in *Input, any bool) Tri {
	unknown := false
	for i := range list {
		switch list[i].eval(in) {
		case True:
			if any {
				return True
			}
		case False:
			if !any {
				return False
			}
		case Unknown:
			unknown = true
		}
	}
	if unknown {
		return Unknown
	}
	if any {
		return False
	}
	return True
}

func (cc *compiledCond) eval(in *Input) Tri {
	c := &cc.c
	switch c.Kind {
	case mailapi.CondAddress:
		return triOf(cc.matchAddress(addressesFor(in, c.Part)))
	case mailapi.CondText:
		var values []string
		switch c.Part {
		case "subject":
			values = []string{in.Subject}
		case "body":
			if !in.BodyLoaded {
				return Unknown
			}
			values = []string{in.Text}
		case "attachment_name":
			if !in.BodyLoaded {
				if !in.HasAttachments {
					values = nil // no attachments: decided without the body
					break
				}
				return Unknown
			}
			values = in.AttachmentNames
		}
		return triOf(cc.matchText(values))
	case mailapi.CondHeader:
		if cc.needsBody && !in.FullHeaders {
			return Unknown
		}
		return triOf(cc.matchHeader(headerValues(in, cc.header)))
	case mailapi.CondHasAttachments:
		return triOf(in.HasAttachments == c.Flag)
	case mailapi.CondSize:
		kb := float64(in.Size) / 1024
		if c.Op == "gt" {
			return triOf(kb > float64(c.KB))
		}
		return triOf(kb < float64(c.KB))
	case mailapi.CondReceivedTime:
		return triOf(cc.matchTime(in.Received, in.Location))
	case mailapi.CondAge:
		return triOf(cc.matchAge(in))
	case mailapi.CondDateRange:
		return triOf(cc.matchDateRange(in.Received, in.Location))
	case mailapi.CondIsReply:
		return triOf(IsReply(in) == c.Flag)
	case mailapi.CondIsAutomated:
		return triOf(IsAutomated(in) == c.Flag)
	}
	return False
}

func addressesFor(in *Input, part string) []mailapi.Address {
	switch part {
	case "from":
		if in.From.Email == "" && in.From.Name == "" {
			return nil
		}
		return []mailapi.Address{in.From}
	case "to":
		return in.To
	case "cc":
		return in.Cc
	case "reply_to":
		return in.ReplyTo
	case "any_recipient":
		out := make([]mailapi.Address, 0, len(in.To)+len(in.Cc))
		return append(append(out, in.To...), in.Cc...)
	}
	return nil
}

func formatAddress(a mailapi.Address) string {
	if a.Name == "" {
		return a.Email
	}
	return a.Name + " <" + a.Email + ">"
}

func (cc *compiledCond) matchAddress(list []mailapi.Address) bool {
	v := cc.value
	contains := func(a mailapi.Address) bool {
		return strings.Contains(strings.ToLower(a.Email), v) || strings.Contains(strings.ToLower(a.Name), v)
	}
	switch cc.c.Op {
	case "contains":
		for _, a := range list {
			if contains(a) {
				return true
			}
		}
		return false
	case "not_contains":
		for _, a := range list {
			if contains(a) {
				return false
			}
		}
		return true
	case "equals":
		for _, a := range list {
			if strings.ToLower(a.Email) == v {
				return true
			}
		}
		return false
	case "domain":
		for _, a := range list {
			e := strings.ToLower(a.Email)
			if strings.HasSuffix(e, "@"+v) || strings.HasSuffix(e, "."+v) {
				return true
			}
		}
		return false
	case "regex":
		if cc.re == nil {
			return false
		}
		for _, a := range list {
			if cc.re.MatchString(formatAddress(a)) || cc.re.MatchString(a.Email) {
				return true
			}
		}
		return false
	}
	return false
}

func (cc *compiledCond) matchText(values []string) bool {
	v := cc.value
	switch cc.c.Op {
	case "contains":
		for _, s := range values {
			if strings.Contains(strings.ToLower(s), v) {
				return true
			}
		}
		return false
	case "not_contains":
		for _, s := range values {
			if strings.Contains(strings.ToLower(s), v) {
				return false
			}
		}
		return true
	case "equals":
		for _, s := range values {
			if strings.ToLower(strings.TrimSpace(s)) == v {
				return true
			}
		}
		return false
	case "starts_with":
		for _, s := range values {
			if strings.HasPrefix(strings.ToLower(strings.TrimLeft(s, " \t\r\n")), v) {
				return true
			}
		}
		return false
	case "ends_with":
		for _, s := range values {
			if strings.HasSuffix(strings.ToLower(strings.TrimRight(s, " \t\r\n")), v) {
				return true
			}
		}
		return false
	case "regex":
		if cc.re == nil {
			return false
		}
		for _, s := range values {
			if cc.re.MatchString(s) {
				return true
			}
		}
		return false
	}
	return false
}

func (cc *compiledCond) matchHeader(values []string) bool {
	switch cc.c.Op {
	case "exists":
		return len(values) > 0
	case "not_exists":
		return len(values) == 0
	case "contains":
		for _, s := range values {
			if strings.Contains(strings.ToLower(s), cc.value) {
				return true
			}
		}
	case "equals":
		for _, s := range values {
			if strings.ToLower(strings.TrimSpace(s)) == cc.value {
				return true
			}
		}
	case "regex":
		if cc.re == nil {
			return false
		}
		for _, s := range values {
			if cc.re.MatchString(s) {
				return true
			}
		}
	}
	return false
}

// headerValues returns a header's values; headers the row keeps as fields
// are synthesized when the stored header block lacks them.
func headerValues(in *Input, name string) []string {
	if v := in.Headers[name]; len(v) > 0 {
		return v
	}
	switch name {
	case "Subject":
		if in.Subject != "" {
			return []string{in.Subject}
		}
	case "From":
		if in.From.Email != "" {
			return []string{formatAddress(in.From)}
		}
	case "To", "Cc", "Reply-To":
		list := in.To
		if name == "Cc" {
			list = in.Cc
		} else if name == "Reply-To" {
			list = in.ReplyTo
		}
		if len(list) > 0 {
			parts := make([]string, len(list))
			for i, a := range list {
				parts[i] = formatAddress(a)
			}
			return []string{strings.Join(parts, ", ")}
		}
	case "In-Reply-To":
		if in.InReplyTo != "" {
			return []string{"<" + in.InReplyTo + ">"}
		}
	}
	return nil
}

// LocalDayAndTime is the weekday (0 = Sunday) and "HH:MM" of t in loc.
func LocalDayAndTime(t time.Time, loc *time.Location) (int, string) {
	if loc == nil {
		loc = time.UTC
	}
	lt := t.In(loc)
	return int(lt.Weekday()), lt.Format("15:04")
}

// matchTime: the local weekday must be one of Days and the local time in
// [From, To]; a window with To < From wraps over midnight (MailManager).
func (cc *compiledCond) matchTime(t time.Time, loc *time.Location) bool {
	if t.IsZero() {
		return false
	}
	day, hm := LocalDayAndTime(t, loc)
	if !cc.days[day] {
		return false
	}
	if cc.from <= cc.to {
		return hm >= cc.from && hm <= cc.to
	}
	return hm >= cc.from || hm <= cc.to
}

// matchAge: received before (older) or after (newer) now minus the span.
// Months are calendar months. Mail without a receive time never matches.
func (cc *compiledCond) matchAge(in *Input) bool {
	if in.Received.IsZero() {
		return false
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	var cutoff time.Time
	if cc.ageMonths > 0 {
		loc := in.Location
		if loc == nil {
			loc = time.UTC
		}
		cutoff = now.In(loc).AddDate(0, -cc.ageMonths, 0)
	} else {
		cutoff = now.Add(-time.Duration(cc.ageHours) * time.Hour)
	}
	if cc.c.Op == "older" {
		return in.Received.Before(cutoff)
	}
	return !in.Received.Before(cutoff)
}

// matchDateRange: the local receive day (in loc) is within [dayFrom, dayTo].
func (cc *compiledCond) matchDateRange(t time.Time, loc *time.Location) bool {
	if t.IsZero() {
		return false
	}
	if loc == nil {
		loc = time.UTC
	}
	day := t.In(loc).Format(time.DateOnly)
	if cc.dayFrom != "" && day < cc.dayFrom {
		return false
	}
	if cc.dayTo != "" && day > cc.dayTo {
		return false
	}
	return true
}

var replySubjectRe = regexp.MustCompile(`(?i)^\s*(re|aw|sv|antw|wg)\s*:`)

// IsReply: the message has In-Reply-To or a reply subject prefix.
func IsReply(in *Input) bool {
	return in.InReplyTo != "" || len(in.Headers["In-Reply-To"]) > 0 || replySubjectRe.MatchString(in.Subject)
}

// IsAutomated: newsletters, mailing lists and auto-replies (RFC 3834 and
// list headers).
func IsAutomated(in *Input) bool {
	if v := in.Headers["Auto-Submitted"]; len(v) > 0 {
		if s := strings.ToLower(strings.TrimSpace(v[0])); s != "" && s != "no" {
			return true
		}
	}
	if len(in.Headers["List-Id"]) > 0 || len(in.Headers["List-Unsubscribe"]) > 0 {
		return true
	}
	if v := in.Headers["Precedence"]; len(v) > 0 {
		switch strings.ToLower(strings.TrimSpace(v[0])) {
		case "bulk", "list", "junk":
			return true
		}
	}
	return false
}
