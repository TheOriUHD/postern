package mail

import (
	"context"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/mail/phish"
	"postern/hub/internal/store"
)

// Remote images under the "known" setting (the default).
//
// Images are always fetched through the Hub's proxy with known tracking
// pixels removed, so loading them tells a sender only that the mail was
// opened. They load for:
//   - people the user wrote to and senders the user allowed (as before);
//   - domains the user allowed ("@amazon.de" sender entries);
//   - the user's own mailbox domains;
//   - established senders: the receiving provider verified the mail comes
//     from the From domain (DMARC, or a DKIM signature of that domain), and
//     that domain has sent the user at least establishedMin messages over at
//     least establishedSpan, fewer than half of them in Spam.
//
// They never load (without the user's click) for mail in Spam, mail that
// is probably fake (phish.Risk), or unknown people on a public
// mail service (gmail.com, hotmail.com, ...).

const (
	establishedMin   = 3
	establishedSpan  = 72 * time.Hour
	domainHistoryTTL = 15 * time.Minute
)

// DomainKey is the sender-entry key that allows a whole domain.
func DomainKey(domain string) string { return "@" + strings.TrimPrefix(lower(domain), "@") }

// isDomainKey reports whether e is a domain entry ("@example.com").
func isDomainKey(e string) bool {
	if !strings.HasPrefix(e, "@") || len(e) < 4 || strings.Count(e, "@") != 1 {
		return false
	}
	d := e[1:]
	if !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return false
	}
	for _, r := range d {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r > 127) {
			return false
		}
	}
	return true
}

type domainHistory struct {
	count, spam int
	first, last time.Time
	at          time.Time
}

type domainHistoryCache struct {
	mu sync.Mutex
	m  map[string]domainHistory // userID + "\x00" + registrable domain
}

func (c *domainHistoryCache) get(key string, now time.Time) (domainHistory, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.m[key]
	if !ok || now.Sub(h.at) > domainHistoryTTL {
		return domainHistory{}, false
	}
	return h, true
}

func (c *domainHistoryCache) put(key string, h domainHistory) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) > 20000 {
		c.m = map[string]domainHistory{}
	}
	c.m[key] = h
}

var domainHistories domainHistoryCache

// imagesFromKnownSender is the "known" decision for one received message.
func (s *Service) imagesFromKnownSender(ctx context.Context, userID string, m *msgRow) bool {
	if m.InSpam {
		return false
	}
	marks, err := s.loadMarks(ctx, s.d.Store.R, userID, []string{markKey(m)})
	if err != nil || m.risk(marks[markKey(m)]) != "" {
		return false // probably fake, unless the user said it is safe
	}
	from := lower(m.FromEmail)
	at := strings.LastIndexByte(from, '@')
	if at < 0 {
		return false
	}
	host := from[at+1:]
	reg := phish.Registrable(host)
	if reg == "" {
		return false
	}
	keys := []string{from, DomainKey(host)}
	if reg != host {
		keys = append(keys, DomainKey(reg))
	}
	c, err := s.contactFlagsFor(ctx, s.d.Store.R, userID, keys)
	if err != nil {
		return false
	}
	if f := c[from]; f.known || f.allowImages {
		return true
	}
	if phish.Freemail(reg) {
		// A whole public mail service is never trusted, even from an entry saved before the
		// Hub refused them ("@gmx.at" would cover every stranger there).
		return false
	}
	for _, k := range keys[1:] {
		if c[k].allowImages {
			return true
		}
	}
	hdr := m.Headers
	if hdr == nil {
		hdr = s.messageHeaders(ctx, m.ID)
	}
	verified := s.verifiedSenderOf(ctx, m, hdr, reg)
	// The user's own domain is trusted unless their server checked the sender
	// and couldn't verify it: then somebody only claims to be a colleague.
	checked := len(canonicalHeaders(hdr)["Authentication-Results"]) > 0
	if (verified || !checked) && s.ownDomain(ctx, userID, reg) {
		return true
	}
	if !verified {
		return false
	}
	h := s.domainHistoryOf(ctx, userID, reg)
	return h.count >= establishedMin && h.last.Sub(h.first) >= establishedSpan && h.spam*2 < h.count
}

// ownDomain: reg is the domain of one of the user's mailboxes (not a public
// mail service).
func (s *Service) ownDomain(ctx context.Context, userID, reg string) bool {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT email FROM mail_mailboxes WHERE user_id = ?`, userID)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if rows.Scan(&e) == nil {
			if r := phish.Registrable(lower(e)); r == reg && !phish.Freemail(r) {
				return true
			}
		}
	}
	return false
}

func (s *Service) messageHeaders(ctx context.Context, msgID string) map[string][]string {
	var raw string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT headers FROM mail_messages WHERE id = ?`, msgID).Scan(&raw); err != nil {
		return nil
	}
	return parseJSON[map[string][]string](raw)
}

// canonicalHeaders keys a stored header map the way textproto looks names up.
func canonicalHeaders(h map[string][]string) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, v := range h {
		ck := textproto.CanonicalMIMEHeaderKey(k)
		out[ck] = append(out[ck], v...)
	}
	return out
}

// domainHistoryOf counts the user's received mail from reg and its
// subdomains (cached).
func (s *Service) domainHistoryOf(ctx context.Context, userID, reg string) domainHistory {
	key := userID + "\x00" + reg
	now := s.nowUTC()
	if h, ok := domainHistories.get(key, now); ok {
		return h
	}
	var h domainHistory
	var first, last *string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(in_spam), 0), min(received_at), max(received_at)
		FROM mail_messages WHERE user_id = ? AND outgoing = 0 AND (from_email LIKE ? OR from_email LIKE ?)`,
		userID, "%@"+reg, "%."+reg).Scan(&h.count, &h.spam, &first, &last)
	if err != nil {
		return domainHistory{}
	}
	if first != nil {
		h.first, _ = store.ParseTime(*first)
	}
	if last != nil {
		h.last, _ = store.ParseTime(*last)
	}
	h.at = now
	domainHistories.put(key, h)
	return h
}
