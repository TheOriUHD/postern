package mail

import (
	"context"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Mailbox snapshots between a device and its Hub.
//
// A device engine keeps its own copy of each mailbox. Listing a large mailbox
// at the provider is slow (Gmail meters every call; 30,000 messages take half
// an hour at a device's share of the quota) and every new device repeats it.
// The Hub already holds the list, so a device that has not finished its first
// download copies it from the Hub (GET /api/v1/mailboxes/{id}/snapshot,
// newest first) together with the Hub's sync cursor, and then continues at
// the provider from that cursor: only what changed since.
//
// The cursor is taken before the first page, and the pages are read
// afterwards. Whatever changed in between is replayed by the provider from
// that cursor (upserts and deletes are idempotent), so nothing is lost.

const (
	snapshotPage    = 400
	snapshotMaxPage = 1000
)

// MailboxSnapshot is one page of GET /api/v1/mailboxes/{id}/snapshot.
type MailboxSnapshot struct {
	// State and Folders come with the first page only.
	State    []byte             `json:"state,omitempty"`
	Folders  []provider.Folder  `json:"folders,omitempty"`
	Total    int                `json:"total"`
	Messages []provider.Message `json:"messages"`
	Next     string             `json:"next,omitempty"` // cursor of the next page; empty at the end
}

func (s *Service) hMailboxSnapshot(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	// Only a complete, settled full copy is worth copying.
	if m.SyncMode == modeWatch || !m.BackfillDone || m.Resyncing || len(m.SyncState) == 0 {
		return httpx.E(http.StatusConflict, httpx.CodeConflict, "The Hub has no complete copy of this mailbox yet")
	}
	q := r.URL.Query()
	limit := snapshotPage
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		limit = min(n, snapshotMaxPage)
	}
	out := MailboxSnapshot{Messages: []provider.Message{}}
	folderRemote := map[string]string{}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, remote_id, name, path, parent_remote_id, role, selectable, remote_total, remote_unread
		FROM mail_folders WHERE mailbox_id = ? ORDER BY path`, m.ID)
	if err != nil {
		return err
	}
	var folders []provider.Folder
	for rows.Next() {
		var id, role string
		var f provider.Folder
		if err := rows.Scan(&id, &f.RemoteID, &f.Name, &f.Path, &f.ParentRemoteID, &role, &f.Selectable, &f.Total, &f.Unread); err != nil {
			rows.Close()
			return err
		}
		f.Role = provider.FolderRole(role)
		folderRemote[id] = f.RemoteID
		folders = append(folders, f)
	}
	rows.Close()
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ? AND stale = 0 AND deleting = 0`, m.ID).Scan(&out.Total); err != nil {
		return err
	}
	where := `m.mailbox_id = ? AND m.stale = 0 AND m.deleting = 0 AND m.remote_id <> ''`
	args := []any{m.ID}
	if cur := q.Get("cursor"); cur != "" {
		at, id, ok := splitSnapshotCursor(cur)
		if !ok {
			return httpx.BadRequest("Invalid cursor")
		}
		where += ` AND (m.received_at < ? OR (m.received_at = ? AND m.id < ?))`
		args = append(args, at, at, id)
	} else {
		out.State, out.Folders = m.SyncState, folders
	}
	msgs, err := s.loadMessages(ctx, s.d.Store.R, where+` ORDER BY m.received_at DESC, m.id DESC LIMIT `+strconv.Itoa(limit), args...)
	if err != nil {
		return err
	}
	for _, row := range msgs {
		out.Messages = append(out.Messages, snapshotMessage(row, folderRemote))
	}
	if len(msgs) == limit {
		last := msgs[len(msgs)-1]
		out.Next = last.ReceivedAt + "|" + last.ID
	}
	return httpx.OK(w, out)
}

func splitSnapshotCursor(c string) (at, id string, ok bool) {
	for i := len(c) - 1; i >= 0; i-- {
		if c[i] == '|' {
			return c[:i], c[i+1:], c[:i] != "" && c[i+1:] != ""
		}
	}
	return "", "", false
}

// snapshotMessage turns a stored row back into what the provider reported.
func snapshotMessage(m *msgRow, folderRemote map[string]string) provider.Message {
	addrs := func(in []mailapi.Address) []provider.Address {
		out := make([]provider.Address, 0, len(in))
		for _, a := range in {
			out = append(out, provider.Address{Name: a.Name, Email: a.Email})
		}
		return out
	}
	pm := provider.Message{
		Ref: m.ref(), ProviderThreadID: m.ProviderThreadID, MessageID: m.MessageIDHeader, InReplyTo: m.InReplyTo, References: m.Refs,
		To: addrs(m.To), Cc: addrs(m.Cc), Bcc: addrs(m.Bcc), ReplyTo: addrs(m.ReplyTo), Subject: m.Subject,
		Seen: m.Seen, Flagged: m.Flagged, Answered: m.Answered, Draft: m.Draft, Keywords: m.Keywords,
		Size: m.Size, Snippet: m.Snippet, HasAttachments: m.HasAttachments,
	}
	if m.FromEmail != "" || m.FromName != "" {
		pm.From = &provider.Address{Name: m.FromName, Email: m.FromEmail}
	}
	pm.Date, _ = store.ParseTime(m.Date)
	pm.ReceivedAt, _ = store.ParseTime(m.ReceivedAt)
	for _, fid := range m.FolderIDs {
		if rid, ok := folderRemote[fid]; ok {
			pm.FolderRemoteIDs = append(pm.FolderRemoteIDs, rid)
		}
	}
	if len(pm.FolderRemoteIDs) == 0 && m.FolderRemoteID != "" {
		pm.FolderRemoteIDs = []string{m.FolderRemoteID}
	}
	if len(m.Headers) > 0 {
		pm.Headers = textproto.MIMEHeader{}
		for k, v := range m.Headers {
			pm.Headers[textproto.CanonicalMIMEHeaderKey(k)] = v
		}
	}
	return pm
}

// importHubSnapshot copies the mailbox's message list from the Hub into this
// device's store (device engines only) and returns the Hub's sync cursor to
// continue from. nil: nothing was copied (no complete copy on the Hub, Hub
// unreachable, an error on the way); the caller then lists at the provider as
// before. Runs inside a sync step (the worker's sink is set up for bulk).
func (w *worker) importHubSnapshot(ctx context.Context, m *mailboxRow) []byte {
	s := w.s
	if !s.client() || s.opts.Control == nil || s.hubDownFor() > 0 {
		return nil
	}
	var state []byte
	cursor, done, total := "", 0, 0
	for page := 0; ; page++ {
		if ctx.Err() != nil {
			return nil
		}
		path := "/api/v1/mailboxes/" + url.PathEscape(m.ID) + "/snapshot?limit=" + strconv.Itoa(snapshotPage)
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var snap MailboxSnapshot
		if err := s.opts.Control.HubJSON(ctx, http.MethodGet, path, nil, &snap); err != nil {
			if page > 0 {
				s.log.Warn("copying the mailbox from the Hub stopped; continuing at the provider", "mailbox", m.ID, "err", err)
			}
			return nil
		}
		if page == 0 {
			if len(snap.State) == 0 {
				return nil
			}
			state, total = snap.State, snap.Total
			if err := w.Folders(ctx, snap.Folders, true); err != nil {
				return nil
			}
		}
		if len(snap.Messages) > 0 {
			if err := w.Upsert(ctx, snap.Messages); err != nil {
				s.log.Warn("storing the Hub's copy of a mailbox", "mailbox", m.ID, "err", err)
				return nil
			}
			done += len(snap.Messages)
		}
		if total > 0 {
			w.noteSnapshotProgress(ctx, float64(done)/float64(total))
		}
		if snap.Next == "" {
			break
		}
		cursor = snap.Next
	}
	s.log.Info("mailbox copied from the Hub", "mailbox", m.ID, "messages", done)
	return state
}

// noteSnapshotProgress shows the copy's progress like a backfill's (at most
// once a second).
func (w *worker) noteSnapshotProgress(ctx context.Context, p float64) {
	if p > 0.99 {
		p = 0.99
	}
	now := time.Now()
	if now.Sub(w.snapshotNoted) < time.Second {
		return
	}
	w.snapshotNoted = now
	_ = w.s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET backfill_progress = max(backfill_progress, ?) WHERE id = ?`, p, w.id); err != nil {
			return err
		}
		return w.s.emitMailbox(ctx, tx, w.userID, w.id)
	})
}
