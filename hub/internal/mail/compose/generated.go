package compose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// Messages the Hub writes itself: emoji reactions (POST /messages/{id}/react)
// and read receipts (POST /messages/{id}/read-receipt). They go through the
// outbox like any send (retries, failure notifications; a reaction keeps the
// undo window) but never show up as drafts: their draft row is created in
// the outbox right away, and canceling drops it.

const (
	kindReaction = "reaction"
	kindReceipt  = "receipt"
)

// receiptData is the machine-readable part of a read receipt (RFC 8098).
type receiptData struct {
	Fields [][2]string `json:"fields"`
}

// maxReactionRecipients follows Gmail's limit for reactions (To + Cc).
const maxReactionRecipients = 20

// queueGenerated puts a message the Hub wrote into the outbox.
func (s *Service) queueGenerated(ctx context.Context, userID, deviceID, identityID, threadID string, data draftData, undo int) (*mailapi.OutboxItem, error) {
	row := &draftRow{ID: s.newID(ids.Draft), UserID: userID, State: "queued", IdentityID: identityID, ThreadID: threadID, Data: data}
	item, err := s.planSend(ctx, userID, row, sendRequest{UndoSeconds: &undo})
	if err != nil {
		return nil, err
	}
	enc, err := json.Marshal(data)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`INSERT INTO compose_drafts(`+draftCols+`) VALUES (?, ?, 'queued', ?, ?, ?, ?, ?, ?)`,
			row.ID, userID, item.IdentityID, nullString(threadID), string(enc), item.CreatedAt, item.CreatedAt, nullString(deviceID)); err != nil {
			return err
		}
		if err := insertOutbox(tx, item); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, userID, "outbox", item.ID, item.toAPI())
	})
	if err != nil {
		return nil, txErr(err)
	}
	at, _ := store.ParseTime(item.SendAt)
	s.sched.add(schedEntry{at: at, id: item.ID, userID: userID})
	out := item.toAPI()
	return &out, nil
}

// ownAddresses returns a test for the user's own addresses (identities and
// the mailbox addresses of the given mailboxes).
func (s *Service) ownAddresses(ctx context.Context, userID string, mailboxIDs ...string) (func(mailapi.Address) bool, []mailapi.Identity, error) {
	idents, err := s.core.Identities(ctx, userID)
	if err != nil {
		return nil, nil, httpx.Internal(err)
	}
	var extra []string
	for _, id := range mailboxIDs {
		if e, err := s.core.MailboxEmail(ctx, userID, id); err == nil {
			extra = append(extra, e)
		}
	}
	return func(a mailapi.Address) bool { return IsOwnAddress(a.Email, idents, extra...) }, idents, nil
}

// userLocale is the language (and zone) the Hub writes in for the user.
func (s *Service) userLocale(ctx context.Context, userID string) (i18n.Locale, *time.Location) {
	return i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, userID, i18n.Device{})
}

// ─── reactions ───

type reactRequest struct {
	Emoji string `json:"emoji"`
}

func (s *Service) handleReact(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req reactRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	item, err := s.react(r.Context(), p.UserID, p.DeviceID, r.PathValue("id"), req.Emoji)
	if err != nil {
		return err
	}
	return httpx.OK(w, item)
}

// react queues a reaction mail in Gmail's email-reaction format.
func (s *Service) react(ctx context.Context, userID, deviceID, messageID, emoji string) (*mailapi.OutboxItem, error) {
	emoji = strings.TrimSpace(emoji)
	if !mailmime.SingleEmoji(emoji) {
		return nil, httpx.BadRequest("Pick exactly one emoji")
	}
	msg, err := s.core.Message(ctx, userID, messageID)
	if err != nil {
		return nil, coreErr(err, "Message")
	}
	if msg.ListUnsubscribe != nil {
		return nil, httpx.BadRequest("Reactions aren't available for mailing-list mail")
	}
	if msg.IsDraft {
		return nil, httpx.BadRequest("You can't react to a draft")
	}
	mid := trimAngle(msg.MessageIDHeader)
	if cleanMessageIDHeader(mid) == "" {
		return nil, httpx.BadRequest("This message can't get a reaction")
	}
	own, _, err := s.ownAddresses(ctx, userID, msg.MailboxID)
	if err != nil {
		return nil, err
	}
	if own(msg.From) {
		return nil, httpx.BadRequest("You can't react to your own message")
	}
	all := map[string]bool{}
	addressed := false
	for _, a := range append(append([]mailapi.Address{}, msg.To...), msg.Cc...) {
		all[lowerEmail(a.Email)] = true
		if own(a) {
			addressed = true
		}
	}
	if !addressed {
		return nil, httpx.BadRequest("Reactions are only available for mail addressed to you in To or Cc")
	}
	if len(all) > maxReactionRecipients {
		return nil, httpx.BadRequest("Reactions are only available for mail with at most %d recipients", maxReactionRecipients)
	}
	to, cc := replyRecipients(&msg, true, own)
	if len(to)+len(cc) == 0 {
		return nil, httpx.BadRequest("This message has nobody to react to")
	}
	if len(to)+len(cc) > maxReactionRecipients {
		return nil, httpx.BadRequest("Reactions are only available for mail with at most %d recipients", maxReactionRecipients)
	}
	recips := append(append([]mailapi.Address{}, to...), cc...)
	ident, err := PickIdentity(ctx, s.d.Store, s.core, userID, SmartFromInput{Original: &msg, Recipients: recips})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if ident == nil {
		return nil, httpx.BadRequest("Choose a sender identity")
	}
	loc, _ := s.userLocale(ctx, userID)
	who := strings.TrimSpace(ident.Name)
	if who == "" {
		who = ident.Email
	}
	text := i18n.T(loc.Lang, "%s reacted to your message with %s", who, emoji)
	data := draftData{
		To:               to,
		Cc:               cc,
		Subject:          ReplySubject(msg.Subject),
		Text:             text,
		HTML:             "<p>" + html.EscapeString(text) + "</p>",
		InReplyToHeader:  mid,
		ReferencesHeader: append(append([]string{}, msg.References...), mid),
		Kind:             kindReaction,
		Emoji:            emoji,
	}
	return s.queueGenerated(ctx, userID, deviceID, ident.ID, msg.ThreadID, data, s.undoSecondsSetting(ctx, userID))
}

// ─── read receipts ───

type readReceiptRequest struct {
	Send *bool `json:"send"`
}

// Read-receipt answers (mail_read_receipts.state).
const (
	ReceiptSent     = "sent"
	ReceiptDeclined = "declined"
)

func (s *Service) handleReadReceipt(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req readReceiptRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Send == nil {
		return httpx.BadRequest("send is required")
	}
	state, err := s.answerReadReceipt(r.Context(), p.UserID, p.DeviceID, r.PathValue("id"), *req.Send)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]string{"state": state})
}

// ReadReceiptsSetting is AccountSettings.readReceipts ("ask" or "never").
func ReadReceiptsSetting(ctx context.Context, settings interface {
	AccountSetting(ctx context.Context, userID, key string, dst any) (bool, error)
}, userID string) string {
	if settings == nil {
		return "ask"
	}
	var v string
	if ok, err := settings.AccountSetting(ctx, userID, "readReceipts", &v); err != nil || !ok || v != "never" {
		return "ask"
	}
	return "never"
}

// answerReadReceipt records the user's answer to a read-receipt request and,
// for send, queues an RFC 8098 receipt from the identity that received the
// message. An answered request keeps its first answer.
func (s *Service) answerReadReceipt(ctx context.Context, userID, deviceID, messageID string, send bool) (string, error) {
	content, err := s.core.MessageContent(ctx, userID, messageID)
	if err != nil {
		return "", coreErr(err, "Message")
	}
	msg := content.Message
	to := mailmime.ReadReceiptTo(content.Headers)
	if to == "" || !validEmail(to) {
		return "", httpx.BadRequest("The sender didn't ask for a read receipt")
	}
	own, _, err := s.ownAddresses(ctx, userID, msg.MailboxID)
	if err != nil {
		return "", err
	}
	switch {
	case own(msg.From) || msg.IsDraft:
		return "", httpx.BadRequest("This is your own message")
	case msg.ListUnsubscribe != nil || content.Headers.Get("List-Id") != "":
		return "", httpx.BadRequest("Mailing-list mail doesn't get read receipts")
	case s.inFolderRole(ctx, userID, msg, provider.RoleTrash) || s.inFolderRole(ctx, userID, msg, provider.RoleSpam):
		return "", httpx.BadRequest("Mail in Trash or Spam doesn't get read receipts")
	case send && ReadReceiptsSetting(ctx, s.d.Settings, userID) == "never":
		return "", httpx.BadRequest("Read receipts are turned off in your settings")
	}
	state := ReceiptDeclined
	if send {
		state = ReceiptSent
	}
	var prev string
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT state FROM mail_read_receipts WHERE user_id = ? AND message_id = ?`, userID, msg.ID).Scan(&prev)
		if err == nil || !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if prev = ReadReceiptState(ctx, tx, userID, msg.ID); prev != "" {
			return nil // answered on another device (it came with the marks)
		}
		_, err = tx.Exec(`INSERT INTO mail_read_receipts(user_id, message_id, state, answered_at) VALUES (?, ?, ?, ?)`,
			userID, msg.ID, state, store.FormatTime(s.clock.Now()))
		return err
	})
	if err != nil {
		return "", httpx.Internal(err)
	}
	if prev != "" {
		return prev, nil // answered before (on another device, or twice)
	}
	if send {
		if err := s.queueReceipt(ctx, userID, deviceID, content, to); err != nil {
			_ = s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
				_, err := tx.Exec(`DELETE FROM mail_read_receipts WHERE user_id = ? AND message_id = ?`, userID, msg.ID)
				return err
			})
			return "", err
		}
	}
	// Remember the answer on the message's mark so it syncs to the other
	// devices (a failure only means this device keeps it to itself).
	if rec, ok := s.core.(interface {
		RecordReceiptAnswer(ctx context.Context, userID, messageID, state string) error
	}); ok {
		if err := rec.RecordReceiptAnswer(ctx, userID, msg.ID, state); err != nil {
			s.log.Warn("read receipt: sync answer", "err", err)
		}
	}
	return state, nil
}

func (s *Service) inFolderRole(ctx context.Context, userID string, msg mailapi.Message, role provider.FolderRole) bool {
	id, _, err := s.core.FolderByRole(ctx, userID, msg.MailboxID, role)
	if err != nil || id == "" {
		return false
	}
	for _, f := range msg.FolderIDs {
		if f == id {
			return true
		}
	}
	return false
}

// receiptIdentity picks the identity that received the message, in the
// mailbox it arrived in.
func (s *Service) receiptIdentity(ctx context.Context, userID string, content *mailapi.Content) (*mailapi.Identity, error) {
	msg := content.Message
	ident, err := PickIdentity(ctx, s.d.Store, s.core, userID, SmartFromInput{Original: &msg, Headers: content.Headers, MailboxID: msg.MailboxID})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if ident != nil && ident.MailboxID == msg.MailboxID {
		return ident, nil
	}
	idents, err := s.core.Identities(ctx, userID)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	var inMailbox []mailapi.Identity
	for _, id := range idents {
		if id.MailboxID == msg.MailboxID {
			inMailbox = append(inMailbox, id)
		}
	}
	if p := pick(inMailbox, msg.MailboxID); p != nil {
		return p, nil
	}
	if ident != nil {
		return ident, nil
	}
	return nil, httpx.BadRequest("Choose a sender identity")
}

// queueReceipt builds and queues the read receipt (sent right away, no undo).
func (s *Service) queueReceipt(ctx context.Context, userID, deviceID string, content *mailapi.Content, to string) error {
	msg := content.Message
	ident, err := s.receiptIdentity(ctx, userID, content)
	if err != nil {
		return err
	}
	loc, zone := s.userLocale(ctx, userID)
	subject := strings.TrimSpace(msg.Subject)
	if subject == "" {
		subject = i18n.T(loc.Lang, "(no subject)")
	}
	text := i18n.T(loc.Lang, "Your message to %s with the subject \"%s\" was displayed on %s.",
		ident.Email, subject, loc.DateTime(s.clock.Now(), zone)) + "\n\n" +
		i18n.T(loc.Lang, "This receipt only confirms that the message was shown on the recipient's screen. It doesn't mean it was read or understood.")
	fields := [][2]string{
		{"Reporting-UA", domainOrLocal(ident.Email) + "; " + version.ProductName + "/" + version.Version},
		{"Final-Recipient", "rfc822;" + ident.Email},
	}
	if mid := trimAngle(msg.MessageIDHeader); mid != "" {
		fields = append(fields, [2]string{"Original-Message-ID", "<" + mid + ">"})
	}
	fields = append(fields, [2]string{"Disposition", "manual-action/MDN-sent-manually; displayed"})
	data := draftData{
		To:      []mailapi.Address{{Email: to}},
		Subject: i18n.T(loc.Lang, "Read: %s", subject),
		Text:    text,
		Kind:    kindReceipt,
		Receipt: &receiptData{Fields: fields},
	}
	_, err = s.queueGenerated(ctx, userID, deviceID, ident.ID, "", data, 0)
	return err
}

// ReadReceiptState returns the user's answer to a message's read-receipt
// request ("" = not answered).
func ReadReceiptState(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, userID, messageID string) string {
	var st string
	_ = q.QueryRowContext(ctx, `SELECT state FROM mail_read_receipts WHERE user_id = ? AND message_id = ?`, userID, messageID).Scan(&st)
	if st != "" {
		return st
	}
	// Answered on another device: the answer travels on the message's mark.
	_ = q.QueryRowContext(ctx, `SELECT k.receipt_state FROM mail_messages m JOIN mail_marks k
		ON k.user_id = m.user_id AND k.message_id_header = m.mark_key WHERE m.user_id = ? AND m.id = ?`, userID, messageID).Scan(&st)
	return st
}
