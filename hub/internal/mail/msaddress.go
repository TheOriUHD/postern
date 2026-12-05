package mail

import (
	"context"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// fixMicrosoftAddress corrects a Microsoft mailbox whose stored address is
// the account's sign-in name instead of the mailbox's own address (personal
// accounts signed in with e.g. a Gmail address; their mailbox is an
// Outlook.com one). Hubs before 0.5.3 stored the sign-in name. It runs once
// per mailbox per Hub start; the mailbox and the identities with the old
// address are renamed and the change is sent to devices.
func (s *Service) fixMicrosoftAddress(ctx context.Context, w *worker) {
	w.mu.Lock()
	done := w.addressChecked
	w.addressChecked = true
	w.mu.Unlock()
	if done {
		return
	}
	m, err := s.loadMailbox(ctx, s.d.Store.R, "", w.id)
	if err != nil || provider.Kind(m.Provider) != provider.KindMicrosoft {
		return
	}
	creds, err := s.loadCreds(ctx, m.UserID, m.ID)
	if err != nil || creds.OAuth == nil {
		return
	}
	ts, err := s.tokenSource(ctx, m, creds.OAuth)
	if err != nil {
		return
	}
	tok, err := ts.Token()
	if err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if want := providerLabel(provider.KindMicrosoft, m.Email, ""); m.ProviderLabel != want {
		// Hubs before 0.5.4 labelled a Microsoft account by its sign-in domain.
		if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET provider_label = ? WHERE id = ?`, want, m.ID); err != nil {
				return err
			}
			return s.emitMailbox(ctx, tx, m.UserID, m.ID)
		}); err != nil {
			s.log.Warn("relabel Microsoft mailbox", "mailbox", m.ID, "err", err)
		}
	}
	addr, err := microsoft.MailboxAddress(rctx, s.httpClient, tok, s.oauthEP.GraphMeURL)
	old := strings.ToLower(m.Email)
	if err != nil || addr == "" || addr == old {
		return
	}
	// Another mailbox of this user already has the address: leave both alone.
	var n int
	if s.d.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM mail_mailboxes WHERE user_id = ? AND lower(email) = ? AND provider = ? AND id <> ?`,
		m.UserID, addr, m.Provider, m.ID).Scan(&n) != nil || n > 0 {
		return
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET email = ? WHERE id = ?`, addr, m.ID); err != nil {
			return err
		}
		ids, err := scanIdentities(ctx, tx, `user_id = ? AND mailbox_id = ? AND lower(email) = ?`, m.UserID, m.ID, old)
		if err != nil {
			return err
		}
		for _, id := range ids {
			id.Email = addr
			if _, err := tx.Exec(`UPDATE mail_identities SET email = ? WHERE id = ?`, addr, id.ID); err != nil {
				return err
			}
			if err := s.d.Changes.Upsert(tx, m.UserID, entIdentity, id.ID, id); err != nil {
				return err
			}
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
	if err != nil {
		s.log.Warn("rename Microsoft mailbox", "mailbox", m.ID, "err", err)
		return
	}
	s.log.Info("Microsoft mailbox renamed to its own address", "mailbox", m.ID, "from", old, "to", addr)
}
