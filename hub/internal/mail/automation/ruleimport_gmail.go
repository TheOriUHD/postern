package automation

import (
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"postern/hub/internal/mail/mailapi"
)

// Gmail filter export (Settings → Filters and Blocked Addresses → Export):
// an Atom feed whose entries carry apps:property name/value pairs. The
// criteria are Gmail search syntax, which Postern's query language mostly
// shares: simple values become conditions, the rest goes into the query.

type gmailFeed struct {
	XMLName xml.Name     `xml:"feed"`
	Entries []gmailEntry `xml:"entry"`
}

type gmailEntry struct {
	Title      string          `xml:"title"`
	Properties []gmailProperty `xml:"property"`
}

type gmailProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// simpleTermRe: a value that is one plain address, domain or word.
var simpleTermRe = regexp.MustCompile(`^[\p{L}\p{N}@._+=-]+$`)

// gmailOrTerms splits "a OR b", "a | b" and "{a b}" into simple terms (nil
// when the value is anything else).
func gmailOrTerms(v string) []string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
		v = strings.TrimSpace(v[1 : len(v)-1])
		v = strings.Join(strings.Fields(v), " OR ")
	} else if strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	v = strings.ReplaceAll(v, "|", " OR ")
	var out []string
	for _, part := range regexp.MustCompile(`\s+OR\s+`).Split(v, -1) {
		part = strings.TrimSpace(part)
		if !simpleTermRe.MatchString(part) || strings.HasPrefix(part, "-") {
			return nil
		}
		out = append(out, part)
	}
	return out
}

func parseGmailFilters(content string) (*parsedImport, error) {
	var feed gmailFeed
	if err := xml.Unmarshal([]byte(content), &feed); err != nil {
		return nil, errors.New("This isn't a readable Gmail filter file (mailFilters.xml)")
	}
	out := &parsedImport{}
	for i, e := range feed.Entries {
		props := map[string]string{}
		for _, p := range e.Properties {
			props[p.Name] = p.Value
		}
		out.Filters = append(out.Filters, gmailFilter(i+1, props))
	}
	if len(feed.Entries) == 0 {
		out.Warnings = append(out.Warnings, importWarning{Message: "The file has no filters"})
	}
	return out, nil
}

func gmailFilter(n int, p map[string]string) *importedFilter {
	f := &importedFilter{Enabled: true, Trigger: mailapi.TriggerNewMail, Match: mailapi.RuleMatchAll}
	f.Name = gmailName(n, p)
	var query []string
	type field struct {
		key, part, kind string
	}
	var multi []mailapi.RuleCondition // the one field with several alternatives
	multiField := 0
	criteria := 0
	for _, fd := range []field{{"from", "from", mailapi.CondAddress}, {"to", "any_recipient", mailapi.CondAddress},
		{"subject", "subject", mailapi.CondText}} {
		v := strings.TrimSpace(p[fd.key])
		if v == "" {
			continue
		}
		criteria++
		terms := gmailOrTerms(v)
		switch {
		case len(terms) == 1:
			f.Conditions = append(f.Conditions, mailapi.RuleCondition{Kind: fd.kind, Part: fd.part, Op: "contains", Value: terms[0]})
		case len(terms) > 1 && multiField == 0:
			multiField++
			for _, t := range terms {
				multi = append(multi, mailapi.RuleCondition{Kind: fd.kind, Part: fd.part, Op: "contains", Value: t})
			}
		default:
			query = append(query, fd.key+":("+v+")")
		}
	}
	if v := strings.TrimSpace(p["hasTheWord"]); v != "" {
		criteria++
		query = append(query, "("+v+")")
	}
	if v := strings.TrimSpace(p["doesNotHaveTheWord"]); v != "" {
		criteria++
		if len(strings.Fields(v)) > 1 && !strings.ContainsAny(v, "(){}\"") {
			query = append(query, "-{"+v+"}")
		} else {
			query = append(query, "-("+v+")")
		}
	}
	if p["hasAttachment"] == "true" {
		criteria++
		f.Conditions = append(f.Conditions, mailapi.RuleCondition{Kind: mailapi.CondHasAttachments, Flag: true})
	}
	if v := strings.TrimSpace(p["size"]); v != "" {
		criteria++
		if c, ok := gmailSize(v, p["sizeOperator"], p["sizeUnit"]); ok {
			f.Conditions = append(f.Conditions, c)
		} else {
			f.warn("The size criterion %q couldn't be read and was left out", v)
		}
	}
	if len(multi) > 0 {
		if len(f.Conditions) == 0 && len(query) == 0 {
			f.Conditions, f.Match = multi, mailapi.RuleMatchAny
		} else {
			// Several alternatives next to other criteria: the query says it.
			key := map[string]string{"from": "from", "any_recipient": "to", "subject": "subject"}[multi[0].Part]
			vals := make([]string, len(multi))
			for i, c := range multi {
				vals[i] = c.Value
			}
			query = append(query, key+":("+strings.Join(vals, " OR ")+")")
		}
	}
	f.Query = strings.Join(query, " ")
	if criteria == 0 {
		f.Skip = "It has no criteria Postern can read"
		return f
	}

	label := strings.TrimSpace(p["label"])
	if p["shouldTrash"] == "true" {
		f.Actions.Trash = true
	}
	if p["shouldArchive"] == "true" {
		if label != "" && !f.Actions.Trash {
			f.MoveTo, label = label, ""
		} else if !f.Actions.Trash {
			f.Actions.Archive = true
		}
	}
	if label != "" {
		f.CopyTo = append(f.CopyTo, label)
	}
	if p["shouldMarkAsRead"] == "true" {
		f.Actions.MarkRead = true
	}
	if p["shouldStar"] == "true" {
		f.Actions.Flag = true
	}
	if v := strings.TrimSpace(p["smartLabelToApply"]); v != "" {
		cat, exact := gmailCategory(v)
		if cat != "" {
			f.Actions.Category = cat
			if !exact {
				f.warn("The Gmail category %q is imported as Postern's %q", strings.TrimPrefix(v, "^smartlabel_"), cat)
			}
		}
	}
	if v := strings.TrimSpace(p["forwardTo"]); v != "" {
		f.Steps = append(f.Steps, mailapi.RuleStep{Type: mailapi.StepForward, To: []string{v}})
	}
	if p["shouldNeverSpam"] == "true" {
		f.warn("“Never send it to Spam” has no Postern equivalent and was left out")
	}
	if p["shouldAlwaysMarkAsImportant"] == "true" || p["shouldNeverMarkAsImportant"] == "true" {
		f.warn("Gmail's “important” marker has no Postern equivalent and was left out")
	}
	if p["cannedResponse"] != "" {
		f.warn("Sending a template (canned response) was left out")
	}
	if !f.hasAction() {
		f.Skip = "Nothing in it that Postern can do"
	}
	return f
}

func gmailName(n int, p map[string]string) string {
	for _, k := range []struct{ key, label string }{{"from", "From"}, {"to", "To"}, {"subject", "Subject"},
		{"hasTheWord", "Has"}, {"doesNotHaveTheWord", "Without"}} {
		if v := strings.TrimSpace(p[k.key]); v != "" {
			if len([]rune(v)) > 80 {
				v = string([]rune(v)[:80]) + "…"
			}
			return k.label + ": " + v
		}
	}
	return fmt.Sprintf("Gmail filter %d", n)
}

// gmailSize: size with sizeOperator s_sl (larger) / s_ss (smaller) and
// sizeUnit s_sb / s_skb / s_smb.
func gmailSize(v, op, unit string) (mailapi.RuleCondition, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || n <= 0 {
		return mailapi.RuleCondition{}, false
	}
	kb := n
	switch unit {
	case "s_sb":
		kb = n / 1024
	case "s_smb", "":
		if unit == "s_smb" {
			kb = n * 1024
		}
	}
	k := int(kb + 0.5)
	if k < 1 {
		k = 1
	}
	c := mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "gt", KB: k}
	if op == "s_ss" {
		c.Op = "lt"
	}
	return c, true
}

// gmailCategory maps a Gmail smart label to a Postern inbox category.
func gmailCategory(v string) (string, bool) {
	switch strings.TrimPrefix(strings.ToLower(v), "^smartlabel_") {
	case "personal":
		return "people", true
	case "notification":
		return "notifications", true
	case "promo":
		return "newsletters", true
	case "social", "group":
		return "notifications", false
	}
	return "", false
}
