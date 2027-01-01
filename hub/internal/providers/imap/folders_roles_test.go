package imap

import (
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
)

func TestFolderRolesByNameAndContent(t *testing.T) {
	mail := func(n uint32) *goimap.StatusData { return &goimap.StatusData{NumMessages: &n} }
	cases := []struct {
		name    string
		folders []*goimap.ListData
		want    map[string]provider.FolderRole
	}{
		{"German Outlook", list("Gesendete Elemente", "Gelöschte Elemente", "Entwürfe", "Junk-E-Mail", "Archiv"), map[string]provider.FolderRole{
			"Gesendete Elemente": provider.RoleSent, "Gelöschte Elemente": provider.RoleTrash, "Entwürfe": provider.RoleDrafts,
			"Junk-E-Mail": provider.RoleSpam, "Archiv": provider.RoleArchive}},
		{"Apple Mail, GMX", list("Sent Messages", "Deleted Messages", "Spamverdacht", "Gelöscht"), map[string]provider.FolderRole{
			"Sent Messages": provider.RoleSent, "Spamverdacht": provider.RoleSpam, "Deleted Messages": provider.RoleTrash, "Gelöscht": provider.RoleCustom}},
		{"decomposed umlaut", list("Entwu\u0308rfe"), map[string]provider.FolderRole{"Entwu\u0308rfe": provider.RoleDrafts}},
		{"the folder with mail wins", []*goimap.ListData{
			{Mailbox: "Sent", Delim: '.', Status: mail(0)}, {Mailbox: "Sent Items", Delim: '.', Status: mail(40)}},
			map[string]provider.FolderRole{"Sent Items": provider.RoleSent, "Sent": provider.RoleCustom}},
		{"both empty: the usual name", []*goimap.ListData{{Mailbox: "Deleted Items", Delim: '.'}, {Mailbox: "Trash", Delim: '.'}},
			map[string]provider.FolderRole{"Trash": provider.RoleTrash, "Deleted Items": provider.RoleCustom}},
		{"a special-use flag wins over mail", []*goimap.ListData{
			{Mailbox: "Sent", Delim: '.', Status: mail(40)}, {Mailbox: "Outgoing", Delim: '.', Attrs: []goimap.MailboxAttr{goimap.MailboxAttrSent}}},
			map[string]provider.FolderRole{"Outgoing": provider.RoleSent, "Sent": provider.RoleCustom}},
		{"a nested folder never beats a top one", []*goimap.ListData{
			{Mailbox: "Projects", Delim: '.'}, {Mailbox: "Projects.Sent", Delim: '.', Status: mail(9)}, {Mailbox: "Sent", Delim: '.'}},
			map[string]provider.FolderRole{"Sent": provider.RoleSent, "Projects.Sent": provider.RoleCustom}},
	}
	for _, c := range cases {
		a := &Adapter{}
		got := map[string]provider.FolderRole{}
		for _, f := range a.classify(c.folders) {
			got[f.RemoteID] = f.Role
		}
		for name, role := range c.want {
			if got[name] != role {
				t.Errorf("%s: %q is %q, want %q", c.name, name, got[name], role)
			}
		}
	}
}

func list(names ...string) []*goimap.ListData {
	out := []*goimap.ListData{{Mailbox: "INBOX", Delim: '.'}}
	for _, n := range names {
		out = append(out, &goimap.ListData{Mailbox: n, Delim: '.'})
	}
	return out
}
