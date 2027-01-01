package mail

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Contacts are collected automatically: received mail counts towards
// messageCount, mail the user sends marks recipients as known (sentCount).

func (s *Service) ensureContact(ctx context.Context, tx *store.Tx, userID, email, name string) (string, bool, error) {
	email = lower(email)
	var id string
	err := tx.QueryRowContext(ctx, `SELECT contact_id FROM mail_contact_emails WHERE user_id = ? AND email = ?`, userID, email).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if !isNoRows(err) {
		return "", false, err
	}
	id = ids.New(ids.Contact)
	now := store.FormatTime(s.nowUTC())
	if _, err := tx.Exec(`INSERT INTO mail_contacts(id, user_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, userID, strings.TrimSpace(name), now, now); err != nil {
		return "", false, err
	}
	if _, err := tx.Exec(`INSERT INTO mail_contact_emails(user_id, email, contact_id) VALUES (?, ?, ?)`, userID, email, id); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// bumpContactReceived counts a received message. prev is the message count
// before this message; flags combine the contact ("known") and the sender
// decisions.
func (s *Service) bumpContactReceived(ctx context.Context, tx *store.Tx, userID string, from mailapi.Address, at string) (int, contactFlags, error) {
	var f contactFlags
	id, _, err := s.ensureContact(ctx, tx, userID, from.Email, from.Name)
	if err != nil {
		return 0, f, err
	}
	var prev int
	if err := tx.QueryRowContext(ctx, `SELECT message_count, known FROM mail_contacts WHERE id = ?`, id).Scan(&prev, &f.known); err != nil {
		return 0, f, err
	}
	snd, err := s.loadSenders(ctx, tx, userID, []string{from.Email})
	if err != nil {
		return 0, f, err
	}
	f.screening = "none"
	if r := snd[lower(from.Email)]; r != nil {
		f.vip, f.blocked, f.allowImages, f.screening = r.VIP, r.Blocked, r.AllowImages, r.screening()
		f.notSpam = r.NotSpam
	}
	_, err = tx.Exec(`UPDATE mail_contacts SET message_count = message_count + 1,
		last_contacted_at = CASE WHEN last_contacted_at IS NULL OR last_contacted_at < ? THEN ? ELSE last_contacted_at END,
		name = CASE WHEN name = '' THEN ? ELSE name END, updated_at = ? WHERE id = ?`,
		at, at, strings.TrimSpace(from.Name), store.FormatTime(s.nowUTC()), id)
	return prev, f, err
}

// bumpContactsSent marks recipients of mail the user sent as known. Messages
// already reported through OnSent are not counted twice.
func (s *Service) bumpContactsSent(ctx context.Context, tx *store.Tx, userID string, rcpts []mailapi.Address, at, msgID string, my map[string]bool) error {
	count := 1
	if msgID != "" {
		var x int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_sent_log WHERE user_id = ? AND message_id_header = ?`, userID, msgID).Scan(&x)
		if err == nil {
			count = 0
		} else if !isNoRows(err) {
			return err
		}
	}
	seen := map[string]bool{}
	now := store.FormatTime(s.nowUTC())
	for _, a := range rcpts {
		e := lower(a.Email)
		if e == "" || my[e] || seen[e] {
			continue
		}
		seen[e] = true
		id, _, err := s.ensureContact(ctx, tx, userID, e, a.Name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail_contacts SET sent_count = sent_count + ?, known = 1,
			last_contacted_at = CASE WHEN last_contacted_at IS NULL OR last_contacted_at < ? THEN ? ELSE last_contacted_at END,
			name = CASE WHEN name = '' THEN ? ELSE name END, updated_at = ? WHERE id = ?`,
			count, at, at, strings.TrimSpace(a.Name), now, id); err != nil {
			return err
		}
		if !s.client() {
			// Writing to someone answers the Screener for them (the Hub owns senders).
			snd, err := s.loadSenders(ctx, tx, userID, []string{e})
			if err != nil {
				return err
			}
			if r := snd[e]; r != nil && r.screening() == "pending" {
				before := *r
				r.Screening, r.UpdatedAt = "allowed", ""
				if err := s.writeSender(ctx, tx, userID, r); err != nil {
					return err
				}
				if err := s.afterSenderChange(ctx, tx, userID, &before, r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

const contactCols = `c.id, c.name, c.last_contacted_at, c.message_count, c.sent_count`

func (s *Service) scanContacts(ctx context.Context, q querier, userID, query string, args ...any) ([]Contact, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []Contact
	for rows.Next() {
		var c Contact
		var last sql.NullString
		if err := rows.Scan(&c.ID, &c.Name, &last, &c.MessageCount, &c.SentCount); err != nil {
			rows.Close()
			return nil, err
		}
		c.LastContactedAt = strOrEmpty(last)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		emails, err := queryStrings(ctx, q, `SELECT email FROM mail_contact_emails WHERE contact_id = ? ORDER BY email`, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Emails = nonNil(emails)
		// Decisions live with the senders (synced from the Hub).
		snd, err := s.loadSenders(ctx, q, userID, emails)
		if err != nil {
			return nil, err
		}
		out[i].Screening = "none"
		for _, e := range out[i].Emails {
			r := snd[e]
			if r == nil {
				continue
			}
			out[i].VIP = out[i].VIP || r.VIP
			out[i].Blocked = out[i].Blocked || r.Blocked
			out[i].AllowImages = out[i].AllowImages || r.AllowImages
			if out[i].Screening == "none" {
				out[i].Screening = r.screening()
			}
		}
	}
	if err := s.addProviderDetails(ctx, q, userID, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) loadContact(ctx context.Context, q querier, userID, id string) (*Contact, error) {
	cs, err := s.scanContacts(ctx, q, userID, `SELECT `+contactCols+` FROM mail_contacts c WHERE c.id = ? AND c.user_id = ?`, id, userID)
	if err != nil {
		return nil, err
	}
	if len(cs) == 0 {
		return nil, mailapi.ErrNotFound
	}
	return &cs[0], nil
}

// contactForEmail returns the contact with email (creating it).
func (s *Service) contactForEmail(ctx context.Context, tx *store.Tx, userID, email string) (*Contact, error) {
	id, _, err := s.ensureContact(ctx, tx, userID, email, "")
	if err != nil {
		return nil, err
	}
	return s.loadContact(ctx, tx, userID, id)
}

// renameContact sets a contact's display name and emits it.
func (s *Service) renameContact(ctx context.Context, tx *store.Tx, userID, id, name string) (*Contact, error) {
	if _, err := tx.Exec(`UPDATE mail_contacts SET name = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		name, store.FormatTime(s.nowUTC()), id, userID); err != nil {
		return nil, err
	}
	c, err := s.loadContact(ctx, tx, userID, id)
	if err != nil {
		return nil, err
	}
	return c, s.d.Changes.Upsert(tx, userID, entContact, c.ID, c)
}

// touchSenderThreads recomputes (and emits) the recent threads with mail from emails.
func (s *Service) touchSenderThreads(ctx context.Context, tx *store.Tx, userID string, emails []string) error {
	if len(emails) == 0 {
		return nil
	}
	tids, err := queryStrings(ctx, tx, `SELECT DISTINCT m.thread_id FROM mail_messages m WHERE m.user_id = ? AND m.from_email IN (`+
		placeholders(len(emails))+`) ORDER BY m.received_at DESC LIMIT 1000`, append([]any{userID}, anyArgs(emails)...)...)
	if err != nil || len(tids) == 0 {
		return err
	}
	_, err = s.touchThreads(ctx, tx, userID, tids, nil)
	return err
}

// ─── HTTP ───

func (s *Service) hListContacts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := lower(r.URL.Query().Get("q"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	cs, err := s.searchContacts(r.Context(), p.UserID, q, limit)
	if err != nil {
		return err
	}
	if s.client() && q != "" {
		cs = s.mergeHubContacts(r.Context(), p.UserID, q, limit, cs) // address books live on the Hub
	}
	return httpx.OK(w, map[string]any{"contacts": nonNil(cs)})
}

// searchContacts ranks the user's contacts for autocomplete (it runs on
// every keystroke in a recipient field). Matching is a substring of the name
// or of an address; the rank prefers people the user wrote to, then VIPs,
// then frequent senders.
//
// The query reads each of the user's contacts once: the address match and
// the VIP set are plain subqueries SQLite evaluates a single time (not once
// per contact), and only the winners are then loaded in full.
func (s *Service) searchContacts(ctx context.Context, userID, q string, limit int) ([]Contact, error) {
	query := `SELECT ` + contactCols + ` FROM mail_contacts c WHERE c.user_id = ?`
	args := []any{userID}
	if q != "" {
		like := "%" + escapeLike(q) + "%"
		query += ` AND (c.name LIKE ? ESCAPE '\' OR c.id IN (SELECT contact_id FROM mail_contact_emails WHERE user_id = ? AND email LIKE ? ESCAPE '\'))`
		args = append(args, like, userID, like)
	}
	// Address-book entries (provcontacts.go) rank like people you wrote to.
	query += ` ORDER BY ((CASE WHEN c.known = 1 OR c.id IN (
			SELECT ce.contact_id FROM mail_provider_contact_emails pe JOIN mail_contact_emails ce ON ce.user_id = pe.user_id AND ce.email = pe.email
			WHERE pe.user_id = ?) THEN 20 ELSE 0 END) + c.sent_count * 3 + MIN(c.message_count, 50) + 10 * (c.id IN (
			SELECT ce.contact_id FROM mail_senders sn JOIN mail_contact_emails ce ON ce.user_id = sn.user_id AND ce.email = sn.email
			WHERE sn.user_id = ? AND sn.vip = 1))) DESC,
		c.last_contacted_at DESC LIMIT ?`
	args = append(args, userID, userID, limit)
	return s.scanContacts(ctx, s.d.Store.R, userID, query, args...)
}

// recipientMatch is the full-text expression for "sent to one of emails"
// (the recipients column of mail_fts holds names and addresses).
func recipientMatch(emails []string) string {
	var parts []string
	for _, e := range emails {
		if e = strings.TrimSpace(e); e != "" {
			parts = append(parts, `"`+strings.ReplaceAll(e, `"`, `""`)+`"`)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return `recipients : (` + strings.Join(parts, " OR ") + `)`
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (s *Service) hGetContact(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	c, err := s.loadContact(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Contact")
	}
	if s.client() && len(c.Emails) > 0 {
		if hub := s.hubContact(ctx, "/api/v1/contacts/lookup?email="+url.QueryEscape(c.Emails[0])); hub != nil {
			overlayHubContact(c, hub)
		}
	}
	card, err := s.personCard(ctx, p.UserID, c)
	if err != nil {
		return err
	}
	return httpx.OK(w, card)
}

// PersonCard is protocol PersonCard.
type PersonCard struct {
	Contact       *Contact                `json:"contact"`
	RecentThreads []mailapi.ThreadSummary `json:"recentThreads"`
	RecentFiles   []PersonFile            `json:"recentFiles"`
}

// PersonFile is protocol PersonCard.recentFiles[].
type PersonFile struct {
	Attachment mailapi.Attachment `json:"attachment"`
	MessageID  string             `json:"messageId"`
	ThreadID   string             `json:"threadId"`
	Date       string             `json:"date"`
	FromMe     bool               `json:"fromMe"`
}

// personCard adds the recent conversations and files with a contact.
func (s *Service) personCard(ctx context.Context, userID string, c *Contact) (PersonCard, error) {
	out := PersonCard{Contact: c, RecentThreads: []mailapi.ThreadSummary{}, RecentFiles: []PersonFile{}}
	if len(c.Emails) == 0 {
		return out, nil
	}
	// Mail from the contact comes from the sender index, mail to them from
	// the full-text index: neither reads the mailbox.
	in := placeholders(len(c.Emails))
	args := append([]any{userID}, anyArgs(c.Emails)...)
	args = append(args, recipientMatch(c.Emails), userID, userID)
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+threadCols+` FROM mail_threads t WHERE t.id IN (
			SELECT m.thread_id FROM mail_messages m WHERE m.user_id = ? AND m.from_email IN (`+in+`)
			UNION
			SELECT m.thread_id FROM mail_messages m INDEXED BY mail_messages_search
			WHERE m.n IN (SELECT rowid FROM mail_fts WHERE mail_fts MATCH ?) AND +m.user_id = ?)
		AND +t.user_id = ? AND t.in_all = 1
		ORDER BY t.sort_key DESC LIMIT 10`, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			rows.Close()
			return out, err
		}
		out.RecentThreads = append(out.RecentThreads, t.ThreadSummary)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	// Files they sent, and files you sent them (newest first, no inline images).
	args = append([]any{userID}, anyArgs(c.Emails)...)
	args = append(args, recipientMatch(c.Emails))
	frows, err := s.d.Store.R.QueryContext(ctx, `SELECT a.id, a.filename, a.content_type, a.size, a.content_id, m.id, m.thread_id,
			COALESCE(NULLIF(m.date, ''), m.received_at), m.outgoing
		FROM mail_messages m JOIN mail_attachments a ON a.message_id = m.id
		WHERE m.user_id = ? AND a.inline = 0 AND `+notInvite+` AND m.in_trash = 0 AND m.in_spam = 0 AND m.draft = 0 AND (m.from_email IN (`+in+`)
			OR m.outgoing = 1 AND m.n IN (SELECT rowid FROM mail_fts WHERE mail_fts MATCH ?))
		ORDER BY m.received_at DESC, a.part LIMIT 40`, args...)
	if err != nil {
		return out, err
	}
	defer frows.Close()
	seen := map[string]bool{}
	for frows.Next() && len(out.RecentFiles) < 12 {
		var f PersonFile
		if err := frows.Scan(&f.Attachment.ID, &f.Attachment.Filename, &f.Attachment.ContentType, &f.Attachment.Size,
			&f.Attachment.ContentID, &f.MessageID, &f.ThreadID, &f.Date, &f.FromMe); err != nil {
			return out, err
		}
		// The same file in copies of one message (several mailboxes) once.
		key := f.ThreadID + "\x00" + f.Attachment.Filename + "\x00" + strconv.FormatInt(f.Attachment.Size, 10)
		if seen[key] {
			continue
		}
		seen[key] = true
		out.RecentFiles = append(out.RecentFiles, f)
	}
	return out, frows.Err()
}

func (s *Service) hPatchContact(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req struct {
		Name        *string `json:"name"`
		VIP         *bool   `json:"vip"`
		Blocked     *bool   `json:"blocked"`
		AllowImages *bool   `json:"allowImages"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := s.loadContact(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Contact")
	}
	// Flags are sender decisions (Hub-owned): one update per address.
	var ups []mailapi.SenderUpdate
	if req.VIP != nil || req.Blocked != nil || req.AllowImages != nil {
		for _, e := range c.Emails {
			ups = append(ups, mailapi.SenderUpdate{Email: e, VIP: req.VIP, Blocked: req.Blocked, AllowImages: req.AllowImages})
		}
	}
	var mirrored []mailapi.Sender
	var queued []mailapi.SenderUpdate // Hub away: applied locally, replayed by the engine
	if s.client() && len(ups) > 0 {
		for _, u := range ups {
			snd, err := s.opts.Control.PutSender(ctx, u)
			if errors.Is(err, mailapi.ErrQueued) {
				queued = append(queued, u)
				continue
			}
			if err != nil {
				return hubError(err)
			}
			mirrored = append(mirrored, snd)
		}
	}
	var out *Contact
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if req.Name != nil {
			if _, err := s.renameContact(ctx, tx, p.UserID, c.ID, strings.TrimSpace(*req.Name)); err != nil {
				return err
			}
		}
		if s.client() {
			for _, snd := range mirrored {
				if err := s.replaceSender(ctx, tx, p.UserID, snd); err != nil {
					return err
				}
			}
			for _, u := range queued {
				if _, err := s.applySenderUpdate(ctx, tx, p.UserID, u); err != nil {
					return err
				}
			}
		} else {
			for _, u := range ups {
				if _, err := s.applySenderUpdate(ctx, tx, p.UserID, u); err != nil {
					return err
				}
			}
		}
		var err error
		out, err = s.loadContact(ctx, tx, p.UserID, c.ID)
		return err
	})
	if err != nil {
		return notFound(err, "Contact")
	}
	return httpx.OK(w, out)
}
