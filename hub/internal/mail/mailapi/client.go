package mailapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"postern/hub/internal/provider"
)

// Direct mode (docs/dev/DIRECT-MODE.md): the same mail engine runs on the Hub
// (ModeHub) and on each device (ModeClient). These types connect mail-core to
// the client-mode runtime in internal/clientmode.

// Mode selects how the mail subsystem behaves.
type Mode int

const (
	// ModeHub is the server: authoritative control plane, rules, notifications,
	// scheduler, watch/full mail sync per user.
	ModeHub Mode = iota
	// ModeClient is a device engine: one user, direct full mail sync, control
	// plane mirrored from the Hub, no rules/notifications/scheduler.
	ModeClient
)

// Options configure the mail subsystem (mail.NewWithOptions).
type Options struct {
	Mode Mode
	// Control performs Hub-owned writes on the user's behalf (ModeClient only).
	Control ControlPlane
	// Credentials builds adapter configs from vault entries (ModeClient only).
	Credentials CredentialSource
}

// Mark mirrors protocol Mark.
type Mark struct {
	ID              string `json:"id"`
	MessageIDHeader string `json:"messageIdHeader"`
	Pinned          bool   `json:"pinned"`
	Muted           bool   `json:"muted"`
	Screened        bool   `json:"screened"`
	NotifyReplies   bool   `json:"notifyReplies,omitempty"`
	SnoozedUntil    string `json:"snoozedUntil,omitempty"`
	FollowUpAt      string `json:"followUpAt,omitempty"`
	FollowUpSetAt   string `json:"followUpSetAt,omitempty"`
	// FlagColor / FlagDueAt: the colour (0–6) and due date of a flagged message.
	FlagColor *int   `json:"flagColor,omitempty"`
	FlagDueAt string `json:"flagDueAt,omitempty"`
	// Color (0–6) tints the conversation in the mail list (capability "threadColor").
	Color *int `json:"color,omitempty"`
	// ReceiptState: the answer to the message's read-receipt request ("sent" or "declined").
	ReceiptState string `json:"receiptState,omitempty"`
	// NudgeDismissed: the "no reply yet" suggestion for the conversation this message ends was dismissed.
	NudgeDismissed bool `json:"nudgeDismissed,omitempty"`
	// AICheck and MarkedSafe: Message.aiCheck and Message.markedSafe.
	AICheck    *AICheck `json:"aiCheck,omitempty"`
	MarkedSafe bool     `json:"markedSafe,omitempty"`
	UpdatedAt  string   `json:"updatedAt"`
}

// MarkUpdate mirrors protocol MarkUpdate. Nil pointer = unchanged. For
// SnoozedUntil/FollowUpAt a non-nil pointer to "" clears the value.
type MarkUpdate struct {
	MessageIDHeaders []string `json:"messageIdHeaders"`
	Pinned           *bool    `json:"pinned,omitempty"`
	Muted            *bool    `json:"muted,omitempty"`
	Screened         *bool    `json:"screened,omitempty"`
	NotifyReplies    *bool    `json:"notifyReplies,omitempty"`
	SnoozedUntil     *string  `json:"snoozedUntil,omitempty"`
	FollowUpAt       *string  `json:"followUpAt,omitempty"`
	// FlagColor / FlagDueAt: absent = unchanged, null clears.
	FlagColor OptInt    `json:"flagColor,omitzero"`
	FlagDueAt OptString `json:"flagDueAt,omitzero"`
	// Color: absent = unchanged, null clears.
	Color OptInt `json:"color,omitzero"`
	// ReceiptState ("", "sent", "declined") and NudgeDismissed: nil = unchanged.
	ReceiptState   *string `json:"receiptState,omitempty"`
	NudgeDismissed *bool   `json:"nudgeDismissed,omitempty"`
	// AICheck: absent = unchanged, null clears.
	AICheck    OptAICheck `json:"aiCheck,omitzero"`
	MarkedSafe *bool      `json:"markedSafe,omitempty"`
}

// OptAICheck is an optional AICheck: Set with a nil V clears it.
type OptAICheck struct {
	Set bool
	V   *AICheck
}

func (o *OptAICheck) UnmarshalJSON(b []byte) error {
	o.Set, o.V = true, nil
	return json.Unmarshal(b, &o.V)
}

func (o OptAICheck) MarshalJSON() ([]byte, error) { return json.Marshal(o.V) }

// Sender mirrors protocol Sender.
type Sender struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	VIP         bool   `json:"vip"`
	Blocked     bool   `json:"blocked"`
	AllowImages bool   `json:"allowImages"`
	Screening   string `json:"screening"`
	// NotSpam: the user took mail of this sender out of Spam (notspam.go).
	NotSpam   bool   `json:"notSpam,omitempty"`
	UpdatedAt string `json:"updatedAt"`
}

// SenderUpdate mirrors protocol SenderUpdate.
type SenderUpdate struct {
	Email       string  `json:"email"`
	VIP         *bool   `json:"vip,omitempty"`
	Blocked     *bool   `json:"blocked,omitempty"`
	AllowImages *bool   `json:"allowImages,omitempty"`
	Screening   *string `json:"screening,omitempty"`
	NotSpam     *bool   `json:"notSpam,omitempty"`
}

// FolderPref mirrors protocol FolderPref.
type FolderPref struct {
	ID        string `json:"id"`
	MailboxID string `json:"mailboxId"`
	Favorite  bool   `json:"favorite"`
	Hidden    bool   `json:"hidden"`
	SortOrder int    `json:"sortOrder"`
	Color     string `json:"color,omitempty"`
	Notify    bool   `json:"notify,omitempty"`
}

// ControlPlane is implemented by clientmode (it talks to the Hub). mail-core
// in ModeClient calls it for writes the Hub owns.
type ControlPlane interface {
	PutMarks(ctx context.Context, updates []MarkUpdate) ([]Mark, error)
	PutSender(ctx context.Context, update SenderUpdate) (Sender, error)
	// Upload stores a file in the Hub's uploads (forwarding original attachments).
	Upload(ctx context.Context, filename, contentType string, r io.Reader) (Upload, error)
	// HubJSON calls a Hub API endpoint with the device token (e.g. AI with content).
	HubJSON(ctx context.Context, method, path string, body, out any) error
}

// CredentialSource is implemented by clientmode: it turns the Hub vault entry
// for a mailbox into a ready adapter config (OAuth token sources included).
type CredentialSource interface {
	MailboxConfig(ctx context.Context, mailboxID string) (provider.Config, error)
}

// Mirror is implemented by mail-core (ModeClient): clientmode applies Hub
// change-feed entries for mail-owned control-plane entities with it.
type Mirror interface {
	// ApplyControl applies one Hub change. Entities: mailbox (config only; the
	// engine then asks CredentialSource), identity, space, tag, split,
	// folderPref, mark, sender. op is "upsert" or "delete"; data is the
	// protocol JSON. It must emit the matching local change-log entries
	// (including thread upserts when marks change thread state).
	ApplyControl(ctx context.Context, userID, entity, op, id string, data json.RawMessage) error
	// ReplaceControl replaces every mirrored entity of the given kinds with the
	// snapshot (after a Hub bootstrap). Keys are bootstrap keys ("mailboxes",
	// "identities", "spaces", "tags", "splits", "folderPrefs", "marks", "senders").
	ReplaceControl(ctx context.Context, userID string, snapshot map[string]json.RawMessage) error
}

// ─── offline-first devices (DIRECT-MODE.md §11) ───

// ErrQueued is returned by ControlPlane writes when the Hub is unreachable
// (or earlier writes still wait): the engine stored the request and replays
// it later. The caller applies the change to its local copy itself.
var ErrQueued = errors.New("mailapi: the Hub is unreachable; the change was queued")

// HubStatus is optionally implemented by a ControlPlane: how long the Hub
// has been unreachable (0 while it is reachable). mail-core runs rules and
// notifications itself only while the Hub is away (§11.3).
type HubStatus interface {
	HubUnreachableFor() time.Duration
}

// RulesSource is optionally implemented by a ControlPlane: the user's rules
// as mirrored from the Hub (device engines run them while the Hub is away).
type RulesSource interface {
	MirroredRules(ctx context.Context) ([]Rule, error)
}

// LocalSendObserver is optionally implemented by a ControlPlane: compose
// reports a message the device engine sent from its local outbox, so the
// engine deletes the Hub's draft (write-behind).
type LocalSendObserver interface {
	LocalSent(ctx context.Context, userID, draftID string)
}

// UploadFetcher is optionally implemented by a ControlPlane: downloads a Hub
// upload (draft attachment) so a device can send it itself.
type UploadFetcher interface {
	FetchUpload(ctx context.Context, uploadID string) (Upload, io.ReadCloser, error)
}

// SentLookup is optionally implemented by Core: whether a message with this
// Message-ID was already sent (this engine's sent log, or a copy of it in
// the mail it has). Send executors skip such items (exactly-once handoffs).
type SentLookup interface {
	MessageSent(ctx context.Context, userID, messageIDHeader string) bool
}
