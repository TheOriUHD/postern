package mail

import (
	"context"
	"errors"
	"fmt"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
)

// Rule mail (docs/dev/rules/PHASE-B.md): what automation needs from
// mail-core to keep, remove, copy and restore messages for rule steps.

var _ mailapi.RuleMail = (*Service)(nil)

// MessageSource implements mailapi.RuleMail. It reads the stored source
// when it is complete and otherwise downloads the whole message on the
// mailbox's second connection (never behind a sync step).
func (s *Service) MessageSource(ctx context.Context, userID, messageID string) ([]byte, error) {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, messageID)
	if err != nil {
		return nil, err
	}
	w := s.getWorker(m.MailboxID, m.UserID)
	if m.BodyState == "available" && !s.hasOmittedParts(ctx, m.ID) {
		if raw, err := s.readBlob(ctx, userID, m.ID, "eml"); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if m.Stale {
		return nil, errors.New("the message is being re-synced; try again shortly")
	}
	return w.fetchRaw(ctx, m.ref(), true)
}

// RemoveMessages implements mailapi.RuleMail.
func (s *Service) RemoveMessages(ctx context.Context, userID, commandID string, messageIDs []string, then func(tx *store.Tx) error) error {
	if commandID == "" {
		return errors.New("RemoveMessages: command id is required")
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if priorResult(ctx, tx, userID, commandID) != nil {
			// Already queued (a retry after the caller's own step failed).
			if then != nil {
				return then(tx)
			}
			return nil
		}
		msgs, err := s.loadMessagesByIDs(ctx, tx, userID, messageIDs)
		if err != nil {
			return err
		}
		// Only these messages: deduplicated copies in other folders or
		// mailboxes are separate originals and stay.
		if err := s.applyToMessages(ctx, tx, userID, commandID, msgs, provider.OpDelete, opParams{}); err != nil {
			return err
		}
		if err := saveResult(tx, userID, cmdResult(commandID, nil, nil)); err != nil {
			return err
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

// ImportMessage implements mailapi.RuleMail.
func (s *Service) ImportMessage(ctx context.Context, userID, mailboxID, folderID string, raw []byte, opt mailapi.ImportOptions) error {
	w, err := s.workerFor(ctx, userID, mailboxID)
	if err != nil {
		return err
	}
	remote := ""
	if folderID != "" {
		if f, err := s.loadFolder(ctx, s.d.Store.R, userID, folderID); err == nil && f.MailboxID == mailboxID && f.Selectable {
			remote = f.RemoteID
		}
	}
	if remote == "" {
		if _, r, err := s.FolderByRole(ctx, userID, mailboxID, provider.RoleInbox); err == nil {
			remote = r
		}
	}
	defer quiet.Begin(quiet.ProviderWrite)()
	err = w.interactive(ctx, true, false, func(a provider.Adapter, _ provider.Caps) error {
		imp, ok := a.(provider.Importer)
		if !ok {
			return &provider.PermanentError{Err: fmt.Errorf("this provider cannot store messages: %w", provider.ErrNotSupported)}
		}
		ictx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		_, err := imp.Import(ictx, remote, raw, provider.ImportOptions{Seen: opt.Seen, Flagged: opt.Flagged, Answered: opt.Answered, Received: opt.Received})
		return err
	})
	if err != nil {
		return err
	}
	w.wake()
	return nil
}

// CopyMessage implements mailapi.RuleMail.
func (s *Service) CopyMessage(ctx context.Context, userID, messageID, folderID string) error {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, messageID)
	if err != nil {
		return err
	}
	f, err := s.loadFolder(ctx, s.d.Store.R, userID, folderID)
	if err != nil || f.MailboxID != m.MailboxID || !f.Selectable {
		return &provider.PermanentError{Err: errors.New("the target folder no longer exists in this mailbox")}
	}
	for _, id := range m.FolderIDs {
		if id == f.ID {
			return nil // already there
		}
	}
	w := s.getWorker(m.MailboxID, m.UserID)
	mbx, err := s.loadMailbox(ctx, s.d.Store.R, userID, m.MailboxID)
	if err != nil {
		return err
	}
	if s.capsOf(ctx, mbx).Labels {
		defer quiet.Begin(quiet.ProviderWrite)()
		err := w.interactive(ctx, true, true, func(a provider.Adapter, _ provider.Caps) error {
			_, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddLabel, Refs: []provider.MessageRef{m.ref()}, TargetFolderRemoteID: f.RemoteID})
			return err
		})
		if err != nil {
			return err
		}
		w.wake()
		return nil
	}
	raw, err := s.MessageSource(ctx, userID, messageID)
	if err != nil {
		return err
	}
	return s.ImportMessage(ctx, userID, m.MailboxID, f.ID, raw, mailapi.ImportOptions{Seen: m.Seen, Flagged: m.Flagged, Answered: m.Answered,
		Received: parseTimeOr(m.ReceivedAt)})
}

func parseTimeOr(s string) time.Time {
	t, _ := store.ParseTime(s)
	return t
}

// MessagesByHeader implements mailapi.RuleMail.
func (s *Service) MessagesByHeader(ctx context.Context, userID, mailboxID, messageIDHeader string) ([]string, error) {
	key := normMsgID(messageIDHeader)
	if key == "" {
		return nil, nil
	}
	return queryStrings(ctx, s.d.Store.R, `SELECT id FROM mail_messages WHERE user_id = ? AND mailbox_id = ? AND mark_key = ? AND deleting = 0`,
		userID, mailboxID, key)
}

// FindSentCopies implements mailapi.RuleMail: it asks the provider, now,
// for the copies of a sent message in the mailbox's Sent folder (live, so
// the answer does not depend on how far the local copy is synced; mailboxes
// in watch mode do not sync their Sent folder at all).
func (s *Service) FindSentCopies(ctx context.Context, userID, mailboxID, messageIDHeader string) (string, []provider.SentMatch, error) {
	w, err := s.workerFor(ctx, userID, mailboxID)
	if err != nil {
		return "", nil, err
	}
	_, sent, err := s.FolderByRole(ctx, userID, mailboxID, provider.RoleSent)
	if err != nil && !errors.Is(err, mailapi.ErrNotFound) {
		return "", nil, err
	}
	var out []provider.SentMatch
	err = w.interactive(ctx, true, true, func(a provider.Adapter, _ provider.Caps) error {
		f, ok := a.(provider.SentFinder)
		if !ok {
			return &provider.PermanentError{Err: fmt.Errorf("this provider cannot look up sent mail: %w", provider.ErrNotSupported)}
		}
		fctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		var err error
		out, err = f.FindSent(fctx, sent, messageIDHeader)
		return err
	})
	return sent, out, err
}

// MailboxHealth implements mailapi.RuleMail: whether the mailbox works now
// (connected and syncing, not waiting for a sign-in or paused) and when it
// last finished a sync step.
func (s *Service) MailboxHealth(ctx context.Context, userID, mailboxID string) (bool, time.Time) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return false, time.Time{}
	}
	last, _ := store.ParseTime(m.LastSyncAt)
	ok := !m.Paused && (m.Status == StatusLive || m.Status == StatusBackfilling)
	return ok, last
}
