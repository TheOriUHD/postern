package mail

import (
	"context"
	"net/http"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Folder prefs (favorite, hidden, order) are control-plane state keyed by
// the deterministic folder ID, so every engine shows the same folders even
// though each has its own folder rows (DIRECT-MODE.md §4–§5).

const entFolderPref = "folderPref"

type folderPrefRow struct {
	FolderID, MailboxID string
	Favorite, Hidden    bool
	SortOrder           int
	Color               string
	Notify              bool // new mail landing here notifies
}

func (p *folderPrefRow) api() mailapi.FolderPref {
	return mailapi.FolderPref{ID: p.FolderID, MailboxID: p.MailboxID, Favorite: p.Favorite, Hidden: p.Hidden, SortOrder: p.SortOrder,
		Color: p.Color, Notify: p.Notify}
}

func (s *Service) queryFolderPrefs(ctx context.Context, q querier, where string, args ...any) ([]*folderPrefRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT folder_id, mailbox_id, favorite, hidden, sort_order, color, notify FROM mail_folder_prefs WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*folderPrefRow
	for rows.Next() {
		var p folderPrefRow
		if err := rows.Scan(&p.FolderID, &p.MailboxID, &p.Favorite, &p.Hidden, &p.SortOrder, &p.Color, &p.Notify); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (s *Service) loadFolderPrefs(ctx context.Context, q querier, userID string, folderIDs []string) (map[string]*folderPrefRow, error) {
	out := map[string]*folderPrefRow{}
	for _, ch := range chunks(uniq(folderIDs), 400) {
		ps, err := s.queryFolderPrefs(ctx, q, `user_id = ? AND folder_id IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			out[p.FolderID] = p
		}
	}
	return out, nil
}

func (s *Service) listFolderPrefs(ctx context.Context, q querier, userID string) ([]mailapi.FolderPref, error) {
	ps, err := s.queryFolderPrefs(ctx, q, `user_id = ? ORDER BY folder_id`, userID)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.FolderPref, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.api())
	}
	return out, nil
}

// writeFolderPref stores a pref and emits it plus the folder (when known here).
func (s *Service) writeFolderPref(ctx context.Context, tx *store.Tx, userID string, p *folderPrefRow) error {
	if _, err := tx.Exec(`INSERT INTO mail_folder_prefs(user_id, folder_id, mailbox_id, favorite, hidden, sort_order, color, updated_at, notify)
		VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id, folder_id) DO UPDATE SET mailbox_id = CASE WHEN excluded.mailbox_id = ''
		THEN mailbox_id ELSE excluded.mailbox_id END, favorite = excluded.favorite, hidden = excluded.hidden,
		sort_order = excluded.sort_order, color = excluded.color, updated_at = excluded.updated_at, notify = excluded.notify`,
		userID, p.FolderID, p.MailboxID, b2i(p.Favorite), b2i(p.Hidden), p.SortOrder, p.Color, store.FormatTime(s.nowUTC()), b2i(p.Notify)); err != nil {
		return err
	}
	if err := s.d.Changes.Upsert(tx, userID, entFolderPref, p.FolderID, p.api()); err != nil {
		return err
	}
	return s.emitFolders(ctx, tx, userID, []string{p.FolderID})
}

func (s *Service) deleteFolderPref(ctx context.Context, tx *store.Tx, userID, folderID string) error {
	res, err := tx.Exec(`DELETE FROM mail_folder_prefs WHERE user_id = ? AND folder_id = ?`, userID, folderID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := s.d.Changes.Delete(tx, userID, entFolderPref, folderID); err != nil {
		return err
	}
	return s.emitFolders(ctx, tx, userID, []string{folderID})
}

// applyFolderPrefs overrides favorite/hidden/sortOrder/color of folders with the prefs.
func (s *Service) applyFolderPrefs(ctx context.Context, q querier, userID string, folders []Folder) error {
	if len(folders) == 0 {
		return nil
	}
	ids := make([]string, len(folders))
	for i, f := range folders {
		ids[i] = f.ID
	}
	prefs, err := s.loadFolderPrefs(ctx, q, userID, ids)
	if err != nil {
		return err
	}
	for i := range folders {
		if p := prefs[folders[i].ID]; p != nil {
			folders[i].Favorite, folders[i].Hidden, folders[i].SortOrder, folders[i].Color = p.Favorite, p.Hidden, p.SortOrder, p.Color
			folders[i].Notify = p.Notify
		}
	}
	return nil
}

// hPatchFolder stores favorite/hidden/sortOrder/color as a folder pref. It works
// for folder IDs this Hub has no row for (another engine's folder): the
// body may then carry mailboxId.
func (s *Service) hPatchFolder(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		Favorite  *bool   `json:"favorite"`
		Hidden    *bool   `json:"hidden"`
		SortOrder *int    `json:"sortOrder"`
		Color     *string `json:"color"`
		Notify    *bool   `json:"notify"`
		MailboxID string  `json:"mailboxId"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Color != nil && !validColor(*in.Color) {
		return httpx.BadRequest("color must be a hex colour like #3b6cf6")
	}
	id := r.PathValue("id")
	if !ids.HasPrefix(id, ids.Folder) || len(id) > 64 {
		return httpx.NotFound("Folder")
	}
	ctx := r.Context()
	var known bool
	var pref *folderPrefRow
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		f, ferr := s.loadFolder(ctx, tx, p.UserID, id)
		known = ferr == nil
		prefs, err := s.loadFolderPrefs(ctx, tx, p.UserID, []string{id})
		if err != nil {
			return err
		}
		pref = prefs[id]
		if pref == nil {
			pref = &folderPrefRow{FolderID: id}
			if known {
				pref.MailboxID, pref.Favorite, pref.Hidden, pref.SortOrder = f.MailboxID, f.Favorite, f.Hidden, f.SortOrder
			}
		}
		if known {
			pref.MailboxID = f.MailboxID
		} else if pref.MailboxID == "" && in.MailboxID != "" {
			if _, err := s.loadMailbox(ctx, tx, p.UserID, in.MailboxID); err != nil {
				return httpx.NotFound("Mailbox")
			}
			pref.MailboxID = in.MailboxID
		}
		if in.Favorite != nil {
			pref.Favorite = *in.Favorite
		}
		if in.Hidden != nil {
			pref.Hidden = *in.Hidden
		}
		if in.SortOrder != nil {
			pref.SortOrder = *in.SortOrder
		}
		if in.Color != nil {
			pref.Color = *in.Color
		}
		if in.Notify != nil {
			pref.Notify = *in.Notify
		}
		return s.writeFolderPref(ctx, tx, p.UserID, pref)
	})
	if err != nil {
		return err
	}
	if known {
		f, err := s.folderAPI(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		return httpx.OK(w, f)
	}
	return httpx.OK(w, Folder{ID: id, MailboxID: pref.MailboxID, Role: "custom", Selectable: true, Favorite: pref.Favorite,
		Hidden: pref.Hidden, SortOrder: pref.SortOrder, Color: pref.Color, Notify: pref.Notify})
}

func (s *Service) hListFolderPrefs(w http.ResponseWriter, r *http.Request) error {
	out, err := s.listFolderPrefs(r.Context(), s.d.Store.R, httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"folderPrefs": out})
}
