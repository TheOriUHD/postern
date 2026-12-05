package microsoft

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"

	"postern/hub/internal/provider"
)

// Well-known folder names resolved once per account.
var wellKnownNames = []string{
	"inbox", "sentitems", "drafts", "archive", "deleteditems", "junkemail",
	"outbox", "conversationhistory", "syncissues", "msgfolderroot",
}

var roleByWellKnown = map[string]provider.FolderRole{
	"inbox":        provider.RoleInbox,
	"sentitems":    provider.RoleSent,
	"drafts":       provider.RoleDrafts,
	"archive":      provider.RoleArchive,
	"deleteditems": provider.RoleTrash,
	"junkemail":    provider.RoleSpam,
}

// Folders (with their subtrees) that are never reported: transient or
// non-mail content.
var skipWellKnown = map[string]bool{
	"outbox":              true,
	"conversationhistory": true,
	"syncissues":          true,
}

// rolePriority orders folders for backfill (inbox fills first).
func rolePriority(r provider.FolderRole) int {
	switch r {
	case provider.RoleInbox:
		return 0
	case provider.RoleSent:
		return 1
	case provider.RoleDrafts:
		return 2
	case provider.RoleArchive:
		return 3
	case provider.RoleSpam:
		return 5
	case provider.RoleTrash:
		return 6
	default:
		return 4
	}
}

const folderSelect = "id,displayName,parentFolderId,childFolderCount,totalItemCount,unreadItemCount"

type gFolder struct {
	ID               string `json:"id"`
	DisplayName      string `json:"displayName"`
	ParentFolderID   string `json:"parentFolderId"`
	ChildFolderCount int    `json:"childFolderCount"`
	TotalItemCount   int    `json:"totalItemCount"`
	UnreadItemCount  int    `json:"unreadItemCount"`
}

type folderInfo struct {
	provider.Folder
	WellKnown string
}

type folderPage struct {
	Value    []gFolder `json:"value"`
	NextLink string    `json:"@odata.nextLink"`
}

// resolveWellKnown fetches the IDs of the well-known folders with one $batch.
// Missing folders (404, or names a mailbox type doesn't know) are skipped.
func (a *Adapter) resolveWellKnown(ctx context.Context) (map[string]string, error) {
	reqs := make([]batchRequest, len(wellKnownNames))
	for i, n := range wellKnownNames {
		reqs[i] = newBatchRequest(http.MethodGet, "/me/mailFolders/"+n+"?$select=id", nil)
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return nil, err
	}
	wk := make(map[string]string, len(wellKnownNames))
	for i, r := range res {
		if r.Err != nil {
			if provider.IsPermanent(r.Err) {
				continue
			}
			return nil, r.Err
		}
		var f gFolder
		if err := json.Unmarshal(r.Body, &f); err == nil && f.ID != "" {
			wk[wellKnownNames[i]] = f.ID
		}
	}
	return wk, nil
}

func (a *Adapter) listPage(ctx context.Context, p string) ([]gFolder, error) {
	var all []gFolder
	for p != "" {
		var page folderPage
		if err := a.getJSON(ctx, p, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Value...)
		p = page.NextLink
	}
	return all, nil
}

// listFolders returns the account's folder tree (without skipped
// well-known subtrees), ordered by role priority then path, and refreshes the
// adapter's folder cache.
func (a *Adapter) listFolders(ctx context.Context) ([]folderInfo, error) {
	a.mu.Lock()
	wk := a.wellKnown
	a.mu.Unlock()
	if len(wk) == 0 {
		var err error
		if wk, err = a.resolveWellKnown(ctx); err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.wellKnown = wk
		a.mu.Unlock()
	}
	nameByID := make(map[string]string, len(wk))
	for n, id := range wk {
		nameByID[id] = n
	}
	rootID := wk["msgfolderroot"]

	top, err := a.listPage(ctx, "/me/mailFolders?$top=250&$select="+folderSelect)
	if err != nil {
		return nil, err
	}

	byID := map[string]*folderInfo{}
	var order []string
	type item struct {
		f      gFolder
		parent *folderInfo
	}
	queue := make([]item, 0, len(top))
	for _, f := range top {
		queue = append(queue, item{f: f})
	}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		f := it.f
		if f.ID == "" || byID[f.ID] != nil {
			continue
		}
		wkName := nameByID[f.ID]
		if skipWellKnown[wkName] {
			continue
		}
		fi := &folderInfo{WellKnown: wkName}
		fi.RemoteID = f.ID
		fi.Name = f.DisplayName
		fi.Selectable = true
		fi.Total = f.TotalItemCount
		fi.Unread = f.UnreadItemCount
		fi.Role = provider.RoleCustom
		if r, ok := roleByWellKnown[wkName]; ok {
			fi.Role = r
		}
		if it.parent != nil {
			fi.ParentRemoteID = it.parent.RemoteID
			fi.Path = it.parent.Path + "/" + f.DisplayName
		} else {
			fi.Path = f.DisplayName
			if f.ParentFolderID != "" && f.ParentFolderID != rootID {
				// Top-level listing always has the root as parent; anything
				// else is unexpected but harmless.
				if p := byID[f.ParentFolderID]; p != nil {
					fi.ParentRemoteID = p.RemoteID
					fi.Path = p.Path + "/" + f.DisplayName
				}
			}
		}
		byID[f.ID] = fi
		order = append(order, f.ID)
		if f.ChildFolderCount > 0 {
			children, err := a.listPage(ctx, "/me/mailFolders/"+url.PathEscape(f.ID)+"/childFolders?$top=250&$select="+folderSelect)
			if err != nil {
				if provider.IsPermanent(err) && isNotFound(err) {
					continue // deleted while listing
				}
				return nil, err
			}
			for _, c := range children {
				queue = append(queue, item{f: c, parent: fi})
			}
		}
	}

	out := make([]folderInfo, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sortFolders(out)

	cache := make(map[string]folderInfo, len(out))
	for _, f := range out {
		cache[f.RemoteID] = f
	}
	a.mu.Lock()
	a.folders = cache
	a.mu.Unlock()
	return out, nil
}

func sortFolders(fs []folderInfo) {
	sort.SliceStable(fs, func(i, j int) bool {
		pi, pj := rolePriority(fs[i].Role), rolePriority(fs[j].Role)
		if pi != pj {
			return pi < pj
		}
		return fs[i].Path < fs[j].Path
	})
}

// cachedFolder returns the folder from the last listing.
func (a *Adapter) cachedFolder(id string) (folderInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.folders[id]
	return f, ok
}
