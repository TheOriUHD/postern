// Package core defines the small contracts shared between the Hub's
// subsystems (platform, mail, providers) so they can be built independently.
// It must stay dependency-free (standard library only).
package core

import (
	"context"
	"net/http"
	"net/mail"
	"sync"
	"time"
)

// Address is an email address with an optional display name.
type Address struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

// String formats the address for a message header.
func (a Address) String() string {
	return (&mail.Address{Name: a.Name, Address: a.Email}).String()
}

// Roles.
const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

// Client kinds (protocol ClientKind).
const (
	ClientWeb     = "web"
	ClientDesktop = "desktop"
	ClientIOS     = "ios"
	ClientAndroid = "android"
	// ClientWatchOS is a companion device (Apple Watch) signed in through its
	// phone (POST /api/v1/devices/current/companions), never by itself: bearer
	// token, no credentials vault, signed out with its parent device.
	ClientWatchOS = "watchos"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID    string
	DeviceID  string
	SessionID string
	Role      string // RoleAdmin | RoleMember
	Client    string // Client* constant
	ViaCookie bool   // authenticated by the web session cookie (CSRF rules apply)
	// AuthAt is when the user last proved a credential (password, passkey,
	// SSO, TOTP) on this session; zero when never. Sensitive changes accept
	// a recent AuthAt instead of the password.
	AuthAt time.Time
	// Trusted: the session may read the mailbox credentials vault (signed in
	// with a credential, or approved by a recently authenticated session).
	Trusted bool
	// CreatedAt: when this session was created (the sign-in that started it).
	CreatedAt time.Time
}

// ReadsThroughHub reports a session of an app that gets its mail from the Hub:
// the web app (a browser cookie) or the watch app. Their use keeps the Hub's
// full copy of the user's mail (DIRECT-MODE.md §7).
func (p *Principal) ReadsThroughHub() bool {
	return p.ViaCookie || p.Client == ClientWatchOS
}

// IsAdmin reports whether the principal is a Hub administrator.
func (p *Principal) IsAdmin() bool { return p != nil && p.Role == RoleAdmin }

// Authenticator resolves the caller of an HTTP request. It returns (nil, nil)
// for anonymous requests and an error only for credentials that are present
// but invalid, expired or revoked (the request then fails with 401).
type Authenticator interface {
	Authenticate(r *http.Request) (*Principal, error)
}

// NotificationKind classifies user-facing notifications.
type NotificationKind string

const (
	NotifyMail     NotificationKind = "mail"     // new message worth notifying about
	NotifyFollowUp NotificationKind = "followup" // follow-up reminder fired
	NotifySnooze   NotificationKind = "snooze"   // snoozed thread returned to the inbox
	NotifySendFail NotificationKind = "sendFailed"
	NotifySystem   NotificationKind = "system" // e.g. mailbox needs re-authentication
)

// Notification is delivered to a user's devices (WebSocket, Web Push, relay).
type Notification struct {
	ID        string
	UserID    string
	Kind      NotificationKind
	ThreadID  string
	MessageID string
	// MessageIDHeader is the Message-ID header (without <>) so device engines,
	// whose IDs differ, can resolve the thread locally (direct mode).
	MessageIDHeader string
	MailboxID       string
	From            Address
	Title           string // short title; for mail usually the sender name
	Subject         string
	Snippet         string
	At              time.Time
	// Badge is the number the app icon shows after this notification (the
	// inbox's unread conversations), nil when the Hub doesn't know it.
	Badge *int
	// Sound is the mailbox's notification sound (protocol MailboxSound, ""
	// = "default").
	Sound string
	// Count > 0 marks a summary of that many new messages that got no
	// notification of their own.
	Count int
}

// Notifier fans notifications out to devices. Implementations must not block
// for long; delivery failures are logged, not returned.
type Notifier interface {
	Notify(ctx context.Context, n Notification)
}

// Badger sets the app icon's number on phones without a notification. A
// Notifier may implement it.
type Badger interface {
	BadgeUsers(ctx context.Context) ([]string, error)
	PushBadge(ctx context.Context, userID string, n int) bool
}

// SettingsReader gives other subsystems read access to user settings.
type SettingsReader interface {
	// AccountSetting decodes the user's account-scope setting key into dst,
	// falling back to the protocol default. found is false if the key is
	// unknown and has no default.
	AccountSetting(ctx context.Context, userID, key string, dst any) (found bool, err error)
}

// ActivityReader reports how a user is using the Hub (implemented by platform).
// mail-core uses it to decide between watch mode and full mode (DIRECT-MODE.md §7).
type ActivityReader interface {
	// LastWebActivity is the last time the user read mail through the Hub: from
	// a browser session (the web app) or the watch app. Zero if never.
	LastWebActivity(ctx context.Context, userID string) (time.Time, error)
}

// Hooks lets subsystems react to lifecycle events owned by other subsystems.
type Hooks struct {
	mu          sync.Mutex
	userDeleted []func(ctx context.Context, userID string) error
}

// OnUserDeleted registers fn to run when a user is deleted (before the user
// row is removed). Use it to delete the user's data and blobs.
func (h *Hooks) OnUserDeleted(fn func(ctx context.Context, userID string) error) {
	h.mu.Lock()
	h.userDeleted = append(h.userDeleted, fn)
	h.mu.Unlock()
}

// UserDeleted runs all OnUserDeleted hooks, stopping at the first error.
func (h *Hooks) UserDeleted(ctx context.Context, userID string) error {
	h.mu.Lock()
	fns := append([]func(context.Context, string) error(nil), h.userDeleted...)
	h.mu.Unlock()
	for _, fn := range fns {
		if err := fn(ctx, userID); err != nil {
			return err
		}
	}
	return nil
}

// HostedPolicy is the plan of a hosted (Postern+) Hub: its limits and whether
// it is read-only. Deps.Hosted is nil on every other Hub.
type HostedPolicy interface {
	// ReadOnly: the subscription ended; sign-in, reading and export work,
	// syncing and sending wait.
	ReadOnly() bool
	// AllowMailbox returns an error (an *httpx.Error) when the Hub may not
	// get another mailbox; total is the number of mailboxes it has now.
	AllowMailbox(ctx context.Context, total int) error
}
