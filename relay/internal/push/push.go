// Package push holds the wire types of the relay API (see docs/dev/CONTRACT.md,
// "Push relay API") and the interface implemented by the APNs and FCM senders.
package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// Platforms accepted in PushMessage.Platform.
const (
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
)

// Payload types (protocol RelayPushPayload.type).
const (
	TypeMail  = "mail"  // user-visible notification
	TypeWake  = "wake"  // content-free background wake-up
	TypeBadge = "badge" // only the app icon's number (iOS)
)

// Priorities (PushMessage.Priority). Empty means high.
const (
	PriorityHigh   = "high"
	PriorityNormal = "normal"
)

// Payload mirrors the protocol type RelayPushPayload. Title and Body are only
// present when the user enabled notifyPreviewOnMobile.
type Payload struct {
	Type  string `json:"type"`
	Title string `json:"title,omitempty"`
	// Subtitle is the second line (the subject of a mail; Title is the sender,
	// Body the first words of the message).
	Subtitle string `json:"subtitle,omitempty"`
	Body     string `json:"body,omitempty"`
	// SenderEmail: the app shows the sender's picture with it.
	SenderEmail string `json:"senderEmail,omitempty"`
	ThreadID    string `json:"threadId,omitempty"`
	// MessageIDHeader lets an app that keeps its own copy find the mail
	// (its thread ids are its own).
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
	Badge           *int   `json:"badge,omitempty"`
	// Sealed: the preview sealed to the device's key (zero-access, see
	// docs/dev/ZERO-ACCESS.md); passed on unread. Reason: why a "wake" push
	// was sent ("unlock").
	Sealed string `json:"sealed,omitempty"`
	Reason string `json:"reason,omitempty"`
	// MailboxID and MessageID (opaque ids) are passed on for the app: Focus
	// filters and notification actions.
	MailboxID string `json:"mailboxId,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	// Sound: "" or "default" plays the default sound, "none" none, a short
	// file name ("chime.wav") a sound bundled with the app.
	Sound string `json:"sound,omitempty"`
	// Count marks a summary push of that many new messages.
	Count int `json:"count,omitempty"`
}

// Message is one entry of POST /v1/push "messages".
type Message struct {
	Platform    string  `json:"platform"`
	Token       string  `json:"token"`
	Payload     Payload `json:"payload"`
	CollapseKey string  `json:"collapseKey,omitempty"`
	Priority    string  `json:"priority,omitempty"`
}

// High reports whether the message should be delivered with high priority.
func (m Message) High() bool { return m.Priority != PriorityNormal }

// Request is the body of POST /v1/push.
type Request struct {
	HubID    string    `json:"hubId"`
	Messages []Message `json:"messages"`
}

// Result is one entry of the POST /v1/push response, in request order.
type Result struct {
	Token        string `json:"token"`
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	Unregistered bool   `json:"unregistered"`
}

// Response is the body of a successful POST /v1/push.
type Response struct {
	Results []Result `json:"results"`
}

// Outcome is what a provider sender reports for one message.
type Outcome struct {
	OK           bool
	Unregistered bool   // the token is permanently invalid: the Hub must delete it
	Err          string // short machine-readable reason when !OK
	Status       int    // provider HTTP status (0 when no response); for logs only
}

// Error outcome codes produced by the relay itself (provider reasons such as
// "BadDeviceToken" or "INVALID_ARGUMENT" are passed through as they are).
const (
	ErrNotConfigured = "platform_not_configured"
	ErrRateLimited   = "rate_limited"
	ErrUnavailable   = "provider_unavailable"
	ErrInvalid       = "invalid_message"
	ErrInvalidToken  = "invalid_token"
	ErrTooLarge      = "payload_too_large"
	ErrAuth          = "provider_auth_failed"
	ErrInternal      = "internal"
)

// Sender delivers one message to a push provider. Implementations must be safe
// for concurrent use and must never log the payload or the full token.
type Sender interface {
	Send(ctx context.Context, hubID string, m Message) Outcome
}

// TokenHint returns a short, non-reversible fingerprint of a device token for
// logs (never log the token itself).
func TokenHint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:4])
}

// DefaultAlertTitle is shown when the Hub sends a mail push without a preview.
// The iOS notification service extension / Android app replaces it with
// details fetched directly from the user's Hub.
const DefaultAlertTitle = "New mail"
