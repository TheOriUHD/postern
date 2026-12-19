package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/pcontacts"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Provider address books (capability "providerContacts"). The Hub reads the
// address book of every mailbox with "contacts" granted (Google People incl.
// "other contacts", Microsoft Graph contacts, CardDAV, JMAP contacts) every
// 6 hours, after the grant, and on POST /mailboxes/{id}/contacts/sync. Cards
// are kept read-only in mail_provider_contacts (mail.db, encrypted at rest
// with the index key like every other contact: docs/dev/ZERO-ACCESS.md phase
// 3). Their addresses are linked into mail_contacts, so autocomplete finds
// them; the provider's name wins over names seen in mail, and an address-book
// entry ranks like someone the user wrote to.
//
// IMAP/JMAP mailboxes have nothing to consent to: the Hub looks for an
// address book once, in the background, after the mailbox is added (and when
// someone asks for a sync): a JMAP account with urn:ietf:params:jmap:contacts,
// or CardDAV (known hosts of iCloud, Fastmail, Yahoo; DNS SRV _carddavs._tcp;
// /.well-known/carddav) reached with the mailbox's own password, over HTTPS
// and only on the mail domain's or the provider's hosts (pcontacts). Found =
// "contacts" available and granted; nothing found = neither.
//
// Device engines don't read address books: the Hub does it once for all of
// them. An engine's /contacts routes add the Hub's provider details to its
// own (mail-collected) contacts (contactsFromHub below).

const (
	contactSyncEvery = 6 * time.Hour
	contactLoopTick  = 10 * time.Minute
)

func (s *Service) peopleBase() string {
	if s.oauthEP.PeopleBase != "" {
		return s.oauthEP.PeopleBase
	}
	return "https://people.googleapis.com"
}

func (s *Service) graphBase() string {
	if s.oauthEP.GraphBase != "" {
		return s.oauthEP.GraphBase
	}
	return "https://graph.microsoft.com/v1.0"
}

// kickContactSync asks the contacts loop to read a mailbox's address book now.
func (s *Service) kickContactSync(mailboxID string) {
	if s.client() || s.contactKick == nil {
		return
	}
	select {
	case s.contactKick <- mailboxID:
	default:
	}
}

// contactsLoop reads address books when due (Hub only).
func (s *Service) contactsLoop(ctx context.Context) {
	t := time.NewTicker(contactLoopTick)
	defer t.Stop()
	s.syncDueContacts(ctx, "")
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-s.contactKick:
			s.syncDueContacts(ctx, id)
		case <-t.C:
			s.syncDueContacts(ctx, "")
		}
	}
}

// syncDueContacts reads every due address book, or (force) the one of mailbox force.
func (s *Service) syncDueContacts(ctx context.Context, force string) {
	rows, err := s.listMailboxRows(ctx, s.d.Store.R, "")
	if err != nil {
		return
	}
	now := s.nowUTC()
	for _, m := range rows {
		if ctx.Err() != nil {
			return
		}
		if force != "" && m.ID != force || m.Paused || m.SharedVia != "" || s.locked(ctx, m.UserID) {
			continue
		}
		due := force != ""
		switch provider.Kind(m.Provider) {
		case provider.KindIMAP, provider.KindJMAP:
			if m.ContactsSource == "" {
				due = true // never looked for one
			}
		}
		if !due && m.hasGrant(provider.GrantContacts) {
			last, err := store.ParseTime(m.ContactsSyncedAt)
			due = err != nil || last.IsZero() || now.Sub(last) >= contactSyncEvery
		}
		if !due {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		s.syncContacts(cctx, m)
		cancel()
	}
}

// syncContacts reads one mailbox's address book and stores it.
func (s *Service) syncContacts(ctx context.Context, m *mailboxRow) {
	kind := provider.Kind(m.Provider)
	if kind == provider.KindIMAP || kind == provider.KindJMAP {
		if !s.findAddressBook(ctx, m) {
			return
		}
	}
	if !m.hasGrant(provider.GrantContacts) {
		return
	}
	res, source, err := s.fetchContacts(ctx, m)
	if err != nil {
		s.log.Warn("read address book", "mailbox", m.ID, "err", err)
		s.setContactsError(ctx, m, contactsErrorText(err))
		return
	}
	if err := s.storeContacts(ctx, m, source, res); err != nil {
		s.log.Warn("store address book", "mailbox", m.ID, "err", err)
	}
}

// fetchContacts calls the provider.
func (s *Service) fetchContacts(ctx context.Context, m *mailboxRow) (pcontacts.Result, string, error) {
	creds, err := s.loadCreds(ctx, m.UserID, m.ID)
	if err != nil {
		return pcontacts.Result{}, "", err
	}
	switch provider.Kind(m.Provider) {
	case provider.KindGmail, provider.KindMicrosoft:
		hc, err := s.oauthClient(ctx, m, creds)
		if err != nil {
			return pcontacts.Result{}, "", err
		}
		if m.Provider == string(provider.KindGmail) {
			var cursor string
			_ = s.d.Store.R.QueryRowContext(ctx, `SELECT contacts_cursor FROM mail_mailboxes WHERE id = ?`, m.ID).Scan(&cursor)
			r, err := pcontacts.Google(ctx, hc, s.peopleBase(), cursor)
			return r, "google", err
		}
		r, err := pcontacts.Microsoft(ctx, hc, s.graphBase(), "/me", "")
		return r, "microsoft", err
	case provider.KindJMAP:
		r, err := pcontacts.JMAP(ctx, s.httpClient, m.Config.JMAPSessionURL, "Bearer "+creds.Token, "")
		return r, "carddav", err
	default:
		user := m.Config.Username
		if user == "" {
			user = m.Email
		}
		r, err := pcontacts.CardDAV(ctx, s.httpClient, m.ContactsSource, user, creds.Password, "")
		return r, "carddav", err
	}
}

// oauthClient is an HTTP client that signs requests with the mailbox's token.
func (s *Service) oauthClient(ctx context.Context, m *mailboxRow, creds mailboxCreds) (*http.Client, error) {
	if creds.OAuth == nil {
		return nil, &provider.AuthError{Err: errors.New("no sign-in")}
	}
	ts, err := s.tokenSource(ctx, m, creds.OAuth)
	if err != nil {
		return nil, err
	}
	return oauth2.NewClient(s.oauthCtx(context.Background()), ts), nil
}

// findAddressBook looks for an IMAP/JMAP mailbox's address book once (or
// again when asked); it reports whether there is one.
func (s *Service) findAddressBook(ctx context.Context, m *mailboxRow) bool {
	if m.hasAddressBook() {
		return true
	}
	creds, err := s.loadCreds(ctx, m.UserID, m.ID)
	if err != nil {
		return false
	}
	source := "none"
	switch provider.Kind(m.Provider) {
	case provider.KindJMAP:
		if _, err := pcontacts.JMAP(ctx, s.httpClient, m.Config.JMAPSessionURL, "Bearer "+creds.Token, ""); err == nil {
			source = "jmap"
		}
	default:
		host := ""
		if m.Config.IMAP != nil {
			host = m.Config.IMAP.Host
		}
		user := m.Config.Username
		if user == "" {
			user = m.Email
		}
		if u, err := s.discoverCardDAV(ctx, s.httpClient, net.DefaultResolver, m.Email, host, user, creds.Password); err == nil {
			source = u
		}
	}
	if ctx.Err() != nil {
		return false
	}
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET contacts_source = ? WHERE id = ?`, source, m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
	m.ContactsSource = source
	return m.hasAddressBook()
}

// discoverCardDAV is pcontacts.DiscoverCardDAV (replaced in tests).
var discoverCardDAV = pcontacts.DiscoverCardDAV

func (s *Service) discoverCardDAV(ctx context.Context, hc *http.Client, r pcontacts.Resolver, email, host, user, pass string) (string, error) {
	return discoverCardDAV(ctx, hc, r, email, host, user, pass)
}

func contactsErrorText(err error) string {
	var he *pcontacts.HTTPError
	switch {
	case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden),
		provider.IsAuthError(err):
		return "The provider didn't allow reading the address book. Allow contacts access again."
	case errors.As(err, &he) && he.Status == http.StatusTooManyRequests:
		return "The provider asked to slow down. The address book is read again later."
	case errors.Is(err, pcontacts.ErrNoAddressBook):
		return "No address book was found."
	}
	return "Couldn't read the address book: " + truncate(err.Error(), 160)
}

func (s *Service) setContactsError(ctx context.Context, m *mailboxRow, msg string) {
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		// Retried at the next due time: count it as an attempt.
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET contacts_error = ?, contacts_synced_at = ? WHERE id = ?`,
			msg, store.FormatTime(s.nowUTC()), m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
}

// storeContacts applies a sync result and links the addresses.
func (s *Service) storeContacts(ctx context.Context, m *mailboxRow, source string, res pcontacts.Result) error {
	now := store.FormatTime(s.nowUTC())
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if res.Full {
			for _, q := range []string{`DELETE FROM mail_provider_contacts WHERE mailbox_id = ?`, `DELETE FROM mail_provider_contact_emails WHERE mailbox_id = ?`} {
				if _, err := tx.Exec(q, m.ID); err != nil {
					return err
				}
			}
		}
		for _, id := range res.Deleted {
			for _, q := range []string{`DELETE FROM mail_provider_contacts WHERE mailbox_id = ? AND remote_id = ?`,
				`DELETE FROM mail_provider_contact_emails WHERE mailbox_id = ? AND remote_id = ?`} {
				if _, err := tx.Exec(q, m.ID, id); err != nil {
					return err
				}
			}
		}
		for _, c := range res.Cards {
			if c.RemoteID == "" {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM mail_provider_contact_emails WHERE mailbox_id = ? AND remote_id = ?`, m.ID, c.RemoteID); err != nil {
				return err
			}
			if len(c.Emails) == 0 {
				if _, err := tx.Exec(`DELETE FROM mail_provider_contacts WHERE mailbox_id = ? AND remote_id = ?`, m.ID, c.RemoteID); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(`INSERT INTO mail_provider_contacts(mailbox_id, remote_id, user_id, source, name, data, updated_at) VALUES (?,?,?,?,?,?,?)
				ON CONFLICT(mailbox_id, remote_id) DO UPDATE SET name = excluded.name, data = excluded.data, updated_at = excluded.updated_at`,
				m.ID, c.RemoteID, m.UserID, source, strings.TrimSpace(c.Name), jsonString(c), now); err != nil {
				return err
			}
			if err := s.linkCard(ctx, tx, m.UserID, m.ID, c); err != nil {
				return err
			}
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_provider_contacts WHERE mailbox_id = ?`, m.ID).Scan(&n); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET contacts_count = ?, contacts_synced_at = ?, contacts_error = '', contacts_cursor = ? WHERE id = ?`,
			n, now, res.Cursor, m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
}

// linkCard puts a card's addresses into mail_contacts: one contact for all of
// them where none is known yet, the provider's name on it.
func (s *Service) linkCard(ctx context.Context, tx *store.Tx, userID, mailboxID string, c pcontacts.Card) error {
	name := strings.TrimSpace(c.Name)
	var contactID string
	for _, e := range c.Emails {
		e = lower(e)
		if _, err := tx.Exec(`INSERT OR IGNORE INTO mail_provider_contact_emails(user_id, email, mailbox_id, remote_id) VALUES (?,?,?,?)`,
			userID, e, mailboxID, c.RemoteID); err != nil {
			return err
		}
		var id string
		err := tx.QueryRowContext(ctx, `SELECT contact_id FROM mail_contact_emails WHERE user_id = ? AND email = ?`, userID, e).Scan(&id)
		switch {
		case err == nil:
		case isNoRows(err) && contactID != "":
			// Another address of a person already linked: same contact.
			if _, err := tx.Exec(`INSERT INTO mail_contact_emails(user_id, email, contact_id) VALUES (?, ?, ?)`, userID, e, contactID); err != nil {
				return err
			}
			id = contactID
		case isNoRows(err):
			if id, _, err = s.ensureContact(ctx, tx, userID, e, name); err != nil {
				return err
			}
		default:
			return err
		}
		if contactID == "" {
			contactID = id
		}
		if name != "" {
			if _, err := tx.Exec(`UPDATE mail_contacts SET name = ?, updated_at = ? WHERE id = ? AND name <> ?`,
				name, store.FormatTime(s.nowUTC()), id, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// deleteProviderContacts removes a mailbox's address book (mailbox deleted).
func deleteProviderContacts(tx *store.Tx, mailboxID string) error {
	for _, q := range []string{`DELETE FROM mail_provider_contacts WHERE mailbox_id = ?`, `DELETE FROM mail_provider_contact_emails WHERE mailbox_id = ?`} {
		if _, err := tx.Exec(q, mailboxID); err != nil {
			return err
		}
	}
	return nil
}

// addProviderDetails fills the provider fields of contacts (sources, phones, …).
func (s *Service) addProviderDetails(ctx context.Context, q querier, userID string, cs []Contact) error {
	for i := range cs {
		c := &cs[i]
		if c.MessageCount > 0 || c.SentCount > 0 {
			c.Sources = []string{"mail"}
		}
		if len(c.Emails) == 0 {
			continue
		}
		rows, err := q.QueryContext(ctx, `SELECT DISTINCT pc.source, pc.data, pc.mailbox_id, pc.remote_id FROM mail_provider_contact_emails pe
			JOIN mail_provider_contacts pc ON pc.mailbox_id = pe.mailbox_id AND pc.remote_id = pe.remote_id
			WHERE pe.user_id = ? AND pe.email IN (`+placeholders(len(c.Emails))+`) ORDER BY pc.source, pc.mailbox_id, pc.remote_id`,
			append([]any{userID}, anyArgs(c.Emails)...)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var source, data, mb, rid string
			if err := rows.Scan(&source, &data, &mb, &rid); err != nil {
				rows.Close()
				return err
			}
			var card pcontacts.Card
			if json.Unmarshal([]byte(data), &card) != nil {
				continue
			}
			mergeCard(c, source, card)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(c.Sources) == 0 {
			c.Sources = nil
		}
	}
	return nil
}

func mergeCard(c *Contact, source string, card pcontacts.Card) {
	if !slices.Contains(c.Sources, source) {
		c.Sources = append(c.Sources, source)
	}
	for _, p := range card.Phones {
		if p.Value != "" && !slices.ContainsFunc(c.Phones, func(x ContactPhone) bool { return x.Number == p.Value }) {
			c.Phones = append(c.Phones, ContactPhone{Label: p.Label, Number: p.Value})
		}
	}
	for _, a := range card.Addresses {
		if a.Value != "" && !slices.ContainsFunc(c.Addresses, func(x ContactAddr) bool { return x.Text == a.Value }) {
			c.Addresses = append(c.Addresses, ContactAddr{Label: a.Label, Text: a.Value})
		}
	}
	if c.Company == "" {
		c.Company = card.Company
	}
	if c.JobTitle == "" {
		c.JobTitle = card.JobTitle
	}
	if c.Birthday == "" {
		c.Birthday = card.Birthday
	}
	if c.WebURL == "" {
		c.WebURL = card.WebURL
	}
}

// ─── HTTP ───

// hSyncContacts serves POST /mailboxes/{id}/contacts/sync.
func (s *Service) hSyncContacts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	m, err := s.loadMailbox(r.Context(), s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	switch provider.Kind(m.Provider) {
	case provider.KindIMAP, provider.KindJMAP:
		if m.ContactsSource == "none" {
			// Asked again: look for an address book again.
			if err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
				_, err := tx.Exec(`UPDATE mail_mailboxes SET contacts_source = '' WHERE id = ?`, m.ID)
				return err
			}); err != nil {
				return err
			}
		}
	default:
		if !m.hasGrant(provider.GrantContacts) {
			return httpx.Forbidden("Contacts access isn't allowed for this mailbox. Allow it in the mailbox settings first.")
		}
	}
	s.kickContactSync(m.ID)
	return httpx.NoContent(w)
}

// hLookupContact serves GET /contacts/lookup?email= → PersonCard.
func (s *Service) hLookupContact(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	email := lower(r.URL.Query().Get("email"))
	if !validEmail(email) {
		return httpx.BadRequest("Enter a valid email address")
	}
	var id string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT contact_id FROM mail_contact_emails WHERE user_id = ? AND email = ?`, p.UserID, email).Scan(&id)
	if err != nil && !isNoRows(err) {
		return err
	}
	var c *Contact
	if err == nil {
		if c, err = s.loadContact(ctx, s.d.Store.R, p.UserID, id); err != nil {
			c = nil
		}
	}
	if s.client() {
		hub := s.hubContact(ctx, "/api/v1/contacts/lookup?email="+url.QueryEscape(email))
		if c == nil && hub != nil {
			if c, err = s.localizeHubContact(ctx, p.UserID, hub); err != nil {
				return err
			}
		} else if c != nil && hub != nil {
			overlayHubContact(c, hub)
		}
	}
	if c == nil {
		return httpx.NotFound("Contact")
	}
	card, err := s.personCard(ctx, p.UserID, c)
	if err != nil {
		return err
	}
	return httpx.OK(w, card)
}

// ─── device engines ───

// hubContact asks the Hub for a contact's provider details (nil when the Hub
// is away or doesn't know the person).
func (s *Service) hubContact(ctx context.Context, path string) *Contact {
	if s.opts.Control == nil {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out struct {
		Contact Contact `json:"contact"`
	}
	if err := s.opts.Control.HubJSON(cctx, http.MethodGet, path, nil, &out); err != nil || len(out.Contact.Emails) == 0 {
		return nil
	}
	return &out.Contact
}

// hubContacts asks the Hub's autocomplete (address-book entries only).
func (s *Service) hubContacts(ctx context.Context, q string, limit int) []Contact {
	if s.opts.Control == nil {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	var out struct {
		Contacts []Contact `json:"contacts"`
	}
	if err := s.opts.Control.HubJSON(cctx, http.MethodGet, "/api/v1/contacts?q="+url.QueryEscape(q)+"&limit="+strconv.Itoa(limit), nil, &out); err != nil {
		return nil
	}
	var keep []Contact
	for _, c := range out.Contacts {
		if slices.ContainsFunc(c.Sources, func(x string) bool { return x != "mail" }) {
			keep = append(keep, c)
		}
	}
	return keep
}

// overlayHubContact copies the Hub's provider details onto an engine contact.
func overlayHubContact(c *Contact, hub *Contact) {
	provided := false
	for _, src := range hub.Sources {
		if src != "mail" {
			provided = true
			if !slices.Contains(c.Sources, src) {
				c.Sources = append(c.Sources, src)
			}
		}
	}
	if !provided {
		return
	}
	if hub.Name != "" {
		c.Name = hub.Name
	}
	for _, e := range hub.Emails {
		if !slices.Contains(c.Emails, e) {
			c.Emails = append(c.Emails, e)
		}
	}
	c.Phones, c.Addresses = hub.Phones, hub.Addresses
	c.Company, c.JobTitle, c.Birthday, c.WebURL = hub.Company, hub.JobTitle, hub.Birthday, hub.WebURL
}

// localizeHubContact gives an address-book entry the engine hasn't seen in
// mail a local contact (so the engine's ids work for PATCH and the card).
func (s *Service) localizeHubContact(ctx context.Context, userID string, hub *Contact) (*Contact, error) {
	var out *Contact
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var contactID string
		for _, e := range hub.Emails {
			id, _, err := s.ensureContact(ctx, tx, userID, e, hub.Name)
			if err != nil {
				return err
			}
			if contactID == "" {
				contactID = id
			}
		}
		if contactID == "" {
			return sql.ErrNoRows
		}
		c, err := s.loadContact(ctx, tx, userID, contactID)
		out = c
		return err
	})
	if err != nil {
		return nil, err
	}
	overlayHubContact(out, hub)
	return out, nil
}

// mergeHubContacts adds the Hub's address-book matches to an engine's
// autocomplete results.
func (s *Service) mergeHubContacts(ctx context.Context, userID, q string, limit int, local []Contact) []Contact {
	hub := s.hubContacts(ctx, q, limit)
	if len(hub) == 0 {
		return local
	}
	byEmail := map[string]int{}
	for i, c := range local {
		for _, e := range c.Emails {
			byEmail[e] = i
		}
	}
	var extra []Contact
	for i := range hub {
		h := &hub[i]
		found := -1
		for _, e := range h.Emails {
			if j, ok := byEmail[e]; ok {
				found = j
				break
			}
		}
		if found >= 0 {
			overlayHubContact(&local[found], h)
			continue
		}
		c, err := s.localizeHubContact(ctx, userID, h)
		if err != nil || c == nil {
			continue
		}
		extra = append(extra, *c)
	}
	// Address-book entries rank like people you wrote to: ahead of contacts
	// only seen as senders.
	out := make([]Contact, 0, len(local)+len(extra))
	known := func(c Contact) bool {
		return c.SentCount > 0 || len(c.Sources) > 1 || len(c.Sources) == 1 && c.Sources[0] != "mail"
	}
	for _, c := range local {
		if known(c) {
			out = append(out, c)
		}
	}
	out = append(out, extra...)
	for _, c := range local {
		if !known(c) {
			out = append(out, c)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
