package mail

import (
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// Protocol mirrors owned by mail-core (packages/protocol/src/index.ts). The
// shared ones (Message, ThreadSummary, Identity, ...) live in mailapi.

// ServerConfig is protocol ServerConfig.
type ServerConfig = provider.ServerConfig

// Mailbox is protocol Mailbox.
type Mailbox struct {
	ID            string        `json:"id"`
	Email         string        `json:"email"`
	DisplayName   string        `json:"displayName"`
	Provider      string        `json:"provider"`
	ProviderLabel string        `json:"providerLabel"`
	Color         string        `json:"color"`
	Status        string        `json:"status"`
	StatusMessage string        `json:"statusMessage,omitempty"`
	LastSyncAt    string        `json:"lastSyncAt,omitempty"`
	CheckPending  bool          `json:"checkPending,omitempty"`
	Backfill      Backfill      `json:"backfill"`
	Notify        string        `json:"notify"`
	Sound         string        `json:"sound,omitempty"`
	SortOrder     int           `json:"sortOrder"`
	CreatedAt     string        `json:"createdAt"`
	IMAP          *ServerConfig `json:"imap,omitempty"`
	SMTP          *ServerConfig `json:"smtp,omitempty"`
	Username      string        `json:"username,omitempty"`
	// FolderDelete tells what deleting a folder does with its mail:
	// "trash" (moved to the trash) or "keep" (Gmail: only the label goes).
	FolderDelete string `json:"folderDelete,omitempty"`
	// Calendar / MailSettings: "connected" | "available" | "" (grants.go).
	Calendar     string `json:"calendar,omitempty"`
	MailSettings string `json:"mailSettings,omitempty"`
	// Grants: more access beyond calendar and mailSettings (contacts,
	// cloudFiles, sharedMailboxes; grants.go). Contacts: the address book copy.
	Grants    *MailboxGrants   `json:"grants,omitempty"`
	Contacts  *MailboxContacts `json:"contacts,omitempty"`
	SharedVia string           `json:"sharedVia,omitempty"`
}

// MailboxGrants is protocol Mailbox.grants.
type MailboxGrants struct {
	Available []string `json:"available"`
	Granted   []string `json:"granted"`
}

// MailboxContacts is protocol Mailbox.contacts.
type MailboxContacts struct {
	Count    int    `json:"count"`
	SyncedAt string `json:"syncedAt,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Backfill is protocol Mailbox.backfill.
type Backfill struct {
	Done     bool    `json:"done"`
	Progress float64 `json:"progress"`
}

// DiscoverResult is protocol DiscoverResult.
type DiscoverResult struct {
	Email          string        `json:"email"`
	Provider       string        `json:"provider"`
	ProviderLabel  string        `json:"providerLabel"`
	AuthMethods    []string      `json:"authMethods"`
	IMAP           *ServerConfig `json:"imap,omitempty"`
	SMTP           *ServerConfig `json:"smtp,omitempty"`
	JMAPSessionURL string        `json:"jmapSessionUrl,omitempty"`
	AppPasswordURL string        `json:"appPasswordUrl,omitempty"`
	GuideURL       string        `json:"guideUrl,omitempty"`
	UsernameHint   string        `json:"usernameHint,omitempty"`
	Help           string        `json:"help,omitempty"`
}

// AddMailboxRequest is the protocol AddMailboxRequest union.
type AddMailboxRequest struct {
	// ID and IdentityID are client-generated (a device engine that added the
	// mailbox while the Hub was unreachable replays the request with the ids
	// it already uses, DIRECT-MODE.md §11.4).
	ID          string        `json:"id,omitempty"`
	IdentityID  string        `json:"identityId,omitempty"`
	Kind        string        `json:"kind"` // password | jmap
	Email       string        `json:"email"`
	DisplayName string        `json:"displayName"`
	Username    string        `json:"username"`
	Password    string        `json:"password"`
	IMAP        *ServerConfig `json:"imap"`
	SMTP        *ServerConfig `json:"smtp"`
	SessionURL  string        `json:"sessionUrl"`
	Token       string        `json:"token"`
	Color       string        `json:"color"`
	// kind "oauth" (device engines only): provider + refreshToken.
	Provider     string `json:"provider,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
}

// UpdateMailboxRequest is protocol UpdateMailboxRequest.
type UpdateMailboxRequest struct {
	DisplayName *string `json:"displayName"`
	Color       *string `json:"color"`
	Notify      *string `json:"notify"`
	Sound       *string `json:"sound"`
	SortOrder   *int    `json:"sortOrder"`
	Paused      *bool   `json:"paused"`
}

// UpdateCredentialsRequest is protocol UpdateCredentialsRequest.
type UpdateCredentialsRequest struct {
	Password *string       `json:"password"`
	Token    *string       `json:"token"`
	Username *string       `json:"username"`
	IMAP     *ServerConfig `json:"imap"`
	SMTP     *ServerConfig `json:"smtp"`
}

// OAuthStartRequest is protocol OAuthStartRequest.
type OAuthStartRequest struct {
	Provider  string `json:"provider"`
	LoginHint string `json:"loginHint"`
	ReturnTo  string `json:"returnTo"`
	MailboxID string `json:"mailboxId"`
	// Grants: extra permissions to ask for ("calendar", "mailSettings").
	Grants []string `json:"grants,omitempty"`
}

// DeviceFlowStartRequest is protocol DeviceFlowStartRequest.
type DeviceFlowStartRequest struct {
	Provider  string `json:"provider"`
	LoginHint string `json:"loginHint"`
	MailboxID string `json:"mailboxId"`
}

// DeviceFlowStart is protocol DeviceFlowStart.
type DeviceFlowStart struct {
	FlowID          string `json:"flowId"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresAt       string `json:"expiresAt"`
	Interval        int    `json:"interval"`
}

// DeviceFlowStatus is protocol DeviceFlowStatus.
type DeviceFlowStatus struct {
	Status  string   `json:"status"`
	Mailbox *Mailbox `json:"mailbox,omitempty"`
	Message string   `json:"message,omitempty"`
}

// Folder is protocol Folder.
type Folder struct {
	ID          string `json:"id"`
	MailboxID   string `json:"mailboxId"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	ParentID    string `json:"parentId,omitempty"`
	Role        string `json:"role"`
	Selectable  bool   `json:"selectable"`
	UnreadCount int    `json:"unreadCount"`
	TotalCount  int    `json:"totalCount"`
	Favorite    bool   `json:"favorite"`
	Hidden      bool   `json:"hidden"`
	SortOrder   int    `json:"sortOrder"`
	Color       string `json:"color,omitempty"`
	Notify      bool   `json:"notify,omitempty"`
}

// Space is protocol Space.
type Space struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Color      string   `json:"color"`
	Icon       string   `json:"icon,omitempty"`
	MailboxIDs []string `json:"mailboxIds"`
	SortOrder  int      `json:"sortOrder"`
}

// Tag is protocol Tag.
type Tag struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
}

// Split is protocol Split.
type Split struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Builtin   bool   `json:"builtin"`
	Query     string `json:"query,omitempty"`
	Enabled   bool   `json:"enabled"`
	SortOrder int    `json:"sortOrder"`
	// Placement is "sidebar" for a saved search (smart folder), "" or
	// "inbox" for an inbox split.
	Placement string `json:"placement,omitempty"`
}

// Sidebar reports a saved search.
func (sp Split) Sidebar() bool { return sp.Placement == "sidebar" }

// Contact is protocol Contact.
type Contact struct {
	ID              string   `json:"id"`
	Name            string   `json:"name,omitempty"`
	Emails          []string `json:"emails"`
	VIP             bool     `json:"vip"`
	Blocked         bool     `json:"blocked"`
	AllowImages     bool     `json:"allowImages"`
	Screening       string   `json:"screening"`
	LastContactedAt string   `json:"lastContactedAt,omitempty"`
	MessageCount    int      `json:"messageCount"`
	SentCount       int      `json:"sentCount"`
	// Provider address books (pcontacts.go).
	Sources   []string       `json:"sources,omitempty"`
	Phones    []ContactPhone `json:"phones,omitempty"`
	Company   string         `json:"company,omitempty"`
	JobTitle  string         `json:"jobTitle,omitempty"`
	Addresses []ContactAddr  `json:"addresses,omitempty"`
	Birthday  string         `json:"birthday,omitempty"`
	WebURL    string         `json:"webUrl,omitempty"`
}

// ContactPhone is protocol Contact.phones[].
type ContactPhone struct {
	Label  string `json:"label,omitempty"`
	Number string `json:"number"`
}

// ContactAddr is protocol Contact.addresses[].
type ContactAddr struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
}

// MessageBody is protocol MessageBody.
type MessageBody struct {
	MessageID       string `json:"messageId"`
	HTML            string `json:"html,omitempty"`
	Text            string `json:"text,omitempty"`
	RemoteContent   string `json:"remoteContent"`
	TrackersBlocked int    `json:"trackersBlocked"`
	// QuoteLine is the first line (Text split on "\n") of the trailing
	// quoted history; nil when there is none.
	QuoteLine *int `json:"quoteLine,omitempty"`
	// Encrypted: "smime" or "pgp" when the message is encrypted and can't be
	// read here; clients say so instead of showing an empty message.
	Encrypted string `json:"encrypted,omitempty"`
	// Signature is the result of checking a PGP or S/MIME signature; nil
	// when the message is not signed.
	Signature *MessageSignature `json:"signature,omitempty"`
	// Trackers names the companies behind the blocked trackers.
	Trackers     []string `json:"trackers,omitempty"`
	LinksCleaned int      `json:"linksCleaned,omitempty"`
	// ReadReceipt: the sender asked for a read receipt (absent for own,
	// list, Spam and Trash mail and with readReceipts "never").
	ReadReceipt *ReadReceipt `json:"readReceipt,omitempty"`

	// receiptTo is the Disposition-Notification-To address (cached with the
	// body; ReadReceipt is worked out per request).
	receiptTo string
}

// ThreadPage is protocol ThreadPage.
type ThreadPage struct {
	Threads    []mailapi.ThreadSummary `json:"threads"`
	NextCursor *string                 `json:"nextCursor"`
}

// CountPair is {total, unread}.
type CountPair struct {
	Total  int `json:"total"`
	Unread int `json:"unread"`
}

// Counts is protocol Counts.
type Counts struct {
	Views     map[string]CountPair    `json:"views"`
	Splits    map[string]CountPair    `json:"splits"`
	Mailboxes map[string]MailboxCount `json:"mailboxes"`
	Tags      map[string]CountPair    `json:"tags"`
}

// MailboxCount is Counts.mailboxes[id].
type MailboxCount struct {
	InboxUnread int `json:"inboxUnread"`
}

// SearchSuggestion is protocol SearchSuggestion.
type SearchSuggestion struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Insert string `json:"insert"`
}

// ProviderApps is protocol ProviderApps.
type ProviderApps struct {
	Google    GoogleApp    `json:"google"`
	Microsoft MicrosoftApp `json:"microsoft"`
}

// GoogleApp is ProviderApps.google.
type GoogleApp struct {
	ClientID    string `json:"clientId"`
	HasSecret   bool   `json:"hasSecret"`
	RedirectURI string `json:"redirectUri"`
	Source      string `json:"source"`
}

// MicrosoftApp is ProviderApps.microsoft.
type MicrosoftApp struct {
	ClientID string `json:"clientId"`
	Tenant   string `json:"tenant"`
	Source   string `json:"source"`
}

// SyncHealth is protocol SyncHealth.
type SyncHealth struct {
	Mailbox      Mailbox `json:"mailbox"`
	OwnerEmail   string  `json:"ownerEmail"`
	MessageCount int     `json:"messageCount"`
	LastError    string  `json:"lastError,omitempty"`
	LastErrorAt  string  `json:"lastErrorAt,omitempty"`
	LagSeconds   *int64  `json:"lagSeconds,omitempty"`
}

// Mailbox statuses (protocol MailboxStatus).
const (
	StatusConnecting  = "connecting"
	StatusBackfilling = "backfilling"
	StatusLive        = "live"
	StatusDegraded    = "degraded"
	StatusAuthError   = "auth_error"
	StatusPaused      = "paused"
)

// Change-log entity names emitted by mail-core.
const (
	entMailbox    = "mailbox"
	entFolder     = "folder"
	entIdentity   = "identity"
	entSpace      = "space"
	entTag        = "tag"
	entThread     = "thread"
	entMessage    = "message"
	entSplit      = "split"
	entContact    = "contact"
	entSignature  = "signature"
	entInvalidate = "invalidate"
)
