// Package mailapi holds the Go mirrors of the mail protocol types and the
// interfaces between the mail subsystem's parts:
//
//   - mail-core (package mail and its subpackages except compose/automation)
//     implements Core.
//   - mail/compose (drafts, uploads, sending, outbox, templates) and
//     mail/automation (rules, unsubscribe, calendar replies, AI) use Core and
//     implement Automation / CommandHandler.
//
// JSON tags MUST match packages/protocol/src/index.ts exactly. Slices that the
// protocol types as arrays must be non-nil when encoded (use the New* helpers
// or make([]T, 0)).
package mailapi

import (
	"encoding/json"
	"strings"

	"postern/hub/internal/core"
)

// Address is protocol Address.
type Address = core.Address

// Identity is protocol Identity.
type Identity struct {
	ID        string `json:"id"`
	MailboxID string `json:"mailboxId"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	// SignatureHTML is the signature for new mail (the one SignatureNewID
	// names; "" when none). Older clients read and write only this.
	SignatureHTML string `json:"signatureHtml"`
	ReplyTo       string `json:"replyTo,omitempty"`
	IsDefault     bool   `json:"isDefault"`
	SortOrder     int    `json:"sortOrder"`
	// Signatures are all of this address's signatures.
	Signatures []Signature `json:"signatures"`
	// SignatureNewID and SignatureReplyID name the signature for new mail
	// and for replies and forwards ("" = none).
	SignatureNewID   string `json:"signatureNewId"`
	SignatureReplyID string `json:"signatureReplyId"`
	// SignatureReplyHTML is the reply signature's HTML (derived).
	SignatureReplyHTML string `json:"signatureReplyHtml"`
	// SignaturePlacement: "above" (default) or "below" the quoted text in
	// replies and forwards.
	SignaturePlacement string `json:"signaturePlacement"`
	// Delegation: "sendAs" | "onBehalf" (Microsoft shared mailboxes); "" = own address.
	Delegation string `json:"delegation,omitempty"`

	// Default compose font (COMPOSE-HTML.md §4/§5): a font key ("" = the
	// app's default) and a size in px (0 = normal).
	ComposeFont     string `json:"composeFont,omitempty"`
	ComposeFontSize int    `json:"composeFontSize,omitempty"`
}

// Signature is one named signature of an identity.
type Signature struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	HTML string `json:"html"`
}

// LibrarySignature is protocol LibrarySignature: one entry of a person's
// signature library.
type LibrarySignature struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	HTML      string `json:"html"`
	SortOrder int    `json:"sortOrder"`
	UpdatedAt string `json:"updatedAt"`
}

// Placement values.
const (
	SignatureAbove = "above"
	SignatureBelow = "below"
)

// SignatureByID returns the signature with this id.
func (i *Identity) SignatureByID(id string) (Signature, bool) {
	for _, s := range i.Signatures {
		if s.ID == id && id != "" {
			return s, true
		}
	}
	return Signature{}, false
}

// NormalizeSignatures fills the derived fields and repairs references. An
// identity stored before there were several signatures (legacy) gets its
// one signature as "Signature", used for new mail and replies.
func (i *Identity) NormalizeSignatures(legacy bool) {
	if legacy {
		i.Signatures = nil
		i.SignatureNewID, i.SignatureReplyID = "", ""
		if strings.TrimSpace(i.SignatureHTML) != "" {
			i.Signatures = []Signature{{ID: "sig_main", Name: "Signature", HTML: i.SignatureHTML}}
			i.SignatureNewID, i.SignatureReplyID = "sig_main", "sig_main"
		}
	}
	if i.Signatures == nil {
		i.Signatures = []Signature{}
	}
	if _, ok := i.SignatureByID(i.SignatureNewID); !ok {
		i.SignatureNewID = ""
	}
	if _, ok := i.SignatureByID(i.SignatureReplyID); !ok {
		i.SignatureReplyID = ""
	}
	n, _ := i.SignatureByID(i.SignatureNewID)
	r, _ := i.SignatureByID(i.SignatureReplyID)
	i.SignatureHTML, i.SignatureReplyHTML = n.HTML, r.HTML
	if i.SignaturePlacement != SignatureBelow {
		i.SignaturePlacement = SignatureAbove
	}
}

// SignatureFor returns the signature HTML for new mail (replyMode "") or a
// reply or forward.
func (i *Identity) SignatureFor(replyMode string) string {
	if replyMode == "" {
		return i.SignatureHTML
	}
	return i.SignatureReplyHTML
}

// Attachment is protocol Attachment.
type Attachment struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Inline      bool   `json:"inline"`
	ContentID   string `json:"contentId,omitempty"`
	// SizeEstimated: the part was not downloaded yet; Size is an estimate.
	SizeEstimated bool `json:"sizeEstimated,omitempty"`
	// Message: the attachment is a message of its own (message/rfc822, an
	// .eml file); GET /api/v1/attachments/{id}/message opens it.
	Message bool `json:"message,omitempty"`
}

// SecurityWarning is protocol SecurityWarning.
type SecurityWarning struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// AICheck is protocol AiCheck.
type AICheck struct {
	Verdict   string `json:"verdict"` // legit | suspicious | dangerous
	Score     int    `json:"score"`
	Reason    string `json:"reason"`
	CheckedAt string `json:"checkedAt"`
}

// InviteAttendee is an attendee of a CalendarInvite.
type InviteAttendee struct {
	Name   string `json:"name,omitempty"`
	Email  string `json:"email"`
	Status string `json:"status"` // needs-action | accepted | tentative | declined
}

// CalendarInvite is protocol CalendarInvite.
type CalendarInvite struct {
	Method    string           `json:"method"`
	UID       string           `json:"uid"`
	Summary   string           `json:"summary"`
	Start     string           `json:"start"`
	End       string           `json:"end,omitempty"`
	AllDay    bool             `json:"allDay"`
	Location  string           `json:"location,omitempty"`
	Organizer *Address         `json:"organizer,omitempty"`
	Attendees []InviteAttendee `json:"attendees"`
	MyStatus  string           `json:"myStatus,omitempty"`
	// RecurrenceID: the invite is about one occurrence of a repeating event
	// (its original start, UTC).
	RecurrenceID string `json:"recurrenceId,omitempty"`
	Recurring    bool   `json:"recurring,omitempty"`
	RRule        string `json:"rrule,omitempty"`
	Description  string `json:"description,omitempty"`
	TimeZone     string `json:"timeZone,omitempty"`
	Counter      bool   `json:"counter,omitempty"`
	Sequence     int    `json:"-"`
}

// ListUnsubscribe is protocol Message.listUnsubscribe.
type ListUnsubscribe struct {
	URL      string `json:"url,omitempty"`
	Mailto   string `json:"mailto,omitempty"`
	OneClick bool   `json:"oneClick"`
}

// Message is protocol Message.
type Message struct {
	ID              string            `json:"id"`
	ThreadID        string            `json:"threadId"`
	MailboxID       string            `json:"mailboxId"`
	FolderIDs       []string          `json:"folderIds"`
	From            Address           `json:"from"`
	To              []Address         `json:"to"`
	Cc              []Address         `json:"cc"`
	Bcc             []Address         `json:"bcc"`
	ReplyTo         []Address         `json:"replyTo"`
	Subject         string            `json:"subject"`
	Date            string            `json:"date"`
	Snippet         string            `json:"snippet"`
	Seen            bool              `json:"seen"`
	Flagged         bool              `json:"flagged"`
	Answered        bool              `json:"answered"`
	IsDraft         bool              `json:"isDraft"`
	TagIDs          []string          `json:"tagIds"`
	Attachments     []Attachment      `json:"attachments"`
	Size            int64             `json:"size"`
	MessageIDHeader string            `json:"messageIdHeader"`
	InReplyTo       string            `json:"inReplyTo,omitempty"`
	References      []string          `json:"references"`
	ListUnsubscribe *ListUnsubscribe  `json:"listUnsubscribe,omitempty"`
	Warnings        []SecurityWarning `json:"warnings"`
	// Risk ("suspicious", "dangerous"), what an AI model said, and the user's own word.
	Risk         string          `json:"risk,omitempty"`
	SenderDomain string          `json:"senderDomain,omitempty"`
	AICheck      *AICheck        `json:"aiCheck,omitempty"`
	MarkedSafe   bool            `json:"markedSafe,omitempty"`
	Invite       *CalendarInvite `json:"invite,omitempty"`
	BodyState    string          `json:"bodyState"` // available | fetchable | unavailable
	// Brand: the sender's BIMI logo, only on mail that passed DMARC.
	Brand *Brand `json:"brand,omitempty"`
	// Reactions to this message (reaction mails in the conversation and,
	// on Microsoft mailboxes, Outlook reactions).
	Reactions []MessageReaction `json:"reactions,omitempty"`
	// IsReaction: this message is itself a reaction to another one.
	IsReaction bool `json:"isReaction,omitempty"`
}

// Brand is protocol Message.brand.
type Brand struct {
	Logo     string `json:"logo"`
	Verified bool   `json:"verified"`
}

// MessageReaction is protocol MessageReaction.
type MessageReaction struct {
	Emoji string    `json:"emoji"`
	From  []Address `json:"from"`
	Count int       `json:"count"`
	Mine  bool      `json:"mine"`
}

// ThreadSummary is protocol ThreadSummary.
type ThreadSummary struct {
	ID             string    `json:"id"`
	Subject        string    `json:"subject"`
	Snippet        string    `json:"snippet"`
	Participants   []Address `json:"participants"`
	LastFrom       Address   `json:"lastFrom"`
	MessageCount   int       `json:"messageCount"`
	UnreadCount    int       `json:"unreadCount"`
	LastMessageAt  string    `json:"lastMessageAt"`
	MailboxIDs     []string  `json:"mailboxIds"`
	FolderIDs      []string  `json:"folderIds"`
	TagIDs         []string  `json:"tagIds"`
	Flagged        bool      `json:"flagged"`
	HasAttachments bool      `json:"hasAttachments"`
	DraftCount     int       `json:"draftCount"`
	InInbox        bool      `json:"inInbox"`
	Pinned         bool      `json:"pinned"`
	Muted          bool      `json:"muted"`
	NotifyReplies  bool      `json:"notifyReplies,omitempty"`
	SnoozedUntil   string    `json:"snoozedUntil,omitempty"`
	FollowUpAt     string    `json:"followUpAt,omitempty"`
	Category       string    `json:"category"` // people | notifications | newsletters
	IsVIP          bool      `json:"isVip"`
	Screened       bool      `json:"screened"`
	// SortKey is the position of the thread in every list ordered by the
	// server: the later of LastMessageAt and the time a snooze or follow-up
	// brought it back. Clients must sort on it (not on LastMessageAt) to
	// agree with the server's order.
	SortKey string `json:"sortKey,omitempty"`
	// The newest message the user sent in the conversation (set while it has
	// one in Sent): the Sent view orders by SentAt, shows SentSnippet and
	// opens at SentMessageID.
	SentAt        string `json:"sentAt,omitempty"`
	SentMessageID string `json:"sentMessageId,omitempty"`
	SentSnippet   string `json:"sentSnippet,omitempty"`
	// SentTo: who that message went to (max 5).
	SentTo []Address `json:"sentTo,omitempty"`
	// FlagColor 0–6 while flagged (capability "listPower"); FlagDueAt the flag's due date.
	// Color (0–6) tints the conversation in the mail list (capability "threadColor").
	Color *int `json:"color,omitempty"`
	// Risk is the highest risk of the conversation's messages (capability "scamCheck").
	Risk      string `json:"risk,omitempty"`
	FlagColor *int   `json:"flagColor,omitempty"`
	FlagDueAt string `json:"flagDueAt,omitempty"`
	// Size is the bytes of all messages (of this message in message lists).
	Size int64 `json:"size,omitempty"`
	// MessageID is set only in message lists (unit=message).
	MessageID string `json:"messageId,omitempty"`
}

// ThreadDetail is protocol ThreadDetail.
type ThreadDetail struct {
	Thread   ThreadSummary `json:"thread"`
	Messages []Message     `json:"messages"`
}

// Upload is protocol Upload.
type Upload struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	ContentID   string `json:"contentId,omitempty"`
	// Width and Height: the size to show a signature picture at (POST
	// /uploads with "signature" only).
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// DraftInput is protocol DraftInput (also UpdateDraftRequest with BaseUpdatedAt).
type DraftInput struct {
	// ID is a client-generated id (POST /drafts, offline-first creates).
	ID                         string    `json:"id,omitempty"`
	IdentityID                 *string   `json:"identityId"`
	To                         []Address `json:"to"`
	Cc                         []Address `json:"cc"`
	Bcc                        []Address `json:"bcc"`
	Subject                    string    `json:"subject"`
	HTML                       string    `json:"html"`
	Text                       string    `json:"text,omitempty"`
	AttachmentIDs              []string  `json:"attachmentIds"`
	ReplyMode                  string    `json:"replyMode,omitempty"`
	InReplyToMessageID         string    `json:"inReplyToMessageId,omitempty"`
	ForwardOfMessageID         string    `json:"forwardOfMessageId,omitempty"`
	IncludeOriginalAttachments bool      `json:"includeOriginalAttachments,omitempty"`
	// PlainText: a plain-text draft (COMPOSE-HTML.md §7); Text is the body,
	// HTML is "", and it is sent as text/plain (format=flowed) only.
	PlainText bool `json:"plainText,omitempty"`
	// Reply headers captured by the engine that created the reply, so the Hub
	// can build it without having the original (direct mode).
	InReplyToHeader  string   `json:"inReplyToHeader,omitempty"`
	ReferencesHeader []string `json:"referencesHeader,omitempty"`
	// RequestReadReceipt asks the recipients for a read receipt
	// (Disposition-Notification-To: the sender).
	RequestReadReceipt bool `json:"requestReadReceipt,omitempty"`
	// Sign: S/MIME sign this message; nil leaves it to the sender's certificate.
	Sign          *bool  `json:"sign,omitempty"`
	BaseUpdatedAt string `json:"baseUpdatedAt,omitempty"`
}

// Draft is protocol Draft.
type Draft struct {
	ID                         string    `json:"id"`
	IdentityID                 *string   `json:"identityId"`
	To                         []Address `json:"to"`
	Cc                         []Address `json:"cc"`
	Bcc                        []Address `json:"bcc"`
	Subject                    string    `json:"subject"`
	HTML                       string    `json:"html"`
	Text                       string    `json:"text,omitempty"`
	Attachments                []Upload  `json:"attachments"`
	ReplyMode                  string    `json:"replyMode,omitempty"`
	InReplyToMessageID         string    `json:"inReplyToMessageId,omitempty"`
	ForwardOfMessageID         string    `json:"forwardOfMessageId,omitempty"`
	IncludeOriginalAttachments bool      `json:"includeOriginalAttachments,omitempty"`
	PlainText                  bool      `json:"plainText,omitempty"`
	InReplyToHeader            string    `json:"inReplyToHeader,omitempty"`
	ReferencesHeader           []string  `json:"referencesHeader,omitempty"`
	RequestReadReceipt         bool      `json:"requestReadReceipt,omitempty"`
	Sign                       *bool     `json:"sign,omitempty"`
	ThreadID                   string    `json:"threadId,omitempty"`
	CreatedAt                  string    `json:"createdAt"`
	UpdatedAt                  string    `json:"updatedAt"`
	LastDeviceID               string    `json:"lastDeviceId,omitempty"`
}

// OutboxItem is protocol OutboxItem.
type OutboxItem struct {
	// Owner is "hub" or "device" (offline-first devices, DIRECT-MODE.md §11.2).
	Owner         string    `json:"owner,omitempty"`
	ID            string    `json:"id"`
	DraftID       string    `json:"draftId"`
	IdentityID    string    `json:"identityId"`
	Subject       string    `json:"subject"`
	To            []Address `json:"to"`
	Status        string    `json:"status"` // scheduled | sending | sent | failed | canceled
	SendAt        string    `json:"sendAt"`
	IsUndoWindow  bool      `json:"isUndoWindow"`
	Error         string    `json:"error,omitempty"`
	SentMessageID string    `json:"sentMessageId,omitempty"`
	CreatedAt     string    `json:"createdAt"`
	// Archive: the conversation is archived once this is sent.
	Archive bool `json:"archive,omitempty"`
	// MaybeSent (failed only): it may have been delivered; sending it again
	// can deliver it twice.
	MaybeSent bool `json:"maybeSent,omitempty"`
}

// Template is protocol Template.
type Template struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Shortcut  string `json:"shortcut,omitempty"`
	Subject   string `json:"subject,omitempty"`
	HTML      string `json:"html"`
	SortOrder int    `json:"sortOrder"`
	// Attachments are the template's files (capability "templateAttachments").
	Attachments []Upload `json:"attachments,omitempty"`
}

// RuleActions is protocol RuleActions.
type RuleActions struct {
	Archive        bool     `json:"archive,omitempty"`
	MarkRead       bool     `json:"markRead,omitempty"`
	Flag           bool     `json:"flag,omitempty"`
	Trash          bool     `json:"trash,omitempty"`
	Spam           bool     `json:"spam,omitempty"`
	AddTagIDs      []string `json:"addTagIds,omitempty"`
	MoveToFolderID string   `json:"moveToFolderId,omitempty"`
	Category       string   `json:"category,omitempty"`
	Notify         string   `json:"notify,omitempty"` // always | never
	Color          *int     `json:"color,omitempty"`  // 0–6: tint the conversation in the list
}

// Rule is protocol Rule. A rule matches a message when its Query (if not
// empty) matches AND its Conditions match (Match: all | any; none = true)
// AND none of its Exceptions matches.
type Rule struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Enabled        bool            `json:"enabled"`
	Query          string          `json:"query"`
	MailboxIDs     []string        `json:"mailboxIds"`
	Conditions     []RuleCondition `json:"conditions"`
	Exceptions     []RuleCondition `json:"exceptions"`
	Match          string          `json:"match"` // all | any
	Mode           string          `json:"mode"`  // live | test
	Actions        RuleActions     `json:"actions"`
	Steps          []RuleStep      `json:"steps"`
	StopProcessing bool            `json:"stopProcessing"`
	SortOrder      int             `json:"sortOrder"`
	MatchCount     int             `json:"matchCount"`
	LastMatchedAt  string          `json:"lastMatchedAt,omitempty"`
	CreatedAt      string          `json:"createdAt"`
	UpdatedAt      string          `json:"updatedAt,omitempty"`

	// Trigger: newMail (default) | periodic | manual | send (batch 2I).
	Trigger string `json:"trigger"`
	// IntervalMinutes: periodic, 15–10080.
	IntervalMinutes int `json:"intervalMinutes,omitempty"`
	// FolderIDs: periodic scope (empty = each mailbox's Inbox).
	FolderIDs []string `json:"folderIds,omitempty"`
	// LastRunAt: periodic, when it last ran.
	LastRunAt string `json:"lastRunAt,omitempty"`
	// QuickStep: manual rules shown as a Quick Step.
	QuickStep *QuickStepOptions `json:"quickStep,omitempty"`

	// Fingerprint identifies the matcher-relevant definition (match,
	// conditions, exceptions) for the compiled-matcher cache; "" = compute.
	Fingerprint string `json:"-"`
}

// Normalize fills defaults for fields older Hubs (or mirrors) leave out.
func (r *Rule) Normalize() {
	if r.MailboxIDs == nil {
		r.MailboxIDs = []string{}
	}
	if r.Conditions == nil {
		r.Conditions = []RuleCondition{}
	}
	if r.Exceptions == nil {
		r.Exceptions = []RuleCondition{}
	}
	if r.Steps == nil {
		r.Steps = []RuleStep{}
	}
	if r.Match != RuleMatchAny {
		r.Match = RuleMatchAll
	}
	if r.Mode != RuleModeTest {
		r.Mode = RuleModeLive
	}
	if r.Trigger == "" {
		r.Trigger = TriggerNewMail
	}
}

// Command is the protocol Command union flattened into one struct. Type
// selects which fields are meaningful.
type Command struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	ThreadIDs  []string `json:"threadIds,omitempty"`
	ThreadID   string   `json:"threadId,omitempty"`
	MessageIDs []string `json:"messageIds,omitempty"`
	MessageID  string   `json:"messageId,omitempty"`
	FolderID   string   `json:"folderId,omitempty"`
	TagID      string   `json:"tagId,omitempty"`
	// command.restore: the command to take back.
	CommandID string `json:"commandId,omitempty"`
	Email     string `json:"email,omitempty"`
	Read      *bool  `json:"read,omitempty"`
	Flagged   *bool  `json:"flagged,omitempty"`
	Spam      *bool  `json:"spam,omitempty"`
	Safe      *bool  `json:"safe,omitempty"` // thread.markSafe
	Add       *bool  `json:"add,omitempty"`
	Pinned    *bool  `json:"pinned,omitempty"`
	Muted     *bool  `json:"muted,omitempty"`
	// NotifyReplies: thread.notifyReplies.
	NotifyReplies *bool   `json:"notifyReplies,omitempty"`
	VIP           *bool   `json:"vip,omitempty"`
	Blocked       *bool   `json:"blocked,omitempty"`
	Allow         *bool   `json:"allow,omitempty"`
	Until         *string `json:"until,omitempty"` // snooze; nil/absent/null = clear
	At            *string `json:"at,omitempty"`    // follow-up; nil = clear
	Decision      string  `json:"decision,omitempty"`
	Response      string  `json:"response,omitempty"`
	// view.markAllRead: the list the user looks at, as in a thread list
	// query (view, split, space, mailbox).
	View    string `json:"view,omitempty"`
	Split   string `json:"split,omitempty"`
	Space   string `json:"space,omitempty"`
	Mailbox string `json:"mailbox,omitempty"`
	// invite.respond / invite.propose: a note to the organizer;
	// sendResponse false records the answer without telling the organizer.
	Comment      string `json:"comment,omitempty"`
	SendResponse *bool  `json:"sendResponse,omitempty"`
	// invite.propose: the proposed new time (ISO dates).
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
	// thread.flag: Color 0–6 (absent = keep), DueAt (absent = keep, null clears).
	Color OptInt    `json:"color,omitzero"`
	DueAt OptString `json:"dueAt,omitzero"`
	// view.empty: "trash" or "spam" (View), Mailbox as in a thread list query.
	// message.move uses FolderID.
}

// OptInt is an optional integer that tells absent from null: Set is true when
// the key was present, V is nil for null.
type OptInt struct {
	Set bool
	V   *int
}

func (o *OptInt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.V = nil
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	o.V = &n
	return nil
}

func (o OptInt) MarshalJSON() ([]byte, error) {
	if o.V == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.V)
}

func (o OptInt) IsZero() bool { return !o.Set }

// IntOpt returns a set OptInt (nil = null).
func IntOpt(v *int) OptInt { return OptInt{Set: true, V: v} }

// OptString is OptInt for strings.
type OptString struct {
	Set bool
	V   *string
}

func (o *OptString) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.V = nil
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.V = &v
	return nil
}

func (o OptString) MarshalJSON() ([]byte, error) {
	if o.V == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.V)
}

func (o OptString) IsZero() bool { return !o.Set }

// StringOpt returns a set OptString (nil = null).
func StringOpt(v *string) OptString { return OptString{Set: true, V: v} }

// CommandError is protocol CommandResult.error.
type CommandError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// CommandResult is protocol CommandResult.
type CommandResult struct {
	ID    string        `json:"id"`
	OK    bool          `json:"ok"`
	Error *CommandError `json:"error,omitempty"`
	Data  any           `json:"data,omitempty"`
}

// Bool returns a pointer to b (for Command fields).
func Bool(b bool) *bool { return &b }
