package automation

import (
	"testing"

	"postern/hub/internal/mail/mailapi"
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
	if !remapRule(&r, map[string]string{"fld_a": "fld_x", "fld_b": "fld_y"}, nil) {
		t.Fatal("no change reported")
	}
	if r.Actions.MoveToFolderID != "fld_x" || r.Steps[0].FolderID != "fld_y" || r.Steps[1].FolderID != "fld_c" {
		t.Fatalf("remapped %+v", r)
	}
	if remapRule(&r, map[string]string{"fld_q": "fld_z"}, map[string]string{"A": "B"}) {
		t.Fatal("change reported for an unrelated map")
	}
}
