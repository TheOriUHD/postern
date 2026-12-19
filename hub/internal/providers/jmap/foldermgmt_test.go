package jmap

import (
	"context"
	"errors"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

func TestRenameMoveDeleteMailboxes(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	ctx := context.Background()
	f.addMailbox("P-2026", "2026", "P-acme", "")
	f.addEmail(&fEmail{MailboxIDs: map[string]bool{"P-acme": true}, ReceivedAt: time.Now(), Subject: "a"})
	f.addEmail(&fEmail{MailboxIDs: map[string]bool{"P-2026": true}, ReceivedAt: time.Now(), Subject: "b"})
	if ad.FolderDeleteMail() != provider.FolderMailToTrash {
		t.Fatal("FolderDeleteMail")
	}
	if _, err := ad.UpdateFolder(ctx, "P-trash", "Bin", ""); !provider.IsPermanent(err) {
		t.Fatalf("rename trash: %v", err)
	}
	if _, err := ad.UpdateFolder(ctx, "P-clients", "Clients", "P-2026"); !provider.IsPermanent(err) {
		t.Fatalf("into itself: %v", err)
	}
	fo, err := ad.UpdateFolder(ctx, "P-acme", "Acme Ltd", "")
	if err != nil || fo.Path != "Acme Ltd" || fo.ParentRemoteID != "" || f.mailboxes["P-acme"].ParentID != "" {
		t.Fatalf("rename+move: %+v %v", fo, err)
	}
	if _, err := ad.UpdateFolder(ctx, "P-acme", "clients", ""); !errors.Is(err, provider.ErrFolderExists) {
		t.Fatalf("clash: %v", err)
	}
	list, err := ad.ListFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list {
		if l.RemoteID == "P-2026" && l.Path != "Acme Ltd/2026" {
			t.Fatalf("child path %q", l.Path)
		}
	}
	if err := ad.DeleteFolder(ctx, "P-acme"); err != nil {
		t.Fatal(err)
	}
	if f.mailboxes["P-acme"] != nil || f.mailboxes["P-2026"] != nil {
		t.Fatal("mailboxes not destroyed")
	}
	inTrash := 0
	for _, e := range f.emails {
		if e.MailboxIDs["P-trash"] {
			inTrash++
		}
	}
	if inTrash != 2 {
		t.Fatalf("%d emails in the trash", inTrash)
	}
}
