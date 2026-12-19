package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
	"postern/hub/internal/zakeys"
)

// MailNotification is the protocol MailNotification.
type MailNotification struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	ThreadID  string `json:"threadId,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	// MessageIDHeader lets device engines resolve the thread locally (direct mode).
	MessageIDHeader string        `json:"messageIdHeader,omitempty"`
	MailboxID       string        `json:"mailboxId,omitempty"`
	From            *core.Address `json:"from,omitempty"`
	Title           string        `json:"title"`
	Body            string        `json:"body"`
	At              string        `json:"at"`
	// Sound is the mailbox's notification sound (omitted for "default").
	Sound string `json:"sound,omitempty"`
	// Count marks a summary of that many new messages.
	Count int `json:"count,omitempty"`
}

// RelayPushPayload is the protocol RelayPushPayload.
type RelayPushPayload struct {
	Type     string `json:"type"`
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Body     string `json:"body,omitempty"`
	// SenderEmail (previews only): the phone shows the sender's picture
	// with it (its notification extension looks up the domain's icon).
	SenderEmail string `json:"senderEmail,omitempty"`
	ThreadID    string `json:"threadId,omitempty"`
	// MessageIDHeader lets direct-mode apps resolve the mail locally
	// (GET /threads/lookup); sent even without previews.
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
	Badge           *int   `json:"badge,omitempty"`
	// MailboxID lets the phone filter by Focus and pick the mailbox's sound.
	MailboxID string `json:"mailboxId,omitempty"`
	// MessageID is the message's id, for notification actions.
	MessageID string `json:"messageId,omitempty"`
	// Sound: "default", a bundled file ("chime.wav") or "none" (silent).
	Sound string `json:"sound,omitempty"`
	// Count marks a summary of that many new messages.
	Count int `json:"count,omitempty"`
	// Sealed (devices with a key, ZERO-ACCESS.md): base64 of the preview fields
	// above sealed to the device; the readable fields then say only "New mail".
	Sealed string `json:"sealed,omitempty"`
	// Reason for a "wake" push: "unlock" asks the app to unlock its user's data.
	Reason string `json:"reason,omitempty"`
}

// sealedPreview is what a sealed push holds (protocol SealedPushPreview).
type sealedPreview struct {
	Title           string `json:"title,omitempty"`
	Subtitle        string `json:"subtitle,omitempty"`
	Body            string `json:"body,omitempty"`
	SenderEmail     string `json:"senderEmail,omitempty"`
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
}

// sealFor seals a mail push's preview to the device's key, so the relay and
// Apple/Google carry only "New mail". Without a usable key it returns pl as is.
func sealFor(pl RelayPushPayload, generic string, publicKey []byte) RelayPushPayload {
	if len(publicKey) == 0 || pl.Type != "mail" {
		return pl
	}
	pub, err := zakeys.ParsePublicKey(publicKey)
	if err != nil {
		return pl
	}
	inner, _ := json.Marshal(sealedPreview{Title: pl.Title, Subtitle: pl.Subtitle, Body: pl.Body, SenderEmail: pl.SenderEmail, MessageIDHeader: pl.MessageIDHeader})
	box, err := zakeys.SealTo(pub, inner, zakeys.PurposePush)
	if err != nil {
		return pl
	}
	return RelayPushPayload{Type: pl.Type, Title: generic, ThreadID: pl.ThreadID, Badge: pl.Badge, MailboxID: pl.MailboxID,
		MessageID: pl.MessageID, Sound: pl.Sound, Count: pl.Count, Sealed: base64.StdEncoding.EncodeToString(box)}
}

func toMailNotification(n core.Notification) MailNotification {
	mn := MailNotification{
		ID:              n.ID,
		Kind:            string(n.Kind),
		ThreadID:        n.ThreadID,
		MessageID:       n.MessageID,
		MessageIDHeader: n.MessageIDHeader,
		MailboxID:       n.MailboxID,
		Title:           n.Title,
		At:              store.FormatTime(n.At),
		Count:           n.Count,
	}
	if n.Sound != "" && n.Sound != "default" {
		mn.Sound = n.Sound
	}
	if mn.ID == "" {
		mn.ID = ids.New("ntf")
	}
	if mn.Kind == "" {
		mn.Kind = string(core.NotifyMail)
	}
	if n.At.IsZero() {
		mn.At = store.Now()
	}
	if n.From.Email != "" {
		f := n.From
		mn.From = &f
	}
	if mn.Title == "" {
		if n.From.Name != "" {
			mn.Title = n.From.Name
		} else {
			mn.Title = n.From.Email
		}
	}
	body := strings.TrimSpace(n.Subject)
	if s := strings.TrimSpace(n.Snippet); s != "" {
		if body != "" {
			body += "\n" + s
		} else {
			body = s
		}
	}
	mn.Body = truncate(body, 500)
	if mn.Title == "" {
		mn.Title = genericTitle(n.Kind)
	}
	return mn
}

// genericTitle is the content-free title used for mobile push without previews.
func genericTitle(k core.NotificationKind) string {
	switch k {
	case core.NotifyFollowUp:
		return "Follow-up reminder"
	case core.NotifySnooze:
		return "A snoozed conversation is back"
	case core.NotifySendFail:
		return "A message could not be sent"
	case core.NotifySystem:
		return "Your mail needs attention"
	}
	return "New mail"
}

// mobilePayload builds the APNs/FCM (or UnifiedPush) payload, honoring
// notifyPreviewOnMobile: without it no sender or subject leaves the Hub.
func mobilePayload(n core.Notification, mn MailNotification, preview bool) RelayPushPayload {
	pl := RelayPushPayload{Type: "mail", ThreadID: n.ThreadID, MessageIDHeader: n.MessageIDHeader, Badge: n.Badge, MailboxID: n.MailboxID,
		MessageID: n.MessageID, Count: n.Count}
	if n.Count > 0 {
		// A summary has no sender or subject; its title says how many.
		pl.Title = mn.Title
		return pl
	}
	if preview {
		// Like other mail apps: sender, then subject, then the first words.
		pl.Title, pl.Subtitle = mn.Title, truncate(strings.TrimSpace(n.Subject), 200)
		pl.Body = truncate(strings.Join(strings.Fields(n.Snippet), " "), 240)
		if pl.Subtitle == "" {
			pl.Subtitle = "(no subject)"
		}
		pl.SenderEmail = strings.ToLower(strings.TrimSpace(n.From.Email))
	} else {
		pl.Title = genericTitle(n.Kind)
	}
	return pl
}

type pushTarget struct {
	DeviceID string
	Settings string
	Kind     string // "" when the device has no registration
	Endpoint string
	Platform string
	P256dh   string
	Auth     string
	// PublicKey is the device's P-256 key (pushes are sealed to it), nil when it has none.
	PublicKey []byte
}

// Notify implements core.Notifier. Delivery is asynchronous: it never blocks
// the caller, failures are logged.
func (p *Platform) Notify(ctx context.Context, n core.Notification) {
	if n.UserID == "" || p.ctx.Err() != nil {
		return
	}
	p.bg.Add(1)
	go func() {
		defer p.bg.Done()
		select {
		case p.pushSem <- struct{}{}:
		case <-p.ctx.Done():
			return
		}
		defer func() { <-p.pushSem }()
		dctx, cancel := context.WithTimeout(p.ctx, 45*time.Second)
		defer cancel()
		p.deliver(dctx, n)
	}()
}

func (p *Platform) deliver(ctx context.Context, n core.Notification) {
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT d.id, d.settings, COALESCE(pr.kind, ''), COALESCE(pr.endpoint, ''),
		COALESCE(pr.platform, ''), COALESCE(pr.p256dh, ''), COALESCE(pr.auth, ''), d.public_key
		FROM devices d LEFT JOIN push_registrations pr ON pr.device_id = d.id WHERE d.user_id = ?`, n.UserID)
	if err != nil {
		p.log.Warn("notify: load devices", "err", err)
		return
	}
	var targets []pushTarget
	for rows.Next() {
		var t pushTarget
		if err := rows.Scan(&t.DeviceID, &t.Settings, &t.Kind, &t.Endpoint, &t.Platform, &t.P256dh, &t.Auth, &t.PublicKey); err == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()

	lang := p.userLocale(ctx, n.UserID).Lang
	n = localizeNotification(lang, n)
	mn := toMailNotification(n)
	if n.Count > 0 && n.Subject != "" {
		// A summary: "12 more new messages" is what it says.
		mn.Title, mn.Body = i18n.Translate(lang, n.Subject), ""
	} else {
		mn.Title = i18n.T(lang, mn.Title)
	}
	preview := false
	if _, err := p.AccountSetting(ctx, n.UserID, "notifyPreviewOnMobile", &preview); err != nil {
		preview = false
	}
	mobile := mobilePayload(n, mn, preview)
	mobile.Title, mobile.Subtitle = i18n.T(lang, mobile.Title), i18n.T(lang, mobile.Subtitle)
	generic := i18n.T(lang, genericTitle(n.Kind))
	wsMsg := wsNotification{Type: "notification", Notification: mn}

	var relayMsgs []relayMessage
	relayDevice := map[string]string{} // token → device id
	for _, t := range targets {
		ds := mergeOverrides(DefaultDeviceSettings(), parseOverrides(t.Settings))
		if !ds.Notifications {
			continue
		}
		if p.ws.deviceConnected(t.DeviceID) {
			p.ws.sendDevice(t.DeviceID, wsMsg)
			// A browser or desktop app that is open needs nothing more. A phone
			// gets the push as well: its connection often still looks alive
			// after the system has suspended the app, and the app itself keeps
			// the banner away while it is in front.
			// The Mac app is different: its connection is its engine's, which
			// lives exactly as long as the app, and it posts its own
			// notification from this message.
			if (t.Kind != "relay" && t.Kind != "unifiedpush") || t.Platform == "macos" {
				continue
			}
		}
		switch t.Kind {
		case "webpush":
			p.sendWebPush(ctx, t, mn)
		case "unifiedpush":
			p.sendUnifiedPush(ctx, t, sealFor(mobile, generic, t.PublicKey))
		case "relay":
			if p.cfg.RelayURL == "" {
				continue
			}
			// One notification per message: a second message in the same
			// conversation must not replace the first (the thread id still
			// groups them on the phone).
			pl := mobile
			pl.Sound = pushSound(ds.Sound, n.Sound)
			relayMsgs = append(relayMsgs, relayMessage{Platform: relayPlatform(t.Platform), Token: t.Endpoint, Payload: sealFor(pl, generic, t.PublicKey), CollapseKey: collapseKey(n, mn), Priority: "high"})
			relayDevice[t.Endpoint] = t.DeviceID
		}
	}
	if len(relayMsgs) > 0 {
		results, err := p.relayPush(ctx, relayMsgs)
		if err != nil {
			p.log.Warn("relay push failed", "err", err)
			return
		}
		for _, res := range results {
			if res.Unregistered {
				p.dropRegistration(relayDevice[res.Token], res.Token)
			} else if !res.OK {
				p.log.Debug("relay push rejected", "error", res.Error)
			}
		}
	}
}

// collapseKey is the APNs collapse id / FCM tag of a push: the message for
// new mail; for reminders the conversation and kind, so a reminder that fires
// again replaces the older one.
func collapseKey(n core.Notification, mn MailNotification) string {
	switch {
	case n.Kind == core.NotifyMail && n.MessageID != "":
		return n.MessageID
	case n.ThreadID != "":
		return mn.Kind + ":" + n.ThreadID
	}
	return mn.ID
}

// relayPlatform is the platform the relay knows a device by. A Mac is an APNs
// device of the same app as the iPhone (one bundle id, one topic), so relays
// that only know "ios" and "android" deliver to it unchanged.
func relayPlatform(p string) string {
	if p == "macos" {
		return "ios"
	}
	return p
}

// dropRegistration deletes a dead push registration (410 / unregistered).
func (p *Platform) dropRegistration(deviceID, endpoint string) {
	if deviceID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var userID string
		if err := tx.QueryRowContext(ctx, `SELECT user_id FROM push_registrations WHERE device_id = ? AND endpoint = ?`, deviceID, endpoint).Scan(&userID); err != nil {
			return nil // already gone or replaced
		}
		if _, err := tx.Exec(`DELETE FROM push_registrations WHERE device_id = ? AND endpoint = ?`, deviceID, endpoint); err != nil {
			return err
		}
		return p.emitDevice(ctx, tx, userID, deviceID)
	})
	if err != nil {
		p.log.Warn("drop push registration", "err", err)
	} else {
		p.log.Info("removed expired push registration", "device", deviceID)
	}
}

// sendUnifiedPush POSTs the JSON payload to the UnifiedPush endpoint.
func (p *Platform) sendUnifiedPush(ctx context.Context, t pushTarget, pl RelayPushPayload) {
	body, _ := json.Marshal(pl)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.Endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	resp, err := p.lanPushHTTPClient().Do(req)
	if err != nil {
		p.log.Debug("unifiedpush delivery failed", "err", err)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		p.dropRegistration(t.DeviceID, t.Endpoint)
	}
}
