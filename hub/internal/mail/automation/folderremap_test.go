package automation

import (
	"testing"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/query"
)

func TestRemapInPaths(t *testing.T) {
	paths := map[string]string{"Clients/Acme": "Kunden/Acme GmbH", "Old": "New"}
	cases := map[string]string{
		`from:x in:Clients/Acme`:           `from:x in:"Kunden/Acme GmbH"`,
		`-in:"clients/acme" is:unread`:     `-in:"Kunden/Acme GmbH" is:unread`,
		`in:Clients/Acme/2026`:             `in:"Kunden/Acme GmbH/2026"`,
		`in:Clients/Acmex`:                 `in:Clients/Acmex`,
		`(in:Old OR in:inbox) subject:Old`: `(in:New OR in:inbox) subject:Old`,
		`login:Old`:                        `login:Old`,
	}
	for in, want := range cases {
		if got := RemapInPaths(in, paths); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestRemapRule(t *testing.T) {
	r := mailapi.Rule{Actions: mailapi.RuleActions{MoveToFolderID: "fld_a"},
		Steps: []mailapi.RuleStep{{Type: "copy", FolderID: "fld_b"}, {Type: "copy", FolderID: "fld_c"}}}
	if !remapRule(&r, "mbx_a", map[string]string{"fld_a": "fld_x", "fld_b": "fld_y"}, nil, nil) {
		t.Fatal("no change reported")
	}
	if r.Actions.MoveToFolderID != "fld_x" || r.Steps[0].FolderID != "fld_y" || r.Steps[1].FolderID != "fld_c" {
		t.Fatalf("remapped %+v", r)
	}
	if remapRule(&r, "mbx_a", map[string]string{"fld_q": "fld_z"}, map[string]string{"A": "B"}, nil) {
		t.Fatal("change reported for an unrelated map")
	}
}

func TestRemapRuleMailboxScope(t *testing.T) {
	paths := map[string]string{"Work": "Job"}
	cases := []struct {
		name   string
		mbx    []string
		alsoIn map[string]bool
		query  string
		want   string
	}{
		{"other mailbox", []string{"mbx_b"}, map[string]bool{"mbx_b": true}, "in:Work", "in:Work"},
		{"renamed mailbox only", []string{"mbx_a"}, map[string]bool{"mbx_b": true}, "in:Work", "in:Job"},
		{"both, other has the folder", []string{"mbx_b", "mbx_a"}, map[string]bool{"mbx_b": true}, "in:Work", "(in:Work OR in:Job)"},
		{"both, other lacks the folder", []string{"mbx_b", "mbx_a"}, map[string]bool{}, "in:Work", "in:Job"},
		{"all mailboxes, other has the folder", nil, map[string]bool{"mbx_b": true}, "from:x -in:Work/2026", "from:x -(in:Work/2026 OR in:Job/2026)"},
		{"all mailboxes, single mailbox", nil, map[string]bool{}, "in:Work", "in:Job"},
		{"already widened", nil, map[string]bool{"mbx_b": true}, "(in:Work OR in:Job) is:unread", "(in:Work OR in:Job) is:unread"},
	}
	for _, c := range cases {
		r := mailapi.Rule{MailboxIDs: c.mbx, Query: c.query}
		changed := remapRule(&r, "mbx_a", nil, paths, c.alsoIn)
		if r.Query != c.want || changed != (c.query != c.want) {
			t.Errorf("%s: %q → %q (changed %v), want %q", c.name, c.query, r.Query, changed, c.want)
		}
		if _, err := query.Parse(r.Query); err != nil {
			t.Errorf("%s: %q doesn't parse: %v", c.name, r.Query, err)
		}
	}
	// Remapping again doesn't nest the widened terms.
	r := mailapi.Rule{Query: "in:Work"}
	remapRule(&r, "mbx_a", nil, paths, map[string]bool{"mbx_b": true})
	if remapRule(&r, "mbx_a", nil, paths, map[string]bool{"mbx_b": true}) || r.Query != "(in:Work OR in:Job)" {
		t.Errorf("second remap → %q", r.Query)
	}
}
