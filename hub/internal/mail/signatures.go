package mail

import (
	"bytes"
	"context"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"

	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/msgsig"
	"postern/hub/internal/store"
)

// Signatures: a signed message's body carries the result of checking its
// PGP or S/MIME signature (MessageBody.signature). S/MIME certificates are
// checked against the system's roots; OpenPGP needs the sender's public key,
// which the engine learns from earlier mail of that address (an Autocrypt
// header or an attached key) and keeps per user in mail.db (encrypted at
// rest with the index key, like the rest of the mail index).

// MessageSignature is protocol MessageSignature.
type MessageSignature = msgsig.Result

// looksSigned reports whether a raw message may carry a signature (checked
// once when the body is stored; the check itself runs when it is read).
func looksSigned(raw []byte) bool {
	return containsFold(raw, "multipart/signed") || containsFold(raw, "pkcs7-mime") ||
		bytes.Contains(raw, []byte("-----BEGIN PGP SIGNED MESSAGE-----"))
}

// containsFold reports whether b contains the lower-case ASCII word sub in
// any case, without copying b.
func containsFold(b []byte, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	first, upper := sub[0], sub[0]
	if first >= 'a' && first <= 'z' {
		upper = first - 'a' + 'A'
	}
	for i := 0; i+len(sub) <= len(b); i++ {
		if c := b[i]; c != first && c != upper {
			continue
		}
		match := true
		for k := 1; k < len(sub); k++ {
			c := b[i+k]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != sub[k] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// messageSignature checks the signature of a stored message; nil when it is
// not signed or its source cannot be read.
func (s *Service) messageSignature(ctx context.Context, userID string, m *msgRow, c *storedContent) *MessageSignature {
	if c.Signed != nil && !*c.Signed {
		return nil
	}
	if c.Signed == nil {
		// Stored before the flag existed: the top-level type tells most.
		ct := strings.ToLower(strings.Join(c.Headers["Content-Type"], " "))
		if !strings.Contains(ct, "signed") && !strings.Contains(ct, "pkcs7") && !strings.Contains(c.Text, "-----BEGIN PGP SIGNED MESSAGE-----") {
			return nil
		}
	}
	raw, err := s.readBodyBlob(ctx, userID, m.ID, "eml")
	if err != nil {
		return nil
	}
	return s.verifySignature(ctx, userID, raw, m.FromEmail, c.Text)
}

// verifySignature checks raw's signature (from: the sender's address).
func (s *Service) verifySignature(ctx context.Context, userID string, raw []byte, from, text string) *MessageSignature {
	// Only what was learned for this very address counts, and only a key that
	// came in authenticated mail is confirmed to be the sender's.
	var confirmed map[string]bool
	sig := msgsig.Verify(raw, msgsig.Options{
		From: from,
		Keys: func() (ring openpgp.EntityList) {
			ring, confirmed = s.pgpKeys(ctx, userID, from)
			return ring
		},
		Confirmed: func(fingerprint string) bool { return confirmed[fingerprint] },
		Roots:     s.smimeRoots,
		Text:      text,
		Now:       s.now(),
	})
	if sig != nil && sig.Detail != "" {
		lang, ok := httpx.LanguageFrom(ctx)
		if !ok {
			lang = s.userLang(ctx, userID)
		}
		sig.Detail = i18n.Translate(lang, sig.Detail)
	}
	return sig
}

// pgpKeys returns the OpenPGP public keys known for a sender, and the
// fingerprints of those confirmed to be theirs.
func (s *Service) pgpKeys(ctx context.Context, userID, email string) (openpgp.EntityList, map[string]bool) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT fingerprint, key_data, confirmed FROM mail_pgp_keys WHERE user_id = ? AND email = ?`,
		userID, lower(email))
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	var data [][]byte
	confirmed := map[string]bool{}
	for rows.Next() {
		var fp string
		var b []byte
		var ok bool
		if rows.Scan(&fp, &b, &ok) == nil {
			data = append(data, b)
			confirmed[fp] = ok
		}
	}
	return msgsig.ReadKeys(data...), confirmed
}

// learnPGPKeys stores the public keys a message from someone else announces
// for its sender (Autocrypt, an attached key). A key is confirmed when the
// mail provably came from that sender's domain; one from mail that could be
// forged never replaces a confirmed one.
func (s *Service) learnPGPKeys(ctx context.Context, userID string, m *msgRow, raw []byte) {
	if m.Outgoing || m.FromEmail == "" {
		return
	}
	if !containsFold(raw, "autocrypt:") && !containsFold(raw, "application/pgp-keys") {
		return
	}
	keys := msgsig.FindKeys(raw, m.FromEmail)
	if len(keys) == 0 {
		return
	}
	from := strings.ToLower(strings.TrimSpace(m.FromEmail))
	mbx, err := s.loadMailbox(ctx, s.d.Store.R, userID, m.MailboxID)
	if err != nil {
		return
	}
	hdr := m.Headers
	if hdr == nil {
		hdr = s.messageHeaders(ctx, m.ID)
	}
	genuine := s.genuineSender(ctx, s.d.Store.R, mbx, from, hdr, m.Warnings)
	changed := false
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		now := store.Now()
		for _, k := range keys {
			var old []byte
			var confirmed bool
			err := tx.QueryRowContext(ctx, `SELECT key_data, confirmed FROM mail_pgp_keys WHERE user_id = ? AND email = ? AND fingerprint = ?`,
				userID, from, k.Fingerprint).Scan(&old, &confirmed)
			switch {
			case isNoRows(err):
				if _, err := tx.Exec(`INSERT INTO mail_pgp_keys(user_id, email, fingerprint, key_data, source, confirmed, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, userID, from, k.Fingerprint, k.Data, k.Source, b2i(genuine), now, now); err != nil {
					return err
				}
				changed = true
			case err != nil:
				return err
			case confirmed && !genuine:
			case genuine && !confirmed || !bytes.Equal(old, k.Data):
				// A refreshed key (new expiry, new subkey), or now confirmed.
				if _, err := tx.Exec(`UPDATE mail_pgp_keys SET key_data = ?, source = ?, confirmed = ?, updated_at = ? WHERE user_id = ? AND email = ? AND fingerprint = ?`,
					k.Data, k.Source, b2i(genuine), now, userID, from, k.Fingerprint); err != nil {
					return err
				}
				changed = true
			}
		}
		return nil
	})
	if err != nil {
		s.log.Warn("store pgp keys", "msg", m.ID, "err", err)
		return
	}
	if changed {
		s.pgpGen.Add(1)
	}
}
