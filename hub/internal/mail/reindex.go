package mail

import (
	"context"
	"encoding/json"
	"time"

	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/store"
)

// Attachment-text reindex: mail whose body was stored before attachment
// contents were searchable (attext) has no attachment text in the
// full-text index. A low-priority background pass reads the stored raw
// messages once per mailbox, oldest first, and adds the text. It is
// resumable (mail_reindex keeps the position) and runs once per mailbox.

const (
	reindexBatch = 20
	reindexPause = 400 * time.Millisecond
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
		AND body_state = 'available' AND has_attachments = 1 AND deleting = 0 ORDER BY n LIMIT ?`, userID, mbxID, last, reindexBatch)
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

// reindexMessage adds the text inside a stored message's files to its
// full-text row. Failures leave the message as it was.
func (s *Service) reindexMessage(ctx context.Context, userID, msgID string) {
	raw, err := s.readBlob(ctx, userID, msgID, "eml")
	if err != nil {
		return
	}
	parsed, err := mailmime.Parse(raw)
	if err != nil {
		return
	}
	attText := attachmentText(raw, parsed.Attachments, nil)
	if attText == "" {
		return
	}
	text := parsed.Text
	if text == "" && parsed.HTML != "" {
		text = mailmime.HTMLToText(parsed.HTML)
	}
	if b, err := s.readBlob(ctx, userID, msgID, "json"); err == nil {
		var c storedContent
		if json.Unmarshal(b, &c) == nil && c.Text != "" {
			text = c.Text
		}
	}
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.indexMessage(tx, m, text, attText) })
	if err != nil {
		s.log.Warn("search reindex: message", "msg", msgID, "err", err)
	}
}
