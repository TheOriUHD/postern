package imap

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

var _ provider.FolderManager = (*Adapter)(nil)

var errFolderGone = &provider.PermanentError{Err: fmt.Errorf("imap: folder %w", provider.ErrGone)}

// ListFolders implements provider.FolderManager.
func (a *Adapter) ListFolders(ctx context.Context) ([]provider.Folder, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	infos, err := a.listFolders(ctx)
	if err != nil {
		return nil, err
	}
	return reported(infos), nil
}

// FolderDeleteMail implements provider.FolderManager. Gmail over IMAP keeps
// the mail (deleting a label folder only removes the label).
func (a *Adapter) FolderDeleteMail() string {
	if a.gmail {
		return provider.FolderMailKept
	}
	return provider.FolderMailToTrash
}

// subtree returns remoteID and every folder below it, deepest first.
func (a *Adapter) subtree(remoteID string) []string {
	out := []string{remoteID}
	if a.delim != 0 {
		prefix := remoteID + string(a.delim)
		for n := range a.folders {
			if strings.HasPrefix(n, prefix) {
				out = append(out, n)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

// managed returns the folder if it exists and may be changed.
func (a *Adapter) managed(ctx context.Context, remoteID string) (*folderInfo, error) {
	if _, err := a.listFolders(ctx); err != nil {
		return nil, err
	}
	fi := a.folders[remoteID]
	if fi == nil {
		return nil, errFolderGone
	}
	if fi.Role != provider.RoleCustom || remoteID == "INBOX" {
		return nil, &provider.PermanentError{Err: errors.New("imap: system folders can't be changed")}
	}
	return fi, nil
}

// fullName is the remote name of a folder called name under parent.
func (a *Adapter) fullName(name, parentRemoteID string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", &provider.PermanentError{Err: errors.New("imap: empty folder name")}
	}
	if a.delim != 0 && strings.ContainsRune(name, a.delim) {
		return "", &provider.PermanentError{Err: fmt.Errorf("imap: folder name must not contain %q", a.delim)}
	}
	switch {
	case parentRemoteID != "":
		return parentRemoteID + string(a.delim) + name, nil
	case a.nsPrefix != "" && !a.gmail:
		return a.nsPrefix + name, nil
	}
	return name, nil
}

// UpdateFolder implements provider.FolderManager (RENAME; the server renames
// the subfolders with it, RFC 3501 6.3.5).
func (a *Adapter) UpdateFolder(ctx context.Context, remoteID, name, parentRemoteID string) (provider.Folder, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if _, err := a.conn(ctx); err != nil {
		return provider.Folder{}, err
	}
	if _, err := a.managed(ctx, remoteID); err != nil {
		return provider.Folder{}, err
	}
	if parentRemoteID != "" && a.folders[parentRemoteID] == nil {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("imap: the new parent folder doesn't exist")}
	}
	full, err := a.fullName(name, parentRemoteID)
	if err != nil {
		return provider.Folder{}, err
	}
	if full == remoteID {
		return a.folders[remoteID].Folder, nil
	}
	if a.delim != 0 && strings.HasPrefix(full, remoteID+string(a.delim)) {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("imap: a folder can't be moved into itself")}
	}
	old := a.subtree(remoteID)
	err = a.do(ctx, func(c *imapclient.Client) error {
		if a.selected != "" && (a.selected == remoteID || strings.HasPrefix(a.selected, remoteID+string(a.delim))) {
			if err := c.Unselect().Wait(); err != nil {
				return err
			}
			a.selected = ""
		}
		if err := c.Rename(remoteID, full, nil).Wait(); err != nil {
			return err
		}
		for _, n := range old {
			_ = c.Unsubscribe(n).Wait()
			_ = c.Subscribe(full + strings.TrimPrefix(n, remoteID)).Wait()
		}
		return nil
	})
	if err != nil {
		return provider.Folder{}, mapFolderError(err)
	}
	if _, err := a.listFolders(ctx); err != nil {
		return provider.Folder{}, err
	}
	if fi := a.folders[full]; fi != nil {
		return fi.Folder, nil
	}
	return provider.Folder{RemoteID: full, Name: strings.TrimSpace(name), Path: a.displayPath(full, a.delim),
		ParentRemoteID: parentRemoteID, Role: provider.RoleCustom, Selectable: true, Total: -1, Unread: -1}, nil
}

// DeleteFolder implements provider.FolderManager: subfolders first, each
// one's mail moved to the trash first (not on Gmail, where it stays in All
// Mail), then DELETE.
func (a *Adapter) DeleteFolder(ctx context.Context, remoteID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if _, err := a.conn(ctx); err != nil {
		return err
	}
	if _, err := a.managed(ctx, remoteID); err != nil {
		if errors.Is(err, provider.ErrGone) {
			return nil
		}
		return err
	}
	names := a.subtree(remoteID)
	inTree := map[string]bool{}
	for _, n := range names {
		inTree[n] = true
	}
	trash := ""
	if !a.gmail {
		if fi := a.folderByRole(provider.RoleTrash); fi != nil && !inTree[fi.RemoteID] {
			trash = fi.RemoteID
		}
	}
	err := a.do(ctx, func(c *imapclient.Client) error {
		for _, n := range names {
			fi := a.folders[n]
			if trash != "" && fi != nil && fi.Selectable {
				if err := a.emptyInto(c, n, trash); err != nil {
					return err
				}
			}
			if a.selected == n {
				if err := c.Unselect().Wait(); err != nil {
					return err
				}
				a.selected = ""
			}
			if err := c.Delete(n).Wait(); err != nil && !isNonExistent(err) {
				return err
			}
			_ = c.Unsubscribe(n).Wait()
		}
		return nil
	})
	if err != nil {
		return mapFolderError(err)
	}
	_, err = a.listFolders(ctx)
	return err
}

// emptyInto moves every message of folder into target.
func (a *Adapter) emptyInto(c *imapclient.Client, folder, target string) error {
	if _, err := a.selectFolder(c, folder, false); err != nil {
		return err
	}
	data, err := c.UIDSearch(&goimap.SearchCriteria{}, nil).Wait()
	if err != nil {
		return mapError(err)
	}
	uids := data.AllUIDs()
	if len(uids) == 0 {
		return nil
	}
	res := provider.OperationResult{Moved: map[string]provider.MessageRef{}}
	return a.moveTo(c, folder, uids, target, nil, &res)
}

func isNonExistent(err error) bool {
	var ie *goimap.Error
	return errors.As(err, &ie) && ie.Code == goimap.ResponseCodeNonExistent
}

// mapFolderError makes "already exists" and refusals permanent.
func mapFolderError(err error) error {
	var ie *goimap.Error
	if errors.As(err, &ie) && ie.Type == goimap.StatusResponseTypeNo {
		if ie.Code == goimap.ResponseCodeAlreadyExists {
			return &provider.PermanentError{Err: fmt.Errorf("imap: %w", provider.ErrFolderExists)}
		}
		return &provider.PermanentError{Err: err}
	}
	return mapError(err)
}
