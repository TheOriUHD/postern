package mail

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/oauth2"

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
	},
	provider.KindMicrosoft: {
		provider.GrantCalendar:     {"https://graph.microsoft.com/Calendars.ReadWrite"},
		provider.GrantMailSettings: {"https://graph.microsoft.com/MailboxSettings.ReadWrite"},
	},
}

// grantsPossible: the provider kinds with extra grants (OAuth mailboxes).
func grantsPossible(kind provider.Kind) bool { return grantScopes[kind] != nil }

// cleanGrants keeps the known grant names, once each, sorted.
func cleanGrants(in []string) []string {
	var out []string
	for _, g := range in {
		g = strings.TrimSpace(g)
		if (g == provider.GrantCalendar || g == provider.GrantMailSettings) && !slices.Contains(out, g) {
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
func (m *mailboxRow) hasGrant(g string) bool { return slices.Contains(m.Grants, g) }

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
	return out
}
