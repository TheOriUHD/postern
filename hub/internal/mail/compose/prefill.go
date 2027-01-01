package compose

import (
	"context"
	"html"
	"net/http"
	netmail "net/mail"
	"regexp"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

type prefillRequest struct {
	Mode      string `json:"mode"`
	MessageID string `json:"messageId"`
	PlainText bool   `json:"plainText"`
}

func (s *Service) handlePrefill(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req prefillRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	in, err := s.prefill(r.Context(), p.UserID, req.Mode, req.MessageID, i18n.FromRequest(r), req.PlainText)
	if err != nil {
		return err
	}
	return httpx.OK(w, in)
}

// Subject prefixes (case-insensitive, optional "[n]"/"(n)" counter, ASCII or
// full-width colon, optional space before the colon as in French).
var (
	replyPrefixRe   = regexp.MustCompile(`(?i)^\s*(re|aw|sv|antw|vs|ref|odp|rif|res|atb|ynt)\s*(\[\d+\]|\(\d+\))?\s*[:：]\s*`)
	forwardPrefixRe = regexp.MustCompile(`(?i)^\s*(fwd?|wg|tr|rv|enc|doorst)\s*(\[\d+\]|\(\d+\))?\s*[:：]\s*`)
)

func stripPrefixes(subject string, re *regexp.Regexp) string {
	s := strings.TrimSpace(subject)
	for i := 0; i < 20; i++ {
		loc := re.FindStringIndex(s)
		if loc == nil {
			break
		}
		s = strings.TrimSpace(s[loc[1]:])
	}
	return s
}

// ReplySubject returns "Re: <subject>" without stacking reply prefixes
// ("Re: Re:", "AW: Re:", "RE[2]:" all collapse).
func ReplySubject(subject string) string {
	return strings.TrimSpace("Re: " + stripPrefixes(subject, replyPrefixRe))
}

// ForwardSubject returns "Fwd: <subject>" without stacking forward prefixes
// ("Fwd: Fw:", "WG:", "TR:" collapse; reply prefixes are kept).
func ForwardSubject(subject string) string {
	return strings.TrimSpace("Fwd: " + stripPrefixes(subject, forwardPrefixRe))
}

// prefill builds a reply or forward. dev is the asking device: the
// attribution line and forward header are written in the user's language and
// the date in the device's time zone. plain answers a plain-text draft
// (COMPOSE-HTML.md §7).
func (s *Service) prefill(ctx context.Context, userID, mode, messageID string, dev i18n.Device, plain bool) (*mailapi.DraftInput, error) {
	switch mode {
	case "reply", "replyAll", "forward":
	default:
		return nil, httpx.BadRequest("mode must be reply, replyAll or forward")
	}
	if messageID == "" {
		return nil, httpx.BadRequest("messageId is required")
	}
	load := s.core.MessageContent
	if !plain {
		load = s.core.ForwardContent
	}
	content, err := load(ctx, userID, messageID)
	if err != nil {
		return nil, coreErr(err, "Message")
	}
	msg := content.Message
	idents, err := s.core.Identities(ctx, userID)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	own := func(a mailapi.Address) bool { return IsOwnAddress(a.Email, idents, content.MailboxEmail) }

	in := &mailapi.DraftInput{
		To:            []mailapi.Address{},
		Cc:            []mailapi.Address{},
		Bcc:           []mailapi.Address{},
		AttachmentIDs: []string{},
		ReplyMode:     mode,
	}
	switch mode {
	case "reply", "replyAll":
		in.Subject = ReplySubject(msg.Subject)
		in.InReplyToMessageID = msg.ID
		in.To, in.Cc = replyRecipients(&msg, mode == "replyAll", own)
		// Reply headers travel with the draft so the Hub can thread the reply
		// even when it doesn't have the original (direct mode).
		if id := trimAngle(msg.MessageIDHeader); id != "" {
			in.InReplyToHeader = id
			in.ReferencesHeader = append(append([]string{}, msg.References...), id)
		}
	case "forward":
		in.Subject = ForwardSubject(msg.Subject)
		in.ForwardOfMessageID = msg.ID
		for _, a := range msg.Attachments {
			if !a.Inline {
				in.IncludeOriginalAttachments = true
				break
			}
		}
		// The original's files are attached when the message is sent, by
		// whoever sends it. A device sends from its own copy; only a send it
		// hands to the Hub needs the files there, and they are copied then, in
		// the background (ClaimHandoffs). Opening the composer never waits
		// for an upload (D-018).
	}

	ident, err := PickIdentity(ctx, s.d.Store, s.core, userID, SmartFromInput{
		Original:   &msg,
		Headers:    content.Headers,
		Recipients: append(append([]mailapi.Address{}, in.To...), in.Cc...),
	})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	sig := ""
	below := false
	if ident != nil {
		id := ident.ID
		in.IdentityID = &id
		// The signature for replies and forwards (it may differ from the
		// one for new mail, or be none).
		if strings.TrimSpace(ident.SignatureReplyHTML) != "" {
			sig = signatureBlock(ident.ID, ident.SignatureReplyHTML)
		} else {
			// None: an empty marker, so sending adds no signature either.
			sig = `<span data-mc-signature="none"></span>`
		}
		below = ident.SignaturePlacement == mailapi.SignatureBelow
	}

	date := originalDate(content)
	loc, zone := i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, userID, dev)
	// A message without a From line still needs a name in front of "wrote:".
	if msg.From.Name == "" && msg.From.Email == "" {
		msg.From.Email = i18n.T(loc.Lang, "Unknown sender")
	}
	if plain {
		in.PlainText = true
		in.Text = plainQuoteBlock(mode, loc, zone, sig, below, &msg, date, originalText(content))
		return in, nil
	}
	quoted := originalHTML(content)
	in.HTML = quoteBlock(mode, loc, zone, sig, below, &msg, date, quoted)
	return in, nil
}

// quoteBlock is the body a reply or forward starts with: an empty line, the
// signature (or, with below, after the quote), then the quoted original ("On …, … wrote:") or the forwarded
// message with its header, in the user's language; dates in zone (nil keeps
// the original's own zone).
func quoteBlock(mode string, loc i18n.Locale, zone *time.Location, sig string, below bool, msg *mailapi.Message, date time.Time, quoted string) string {
	tr := func(s string) string { return i18n.T(loc.Lang, s) }
	var b strings.Builder
	b.WriteString("<p><br></p>\n")
	if sig != "" && !below {
		b.WriteString(sig)
		b.WriteString("\n")
	}
	if mode == "forward" {
		b.WriteString(`<div class="mc-forward">` + html.EscapeString(tr("---------- Forwarded message ---------")) + "<br>\n")
		b.WriteString(tr("From:") + " " + html.EscapeString(formatPerson(msg.From)) + "<br>\n")
		if !date.IsZero() {
			b.WriteString(tr("Date:") + " " + html.EscapeString(loc.DateTime(date, zone)) + "<br>\n")
		}
		b.WriteString(tr("Subject:") + " " + html.EscapeString(msg.Subject) + "<br>\n")
		if len(msg.To) > 0 {
			b.WriteString(tr("To:") + " " + html.EscapeString(formatPeople(msg.To)) + "<br>\n")
		}
		if len(msg.Cc) > 0 {
			b.WriteString(tr("Cc:") + " " + html.EscapeString(formatPeople(msg.Cc)) + "<br>\n")
		}
		b.WriteString("<br>\n")
		b.WriteString(quoted)
		b.WriteString("\n</div>")
	} else {
		attribution := i18n.T(loc.Lang, "On %s, %s wrote:", loc.DateTime(date, zone), formatPerson(msg.From))
		if date.IsZero() {
			attribution = i18n.T(loc.Lang, "%s wrote:", formatPerson(msg.From))
		}
		b.WriteString(`<div class="mc-quote">` + "\n")
		b.WriteString(`<div class="mc-attribution">` + html.EscapeString(attribution) + "</div>\n")
		b.WriteString(`<blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">` + "\n")
		b.WriteString(quoted)
		b.WriteString("\n</blockquote>\n</div>")
	}
	if sig != "" && below {
		// Bottom-posting: the signature goes under the quoted text.
		b.WriteString("\n")
		b.WriteString(sig)
	}
	return b.String()
}

// copyAttachmentsToHub uploads the original's (non-inline) attachments to
// the Hub (client mode) and returns the upload IDs. The Hub sends a
// scheduled message and may not have the original.
func (s *Service) copyAttachmentsToHub(ctx context.Context, userID string, atts []mailapi.Attachment) ([]string, error) {
	out := []string{}
	for _, a := range atts {
		if a.Inline {
			continue
		}
		rc, meta, err := s.core.OpenAttachment(ctx, userID, a.ID)
		if err != nil {
			return nil, coreErr(err, "Attachment")
		}
		ct := meta.ContentType
		if ct == "" {
			ct = a.ContentType
		}
		name := meta.Filename
		if name == "" {
			name = a.Filename
		}
		up, err := s.control.Upload(ctx, name, ct, rc)
		rc.Close()
		if err != nil {
			return nil, &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
				Message: "Couldn't copy the attachments to the Hub. Try again when you're online.", Err: err}
		}
		out = append(out, up.ID)
	}
	return out, nil
}

func replyRecipients(msg *mailapi.Message, all bool, own func(mailapi.Address) bool) (to, cc []mailapi.Address) {
	fromSelf := own(msg.From)
	primary := msg.ReplyTo
	if len(primary) == 0 {
		primary = []mailapi.Address{msg.From}
	}
	switch {
	case fromSelf:
		// Replying to our own message continues the conversation with its recipients.
		to = append(to, msg.To...)
		if all {
			cc = append(cc, msg.Cc...)
		}
	case all:
		to = append(append(to, primary...), msg.To...)
		cc = append(cc, msg.Cc...)
	default:
		to = append(to, primary...)
	}
	to, cc = normalizeAddresses(to), normalizeAddresses(cc)
	if all || fromSelf {
		withoutOwn := func(l []mailapi.Address) []mailapi.Address {
			out := make([]mailapi.Address, 0, len(l))
			for _, a := range l {
				if !own(a) {
					out = append(out, a)
				}
			}
			return out
		}
		fTo, fCc := withoutOwn(to), withoutOwn(cc)
		// A note to self (only own addresses) keeps its recipients.
		if len(fTo)+len(fCc) > 0 || !fromSelf {
			to, cc = fTo, fCc
		}
	}
	if fromSelf && len(to)+len(cc) == 0 {
		to = normalizeAddresses(primary)
	}
	seen := map[string]bool{}
	to = dedupeAddresses(to, seen)
	cc = dedupeAddresses(cc, seen)
	if len(to) == 0 && len(cc) > 0 {
		to, cc = cc[:1], cc[1:]
	}
	return to, cc
}

func signatureBlock(identityID, sigHTML string) string {
	return `<div class="mc-signature" data-mc-signature="` + html.EscapeString(identityID) + `">` + sigHTML + `</div>`
}

// signatureMarkerRe finds an element carrying a signature marker:
// data-mc-signature (what the Hub and current clients write) or
// data-signature (what older web clients wrote). It matches the attribute
// inside a tag only, never the words in a message's text.
var signatureMarkerRe = regexp.MustCompile(`(?i)<[a-z][^<>]*\sdata-(?:mc-)?signature(?:[\s=/>])`)

// hasSignatureMarker reports whether the HTML already contains a signature
// block (possibly emptied by the user, which means "no signature"). Both
// markers count: a draft written by an older client must not get a second
// signature when it is sent.
func hasSignatureMarker(h string) bool {
	return signatureMarkerRe.MatchString(h)
}

func formatPerson(a mailapi.Address) string {
	if a.Name != "" && !strings.EqualFold(a.Name, a.Email) {
		return a.Name + " <" + a.Email + ">"
	}
	return a.Email
}

func formatPeople(l []mailapi.Address) string {
	parts := make([]string, len(l))
	for i, a := range l {
		parts[i] = formatPerson(a)
	}
	return strings.Join(parts, ", ")
}

// originalDate prefers the original Date header (the exact instant; the
// quote shows it in the user's zone).
func originalDate(c *mailapi.Content) time.Time {
	if c.Headers != nil {
		if v := c.Headers.Get("Date"); v != "" {
			if t, err := netmail.ParseDate(v); err == nil {
				return t
			}
		}
	}
	t, _ := store.ParseTime(c.Message.Date)
	return t
}

// originalHTML returns the original body as an HTML fragment for quoting.
func originalHTML(c *mailapi.Content) string {
	if strings.TrimSpace(c.HTML) != "" {
		return bodyInner(c.HTML)
	}
	return textToHTML(c.Text)
}

// textToHTML escapes plain text and keeps its line structure.
func textToHTML(t string) string {
	t = strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n")
	t = strings.TrimRight(t, "\n")
	if t == "" {
		return ""
	}
	return `<div dir="auto" style="white-space:pre-wrap">` + strings.ReplaceAll(html.EscapeString(t), "\n", "<br>\n") + `</div>`
}

// bodyInner extracts the contents of <body> from a full HTML document.
func bodyInner(h string) string {
	l := strings.ToLower(h)
	if !strings.Contains(l, "<body") && !strings.Contains(l, "<html") {
		return h
	}
	doc, err := xhtml.Parse(strings.NewReader(h))
	if err != nil {
		return h
	}
	var body *xhtml.Node
	var find func(*xhtml.Node)
	find = func(n *xhtml.Node) {
		if body != nil {
			return
		}
		if n.Type == xhtml.ElementNode && n.DataAtom == atom.Body {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if body == nil {
		return h
	}
	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if err := xhtml.Render(&b, c); err != nil {
			return h
		}
	}
	return strings.TrimSpace(b.String())
}
