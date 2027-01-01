package mail

import (
	"context"
	"net/textproto"
	"net/url"
	"slices"
	"time"

	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
)

// Whose sender check it is. Authentication-Results say that a mail really came
// from its sender, but only those of the mailbox's own server count. Most
// servers add theirs on top; one that adds none leaves what the sender wrote,
// "dmarc=pass" and any server name included. So a pass counts only at the big
// providers, which always add theirs under a known name, or when most of this
// mailbox's mail carries the name, which takes more than a few forged mails. A
// failed check needs no such trust: nobody forges one against themselves.

const (
	authHistory = 200 // newest received messages looked at
	authMin     = 10  // and at least this many of them with the name
	authKeep    = time.Hour
	authRetry   = 5 * time.Minute // while no name stands out (a new mailbox)
)

// authNames: the registrable domains under which the servers of providers that
// always check name themselves, by the domain of their IMAP or JMAP host.
var authNames = map[string][]string{
	"gmail.com":      {"google.com"},
	"googlemail.com": {"google.com"},
	"me.com":         {"icloud.com", "apple.com", "me.com"},
	"icloud.com":     {"icloud.com", "apple.com", "me.com"},
	"yahoo.com":      {"yahoo.com"},
	"aol.com":        {"yahoo.com", "aol.com"},
	"fastmail.com":   {"messagingengine.com"},
}

type authName struct {
	name string // "" when none stands out
	at   time.Time
}

// trustsAuthResults reports whether the topmost Authentication-Results of a
// message in mbx were written by the mailbox's own server.
func (s *Service) trustsAuthResults(ctx context.Context, q querier, mbx *mailboxRow, hdr map[string][]string) bool {
	h := textproto.MIMEHeader(canonicalHeaders(hdr))
	if mbx == nil || len(h.Values("Authentication-Results")) == 0 {
		return false
	}
	name := authDomain(h)
	switch provider.Kind(mbx.Provider) {
	case provider.KindMicrosoft:
		return true // Exchange always adds its own, mostly without a name
	case provider.KindGmail:
		return name == "google.com"
	}
	if name == "" {
		return false
	}
	host := ""
	if mbx.Config.IMAP != nil {
		host = mbx.Config.IMAP.Host
	} else if u, err := url.Parse(mbx.Config.JMAPSessionURL); err == nil {
		host = u.Hostname()
	}
	if slices.Contains(authNames[phish.Registrable(lower(host))], name) || slices.Contains(s.authServers, name) {
		return true
	}
	return name == s.usualAuthName(ctx, q, mbx)
}

// authDomain is the name in the topmost Authentication-Results, as the domain
// it belongs to: a provider's servers have names of their own (mx1, mx2, …).
func authDomain(h textproto.MIMEHeader) string {
	id := phish.AuthservID(h)
	if reg := phish.Registrable(id); reg != "" {
		return reg
	}
	return id
}

// usualAuthName is the domain at least half of the mailbox's recent mail carries
// in its topmost Authentication-Results.
func (s *Service) usualAuthName(ctx context.Context, q querier, mbx *mailboxRow) string {
	now := s.nowUTC()
	s.authMu.Lock()
	c, ok := s.authUsual[mbx.ID]
	s.authMu.Unlock()
	if keep := authKeep; ok {
		if c.name == "" {
			keep = authRetry
		}
		if d := now.Sub(c.at); d >= 0 && d < keep {
			return c.name
		}
	}
	rows, err := queryStrings(ctx, q, `SELECT headers FROM mail_messages WHERE user_id = ? AND mailbox_id = ? AND outgoing = 0 AND draft = 0 AND in_spam = 0
		ORDER BY received_at DESC LIMIT ?`, mbx.UserID, mbx.ID, authHistory)
	if err != nil {
		return ""
	}
	count, best := map[string]int{}, ""
	for _, raw := range rows {
		name := authDomain(textproto.MIMEHeader(canonicalHeaders(parseJSON[map[string][]string](raw))))
		if name == "" {
			continue
		}
		if count[name]++; count[name] > count[best] || best == "" {
			best = name
		}
	}
	if count[best] < authMin || count[best]*2 < len(rows) {
		best = ""
	}
	s.authMu.Lock()
	if s.authUsual == nil {
		s.authUsual = map[string]authName{}
	}
	s.authUsual[mbx.ID] = authName{name: best, at: now}
	s.authMu.Unlock()
	return best
}

// verifiedSender reports mail that the mailbox's server checked to come from
// reg (DMARC, or a DKIM signature of that domain).
func (s *Service) verifiedSender(ctx context.Context, q querier, mbx *mailboxRow, hdr map[string][]string, reg string) bool {
	return phish.AuthenticatedDomain(textproto.MIMEHeader(canonicalHeaders(hdr)), reg) && s.trustsAuthResults(ctx, q, mbx, hdr)
}

// verifiedSenderOf is verifiedSender for a stored message.
func (s *Service) verifiedSenderOf(ctx context.Context, m *msgRow, hdr map[string][]string, reg string) bool {
	mbx, err := s.loadMailbox(ctx, s.d.Store.R, m.UserID, m.MailboxID)
	return err == nil && s.verifiedSender(ctx, s.d.Store.R, mbx, hdr, reg)
}

// wasForeign reports whether the account had this message before as somebody
// else's: another mail program moved it, and it comes back as a new one.
// mail_known_ids keeps received mail only (notify.go).
func (s *Service) wasForeign(ctx context.Context, q querier, row *msgRow) bool {
	key := normMsgID(row.MessageIDHeader)
	if key == "" {
		return false
	}
	var x int
	return q.QueryRowContext(ctx, `SELECT 1 FROM mail_messages WHERE user_id = ? AND message_id_header = ? AND outgoing = 0
		UNION ALL SELECT 1 FROM mail_known_ids WHERE user_id = ? AND mark_key = ? LIMIT 1`,
		row.UserID, row.MessageIDHeader, row.UserID, key).Scan(&x) == nil
}

// isOwnMail decides whether a message with one of the user's own addresses as
// its sender is really theirs. Anyone can write that address into From; such
// mail must not pass as sent by the user (no warnings, images load, its
// recipients become contacts). It is theirs in Sent and Drafts, when their
// server verified it, and when they have the same message in Sent. Without any
// check by the server, mail outside Inbox and Spam counts as filed by them,
// unless it was already known as someone else's (foreign) before it moved there.
func (s *Service) isOwnMail(ctx context.Context, q querier, env *mbxEnv, row *msgRow, hdr map[string][]string, foreign bool) bool {
	if row.Draft || row.InSent || row.InDrafts {
		return true
	}
	if s.verifiedSender(ctx, q, env.mbx, hdr, phish.Registrable(row.FromEmail)) {
		return true
	}
	h := textproto.MIMEHeader(canonicalHeaders(hdr))
	checked := len(h.Values("Authentication-Results")) > 0
	if !foreign && !checked && !row.InInbox && !row.InSpam {
		return true
	}
	if row.MessageIDHeader == "" || phish.DMARCFailed(h) {
		return false
	}
	var x int
	return q.QueryRowContext(ctx, `SELECT 1 FROM mail_messages WHERE user_id = ? AND message_id_header = ? AND in_sent = 1
		UNION ALL SELECT 1 FROM mail_sent_log WHERE user_id = ? AND message_id_header = ? LIMIT 1`,
		row.UserID, row.MessageIDHeader, row.UserID, row.MessageIDHeader).Scan(&x) == nil
}
