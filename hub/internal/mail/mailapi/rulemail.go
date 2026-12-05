package mailapi

import (
	"context"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Rules phase B (docs/dev/rules/PHASE-B.md): custody store and the outbound
// queue for rule mail. JSON tags mirror packages/protocol (RuleCustodyItem,
// RuleOutboundItem, ...).

// Custody kinds (protocol RuleCustodyKind).
const (
	CustodyRedirectSource = "redirect_source" // the original of a redirect (kept for the retention period)
	CustodyCapture        = "capture"         // captured mail (kept until deleted)
	CustodyDeleted        = "deleted"         // a permanent delete (kept for the retention period)
	CustodyOutgoing       = "outgoing"        // the original a forward is built from (kept for the retention period)
)

// RuleCustodyItem is protocol RuleCustodyItem.
type RuleCustodyItem struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	MailboxID        string  `json:"mailboxId"`
	RuleID           string  `json:"ruleId,omitempty"`
	RuleName         string  `json:"ruleName,omitempty"`
	MessageIDHeader  string  `json:"messageIdHeader,omitempty"`
	Subject          string  `json:"subject"`
	From             Address `json:"from"`
	ReceivedAt       string  `json:"receivedAt,omitempty"`
	Size             int64   `json:"size"`
	OriginalFolderID string  `json:"originalFolderId,omitempty"`
	CreatedAt        string  `json:"createdAt"`
	ExpiresAt        string  `json:"expiresAt,omitempty"`
	RestoredAt       string  `json:"restoredAt,omitempty"`
}

// RuleCustodyAttachment is one attachment of RuleCustodyDetail.
type RuleCustodyAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// RuleCustodyDetail is protocol RuleCustodyDetail.
type RuleCustodyDetail struct {
	RuleCustodyItem
	To          []Address               `json:"to"`
	Cc          []Address               `json:"cc"`
	Text        string                  `json:"text"`
	HTML        string                  `json:"html,omitempty"`
	Attachments []RuleCustodyAttachment `json:"attachments"`
}

// Outbound stages (protocol RuleOutboundStage). Phase B adds "pending"
// before custody_saved (the row exists, the copy is not saved yet); the API
// shows it as custody_saved with status "waiting".
const (
	StagePending       = "pending"
	StageCustodySaved  = "custody_saved"
	StageSourceRemoved = "source_removed"
	StageQueued        = "queued"
	StageSent          = "sent"
	StageDone          = "done"
)

// Outbound statuses (protocol RuleOutboundStatus).
const (
	OutboundWaiting        = "waiting"
	OutboundSending        = "sending"
	OutboundPaused         = "paused"
	OutboundNeedsAttention = "needs_attention"
	OutboundSent           = "sent"
	OutboundRestored       = "restored"
)

// RuleOutboundBounce is a bounce matched to a queue item.
type RuleOutboundBounce struct {
	At     string `json:"at"`
	Reason string `json:"reason"`
}

// RuleOutboundItem is protocol RuleOutboundItem.
type RuleOutboundItem struct {
	ID            string              `json:"id"`
	Kind          string              `json:"kind"` // redirect | forward | reply (always listed) | capture | delete | copy (while needs_attention)
	MailboxID     string              `json:"mailboxId"`
	RuleID        string              `json:"ruleId,omitempty"`
	RuleName      string              `json:"ruleName,omitempty"`
	Stage         string              `json:"stage"`
	Status        string              `json:"status"`
	To            []string            `json:"to"`
	Subject       string              `json:"subject"`
	Attempts      int                 `json:"attempts"`
	NextAttemptAt string              `json:"nextAttemptAt,omitempty"`
	ErrorClass    string              `json:"errorClass,omitempty"` // temporary | auth | rejected | limit | breaker | unconfirmed
	Error         string              `json:"error,omitempty"`
	CustodyID     string              `json:"custodyId,omitempty"`
	Bounce        *RuleOutboundBounce `json:"bounce,omitempty"`
	CreatedAt     string              `json:"createdAt"`
	UpdatedAt     string              `json:"updatedAt"`
}

// RuleOutboundList is protocol RuleOutboundList.
type RuleOutboundList struct {
	Items      []RuleOutboundItem `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
	Attention  int                `json:"attention"`
}

// ImportOptions is the state of a message put (back) into a folder.
type ImportOptions struct {
	Seen, Flagged, Answered bool
	Received                time.Time // zero = now
}

// RuleMail is implemented by mail-core (Hub) for the rule steps that keep,
// remove, copy, restore and send mail (phase B). Automation finds it with a
// type assertion on Core; without it those steps are not available.
type RuleMail interface {
	// MessageSource returns the complete original message (RFC 5322 bytes),
	// downloading it whole when the stored copy lacks large parts.
	// ErrNotFound when the message is gone locally.
	MessageSource(ctx context.Context, userID, messageID string) ([]byte, error)
	// RemoveMessages deletes messages for good: they disappear locally at
	// once and the action pipeline deletes them at the provider (durable,
	// retried, adapter-native: Gmail API delete, Graph delete, IMAP expunge,
	// JMAP destroy). Idempotent for commandID; missing messages are skipped.
	// then (optional) runs inside the same transaction: the caller's own
	// state change commits if and only if the removal was queued.
	RemoveMessages(ctx context.Context, userID, commandID string, messageIDs []string, then func(tx *store.Tx) error) error
	// ImportMessage stores raw in a folder of a mailbox (folderID "" = the
	// inbox; a folder that no longer exists falls back to the inbox) and
	// schedules a sync so it shows up.
	ImportMessage(ctx context.Context, userID, mailboxID, folderID string, raw []byte, opt ImportOptions) error
	// CopyMessage copies a message into another folder of its mailbox (a
	// label on label providers, an import of the original elsewhere).
	CopyMessage(ctx context.Context, userID, messageID, folderID string) error
	// MessagesByHeader returns local messages of a mailbox with this
	// Message-ID (without angle brackets), e.g. the provider's Sent copy.
	MessagesByHeader(ctx context.Context, userID, mailboxID, messageIDHeader string) ([]string, error)
	// FindSentCopies asks the provider, at the time of the call, for the
	// copies of a sent message in the mailbox's Sent folder (and copies
	// still waiting to be submitted). It returns the Sent folder's remote id
	// ("" when the mailbox has none). provider.ErrNotSupported (wrapped) when
	// the provider cannot look it up.
	FindSentCopies(ctx context.Context, userID, mailboxID, messageIDHeader string) (sentFolderRemoteID string, copies []provider.SentMatch, err error)
	// MailboxHealth reports whether the mailbox works now (connected, not
	// waiting for a sign-in, not paused) and when it last finished a sync.
	MailboxHealth(ctx context.Context, userID, mailboxID string) (healthy bool, lastSync time.Time)
}
