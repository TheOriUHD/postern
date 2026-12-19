package automation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"postern/hub/internal/mail/mailapi"
)

func readImport(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ruleimport", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func condsJSON(cs []mailapi.RuleCondition) string {
	b, _ := json.Marshal(cs)
	return string(b)
}

func TestDetectImportFormat(t *testing.T) {
	for _, tc := range []struct{ file, name, want string }{
		{"mailFilters.xml", "mailFilters.xml", fmtGmail},
		{"mailFilters.xml", "", fmtGmail},
		{"roundcube.sieve", "", fmtSieve},
		{"chain.sieve", "filters.txt", fmtSieve},
		{"msgFilterRules.dat", "", fmtThunderbird},
		{"msgFilterRules.dat", "msgFilterRules.dat", fmtThunderbird},
		{"prefs.js", "", fmtTBPrefs},
	} {
		if got := detectImportFormat(tc.name, readImport(t, tc.file)); got != tc.want {
			t.Errorf("%s (%q): %q, want %q", tc.file, tc.name, got, tc.want)
		}
	}
	if got := detectImportFormat("notes.txt", "Shopping list\n- milk\n"); got != "" {
		t.Errorf("text: %q", got)
	}
}

func TestParseGmailFilters(t *testing.T) {
	p, err := parseGmailFilters(readImport(t, "mailFilters.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Filters) != 6 {
		t.Fatalf("filters: %d", len(p.Filters))
	}
	f := p.Filters[0]
	if f.Name != "From: newsletter@shop.example" || f.MoveTo != "Newsletters" || !f.Actions.MarkRead || f.Actions.Archive ||
		condsJSON(f.Conditions) != `[{"kind":"address","part":"from","op":"contains","value":"newsletter@shop.example"}]` || f.Query != "" {
		t.Errorf("newsletter: %+v", f)
	}
	f = p.Filters[1]
	if f.Match != "any" || len(f.Conditions) != 2 || f.Conditions[1].Value != "ceo@corp.example" || !f.Actions.Flag || len(f.Warnings) != 1 {
		t.Errorf("boss: %+v", f)
	}
	f = p.Filters[2]
	if f.Query != "(list:billing.corp.example)" || len(f.Conditions) != 2 || f.Conditions[1].Kind != "has_attachments" ||
		strings.Join(f.CopyTo, ",") != "Finance/Invoices" || len(f.Steps) != 1 || f.Steps[0].Type != "forward" || f.Steps[0].To[0] != "bookkeeping@accountant.example" {
		t.Errorf("invoices: %+v", f)
	}
	f = p.Filters[3]
	if f.Query != "-(unsubscribe)" || !f.Actions.Trash || condsJSON(f.Conditions) != `[{"kind":"size","op":"gt","kb":5120}]` {
		t.Errorf("big: %+v %s", f, condsJSON(f.Conditions))
	}
	f = p.Filters[4]
	if f.Actions.Category != "notifications" || len(f.Warnings) != 1 {
		t.Errorf("social: %+v", f)
	}
	if f = p.Filters[5]; f.Skip == "" || len(f.Warnings) != 1 {
		t.Errorf("important only: %+v", f)
	}
	if _, err := parseGmailFilters("<feed><entry>"); err == nil {
		t.Error("broken XML")
	}
}

func TestParseSieve(t *testing.T) {
	p, err := parseSieveScript(readImport(t, "roundcube.sieve"))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*importedFilter{}
	for _, f := range p.Filters {
		byName[f.Name] = f
	}
	if len(p.Filters) != 6 {
		t.Fatalf("filters: %d %+v", len(p.Filters), byName)
	}
	f := byName["Newsletters"]
	if f.Match != "any" || condsJSON(f.Conditions) != `[{"kind":"header","op":"contains","value":"newsletter","name":"list-id"},{"kind":"address","part":"from","op":"domain","value":"news.example"}]` ||
		f.MoveTo != "INBOX.Newsletters" || !f.Actions.MarkRead || !f.Stop || f.Skip != "" {
		t.Errorf("newsletters: %+v %s", f, condsJSON(f.Conditions))
	}
	// allof with an inner list: not expressible.
	if f := byName["Boss"]; f.Skip == "" {
		t.Errorf("boss: %+v", f)
	}
	if f := byName["Old rule"]; !strings.Contains(f.Skip, "turned off") {
		t.Errorf("disabled: %+v", f)
	}
	f = byName["Big mail"]
	if condsJSON(f.Conditions) != `[{"kind":"size","op":"gt","kb":10240}]` || f.MoveTo != "" || strings.Join(f.CopyTo, ",") != "Large" {
		t.Errorf("big: %+v", f)
	}
	f = byName["Not from friends"]
	if f.Skip != "" || len(f.Exceptions) != 2 || len(f.Conditions) != 0 {
		t.Errorf("not friends: %+v", f)
	}
	f = byName["Away"]
	if !strings.Contains(f.Skip, "Out of office") {
		t.Errorf("vacation only: %+v", f)
	}

	p, err = parseSieveScript(readImport(t, "chain.sieve"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Filters) != 6 {
		t.Fatalf("chain: %d", len(p.Filters))
	}
	jira, alerts, other, spam, promo, future := p.Filters[0], p.Filters[1], p.Filters[2], p.Filters[3], p.Filters[4], p.Filters[5]
	if condsJSON(jira.Conditions) != `[{"kind":"text","part":"subject","op":"contains","value":"[Jira]"}]` || jira.MoveTo != "Work/Jira" {
		t.Errorf("jira: %+v %s", jira, condsJSON(jira.Conditions))
	}
	if alerts.Conditions[0].Op != "regex" || alerts.Conditions[0].Value != `^alerts?@monitoring\.example$` || !alerts.Stop ||
		condsJSON(alerts.Exceptions) != condsJSON(jira.Conditions) {
		t.Errorf("alerts (elsif): %+v", alerts)
	}
	// else: neither of the earlier branches. The regex can't be negated, so
	// they stay exceptions and the rule has no condition: skipped.
	if other.Skip != "" || len(other.Conditions) != 0 || len(other.Exceptions) != 2 || other.MoveTo != "Other" {
		t.Errorf("else: %+v", other)
	}
	if spam.Skip != "" || len(spam.Steps) != 1 || spam.Steps[0].Type != "delete" || !spam.Stop || len(spam.Warnings) == 0 {
		t.Errorf("spam: %+v", spam)
	}
	if promo.Conditions[0].Part != "body" {
		t.Errorf("body: %+v", promo)
	}
	if future.Skip == "" {
		t.Errorf("currentdate: %+v", future)
	}

	for _, bad := range []string{`if header :is "x" "y" { stop;`, `fileinto "x"`, `if "x" {}`, `/* open`} {
		if _, err := parseSieveScript(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestSieveElse(t *testing.T) {
	p, err := parseSieveScript(`if address :contains "from" "a@x" { fileinto "A"; } else { fileinto "B"; }`)
	if err != nil {
		t.Fatal(err)
	}
	if e := p.Filters[1]; e.Skip != "" || condsJSON(e.Conditions) != `[{"kind":"address","part":"from","op":"not_contains","value":"a@x"}]` || len(e.Exceptions) != 0 {
		t.Errorf("else: %+v %s", e, condsJSON(e.Conditions))
	}
}

func TestParseThunderbird(t *testing.T) {
	p, err := parseThunderbirdFilters(readImport(t, "msgFilterRules.dat"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Filters) != 7 {
		t.Fatalf("filters: %d", len(p.Filters))
	}
	news, dev, old, tagged, sent, prio, local := p.Filters[0], p.Filters[1], p.Filters[2], p.Filters[3], p.Filters[4], p.Filters[5], p.Filters[6]
	if news.Match != "any" || len(news.Conditions) != 2 || news.Conditions[1].Op != "starts_with" || news.MoveTo != "INBOX/Newsletters" ||
		!news.Actions.MarkRead || news.Trigger != "newMail" || len(news.Warnings) != 1 {
		t.Errorf("newsletters: %+v", news)
	}
	if dev.Name != `Mailing list "dev"` || dev.Enabled || dev.Conditions[0].Kind != "header" || dev.Conditions[0].Name != "List-Id" ||
		dev.Conditions[1].Part != "any_recipient" || dev.Conditions[1].Op != "equals" || !dev.Stop || !dev.Actions.Flag ||
		strings.Join(dev.CopyTo, ",") != "Lists/Dev" {
		t.Errorf("dev: %+v", dev)
	}
	if old.Trigger != "manual" || condsJSON(old.Conditions) != `[{"kind":"age","op":"older","count":90,"unit":"days"},{"kind":"text","part":"subject","op":"not_contains","value":"keep"}]` ||
		!old.Actions.Trash {
		t.Errorf("old: %+v %s", old, condsJSON(old.Conditions))
	}
	if tagged.Skip == "" || len(tagged.Warnings) != 2 {
		t.Errorf("tagged: %+v", tagged)
	}
	if sent.Trigger != "send" || sent.Conditions[0].Op != "regex" || sent.Conditions[0].Value != `@client\.example$` ||
		strings.Join(sent.CopyTo, ",") != "Sent Copies" || sent.Steps[0].Type != "forward" {
		t.Errorf("sent: %+v", sent)
	}
	if !strings.Contains(prio.Skip, "priority") {
		t.Errorf("priority (all of): %+v", prio)
	}
	if local.Skip == "" || condsJSON(local.Conditions) != `[{"kind":"date_range","to":"2025-12-31"},{"kind":"size","op":"gt","kb":500}]` {
		t.Errorf("local: %+v %s", local, condsJSON(local.Conditions))
	}
	// Newer-than on arrival stays; older-than on arrival becomes periodic.
	p, _ = parseThunderbirdFilters("version=\"9\"\nname=\"x\"\nenabled=\"yes\"\ntype=\"1\"\naction=\"Mark read\"\ncondition=\"AND (age in days,is greater than,30)\"\n")
	if f := p.Filters[0]; f.Trigger != "periodic" || len(f.Warnings) != 1 {
		t.Errorf("age on arrival: %+v", f)
	}
}

func TestParseThunderbirdPrefs(t *testing.T) {
	p, err := parseThunderbirdPrefs(readImport(t, "prefs.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Signatures) != 2 {
		t.Fatalf("signatures: %+v", p.Signatures)
	}
	if s := p.Signatures[0]; s.Email != "alice@example.org" || s.Name != "Alice Example" || s.HTML != "<b>Alice Example</b><br>\nCEO – Example \"Corp\"" {
		t.Errorf("html: %+v", s)
	}
	if s := p.Signatures[1]; s.HTML != "Alice<br>-- <br>Sent from my desk &lt;3" {
		t.Errorf("plain: %q", s.HTML)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0].Message, "/Users/alice/sig.html") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	if got := jsString(`"\ud83d\ude00 \x41\/\'"`); got != "😀 A/'" {
		t.Errorf("jsString: %q", got)
	}
}

func TestImportEndpoint(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	h.core.AddRuleFolder(mailapi.RuleFolder{ID: "fld_news", MailboxID: "mbx_work", Name: "Newsletters", Path: "Newsletters"})
	sieve := readImport(t, "roundcube.sieve")

	// Folders are needed but more than one mailbox: choose one.
	var e apiErr
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": sieve, "dryRun": true}, &e); c != 400 ||
		!strings.Contains(e.Error.Message, "mailbox") {
		t.Errorf("no mailbox: %d %+v", c, e)
	}
	// Preview: nothing saved, nothing created.
	var res struct {
		Format   string            `json:"format"`
		Rules    []json.RawMessage `json:"rules"`
		Created  int               `json:"created"`
		Skipped  []importSkip      `json:"skipped"`
		Warnings []importWarning   `json:"warnings"`
	}
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": sieve, "filename": "roundcube.sieve", "mailboxId": "mbx_work", "dryRun": true}, &res); c != 200 {
		t.Fatalf("dry run: %d", c)
	}
	if res.Format != "sieve" || res.Created != 0 || len(res.Rules) != 3 || len(res.Skipped) != 3 || res.Skipped[2].Name != "Away" {
		t.Errorf("dry run: %+v", res)
	}
	var first importedRuleInput
	_ = json.Unmarshal(res.Rules[0], &first)
	if first.Name != "Newsletters" || first.Mode != "test" || !first.Enabled || first.Actions.MoveToFolderID != "fld_news" ||
		strings.Join(first.MailboxIDs, ",") != "mbx_work" || first.Trigger != "newMail" {
		t.Errorf("preview rule: %+v", first)
	}
	warned := false
	for _, w := range res.Warnings {
		warned = warned || w.Name == "Big mail" && strings.Contains(w.Message, "“Large” will be created")
	}
	if !warned {
		t.Errorf("warnings: %+v", res.Warnings)
	}
	var list struct{ Rules []mailapi.Rule }
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	if len(list.Rules) != 0 || len(h.core.CreatedFolders()) != 0 {
		t.Fatalf("dry run saved: %+v %v", list.Rules, h.core.CreatedFolders())
	}
	// Import.
	res.Rules = nil
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": sieve, "mailboxId": "mbx_work"}, &res); c != 200 {
		t.Fatalf("import: %d", c)
	}
	if res.Created != 3 || strings.Join(h.core.CreatedFolders(), ",") != "Large" {
		t.Errorf("import: %+v %v", res, h.core.CreatedFolders())
	}
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	if len(list.Rules) != 3 {
		t.Fatalf("rules: %d", len(list.Rules))
	}
	big := list.Rules[1]
	if big.Name != "Big mail" || big.Mode != "test" || len(big.Steps) != 1 || big.Steps[0].FolderID != "fld_new_large" {
		t.Errorf("big: %+v", big)
	}
	if nf := list.Rules[2]; nf.Name != "Not from friends" || len(nf.Exceptions) != 2 || nf.Steps[0].Type != "forward" || nf.Query != "in:all" {
		t.Errorf("not from friends: %+v", nf)
	}
}

func TestImportGmailAndThunderbirdEndpoint(t *testing.T) {
	h := newHarness(t, false)
	h.folders()
	var res RuleImportResult
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": readImport(t, "mailFilters.xml"), "mailboxId": "mbx_home"}, &res); c != 200 {
		t.Fatalf("gmail: %d", c)
	}
	if res.Format != "gmail" || res.Created != 5 || len(res.Skipped) != 1 {
		t.Errorf("gmail: created %d skipped %+v", res.Created, res.Skipped)
	}
	created := h.core.CreatedFolders()
	if strings.Join(created, ",") != "Newsletters,Finance/Invoices" {
		t.Errorf("folders: %v", created)
	}
	res = RuleImportResult{}
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"format": "thunderbird", "content": readImport(t, "msgFilterRules.dat"),
		"mailboxId": "mbx_work"}, &res); c != 200 {
		t.Fatalf("thunderbird: %d", c)
	}
	if res.Created != 4 || len(res.Skipped) != 3 {
		t.Errorf("thunderbird: created %d skipped %+v", res.Created, res.Skipped)
	}
	var list struct{ Rules []mailapi.Rule }
	h.do(user1, "GET", "/api/v1/rules", nil, &list)
	triggers := map[string]string{}
	for _, r := range list.Rules {
		triggers[r.Name] = r.Trigger
	}
	if triggers["Clean up old mail"] != "manual" || triggers["After sending"] != "send" || triggers["Newsletters"] != "newMail" {
		t.Errorf("triggers: %v", triggers)
	}
	// Errors.
	var e apiErr
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": "hello"}, &e); c != 400 {
		t.Errorf("unknown: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": strings.Repeat("x", maxImportContent+1)}, &e); c != 413 {
		t.Errorf("too big: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"format": "sieve", "content": "if {"}, &e); c != 400 {
		t.Errorf("broken: %d", c)
	}
}

func TestImportSignatures(t *testing.T) {
	h := newHarness(t, false)
	h.core.AddIdentity(user1, mailapi.Identity{ID: "idn_org", MailboxID: "mbx_work", Email: "Alice@example.org"})
	h.core.AddIdentity(user1, mailapi.Identity{ID: "idn_home2", MailboxID: "mbx_home", Email: "alice@home.example", SignatureHTML: "<p>Mine</p>"})
	prefs := readImport(t, "prefs.js")
	var res RuleImportResult
	if c := h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": prefs, "signatures": true, "dryRun": true}, &res); c != 200 {
		t.Fatalf("dry run: %d", c)
	}
	if res.Format != "thunderbird-prefs" || len(res.Signatures) != 2 || res.Signatures[0].Applied {
		t.Errorf("dry run: %+v", res)
	}
	res = RuleImportResult{}
	h.do(user1, "POST", "/api/v1/rules/import", map[string]any{"content": prefs, "signatures": true}, &res)
	if !res.Signatures[0].Applied || res.Signatures[1].Applied {
		t.Errorf("applied: %+v", res.Signatures)
	}
	id, _ := h.core.Identity(nil, user1, "idn_org")
	if !strings.Contains(id.SignatureHTML, "Alice Example") {
		t.Errorf("signature: %q", id.SignatureHTML)
	}
	home, _ := h.core.Identity(nil, user1, "idn_home2")
	if home.SignatureHTML != "<p>Mine</p>" {
		t.Errorf("overwrote: %q", home.SignatureHTML)
	}
}
