package compose

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// maxOriginalAttachmentBytes caps a single forwarded original attachment.
const maxOriginalAttachmentBytes = 50 << 20

type sendJob struct {
	mailboxID          string
	sentFolderRemoteID string
	out                provider.OutgoingMessage
	info               mailapi.SentInfo
	recipients         []mailapi.Address
	// generated: a reaction or read receipt (not remembered for Smart From).
	generated bool
}

// prepareSend loads everything for an outbox item and builds the MIME
// message. Errors are permanent (nothing was sent).
func (s *Service) prepareSend(ctx context.Context, item *outboxRow) (*sendJob, error) {
	row, err := s.loadDraft(ctx, s.d.Store.R, item.UserID, item.DraftID)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return nil, permanentf("The draft for this message no longer exists.")
		}
		return nil, err
	}
	ident, err := s.core.Identity(ctx, item.UserID, item.IdentityID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, permanentf("The sender identity no longer exists.")
		}
		return nil, err
	}
	d := row.Data
	m := &mimebuild.Message{
		From:      mailapi.Address{Name: ident.Name, Email: ident.Email},
		To:        d.To,
		Cc:        d.Cc,
		Subject:   d.Subject,
		Date:      s.clock.Now(),
		MessageID: item.MessageIDHeader,
		UserAgent: s.userAgent,
		Text:      d.Text,
		Boundary:  s.boundary,
	}
	if d.RequestReadReceipt && d.Kind == "" {
		m.DispositionNotificationTo = &mailapi.Address{Name: ident.Name, Email: ident.Email}
	}
	switch d.Kind {
	case kindReaction:
		m.Reaction = &mimebuild.Reaction{Emoji: d.Emoji}
	case kindReceipt:
		if d.Receipt == nil {
			return nil, permanentf("The read receipt is incomplete.")
		}
		m.Report = &mimebuild.Report{Fields: d.Receipt.Fields}
	}
	if ident.ReplyTo != "" && validEmail(ident.ReplyTo) && !strings.EqualFold(ident.ReplyTo, ident.Email) {
		m.ReplyTo = []mailapi.Address{{Email: ident.ReplyTo}}
	}
	// Inline images of the replied-to / forwarded original, by Content-ID.
	origCIDs := map[string]string{}
	if d.InReplyToMessageID != "" {
		if orig, err := s.core.Message(ctx, item.UserID, d.InReplyToMessageID); err == nil {
			if id := trimAngle(orig.MessageIDHeader); id != "" {
				m.InReplyTo = id
				m.References = append(append([]string{}, orig.References...), id)
			}
			addCIDs(origCIDs, orig.Attachments)
		} else if !errors.Is(err, mailapi.ErrNotFound) {
			return nil, err
		}
	}
	if m.InReplyTo == "" && d.InReplyToHeader != "" {
		// The original isn't here (direct mode): use the headers the engine
		// that created the reply captured.
		m.InReplyTo = d.InReplyToHeader
		m.References = append([]string{}, d.ReferencesHeader...)
		if len(m.References) == 0 || m.References[len(m.References)-1] != d.InReplyToHeader {
			m.References = append(m.References, d.InReplyToHeader)
		}
	}
	if d.ForwardOfMessageID != "" {
		if orig, err := s.core.Message(ctx, item.UserID, d.ForwardOfMessageID); err == nil {
			addCIDs(origCIDs, orig.Attachments)
		}
	}

	htmlBody := d.HTML
	if d.PlainText {
		// Plain text: sent as written (its signature is in the text), as
		// format=flowed text/plain only (COMPOSE-HTML.md §7).
		m.PlainText, htmlBody = true, ""
	} else if d.ReplyMode == "" && d.Kind == "" && strings.TrimSpace(ident.SignatureHTML) != "" && !hasSignatureMarker(htmlBody) {
		if strings.TrimSpace(htmlBody) != "" {
			htmlBody = strings.TrimRight(htmlBody, "\n") + "\n" + signatureBlock(ident.ID, ident.SignatureHTML)
		}
		if sig := strings.TrimSpace(mimebuild.HTMLToText(ident.SignatureHTML)); m.Text != "" && sig != "" && !strings.Contains(m.Text, "\n-- \n") {
			// A signature with no text (an empty block) gets no separator.
			m.Text = strings.TrimRight(m.Text, "\n") + "\n\n-- \n" + sig
		}
	}

	// Attachments and inline images.
	uploads := map[string]mailapi.Upload{}
	byCID := map[string]mailapi.Upload{}
	for _, u := range row.Attachments {
		uploads[u.ID] = u
		if u.ContentID != "" {
			byCID[u.ContentID] = u
		}
	}
	res := &imageResolver{s: s, ctx: ctx, userID: item.UserID, uploads: uploads, byCID: byCID, origCIDs: origCIDs,
		usedUploads: map[string]bool{}, attCID: map[string]string{}, seenCID: map[string]bool{}}
	if strings.TrimSpace(htmlBody) != "" {
		htmlBody = prepareRichHTML(htmlBody, ident)
		htmlBody = res.rewrite(htmlBody)
		if res.err != nil {
			return nil, res.err
		}
		htmlBody = restoreForwardImages(htmlBody)
		m.HTML = htmlBody
	}
	m.Inline = res.inline
	if len(m.Inline) > 0 {
		own := map[string]bool{}
		for _, u := range row.Attachments {
			if u.ContentID != "" {
				own[u.ContentID] = true
			}
			own[u.ID+"@postern"] = true
		}
		downscaleInline(m.Inline, htmlBody, own)
	}
	for _, u := range row.Attachments {
		if res.usedUploads[u.ID] {
			continue
		}
		data, err := s.readUpload(ctx, item.UserID, u.ID)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				return nil, permanentf("The attachment %q is no longer available.", u.Filename)
			}
			return nil, err
		}
		m.Attachments = append(m.Attachments, mimebuild.Part{Filename: u.Filename, ContentType: u.ContentType, Data: data})
	}
	if d.ForwardOfMessageID != "" && d.IncludeOriginalAttachments {
		orig, err := s.core.Message(ctx, item.UserID, d.ForwardOfMessageID)
		if err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return nil, permanentf("The forwarded message no longer exists.")
			}
			return nil, err
		}
		for _, a := range orig.Attachments {
			if _, used := res.attCID[a.ID]; used || a.Inline {
				// Inline parts travel with the quoted HTML (when referenced).
				continue
			}
			p, err := s.openAttachment(ctx, item.UserID, a.ID)
			if err != nil {
				return nil, err
			}
			p.ContentID = ""
			m.Attachments = append(m.Attachments, p)
		}
	}

	if ident.Delegation == "onBehalf" {
		// "Ana on behalf of Sales": the signed-in mailbox sends (Microsoft also
		// stamps Sender itself for a shared mailbox's own address).
		if own, err := s.core.MailboxEmail(ctx, item.UserID, ident.MailboxID); err == nil && !strings.EqualFold(own, ident.Email) {
			m.Sender = &mimebuild.Address{Email: own}
		}
	}
	raw, err := mimebuild.Build(m)
	if err != nil {
		return nil, permanentf("Could not build the message: %v", err)
	}
	// Reactions and read receipts are machine reports; only letters are signed.
	if d.Kind == "" {
		if raw, err = s.signMessage(ctx, item.UserID, ident.Email, d.Sign, raw); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	recips := dedupeAddresses(append(append(append([]mailapi.Address{}, d.To...), d.Cc...), d.Bcc...), seen)
	envelope := make([]string, 0, len(recips))
	for _, r := range recips {
		envelope = append(envelope, r.Email)
	}
	job := &sendJob{
		mailboxID: ident.MailboxID,
		out: provider.OutgoingMessage{
			From:       mailapi.Address{Name: ident.Name, Email: ident.Email},
			Recipients: envelope,
			Raw:        raw,
			Delegation: ident.Delegation,
		},
		recipients: recips,
		generated:  d.Kind != "",
		info: mailapi.SentInfo{
			MailboxID:          ident.MailboxID,
			IdentityID:         ident.ID,
			MessageIDHeader:    item.MessageIDHeader,
			InReplyToMessageID: d.InReplyToMessageID,
			ForwardOfMessageID: d.ForwardOfMessageID,
			ThreadID:           row.ThreadID,
			To:                 nonNilAddrs(d.To),
			Cc:                 nonNilAddrs(d.Cc),
			Bcc:                nonNilAddrs(d.Bcc),
			Subject:            d.Subject,
		},
	}
	if item.FollowUpAt != "" {
		if t, err := store.ParseTime(item.FollowUpAt); err == nil && !t.IsZero() {
			job.info.FollowUpAt = &t
		}
	}
	if _, remote, err := s.core.FolderByRole(ctx, item.UserID, ident.MailboxID, provider.RoleSent); err == nil {
		job.sentFolderRemoteID = remote
	}
	return job, nil
}

func addCIDs(dst map[string]string, atts []mailapi.Attachment) {
	for _, a := range atts {
		if cid := trimAngle(a.ContentID); cid != "" {
			if _, ok := dst[cid]; !ok {
				dst[cid] = a.ID
			}
		}
	}
}

func trimAngle(s string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "<"), ">")
}

func (s *Service) openAttachment(ctx context.Context, userID, attID string) (mimebuild.Part, error) {
	rc, meta, err := s.core.OpenAttachment(ctx, userID, attID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return mimebuild.Part{}, permanentf("An attachment of the original message is no longer available.")
		}
		return mimebuild.Part{}, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxOriginalAttachmentBytes+1))
	if err != nil {
		return mimebuild.Part{}, err
	}
	if len(data) > maxOriginalAttachmentBytes {
		return mimebuild.Part{}, permanentf("The attachment %q is too large to forward.", meta.Filename)
	}
	return mimebuild.Part{Filename: meta.Filename, ContentType: meta.ContentType, ContentID: meta.ContentID, Data: data}, nil
}

var (
	srcAttrRe   = regexp.MustCompile(`(?i)(\ssrc\s*=\s*)("[^"]*"|'[^']*')`)
	uploadURLRe = regexp.MustCompile(`/api/v1/uploads/(` + ids.Upload + `_[0-9a-z]+)`)
	attURLRe    = regexp.MustCompile(`/api/v1/attachments/(` + ids.Attachment + `_[0-9a-z]+)`)
	proxyURLRe  = regexp.MustCompile(`/api/v1/proxy/image\?`)
)

// imageResolver rewrites <img src> values in outgoing HTML: Hub upload and
// attachment URLs become cid: references to related MIME parts, image proxy
// URLs go back to the original remote URL, and cid: references are matched
// with the draft's inline uploads.
type imageResolver struct {
	s        *Service
	ctx      context.Context
	userID   string
	uploads  map[string]mailapi.Upload
	byCID    map[string]mailapi.Upload
	origCIDs map[string]string // content id → original attachment id

	inline      []mimebuild.Part
	usedUploads map[string]bool   // upload id → included as inline part
	attCID      map[string]string // original attachment id → content id used
	seenCID     map[string]bool
	dataN       int
	err         error
}

// maxDataImageBytes caps one data: picture in outgoing HTML.
const maxDataImageBytes = 5 << 20

var dataImageRe = regexp.MustCompile(`(?is)^data:(image/(?:png|gif|jpe?g|webp|bmp));base64,([a-z0-9+/=\s]+)$`)

// dataImagePart decodes a base64 data:image URL into a related MIME part.
func dataImagePart(v string) (mimebuild.Part, bool) {
	m := dataImageRe.FindStringSubmatch(v)
	if m == nil {
		return mimebuild.Part{}, false
	}
	b64 := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, m[2])
	if len(b64) > maxDataImageBytes*4/3+4 {
		return mimebuild.Part{}, false
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 {
		return mimebuild.Part{}, false
	}
	ct := strings.ToLower(m[1])
	if ct == "image/jpg" {
		ct = "image/jpeg"
	}
	sniffed, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	if !inlineImageTypes[sniffed] {
		return mimebuild.Part{}, false
	}
	ext := strings.TrimPrefix(sniffed, "image/")
	if ext == "jpeg" {
		ext = "jpg"
	}
	return mimebuild.Part{Filename: "image." + ext, ContentType: sniffed, Data: data}, true
}

func (r *imageResolver) rewrite(h string) string {
	return srcAttrRe.ReplaceAllStringFunc(h, func(m string) string {
		if r.err != nil {
			return m
		}
		sub := srcAttrRe.FindStringSubmatch(m)
		prefix, quoted := sub[1], sub[2]
		q := quoted[:1]
		val := html.UnescapeString(quoted[1 : len(quoted)-1])
		nv, changed := r.resolve(strings.TrimSpace(val))
		if !changed {
			return m
		}
		return prefix + q + html.EscapeString(nv) + q
	})
}

func (r *imageResolver) resolve(v string) (string, bool) {
	lower := strings.ToLower(v)
	switch {
	case strings.HasPrefix(lower, "cid:"):
		cid := v[4:]
		if u, ok := r.byCID[cid]; ok {
			if !r.usedUploads[u.ID] {
				if err := r.addUpload(u, cid); err != nil {
					r.err = err
				}
			}
		} else if attID, ok := r.origCIDs[cid]; ok && !r.seenCID[cid] {
			if p, err := r.s.openAttachment(r.ctx, r.userID, attID); err == nil {
				p.ContentID = cid
				r.seenCID[cid] = true
				r.attCID[attID] = cid
				r.inline = append(r.inline, p)
			}
		}
		return v, false
	case strings.HasPrefix(lower, "data:image/"):
		// A picture embedded in the HTML (pasted into a signature, say):
		// sent as a related part, which mail apps show without asking.
		p, ok := dataImagePart(v)
		if !ok {
			return v, false
		}
		r.dataN++
		p.ContentID = "data" + strconv.Itoa(r.dataN) + "." + r.s.newID(ids.Upload) + "@postern"
		r.inline = append(r.inline, p)
		return "cid:" + p.ContentID, true
	case uploadURLRe.MatchString(v):
		id := uploadURLRe.FindStringSubmatch(v)[1]
		u, ok := r.uploads[id]
		if !ok {
			meta, _, err := r.s.uploadMeta(r.ctx, r.s.d.Store.R, r.userID, id)
			if err != nil && r.s.client() {
				// Direct mode: a signature picture lives on the Hub; copy it.
				if r.s.ensureLocalUpload(r.ctx, r.userID, mailapi.Upload{ID: id, Filename: "image"}) == nil {
					meta, _, err = r.s.uploadMeta(r.ctx, r.s.d.Store.R, r.userID, id)
				}
			}
			if err != nil {
				return v, false
			}
			u = *meta
		}
		cid := u.ContentID
		if cid == "" {
			cid = u.ID + "@postern"
		}
		if !r.usedUploads[u.ID] {
			if err := r.addUpload(u, cid); err != nil {
				r.err = err
				return v, false
			}
		}
		return "cid:" + cid, true
	case attURLRe.MatchString(v):
		id := attURLRe.FindStringSubmatch(v)[1]
		if cid, ok := r.attCID[id]; ok {
			return "cid:" + cid, true
		}
		p, err := r.s.openAttachment(r.ctx, r.userID, id)
		if err != nil {
			// Leave the reference (it will not render for recipients) rather
			// than blocking the send.
			return v, false
		}
		cid := trimAngle(p.ContentID)
		if cid == "" || r.seenCID[cid] {
			cid = id + "@postern"
		}
		p.ContentID = cid
		r.seenCID[cid] = true
		r.attCID[id] = cid
		r.inline = append(r.inline, p)
		return "cid:" + cid, true
	case proxyURLRe.MatchString(v):
		u, err := url.Parse(v)
		if err != nil {
			return v, false
		}
		orig := u.Query().Get("url")
		ou, err := url.Parse(orig)
		if err != nil || (ou.Scheme != "http" && ou.Scheme != "https") || ou.Host == "" {
			return v, false
		}
		return orig, true
	}
	return v, false
}

// restoreForwardImages runs after local files are resolved, since a remote
// URL can itself contain a path like /api/v1/attachments/att_logo.
func restoreForwardImages(h string) string {
	if !strings.Contains(h, sanitize.ForwardImageAttr) {
		return h
	}
	z := xhtml.NewTokenizer(strings.NewReader(h))
	var b strings.Builder
	b.Grow(len(h))
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return b.String()
		}
		if (tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken) || !bytes.Contains(z.Raw(), []byte(sanitize.ForwardImageAttr)) {
			b.Write(z.Raw())
			continue
		}
		raw := string(z.Raw())
		tok := z.Token()
		i := attrIndex(tok.Attr, sanitize.ForwardImageAttr)
		if tok.Data != "img" || i < 0 {
			b.WriteString(raw)
			continue
		}
		u, err := url.Parse(tok.Attr[i].Val)
		tok.Attr = slices.DeleteFunc(tok.Attr, func(a xhtml.Attribute) bool { return a.Key == sanitize.ForwardImageAttr })
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && attrIndex(tok.Attr, "src") < 0 {
			tok.Attr = append(tok.Attr, xhtml.Attribute{Key: "src", Val: u.String()})
		}
		b.WriteString(tok.String())
	}
}

func (r *imageResolver) addUpload(u mailapi.Upload, cid string) error {
	data, err := r.s.readUpload(r.ctx, r.userID, u.ID)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return permanentf("The image %q is no longer available.", u.Filename)
		}
		return err
	}
	r.usedUploads[u.ID] = true
	r.seenCID[cid] = true
	r.inline = append(r.inline, mimebuild.Part{Filename: u.Filename, ContentType: u.ContentType, ContentID: cid, Data: data})
	return nil
}
