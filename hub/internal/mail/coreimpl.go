package mail

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/provider"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
)

// MessageContent implements mailapi.Core: it fetches the body when needed and
// returns text, HTML sanitized with remote content blocked, headers and ICS.
func (s *Service) MessageContent(ctx context.Context, userID, messageID string) (*mailapi.Content, error) {
	return s.messageContent(ctx, userID, messageID, false)
}

// ForwardContent is a message as quoted in a forward or a reply: image references are kept for the recipient without loading them in the draft.
func (s *Service) ForwardContent(ctx context.Context, userID, messageID string) (*mailapi.Content, error) {
	return s.messageContent(ctx, userID, messageID, true)
}

func (s *Service) messageContent(ctx context.Context, userID, messageID string, forward bool) (*mailapi.Content, error) {
	m, err := s.ensureBody(ctx, userID, messageID)
	if err != nil && !errors.Is(err, errBodyUnavailable) {
		return nil, err
	}
	atts, aerr := s.loadAttachments(ctx, s.d.Store.R, []string{m.ID})
	if aerr != nil {
		return nil, aerr
	}
	email, _ := s.MailboxEmail(ctx, userID, m.MailboxID)
	out := &mailapi.Content{Message: m.api(atts[m.ID]), MailboxEmail: email}
	var content *storedContent
	if err == nil {
		if content, err = s.loadContent(ctx, userID, messageID); err != nil {
			return nil, err
		}
	}
	out.Headers = contentHeaders(content, m)
	if content == nil {
		out.Text = m.Snippet
		return out, nil
	}
	out.Text, out.ICS = content.Text, content.ICS
	if content.HTML != "" {
		_, cidURL := s.bodyURLs(userID, atts[m.ID])
		out.HTML = sanitize.HTML(content.HTML, sanitize.Options{CIDURL: cidURL, ForwardImages: forward}).HTML
	}
	return out, nil
}

// SetInviteStatus implements mailapi.Core.
func (s *Service) SetInviteStatus(ctx context.Context, userID, messageID, status string) error {
	switch status {
	case "needs-action", "accepted", "tentative", "declined":
	default:
		return errors.New("invalid invite status")
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		m, err := s.loadMessage(ctx, tx, userID, messageID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail_messages SET invite_status = ? WHERE id = ?`, status, m.ID); err != nil {
			return err
		}
		_, err = s.touchThreads(ctx, tx, userID, []string{m.ThreadID}, []string{m.ID})
		return err
	})
}

// FolderByRole implements mailapi.Core.
func (s *Service) FolderByRole(ctx context.Context, userID, mailboxID string, role provider.FolderRole) (string, string, error) {
	var id, remote string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT id, remote_id FROM mail_folders WHERE user_id = ? AND mailbox_id = ? AND role = ?
		ORDER BY id LIMIT 1`, userID, mailboxID, string(role)).Scan(&id, &remote)
	if isNoRows(err) {
		return "", "", mailapi.ErrNotFound
	}
	return id, remote, err
}

// WithAdapter implements mailapi.Core (provider errors are returned
// unchanged). Callers send mail: they get the mailbox's second connection, so
// a message leaves at once and not after the sync step in progress.
func (s *Service) WithAdapter(ctx context.Context, userID, mailboxID string, fn func(a provider.Adapter, caps provider.Caps) error) error {
	w, err := s.workerFor(ctx, userID, mailboxID)
	if err != nil {
		return err
	}
	// Callers write through it (send, rule actions): an update waits for it.
	defer quiet.Begin(quiet.ProviderWrite)()
	return w.interactive(ctx, true, false, fn)
}

// OnSent implements mailapi.Core.
func (s *Service) OnSent(ctx context.Context, userID string, info mailapi.SentInfo) error {
	msgID := strings.Trim(strings.TrimSpace(info.MessageIDHeader), "<>")
	sentAt := info.SentAt
	if sentAt.IsZero() {
		sentAt = s.nowUTC()
	}
	err := s.onSentLocal(ctx, userID, info, msgID, sentAt)
	if err != nil || !s.client() || info.FollowUpAt == nil || normMsgID(msgID) == "" {
		return err
	}
	// A device sent it (DIRECT-MODE.md §11.2): the follow-up reminder is a
	// mark on the sent message, written through the Hub (write-behind).
	at := store.FormatTime(info.FollowUpAt.UTC())
	return s.putMarksClient(ctx, userID, []markUpdate{{keys: []string{normMsgID(msgID)}, follow: &at}})
}

func (s *Service) onSentLocal(ctx context.Context, userID string, info mailapi.SentInfo, msgID string, sentAt time.Time) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		my, err := s.myAddresses(ctx, tx, userID)
		if err != nil {
			return err
		}
		rcpts := append(append(append([]mailapi.Address(nil), info.To...), info.Cc...), info.Bcc...)
		if err := s.bumpContactsSent(ctx, tx, userID, rcpts, store.FormatTime(sentAt), msgID, my); err != nil {
			return err
		}
		if msgID != "" {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO mail_sent_log(user_id, message_id_header, created_at) VALUES (?, ?, ?)`,
				userID, msgID, store.Now()); err != nil {
				return err
			}
		}
		if info.InReplyToMessageID != "" {
			m, err := s.loadMessage(ctx, tx, userID, info.InReplyToMessageID)
			if err == nil {
				copies, err := s.withCopies(ctx, tx, userID, []*msgRow{m})
				if err != nil {
					return err
				}
				if err := s.applyToMessages(ctx, tx, userID, "", copies, provider.OpSetAnswered, opParams{Value: true}); err != nil {
					return err
				}
			} else if !errors.Is(err, mailapi.ErrNotFound) {
				return err
			}
		}
		if info.FollowUpAt == nil || normMsgID(msgID) == "" || s.client() {
			return nil // client mode: the follow-up mark is a Hub write (below)
		}
		// The reminder is a mark on the sent message: its thread (on every
		// engine) picks it up once the sent copy is synced.
		key := normMsgID(msgID)
		cur, err := s.loadMarks(ctx, tx, userID, []string{key})
		if err != nil {
			return err
		}
		mk := cur[key]
		if mk == nil {
			mk = &markRow{Key: key}
		}
		mk.FollowUpAt, mk.FollowUpSetAt, mk.UpdatedAt = store.FormatTime(info.FollowUpAt.UTC()), store.FormatTime(sentAt), ""
		if err := s.writeMark(ctx, tx, userID, mk); err != nil {
			return err
		}
		return s.touchMarkThreads(ctx, tx, userID, []string{key})
	})
}

// MatchMessage implements mailapi.Core.
func (s *Service) MatchMessage(ctx context.Context, userID, q, messageID string) (bool, error) {
	cs, err := s.compileSearch(ctx, userID, q)
	if err != nil {
		return false, err
	}
	var x int
	err = s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM mail_messages m JOIN mail_threads t ON t.id = m.thread_id
		WHERE m.id = ? AND +m.user_id = ? AND (`+cs.expr+`)`, append([]any{messageID, userID}, cs.args...)...).Scan(&x)
	if isNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// maxSearchMessages bounds the message ids SearchThreads returns.
const maxSearchMessages = 50000

// SearchThreads implements mailapi.Core. One pass over the matches yields
// the message ids (newest first) and the thread total; the summaries of the
// newest threads are then read by id.
func (s *Service) SearchThreads(ctx context.Context, userID, q string, mailboxIDs []string, limit int) (int, []mailapi.ThreadSummary, []string, error) {
	cs, err := s.compileSearch(ctx, userID, q)
	if err != nil {
		return 0, nil, nil, err
	}
	from, where, args := searchMessages(cs, userID)
	if len(mailboxIDs) > 0 {
		where += ` AND m.mailbox_id IN (` + placeholders(len(mailboxIDs)) + `)`
		args = append(args, anyArgs(mailboxIDs)...)
	}
	if !cs.includesJunk {
		where += ` AND m.in_trash = 0 AND m.in_spam = 0`
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT m.id, m.thread_id FROM `+from+` WHERE `+where+` ORDER BY m.received_at DESC`, args...)
	if err != nil {
		return 0, nil, nil, err
	}
	msgIDs := []string{}
	seen := map[string]bool{}
	var tids []string
	for rows.Next() {
		var mid, tid string
		if err := rows.Scan(&mid, &tid); err != nil {
			rows.Close()
			return 0, nil, nil, err
		}
		if len(msgIDs) < maxSearchMessages {
			msgIDs = append(msgIDs, mid)
		}
		if !seen[tid] {
			seen[tid] = true
			tids = append(tids, tid)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, nil, err
	}
	threads := []mailapi.ThreadSummary{}
	if limit > 0 && len(tids) > 0 {
		// Rank by the list order (sort key) and keep the top. tids is ordered
		// by the newest matching message, which is close to it: beyond a few
		// thousand matches only that head is ranked.
		head := tids
		if max := limit + 5000; len(head) > max {
			head = head[:max]
		}
		ts, err := s.loadThreads(ctx, s.d.Store.R, userID, head)
		if err != nil {
			return 0, nil, nil, err
		}
		list := make([]*threadRow, 0, len(ts))
		for _, t := range ts {
			list = append(list, t)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].SortKey != list[j].SortKey {
				return list[i].SortKey > list[j].SortKey
			}
			return list[i].ID > list[j].ID
		})
		for _, t := range list {
			if len(threads) == limit {
				break
			}
			threads = append(threads, t.ThreadSummary)
		}
	}
	return len(tids), threads, msgIDs, nil
}

// ─── routes ───

// routes registers mail-core's routes. Device engines (client mode) only
// serve the mail plane; control-plane routes are proxied to the Hub by
// clientmode (DIRECT-MODE.md §3).
func (s *Service) routes(srv *api.Server) {
	srv.SetLanguage(s.requestLanguage)
	a, adm, pub := api.Authed, api.Admin, api.Public
	h := func(pattern string, access api.Access, fn httpx.HandlerFunc) {
		srv.Handle(pattern, access, s.webActivity(fn))
	}
	hub := !s.client()

	// Mail plane (every engine).
	h("GET /api/v1/mailboxes", a, s.hListMailboxes)
	h("POST /api/v1/mailboxes/{id}/resync", a, s.hResync)
	h("POST /api/v1/mailboxes/check", a, s.hCheckMail)
	h("GET /api/v1/folders", a, s.hListFolders)
	h("GET /api/v1/threads", a, s.hListThreads)
	h("GET /api/v1/threads/lookup", a, s.hThreadLookup)
	h("GET /api/v1/threads/{id}", a, s.hThread)
	h("GET /api/v1/counts", a, s.hCounts)
	h("GET /api/v1/messages/{id}", a, s.hMessage)
	h("GET /api/v1/messages/{id}/body", a, s.hMessageBody)
	h("GET /api/v1/messages/{id}/raw", a, s.hMessageRaw)
	h("GET /api/v1/messages/{id}/headers", a, s.hMessageHeaders)
	h("GET /api/v1/message-source", a, s.hMessageSource)
	h("GET /api/v1/mailboxes/{id}/snapshot", a, s.hMailboxSnapshot)
	h("GET /api/v1/attachments/{id}", pub, s.hAttachment) // signed links work without a session
	h("GET /api/v1/attachments/{id}/message", a, s.hAttachmentMessage)
	h("GET /api/v1/messages/{id}/attachments.zip", a, s.hAttachmentsZip)
	srv.HandleHTTP("GET /api/v1/proxy/image", pub, http.HandlerFunc(s.hProxy))
	h("GET /api/v1/proxy/site-icon", a, s.hSiteIcon)
	srv.HandleHTTP("GET /api/v1/proxy/remote", a, http.HandlerFunc(s.hProxyRemote))
	srv.HandleHTTP("GET "+brandPath, pub, http.HandlerFunc(s.hBrandLogo))
	h("GET /api/v1/search/suggest", a, s.hSuggest)
	h("GET /api/v1/search/top", a, s.hSearchTop)
	h("POST /api/v1/search/server", a, s.hSearchServer)
	h("GET /api/v1/attachments", a, s.hListAttachments)
	h("POST /api/v1/commands", a, s.hCommands)
	h("GET /api/v1/contacts", a, s.hListContacts)
	h("GET /api/v1/contacts/lookup", a, s.hLookupContact)
	h("GET /api/v1/contacts/{id}", a, s.hGetContact)
	h("PATCH /api/v1/contacts/{id}", a, s.hPatchContact)
	h("GET /api/v1/subscriptions", a, s.hSubscriptions)
	h("GET /api/v1/nudges", a, s.hNudges)
	h("POST /api/v1/nudges/{threadId}/dismiss", a, s.hDismissNudge)
	h("POST /api/v1/threads/{id}/cleanup", a, s.hThreadCleanup)

	if hub {
		h("POST /api/v1/mailboxes/discover", a, s.hDiscover)
		h("POST /api/v1/mailboxes", a, s.hAddMailbox)
		h("PATCH /api/v1/mailboxes/{id}", a, s.hPatchMailbox)
		h("DELETE /api/v1/mailboxes/{id}", a, s.hDeleteMailbox)
		h("PUT /api/v1/mailboxes/{id}/credentials", a, s.hUpdateCredentials)
		h("GET /api/v1/mailboxes/{id}/out-of-office", a, s.hGetOutOfOffice) // outofoffice.go
		h("PUT /api/v1/mailboxes/{id}/out-of-office", a, s.hPutOutOfOffice)
		h("GET /api/v1/mailboxes/{id}/server-filters", a, s.hServerFilters)
		h("POST /api/v1/mailboxes/{id}/contacts/sync", a, s.hSyncContacts)
		h("POST /api/v1/mailboxes/{id}/shared", a, s.hAddSharedMailbox)
		h("GET /api/v1/mailboxes/{id}/aliases", a, s.hAliases)
		h("POST /api/v1/cloud-links", a, s.hCloudLink)
		h("POST /api/v1/mailboxes/oauth/start", a, s.hOAuthStart)
		srv.HandleHTTP("GET /api/v1/oauth/callback/google", pub, http.HandlerFunc(s.hOAuthCallback))
		srv.HandleHTTP("GET /api/v1/oauth/callback/microsoft", pub, http.HandlerFunc(s.hOAuthCallbackMicrosoft))
		h("POST /api/v1/mailboxes/oauth/device/start", a, s.hDeviceStart)
		h("GET /api/v1/mailboxes/oauth/device/{flowId}", a, s.hDeviceStatus)
		h("GET /api/v1/admin/providers", adm, s.hGetProviders)
		h("PUT /api/v1/admin/providers/google", adm, s.hPutGoogle)
		h("PUT /api/v1/admin/providers/microsoft", adm, s.hPutMicrosoft)
		h("GET /api/v1/admin/sync-health", adm, s.hSyncHealth)

		h("GET /api/v1/identities", a, s.hListIdentities)
		h("POST /api/v1/identities", a, s.hCreateIdentity)
		h("PATCH /api/v1/identities/{id}", a, s.hPatchIdentity)
		h("DELETE /api/v1/identities/{id}", a, s.hDeleteIdentity)
		h("GET /api/v1/signatures", a, s.hListSignatures)
		h("POST /api/v1/signatures", a, s.hCreateSignature)
		h("PATCH /api/v1/signatures/{id}", a, s.hPatchSignature)
		h("DELETE /api/v1/signatures/{id}", a, s.hDeleteSignature)
		h("GET /api/v1/spaces", a, s.hListSpaces)
		h("POST /api/v1/spaces", a, s.hCreateSpace)
		h("PATCH /api/v1/spaces/{id}", a, s.hPatchSpace)
		h("DELETE /api/v1/spaces/{id}", a, s.hDeleteSpace)
		h("POST /api/v1/folders", a, s.hCreateFolder)
		h("PATCH /api/v1/folders/{id}", a, s.hPatchFolder)
		h("PUT /api/v1/folders/{id}", a, s.hUpdateFolder)
		h("DELETE /api/v1/folders/{id}", a, s.hDeleteFolder)
		h("GET /api/v1/folder-prefs", a, s.hListFolderPrefs)
		h("GET /api/v1/tags", a, s.hListTags)
		h("POST /api/v1/tags", a, s.hCreateTag)
		h("PATCH /api/v1/tags/{id}", a, s.hPatchTag)
		h("DELETE /api/v1/tags/{id}", a, s.hDeleteTag)
		h("GET /api/v1/splits", a, s.hListSplits)
		h("POST /api/v1/splits", a, s.hCreateSplit)
		h("PATCH /api/v1/splits/{id}", a, s.hPatchSplit)
		h("DELETE /api/v1/splits/{id}", a, s.hDeleteSplit)

		h("GET /api/v1/marks", a, s.hListMarks)
		h("POST /api/v1/marks", a, s.hPostMarks)
		h("GET /api/v1/senders", a, s.hListSenders)
		h("POST /api/v1/senders", a, s.hPostSender)
		h("POST /api/v1/import", a, s.hCreateImport)
		h("GET /api/v1/import/{id}", a, s.hGetImport)
		h("DELETE /api/v1/import/{id}", a, s.hDeleteImport)
		h("PUT /api/v1/import/{id}/data", a, s.hImportData)
		h("POST /api/v1/import/{id}/files", a, s.hImportFile)
		h("POST /api/v1/import/{id}/finish", a, s.hFinishImport)
		h("POST /api/v1/folders/{id}/export", a, s.hExportFolder)
		h("GET /api/v1/exports/{id}", pub, s.hExportDownload) // a signed link, no session

		h("GET /api/v1/vault/mailboxes", a, s.hVaultMailboxes)
		h("PUT /api/v1/vault/mailboxes/{id}", a, s.hPutVaultMailbox)
	}

	srv.AddBootstrap("mailboxes", func(ctx context.Context, p *core.Principal) (any, error) { return s.mailboxesAPI(ctx, p.UserID) })
	srv.AddBootstrap("folders", func(ctx context.Context, p *core.Principal) (any, error) {
		f, err := s.allFolders(ctx, p.UserID)
		return nonNil(f), err
	})
	srv.AddBootstrap("signatures", func(ctx context.Context, p *core.Principal) (any, error) { return s.Signatures(ctx, p.UserID) })
	srv.AddBootstrap("identities", func(ctx context.Context, p *core.Principal) (any, error) {
		if err := s.adoptSignatures(ctx, p.UserID); err != nil {
			return nil, err
		}
		return s.Identities(ctx, p.UserID)
	})
	srv.AddBootstrap("spaces", func(ctx context.Context, p *core.Principal) (any, error) { return s.listSpaces(ctx, p.UserID) })
	srv.AddBootstrap("tags", func(ctx context.Context, p *core.Principal) (any, error) { return s.listTags(ctx, p.UserID) })
	srv.AddBootstrap("splits", func(ctx context.Context, p *core.Principal) (any, error) { return s.listSplits(ctx, p.UserID) })
	srv.AddBootstrap("marks", func(ctx context.Context, p *core.Principal) (any, error) {
		return s.listMarks(ctx, s.d.Store.R, p.UserID)
	})
	srv.AddBootstrap("senders", func(ctx context.Context, p *core.Principal) (any, error) {
		return s.listSenders(ctx, s.d.Store.R, p.UserID)
	})
	srv.AddBootstrap("folderPrefs", func(ctx context.Context, p *core.Principal) (any, error) {
		return s.listFolderPrefs(ctx, s.d.Store.R, p.UserID)
	})
}

// ─── admin ───

func (s *Service) hSyncHealth(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	rows, err := s.listMailboxRows(ctx, s.d.Store.R, "")
	if err != nil {
		return err
	}
	out := make([]SyncHealth, 0, len(rows))
	owners := map[string]string{}
	now := s.nowUTC()
	for _, m := range rows {
		h := SyncHealth{Mailbox: s.localMailbox(r.Context(), httpx.MustPrincipal(r).UserID, m.api()), LastError: m.LastError, LastErrorAt: m.LastErrorAt}
		_ = s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, m.ID).Scan(&h.MessageCount)
		if _, ok := owners[m.UserID]; !ok {
			var e string
			// users is owned by platform; read-only lookup, tolerate absence.
			_ = s.d.Store.R.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, m.UserID).Scan(&e)
			owners[m.UserID] = e
		}
		h.OwnerEmail = owners[m.UserID]
		if t, err := store.ParseTime(m.LastSyncAt); err == nil && !t.IsZero() {
			lag := int64(now.Sub(t) / time.Second)
			h.LagSeconds = &lag
		}
		out = append(out, h)
	}
	return httpx.OK(w, map[string]any{"mailboxes": out})
}

// ─── account deletion ───

// deleteUser stops the user's workers and removes all of their mail data and blobs.
func (s *Service) deleteUser(ctx context.Context, userID string) error {
	ms, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		s.stopWorker(m.ID)
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		stmts := []string{
			`DELETE FROM mail_fts WHERE rowid IN (SELECT n FROM mail_messages WHERE user_id = ?)`,
			`DELETE FROM mail_message_folders WHERE message_id IN (SELECT id FROM mail_messages WHERE user_id = ?)`,
			`DELETE FROM mail_message_tags WHERE message_id IN (SELECT id FROM mail_messages WHERE user_id = ?)`,
			`DELETE FROM mail_tag_remotes WHERE tag_id IN (SELECT id FROM mail_tags WHERE user_id = ?)`,
			`DELETE FROM mail_unsettled WHERE mailbox_id IN (SELECT id FROM mail_mailboxes WHERE user_id = ?)`,
			`DELETE FROM mail_contact_emails WHERE user_id = ?`,
		}
		for _, t := range []string{"mail_attachments", "mail_messages", "mail_threads", "mail_thread_keys", "mail_folders",
			"mail_contacts", "mail_identities", "mail_signature_library", "mail_spaces", "mail_tags", "mail_splits", "mail_ops", "mail_commands", "mail_undo", "mail_moves",
			"mail_pending_followups", "mail_oauth_flows", "mail_sent_log", "mail_mailboxes", "mail_marks", "mail_senders",
			"mail_folder_prefs", "mail_known_ids", "mail_unsubscribes", "mail_pgp_keys",
			"mail_out_of_office", "mail_out_of_office_replied",
			"mail_read_receipts", "mail_reactions", "mail_nudge_dismissals",
			"mail_provider_contacts", "mail_provider_contact_emails", "mail_outlook_reactions"} {
			stmts = append(stmts, `DELETE FROM `+t+` WHERE user_id = ?`)
		}
		for _, q := range stmts {
			if _, err := tx.Exec(q, userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(s.userBlobDir(userID))
}

// RuleMessages implements mailapi.Core: the rows with their stored headers,
// memberships and attachments, in a few queries for the whole batch.
func (s *Service) RuleMessages(ctx context.Context, userID string, messageIDs []string) ([]mailapi.RuleMessage, error) {
	var rows []*msgRow
	for _, ch := range chunks(uniq(messageIDs), 400) {
		ms, err := s.loadMessages(ctx, s.d.Store.R, `m.id IN (`+placeholders(len(ch))+`) AND +m.user_id = ?`, append(anyArgs(ch), userID)...)
		if err != nil {
			return nil, err
		}
		rows = append(rows, ms...)
	}
	if len(rows) == 0 {
		return []mailapi.RuleMessage{}, nil
	}
	ids := make([]string, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
	}
	atts, err := s.loadAttachments(ctx, s.d.Store.R, ids)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.RuleMessage, 0, len(rows))
	for _, m := range rows {
		out = append(out, mailapi.RuleMessage{
			Message: m.api(atts[m.ID]), ReceivedAt: m.ReceivedAt, Headers: m.Headers, HasAttachments: m.HasAttachments,
			InInbox: m.InInbox, InSpam: m.InSpam, InTrash: m.InTrash, Outgoing: m.Outgoing,
		})
	}
	return out, nil
}

// RecentMessageIDs implements mailapi.Core.
func (s *Service) RecentMessageIDs(ctx context.Context, userID string, mailboxIDs []string, limit int) ([]string, error) {
	if limit <= 0 {
		return []string{}, nil
	}
	where := `m.user_id = ? AND m.draft = 0 AND m.outgoing = 0 AND m.in_trash = 0 AND m.in_spam = 0 AND m.deleting = 0`
	args := []any{userID}
	if len(mailboxIDs) > 0 {
		where += ` AND m.mailbox_id IN (` + placeholders(len(mailboxIDs)) + `)`
		args = append(args, anyArgs(mailboxIDs)...)
	}
	return queryStrings(ctx, s.d.Store.R, `SELECT m.id FROM mail_messages m WHERE `+where+` ORDER BY m.received_at DESC, m.n DESC LIMIT ?`,
		append(args, limit)...)
}
