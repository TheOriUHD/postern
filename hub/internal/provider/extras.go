package provider

import (
	"context"
	"errors"
	"time"
)

// Optional provider features beyond mail sync (batches 2I and 2J): the
// mailbox's out-of-office responder, its server-side filters and its
// calendar. Adapters implement the interfaces they can; callers type-assert
// on the Adapter they get from Core.WithAdapter.

// ErrNeedsPermission: the provider refused because the OAuth grant lacks a
// scope (Gmail 403 insufficientPermissions, Graph 403 ErrorAccessDenied).
// Callers answer with needsPermission and offer the matching grant.
var ErrNeedsPermission = errors.New("provider: this needs an extra permission")

// The existing ErrNotSupported (provider.go) also means "this mailbox can't
// do it" here (no ManageSieve, no JMAP capability, ...): callers fall back
// (the Hub out-of-office) or say so.

// Extra OAuth grants a mailbox may have on top of mail access
// (protocol OAuthStartRequest.grants).
const (
	GrantCalendar     = "calendar"
	GrantMailSettings = "mailSettings"
	// Provider contacts (and Google's "other contacts"), read only.
	GrantContacts = "contacts"
	// A Drive / OneDrive folder for large attachments sent as links.
	GrantCloudFiles = "cloudFiles"
	// Microsoft shared and delegated mailboxes.
	GrantShared = "sharedMailboxes"
)

// Vacation is a provider's out-of-office responder (protocol OutOfOffice).
type Vacation struct {
	Enabled bool
	// Start, End: the range (zero = open).
	Start, End      time.Time
	Subject         string
	Message         string // plain text
	ExternalMessage string // Graph: text for senders outside the organisation ("" = Message)
	ContactsOnly    bool   // Gmail restrictToContacts; Graph externalAudience none
}

// VacationResponder reads and changes the provider's own out-of-office
// responder. Via names it for the protocol ("gmail", "graph", "jmap",
// "sieve"). Implementations return ErrNotSupported when this mailbox has
// none (the Hub then answers itself) and ErrNeedsPermission for a missing
// scope.
type VacationResponder interface {
	VacationVia() string
	GetVacation(ctx context.Context) (*Vacation, error)
	SetVacation(ctx context.Context, v Vacation) error
}

// ServerFilter is one provider-side filter (read-only display).
type ServerFilter struct {
	ID      string
	Name    string
	Summary string // one line: "From boss@x.com → label Work, skip Inbox"
	Enabled bool
}

// ServerFilterLister lists the mailbox's own server filters. Source names
// them for the protocol ("gmail", "graph", "jmap", "sieve"); manageURL is
// where the user changes them ("" = none known).
type ServerFilterLister interface {
	ServerFilters(ctx context.Context) (source string, filters []ServerFilter, manageURL string, err error)
}
