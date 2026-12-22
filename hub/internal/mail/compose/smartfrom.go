package compose

import (
	"context"
	"database/sql"
	"net/http"
	netmail "net/mail"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// domainHabit is how many mails to a domain make an identity the one used for it.
const domainHabit = 3

// SmartFromInput describes what Smart From knows about a message being written.
type SmartFromInput struct {
	// Original is the message being replied to / forwarded (nil for new mail).
	Original *mailapi.Message
	// Headers are the original's raw headers (Delivered-To, X-Original-To, ...), optional.
	Headers textproto.MIMEHeader
	// Recipients of the new message (for the sent-history lookup).
	Recipients []mailapi.Address
	// MailboxID is a hint for new mail (e.g. the mailbox being viewed).
	MailboxID string
}

// publicDomains are shared mail providers: a matching domain says nothing
// about which of the user's identities a correspondent expects (no catch-all
// and no domain-level history for them).
var publicDomains = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true, "live.com": true,
	"msn.com": true, "yahoo.com": true, "ymail.com": true, "icloud.com": true, "me.com": true, "mac.com": true,
	"aol.com": true, "gmx.de": true, "gmx.net": true, "gmx.at": true, "gmx.ch": true, "web.de": true,
	"proton.me": true, "protonmail.com": true, "pm.me": true, "fastmail.com": true, "fastmail.fm": true,
	"yandex.ru": true, "yandex.com": true, "mail.ru": true, "zoho.com": true, "t-online.de": true,
	"freenet.de": true, "posteo.de": true, "mailbox.org": true, "hey.com": true, "tutanota.com": true,
	"qq.com": true, "163.com": true, "126.com": true, "orange.fr": true, "free.fr": true, "laposte.net": true,
	"libero.it": true, "btinternet.com": true, "comcast.net": true, "verizon.net": true, "att.net": true,
}

// CanonicalAddress lowercases an address, drops "+tag" sub-addressing and
// ignores dots in Gmail local parts.
func CanonicalAddress(email string) string {
	e := lowerEmail(email)
	at := strings.LastIndexByte(e, '@')
	if at <= 0 {
		return e
	}
	local, domain := e[:at], e[at+1:]
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	if domain == "googlemail.com" {
		domain = "gmail.com"
	}
	if domain == "gmail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}
	return local + "@" + domain
}

// IsOwnAddress reports whether email belongs to the user (exactly or via
// sub-addressing) according to identities and extra mailbox addresses.
func IsOwnAddress(email string, idents []mailapi.Identity, extra ...string) bool {
	c := CanonicalAddress(email)
	if c == "" {
		return false
	}
	for _, id := range idents {
		if CanonicalAddress(id.Email) == c {
			return true
		}
	}
	for _, e := range extra {
		if e != "" && CanonicalAddress(e) == c {
			return true
		}
	}
	return false
}

func sortIdentities(idents []mailapi.Identity) {
	sort.SliceStable(idents, func(i, j int) bool { return idents[i].SortOrder < idents[j].SortOrder })
}

// pick returns the best of the matching identities: one in the preferred
// mailbox first, then a mailbox default, then the first by sort order.
func pick(matches []mailapi.Identity, preferMailbox string) *mailapi.Identity {
	if len(matches) == 0 {
		return nil
	}
	best := -1
	score := func(id mailapi.Identity) int {
		s := 0
		if preferMailbox != "" && id.MailboxID == preferMailbox {
			s += 2
		}
		if id.IsDefault {
			s++
		}
		return s
	}
	for i := range matches {
		if best < 0 || score(matches[i]) > score(matches[best]) {
			best = i
		}
	}
	m := matches[best]
	return &m
}

// PickIdentity implements Smart From:
//  1. the identity the original message was addressed to (To/Cc/Bcc and
//     delivery headers; exact address, then plus-addressing, then a catch-all
//     domain of an identity in the receiving mailbox), or the identity that
//     sent it when the user replies to their own message;
//  2. the identity last used to write to these recipients (sent history,
//     then the recipients' non-public domains);
//  3. the default identity of the mailbox (original's or the hint);
//  4. the first identity.
//
// It returns nil when the user has no identities.
func PickIdentity(ctx context.Context, st *store.Store, c mailapi.Core, userID string, in SmartFromInput) (*mailapi.Identity, error) {
	idents, err := c.Identities(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(idents) == 0 {
		return nil, nil
	}
	sortIdentities(idents)
	if in.Original != nil {
		if id := matchOriginal(idents, in.Original, in.Headers); id != nil {
			return id, nil
		}
	}
	if st != nil && len(in.Recipients) > 0 {
		id, err := fromHistory(ctx, st, userID, idents, in.Recipients)
		if err != nil {
			return nil, err
		}
		if id != nil {
			return id, nil
		}
	}
	mailbox := in.MailboxID
	if mailbox == "" && in.Original != nil {
		mailbox = in.Original.MailboxID
	}
	if mailbox != "" {
		var inMailbox []mailapi.Identity
		for _, id := range idents {
			if id.MailboxID == mailbox {
				inMailbox = append(inMailbox, id)
			}
		}
		if id := pick(inMailbox, mailbox); id != nil {
			return id, nil
		}
	}
	first := idents[0]
	return &first, nil
}

func matchOriginal(idents []mailapi.Identity, orig *mailapi.Message, hdr textproto.MIMEHeader) *mailapi.Identity {
	byExact := func(email string) []mailapi.Identity {
		var out []mailapi.Identity
		for _, id := range idents {
			if strings.EqualFold(strings.TrimSpace(id.Email), strings.TrimSpace(email)) {
				out = append(out, id)
			}
		}
		return out
	}
	// Replying to a message the user sent: keep the same From.
	if id := pick(byExact(orig.From.Email), orig.MailboxID); id != nil {
		return id
	}
	var cands []string
	for _, l := range [][]mailapi.Address{orig.To, orig.Cc, orig.Bcc} {
		for _, a := range l {
			cands = append(cands, a.Email)
		}
	}
	for _, k := range []string{"Delivered-To", "X-Original-To", "Envelope-To", "X-Delivered-To"} {
		for _, v := range hdr.Values(k) {
			if as, err := netmail.ParseAddressList(v); err == nil {
				for _, a := range as {
					cands = append(cands, a.Address)
				}
			} else if strings.Contains(v, "@") {
				cands = append(cands, strings.Trim(strings.TrimSpace(v), "<>"))
			}
		}
	}
	for _, c := range cands {
		if id := pick(byExact(c), orig.MailboxID); id != nil {
			return id
		}
	}
	for _, c := range cands {
		cc := CanonicalAddress(c)
		var m []mailapi.Identity
		for _, id := range idents {
			if CanonicalAddress(id.Email) == cc {
				m = append(m, id)
			}
		}
		if id := pick(m, orig.MailboxID); id != nil {
			return id
		}
	}
	// Catch-all: an address at one of the user's own domains, delivered to
	// the mailbox owning an identity with that domain.
	for _, c := range cands {
		dom := domainOf(c)
		if dom == "" || publicDomains[dom] {
			continue
		}
		var m []mailapi.Identity
		for _, id := range idents {
			if id.MailboxID == orig.MailboxID && domainOf(id.Email) == dom {
				m = append(m, id)
			}
		}
		if id := pick(m, orig.MailboxID); id != nil {
			return id
		}
	}
	return nil
}

func fromHistory(ctx context.Context, st *store.Store, userID string, idents []mailapi.Identity, recipients []mailapi.Address) (*mailapi.Identity, error) {
	byID := map[string]mailapi.Identity{}
	for _, id := range idents {
		byID[id.ID] = id
	}
	var emails, domains []any
	seenE, seenD := map[string]bool{}, map[string]bool{}
	for _, r := range recipients {
		e := lowerEmail(r.Email)
		if e == "" || IsOwnAddress(e, idents) {
			continue
		}
		if !seenE[e] {
			seenE[e] = true
			emails = append(emails, e)
		}
		if d := domainOf(e); d != "" && !publicDomains[d] && !seenD[d] {
			seenD[d] = true
			domains = append(domains, d)
		}
	}
	// minUses: how often an identity must have written there before it counts.
	query := func(col string, vals []any, minUses int) (*mailapi.Identity, error) {
		if len(vals) == 0 {
			return nil, nil
		}
		args := append([]any{userID}, vals...)
		rows, err := st.R.QueryContext(ctx, `SELECT identity_id, MAX(last_used_at) AS last, SUM(use_count) AS n
			FROM compose_sent_history WHERE user_id = ? AND `+col+` IN (`+placeholders(len(vals))+`)
			GROUP BY identity_id HAVING n >= `+strconv.Itoa(minUses)+` ORDER BY last DESC, n DESC`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var last sql.NullString
			var n int
			if err := rows.Scan(&id, &last, &n); err != nil {
				return nil, err
			}
			if ident, ok := byID[id]; ok {
				return &ident, nil
			}
		}
		return nil, rows.Err()
	}
	if id, err := query("email", emails, 1); err != nil || id != nil {
		return id, err
	}
	// One mail to somebody at a company is no habit; suggesting a From for a
	// stranger there needs a few.
	return query("domain", domains, domainHabit)
}

// recordSentHistory remembers that identityID wrote to these recipients.
func recordSentHistory(tx *store.Tx, userID, identityID string, recipients []mailapi.Address, at time.Time) error {
	seen := map[string]bool{}
	for _, r := range recipients {
		e := lowerEmail(r.Email)
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		if _, err := tx.Exec(`INSERT INTO compose_sent_history(user_id, email, domain, identity_id, use_count, last_used_at)
			VALUES (?, ?, ?, ?, 1, ?)
			ON CONFLICT(user_id, email, identity_id) DO UPDATE SET use_count = use_count + 1, last_used_at = excluded.last_used_at`,
			userID, e, domainOf(e), identityID, store.FormatTime(at)); err != nil {
			return err
		}
	}
	return nil
}

type suggestIdentityRequest struct {
	To        []mailapi.Address `json:"to"`
	MailboxID string            `json:"mailboxId,omitempty"`
}

func (s *Service) handleSuggestIdentity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req suggestIdentityRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	id, err := PickIdentity(r.Context(), s.d.Store, s.core, p.UserID, SmartFromInput{
		Recipients: normalizeAddresses(req.To),
		MailboxID:  req.MailboxID,
	})
	if err != nil {
		return coreErr(err, "Identity")
	}
	var out struct {
		IdentityID *string `json:"identityId"`
	}
	// The apps tell the user "you usually write to them from …", so a fallback
	// (default or first identity) is no answer: without sent history, or a
	// mailbox the client asked about, there is no suggestion.
	if id != nil && req.MailboxID == "" {
		h, err := fromHistory(r.Context(), s.d.Store, p.UserID, []mailapi.Identity{*id}, normalizeAddresses(req.To))
		if err != nil {
			return coreErr(err, "Identity")
		}
		if h == nil {
			id = nil
		}
	}
	if id != nil {
		out.IdentityID = &id.ID
	}
	return httpx.OK(w, out)
}
