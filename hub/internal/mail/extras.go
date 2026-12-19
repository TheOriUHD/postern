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

// Optional provider access (protocol Mailbox.extras). A Google or Microsoft
// mailbox gets an extra only when the person asks for it (POST
// /mailboxes/oauth/start {mailboxId, extras}): the consent then names the
// extra scopes next to the mail ones. What the sign-in really allows is
// recorded from the token response's `scope` (mail_mailboxes.oauth_scopes,
// also after refreshes that list it); refreshes ask only for the mail scopes
// plus the granted extras, so a mailbox that never opted in behaves exactly as
// before. IMAP/JMAP mailboxes need no consent: "contacts" is available and
// granted when the Hub found an address book for the mailbox's password
// (contacts_source, see pcontacts.go).

const (
	extraContacts   = "contacts"
	extraCloudFiles = "cloudFiles"
	extraShared     = "sharedMailboxes"
)

const graphScope = "https://graph.microsoft.com/"

// extraScopes are the OAuth scopes of each extra, per provider.
var extraScopes = map[provider.Kind]map[string][]string{
	provider.KindGmail: {
		extraContacts:   {"https://www.googleapis.com/auth/contacts.readonly", "https://www.googleapis.com/auth/contacts.other.readonly"},
		extraCloudFiles: {"https://www.googleapis.com/auth/drive.file"},
	},
	provider.KindMicrosoft: {
		extraContacts:   {graphScope + "Contacts.Read"},
		extraCloudFiles: {graphScope + "Files.ReadWrite"},
		extraShared:     {graphScope + "Mail.ReadWrite.Shared", graphScope + "Mail.Send.Shared"},
	},
}

// extraOrder is the order extras are listed in.
var extraOrder = []string{extraContacts, extraCloudFiles, extraShared}

// availableExtras: what this mailbox's provider offers and the Hub can ask for.
func (m *mailboxRow) availableExtras() []string {
	if m.SharedVia != "" {
		return []string{} // opened with another mailbox's sign-in
	}
	switch provider.Kind(m.Provider) {
	case provider.KindGmail, provider.KindMicrosoft:
		var out []string
		for _, x := range extraOrder {
			if _, ok := extraScopes[provider.Kind(m.Provider)][x]; ok {
				out = append(out, x)
			}
		}
		return out
	case provider.KindIMAP, provider.KindJMAP:
		if m.hasAddressBook() {
			return []string{extraContacts}
		}
	}
	return []string{}
}

// hasAddressBook: an IMAP/JMAP mailbox whose address book was found.
func (m *mailboxRow) hasAddressBook() bool {
	return m.ContactsSource != "" && m.ContactsSource != "none"
}

// grantedExtras: what the mailbox's sign-in allows today.
func (m *mailboxRow) grantedExtras() []string {
	out := []string{}
	switch provider.Kind(m.Provider) {
	case provider.KindGmail, provider.KindMicrosoft:
		if m.SharedVia != "" {
			return out
		}
		for _, x := range m.availableExtras() {
			if scopesGranted(m.OAuthScopes, extraScopes[provider.Kind(m.Provider)][x]) {
				out = append(out, x)
			}
		}
	case provider.KindIMAP, provider.KindJMAP:
		if m.hasAddressBook() {
			out = append(out, extraContacts)
		}
	}
	return out
}

func (m *mailboxRow) hasExtra(x string) bool { return slices.Contains(m.grantedExtras(), x) }

// normScope compares Graph scopes with and without the resource prefix
// (Microsoft's token response lists "Contacts.Read").
func normScope(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.TrimPrefix(s, strings.ToLower(graphScope))
}

// scopesGranted: every one of want is in the space-separated granted list.
func scopesGranted(granted string, want []string) bool {
	if granted == "" || len(want) == 0 {
		return false
	}
	have := map[string]bool{}
	for _, g := range strings.Fields(granted) {
		have[normScope(g)] = true
	}
	for _, w := range want {
		if !have[normScope(w)] {
			return false
		}
	}
	return true
}

// scopesForExtras lists the OAuth scopes of extras (unknown ones skipped).
func scopesForExtras(kind provider.Kind, extras []string) []string {
	var out []string
	for _, x := range extraOrder {
		if slices.Contains(extras, x) {
			out = append(out, extraScopes[kind][x]...)
		}
	}
	return out
}

// validExtras checks requested extras against the provider's list.
func validExtras(kind provider.Kind, extras []string) ([]string, error) {
	var out []string
	for _, x := range extras {
		if _, ok := extraScopes[kind][x]; !ok {
			return nil, httpx.BadRequest("This provider doesn't offer %q.", x)
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, nil
}

// apiExtras fills Mailbox.extras, .contacts and .sharedVia.
func (m *mailboxRow) apiExtras(out *Mailbox) {
	out.SharedVia = m.SharedVia
	out.Extras = &MailboxExtras{Available: nonNil(m.availableExtras()), Granted: m.grantedExtras()}
	if slices.Contains(out.Extras.Granted, extraContacts) {
		out.Contacts = &MailboxContacts{Count: m.ContactsCount, SyncedAt: m.ContactsSyncedAt, Error: m.ContactsError}
	}
}

// tokenScopes is the token response's scope list ("" when it has none).
func tokenScopes(tok *oauth2.Token) string {
	if tok == nil {
		return ""
	}
	s, _ := tok.Extra("scope").(string)
	return strings.Join(strings.Fields(s), " ")
}

// recordScopes stores the scopes a refreshed token lists; a change is emitted
// (granted extras may have changed) and a newly granted address book is read.
func (s *Service) recordScopes(ctx context.Context, userID, mailboxID, scopes string) {
	if scopes == "" {
		return
	}
	var before *mailboxRow
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		m, err := s.loadMailbox(ctx, tx, userID, mailboxID)
		if err != nil {
			return err
		}
		if m.OAuthScopes == scopes {
			return errUnchanged
		}
		before = m
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET oauth_scopes = ? WHERE id = ?`, scopes, mailboxID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, userID, mailboxID)
	})
	if err != nil {
		if !errors.Is(err, errUnchanged) {
			s.log.Warn("record granted scopes", "mailbox", mailboxID, "err", err)
		}
		return
	}
	after := *before
	after.OAuthScopes = scopes
	if after.hasExtra(extraContacts) && !before.hasExtra(extraContacts) {
		s.kickContactSync(mailboxID)
	}
}

var errUnchanged = errors.New("unchanged")

// msRefreshScopes: the scopes a Microsoft refresh asks for: the mail scopes
// and the granted extras (Graph tokens carry only the scopes named).
func msRefreshScopes(m *mailboxRow) []string {
	return append(append([]string(nil), microsoftScopes...), scopesForExtras(provider.KindMicrosoft, m.grantedExtras())...)
}

// fallbackSource refreshes with the extras' scopes and, when Microsoft says
// one of them is no longer consented (an admin withdrew it), with the mail
// scopes alone: losing an extra must not cost the mailbox its mail.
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
