package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Folder management (batch 1C): rename, move and delete folders at the
// provider. Creating is hCreateFolder (org.go). The Hub runs these (device
// engines proxy them, DIRECT-MODE.md §3); every engine learns the new
// folder list from the folder changes in the Hub's feed.

// maxFolderName bounds a folder name (IMAP servers allow ~255 bytes per
// path; Graph 255 characters).
const maxFolderName = 200

// validFolderName checks a single folder name (not a path).
func validFolderName(name string) error {
	switch {
	case name == "":
		return httpx.BadRequest("Enter a folder name")
	case len(name) > maxFolderName:
		return httpx.BadRequest("That folder name is too long")
	case strings.ContainsAny(name, "\r\n\t/\\"):
		return httpx.BadRequest("A folder name can't contain / or \\")
	}
	return nil
}

// parentAllowed: folders can go at the top, under custom folders and (not
// on Gmail) under the inbox.
func parentAllowed(role string, labels bool) bool {
	return role == "custom" || (role == "inbox" && !labels)
}

// folderOpErr maps a provider error of a folder operation to an API error.
func folderOpErr(err error, msg string) error {
	switch {
	case errors.Is(err, provider.ErrNotSupported):
		return httpx.BadRequest("This provider doesn't support changing folders")
	case errors.Is(err, provider.ErrFolderExists):
		return httpx.Conflict("There's already a folder with that name here", nil)
	case errors.Is(err, provider.ErrGone):
		return httpx.NotFound("Folder")
	}
	var pe *provider.PermanentError
	if errors.As(err, &pe) {
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeProviderError, Message: msg + ": " + truncate(err.Error(), 200), Err: err}
	}
	return providerErr(err, msg)
}

// subtreeRows returns f and every folder below it (by parent remote id).
func subtreeRows(all []*folderRow, f *folderRow) []*folderRow {
	out := []*folderRow{f}
	in := map[string]bool{f.RemoteID: true}
	for grew := true; grew; {
		grew = false
		for _, r := range all {
			if !in[r.RemoteID] && in[r.ParentRemoteID] && r.ParentRemoteID != "" {
				in[r.RemoteID] = true
				out = append(out, r)
				grew = true
			}
		}
	}
	return out
}

// refreshFoldersFrom stores a fresh complete folder list of the mailbox
// (folders that went are removed, with their messages on IMAP/Graph).
// Caller holds the worker (w.do).
func (s *Service) refreshFoldersFrom(ctx context.Context, w *worker, fm provider.FolderManager) ([]provider.Folder, error) {
	list, err := fm.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	return list, s.storeFolders(ctx, w, list, true)
}

// hUpdateFolder renames and/or moves a folder:
// PUT /api/v1/folders/{id} {name?, parentId?} (parentId null or "" = top
// level; an absent field stays as it is). IMAP folders get a new id (it
// follows the name); the answer is the folder as it is now.
func (s *Service) hUpdateFolder(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var raw map[string]json.RawMessage
	if err := httpx.DecodeJSON(r, &raw); err != nil {
		return err
	}
	ctx := r.Context()
	id := r.PathValue("id")
	if !ids.HasPrefix(id, ids.Folder) || len(id) > 64 {
		return httpx.NotFound("Folder")
	}
	f, err := s.loadFolder(ctx, s.d.Store.R, p.UserID, id)
	if err != nil {
		return httpx.NotFound("Folder")
	}
	if f.Role != "custom" {
		return httpx.BadRequest("System folders can't be renamed or moved")
	}
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, f.MailboxID)
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	all, err := s.listFolderRows(ctx, s.d.Store.R, p.UserID, f.MailboxID)
	if err != nil {
		return err
	}
	name := f.Name
	if v, ok := raw["name"]; ok {
		if err := json.Unmarshal(v, &name); err != nil {
			return httpx.BadRequest("name must be a string")
		}
		name = strings.TrimSpace(name)
		if err := validFolderName(name); err != nil {
			return err
		}
	}
	parentRemote := f.ParentRemoteID
	if v, ok := raw["parentId"]; ok {
		var pid *string
		if err := json.Unmarshal(v, &pid); err != nil {
			return httpx.BadRequest("parentId must be a folder id or null")
		}
		parentRemote = ""
		if pid != nil && *pid != "" {
			pf, err := s.loadFolder(ctx, s.d.Store.R, p.UserID, *pid)
			if err != nil || pf.MailboxID != f.MailboxID {
				return httpx.NotFound("Parent folder")
			}
			caps := s.capsOf(ctx, m)
			if !parentAllowed(pf.Role, caps.Labels || m.Provider == string(provider.KindGmail)) {
				return httpx.BadRequest("Folders can't go inside this folder")
			}
			for _, t := range subtreeRows(all, f) {
				if t.ID == pf.ID {
					return httpx.BadRequest("A folder can't go inside itself")
				}
			}
			parentRemote = pf.RemoteID
		}
	}
	if name == f.Name && parentRemote == f.ParentRemoteID {
		api, err := s.folderAPI(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		return httpx.OK(w, api)
	}
	for _, o := range all {
		if o.ID != f.ID && o.ParentRemoteID == parentRemote && strings.EqualFold(o.Name, name) {
			return httpx.Conflict("There's already a folder with that name here", nil)
		}
	}
	tree := subtreeRows(all, f)
	w0, err := s.workerFor(ctx, p.UserID, f.MailboxID)
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	var updated provider.Folder
	var list []provider.Folder
	err = w0.do(ctx, func(a provider.Adapter, _ provider.Caps) error {
		fm, ok := a.(provider.FolderManager)
		if !ok {
			return provider.ErrNotSupported
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var err error
		if updated, err = fm.UpdateFolder(cctx, f.RemoteID, name, parentRemote); err != nil {
			return err
		}
		list, err = s.refreshFoldersFrom(cctx, w0, fm)
		return err
	})
	if err != nil {
		return folderOpErr(err, "Couldn't change the folder")
	}
	// Old → new ids (IMAP) and paths of the folder and everything below it.
	byPath := map[string]provider.Folder{}
	for _, nf := range list {
		byPath[nf.Path] = nf
	}
	idMap, pathMap := map[string]string{}, map[string]string{}
	newID := FolderID(f.MailboxID, updated.RemoteID)
	for _, t := range tree {
		newPath := updated.Path + strings.TrimPrefix(t.Path, f.Path)
		if newPath != t.Path {
			pathMap[t.Path] = newPath
		}
		nf, ok := byPath[newPath]
		if t.ID == f.ID {
			nf, ok = updated, true
		}
		if ok {
			if nid := FolderID(f.MailboxID, nf.RemoteID); nid != t.ID {
				idMap[t.ID] = nid
			}
		}
	}
	if err := s.moveFolderPrefs(ctx, p.UserID, f.MailboxID, idMap); err != nil {
		return err
	}
	if s.automation != nil {
		if err := s.automation.RemapFolders(ctx, p.UserID, idMap, pathMap); err != nil {
			s.d.Log.Warn("mail: rules after a folder rename", "err", err)
		}
	}
	if len(idMap) > 0 {
		w0.wake() // sync the renamed IMAP folders' mail under their new names
	}
	api, err := s.folderAPI(ctx, p.UserID, newID)
	if err != nil {
		return err
	}
	return httpx.OK(w, api)
}

// moveFolderPrefs carries favorite/hidden/order/colour over to new folder
// ids (IMAP folders renamed).
func (s *Service) moveFolderPrefs(ctx context.Context, userID, mailboxID string, idMap map[string]string) error {
	if len(idMap) == 0 {
		return nil
	}
	old := make([]string, 0, len(idMap))
	for o := range idMap {
		old = append(old, o)
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		prefs, err := s.loadFolderPrefs(ctx, tx, userID, old)
		if err != nil {
			return err
		}
		for o, p := range prefs {
			np := *p
			np.FolderID, np.MailboxID = idMap[o], mailboxID
			if err := s.writeFolderPref(ctx, tx, userID, &np); err != nil {
				return err
			}
			if err := s.deleteFolderPref(ctx, tx, userID, o); err != nil {
				return err
			}
		}
		return nil
	})
}

// hDeleteFolder deletes a folder and its subfolders at the provider:
// DELETE /api/v1/folders/{id} → {deletedIds}. The mail inside goes to the
// trash, or (Gmail) keeps its other labels (Mailbox.folderDelete).
func (s *Service) hDeleteFolder(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	id := r.PathValue("id")
	if !ids.HasPrefix(id, ids.Folder) || len(id) > 64 {
		return httpx.NotFound("Folder")
	}
	f, err := s.loadFolder(ctx, s.d.Store.R, p.UserID, id)
	if err != nil {
		return httpx.NotFound("Folder")
	}
	if f.Role != "custom" {
		return httpx.BadRequest("System folders can't be deleted")
	}
	all, err := s.listFolderRows(ctx, s.d.Store.R, p.UserID, f.MailboxID)
	if err != nil {
		return err
	}
	tree := subtreeRows(all, f)
	w0, err := s.workerFor(ctx, p.UserID, f.MailboxID)
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	var list []provider.Folder
	err = w0.do(ctx, func(a provider.Adapter, _ provider.Caps) error {
		fm, ok := a.(provider.FolderManager)
		if !ok {
			return provider.ErrNotSupported
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if err := fm.DeleteFolder(cctx, f.RemoteID); err != nil {
			return err
		}
		var err error
		list, err = s.refreshFoldersFrom(cctx, w0, fm)
		return err
	})
	if err != nil {
		return folderOpErr(err, "Couldn't delete the folder")
	}
	still := map[string]bool{}
	for _, nf := range list {
		still[FolderID(f.MailboxID, nf.RemoteID)] = true
	}
	deleted := []string{}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, t := range tree {
			if still[t.ID] {
				continue
			}
			deleted = append(deleted, t.ID)
			if err := s.deleteFolderPref(ctx, tx, p.UserID, t.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	w0.wake() // the trash picks up the moved mail
	return httpx.OK(w, map[string]any{"deletedIds": deleted})
}

// crossMove moves messages into a folder of another mailbox the way Apple
// Mail and Thunderbird do: the message is downloaded, stored in the target
// folder (provider.Importer: IMAP APPEND, Gmail import, Graph MIME create,
// JMAP Email/import) with its read, flagged and answered state, and only
// then is the original moved to its own mailbox's trash. A message that
// fails to copy stays where it is.
func (s *Service) crossMove(ctx context.Context, userID string, messageIDs []string, folderID string) {
	f, err := s.loadFolder(ctx, s.d.Store.R, userID, folderID)
	if err != nil {
		return
	}
	for _, id := range messageIDs {
		m, err := s.loadMessage(ctx, s.d.Store.R, userID, id)
		if err != nil || m.MailboxID == f.MailboxID {
			continue
		}
		raw, err := s.MessageSource(ctx, userID, id)
		if err == nil {
			err = s.ImportMessage(ctx, userID, f.MailboxID, f.ID, raw, mailapi.ImportOptions{Seen: m.Seen, Flagged: m.Flagged,
				Answered: m.Answered, Received: parseTimeOr(m.ReceivedAt)})
		}
		if err != nil {
			s.log.Warn("mail: move to another mailbox", "msg", id, "err", err)
			continue
		}
		err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			m, err := s.loadMessage(ctx, tx, userID, id)
			if err != nil {
				return nil
			}
			return s.applyToMessages(ctx, tx, userID, "", []*msgRow{m}, provider.OpTrash, opParams{})
		})
		if err != nil {
			s.log.Warn("mail: trash the moved original", "msg", id, "err", err)
		}
	}
}
