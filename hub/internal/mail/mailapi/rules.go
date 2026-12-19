package mailapi

import (
	"encoding/json"
	"fmt"
)

// Rules: the MailManager integration (docs/dev/RULES-PLAN.md,
// docs/dev/rules/PHASE-A.md). JSON tags mirror packages/protocol
// (RuleCondition, RuleStep, RuleActivity, ...).

// Rule modes.
const (
	RuleModeLive = "live" // actions are carried out
	RuleModeTest = "test" // actions are only recorded as "simulated"
)

// Rule triggers (protocol RuleTrigger): when a rule runs.
const (
	TriggerNewMail  = "newMail"  // on each message as it arrives (default)
	TriggerPeriodic = "periodic" // every IntervalMinutes over the mail already there (FolderIDs, default each Inbox)
	TriggerManual   = "manual"   // only when the user runs it (Quick Step, Run on folder)
	TriggerSend     = "send"     // on the user's own sent mail as its copy reaches Sent
)

// Periodic interval bounds and default (minutes).
const (
	MinRuleInterval     = 15
	MaxRuleInterval     = 10080
	DefaultRuleInterval = 60
)

// QuickStepIcons are protocol QUICK_STEP_ICONS.
var QuickStepIcons = []string{"bolt", "archive", "folder", "tag", "flag", "read", "unread", "trash", "forward", "reply", "check",
	"star", "person", "clock"}

// QuickStepOptions is protocol QuickStepOptions (manual rules).
type QuickStepOptions struct {
	Toolbar  bool   `json:"toolbar"`
	Shortcut int    `json:"shortcut,omitempty"` // 1–9, unique per user
	Icon     string `json:"icon,omitempty"`
}

// Rule match modes.
const (
	RuleMatchAll = "all"
	RuleMatchAny = "any"
)

// Condition kinds.
const (
	CondAddress        = "address"
	CondText           = "text"
	CondHeader         = "header"
	CondHasAttachments = "has_attachments"
	CondSize           = "size"
	CondReceivedTime   = "received_time"
	CondIsReply        = "is_reply"
	CondIsAutomated    = "is_automated"
	CondAge            = "age"        // received more (older) or less (newer) than Count Units ago
	CondDateRange      = "date_range" // received on or after From and/or on or before To (YYYY-MM-DD)
)

// RuleCondition is protocol RuleCondition (a union selected by Kind). The
// protocol's "value" is a string for address/text/header and a boolean for
// has_attachments/is_reply/is_automated; Go keeps them in Value and Flag.
type RuleCondition struct {
	Kind string
	// address: from | to | cc | reply_to | any_recipient
	// text:    subject | body | attachment_name
	Part string
	// address: contains | not_contains | equals | domain | regex
	// text:    contains | not_contains | equals | starts_with | ends_with | regex
	// header:  exists | not_exists | contains | equals | regex
	// size:    gt | lt
	Op    string
	Value string // address, text, header
	Flag  bool   // has_attachments, is_reply, is_automated
	Name  string // header name
	KB    int    // size
	Days  []int  // received_time: 0 = Sunday … 6 = Saturday
	From  string // received_time "HH:MM" (inclusive)
	To    string // received_time "HH:MM" (inclusive; earlier than From wraps over midnight)
	// age: Op older | newer, Count 1–1000 Units (hours | days | weeks | months).
	// date_range: From / To are "YYYY-MM-DD" (inclusive).
	Count int
	Unit  string
}

// conditionJSON is the wire shape of RuleCondition.
type conditionJSON struct {
	Kind  string          `json:"kind"`
	Part  string          `json:"part,omitempty"`
	Op    string          `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Name  string          `json:"name,omitempty"`
	KB    int             `json:"kb,omitempty"`
	Days  []int           `json:"days,omitempty"`
	From  string          `json:"from,omitempty"`
	To    string          `json:"to,omitempty"`
	Count int             `json:"count,omitempty"`
	Unit  string          `json:"unit,omitempty"`
}

// IsFlagCondition reports kinds whose value is a boolean.
func IsFlagCondition(kind string) bool {
	return kind == CondHasAttachments || kind == CondIsReply || kind == CondIsAutomated
}

// MarshalJSON implements json.Marshaler.
func (c RuleCondition) MarshalJSON() ([]byte, error) {
	out := conditionJSON{Kind: c.Kind, Part: c.Part, Op: c.Op, Name: c.Name, KB: c.KB, Days: c.Days, From: c.From, To: c.To,
		Count: c.Count, Unit: c.Unit}
	switch {
	case IsFlagCondition(c.Kind):
		out.Value, _ = json.Marshal(c.Flag)
	case c.Value != "" || c.Kind == CondAddress || c.Kind == CondText:
		out.Value, _ = json.Marshal(c.Value)
	}
	if c.Kind == CondReceivedTime && out.Days == nil {
		out.Days = []int{}
	}
	return json.Marshal(out)
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *RuleCondition) UnmarshalJSON(b []byte) error {
	var in conditionJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*c = RuleCondition{Kind: in.Kind, Part: in.Part, Op: in.Op, Name: in.Name, KB: in.KB, Days: in.Days, From: in.From, To: in.To,
		Count: in.Count, Unit: in.Unit}
	if len(in.Value) == 0 || string(in.Value) == "null" {
		return nil
	}
	if IsFlagCondition(in.Kind) {
		if err := json.Unmarshal(in.Value, &c.Flag); err != nil {
			return fmt.Errorf("condition %q: value must be true or false", in.Kind)
		}
		return nil
	}
	if err := json.Unmarshal(in.Value, &c.Value); err != nil {
		return fmt.Errorf("condition %q: value must be a string", in.Kind)
	}
	return nil
}

// Step types (protocol RuleStep["type"]).
const (
	StepRedirect      = "redirect"      // resend unchanged to other addresses (Hub only, sends; terminal)
	StepForward       = "forward"       // forward inline or as attachment (Hub only, sends)
	StepReply         = "reply"         // automatic reply (Hub only, sends)
	StepCapture       = "capture"       // keep an encrypted copy on the Hub, remove from the mailbox (Hub only; terminal)
	StepCopy          = "copy"          // copy into another folder
	StepDelete        = "delete"        // Trash, or permanently with a custody copy (permanent: Hub only); terminal
	StepMarkUnread    = "markUnread"    // mark as unread
	StepUnflag        = "unflag"        // clear the flag
	StepWebhook       = "webhook"       // POST a small JSON document (Hub only)
	StepNotifyMessage = "notifyMessage" // notification with a custom text (+ alert channels) (Hub only)
)

// RuleStep is protocol RuleStep: one MailManager action. Steps run in list
// order after a rule matched. Fields not used by Type are empty.
type RuleStep struct {
	Type string `json:"type"`
	// redirect, forward: recipients (1–5 addresses).
	To []string `json:"to,omitempty"`
	// redirect: subject prefix (default "[REDIR]"; "" keeps the subject).
	SubjectPrefix *string `json:"subjectPrefix,omitempty"`
	// redirect: who it comes from: "" / RedirectFromMailbox (plainly a mail
	// from the mailbox; replies come back to it) or RedirectFromOriginal (From
	// and Reply-To unchanged, the mailbox in Resent-From).
	From string `json:"from,omitempty"`
	// forward: text above the forwarded message.
	Comment string `json:"comment,omitempty"`
	// forward: attach the original as message/rfc822 instead of inline.
	AsAttachment bool `json:"asAttachment,omitempty"`
	// forward, reply: keep the provider's Sent copy (default true).
	KeepSentCopy *bool `json:"keepSentCopy,omitempty"`
	// reply: the reply text (plain text).
	Text string `json:"text,omitempty"`
	// copy: target folder (Postern folder id, same mailbox).
	FolderID string `json:"folderId,omitempty"`
	// delete: remove for good (keeps a custody copy for the retention period).
	Permanent bool `json:"permanent,omitempty"`
	// webhook: http(s) URL.
	URL string `json:"url,omitempty"`
	// notifyMessage: notification text ("" = the default new-mail text).
	Message string `json:"message,omitempty"`
	// notifyMessage: also send it to the alert channels (ntfy, Discord, Gotify).
	AlertChannels bool `json:"alertChannels,omitempty"`
}

// DefaultRedirectPrefix is the subject prefix of redirected mail.
const DefaultRedirectPrefix = "[REDIR]"

// RuleStep.From of a redirect.
const (
	RedirectFromMailbox  = "mailbox"
	RedirectFromOriginal = "original"
)

// RuleMessage is what the rule engine sees of a stored message without its
// body: the message, the received time and the headers kept with the row.
type RuleMessage struct {
	Message Message
	// ReceivedAt is the server's receive time (IMAP INTERNALDATE …), RFC 3339.
	ReceivedAt string
	// Headers are canonical-key headers stored with the row: a subset
	// (List-*, Auto-Submitted, Precedence, X-Auto-Response-Suppress,
	// Authentication-Results, …) unless FullHeaders.
	Headers     map[string][]string
	FullHeaders bool
	// HasAttachments is the provider's flag (known before the body is fetched).
	HasAttachments bool
	// Location before any rule ran (for undo).
	InInbox, InSpam, InTrash bool
	Outgoing                 bool
}

// ─── activity ───

// Activity outcomes.
const (
	OutcomeDone      = "done"
	OutcomeSimulated = "simulated"
	OutcomeSkipped   = "skipped"
	OutcomeFailed    = "failed"
)

// RuleUndo is how an activity entry is reversed (stored as JSON).
type RuleUndo struct {
	// Commands are run through Core.Exec (device "rules").
	Commands []Command `json:"commands,omitempty"`
	// CustodyID: restore this custody copy into the mailbox (phase B).
	CustodyID string `json:"custodyId,omitempty"`
	// OutboundID: the rule outbound row the action created (phase C).
	OutboundID string `json:"outboundId,omitempty"`
}

// RuleActivity is protocol RuleActivity.
type RuleActivity struct {
	ID              string `json:"id"`
	RuleID          string `json:"ruleId,omitempty"`
	RuleName        string `json:"ruleName"`
	Mode            string `json:"mode"`    // live | test
	Trigger         string `json:"trigger"` // newMail | periodic | manual | send
	MailboxID       string `json:"mailboxId"`
	MessageID       string `json:"messageId,omitempty"`
	ThreadID        string `json:"threadId,omitempty"`
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
	Subject         string `json:"subject"`
	From            string `json:"from"`
	Action          string `json:"action"`
	Summary         string `json:"summary"`
	Outcome         string `json:"outcome"`
	Detail          string `json:"detail,omitempty"`
	Undoable        bool   `json:"undoable"`
	UndoneAt        string `json:"undoneAt,omitempty"`
	CreatedAt       string `json:"createdAt"`
}

// RuleLimits is protocol RuleLimits (enforced from phase C).
type RuleLimits struct {
	PerRulePerDay       int `json:"perRulePerDay"`
	PerMailboxPerDay    int `json:"perMailboxPerDay"`
	BreakerPerMinute    int `json:"breakerPerMinute"`
	BreakerPauseMinutes int `json:"breakerPauseMinutes"`
}

// RuleSettings is protocol RuleSettings.
type RuleSettings struct {
	// TimeZone is the IANA zone received_time conditions use ("" = the Hub's).
	TimeZone              string     `json:"timeZone"`
	Limits                RuleLimits `json:"limits"`
	CustodyRetentionDays  int        `json:"custodyRetentionDays"`
	ActivityRetentionDays int        `json:"activityRetentionDays"`
}

// DefaultRuleSettings are MailManager's defaults.
func DefaultRuleSettings() RuleSettings {
	return RuleSettings{
		Limits:               RuleLimits{PerRulePerDay: 100, PerMailboxPerDay: 200, BreakerPerMinute: 20, BreakerPauseMinutes: 15},
		CustodyRetentionDays: 30, ActivityRetentionDays: 90,
	}
}
