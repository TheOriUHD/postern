package compose

import (
	"context"
	"errors"
	"time"

	hubcore "postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// A send whose outcome is unknown: the message was handed over and no answer
// came back (connection lost, time-out, server error), or the Hub stopped in
// the middle. submit_started_at stays set on such an item. It is looked for in
// the Sent folder, and only sent again where the provider files sent mail
// itself and, after inDoubtGrace, has no trace of it. Everything else waits for
// the person: asking is better than sending twice.

const (
	inDoubtText = "Your mail provider didn't confirm this message. Postern checks your Sent folder before anything is sent again."
	// maybeSentText must not point to the Sent folder: where the server doesn't
	// file sent mail itself, the copy is missing there exactly in this case.
	maybeSentText = "The connection was lost while this message was being sent, so it may already have been delivered. Check with a recipient before you send it again."

	copyMissingTitle = "Sent, but not saved in Sent"
	copyMissingText  = "Your message was delivered. Your mail server didn't accept the copy for the Sent folder."
)

var (
	// inDoubtChecks: when the Sent folder is asked, counted from the send.
	inDoubtChecks = []time.Duration{20 * time.Second, time.Minute, 3 * time.Minute, inDoubtGrace}
	// inDoubtRecheck: how often it is asked while the lookup itself fails, up
	// to inDoubtMax.
	inDoubtRecheck = 5 * time.Minute
	// sentCopyRetries: when a Sent copy the server refused is stored again.
	sentCopyRetries = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute}
)

const (
	// inDoubtGrace is longer than a send can take plus the time a provider
	// needs to file the copy.
	inDoubtGrace = 10 * time.Minute
	inDoubtMax   = 6 * time.Hour
)

// waitInDoubt plans the first check, or gives up where a check proves nothing.
func (s *Service) waitInDoubt(ctx context.Context, item *outboxRow, noProof bool) {
	if noProof {
		s.failMaybeSent(ctx, item)
		return
	}
	started, _ := store.ParseTime(item.SubmitStartedAt)
	s.recheckInDoubt(ctx, item, started.Add(inDoubtChecks[0]))
}

// resolveInDoubt decides about an item whose earlier send was never confirmed.
// True: it did not go out and may be sent now.
func (s *Service) resolveInDoubt(ctx context.Context, item *outboxRow) bool {
	now := s.clock.Now()
	started, err := store.ParseTime(item.SubmitStartedAt)
	if err != nil {
		started = now
	}
	copies, proof, err := s.findSent(ctx, item)
	pending := false
	for _, c := range copies {
		if c.Pending {
			pending = true
			continue
		}
		s.log.Info("an unconfirmed send went out", "id", item.ID)
		job, jerr := s.prepareSend(ctx, item)
		if jerr != nil {
			s.finishAlreadySent(ctx, item)
			return false
		}
		ref := c.Ref
		s.finishSuccess(ctx, item, job, provider.SendResult{Ref: &ref})
		return false
	}
	switch {
	case errors.Is(err, provider.ErrNotSupported):
		s.failMaybeSent(ctx, item)
	case err != nil && now.Before(started.Add(inDoubtMax)):
		s.log.Warn("the Sent folder could not be checked", "id", item.ID, "err", err)
		s.recheckInDoubt(ctx, item, now.Add(inDoubtRecheck))
	case err != nil, !proof:
		s.failMaybeSent(ctx, item)
	default:
		for _, d := range inDoubtChecks {
			if at := started.Add(d); at.After(now) {
				s.recheckInDoubt(ctx, item, at)
				return false
			}
		}
		if pending {
			s.failMaybeSent(ctx, item)
			return false
		}
		s.log.Info("an unconfirmed send did not go out, sending again", "id", item.ID)
		return true
	}
	return false
}

// findSent asks the provider for copies of the item in the Sent folder. proof:
// the provider files sent mail itself, so that no copy means not sent.
func (s *Service) findSent(ctx context.Context, item *outboxRow) (copies []provider.SentMatch, proof bool, err error) {
	folder := ""
	if _, remote, ferr := s.core.FolderByRole(ctx, item.UserID, item.MailboxID, provider.RoleSent); ferr == nil {
		folder = remote
	}
	fctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	err = s.core.WithAdapter(fctx, item.UserID, item.MailboxID, func(a provider.Adapter, caps provider.Caps) error {
		proof = caps.ServerSavesSent
		f, ok := a.(provider.SentFinder)
		if !ok {
			return provider.ErrNotSupported
		}
		var err error
		copies, err = f.FindSent(fctx, folder, item.MessageIDHeader)
		return err
	})
	return copies, proof, err
}

// recheckInDoubt lets the item wait until at. The check is no send attempt.
func (s *Service) recheckInDoubt(ctx context.Context, item *outboxRow, at time.Time) {
	msg := i18n.Translate(s.userLang(ctx, item.UserID), inDoubtText)
	now := s.clock.Now()
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		item.Status, item.SendAt, item.Error, item.IsUndoWindow = statusScheduled, store.FormatTime(at), msg, false
		if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'scheduled', send_at = ?, is_undo_window = 0, error = ?,
			attempts = MAX(attempts - 1, 0), updated_at = ? WHERE id = ? AND status = 'sending'`,
			item.SendAt, msg, store.FormatTime(now), item.ID); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, item.UserID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		s.log.Error("record an unconfirmed send", "id", item.ID, "err", err)
		return
	}
	s.sched.add(schedEntry{at: at, id: item.ID, userID: item.UserID})
}

// failMaybeSent hands the decision to the person. submit_started_at stays set
// (OutboxItem.maybeSent); only their own "send again" clears it.
func (s *Service) failMaybeSent(ctx context.Context, item *outboxRow) {
	msg := i18n.Translate(s.userLang(ctx, item.UserID), maybeSentText)
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		item.Status, item.Error, item.IsUndoWindow = statusFailed, msg, false
		if _, err := tx.Exec(`UPDATE compose_outbox SET status = 'failed', is_undo_window = 0, error = ?, updated_at = ?
			WHERE id = ? AND status = 'sending'`, msg, store.FormatTime(s.clock.Now()), item.ID); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, item.UserID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		s.log.Error("record an unconfirmed send", "id", item.ID, "err", err)
		return
	}
	s.notifyFailure(ctx, item, msg)
}

// saveSentCopy stores the sender's copy the server refused at first, or for
// which there was no Sent folder. The message itself is out and stays out.
func (s *Service) saveSentCopy(ctx context.Context, item *outboxRow, job *sendJob) {
	s.copies.Add(1)
	go func() {
		defer s.copies.Done()
		for _, d := range sentCopyRetries {
			select {
			case <-s.clock.Until(s.clock.Now().Add(d)):
			case <-s.stop:
				return
			}
			err := s.storeSentCopy(ctx, item, job)
			if err == nil {
				return
			}
			s.log.Warn("the Sent copy could not be stored", "id", item.ID, "err", err)
		}
		s.core.Notify(ctx, hubcore.Notification{
			ID:        ids.New("ntf"),
			UserID:    item.UserID,
			Kind:      hubcore.NotifySystem,
			MailboxID: item.MailboxID,
			Title:     copyMissingTitle,
			Subject:   item.Subject,
			Snippet:   i18n.Translate(s.userLang(ctx, item.UserID), copyMissingText),
			At:        s.clock.Now(),
		})
	}()
}

func (s *Service) storeSentCopy(ctx context.Context, item *outboxRow, job *sendJob) error {
	cctx, cancel := context.WithTimeout(ctx, s.sendTimeout)
	defer cancel()
	folder := job.sentFolderRemoteID
	if _, remote, err := s.core.FolderByRole(cctx, item.UserID, job.mailboxID, provider.RoleSent); err == nil {
		folder = remote // created or found meanwhile
	} else if !errors.Is(err, mailapi.ErrNotFound) {
		return err
	}
	return s.core.WithAdapter(cctx, item.UserID, job.mailboxID, func(a provider.Adapter, _ provider.Caps) error {
		imp, ok := a.(provider.Importer)
		if !ok {
			return provider.ErrNotSupported
		}
		if folder == "" {
			f, err := a.CreateFolder(cctx, "Sent", "")
			if err != nil {
				return err
			}
			folder = f.RemoteID
		}
		// The first try may have been stored without an answer.
		if f, ok := a.(provider.SentFinder); ok {
			if have, err := f.FindSent(cctx, folder, item.MessageIDHeader); err == nil && len(have) > 0 {
				return nil
			}
		}
		_, err := imp.Import(cctx, folder, provider.WithBcc(job.out.Raw, job.out.Recipients), provider.ImportOptions{Seen: true})
		return err
	})
}
