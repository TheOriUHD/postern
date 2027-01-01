package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	netmail "net/mail"
	"slices"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Reindex: a low-priority background pass over stored mail after an upgrade
// that reads or indexes it better (attachment contents, charsets, words in
// Chinese, Japanese and Korean). It goes through each mailbox once, oldest
// first, is resumable (mail_reindex keeps the position) and runs again when a
// migration empties that table.

const (
	reindexBatch = 40
	reindexPause = 250 * time.Millisecond
	reindexStart = 90 * time.Second
)

func (s *Service) reindexLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(reindexStart):
	}
	for ctx.Err() == nil {
		more, err := s.reindexStep(ctx)
		wait := reindexPause
		if err != nil {
			s.log.Warn("search reindex", "err", err)
			wait = time.Minute
		} else if !more {
			wait = 30 * time.Minute // a mailbox added later gets its pass
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// reindexStep handles one batch of the first unfinished mailbox. It reports
// whether there is more to do.
func (s *Service) reindexStep(ctx context.Context) (bool, error) {
	var userID, mbxID string
	var last int64
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT b.user_id, b.id, COALESCE(r.last_n, 0) FROM mail_mailboxes b
		LEFT JOIN mail_reindex r ON r.user_id = b.user_id AND r.mailbox_id = b.id
		WHERE COALESCE(r.done, 0) = 0 ORDER BY b.user_id, b.id LIMIT 1`).Scan(&userID, &mbxID, &last)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, n FROM mail_messages WHERE user_id = ? AND mailbox_id = ? AND n > ?
		AND deleting = 0 ORDER BY n LIMIT ?`, userID, mbxID, last, reindexBatch)
	if err != nil {
		return false, err
	}
	type item struct {
		id string
		n  int64
	}
	var batch []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.n); err != nil {
			rows.Close()
			return false, err
		}
		batch = append(batch, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, it := range batch {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		s.reindexMessage(ctx, userID, it.id)
		last = it.n
	}
	done := len(batch) < reindexBatch
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_reindex(user_id, mailbox_id, last_n, done) VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id, mailbox_id) DO UPDATE SET last_n = excluded.last_n, done = excluded.done`,
			userID, mbxID, last, b2i(done))
		return err
	})
	return true, err
}

// reindexMessage brings one message up to date: stored mail is read again
// with today's parser (charsets, attachments, warnings) and put into the
// full-text index again. Failures leave the message as it was.
func (s *Service) reindexMessage(ctx context.Context, userID, msgID string) {
	if err := s.rereadMessage(ctx, userID, msgID); err != nil {
		s.log.Warn("search reindex: message", "msg", msgID, "err", err)
	}
}

func (s *Service) rereadMessage(ctx context.Context, userID, msgID string) error {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return err
	}
	var parsed *mailmime.Parsed
	var raw []byte
	if m.BodyState == "available" {
		if raw, err = s.readBlob(ctx, userID, msgID, "eml"); err == nil {
			parsed, _ = mailmime.Parse(raw)
		}
	}
	if err := s.repairHeaders(ctx, m, parsed); err != nil {
		return err
	}
	var content storedContent
	if parsed != nil {
		b, err := s.readBlob(ctx, userID, msgID, "json")
		if err != nil || json.Unmarshal(b, &content) != nil {
			parsed = nil
		}
	}
	if parsed == nil {
		// Not downloaded: the index has what the list shows.
		return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.indexMessage(tx, m, "", "") })
	}
	text := parsed.Text
	if text == "" && parsed.HTML != "" {
		text = mailmime.HTMLToText(parsed.HTML)
	}
	// The files as stored, and those still at the provider.
	stored := map[string]bool{}
	var omitted []provider.OmittedPart
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT part, filename, content_type, size, inline, section FROM mail_attachments
		WHERE message_id = ?`, msgID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var part int
		var name, ct string
		var size int64
		var inline bool
		var section sql.NullString
		if err := rows.Scan(&part, &name, &ct, &size, &inline, &section); err != nil {
			rows.Close()
			return err
		}
		stored[attKey(part, name, ct, inline)] = true
		if section.Valid {
			omitted = append(omitted, provider.OmittedPart{Index: part, Section: section.String, Size: size})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := map[string]bool{}
	for _, a := range parsed.Attachments {
		now[attKey(a.Index, a.Filename, a.ContentType, a.Inline)] = true
	}
	_, disguised := disguisedFile(parsed.Attachments)
	warned := slices.ContainsFunc(m.Warnings, func(w mailapi.SecurityWarning) bool { return w.Kind == phish.KindDisguisedFile })
	textChanged := content.Text != text || content.HTML != parsed.HTML
	// A signed message once counted its signature as a file.
	paperclip := parsed.Signed && m.HasAttachments && !slices.ContainsFunc(parsed.Attachments, func(a mailmime.Part) bool { return !a.Inline && !a.Calendar })
	if textChanged || content.Encrypted != parsed.Encrypted || !maps.Equal(stored, now) || disguised && !warned && !m.Outgoing || paperclip {
		if textChanged {
			// The preview was made from the old reading.
			if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
				_, err := tx.Exec(`UPDATE mail_messages SET snippet = '' WHERE id = ? AND user_id = ?`, msgID, userID)
				return err
			}); err != nil {
				return err
			}
		}
		return s.storeBodyParts(ctx, userID, msgID, raw, bodyBackground, omitted)
	}
	attText := attachmentText(raw, parsed.Attachments, omitted)
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.indexMessage(tx, m, text, attText) })
}

// repairHeaders fixes a subject or sender stored before raw 8-bit headers
// were read: broken characters, or a sender the server's envelope lost.
func (s *Service) repairHeaders(ctx context.Context, m *msgRow, parsed *mailmime.Parsed) error {
	subject, name, email := mailmime.FixText(m.Subject), mailmime.FixText(m.FromName), m.FromEmail
	if parsed != nil {
		if strings.ContainsRune(subject, '\uFFFD') {
			if v := parsed.Headers.Get("Subject"); v != "" {
				subject = v
			}
		}
		if email == "" || strings.ContainsRune(name, '\uFFFD') {
			if a, err := netmail.ParseAddressList(parsed.Headers.Get("From")); err == nil && len(a) > 0 {
				name, email = a[0].Name, strings.ToLower(a[0].Address)
			}
		}
	}
	if subject == m.Subject && name == m.FromName && email == m.FromEmail {
		return nil
	}
	m.Subject, m.FromName, m.FromEmail = subject, name, email
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_messages SET subject = ?, from_name = ?, from_email = ? WHERE id = ? AND user_id = ?`,
			subject, name, email, m.ID, m.UserID); err != nil {
			return err
		}
		res, err := s.recomputeThreads(ctx, tx, m.UserID, []string{m.ThreadID}, s.prefs(ctx, m.UserID).Screener)
		if err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, m.UserID, res, []string{m.ID})
	})
}
