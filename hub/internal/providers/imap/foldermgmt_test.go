package imap

import (
	"context"
	"errors"
	"testing"

	"postern/hub/internal/provider"
)

func TestRenameMoveDeleteFolders(t *testing.T) {
	e := newEnv(t, envOpts{})
	ctx := context.Background()
	e.user.EnsureMailbox("Clients")
	e.user.EnsureMailbox("Clients/Acme")
	e.user.EnsureMailbox("Clients/Acme/2026")
	e.add("Clients/Acme", "invoice", e.clock.Now())
	e.add("Clients/Acme/2026", "report", e.clock.Now())
	a := e.adapter()
	if got := a.FolderDeleteMail(); got != provider.FolderMailToTrash {
		t.Fatalf("FolderDeleteMail = %q", got)
	}

	// System folders are refused.
	if _, err := a.UpdateFolder(ctx, "INBOX", "Post", ""); !provider.IsPermanent(err) {
		t.Fatalf("rename INBOX: %v", err)
	}
	if err := a.DeleteFolder(ctx, "Trash"); !provider.IsPermanent(err) {
		t.Fatalf("delete Trash: %v", err)
	}
	// Into itself, and onto an existing name.
	if _, err := a.UpdateFolder(ctx, "Clients", "Clients", "Clients/Acme"); !provider.IsPermanent(err) {
		t.Fatalf("move into itself: %v", err)
	}
	e.user.EnsureMailbox("Kunden")
	if _, err := a.UpdateFolder(ctx, "Clients", "Kunden", ""); !errors.Is(err, provider.ErrFolderExists) {
		t.Fatalf("existing name: %v", err)
	}

	// Rename: the subfolders follow.
	f, err := a.UpdateFolder(ctx, "Clients", "Customers", "")
	if err != nil || f.RemoteID != "Customers" || f.Path != "Customers" {
		t.Fatalf("rename: %+v %v", f, err)
	}
	list, err := a.ListFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]provider.Folder{}
	for _, f := range list {
		paths[f.Path] = f
	}
	if paths["Customers/Acme"].ParentRemoteID != "Customers" || paths["Customers/Acme/2026"].RemoteID != "Customers/Acme/2026" {
		t.Fatalf("children after rename: %+v", list)
	}
	if _, ok := paths["Clients"]; ok {
		t.Fatal("old name still listed")
	}
	if m, err := e.user.Mailbox("Customers/Acme"); err != nil || m.Len() != 1 {
		t.Fatalf("mail after rename: %v", err)
	}

	// Move Acme under Kunden.
	f, err = a.UpdateFolder(ctx, "Customers/Acme", "Acme", "Kunden")
	if err != nil || f.RemoteID != "Kunden/Acme" || f.ParentRemoteID != "Kunden" {
		t.Fatalf("move: %+v %v", f, err)
	}

	// Delete: subfolders first, mail to the trash.
	if err := a.DeleteFolder(ctx, "Kunden/Acme"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Kunden/Acme", "Kunden/Acme/2026"} {
		if _, err := e.user.Mailbox(n); err == nil {
			t.Fatalf("%s still exists", n)
		}
	}
	trash, err := e.user.Mailbox("Trash")
	if err != nil || trash.Len() != 2 {
		t.Fatalf("trash has %d messages (%v)", trash.Len(), err)
	}
	// Deleting what is already gone is fine.
	if err := a.DeleteFolder(ctx, "Kunden/Acme"); err != nil {
		t.Fatalf("delete twice: %v", err)
	}
}
