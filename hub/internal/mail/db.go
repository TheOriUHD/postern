package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"

	"golang.org/x/oauth2"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// querier is satisfied by *sql.DB (Store.R) and *store.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type scanner interface{ Scan(dest ...any) error }

// ─── small helpers ───

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func parseJSON[T any](s string) T {
	var v T
	if s != "" {
		_ = json.Unmarshal([]byte(s), &v)
	}
	return v
}

// parseList decodes a JSON array column; the common empty value costs nothing.
func parseList[T any](s string) []T {
	if s == "" || s == "[]" {
		return nil
	}
	return parseJSON[[]T](s)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// optIntOf converts an internal flag colour update (nil = unchanged, -1 clears).
func optIntOf(p *int) mailapi.OptInt {
	switch {
	case p == nil:
		return mailapi.OptInt{}
	case *p < 0:
		return mailapi.IntOpt(nil)
	}
	return mailapi.IntOpt(p)
}

// optStringOf converts an internal update (nil = unchanged, "" clears).
func optStringOf(p *string) mailapi.OptString {
	switch {
	case p == nil:
		return mailapi.OptString{}
	case *p == "":
		return mailapi.StringOpt(nil)
	}
	return mailapi.StringOpt(p)
}

func strOrEmpty(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return make([]T, 0)
	}
	return s
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// placeholders returns "?,?,?" for n values.
func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func anyArgs(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// chunks splits ids into slices of at most n (SQLite variable limits).
func chunks(ids []string, n int) [][]string {
	var out [][]string
	for len(ids) > n {
		out = append(out, ids[:n])
		ids = ids[n:]
	}
	if len(ids) > 0 {
		out = append(out, ids)
	}
	return out
}

func uniq(ss []string) []string {
	seen := make(map[string]bool, len(ss))
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func sortedUniq(ss []string) []string {
	out := uniq(ss)
	sort.Strings(out)
	return out
}

func queryStrings(ctx context.Context, q querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// ─── mailboxes ───

type mailboxConfig struct {
	IMAP           *ServerConfig `json:"imap,omitempty"`
	SMTP           *ServerConfig `json:"smtp,omitempty"`
	Username       string        `json:"username,omitempty"`
	JMAPSessionURL string        `json:"jmapSessionUrl,omitempty"`
}

type mailboxCreds struct {
	Password string        `json:"password,omitempty"`
	Token    string        `json:"token,omitempty"`
	OAuth    *oauth2.Token `json:"oauth,omitempty"`
}

type mailboxRow struct {
	ID, UserID, Email, DisplayName, Provider, ProviderLabel, Color string
	Status, StatusMessage                                          string
	LastSyncAt                                                     string
	BackfillDone                                                   bool
	BackfillProgress                                               float64
	LiveSince                                                      string
	Notify                                                         string
	Sound                                                          string // MailboxSound
	SortOrder                                                      int
	Paused                                                         bool
	Config                                                         mailboxConfig
	CredsVersion                                                   int
	SyncState                                                      []byte
	Caps                                                           provider.Caps
	Resyncing                                                      bool
	LastError, LastErrorAt                                         string
	AuthNotified                                                   bool
	CreatedAt                                                      string
	SyncMode                                                       string // full | watch (syncmode.go)
	// BulkSince: when the running backfill or resync began. WatchSince: since
	// when the mailbox is in watch mode. FullStateKept: the full-mode sync
	// cursor is still stored (the full copy has not been pruned).
	BulkSince, WatchSince string
	FullStateKept         bool
	// Grants: extra OAuth permissions (provider.GrantCalendar,
	// provider.GrantMailSettings; grants.go).
	Grants []string
	// Provider address books and shared mailboxes (provcontacts.go, shared.go).
	SharedVia                                       string
	ContactsSource, ContactsSyncedAt, ContactsError string
	ContactsCount                                   int
}

const mailboxCols = `id, user_id, email, display_name, provider, provider_label, color, status, status_message,
	last_sync_at, backfill_done, backfill_progress, live_since, notify, sort_order, paused, config, creds_version,
	sync_state, caps, resyncing, last_error, last_error_at, auth_notified, created_at, sync_mode,
	bulk_since, watch_since, full_sync_state IS NOT NULL, sound, oauth_grants,
	shared_via, contacts_source, contacts_count, contacts_synced_at, contacts_error`

func scanMailbox(sc scanner) (*mailboxRow, error) {
	var m mailboxRow
	var lastSync, liveSince, lastErrAt, bulkSince, watchSince, contactsSynced sql.NullString
	var cfg, caps, grants string
	err := sc.Scan(&m.ID, &m.UserID, &m.Email, &m.DisplayName, &m.Provider, &m.ProviderLabel, &m.Color, &m.Status,
		&m.StatusMessage, &lastSync, &m.BackfillDone, &m.BackfillProgress, &liveSince, &m.Notify, &m.SortOrder,
		&m.Paused, &cfg, &m.CredsVersion, &m.SyncState, &caps, &m.Resyncing, &m.LastError, &lastErrAt,
		&m.AuthNotified, &m.CreatedAt, &m.SyncMode, &bulkSince, &watchSince, &m.FullStateKept, &m.Sound, &grants,
		&m.SharedVia, &m.ContactsSource, &m.ContactsCount, &contactsSynced, &m.ContactsError)
	if err != nil {
		return nil, err
	}
	m.LastSyncAt, m.LiveSince, m.LastErrorAt = strOrEmpty(lastSync), strOrEmpty(liveSince), strOrEmpty(lastErrAt)
	m.BulkSince, m.WatchSince = strOrEmpty(bulkSince), strOrEmpty(watchSince)
	m.ContactsSyncedAt = strOrEmpty(contactsSynced)
	m.Config = parseJSON[mailboxConfig](cfg)
	m.Caps = parseJSON[provider.Caps](caps)
	m.Grants = strings.Fields(grants)
	return &m, nil
}

func (s *Service) loadMailbox(ctx context.Context, q querier, userID, id string) (*mailboxRow, error) {
	query := `SELECT ` + mailboxCols + ` FROM mail_mailboxes WHERE id = ?`
	args := []any{id}
	if userID != "" {
		query += ` AND user_id = ?`
		args = append(args, userID)
	}
	m, err := scanMailbox(q.QueryRowContext(ctx, query, args...))
	if isNoRows(err) {
		return nil, mailapi.ErrNotFound
	}
	return m, err
}

func (s *Service) listMailboxRows(ctx context.Context, q querier, userID string) ([]*mailboxRow, error) {
	query := `SELECT ` + mailboxCols + ` FROM mail_mailboxes`
	var args []any
	if userID != "" {
		query += ` WHERE user_id = ?`
		args = append(args, userID)
	}
	query += ` ORDER BY sort_order, created_at`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*mailboxRow
	for rows.Next() {
		m, err := scanMailbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (m *mailboxRow) api() Mailbox {
	out := Mailbox{
		ID: m.ID, Email: m.Email, DisplayName: m.DisplayName, Provider: m.Provider, ProviderLabel: m.ProviderLabel,
		Color: m.Color, Status: m.Status, StatusMessage: m.StatusMessage, LastSyncAt: m.LastSyncAt,
		Backfill: Backfill{Done: m.BackfillDone, Progress: m.BackfillProgress}, Notify: m.Notify,
		Sound: m.Sound, SortOrder: m.SortOrder, CreatedAt: m.CreatedAt,
	}
	if m.Paused {
		out.Status = StatusPaused
	}
	out.FolderDelete = provider.FolderMailToTrash
	if m.Provider == string(provider.KindGmail) || (m.Config.IMAP != nil && isGmailIMAPHost(m.Config.IMAP.Host)) {
		out.FolderDelete = provider.FolderMailKept
	}
	if m.BackfillDone {
		out.Backfill.Progress = 1
	}
	out.Calendar, out.MailSettings = m.grantState(provider.GrantCalendar), m.grantState(provider.GrantMailSettings)
	if m.Provider == string(provider.KindIMAP) {
		out.IMAP, out.SMTP = m.Config.IMAP, m.Config.SMTP
		out.Username = m.Config.Username
		if out.Username == "" {
			out.Username = m.Email
		}
	}
	m.apiMoreAccess(&out)
	return out
}

// emitMailbox appends a mailbox upsert with its current state.
func (s *Service) emitMailbox(ctx context.Context, tx *store.Tx, userID, id string) error {
	m, err := s.loadMailbox(ctx, tx, userID, id)
	if err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entMailbox, id, s.emittedMailbox(ctx, userID, m.api()))
}

// ─── folders ───

type folderRow struct {
	ID, UserID, MailboxID, RemoteID, Name, Path, ParentRemoteID, Role string
	Selectable                                                        bool
	RemoteTotal, RemoteUnread                                         int
	Favorite, Hidden                                                  bool
	SortOrder                                                         int
	ResetAt                                                           string
	// LocalTotal / LocalUnread are the stored messages of the folder,
	// maintained by triggers (migration 2300); never written from Go except
	// by recountFolders.
	LocalTotal, LocalUnread int
}

const folderCols = `id, user_id, mailbox_id, remote_id, name, path, parent_remote_id, role, selectable,
	remote_total, remote_unread, favorite, hidden, sort_order, reset_at, local_total, local_unread`

func scanFolder(sc scanner) (*folderRow, error) {
	var f folderRow
	var reset sql.NullString
	err := sc.Scan(&f.ID, &f.UserID, &f.MailboxID, &f.RemoteID, &f.Name, &f.Path, &f.ParentRemoteID, &f.Role,
		&f.Selectable, &f.RemoteTotal, &f.RemoteUnread, &f.Favorite, &f.Hidden, &f.SortOrder, &reset, &f.LocalTotal, &f.LocalUnread)
	f.ResetAt = strOrEmpty(reset)
	return &f, err
}

func (s *Service) listFolderRows(ctx context.Context, q querier, userID, mailboxID string) ([]*folderRow, error) {
	query := `SELECT ` + folderCols + ` FROM mail_folders WHERE user_id = ?`
	args := []any{userID}
	if mailboxID != "" {
		query += ` AND mailbox_id = ?`
		args = append(args, mailboxID)
	}
	query += ` ORDER BY mailbox_id, sort_order, path`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*folderRow
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Service) loadFolder(ctx context.Context, q querier, userID, id string) (*folderRow, error) {
	f, err := scanFolder(q.QueryRowContext(ctx, `SELECT `+folderCols+` FROM mail_folders WHERE id = ? AND user_id = ?`, id, userID))
	if isNoRows(err) {
		return nil, mailapi.ErrNotFound
	}
	return f, err
}

// countFolderMessages counts the stored messages of folders by scanning
// their memberships. The API never does this: it reads the counters kept on
// mail_folders (folderRow.LocalTotal / LocalUnread). This is the reference
// for recountFolders and for tests.
func (s *Service) countFolderMessages(ctx context.Context, q querier, folderIDs []string) (map[string][2]int, error) {
	out := map[string][2]int{}
	for _, ch := range chunks(folderIDs, 400) {
		rows, err := q.QueryContext(ctx, `SELECT mf.folder_id, COUNT(*), COALESCE(SUM(CASE WHEN m.seen = 0 AND m.draft = 0 THEN 1 ELSE 0 END), 0)
			FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
			WHERE mf.folder_id IN (`+placeholders(len(ch))+`) GROUP BY mf.folder_id`, anyArgs(ch)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var total, unread int
			if err := rows.Scan(&id, &total, &unread); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = [2]int{total, unread}
		}
		rows.Close()
	}
	return out, nil
}

// recountFolders rewrites the counters of a mailbox's folders from their
// memberships. The triggers keep them exact; this runs at the end of a
// backfill or resync, when every folder is emitted anyway, so a counter that
// ever drifted (a database edited by hand, a bug) heals itself.
func (s *Service) recountFolders(ctx context.Context, tx *store.Tx, mailboxID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE mail_folders SET
		local_total = (SELECT COUNT(*) FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
			WHERE mf.folder_id = mail_folders.id),
		local_unread = (SELECT COUNT(*) FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
			WHERE mf.folder_id = mail_folders.id AND m.seen = 0 AND m.draft = 0)
		WHERE mailbox_id = ?`, mailboxID)
	return err
}

// foldersAPI converts rows (one mailbox or several) to protocol folders.
func (s *Service) foldersAPI(ctx context.Context, q querier, rows []*folderRow) ([]Folder, error) {
	byRemote := map[string]string{}
	for _, f := range rows {
		byRemote[f.MailboxID+"\x00"+f.RemoteID] = f.ID
	}
	out := make([]Folder, 0, len(rows))
	for _, f := range rows {
		total, unread := f.LocalTotal, f.LocalUnread
		// During backfill local counts lag behind; prefer the provider's when larger.
		if f.RemoteTotal > total {
			total = f.RemoteTotal
		}
		if f.RemoteUnread > unread && f.Role != "trash" && f.Role != "spam" {
			unread = f.RemoteUnread
		}
		out = append(out, Folder{
			ID: f.ID, MailboxID: f.MailboxID, Name: f.Name, Path: f.Path,
			ParentID: byRemote[f.MailboxID+"\x00"+f.ParentRemoteID], Role: f.Role, Selectable: f.Selectable,
			UnreadCount: unread, TotalCount: total, Favorite: f.Favorite, Hidden: f.Hidden, SortOrder: f.SortOrder,
		})
	}
	if len(rows) > 0 {
		if err := s.applyFolderPrefs(ctx, q, rows[0].UserID, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// emitFolders appends folder upserts for the given folder ids.
func (s *Service) emitFolders(ctx context.Context, tx *store.Tx, userID string, folderIDs []string) error {
	folderIDs = uniq(folderIDs)
	if len(folderIDs) == 0 {
		return nil
	}
	var rows []*folderRow
	for _, ch := range chunks(folderIDs, 400) {
		r, err := tx.QueryContext(ctx, `SELECT `+folderCols+` FROM mail_folders WHERE user_id = ? AND id IN (`+placeholders(len(ch))+`)`,
			append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return err
		}
		for r.Next() {
			f, err := scanFolder(r)
			if err != nil {
				r.Close()
				return err
			}
			rows = append(rows, f)
		}
		r.Close()
	}
	if len(rows) == 0 {
		return nil
	}
	// Parent ids need the whole mailbox's folders.
	all, err := s.listFolderRows(ctx, tx, userID, rows[0].MailboxID)
	if err != nil {
		return err
	}
	parent := map[string]string{}
	for _, f := range all {
		parent[f.MailboxID+"\x00"+f.RemoteID] = f.ID
	}
	api, err := s.foldersAPI(ctx, tx, rows)
	if err != nil {
		return err
	}
	for i, f := range api {
		if f.ParentID == "" && rows[i].ParentRemoteID != "" {
			f.ParentID = parent[rows[i].MailboxID+"\x00"+rows[i].ParentRemoteID]
		}
		if err := s.d.Changes.Upsert(tx, userID, entFolder, f.ID, f); err != nil {
			return err
		}
	}
	return nil
}

// ─── messages ───

type msgRow struct {
	N                                                                 int64
	ID, UserID, MailboxID, ThreadID, RefKey, RemoteID, FolderRemoteID string
	ProviderThreadID, MessageIDHeader, InReplyTo                      string
	Refs                                                              []string
	FromName, FromEmail                                               string
	To, Cc, Bcc, ReplyTo                                              []mailapi.Address
	Subject, Date, ReceivedAt, Snippet                                string
	Seen, Flagged, Answered, Draft                                    bool
	Keywords                                                          []string
	Size                                                              int64
	HasAttachments, HasLink, HasInvite                                bool
	AttachmentNames                                                   string
	Headers                                                           map[string][]string
	ListID                                                            string
	ListUnsub                                                         *mailapi.ListUnsubscribe
	Category, CategoryOverride                                        string
	Outgoing                                                          bool
	InInbox, InSent, InDrafts, InTrash, InSpam, InArchive             bool
	Warnings                                                          []mailapi.SecurityWarning
	Invite                                                            *mailapi.CalendarInvite
	InviteStatus, BodyState                                           string
	Stale, Deleting                                                   bool

	// Loaded separately.
	FolderIDs []string
	TagIDs    []string
	// mark is loaded where the message is shown to a client (addMarks).
	mark *markRow
	// CopyMailboxes: mailboxes of every copy merged into this
	// representative by dedupe (nil for plain rows).
	CopyMailboxes []string
}

const msgCols = `m.n, m.id, m.user_id, m.mailbox_id, m.thread_id, m.ref_key, m.remote_id, m.folder_remote_id,
	m.provider_thread_id, m.message_id_header, m.in_reply_to, m.refs, m.from_name, m.from_email, m.to_json, m.cc_json,
	m.bcc_json, m.reply_to_json, m.subject, m.date, m.received_at, m.snippet, m.seen, m.flagged, m.answered, m.draft,
	m.keywords, m.size, m.has_attachments, m.has_link, m.has_invite, m.attachment_names, m.headers, m.list_id,
	m.list_unsub, m.category, m.category_override, m.outgoing, m.in_inbox, m.in_sent, m.in_drafts, m.in_trash,
	m.in_spam, m.in_archive, m.warnings, m.invite, m.invite_status, m.body_state, m.stale, m.deleting`

// msgColsLite is msgCols without the stored headers (the largest column and
// the costliest to decode). Thread views, commands and thread aggregation
// never look at them; msgRow.Headers is nil for rows loaded this way.
var msgColsLite = strings.Replace(msgCols, "m.headers,", "'' AS headers,", 1)

func scanMsg(sc scanner) (*msgRow, error) {
	var m msgRow
	var refs, to, cc, bcc, rt, kw, hdr, warn string
	var unsub, invite sql.NullString
	err := sc.Scan(&m.N, &m.ID, &m.UserID, &m.MailboxID, &m.ThreadID, &m.RefKey, &m.RemoteID, &m.FolderRemoteID,
		&m.ProviderThreadID, &m.MessageIDHeader, &m.InReplyTo, &refs, &m.FromName, &m.FromEmail, &to, &cc, &bcc, &rt,
		&m.Subject, &m.Date, &m.ReceivedAt, &m.Snippet, &m.Seen, &m.Flagged, &m.Answered, &m.Draft, &kw, &m.Size,
		&m.HasAttachments, &m.HasLink, &m.HasInvite, &m.AttachmentNames, &hdr, &m.ListID, &unsub, &m.Category,
		&m.CategoryOverride, &m.Outgoing, &m.InInbox, &m.InSent, &m.InDrafts, &m.InTrash, &m.InSpam, &m.InArchive,
		&warn, &invite, &m.InviteStatus, &m.BodyState, &m.Stale, &m.Deleting)
	if err != nil {
		return nil, err
	}
	m.Refs = parseList[string](refs)
	m.To, m.Cc, m.Bcc, m.ReplyTo = parseList[mailapi.Address](to), parseList[mailapi.Address](cc),
		parseList[mailapi.Address](bcc), parseList[mailapi.Address](rt)
	m.Keywords = parseList[string](kw)
	if hdr != "" && hdr != "{}" {
		m.Headers = parseJSON[map[string][]string](hdr)
	}
	if warn != "" && warn != "[]" {
		m.Warnings = parseJSON[[]mailapi.SecurityWarning](warn)
	}
	if unsub.Valid && unsub.String != "" && unsub.String != "null" {
		m.ListUnsub = parseJSON[*mailapi.ListUnsubscribe](unsub.String)
	}
	if invite.Valid && invite.String != "" && invite.String != "null" {
		m.Invite = parseJSON[*mailapi.CalendarInvite](invite.String)
	}
	return &m, nil
}

// effectiveCategory is the rule override or the classifier's category.
func (m *msgRow) effectiveCategory() string {
	if m.CategoryOverride != "" {
		return m.CategoryOverride
	}
	if m.Category == "" {
		return "people"
	}
	return m.Category
}

func (m *msgRow) from() mailapi.Address { return mailapi.Address{Name: m.FromName, Email: m.FromEmail} }

// risk is how likely a received message is fake: the Hub's checks, an AI
// model's answer and the user's word, the last two from its mark (nil = none).
func (m *msgRow) risk(mk *markRow) string {
	if m.Outgoing || m.Draft {
		return ""
	}
	if mk == nil {
		return phish.Risk(m.Warnings)
	}
	return phish.Verdict(m.Warnings, mk.AICheck, mk.MarkedSafe)
}

// addMarks loads the marks msgRow.api needs.
func (s *Service) addMarks(ctx context.Context, q querier, userID string, msgs []*msgRow) error {
	marks, err := s.loadMarks(ctx, q, userID, markKeysOf(msgs))
	if err != nil {
		return err
	}
	for _, m := range msgs {
		m.mark = marks[markKey(m)]
	}
	return nil
}

func (m *msgRow) ref() provider.MessageRef {
	return provider.MessageRef{RemoteID: m.RemoteID, FolderRemoteID: m.FolderRemoteID}
}

// loadMessages loads messages by a WHERE clause over alias m, plus memberships.
//
// Write the clause so its index is the only sensible one without statistics
// (store package comment): the id, thread or ref term plain, the owner as
// "+m.user_id = ?".
func (s *Service) loadMessages(ctx context.Context, q querier, where string, args ...any) ([]*msgRow, error) {
	return s.loadMessageCols(ctx, q, msgCols, where, args...)
}

// loadMessagesLite is loadMessages without the stored headers.
func (s *Service) loadMessagesLite(ctx context.Context, q querier, where string, args ...any) ([]*msgRow, error) {
	return s.loadMessageCols(ctx, q, msgColsLite, where, args...)
}

// threadMessageRows loads the messages of threads (deleting ones excluded),
// oldest first, without headers.
func (s *Service) threadMessageRows(ctx context.Context, q querier, userID string, threadIDs []string) ([]*msgRow, error) {
	var out []*msgRow
	for _, ch := range chunks(uniq(threadIDs), 300) {
		ms, err := s.loadMessagesLite(ctx, q, `m.thread_id IN (`+placeholders(len(ch))+`) AND +m.user_id = ? AND m.deleting = 0
			ORDER BY m.received_at, m.n`, append(anyArgs(ch), userID)...)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

func (s *Service) loadMessageCols(ctx context.Context, q querier, cols, where string, args ...any) ([]*msgRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+cols+` FROM mail_messages m WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []*msgRow
	for rows.Next() {
		m, err := scanMsg(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadMemberships(ctx, q, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) loadMessagesByIDs(ctx context.Context, q querier, userID string, ids []string) ([]*msgRow, error) {
	var out []*msgRow
	for _, ch := range chunks(uniq(ids), 400) {
		ms, err := s.loadMessagesLite(ctx, q, `m.id IN (`+placeholders(len(ch))+`) AND +m.user_id = ?`, append(anyArgs(ch), userID)...)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

func (s *Service) loadMessage(ctx context.Context, q querier, userID, id string) (*msgRow, error) {
	ms, err := s.loadMessages(ctx, q, `m.id = ? AND +m.user_id = ?`, id, userID)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, mailapi.ErrNotFound
	}
	return ms[0], nil
}

func (s *Service) loadMemberships(ctx context.Context, q querier, msgs []*msgRow) error {
	if len(msgs) == 0 {
		return nil
	}
	byID := make(map[string]*msgRow, len(msgs))
	ids := make([]string, 0, len(msgs))
	for _, m := range msgs {
		byID[m.ID] = m
		ids = append(ids, m.ID)
		m.FolderIDs, m.TagIDs = nil, nil
	}
	for _, ch := range chunks(ids, 400) {
		for _, spec := range []struct {
			query string
			tags  bool
		}{
			{`SELECT message_id, folder_id FROM mail_message_folders WHERE message_id IN (` + placeholders(len(ch)) + `)`, false},
			{`SELECT message_id, tag_id FROM mail_message_tags WHERE message_id IN (` + placeholders(len(ch)) + `)`, true},
		} {
			rows, err := q.QueryContext(ctx, spec.query, anyArgs(ch)...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var mid, oid string
				if err := rows.Scan(&mid, &oid); err != nil {
					rows.Close()
					return err
				}
				if m := byID[mid]; m != nil {
					if spec.tags {
						m.TagIDs = append(m.TagIDs, oid)
					} else {
						m.FolderIDs = append(m.FolderIDs, oid)
					}
				}
			}
			rows.Close()
		}
	}
	for _, m := range msgs {
		sort.Strings(m.FolderIDs)
		sort.Strings(m.TagIDs)
	}
	return nil
}

func (s *Service) loadAttachments(ctx context.Context, q querier, msgIDs []string) (map[string][]mailapi.Attachment, error) {
	out := map[string][]mailapi.Attachment{}
	order := map[string][]int{}
	for _, ch := range chunks(uniq(msgIDs), 400) {
		rows, err := q.QueryContext(ctx, `SELECT message_id, id, filename, content_type, size, inline, content_id, user_id, part, section
			FROM mail_attachments WHERE message_id IN (`+placeholders(len(ch))+`) ORDER BY message_id, part`, anyArgs(ch)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var mid string
			var a mailapi.Attachment
			var uid string
			var part int
			var section sql.NullString
			if err := rows.Scan(&mid, &a.ID, &a.Filename, &a.ContentType, &a.Size, &a.Inline, &a.ContentID, &uid, &part, &section); err != nil {
				rows.Close()
				return nil, err
			}
			// A part left out of the stored source is an estimate until its blob exists.
			if section.Valid && section.String != "" {
				_, err := os.Stat(s.blobPath(uid, mid, partBlob(part)))
				a.SizeEstimated = err != nil
			}
			a.Message = isMessageAttachment(a.ContentType, a.Filename)
			out[mid] = append(out[mid], a)
			order[mid] = append(order[mid], attachmentOrder(part))
		}
		rows.Close()
	}
	for mid, list := range out {
		keys := order[mid]
		if sort.IntsAreSorted(keys) {
			continue
		}
		idx := make([]int, len(list))
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(i, j int) bool { return keys[idx[i]] < keys[idx[j]] })
		sorted := make([]mailapi.Attachment, len(list))
		for i, k := range idx {
			sorted[i] = list[k]
		}
		out[mid] = sorted
	}
	return out, nil
}

// attachmentOrder places the files of a winmail.dat where the winmail.dat
// part was (mailmime.TNEFBase).
func attachmentOrder(part int) int {
	if part >= mailmime.TNEFBase {
		i := part - mailmime.TNEFBase
		return (i/1000)*1000 + 1 + i%1000
	}
	return part * 1000
}

// apiMessage converts a row to the protocol Message.
func (m *msgRow) api(atts []mailapi.Attachment) mailapi.Message {
	out := mailapi.Message{
		ID: m.ID, ThreadID: m.ThreadID, MailboxID: m.MailboxID, FolderIDs: nonNil(m.FolderIDs),
		From: m.from(), To: nonNil(m.To), Cc: nonNil(m.Cc), Bcc: nonNil(m.Bcc), ReplyTo: nonNil(m.ReplyTo),
		Subject: m.Subject, Date: m.Date, Snippet: m.Snippet, Seen: m.Seen, Flagged: m.Flagged,
		Answered: m.Answered, IsDraft: m.Draft, TagIDs: nonNil(m.TagIDs), Attachments: nonNil(atts), Size: m.Size,
		MessageIDHeader: m.MessageIDHeader, InReplyTo: m.InReplyTo, References: nonNil(m.Refs),
		ListUnsubscribe: m.ListUnsub, Warnings: nonNil(m.Warnings), BodyState: m.BodyState,
	}
	if out.Date == "" {
		out.Date = m.ReceivedAt
	}
	if !m.Outgoing && !m.Draft {
		out.Risk, out.SenderDomain = m.risk(m.mark), phish.SenderDomain(out.From)
		if m.mark != nil {
			out.AICheck, out.MarkedSafe = m.mark.AICheck, m.mark.MarkedSafe
		}
	}
	if m.Invite != nil {
		inv := *m.Invite
		if m.InviteStatus != "" {
			inv.MyStatus = m.InviteStatus
		}
		inv.Attendees = nonNil(inv.Attendees)
		out.Invite = &inv
	}
	if out.BodyState == "" {
		out.BodyState = "fetchable"
	}
	return out
}

// ─── threads ───

type threadRow struct {
	mailapi.ThreadSummary // SortKey included
	BumpedAt              string
	// View memberships and state that are stored but not part of the summary.
	InSent, InTrash, InSpam, InArchive, InAll bool
	FollowUpSetAt                             string
}

const threadCols = `t.id, t.subject, t.snippet, t.participants, t.last_from, t.message_count, t.unread_count,
	t.draft_count, t.last_message_at, t.sort_key, t.mailbox_ids, t.folder_ids, t.tag_ids, t.flagged,
	t.has_attachments, t.in_inbox, t.pinned, t.muted, t.snoozed_until, t.follow_up_at, t.category, t.is_vip, t.screened, t.bumped_at,
	t.in_sent, t.in_trash, t.in_spam, t.in_archive, t.in_all, t.follow_up_set_at, t.notify_replies,
	t.flag_color, t.flag_due_at, t.size, t.sent_at, t.sent_message_id, t.sent_snippet, t.thread_color, t.risk, t.sent_to`

func scanThread(sc scanner) (*threadRow, error) {
	var t threadRow
	var parts, last, mbx, fld, tags, sentTo string
	var snoozed, follow, bumped, followSet, flagDue sql.NullString
	var flagColor, color sql.NullInt64
	err := sc.Scan(&t.ID, &t.Subject, &t.Snippet, &parts, &last, &t.MessageCount, &t.UnreadCount, &t.DraftCount,
		&t.LastMessageAt, &t.SortKey, &mbx, &fld, &tags, &t.Flagged, &t.HasAttachments, &t.InInbox, &t.Pinned,
		&t.Muted, &snoozed, &follow, &t.Category, &t.IsVIP, &t.Screened, &bumped,
		&t.InSent, &t.InTrash, &t.InSpam, &t.InArchive, &t.InAll, &followSet, &t.NotifyReplies, &flagColor, &flagDue, &t.Size,
		&t.SentAt, &t.SentMessageID, &t.SentSnippet, &color, &t.Risk, &sentTo)
	t.BumpedAt, t.FollowUpSetAt = strOrEmpty(bumped), strOrEmpty(followSet)
	if err != nil {
		return nil, err
	}
	if flagColor.Valid {
		c := int(flagColor.Int64)
		t.FlagColor = &c
	}
	if color.Valid {
		c := int(color.Int64)
		t.Color = &c
	}
	t.FlagDueAt = strOrEmpty(flagDue)
	if sentTo != "" {
		t.SentTo = parseJSON[[]mailapi.Address](sentTo)
	}
	t.Participants = nonNil(parseJSON[[]mailapi.Address](parts))
	t.LastFrom = parseJSON[mailapi.Address](last)
	t.MailboxIDs = nonNil(parseJSON[[]string](mbx))
	t.FolderIDs = nonNil(parseJSON[[]string](fld))
	t.TagIDs = nonNil(parseJSON[[]string](tags))
	t.SnoozedUntil, t.FollowUpAt = strOrEmpty(snoozed), strOrEmpty(follow)
	if t.Category == "" {
		t.Category = "people"
	}
	return &t, nil
}

func (s *Service) loadThreads(ctx context.Context, q querier, userID string, ids []string) (map[string]*threadRow, error) {
	out := map[string]*threadRow{}
	for _, ch := range chunks(uniq(ids), 400) {
		rows, err := q.QueryContext(ctx, `SELECT `+threadCols+` FROM mail_threads t WHERE t.id IN (`+placeholders(len(ch))+`) AND +t.user_id = ?`,
			append(anyArgs(ch), userID)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			t, err := scanThread(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out[t.ID] = t
		}
		rows.Close()
	}
	return out, nil
}

func (s *Service) loadThread(ctx context.Context, q querier, userID, id string) (*threadRow, error) {
	t, err := scanThread(q.QueryRowContext(ctx, `SELECT `+threadCols+` FROM mail_threads t WHERE t.id = ? AND +t.user_id = ?`, id, userID))
	if isNoRows(err) {
		return nil, mailapi.ErrNotFound
	}
	return t, err
}

// myAddresses returns the user's own addresses (mailbox and identity emails), lowercase.
func (s *Service) myAddresses(ctx context.Context, q querier, userID string) (map[string]bool, error) {
	list, err := queryStrings(ctx, q, `SELECT lower(email) FROM mail_mailboxes WHERE user_id = ?
		UNION SELECT lower(email) FROM mail_identities WHERE user_id = ?`, userID, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, a := range list {
		out[a] = true
	}
	return out, nil
}

// isGmailIMAPHost reports whether an IMAP host is Gmail's (deleting a folder
// there removes a label; the mail stays in All Mail).
func isGmailIMAPHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	return h == "imap.gmail.com" || h == "imap.googlemail.com" || strings.HasSuffix(h, ".gmail.com")
}
