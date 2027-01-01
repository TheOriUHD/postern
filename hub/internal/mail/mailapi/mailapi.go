package mailapi

import (
	"context"
	"errors"
	"io"
	"net/textproto"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/provider"
)

// ErrNotFound is returned by Core lookups for missing (or other users') resources.
var ErrNotFound = errors.New("mailapi: not found")

// Content is the decoded content of a stored message.
type Content struct {
	Message      Message
	Text         string // plain text body (derived from HTML when the message has no text part)
	HTML         string // sanitized HTML with remote content BLOCKED (safe for quoting)
	Headers      textproto.MIMEHeader
	ICS          string // raw text/calendar part if present
	MailboxEmail string
}

// AttachmentMeta describes an attachment opened via Core.OpenAttachment.
type AttachmentMeta struct {
	Filename    string
	ContentType string
	Size        int64
	ContentID   string
	Inline      bool
}

// SentInfo is reported by compose after a message was handed to the provider.
type SentInfo struct {
	MailboxID          string
	IdentityID         string
	MessageIDHeader    string // without angle brackets
	InReplyToMessageID string // our Message ID being replied to, if any ("" otherwise)
	ForwardOfMessageID string
	ThreadID           string // our thread ID if known (replies)
	To, Cc, Bcc        []Address
	Subject            string
	SentAt             time.Time
	FollowUpAt         *time.Time // remind if no reply by then
	SentRef            *provider.MessageRef
}

// Core is implemented by mail-core and used by mail/compose and
// mail/automation. All methods scope by userID; resources of other users
// yield ErrNotFound.
type Core interface {
	// Identities.
	Identity(ctx context.Context, userID, identityID string) (Identity, error)
	Identities(ctx context.Context, userID string) ([]Identity, error)

	// Messages & threads.
	Message(ctx context.Context, userID, messageID string) (Message, error)
	// MessageContent fetches the body from the provider if it is not cached.
	MessageContent(ctx context.Context, userID, messageID string) (*Content, error)
	// ForwardContent also keeps remote image URLs, inert until the forward or reply is sent.
	ForwardContent(ctx context.Context, userID, messageID string) (*Content, error)
	OpenAttachment(ctx context.Context, userID, attachmentID string) (io.ReadCloser, AttachmentMeta, error)
	ThreadDetail(ctx context.Context, userID, threadID string) (ThreadDetail, error)
	// SetInviteStatus records the user's RSVP on a message's calendar invite.
	SetInviteStatus(ctx context.Context, userID, messageID, status string) error

	// FolderByRole returns the folder with the given role in a mailbox.
	FolderByRole(ctx context.Context, userID, mailboxID string, role provider.FolderRole) (folderID, remoteID string, err error)
	// MailboxEmail returns the primary address of a mailbox.
	MailboxEmail(ctx context.Context, userID, mailboxID string) (string, error)

	// WithAdapter runs fn with the mailbox's connected adapter, serialized with
	// the mailbox's sync and action pipeline. Keep fn short (one Send).
	WithAdapter(ctx context.Context, userID, mailboxID string, fn func(a provider.Adapter, caps provider.Caps) error) error

	// Exec applies commands exactly like POST /api/v1/commands (used by rules).
	Exec(ctx context.Context, userID, deviceID string, cmds []Command) ([]CommandResult, error)

	// OnSent records a sent message: marks the replied-to message answered
	// (locally and at the provider), updates contacts (sentCount, known
	// senders for remote images/screener) and schedules the follow-up.
	OnSent(ctx context.Context, userID string, info SentInfo) error

	// MatchMessage reports whether a stored message matches a search query.
	MatchMessage(ctx context.Context, userID, query, messageID string) (bool, error)
	// SearchThreads runs a search query over existing mail (rules test/apply).
	SearchThreads(ctx context.Context, userID, query string, mailboxIDs []string, limit int) (total int, threads []ThreadSummary, messageIDs []string, err error)
	// RuleMessages loads messages with their stored headers for the rule
	// matcher in one pass (missing ids are left out; order not guaranteed).
	RuleMessages(ctx context.Context, userID string, messageIDs []string) ([]RuleMessage, error)
	// RecentMessageIDs returns the newest received messages (not drafts, not
	// sent by the user, not in Trash or Spam), newest first, optionally
	// scoped to mailboxes (rules "test against recent mail" and apply).
	RecentMessageIDs(ctx context.Context, userID string, mailboxIDs []string, limit int) ([]string, error)

	// Notify delivers a notification through the platform.
	Notify(ctx context.Context, n core.Notification)
}

// RuleOutcome is what automation decided for one new message.
type RuleOutcome struct {
	Notify   string // "" (default logic) | "always" | "never"
	Category string // "" or an InboxCategory override
	Matched  []string
}

// Automation is implemented by mail/automation and called by mail-core.
type Automation interface {
	// OnNewMessages is called after newly arrived (not historical backfill)
	// messages are committed and before notifications are decided. It applies
	// rule actions (via Core.Exec) and returns per-message outcomes keyed by
	// message ID.
	OnNewMessages(ctx context.Context, userID string, messageIDs []string) (map[string]RuleOutcome, error)
}

// CommandHandler handles command types owned outside mail-core
// ("thread.unsubscribe", "invite.respond"). mail-core routes those types to
// the registered handler and returns its data in the CommandResult.
type CommandHandler interface {
	HandleCommand(ctx context.Context, userID string, cmd Command) (data any, err error)
}
