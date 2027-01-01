package mail

import (
	"bytes"
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Moving mail into another mailbox, the way Apple Mail and Thunderbird do it:
// the message is downloaded, stored in the target folder (provider.Importer:
// IMAP APPEND, Gmail import, Graph MIME create, JMAP Email/import) with its
// read, flagged and answered state, and only then is the original moved to its
// own mailbox's trash.
//
// Each message is a row in mail_moves, so the move survives a restart and is
// retried like any queued operation. A copy whose answer was lost is looked
// for in the target before it is made again. What can't be moved stays where
// it is, and the person is told once, when the rest of the command is done.

const movesEvery = 30 * time.Second

type moveJob struct {
	id                           int64
	userID, mailboxID, commandID string
	messageID, folderID          string
	copied                       bool
	startedAt                    string
	attempts, refusals           int
	refusedAt, createdAt         time.Time
}

// queueMoves records the messages to be moved into folderID of another mailbox.
func (s *Service) queueMoves(tx *store.Tx, userID, commandID, folderID string, msgs []*msgRow) error {
	now := store.FormatTime(s.nowUTC())
	for _, m := range msgs {
		if _, err := tx.Exec(`INSERT INTO mail_moves(user_id, mailbox_id, command_id, message_id, thread_id, folder_id, next_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, message_id) DO UPDATE SET folder_id = excluded.folder_id,
			command_id = excluded.command_id, failed = 0, copied = CASE WHEN mail_moves.folder_id = excluded.folder_id THEN mail_moves.copied ELSE 0 END,
			started_at = CASE WHEN mail_moves.folder_id = excluded.folder_id THEN mail_moves.started_at ELSE '' END,
			attempts = 0, refusals = 0, refused_at = '', next_at = excluded.next_at, created_at = excluded.created_at`,
			userID, m.MailboxID, commandID, m.ID, m.ThreadID, folderID, now, now); err != nil {
			return err
		}
	}
	tx.OnCommit(func() {
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			s.runMoves(s.background(context.Background()))
		}()
	})
	return nil
}

func (s *Service) movesLoop(ctx context.Context) {
	for {
		s.runMoves(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(movesEvery):
		}
	}
}

// runMoves does every move that is due, then reports the commands that are
// finished but for what failed.
func (s *Service) runMoves(ctx context.Context) {
	s.movesMu.Lock()
	defer s.movesMu.Unlock()
	if s.hostedReadOnly() {
		return
	}
	var after int64
	for ctx.Err() == nil {
		jobs, err := s.dueMoves(ctx, after)
		if err != nil {
			s.log.Warn("mail: queued moves", "err", err)
			return
		}
		if len(jobs) == 0 {
			break
		}
		for _, j := range jobs {
			after = j.id
			if ctx.Err() != nil || s.locked(ctx, j.userID) {
				continue
			}
			if err := s.runMove(ctx, j); err != nil && ctx.Err() == nil {
				s.log.Warn("mail: move to another mailbox", "msg", j.messageID, "err", err)
				if err := s.moveFailed(ctx, j, err); err != nil {
					s.log.Warn("mail: queued moves", "err", err)
				}
			}
		}
	}
	if ctx.Err() == nil {
		if err := s.reportFailedMoves(ctx); err != nil {
			s.log.Warn("mail: report failed moves", "err", err)
		}
	}
}

func (s *Service) dueMoves(ctx context.Context, after int64) ([]*moveJob, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, user_id, mailbox_id, command_id, message_id, folder_id, copied, started_at,
		attempts, refusals, refused_at, created_at FROM mail_moves WHERE id > ? AND failed = 0 AND next_at <= ? ORDER BY id LIMIT 100`,
		after, store.FormatTime(s.nowUTC()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*moveJob
	for rows.Next() {
		var j moveJob
		var refused, created string
		if err := rows.Scan(&j.id, &j.userID, &j.mailboxID, &j.commandID, &j.messageID, &j.folderID, &j.copied, &j.startedAt,
			&j.attempts, &j.refusals, &refused, &created); err != nil {
			return nil, err
		}
		j.refusedAt, _ = store.ParseTime(refused)
		j.createdAt, _ = store.ParseTime(created)
		out = append(out, &j)
	}
	return out, rows.Err()
}

func (s *Service) updateMove(ctx context.Context, q string, args ...any) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
}

func (s *Service) dropMove(ctx context.Context, j *moveJob) error {
	return s.updateMove(ctx, `DELETE FROM mail_moves WHERE id = ?`, j.id)
}

// runMove carries one message over. An error leaves the original where it is.
func (s *Service) runMove(ctx context.Context, j *moveJob) error {
	m, err := s.loadMessage(ctx, s.d.Store.R, j.userID, j.messageID)
	if errors.Is(err, mailapi.ErrNotFound) || err == nil && m.Deleting {
		return s.dropMove(ctx, j) // deleted meanwhile
	}
	if err != nil {
		return err
	}
	f, err := s.loadFolder(ctx, s.d.Store.R, j.userID, j.folderID)
	if err != nil {
		return &provider.PermanentError{Err: errors.New("the target folder no longer exists")}
	}
	if m.MailboxID == f.MailboxID {
		return s.dropMove(ctx, j)
	}
	if !j.copied {
		if err := s.copyAcross(ctx, j, m, f); err != nil {
			return err
		}
		if err := s.updateMove(ctx, `UPDATE mail_moves SET copied = 1 WHERE id = ?`, j.id); err != nil {
			return err
		}
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		m, err := s.loadMessage(ctx, tx, j.userID, j.messageID)
		if err == nil && !m.InTrash {
			if err := s.applyToMessages(ctx, tx, j.userID, "", []*msgRow{m}, provider.OpTrash, opParams{}); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`DELETE FROM mail_moves WHERE id = ?`, j.id)
		return err
	})
}

// copyAcross stores a copy of m in folder f, once.
func (s *Service) copyAcross(ctx context.Context, j *moveJob, m *msgRow, f *folderRow) error {
	raw, err := s.MessageSource(ctx, j.userID, m.ID)
	if err != nil {
		return err
	}
	if j.startedAt != "" {
		// An earlier attempt may have stored it and lost the answer.
		there, err := s.copyArrived(ctx, j.userID, m, f, raw)
		if err != nil || there {
			return err
		}
	}
	if err := s.updateMove(ctx, `UPDATE mail_moves SET started_at = ? WHERE id = ?`, store.FormatTime(s.nowUTC()), j.id); err != nil {
		return err
	}
	err = s.ImportMessage(ctx, j.userID, f.MailboxID, f.ID, raw, mailapi.ImportOptions{Seen: m.Seen, Flagged: m.Flagged,
		Answered: m.Answered, Received: parseTimeOr(m.ReceivedAt)})
	if err != nil && (provider.IsPermanent(err) || provider.IsRefused(err) || provider.IsAuthError(err)) {
		// The server said no: nothing is there to look for.
		if uerr := s.updateMove(ctx, `UPDATE mail_moves SET started_at = '' WHERE id = ?`, j.id); uerr != nil {
			return uerr
		}
	}
	return err
}

var errCantConfirm = errors.New("it can't be checked whether the message already arrived")

// copyArrived asks the target's provider for m in folder f.
func (s *Service) copyArrived(ctx context.Context, userID string, m *msgRow, f *folderRow, raw []byte) (bool, error) {
	if m.MessageIDHeader == "" {
		return false, &provider.PermanentError{Err: errCantConfirm}
	}
	w, err := s.workerFor(ctx, userID, f.MailboxID)
	if err != nil {
		return false, err
	}
	want := copyHeaders(raw)
	found := false
	err = w.do(ctx, func(a provider.Adapter, _ provider.Caps) error {
		var refs []provider.MessageRef
		switch finder := a.(type) {
		case provider.MessageFinder:
			r, err := finder.FindInFolder(ctx, f.RemoteID, m.MessageIDHeader)
			if err != nil {
				return err
			}
			refs = r
		case provider.SentFinder:
			matches, err := finder.FindSent(ctx, f.RemoteID, m.MessageIDHeader)
			if err != nil {
				return err
			}
			for _, x := range matches {
				refs = append(refs, x.Ref)
			}
		default:
			return &provider.PermanentError{Err: errCantConfirm}
		}
		// The Message-ID alone isn't proof (copies.go).
		for _, ref := range refs {
			got, err := a.FetchRaw(ctx, ref)
			if err != nil {
				return err
			}
			if copyHeaders(got) == want {
				found = true
				return nil
			}
		}
		return nil
	})
	return found, err
}

// copyHeaders is what of a raw message says which mail it is.
func copyHeaders(raw []byte) string {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return string(raw)
	}
	var b strings.Builder
	for _, k := range []string{"Message-Id", "Date", "From", "Subject"} {
		b.WriteString(strings.TrimSpace(m.Header.Get(k)))
		b.WriteByte('\n')
	}
	return b.String()
}

// moveFailed schedules the next try, or gives the move up.
func (s *Service) moveFailed(ctx context.Context, j *moveJob, cause error) error {
	now := s.nowUTC()
	refusals, since := j.refusals, j.refusedAt
	delay := opBackoff(j.attempts)
	giveUp := provider.IsPermanent(cause) || errors.Is(cause, provider.ErrNotSupported) || now.Sub(j.createdAt) >= maxOpAge
	switch {
	case provider.IsRefused(cause):
		if since.IsZero() {
			since = now
		}
		giveUp = giveUp || refusals >= len(refusalDelays) && now.Sub(since) >= refusalPatience
		delay = refusalDelays[min(refusals, len(refusalDelays)-1)]
		refusals++
	case provider.IsAuthError(cause):
		delay = 10 * time.Minute
	default:
		if ra, ok := provider.RetryAfter(cause); ok && ra > 0 {
			delay = ra
		}
	}
	refused := ""
	if !since.IsZero() {
		refused = store.FormatTime(since)
	}
	return s.updateMove(ctx, `UPDATE mail_moves SET attempts = attempts + 1, refusals = ?, refused_at = ?, failed = ?, next_at = ?,
		last_error = ? WHERE id = ?`, refusals, refused, b2i(giveUp), store.FormatTime(now.Add(delay)), truncate(cause.Error(), 500), j.id)
}

// reportFailedMoves tells, once per command and when nothing of it is still
// being tried, how many conversations stayed behind.
func (s *Service) reportFailedMoves(ctx context.Context) error {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT user_id, command_id, mailbox_id, folder_id, COUNT(DISTINCT thread_id) FROM mail_moves m
		WHERE failed = 1 AND NOT EXISTS (SELECT 1 FROM mail_moves o WHERE o.user_id = m.user_id AND o.command_id = m.command_id AND o.failed = 0)
		GROUP BY user_id, command_id, mailbox_id, folder_id`)
	if err != nil {
		return err
	}
	type report struct {
		user, command, mailbox, folder string
		n                              int
	}
	var reports []report
	for rows.Next() {
		var r report
		if err := rows.Scan(&r.user, &r.command, &r.mailbox, &r.folder, &r.n); err != nil {
			rows.Close()
			return err
		}
		reports = append(reports, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range reports {
		var from, to string
		if m, err := s.loadMailbox(ctx, s.d.Store.R, r.user, r.mailbox); err == nil {
			from = m.Email
		}
		if f, err := s.loadFolder(ctx, s.d.Store.R, r.user, r.folder); err == nil {
			if m, err := s.loadMailbox(ctx, s.d.Store.R, r.user, f.MailboxID); err == nil {
				to = f.Path + " (" + m.Email + ")"
			}
		}
		if err := s.updateMove(ctx, `DELETE FROM mail_moves WHERE user_id = ? AND command_id = ? AND mailbox_id = ? AND folder_id = ? AND failed = 1`,
			r.user, r.command, r.mailbox, r.folder); err != nil {
			return err
		}
		if from == "" || to == "" {
			continue // a mailbox or the folder is gone with the request
		}
		lang := s.userLang(ctx, r.user)
		text := i18n.T(lang, "1 conversation could not be moved to %s. It is still in %s.", to, from)
		if r.n != 1 {
			text = i18n.T(lang, "%d conversations could not be moved to %s. They are still in %s.", r.n, to, from)
		}
		s.Notify(ctx, core.Notification{ID: ids.New("ntf"), UserID: r.user, Kind: core.NotifySystem, MailboxID: r.mailbox,
			Title: i18n.T(lang, "Couldn't move mail"), Subject: text, At: s.nowUTC()})
	}
	return nil
}
