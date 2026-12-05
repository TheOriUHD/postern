package automation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
)

// Import from MailManager (RULES-PLAN §3.9, docs/dev/rules/PHASE-C.md):
// `postern-hub import-mailmanager <mailmanager.db> [--user <email>]
// [--dry-run]` reads MailManager's SQLite database (read-only), maps its
// accounts to the user's Postern mailboxes by address and creates its rules
// in Test mode. Re-running it creates nothing twice: the Postern rule id is
// derived from the user, the MailManager rule id and the mailbox.
//
// Not imported: scripts (rules that run one are skipped), captured mail
// (MailManager encrypts it with its own key file), alert channels, the
// activity log and users.

// MMImportResult is the report of an import.
type MMImportResult struct {
	DryRun    bool
	Mailboxes []MMMailbox
	Rules     []MMRuleResult
}

// MMMailbox is how one MailManager account was mapped.
type MMMailbox struct {
	Address   string
	MailboxID string // "" = no Postern mailbox with this address
}

// MMRuleResult is what happened to one MailManager rule (once per mailbox
// when a rule for all accounts moves or copies to a folder).
type MMRuleResult struct {
	MMID    string
	Name    string
	Mailbox string // address, "" = several / all
	// Status: imported | would_import | exists | skipped
	Status string
	RuleID string
	Reason string   // skipped: why
	Notes  []string // imported: what was changed on the way
}

// Counts returns imported (or would import), already there and skipped.
func (r *MMImportResult) Counts() (imported, exists, skipped int) {
	for _, x := range r.Rules {
		switch x.Status {
		case "imported", "would_import":
			imported++
		case "exists":
			exists++
		default:
			skipped++
		}
	}
	return
}

// Print writes the report for people.
func (r *MMImportResult) Print(w io.Writer) {
	if r.DryRun {
		fmt.Fprintln(w, "Dry run: nothing was changed.")
	}
	fmt.Fprintln(w, "\nMailboxes:")
	for _, m := range r.Mailboxes {
		if m.MailboxID == "" {
			fmt.Fprintf(w, "  %s → no Postern mailbox with this address (its rules are skipped)\n", m.Address)
		} else {
			fmt.Fprintf(w, "  %s → Postern mailbox %s\n", m.Address, m.MailboxID)
		}
	}
	section := func(title string, want ...string) {
		var rows []MMRuleResult
		for _, x := range r.Rules {
			for _, st := range want {
				if x.Status == st {
					rows = append(rows, x)
				}
			}
		}
		if len(rows) == 0 {
			return
		}
		fmt.Fprintf(w, "\n%s:\n", title)
		for _, x := range rows {
			where := ""
			if x.Mailbox != "" {
				where = " [" + x.Mailbox + "]"
			}
			switch x.Status {
			case "skipped":
				fmt.Fprintf(w, "  - %q%s: %s\n", x.Name, where, x.Reason)
			default:
				fmt.Fprintf(w, "  + %q%s → %s\n", x.Name, where, x.RuleID)
				for _, n := range x.Notes {
					fmt.Fprintf(w, "      %s\n", n)
				}
			}
		}
	}
	if r.DryRun {
		section("Would be imported (in Test mode)", "would_import")
	} else {
		section("Imported (in Test mode)", "imported")
	}
	section("Already imported earlier (left as they are)", "exists")
	section("Skipped", "skipped")
	fmt.Fprintln(w, "\nNot imported: captured mail (MailManager encrypts it with its own key; download it there first if you need it),")
	fmt.Fprintln(w, "alert channels (set them up in Settings → Notifications), the activity log and MailManager users.")
	in, ex, sk := r.Counts()
	verb := "imported"
	if r.DryRun {
		verb = "would be imported"
	}
	fmt.Fprintf(w, "\n%d %s, %d already there, %d skipped.\n", in, verb, ex, sk)
	if in > 0 {
		fmt.Fprintln(w, "The rules are in Test mode: they only record what they would do (Settings → Rules → Activity).")
		fmt.Fprintln(w, "Compare with MailManager for a few days, then switch them to Live and stop MailManager's rules.")
		fmt.Fprintln(w, "Never let both enforce the same redirect.")
	}
}

// mmRule is a row of MailManager's rules table with its definition.
type mmRule struct {
	ID, AccountID, Name, Mode string
	Enabled                   bool
	Position                  int
	Def                       struct {
		Match          string            `json:"match"`
		Conditions     []json.RawMessage `json:"conditions"`
		Exceptions     []json.RawMessage `json:"exceptions"`
		Actions        []mmAction        `json:"actions"`
		StopProcessing bool              `json:"stopProcessing"`
	}
	DefErr error
}

type mmAction struct {
	Type          string   `json:"type"`
	To            []string `json:"to"`
	SubjectPrefix *string  `json:"subjectPrefix"`
	Comment       string   `json:"comment"`
	AsAttachment  bool     `json:"asAttachment"`
	KeepSentCopy  *bool    `json:"keepSentCopy"`
	Text          string   `json:"text"`
	Folder        string   `json:"folder"`
	Permanent     bool     `json:"permanent"`
	Message       string   `json:"message"`
	URL           string   `json:"url"`
	ScriptID      string   `json:"scriptId"`
}

// OpenMailManagerDB opens MailManager's database read-only.
func OpenMailManagerDB(ctx context.Context, path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+abs+"?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('rules', 'accounts')`).Scan(&n); err != nil {
		db.Close()
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if n != 2 {
		db.Close()
		return nil, fmt.Errorf("%s does not look like a MailManager database (no rules and accounts tables)", path)
	}
	return db, nil
}

// ImportMailManager imports the rules of a MailManager database for a user.
func (s *Service) ImportMailManager(ctx context.Context, mm *sql.DB, userID string, dryRun bool) (*MMImportResult, error) {
	res := &MMImportResult{DryRun: dryRun}
	accounts := map[string]string{} // MailManager account id → address
	rows, err := mm.QueryContext(ctx, `SELECT id, mailbox_address FROM accounts ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("read MailManager accounts: %w", err)
	}
	var accountOrder []string
	for rows.Next() {
		var id, addr string
		if err := rows.Scan(&id, &addr); err != nil {
			rows.Close()
			return nil, err
		}
		accounts[id] = strings.ToLower(strings.TrimSpace(addr))
		accountOrder = append(accountOrder, id)
	}
	rows.Close()

	// Postern mailboxes of the user by address.
	byAddr := map[string]string{}
	prow, err := s.d.Store.R.QueryContext(ctx, `SELECT id, email FROM mail_mailboxes WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	for prow.Next() {
		var id, email string
		if err := prow.Scan(&id, &email); err != nil {
			prow.Close()
			return nil, err
		}
		if k := strings.ToLower(strings.TrimSpace(email)); byAddr[k] == "" {
			byAddr[k] = id
		}
	}
	prow.Close()
	mapped := map[string]string{} // MailManager account id → Postern mailbox id
	for _, id := range accountOrder {
		addr := accounts[id]
		res.Mailboxes = append(res.Mailboxes, MMMailbox{Address: addr, MailboxID: byAddr[addr]})
		if byAddr[addr] != "" {
			mapped[id] = byAddr[addr]
		}
	}

	rules, err := readMMRules(ctx, mm)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		res.Rules = append(res.Rules, s.importMMRule(ctx, userID, r, accounts, accountOrder, mapped, dryRun)...)
	}
	return res, nil
}

func readMMRules(ctx context.Context, mm *sql.DB) ([]*mmRule, error) {
	rows, err := mm.QueryContext(ctx, `SELECT id, COALESCE(account_id, ''), name, enabled, mode, position, definition FROM rules ORDER BY position, created_at`)
	if err != nil {
		return nil, fmt.Errorf("read MailManager rules: %w", err)
	}
	defer rows.Close()
	var out []*mmRule
	for rows.Next() {
		r := &mmRule{}
		var enabled int
		var def string
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Name, &enabled, &r.Mode, &r.Position, &def); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		r.DefErr = json.Unmarshal([]byte(def), &r.Def)
		out = append(out, r)
	}
	return out, rows.Err()
}

// mmRuleID is the Postern id of an imported rule (stable across re-runs).
func mmRuleID(userID, mmID, mailboxID string) string {
	sum := sha256.Sum256([]byte("mailmanager\x00" + userID + "\x00" + mmID + "\x00" + mailboxID))
	enc := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))
	return ids.Rule + "_" + enc[:26]
}

func (s *Service) importMMRule(ctx context.Context, userID string, r *mmRule, accounts map[string]string, order []string,
	mapped map[string]string, dryRun bool) []MMRuleResult {
	base := MMRuleResult{MMID: r.ID, Name: r.Name}
	skip := func(reason string) []MMRuleResult {
		x := base
		x.Status, x.Reason = "skipped", reason
		return []MMRuleResult{x}
	}
	if r.DefErr != nil {
		return skip("its stored definition can't be read: " + r.DefErr.Error())
	}
	for _, a := range r.Def.Actions {
		if a.Type == "run_script" {
			return skip("it runs a script; Postern does not run scripts (use a webhook instead)")
		}
	}
	// Scope: the account's mailbox, or every mapped mailbox for a rule of all accounts.
	var scope []string
	var notes []string
	if r.AccountID != "" {
		addr, ok := accounts[r.AccountID]
		if !ok {
			return skip("its MailManager account no longer exists")
		}
		if mapped[r.AccountID] == "" {
			return skip("unknown mailbox: " + addr + " is not a mailbox of this Postern user")
		}
		scope = []string{mapped[r.AccountID]}
		base.Mailbox = addr
	} else {
		var missing []string
		for _, id := range order {
			if mapped[id] != "" {
				scope = append(scope, mapped[id])
			} else {
				missing = append(missing, accounts[id])
			}
		}
		if len(scope) == 0 {
			return skip("it applies to all MailManager mailboxes and none of them is a mailbox of this Postern user")
		}
		if len(missing) > 0 {
			notes = append(notes, "Not for "+strings.Join(missing, ", ")+" (not a Postern mailbox)")
		}
	}
	needsFolders := false
	for _, a := range r.Def.Actions {
		needsFolders = needsFolders || a.Type == "move" || a.Type == "copy"
	}
	// Folder ids differ per mailbox: a rule for several mailboxes that moves
	// or copies becomes one rule per mailbox.
	groups := [][]string{scope}
	if needsFolders && len(scope) > 1 {
		groups = nil
		for _, m := range scope {
			groups = append(groups, []string{m})
		}
	}
	var out []MMRuleResult
	for _, g := range groups {
		x := base
		x.Notes = append([]string(nil), notes...)
		key := ""
		if len(groups) > 1 || r.AccountID != "" {
			key = g[0]
		}
		if len(groups) > 1 {
			x.Mailbox = s.mailboxAddr(ctx, userID, g[0])
		}
		x.RuleID = mmRuleID(userID, r.ID, key)
		out = append(out, s.importMMRuleTo(ctx, userID, r, g, x, dryRun))
	}
	return out
}

func (s *Service) mailboxAddr(ctx context.Context, userID, mailboxID string) string {
	e, _ := s.core.MailboxEmail(ctx, userID, mailboxID)
	return e
}

// importMMRuleTo converts and stores one rule for a set of mailboxes.
func (s *Service) importMMRuleTo(ctx context.Context, userID string, r *mmRule, mailboxes []string, x MMRuleResult, dryRun bool) MMRuleResult {
	var owner string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT user_id FROM automation_rules WHERE id = ?`, x.RuleID).Scan(&owner); err == nil {
		if owner == userID {
			x.Status = "exists"
			return x
		}
		x.Status, x.Reason = "skipped", "its id is in use by another user"
		return x
	}
	rule := mailapi.Rule{ID: x.RuleID, Name: strings.TrimSpace(r.Name), Enabled: r.Enabled, MailboxIDs: mailboxes,
		Match: r.Def.Match, Mode: mailapi.RuleModeTest, StopProcessing: r.Def.StopProcessing}
	if rule.Name == "" {
		rule.Name = "MailManager rule"
	}
	if r.Mode == "live" {
		x.Notes = append(x.Notes, "Live in MailManager; imported in Test mode")
	}
	var err error
	if rule.Conditions, err = mmConditions(r.Def.Conditions); err != nil {
		x.Status, x.Reason = "skipped", "a condition can't be read: "+err.Error()
		return x
	}
	if rule.Exceptions, err = mmConditions(r.Def.Exceptions); err != nil {
		x.Status, x.Reason = "skipped", "an exception can't be read: "+err.Error()
		return x
	}
	if len(rule.Conditions) == 0 {
		// MailManager: no conditions = every message. Postern needs a
		// condition; every message has a From header.
		rule.Conditions = []mailapi.RuleCondition{{Kind: "header", Name: "From", Op: "exists"}}
		rule.Match = mailapi.RuleMatchAll
		x.Notes = append(x.Notes, "No conditions in MailManager (every message): imported as “Header From exists”")
	}
	for _, a := range r.Def.Actions {
		if why := s.mmAction(ctx, userID, mailboxes, a, &rule); why != "" {
			x.Status, x.Reason = "skipped", why
			return x
		}
	}
	if err := s.validateRule(ctx, userID, &rule); err != nil {
		msg := err.Error()
		var he *httpx.Error
		if errors.As(err, &he) {
			msg = he.Message
		}
		x.Status, x.Reason = "skipped", "Postern can't use it as it is: "+msg
		return x
	}
	if dryRun {
		x.Status = "would_import"
		return x
	}
	if err := s.insertRule(ctx, userID, &rule, true); err != nil {
		x.Status, x.Reason = "skipped", "could not be saved: "+err.Error()
		return x
	}
	x.Status = "imported"
	return x
}

func mmConditions(raw []json.RawMessage) ([]mailapi.RuleCondition, error) {
	out := []mailapi.RuleCondition{}
	for _, b := range raw {
		var c mailapi.RuleCondition
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// mmAction adds one MailManager action to the rule ("" = done, else why the
// rule is skipped).
func (s *Service) mmAction(ctx context.Context, userID string, mailboxes []string, a mmAction, rule *mailapi.Rule) string {
	step := func(st mailapi.RuleStep) string {
		rule.Steps = append(rule.Steps, st)
		return ""
	}
	switch a.Type {
	case "redirect":
		return step(mailapi.RuleStep{Type: mailapi.StepRedirect, To: a.To, SubjectPrefix: a.SubjectPrefix})
	case "forward":
		return step(mailapi.RuleStep{Type: mailapi.StepForward, To: a.To, Comment: a.Comment, AsAttachment: a.AsAttachment, KeepSentCopy: a.KeepSentCopy})
	case "reply":
		return step(mailapi.RuleStep{Type: mailapi.StepReply, Text: a.Text, KeepSentCopy: a.KeepSentCopy})
	case "capture":
		return step(mailapi.RuleStep{Type: mailapi.StepCapture})
	case "delete":
		return step(mailapi.RuleStep{Type: mailapi.StepDelete, Permanent: a.Permanent})
	case "mark_unread":
		return step(mailapi.RuleStep{Type: mailapi.StepMarkUnread})
	case "unflag":
		return step(mailapi.RuleStep{Type: mailapi.StepUnflag})
	case "mark_read":
		rule.Actions.MarkRead = true
		return ""
	case "flag":
		rule.Actions.Flag = true
		return ""
	case "notify":
		// MailManager's notify goes to its alert channels.
		return step(mailapi.RuleStep{Type: mailapi.StepNotifyMessage, Message: strings.TrimSpace(a.Message), AlertChannels: true})
	case "webhook":
		return step(mailapi.RuleStep{Type: mailapi.StepWebhook, URL: a.URL})
	case "move", "copy":
		if len(mailboxes) != 1 {
			return "it moves or copies to a folder in several mailboxes"
		}
		id, ok := s.mmFolder(ctx, userID, mailboxes[0], a.Folder)
		if !ok {
			return fmt.Sprintf("folder %q is not in the mailbox", a.Folder)
		}
		if a.Type == "copy" {
			return step(mailapi.RuleStep{Type: mailapi.StepCopy, FolderID: id})
		}
		rule.Actions.MoveToFolderID = id
		return ""
	}
	return fmt.Sprintf("its action %q is not known to Postern", a.Type)
}

// mmFolder finds a folder of a mailbox by MailManager's folder name (an
// IMAP path such as "Archive" or "INBOX/Receipts").
func (s *Service) mmFolder(ctx context.Context, userID, mailboxID, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	type cand struct{ id, remote, path, fname string }
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, remote_id, path, name FROM mail_folders WHERE user_id = ? AND mailbox_id = ?`, userID, mailboxID)
	if err != nil {
		return "", false
	}
	var cs []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.id, &c.remote, &c.path, &c.fname) == nil {
			cs = append(cs, c)
		}
	}
	rows.Close()
	sort.Slice(cs, func(i, j int) bool { return cs[i].id < cs[j].id })
	norm := func(v string) string { return strings.ToLower(strings.NewReplacer(".", "/").Replace(v)) }
	for _, match := range []func(c cand) bool{
		func(c cand) bool { return c.remote == name },
		func(c cand) bool { return c.path == name },
		func(c cand) bool { return strings.EqualFold(c.path, name) || norm(c.path) == norm(name) },
		func(c cand) bool { return !strings.ContainsAny(name, "/.") && strings.EqualFold(c.fname, name) },
	} {
		for _, c := range cs {
			if match(c) {
				return c.id, true
			}
		}
	}
	return "", false
}
