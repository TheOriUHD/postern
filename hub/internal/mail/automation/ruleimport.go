package automation

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"path"
	"regexp"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
)

// POST /api/v1/rules/import (batch 2I, "Switching to Postern"): Gmail
// mailFilters.xml, Sieve scripts, Thunderbird msgFilterRules.dat and
// Thunderbird prefs.js (signatures only). Each parser turns the file into
// importedFilters; importRules maps them to rules (folder names to the
// mailbox's folders, created on a real import), validates them like any
// rule and saves them in "test" mode.

// Import formats (protocol RuleImportFormat).
const (
	fmtGmail       = "gmail"
	fmtSieve       = "sieve"
	fmtThunderbird = "thunderbird"
	fmtTBPrefs     = "thunderbird-prefs"
)

// maxImportContent is the largest file accepted (protocol: 2 MB).
const maxImportContent = 2 << 20

// maxImportRules bounds the filters of one file.
const maxImportRules = 500

type ruleImportRequest struct {
	Format     string `json:"format"`
	Content    string `json:"content"`
	Filename   string `json:"filename"`
	MailboxID  string `json:"mailboxId"`
	DryRun     bool   `json:"dryRun"`
	Signatures bool   `json:"signatures"`
}

// importSkip is RuleImportResult.skipped[].
type importSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// importWarning is RuleImportResult.warnings[].
type importWarning struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// importSignature is RuleImportResult.signatures[].
type importSignature struct {
	Email   string `json:"email"`
	Name    string `json:"name,omitempty"`
	HTML    string `json:"html"`
	Applied bool   `json:"applied"`
}

// RuleImportResult is protocol RuleImportResult.
type RuleImportResult struct {
	Format     string            `json:"format"`
	Rules      []any             `json:"rules"`
	Created    int               `json:"created"`
	Skipped    []importSkip      `json:"skipped"`
	Warnings   []importWarning   `json:"warnings"`
	Signatures []importSignature `json:"signatures"`
}

// importedFilter is one filter of the source file, before folder names
// become folder ids.
type importedFilter struct {
	Name       string
	Enabled    bool
	Trigger    string
	Match      string // all | any
	Query      string
	Conditions []mailapi.RuleCondition
	Exceptions []mailapi.RuleCondition
	Actions    mailapi.RuleActions // without MoveToFolderID
	MoveTo     string              // folder path
	CopyTo     []string            // folder paths
	Steps      []mailapi.RuleStep  // without copy steps
	Stop       bool
	Warnings   []string
	// Skip: the whole filter can't be imported (user-facing reason).
	Skip string
}

func (f *importedFilter) warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	for _, w := range f.Warnings {
		if w == msg {
			return
		}
	}
	f.Warnings = append(f.Warnings, msg)
}

// hasAction: the filter does something Postern can do.
func (f *importedFilter) hasAction() bool {
	return rulematch.HasLegacyAction(f.Actions) || f.MoveTo != "" || len(f.CopyTo) > 0 || len(f.Steps) > 0
}

// parsedImport is what a parser returns.
type parsedImport struct {
	Filters    []*importedFilter
	Signatures []importSignature
	Warnings   []importWarning
}

// importedRuleInput is protocol RuleInput (the dry-run preview).
type importedRuleInput struct {
	Name            string                  `json:"name"`
	Enabled         bool                    `json:"enabled"`
	Query           string                  `json:"query"`
	MailboxIDs      []string                `json:"mailboxIds"`
	Conditions      []mailapi.RuleCondition `json:"conditions"`
	Exceptions      []mailapi.RuleCondition `json:"exceptions"`
	Match           string                  `json:"match"`
	Mode            string                  `json:"mode"`
	Actions         mailapi.RuleActions     `json:"actions"`
	Steps           []mailapi.RuleStep      `json:"steps"`
	StopProcessing  bool                    `json:"stopProcessing"`
	Trigger         string                  `json:"trigger"`
	IntervalMinutes int                     `json:"intervalMinutes,omitempty"`
}

func (s *Service) handleImportRules(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in ruleImportRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	out, err := s.importRules(r.Context(), p.UserID, in)
	if err != nil {
		return err
	}
	for i := range out.Skipped {
		out.Skipped[i].Reason = httpx.Localize(r, out.Skipped[i].Reason)
	}
	for i := range out.Warnings {
		out.Warnings[i].Message = httpx.Localize(r, out.Warnings[i].Message)
	}
	return httpx.OK(w, out)
}

// detectImportFormat guesses the format from the file name and content.
func detectImportFormat(filename, content string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	head := content
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	switch {
	case name == "prefs.js" || name == "user.js" || strings.Contains(head, "user_pref("):
		return fmtTBPrefs
	case name == "msgfilterrules.dat" || tbHeaderRe.MatchString(head):
		return fmtThunderbird
	case strings.HasSuffix(name, ".xml") || strings.Contains(head, "<feed") && strings.Contains(head, "apps:property"):
		if strings.Contains(head, "apps:property") || strings.Contains(head, "<feed") {
			return fmtGmail
		}
	case strings.HasSuffix(name, ".sieve") || strings.HasSuffix(name, ".siv") || sieveHintRe.MatchString(head):
		return fmtSieve
	}
	return ""
}

var (
	tbHeaderRe  = regexp.MustCompile(`(?m)^(version="\d+"|name=".*"\s*\n\s*enabled="(yes|no)")`)
	sieveHintRe = regexp.MustCompile(`(?m)^\s*(require\s*[\["]|if\s+(header|address|envelope|anyof|allof|not|exists|size|true|false)\b|fileinto\b)`)
)

func (s *Service) importRules(ctx context.Context, userID string, in ruleImportRequest) (*RuleImportResult, error) {
	if len(in.Content) > maxImportContent {
		return nil, httpx.E(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "The file is too big: 2 MB at most")
	}
	if strings.TrimSpace(in.Content) == "" {
		return nil, httpx.BadRequest("The file is empty")
	}
	format := in.Format
	if format == "" {
		format = detectImportFormat(in.Filename, in.Content)
		if format == "" {
			return nil, httpx.BadRequest("This doesn't look like a Gmail filter export, a Sieve script or a Thunderbird filter file")
		}
	}
	var parsed *parsedImport
	var err error
	switch format {
	case fmtGmail:
		parsed, err = parseGmailFilters(in.Content)
	case fmtSieve:
		parsed, err = parseSieveScript(in.Content)
	case fmtThunderbird:
		parsed, err = parseThunderbirdFilters(in.Content)
	case fmtTBPrefs:
		parsed, err = parseThunderbirdPrefs(in.Content)
	default:
		return nil, httpx.BadRequest("Unknown format %q", format)
	}
	if err != nil {
		return nil, httpx.BadRequest("%s", err.Error())
	}
	out := &RuleImportResult{Format: format, Rules: []any{}, Skipped: []importSkip{}, Warnings: []importWarning{},
		Signatures: []importSignature{}}
	out.Warnings = append(out.Warnings, parsed.Warnings...)
	if len(parsed.Filters) > maxImportRules {
		out.Warnings = append(out.Warnings, importWarning{Message: fmt.Sprintf("Only the first %d filters were imported", maxImportRules)})
		parsed.Filters = parsed.Filters[:maxImportRules]
	}
	if err := s.importSignatures(ctx, userID, in, parsed.Signatures, out); err != nil {
		return nil, err
	}
	if len(parsed.Filters) == 0 {
		return out, nil
	}
	if in.MailboxID != "" {
		if _, err := s.core.MailboxEmail(ctx, userID, in.MailboxID); err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return nil, httpx.BadRequest("Unknown mailbox %q", in.MailboxID)
			}
			return nil, httpx.Internal(err)
		}
	}
	fm, err := s.newFolderMapper(ctx, userID, in.MailboxID, parsed.Filters)
	if err != nil {
		return nil, err
	}
	for _, f := range parsed.Filters {
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = "Imported rule"
		}
		if len(name) > 200 {
			name = name[:200]
		}
		if f.Skip != "" {
			out.Skipped = append(out.Skipped, importSkip{Name: name, Reason: f.Skip})
			continue
		}
		f.Name = name
		rule, warns, skip := s.buildImportedRule(ctx, userID, in, f, fm)
		if skip != "" {
			out.Skipped = append(out.Skipped, importSkip{Name: name, Reason: skip})
			continue
		}
		for _, w := range append(append([]string{}, f.Warnings...), warns...) {
			out.Warnings = append(out.Warnings, importWarning{Name: name, Message: w})
		}
		if in.DryRun {
			if rule.Actions.MoveToFolderID != "" && fm.placeholder(rule.Actions.MoveToFolderID) {
				rule.Actions.MoveToFolderID = ""
			}
			for i := range rule.Steps {
				if fm.placeholder(rule.Steps[i].FolderID) {
					rule.Steps[i].FolderID = ""
				}
			}
			out.Rules = append(out.Rules, importedRuleInput{Name: rule.Name, Enabled: rule.Enabled, Query: rule.Query,
				MailboxIDs: rule.MailboxIDs, Conditions: rule.Conditions, Exceptions: rule.Exceptions, Match: rule.Match,
				Mode: rule.Mode, Actions: rule.Actions, Steps: rule.Steps, StopProcessing: rule.StopProcessing, Trigger: rule.Trigger,
				IntervalMinutes: rule.IntervalMinutes})
			continue
		}
		rule.ID = s.newID(ids.Rule)
		if err := s.insertRule(ctx, userID, rule, true); err != nil {
			return nil, txErr(err)
		}
		out.Rules = append(out.Rules, *rule)
		out.Created++
	}
	return out, nil
}

// buildImportedRule maps a filter to a validated rule (folder paths through
// fm; on dryRun missing folders get placeholders). skip is a user-facing
// reason it can't be imported.
func (s *Service) buildImportedRule(ctx context.Context, userID string, in ruleImportRequest, f *importedFilter,
	fm *folderMapper) (*mailapi.Rule, []string, string) {
	var warns []string
	rule := &mailapi.Rule{Name: f.Name, Enabled: f.Enabled, Query: f.Query, MailboxIDs: []string{}, Conditions: f.Conditions,
		Exceptions: f.Exceptions, Match: f.Match, Mode: mailapi.RuleModeTest, Actions: f.Actions, StopProcessing: f.Stop,
		Trigger: f.Trigger}
	if in.MailboxID != "" {
		rule.MailboxIDs = []string{in.MailboxID}
	}
	if f.MoveTo != "" {
		id, w := fm.folder(ctx, f.MoveTo, in.DryRun)
		if w != "" {
			warns = append(warns, w)
		}
		rule.Actions.MoveToFolderID = id
		if id != "" {
			rule.Actions.Archive = false // the move is the location change
		}
	}
	steps := append([]mailapi.RuleStep{}, f.Steps...)
	for _, p := range f.CopyTo {
		id, w := fm.folder(ctx, p, in.DryRun)
		if w != "" {
			warns = append(warns, w)
		}
		if id != "" {
			steps = append(steps, mailapi.RuleStep{Type: mailapi.StepCopy, FolderID: id})
		}
	}
	rule.Steps = steps
	if rule.Trigger == mailapi.TriggerPeriodic && rule.IntervalMinutes == 0 {
		rule.IntervalMinutes = mailapi.DefaultRuleInterval
	}
	if !rulematch.HasLegacyAction(rule.Actions) && len(rule.Steps) == 0 {
		return rule, warns, "Nothing in it that Postern can do"
	}
	if rule.Query == "" && len(rule.Conditions) == 0 && len(rule.Exceptions) > 0 {
		rule.Query = "in:all" // "all mail except …": a rule needs a query or a condition
	}
	if rule.Query == "" && len(rule.Conditions) == 0 && rule.Trigger != mailapi.TriggerManual {
		return rule, warns, "It applies to all mail"
	}
	if err := s.validateRule(ctx, userID, rule); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status < 500 {
			return rule, warns, he.Message
		}
		return rule, warns, "It couldn't be checked: " + err.Error()
	}
	return rule, warns, ""
}

// ─── folder names → folder ids ───

type folderMapper struct {
	s         *Service
	userID    string
	mailboxID string
	byPath    map[string]string // lower-case normalised path → id
	created   map[string]string
	// err: folders are needed but there's no mailbox to put them in.
	err string
}

const placeholderFolder = "import-folder:"

func (fm *folderMapper) placeholder(id string) bool { return strings.HasPrefix(id, placeholderFolder) }

func (s *Service) newFolderMapper(ctx context.Context, userID, mailboxID string, filters []*importedFilter) (*folderMapper, error) {
	fm := &folderMapper{s: s, userID: userID, mailboxID: mailboxID, byPath: map[string]string{}, created: map[string]string{}}
	need := false
	for _, f := range filters {
		need = need || f.Skip == "" && (f.MoveTo != "" || len(f.CopyTo) > 0)
	}
	if !need {
		return fm, nil
	}
	rc := s.ruleCore()
	if rc == nil {
		fm.err = "Folders can't be looked up here"
		return fm, nil
	}
	folders, err := rc.MailboxFolders(ctx, userID, mailboxID)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if mailboxID == "" {
		mbx := map[string]bool{}
		for _, f := range folders {
			mbx[f.MailboxID] = true
		}
		if len(mbx) != 1 {
			return nil, httpx.BadRequest("Choose the mailbox these rules are for: they move mail into folders")
		}
		for id := range mbx {
			fm.mailboxID = id
		}
	}
	for _, f := range folders {
		if f.MailboxID != fm.mailboxID {
			continue
		}
		fm.byPath[strings.ToLower(f.Path)] = f.ID
		if f.Role != "" && f.Role != "custom" {
			if _, ok := fm.byPath["\x00role:"+f.Role]; !ok {
				fm.byPath["\x00role:"+f.Role] = f.ID
			}
		}
	}
	return fm, nil
}

// folderCandidates are the ways a source folder name may be written here:
// "/" or "." as separator, with or without a leading INBOX.
func folderCandidates(p string) []string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	out := []string{p}
	add := func(x string) {
		x = strings.Trim(x, "/")
		if x != "" && !contains(out, x) {
			out = append(out, x)
		}
	}
	if !strings.Contains(p, "/") && strings.Contains(p, ".") {
		add(strings.ReplaceAll(p, ".", "/"))
	}
	for _, x := range append([]string{}, out...) {
		lx := strings.ToLower(x)
		if strings.HasPrefix(lx, "inbox/") {
			add(x[len("inbox/"):])
		}
	}
	return out
}

var roleNames = map[string]string{"inbox": "inbox", "sent": "sent", "sent items": "sent", "sent mail": "sent", "[gmail]/sent mail": "sent",
	"trash": "trash", "deleted items": "trash", "deleted messages": "trash", "[gmail]/trash": "trash", "junk": "spam", "spam": "spam",
	"junk e-mail": "spam", "junk email": "spam", "[gmail]/spam": "spam", "archive": "archive", "archives": "archive",
	"drafts": "drafts", "[gmail]/drafts": "drafts"}

// folder resolves a path to a folder id, creating it on a real import. On
// dryRun a missing folder gets a placeholder id and a warning.
func (fm *folderMapper) folder(ctx context.Context, p string, dryRun bool) (string, string) {
	if fm.err != "" {
		return "", fm.err
	}
	cands := folderCandidates(p)
	for _, c := range cands {
		if id := fm.byPath[strings.ToLower(c)]; id != "" {
			return id, ""
		}
		if role := roleNames[strings.ToLower(c)]; role != "" {
			if id := fm.byPath["\x00role:"+role]; id != "" {
				return id, ""
			}
		}
	}
	want := cands[len(cands)-1]
	if id, ok := fm.created[strings.ToLower(want)]; ok {
		return id, ""
	}
	if dryRun {
		id := placeholderFolder + want
		fm.created[strings.ToLower(want)] = id
		return id, fmt.Sprintf("The folder “%s” will be created", want)
	}
	f, err := fm.s.ruleCore().CreateFolderPath(ctx, fm.userID, fm.mailboxID, want)
	if err != nil {
		var he *httpx.Error
		msg := err.Error()
		if errors.As(err, &he) {
			msg = he.Message
		}
		return "", fmt.Sprintf("The folder “%s” couldn't be created (%s), so the rule doesn't move mail there", want, msg)
	}
	fm.created[strings.ToLower(want)] = f.ID
	fm.byPath[strings.ToLower(f.Path)] = f.ID
	return f.ID, fmt.Sprintf("Created the folder “%s”", want)
}

// ─── signatures ───

func (s *Service) importSignatures(ctx context.Context, userID string, in ruleImportRequest, sigs []importSignature, out *RuleImportResult) error {
	if len(sigs) == 0 {
		return nil
	}
	var idents []mailapi.Identity
	if in.Signatures && !in.DryRun {
		var err error
		if idents, err = s.core.Identities(ctx, userID); err != nil {
			return httpx.Internal(err)
		}
	}
	rc := s.ruleCore()
	for _, sg := range sigs {
		if in.Signatures && !in.DryRun && rc != nil {
			for _, id := range idents {
				if !strings.EqualFold(id.Email, sg.Email) || strings.TrimSpace(id.SignatureHTML) != "" {
					continue
				}
				ok, err := rc.SetSignatureIfEmpty(ctx, userID, id.ID, sg.HTML)
				if err != nil {
					return httpx.Internal(err)
				}
				sg.Applied = sg.Applied || ok
			}
		}
		out.Signatures = append(out.Signatures, sg)
	}
	return nil
}

// textToHTML turns a plain-text signature into HTML.
func textToHTML(t string) string {
	t = strings.ReplaceAll(strings.TrimSpace(t), "\r\n", "\n")
	if t == "" {
		return ""
	}
	return strings.ReplaceAll(html.EscapeString(t), "\n", "<br>")
}

// ─── shared condition helpers ───

func addrCond(part, op, value string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondAddress, Part: part, Op: op, Value: value}
}

func textCond(part, op, value string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondText, Part: part, Op: op, Value: value}
}

func headerCond(name, op, value string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondHeader, Name: name, Op: op, Value: value}
}

// globToRegex turns a wildcard pattern (* and ?) into an anchored regex.
func globToRegex(g string) string {
	var b strings.Builder
	b.WriteString("^")
	esc := false
	for _, r := range g {
		switch {
		case esc:
			b.WriteString(regexp.QuoteMeta(string(r)))
			esc = false
		case r == '\\':
			esc = true
		case r == '*':
			b.WriteString(".*")
		case r == '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return b.String()
}

// negate returns the condition that matches exactly when c does not (ok
// false when there's none).
func negate(c mailapi.RuleCondition) (mailapi.RuleCondition, bool) {
	switch {
	case c.Kind == mailapi.CondAddress && c.Op == "contains", c.Kind == mailapi.CondText && c.Op == "contains":
		c.Op = "not_contains"
	case c.Kind == mailapi.CondAddress && c.Op == "not_contains", c.Kind == mailapi.CondText && c.Op == "not_contains":
		c.Op = "contains"
	case c.Kind == mailapi.CondHeader && c.Op == "exists":
		c.Op = "not_exists"
	case c.Kind == mailapi.CondHeader && c.Op == "not_exists":
		c.Op = "exists"
	case c.Kind == mailapi.CondHasAttachments, c.Kind == mailapi.CondIsReply, c.Kind == mailapi.CondIsAutomated:
		c.Flag = !c.Flag
	case c.Kind == mailapi.CondSize:
		// "not over N" = under N+1 (sizes are whole KB here)
		if c.Op == "gt" {
			c.Op, c.KB = "lt", c.KB+1
		} else {
			c.Op, c.KB = "gt", max(c.KB-1, 1)
		}
	default:
		return c, false
	}
	return c, true
}
