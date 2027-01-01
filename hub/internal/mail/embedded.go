package mail

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	netmail "net/mail"
	"path"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/store"
)

// Attached messages (message/rfc822 parts, .eml files) open as messages of
// their own: GET /api/v1/attachments/{id}/message. The parts inside one are
// addressed by nested attachment ids, "<attachment id>~<part>[~<part>…]",
// which work with GET /api/v1/attachments/{id} (and its signed URLs) like any
// other attachment id.

// nestSep separates the parts of a nested attachment id.
const nestSep = "~"

// maxNesting bounds how deep attached messages are opened.
const maxNesting = 8

// splitAttachmentID returns the stored attachment id and the part indexes
// of a nested id.
func splitAttachmentID(id string) (base string, path []int, ok bool) {
	parts := strings.Split(id, nestSep)
	if len(parts) > maxNesting+1 {
		return "", nil, false
	}
	for _, p := range parts[1:] {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return "", nil, false
		}
		path = append(path, n)
	}
	return parts[0], path, parts[0] != ""
}

// isMessageAttachment reports an attachment that is a message of its own.
func isMessageAttachment(contentType, filename string) bool {
	ct := strings.ToLower(contentType)
	return ct == "message/rfc822" || ct == "message/global" || strings.HasSuffix(strings.ToLower(filename), ".eml")
}

// openNested opens part path of the message data (an attached message).
func openNested(data []byte, meta mailapi.AttachmentMeta, path []int) ([]byte, mailapi.AttachmentMeta, error) {
	for _, idx := range path {
		if !isMessageAttachment(meta.ContentType, meta.Filename) {
			return nil, meta, mailapi.ErrNotFound
		}
		p, d, err := mailmime.OpenPart(data, idx)
		if err != nil {
			return nil, meta, mailapi.ErrNotFound
		}
		data = d
		meta = mailapi.AttachmentMeta{Filename: p.Filename, ContentType: p.ContentType, Size: int64(len(d)), Inline: p.Inline, ContentID: p.ContentID}
	}
	return data, meta, nil
}

// EmbeddedMessage is protocol EmbeddedMessage.
type EmbeddedMessage struct {
	Subject         string               `json:"subject"`
	From            mailapi.Address      `json:"from"`
	To              []mailapi.Address    `json:"to"`
	Cc              []mailapi.Address    `json:"cc"`
	Date            string               `json:"date"`
	HTML            string               `json:"html,omitempty"`
	Text            string               `json:"text,omitempty"`
	QuoteLine       *int                 `json:"quoteLine,omitempty"`
	RemoteContent   string               `json:"remoteContent"`
	TrackersBlocked int                  `json:"trackersBlocked"`
	Signature       *MessageSignature    `json:"signature,omitempty"`
	Attachments     []EmbeddedAttachment `json:"attachments"`
}

// EmbeddedAttachment is protocol EmbeddedAttachment.
type EmbeddedAttachment struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Inline      bool   `json:"inline"`
	Message     bool   `json:"message,omitempty"`
	URL         string `json:"url"`
}

// maxEmbeddedSize bounds an attached message opened as a message.
const maxEmbeddedSize = 64 << 20

func (s *Service) hAttachmentMessage(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	remote := r.URL.Query().Get("remote")
	switch remote {
	case "", "load", "block":
	default:
		return httpx.BadRequest("remote must be load or block")
	}
	rc, meta, err := s.OpenAttachment(r.Context(), p.UserID, id)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Attachment")
		}
		return bodyErr(err)
	}
	defer rc.Close()
	if !isMessageAttachment(meta.ContentType, meta.Filename) {
		return httpx.BadRequest("This attachment is not a message.")
	}
	raw, err := io.ReadAll(io.LimitReader(rc, maxEmbeddedSize+1))
	if err != nil {
		return bodyErr(err)
	}
	if len(raw) > maxEmbeddedSize {
		return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "The attached message is too large to open.")
	}
	allowed := remote == "load" || remote == "" && s.prefs(r.Context(), p.UserID).RemoteImages == "allow"
	out, err := s.embeddedMessage(r.Context(), p.UserID, id, raw, allowed)
	if err != nil {
		return httpx.BadRequest("The attached message cannot be read.")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return httpx.OK(w, out)
}

// embeddedMessage decodes an attached message (id: its attachment id).
func (s *Service) embeddedMessage(ctx context.Context, userID, id string, raw []byte, remote bool) (*EmbeddedMessage, error) {
	parsed, err := mailmime.Parse(raw)
	if err != nil {
		return nil, err
	}
	h := parsed.Headers
	out := &EmbeddedMessage{
		Subject: strings.TrimSpace(h.Get("Subject")), To: addressList(h.Get("To")), Cc: addressList(h.Get("Cc")),
		RemoteContent: "none", Attachments: []EmbeddedAttachment{},
	}
	if from := addressList(h.Get("From")); len(from) > 0 {
		out.From = from[0]
	}
	if d, err := netmail.ParseDate(h.Get("Date")); err == nil {
		out.Date = d.UTC().Format(time.RFC3339)
	}
	out.Text = parsed.Text
	if out.Text == "" && parsed.HTML != "" {
		out.Text = mailmime.HTMLToText(parsed.HTML)
	}
	if i := sanitize.QuoteLine(out.Text); i >= 0 {
		out.QuoteLine = &i
	}
	exp := s.urlExpiry()
	cids := map[string]string{}
	for _, a := range parsed.Attachments {
		aid := id + nestSep + strconv.Itoa(a.Index)
		u := s.signedAttachmentURL(aid, userID, exp)
		if a.ContentID != "" {
			cids[strings.ToLower(a.ContentID)] = u
		}
		out.Attachments = append(out.Attachments, EmbeddedAttachment{ID: aid, Filename: a.Filename, ContentType: a.ContentType,
			Size: a.Size, Inline: a.Inline, Message: isMessageAttachment(a.ContentType, a.Filename), URL: u})
	}
	if parsed.HTML != "" {
		res := sanitize.HTML(parsed.HTML, sanitize.Options{
			Remote:   remote,
			ProxyURL: func(u string) string { return s.signer.UserURL(u, userID, exp) },
			CIDURL: func(cid string) (string, bool) {
				u, ok := cids[strings.ToLower(strings.Trim(cid, "<>"))]
				return u, ok
			},
		})
		out.HTML, out.RemoteContent, out.TrackersBlocked = res.HTML, res.RemoteContent, res.TrackersBlocked
	}
	if looksSigned(raw) {
		email := ""
		if out.From.Email != "" {
			email = out.From.Email
		}
		out.Signature = s.verifySignature(ctx, userID, raw, email, out.Text)
	}
	return out, nil
}

// addressList parses an address header (decoded) leniently.
func addressList(v string) []mailapi.Address {
	out := []mailapi.Address{}
	if strings.TrimSpace(v) == "" {
		return out
	}
	list, err := netmail.ParseAddressList(v)
	if err != nil {
		for _, part := range strings.Split(v, ",") {
			if a, err := netmail.ParseAddress(strings.TrimSpace(part)); err == nil {
				out = append(out, mailapi.Address{Name: a.Name, Email: strings.ToLower(a.Address)})
			} else if t := strings.Trim(strings.TrimSpace(part), "<>"); strings.Contains(t, "@") {
				out = append(out, mailapi.Address{Email: strings.ToLower(t)})
			}
		}
		return out
	}
	for _, a := range list {
		out = append(out, mailapi.Address{Name: a.Name, Email: strings.ToLower(a.Address)})
	}
	return out
}

// ─── download all as zip ───

// maxZipTotal bounds the attachments put into one zip.
const maxZipTotal = 2 << 30

// hAttachmentsZip serves GET /api/v1/messages/{id}/attachments.zip: every
// attachment that is not shown inside the body (TNEF expanded).
func (s *Service) hAttachmentsZip(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	m, err := s.ensureBody(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return bodyErr(err)
	}
	atts, err := s.loadAttachments(r.Context(), s.d.Store.R, []string{m.ID})
	if err != nil {
		return err
	}
	var list []mailapi.Attachment
	var total int64
	for _, a := range atts[m.ID] {
		// (The invitation listed for forwarding is not one of the files.)
		if !a.Inline && !(a.Filename == mailmime.InviteName && a.ContentType == "text/calendar" && a.ContentID == "") {
			list = append(list, a)
			total += a.Size
		}
	}
	if len(list) == 0 {
		return httpx.NotFound("Attachments")
	}
	if total > maxZipTotal {
		return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "These attachments are too large to download together.")
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", contentDisposition("attachment", safeFilename(m.Subject, "attachments")+".zip"))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	modified, _ := store.ParseTime(m.ReceivedAt)
	zw := zip.NewWriter(w)
	used := map[string]bool{}
	started := false
	for _, a := range list {
		rc, _, err := s.OpenAttachment(r.Context(), p.UserID, a.ID)
		if err != nil {
			if !started {
				return bodyErr(err)
			}
			s.log.Warn("zip attachment", "attachment", a.ID, "err", err)
			continue // the response has started: leave it out
		}
		started = true
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: uniqueName(used, zipName(a.Filename)), Method: zip.Deflate, Modified: modified})
		if err == nil {
			_, err = io.Copy(fw, rc)
		}
		rc.Close()
		if err != nil {
			return nil // the client went away
		}
	}
	_ = zw.Close()
	return nil
}

// zipName makes a file name safe inside a zip (no directories).
func zipName(name string) string {
	name = path.Base(strings.ReplaceAll(safeFilename(name, "attachment"), `\`, "_"))
	if name == "." || name == "/" || name == ".." {
		name = "attachment"
	}
	return name
}

// uniqueName returns name, or "name (2).ext" when it is taken.
func uniqueName(used map[string]bool, name string) string {
	key := strings.ToLower(name)
	if !used[key] {
		used[key] = true
		return name
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !used[strings.ToLower(cand)] {
			used[strings.ToLower(cand)] = true
			return cand
		}
	}
}
