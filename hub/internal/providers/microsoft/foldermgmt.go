package microsoft

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"postern/hub/internal/provider"
)

var _ provider.FolderManager = (*Adapter)(nil)

// ListFolders implements provider.FolderManager.
func (a *Adapter) ListFolders(ctx context.Context) ([]provider.Folder, error) {
	list, err := a.listFolders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Folder, len(list))
	for i, f := range list {
		out[i] = f.Folder
	}
	return out, nil
}

// FolderDeleteMail implements provider.FolderManager: a deleted folder goes
// to Deleted Items with its mail and subfolders.
func (a *Adapter) FolderDeleteMail() string { return provider.FolderMailToTrash }

// managedFolder returns the folder from a fresh listing when it may change.
func (a *Adapter) managedFolder(ctx context.Context, id string) (folderInfo, error) {
	if _, err := a.listFolders(ctx); err != nil {
		return folderInfo{}, err
	}
	f, ok := a.cachedFolder(id)
	if !ok {
		return folderInfo{}, &provider.PermanentError{Err: fmt.Errorf("microsoft: folder %w", provider.ErrGone)}
	}
	if f.Role != provider.RoleCustom || f.WellKnown != "" {
		return folderInfo{}, &provider.PermanentError{Err: errors.New("microsoft: system folders can't be changed")}
	}
	return f, nil
}

// UpdateFolder implements provider.FolderManager (PATCH displayName, then
// POST …/move). Folder ids stay the same.
func (a *Adapter) UpdateFolder(ctx context.Context, remoteID, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("microsoft: empty folder name")}
	}
	cur, err := a.managedFolder(ctx, remoteID)
	if err != nil {
		return provider.Folder{}, err
	}
	if parentRemoteID != "" {
		p, ok := a.cachedFolder(parentRemoteID)
		if !ok {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("microsoft: the new parent folder doesn't exist")}
		}
		if p.RemoteID == cur.RemoteID || strings.HasPrefix(p.Path+"/", cur.Path+"/") && a.isBelow(p.RemoteID, cur.RemoteID) {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("microsoft: a folder can't be moved into itself")}
		}
	}
	p := "/me/mailFolders/" + url.PathEscape(remoteID)
	if name != cur.Name {
		if err := a.sendJSON(ctx, http.MethodPatch, p, map[string]any{"displayName": name}, nil); err != nil {
			return provider.Folder{}, folderErr(err)
		}
	}
	if parentRemoteID != cur.ParentRemoteID {
		dest := parentRemoteID
		if dest == "" {
			dest = "msgfolderroot"
		}
		if err := a.sendJSON(ctx, http.MethodPost, p+"/move", map[string]any{"destinationId": dest}, nil); err != nil {
			return provider.Folder{}, folderErr(err)
		}
	}
	if _, err := a.listFolders(ctx); err != nil {
		return provider.Folder{}, err
	}
	if f, ok := a.cachedFolder(remoteID); ok {
		return f.Folder, nil
	}
	return provider.Folder{RemoteID: remoteID, Name: name, Path: name, ParentRemoteID: parentRemoteID, Role: provider.RoleCustom,
		Selectable: true, Total: -1, Unread: -1}, nil
}

// isBelow reports whether id is anc or one of its subfolders (cached tree).
func (a *Adapter) isBelow(id, anc string) bool {
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		if id == anc {
			return true
		}
		seen[id] = true
		f, ok := a.cachedFolder(id)
		if !ok {
			return false
		}
		id = f.ParentRemoteID
	}
	return false
}

// DeleteFolder implements provider.FolderManager: Outlook moves the folder
// with its mail and subfolders to Deleted Items.
func (a *Adapter) DeleteFolder(ctx context.Context, remoteID string) error {
	if _, err := a.managedFolder(ctx, remoteID); err != nil {
		if errors.Is(err, provider.ErrGone) {
			return nil
		}
		return err
	}
	_, _, err := a.request(ctx, http.MethodDelete, "/me/mailFolders/"+url.PathEscape(remoteID), nil, "", 0)
	if err != nil && !isNotFound(err) {
		return folderErr(err)
	}
	_, _ = a.listFolders(ctx)
	return nil
}

func folderErr(err error) error {
	st, code := errCode(err)
	if st == http.StatusConflict || strings.EqualFold(code, "ErrorFolderExists") {
		return &provider.PermanentError{Err: fmt.Errorf("microsoft: %w", provider.ErrFolderExists)}
	}
	return err
}
