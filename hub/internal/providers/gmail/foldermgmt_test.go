package gmail

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"postern/hub/internal/provider"
)

func TestRenameMoveDeleteLabels(t *testing.T) {
	f := newFakeGmail(t)
	a := f.adapter(f.server())
	ctx := context.Background()
	if a.FolderDeleteMail() != provider.FolderMailKept {
		t.Fatal("FolderDeleteMail")
	}
	if _, err := a.UpdateFolder(ctx, "INBOX", "Post", ""); !provider.IsPermanent(err) {
		t.Fatalf("rename INBOX: %v", err)
	}
	if _, err := a.UpdateFolder(ctx, "Label_1", "Kunden", "Label_2"); !provider.IsPermanent(err) {
		t.Fatalf("into itself: %v", err)
	}
	if _, err := a.UpdateFolder(ctx, "Label_1", "Receipts/2024", ""); !provider.IsPermanent(err) {
		t.Fatalf("slash in name: %v", err)
	}
	// Rename Clients: Clients/Acme follows.
	fo, err := a.UpdateFolder(ctx, "Label_1", "Kunden", "")
	if err != nil || fo.RemoteID != "Label_1" || fo.Path != "Kunden" {
		t.Fatalf("rename: %+v %v", fo, err)
	}
	names := map[string]string{}
	for _, l := range f.labels {
		names[l.ID] = l.Name
	}
	if names["Label_1"] != "Kunden" || names["Label_2"] != "Kunden/Acme" {
		t.Fatalf("labels after rename: %v", names)
	}
	if n := len(f.requests(http.MethodPatch, apiPrefix+"/labels/Label_2")); n != 1 {
		t.Fatalf("child renamed %d times", n)
	}
	// Move Acme under Receipts/2024; a clash is refused.
	fo, err = a.UpdateFolder(ctx, "Label_2", "Acme", "Label_3")
	if err != nil || fo.Path != "Receipts/2024/Acme" || fo.ParentRemoteID != "Label_3" {
		t.Fatalf("move: %+v %v", fo, err)
	}
	if _, err := a.UpdateFolder(ctx, "Label_1", "Travel", ""); !errors.Is(err, provider.ErrFolderExists) {
		t.Fatalf("clash: %v", err)
	}
	list, err := a.ListFolders(ctx)
	if err != nil || len(list) == 0 {
		t.Fatalf("list: %v", err)
	}
	// Delete Receipts/2024 with Acme below it.
	if err := a.DeleteFolder(ctx, "Label_3"); err != nil {
		t.Fatal(err)
	}
	for _, l := range f.labels {
		if l.ID == "Label_3" || l.ID == "Label_2" {
			t.Fatalf("%s still there", l.ID)
		}
	}
	if err := a.DeleteFolder(ctx, "Label_3"); err != nil {
		t.Fatalf("delete twice: %v", err)
	}
}
