package mail

import (
	"context"
	"errors"
	"slices"
	"strings"

	"golang.org/x/oauth2"

	"postern/hub/internal/httpx"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Extra OAuth grants (batches 2I/2J): a Google or Microsoft mailbox may allow
// Postern more than mail — its calendar ("calendar": answer invitations in
// the provider calendar, free/busy) and its mailbox settings ("mailSettings":
// out-of-office, server filters). OAuthStartRequest.grants with a mailboxId
// asks for them by incremental re-consent; the callback records which of
// them the provider's token actually lists (mail_mailboxes.oauth_grants), so
// a reconnect without grants keeps an earlier grant only while the token
// still has its scope. Microsoft refreshes name their scopes, so a mailbox's
// token source asks for microsoftScopes plus its granted extras
// (microsoftScopesFor).

// grantScopes are the scopes each grant adds, per provider.
var grantScopes = map[provider.Kind]map[string][]string{
	provider.KindGmail: {
		provider.GrantCalendar:     {"https://www.googleapis.com/auth/calendar.events"},
		provider.GrantMailSettings: {"https://www.googleapis.com/auth/gmail.settings.basic"},
		provider.GrantContacts:     {"https://www.googleapis.com/auth/contacts.readonly", "https://www.googleapis.com/auth/contacts.other.readonly"},
		provider.GrantCloudFiles:   {"https://www.googleapis.com/auth/drive.file"},
	},
	provider.KindMicrosoft: {
		provider.GrantCalendar:     {"https://graph.microsoft.com/Calendars.ReadWrite"},
		provider.GrantMailSettings: {"https://graph.microsoft.com/MailboxSettings.ReadWrite"},
		provider.GrantContacts:     {graphScope + "Contacts.Read"},
		provider.GrantCloudFiles:   {graphScope + "Files.ReadWrite"},
		provider.GrantShared:       {graphScope + "Mail.ReadWrite.Shared", graphScope + "Mail.Send.Shared"},
	},
}

const graphScope = "https://graph.microsoft.com/"

// grantOrder is the order grants are listed in; the first two are the
// calendar and mailbox-settings grants (own Mailbox fields), the rest "more
// access" (Mailbox.grants).
var grantOrder = []string{provider.GrantCalendar, provider.GrantMailSettings, provider.GrantContacts, provider.GrantCloudFiles, provider.GrantShared}

// validGrant: a known grant name.
func validGrant(g string) bool { return slices.Contains(grantOrder, g) }

// validGrants checks requested grants against what the provider offers.
func validGrants(kind provider.Kind, in []string) ([]string, error) {
	var out []string
	for _, g := range in {
		g = strings.TrimSpace(g)
		if !validGrant(g) {
			return nil, httpx.BadRequest("Unknown grant %q.", g)
		}
		if _, ok := grantScopes[kind][g]; !ok {
			return nil, httpx.BadRequest("This provider doesn't offer %q.", g)
		}
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out, nil
}

// grantsPossible: the provider kinds with extra grants (OAuth mailboxes).
func grantsPossible(kind provider.Kind) bool { return grantScopes[kind] != nil }

// cleanGrants keeps the known grant names, once each, sorted.
func cleanGrants(in []string) []string {
	var out []string
	for _, g := range in {
		g = strings.TrimSpace(g)
		if validGrant(g) && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// grantExtraScopes lists the scopes of grants for kind.
func grantExtraScopes(kind provider.Kind, grants []string) []string {
	var out []string
	for _, g := range cleanGrants(grants) {
		out = append(out, grantScopes[kind][g]...)
	}
	return out
}

// microsoftScopesFor is what a Microsoft token for this mailbox is redeemed
// and refreshed with: mail access plus the granted extras (all Graph, one
// resource).
func microsoftScopesFor(grants []string) []string {
	return append(append([]string(nil), microsoftScopes...), grantExtraScopes(provider.KindMicrosoft, grants)...)
}

// hasGrant reports whether the mailbox granted g.
// An IMAP / JMAP mailbox has "contacts" when the Hub found its address book.
func (m *mailboxRow) hasGrant(g string) bool {
	if g == provider.GrantContacts && m.hasAddressBook() {
		k := provider.Kind(m.Provider)
		return k == provider.KindIMAP || k == provider.KindJMAP
	}
	return slices.Contains(m.Grants, g)
}

// hasAddressBook: an IMAP/JMAP mailbox whose address book was found.
func (m *mailboxRow) hasAddressBook() bool {
	return m.ContactsSource != "" && m.ContactsSource != "none"
}

// moreAccess lists the grants beyond calendar and mailSettings this mailbox
// can have (Mailbox.grants.available) and has (.granted).
func (m *mailboxRow) moreAccess() (available, granted []string) {
	available, granted = []string{}, []string{}
	if m.SharedVia != "" {
		return // opened with another mailbox's sign-in
	}
	kind := provider.Kind(m.Provider)
	for _, g := range grantOrder[2:] {
		_, offered := grantScopes[kind][g]
		if kind == provider.KindIMAP || kind == provider.KindJMAP {
			offered = g == provider.GrantContacts && m.hasAddressBook()
		}
		if offered {
			available = append(available, g)
			if m.hasGrant(g) {
				granted = append(granted, g)
			}
		}
	}
	return
}

// apiMoreAccess fills Mailbox.grants, .contacts and .sharedVia.
func (m *mailboxRow) apiMoreAccess(out *Mailbox) {
	out.SharedVia = m.SharedVia
	av, gr := m.moreAccess()
	out.Grants = &MailboxGrants{Available: av, Granted: gr}
	if slices.Contains(gr, provider.GrantContacts) {
		out.Contacts = &MailboxContacts{Count: m.ContactsCount, SyncedAt: m.ContactsSyncedAt, Error: m.ContactsError}
	}
}

// dropGrants forgets the grants of a mailbox whose provider no longer allows
// them (a Microsoft refresh fell back to the mail scopes).
func (s *Service) dropGrants(ctx context.Context, userID, mailboxID string) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err == nil {
		err = s.setMailboxGrants(ctx, m, nil)
	}
	if err != nil {
		s.log.Warn("drop grants", "mailbox", mailboxID, "err", err)
	}
}

// fallbackSource refreshes with the grants' scopes and, when Microsoft says
// one of them is no longer consented (an admin withdrew it), with the mail
// scopes alone: losing a grant must not cost the mailbox its mail.
type fallbackSource struct {
	primary, fallback oauth2.TokenSource
	onFallback        func()
	usedFallback      bool
}

func (f *fallbackSource) Token() (*oauth2.Token, error) {
	if f.usedFallback {
		return f.fallback.Token()
	}
	t, err := f.primary.Token()
	var re *oauth2.RetrieveError
	if err == nil || !errors.As(err, &re) || !consentMissing(re) {
		return t, err
	}
	t, err = f.fallback.Token()
	if err == nil {
		f.usedFallback = true
		if f.onFallback != nil {
			f.onFallback()
		}
	}
	return t, err
}

// consentMissing: Microsoft's answer when a named scope isn't consented
// (AADSTS65001) or no longer valid for the app.
func consentMissing(re *oauth2.RetrieveError) bool {
	d := re.ErrorDescription
	return re.ErrorCode == "consent_required" || re.ErrorCode == "invalid_scope" ||
		strings.Contains(d, "AADSTS65001") || strings.Contains(d, "AADSTS70011") || strings.Contains(d, "AADSTS650057")
}

// grantState is the protocol Mailbox.calendar / mailSettings value:
// "connected" when granted, "available" for Google and Microsoft mailboxes
// (a "Connect" button can ask), "" for others (IMAP, JMAP).
func (m *mailboxRow) grantState(g string) string {
	if !grantsPossible(provider.Kind(m.Provider)) {
		return ""
	}
	if m.hasGrant(g) {
		return "connected"
	}
	return "available"
}

// tokenHasScope: the token response lists the scope. Graph may answer with
// short names ("Calendars.ReadWrite"); without a list, what was asked for
// counts as granted.
func tokenHasScope(tok *oauth2.Token, want string) bool {
	granted, ok := tok.Extra("scope").(string)
	if !ok || strings.TrimSpace(granted) == "" {
		return true
	}
	short := want
	if i := strings.LastIndexByte(want, '/'); i >= 0 && strings.HasPrefix(want, "https://graph.microsoft.com/") {
		short = want[i+1:]
	}
	for _, sc := range strings.Fields(granted) {
		if strings.EqualFold(sc, want) || strings.EqualFold(sc, short) {
			return true
		}
	}
	return false
}

// tokenGrants keeps the candidate grants whose scopes the token has.
func tokenGrants(kind provider.Kind, tok *oauth2.Token, candidates []string) []string {
	var out []string
	for _, g := range cleanGrants(candidates) {
		scopes := grantScopes[kind][g]
		ok := len(scopes) > 0
		for _, sc := range scopes {
			if !tokenHasScope(tok, sc) {
				ok = false
			}
		}
		if ok {
			out = append(out, g)
		}
	}
	return out
}

// setMailboxGrants records the mailbox's grants. A change bumps
// creds_version so the worker rebuilds the adapter (a Microsoft token
// source asks for the new scope list) and updated_at so device engines
// re-read the vault entry (its scopes) — and emits the mailbox.
func (s *Service) setMailboxGrants(ctx context.Context, m *mailboxRow, grants []string) error {
	grants = cleanGrants(grants)
	if slices.Equal(grants, cleanGrants(m.Grants)) {
		return nil
	}
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET oauth_grants = ?, creds_version = creds_version + 1, updated_at = ? WHERE id = ?`,
			strings.Join(grants, " "), store.Now(), m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
	if err != nil {
		return err
	}
	m.Grants = grants
	s.getWorker(m.ID, m.UserID).wake()
	return nil
}

// MailboxGrants returns the extra OAuth grants of a mailbox
// (provider.GrantCalendar, provider.GrantMailSettings) and whether the
// mailbox can have them at all (a Google or Microsoft OAuth mailbox). Other
// Hub code (out-of-office, server filters, invites) asks it before calling
// the provider, to answer "needs permission" without a round trip.
func (s *Service) MailboxGrants(ctx context.Context, userID, mailboxID string) (grants []string, possible bool, err error) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return nil, false, err
	}
	return append([]string(nil), m.Grants...), grantsPossible(provider.Kind(m.Provider)), nil
}

// HasMailboxGrant reports whether the mailbox granted g (a "calendar" or
// "mailSettings" grant).
func (s *Service) HasMailboxGrant(ctx context.Context, userID, mailboxID, g string) bool {
	grants, _, err := s.MailboxGrants(ctx, userID, mailboxID)
	return err == nil && slices.Contains(grants, g)
}

// grantsOfScopes names the grants whose scopes are all in scopes.
func grantsOfScopes(kind provider.Kind, scopes []string) []string {
	var out []string
	for g, gs := range grantScopes[kind] {
		ok := true
		for _, sc := range gs {
			if !slices.Contains(scopes, sc) {
				ok = false
			}
		}
		if ok {
			out = append(out, g)
		}
	}
	return cleanGrants(out)
}

// mirrorGrants are the grants a device engine records from the Hub's
// Mailbox payload ("connected" values).
func mirrorGrants(in Mailbox) []string {
	var out []string
	if in.Calendar == "connected" {
		out = append(out, provider.GrantCalendar)
	}
	if in.MailSettings == "connected" {
		out = append(out, provider.GrantMailSettings)
	}
	if in.Grants != nil {
		for _, g := range in.Grants.Granted {
			if validGrant(g) {
				out = append(out, g)
			}
		}
	}
	return cleanGrants(out)
}
