package mail

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func folderByPath(t *testing.T, e *testEnv, path string) *Folder {
	t.Helper()
	var fl struct{ Folders []Folder }
	e.getJSON("/api/v1/folders", userA, &fl)
	for i := range fl.Folders {
		if fl.Folders[i].Path == path {
			return &fl.Folders[i]
		}
	}
	return nil
}

func createFolder(t *testing.T, e *testEnv, mbx, name, parent string) Folder {
	t.Helper()
	body := map[string]any{"mailboxId": mbx, "name": name}
	if parent != "" {
		body["parentId"] = parent
	}
	resp, b := e.do("POST", "/api/v1/folders", userA, body)
	var f Folder
	if resp.StatusCode != 200 || json.Unmarshal(b, &f) != nil {
		t.Fatalf("create %s: %d %s", name, resp.StatusCode, b)
	}
	return f
}

// IMAP-like accounts: a rename gives the folder and its subfolders new ids;
// prefs, rules and the mail follow.
func TestFolderRenameMoveDeleteIMAP(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)

	clients := createFolder(t, e, m.ID, "Clients", "")
	acme := createFolder(t, e, m.ID, "Acme", clients.ID)
	if acme.Path != "Clients/Acme" || acme.ParentID != clients.ID {
		t.Fatalf("subfolder: %+v", acme)
	}
	ref := acct.Deliver(strings.TrimPrefix(acme.Path, ""), msg("a1@x", "Acme invoice", addr("A", "a@acme.test"), time.Now()))
	_ = ref
	e.sync(m.ID)
	if r, b := e.do("PATCH", "/api/v1/folders/"+acme.ID, userA, map[string]any{"favorite": true, "color": "#e5484d"}); r.StatusCode != 200 ||
		!strings.Contains(string(b), `"color":"#e5484d"`) {
		t.Fatalf("color: %s", b)
	}
	if r, _ := e.do("PATCH", "/api/v1/folders/"+acme.ID, userA, map[string]any{"color": "red"}); r.StatusCode != 400 {
		t.Fatal("bad colour accepted")
	}

	// A rule that files into Clients/Acme and searches in it.
	resp, b := e.do("POST", "/api/v1/rules", userA, map[string]any{"name": "Acme", "query": `from:acme.test -in:"Clients/Acme"`,
		"mailboxIds": []string{m.ID}, "actions": map[string]any{"moveToFolderId": acme.ID}})
	var rule mailapi.Rule
	if resp.StatusCode != 200 || json.Unmarshal(b, &rule) != nil {
		t.Fatalf("rule: %d %s", resp.StatusCode, b)
	}

	// System folders are protected.
	inbox := folderByPath(t, e, "Inbox")
	if r, _ := e.do("PUT", "/api/v1/folders/"+inbox.ID, userA, map[string]any{"name": "Post"}); r.StatusCode != 400 {
		t.Fatal("renamed the inbox")
	}
	if r, _ := e.do("DELETE", "/api/v1/folders/"+inbox.ID, userA, nil); r.StatusCode != 400 {
		t.Fatal("deleted the inbox")
	}
	// Bad names, loops, duplicates.
	if r, _ := e.do("PUT", "/api/v1/folders/"+clients.ID, userA, map[string]any{"name": "a/b"}); r.StatusCode != 400 {
		t.Fatal("slash accepted")
	}
	if r, _ := e.do("PUT", "/api/v1/folders/"+clients.ID, userA, map[string]any{"parentId": acme.ID}); r.StatusCode != 400 {
		t.Fatal("moved into its own subfolder")
	}
	createFolder(t, e, m.ID, "Customers", "")
	if r, _ := e.do("PUT", "/api/v1/folders/"+clients.ID, userA, map[string]any{"name": "customers"}); r.StatusCode != 409 {
		t.Fatal("duplicate name accepted")
	}
	if r, _ := e.do("POST", "/api/v1/folders", userA, map[string]any{"mailboxId": m.ID, "name": "Customers"}); r.StatusCode != 409 {
		t.Fatal("duplicate create accepted")
	}

	// Rename the parent: both get new ids.
	resp, b = e.do("PUT", "/api/v1/folders/"+clients.ID, userA, map[string]any{"name": "Kunden"})
	var renamed Folder
	if resp.StatusCode != 200 || json.Unmarshal(b, &renamed) != nil || renamed.Path != "Kunden" || renamed.ID == clients.ID {
		t.Fatalf("rename: %d %s", resp.StatusCode, b)
	}
	if folderByPath(t, e, "Clients") != nil || folderByPath(t, e, "Clients/Acme") != nil {
		t.Fatal("old folders still listed")
	}
	nacme := folderByPath(t, e, "Kunden/Acme")
	if nacme == nil || nacme.ParentID != renamed.ID || !nacme.Favorite || nacme.Color != "#e5484d" {
		t.Fatalf("child after rename: %+v", nacme)
	}
	var rules struct{ Rules []mailapi.Rule }
	e.getJSON("/api/v1/rules", userA, &rules)
	if len(rules.Rules) != 1 || rules.Rules[0].Actions.MoveToFolderID != nacme.ID || !strings.Contains(rules.Rules[0].Query, `-in:Kunden/Acme`) {
		t.Fatalf("rule after rename: %+v", rules.Rules)
	}
	e.sync(m.ID)
	if nacme = folderByPath(t, e, "Kunden/Acme"); nacme.TotalCount != 1 {
		t.Fatalf("mail after rename: %+v", nacme)
	}

	// Move Acme to the top level.
	resp, b = e.do("PUT", "/api/v1/folders/"+nacme.ID, userA, map[string]any{"parentId": nil})
	var moved Folder
	if resp.StatusCode != 200 || json.Unmarshal(b, &moved) != nil || moved.Path != "Acme" || moved.ParentID != "" {
		t.Fatalf("move: %d %s", resp.StatusCode, b)
	}

	// Delete: the mail goes to the trash.
	e.sync(m.ID)
	resp, b = e.do("DELETE", "/api/v1/folders/"+moved.ID, userA, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), moved.ID) {
		t.Fatalf("delete: %d %s", resp.StatusCode, b)
	}
	if folderByPath(t, e, "Acme") != nil {
		t.Fatal("deleted folder still listed")
	}
	e.sync(m.ID)
	if tr := folderByPath(t, e, "Trash"); tr.TotalCount != 1 {
		t.Fatalf("trash after delete: %+v", tr)
	}
	var prefs struct{ FolderPrefs []mailapi.FolderPref }
	e.getJSON("/api/v1/folder-prefs", userA, &prefs)
	for _, p := range prefs.FolderPrefs {
		if p.ID == moved.ID {
			t.Fatal("pref of a deleted folder kept")
		}
	}
	var mbs struct{ Mailboxes []Mailbox }
	e.getJSON("/api/v1/mailboxes", userA, &mbs)
	if mbs.Mailboxes[0].FolderDelete != "trash" {
		t.Fatalf("folderDelete: %+v", mbs.Mailboxes[0])
	}
}

// Gmail-like accounts keep label ids; deleting a label keeps the mail.
func TestFolderRenameDeleteLabels(t *testing.T) {
	acct := gmailAccount("me@gmail.example")
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	work := createFolder(t, e, m.ID, "Work", "")
	acct.Deliver("INBOX", msg("g1@x", "Hello", addr("B", "b@x.test"), time.Now(), func(pm *provider.Message) {
		pm.FolderRemoteIDs = []string{"INBOX", "Label_Work"}
	}))
	e.sync(m.ID)
	inbox := folderByPath(t, e, "Inbox")
	if r, _ := e.do("POST", "/api/v1/folders", userA, map[string]any{"mailboxId": m.ID, "name": "Sub", "parentId": inbox.ID}); r.StatusCode != 400 {
		t.Fatal("label under the inbox accepted")
	}
	resp, b := e.do("PUT", "/api/v1/folders/"+work.ID, userA, map[string]any{"name": "Job"})
	var f Folder
	if resp.StatusCode != 200 || json.Unmarshal(b, &f) != nil || f.ID != work.ID || f.Name != "Job" {
		t.Fatalf("rename label: %d %s", resp.StatusCode, b)
	}
	resp, _ = e.do("DELETE", "/api/v1/folders/"+work.ID, userA, nil)
	if resp.StatusCode != 200 {
		t.Fatal("delete label")
	}
	e.sync(m.ID)
	if ts := e.threads(userA, "inbox"); len(ts) != 1 {
		t.Fatalf("mail gone with the label: %d", len(ts))
	}
	var mbs struct{ Mailboxes []Mailbox }
	e.getJSON("/api/v1/mailboxes", userA, &mbs)
	if mbs.Mailboxes[0].FolderDelete != "keep" {
		t.Fatalf("folderDelete: %+v", mbs.Mailboxes[0])
	}
}

// A device engine wakes the mailbox when the Hub reports a folder it
// doesn't have (or one renamed or deleted), and not for count changes.
func TestFolderHintWakes(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	inbox := folderByPath(t, e, "Inbox")
	w := e.s.getWorker(m.ID, userA)
	drain := func() bool {
		select {
		case <-w.wakeCh:
			return true
		default:
			return false
		}
	}
	drain()
	same, _ := json.Marshal(inbox)
	e.s.folderHint(e.ctx, userA, false, inbox.ID, same)
	if drain() {
		t.Fatal("woke for an unchanged folder")
	}
	nf := Folder{ID: FolderID(m.ID, "New"), MailboxID: m.ID, Name: "New", Path: "New", Role: "custom"}
	b, _ := json.Marshal(nf)
	e.s.folderHint(e.ctx, userA, false, nf.ID, b)
	if !drain() {
		t.Fatal("no wake for a new folder")
	}
	e.s.folderHint(e.ctx, userA, true, inbox.ID, nil)
	if !drain() {
		t.Fatal("no wake for a deleted folder")
	}
	_ = fakeprovider.New
}
