package mail

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// mailapi.RuleCore: what periodic, send and Quick Step rules and rule import
// need from mail-core (batch 2I).

var _ mailapi.RuleCore = (*Service)(nil)

func ruleFolder(f *folderRow, byRemote map[string]string) mailapi.RuleFolder {
	return mailapi.RuleFolder{ID: f.ID, MailboxID: f.MailboxID, Name: f.Name, Path: f.Path, ParentID: byRemote[f.MailboxID+"\x00"+f.ParentRemoteID],
		Role: f.Role}
}

// MailboxFolders implements mailapi.RuleCore.
func (s *Service) MailboxFolders(ctx context.Context, userID, mailboxID string) ([]mailapi.RuleFolder, error) {
	rows, err := s.listFolderRows(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	byRemote := make(map[string]string, len(rows))
	for _, f := range rows {
		byRemote[f.MailboxID+"\x00"+f.RemoteID] = f.ID
	}
	out := make([]mailapi.RuleFolder, 0, len(rows))
	for _, f := range rows {
		out = append(out, ruleFolder(f, byRemote))
	}
	return out, nil
}

// FolderMessageIDs implements mailapi.RuleCore.
func (s *Service) FolderMessageIDs(ctx context.Context, userID string, folderIDs []string, limit int) ([]string, error) {
	folderIDs = uniq(folderIDs)
	if limit <= 0 || len(folderIDs) == 0 {
		return []string{}, nil
	}
	if len(folderIDs) > 400 {
		folderIDs = folderIDs[:400]
	}
	return queryStrings(ctx, s.d.Store.R, `SELECT m.id FROM mail_messages m WHERE m.user_id = ? AND m.draft = 0 AND m.deleting = 0
		AND EXISTS (SELECT 1 FROM mail_message_folders mf WHERE mf.message_id = m.id AND mf.folder_id IN (`+placeholders(len(folderIDs))+`))
		ORDER BY m.received_at DESC, m.n DESC LIMIT ?`, append(append([]any{userID}, anyArgs(folderIDs)...), limit)...)
}

// CreateFolderPath implements mailapi.RuleCore.
func (s *Service) CreateFolderPath(ctx context.Context, userID, mailboxID, path string) (mailapi.RuleFolder, error) {
	var parts []string
	for _, p := range strings.Split(path, "/") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return mailapi.RuleFolder{}, httpx.BadRequest("A folder needs a name")
	}
	w0, err := s.workerFor(ctx, userID, mailboxID)
	if err != nil {
		return mailapi.RuleFolder{}, mailapi.ErrNotFound
	}
	find := func(p string) (*folderRow, error) {
		rows, err := s.listFolderRows(ctx, s.d.Store.R, userID, mailboxID)
		if err != nil {
			return nil, err
		}
		for _, f := range rows {
			if strings.EqualFold(f.Path, p) {
				return f, nil
			}
		}
		return nil, nil
	}
	var parent *folderRow
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		f, err := find(p)
		if err != nil {
			return mailapi.RuleFolder{}, err
		}
		if f == nil {
			parentRemote := ""
			if parent != nil {
				parentRemote = parent.RemoteID
			}
			var created provider.Folder
			err = w0.do(ctx, func(a provider.Adapter, caps provider.Caps) error {
				if !caps.FolderCreate {
					return provider.ErrNotSupported
				}
				cctx, cancel := context.WithTimeout(ctx, time.Minute)
				defer cancel()
				var err error
				created, err = a.CreateFolder(cctx, parts[i], parentRemote)
				return err
			})
			if err != nil {
				if err == provider.ErrNotSupported {
					return mailapi.RuleFolder{}, httpx.BadRequest("This provider doesn't support creating folders")
				}
				return mailapi.RuleFolder{}, providerErr(err, "Couldn't create the folder")
			}
			if err := s.storeFolders(ctx, w0, []provider.Folder{created}, false); err != nil {
				return mailapi.RuleFolder{}, err
			}
			f, err = s.folderByRemote(ctx, mailboxID, created.RemoteID)
			if err != nil {
				return mailapi.RuleFolder{}, err
			}
		}
		parent = f
	}
	out := mailapi.RuleFolder{ID: parent.ID, MailboxID: parent.MailboxID, Name: parent.Name, Path: parent.Path, Role: parent.Role}
	return out, nil
}

func (s *Service) folderByRemote(ctx context.Context, mailboxID, remoteID string) (*folderRow, error) {
	f, err := scanFolder(s.d.Store.R.QueryRowContext(ctx, `SELECT `+folderCols+` FROM mail_folders WHERE mailbox_id = ? AND remote_id = ?`,
		mailboxID, remoteID))
	if isNoRows(err) {
		return nil, mailapi.ErrNotFound
	}
	return f, err
}

// sentAfterWindow: sent mail older than this is never "just sent" (a new
// mailbox's history, a resync).
const sentAfterWindow = 3 * 24 * time.Hour

// SentMessagesAfter implements mailapi.RuleCore.
func (s *Service) SentMessagesAfter(ctx context.Context, userID string, cursor int64, limit int) ([]string, int64, error) {
	var maxN sql.NullInt64
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT MAX(n) FROM mail_messages`).Scan(&maxN); err != nil {
		return nil, cursor, err
	}
	if cursor < 0 || limit <= 0 {
		return []string{}, maxN.Int64, nil
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, n FROM mail_messages WHERE n > ? AND user_id = ? AND outgoing = 1 AND in_sent = 1
		AND draft = 0 AND deleting = 0 AND received_at >= ? ORDER BY n LIMIT ?`,
		cursor, userID, store.FormatTime(s.nowUTC().Add(-sentAfterWindow)), limit)
	if err != nil {
		return nil, cursor, err
	}
	defer rows.Close()
	out := []string{}
	next := cursor
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, cursor, err
		}
		out = append(out, id)
		next = n
	}
	if err := rows.Err(); err != nil {
		return nil, cursor, err
	}
	if len(out) < limit && maxN.Int64 > next {
		next = maxN.Int64 // nothing more of this user's sent mail up to here
	}
	return out, next, nil
}

// SetSignatureIfEmpty implements mailapi.RuleCore: an address without a
// signature for new mail gets a library entry with this content.
func (s *Service) SetSignatureIfEmpty(ctx context.Context, userID, identityID, html string) (bool, error) {
	html = cleanSignature(html)
	if html == "" {
		return false, nil
	}
	set := false
	err := s.writeLibrary(ctx, userID, func(tx *store.Tx, l *library) error {
		is, err := scanIdentities(ctx, tx, `user_id = ? AND id = ?`, userID, identityID)
		if err != nil || len(is) == 0 || strings.TrimSpace(is[0].SignatureHTML) != "" {
			return err
		}
		i := is[0]
		id := newSignatureID()
		if err := l.add(id, "Signature", html, i.Email); err != nil {
			return err
		}
		if strings.TrimSpace(i.SignatureReplyHTML) == "" {
			i.SignatureReplyID = id
		}
		i.SignatureNewID = id
		if err := s.saveLibrary(ctx, tx, userID, l, i.ID); err != nil {
			return err
		}
		assignSignatures(&i, l)
		set = true
		return s.storeIdentitySignatures(tx, userID, i)
	})
	return set, err
}
