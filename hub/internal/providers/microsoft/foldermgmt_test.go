package microsoft

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"postern/hub/internal/provider"
)

func TestRenameMoveDeleteFolders(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	var patched, moved []string
	deleted := 0
	f.handle(http.MethodPatch, "/me/mailFolders/acme-id", func(w http.ResponseWriter, r *http.Request, body []byte) {
		patched = append(patched, string(body))
		if string(body) == `{"displayName":"Taken"}` {
			writeJSON(w, 409, graphErr("ErrorFolderExists", "A folder with the specified name already exists."))
			return
		}
		writeJSON(w, 200, folderJSON("acme-id", "Acme GmbH", "clients-id", 0, 2, 0))
	})
	f.handle(http.MethodPost, "/me/mailFolders/acme-id/move", func(w http.ResponseWriter, r *http.Request, body []byte) {
		moved = append(moved, string(body))
		writeJSON(w, 201, folderJSON("acme-id", "Acme GmbH", "root-id", 0, 2, 0))
	})
	f.handle(http.MethodDelete, "/me/mailFolders/acme-id", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		deleted++
		w.WriteHeader(204)
	})
	a := newTestAdapter(t, f, "test-token")
	ctx := context.Background()
	if a.FolderDeleteMail() != provider.FolderMailToTrash {
		t.Fatal("FolderDeleteMail")
	}
	if _, err := a.UpdateFolder(ctx, "inbox-id", "Post", ""); !provider.IsPermanent(err) {
		t.Fatalf("rename inbox: %v", err)
	}
	if err := a.DeleteFolder(ctx, "trash-id"); !provider.IsPermanent(err) {
		t.Fatalf("delete trash: %v", err)
	}
	if _, err := a.UpdateFolder(ctx, "clients-id", "Clients", "acme-id"); !provider.IsPermanent(err) {
		t.Fatalf("into itself: %v", err)
	}
	if _, err := a.UpdateFolder(ctx, "acme-id", "Taken", "clients-id"); !errors.Is(err, provider.ErrFolderExists) {
		t.Fatalf("clash: %v", err)
	}
	if _, err := a.UpdateFolder(ctx, "acme-id", "Acme GmbH", "clients-id"); err != nil {
		t.Fatal(err)
	}
	if len(moved) != 0 || patched[len(patched)-1] != `{"displayName":"Acme GmbH"}` {
		t.Fatalf("rename sent %v / %v", patched, moved)
	}
	if _, err := a.UpdateFolder(ctx, "acme-id", "Acme", ""); err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[0] != `{"destinationId":"msgfolderroot"}` {
		t.Fatalf("move bodies %v", moved)
	}
	if err := a.DeleteFolder(ctx, "acme-id"); err != nil || deleted != 1 {
		t.Fatalf("delete: %v (%d)", err, deleted)
	}
	list, err := a.ListFolders(ctx)
	if err != nil || len(list) == 0 {
		t.Fatalf("list: %v", err)
	}
}
