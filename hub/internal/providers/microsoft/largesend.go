package microsoft

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Graph's sendMail (and message creation from MIME) takes at most 4 MB of
// base64. A larger message is sent in three parts (SY-07): its attachments
// are cut out of the MIME source, the rest is created as a draft from MIME,
// each attachment is added to the draft (directly below smallAttachment,
// through an upload session above, up to 150 MB) and the draft is sent.

const (
	smallAttachment = 3 << 20
	// uploadChunk must be a multiple of 320 KiB (Graph upload sessions).
	uploadChunk = 320 << 10 * 12
	// maxLargeSend is Graph's limit for one attachment upload.
	maxLargeSend = 150 << 20
)

// errMaybeSent: the /send call failed without an answer; the message may
// have gone out, so it is not repeated.
var errMaybeSent = errors.New("the connection to Microsoft was lost while sending, so the message may already have been sent. " +
	"Check your Sent Items before sending it again")

type cutAttachment struct {
	name, contentType, contentID string
	inline                       bool
	data                         []byte
}

// sendLarge sends raw (Bcc already added) through a draft.
func (a *Adapter) sendLarge(ctx context.Context, root string, raw []byte) (provider.SendResult, error) {
	if len(raw) > maxLargeSend {
		return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("microsoft: message too large (%d bytes, limit %d)", len(raw), maxLargeSend)}
	}
	rest, atts, err := cutAttachments(raw)
	if err != nil {
		return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("microsoft: message too large for sendMail and its attachments cannot be separated: %w", err)}
	}
	enc := []byte(base64.StdEncoding.EncodeToString(rest))
	if len(enc) > maxSendBase64 {
		return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("microsoft: message text too large for Graph (%d bytes base64, limit %d)", len(enc), maxSendBase64)}
	}
	data, _, err := a.request(ctx, http.MethodPost, root+"/messages", enc, "text/plain", 0)
	if err != nil {
		return provider.SendResult{}, err
	}
	var draft struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &draft); err != nil || draft.ID == "" {
		return provider.SendResult{}, fmt.Errorf("microsoft: creating the draft: no id in the response")
	}
	discard := func() {
		_, _, _ = a.request(context.WithoutCancel(ctx), http.MethodDelete, root+"/messages/"+url.PathEscape(draft.ID), nil, "", 0)
	}
	base := root + "/messages/" + url.PathEscape(draft.ID)
	for _, at := range atts {
		if err := a.addAttachment(ctx, base, at); err != nil {
			discard()
			return provider.SendResult{}, err
		}
	}
	_, hdr, err := a.request(ctx, http.MethodPost, base+"/send", nil, "", 0)
	if err != nil {
		if hdr == nil && ctx.Err() == nil && !provider.IsAuthError(err) {
			// No answer at all: the send may have happened.
			return provider.SendResult{}, &provider.PermanentError{Err: provider.MaybeSent(fmt.Errorf("%w (%v)", errMaybeSent, err))}
		}
		discard()
		return provider.SendResult{}, err
	}
	return provider.SendResult{}, nil
}

func (a *Adapter) addAttachment(ctx context.Context, base string, at cutAttachment) error {
	if len(at.data) < smallAttachment {
		return a.sendJSON(ctx, http.MethodPost, base+"/attachments", map[string]any{
			"@odata.type":  "#microsoft.graph.fileAttachment",
			"name":         at.name,
			"contentType":  at.contentType,
			"contentBytes": base64.StdEncoding.EncodeToString(at.data),
			"isInline":     at.inline,
			"contentId":    at.contentID,
		}, nil)
	}
	item := map[string]any{"attachmentType": "file", "name": at.name, "size": len(at.data), "contentType": at.contentType}
	if at.inline {
		item["isInline"], item["contentId"] = true, at.contentID
	}
	var sess struct {
		UploadURL string `json:"uploadUrl"`
	}
	if err := a.sendJSON(ctx, http.MethodPost, base+"/attachments/createUploadSession", map[string]any{"AttachmentItem": item}, &sess); err != nil {
		return err
	}
	u, err := url.Parse(sess.UploadURL)
	if err != nil || u.Scheme != "https" && !a.insecureUploads() {
		return &provider.PermanentError{Err: errors.New("microsoft: invalid upload URL")}
	}
	for off := 0; off < len(at.data); off += uploadChunk {
		end := min(off+uploadChunk, len(at.data))
		if err := a.putChunk(ctx, sess.UploadURL, at.data[off:end], off, len(at.data)); err != nil {
			return err
		}
	}
	return nil
}

// insecureUploads allows http upload URLs when the API base is http (tests).
func (a *Adapter) insecureUploads() bool { return strings.HasPrefix(a.base, "http://") }

// putChunk uploads one range. The upload URL carries its own credentials:
// no Authorization header is sent.
func (a *Adapter) putChunk(ctx context.Context, uploadURL string, chunk []byte, off, total int) error {
	ctx, cancel := restutil.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(chunk))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(chunk))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Range", "bytes "+strconv.Itoa(off)+"-"+strconv.Itoa(off+len(chunk)-1)+"/"+strconv.Itoa(total))
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("microsoft: attachment upload failed: %w", scrubURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return mapError(resp.StatusCode, resp.Header, restutil.ReadErrorBody(resp), a.now())
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// cutAttachments removes the attachment parts (parts with a file name, at
// any depth) from a MIME message and returns the rest and the decoded
// attachments.
func cutAttachments(raw []byte) ([]byte, []cutAttachment, error) {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	hdrEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	sep := 4
	if hdrEnd < 0 {
		hdrEnd, sep = bytes.Index(raw, []byte("\n\n")), 2
	}
	if hdrEnd < 0 {
		return nil, nil, errors.New("no message body")
	}
	ct := m.Header.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.HasPrefix(mt, "multipart/") || params["boundary"] == "" {
		return nil, nil, errors.New("not a multipart message")
	}
	var atts []cutAttachment
	body, err := rewriteMultipart(raw[hdrEnd+sep:], params["boundary"], &atts)
	if err != nil {
		return nil, nil, err
	}
	if len(atts) == 0 {
		return nil, nil, errors.New("no attachments")
	}
	out := append(append([]byte{}, raw[:hdrEnd+sep]...), body...)
	return out, atts, nil
}

func rewriteMultipart(body []byte, boundary string, atts *[]cutAttachment) ([]byte, error) {
	r := multipart.NewReader(bytes.NewReader(body), boundary)
	var out bytes.Buffer
	kept := 0
	for {
		p, err := r.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		pbody, err := io.ReadAll(p)
		if err != nil {
			return nil, err
		}
		h := p.Header
		pct := h.Get("Content-Type")
		pmt, pparams, _ := mime.ParseMediaType(pct)
		if strings.HasPrefix(pmt, "multipart/") && pparams["boundary"] != "" {
			inner, err := rewriteMultipart(pbody, pparams["boundary"], atts)
			if err != nil {
				return nil, err
			}
			pbody = inner
		} else if name := partFileName(h, pparams); name != "" {
			data, err := decodeTransfer(pbody, h.Get("Content-Transfer-Encoding"))
			if err != nil {
				return nil, err
			}
			disp, _, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
			cid := strings.Trim(strings.TrimSpace(h.Get("Content-Id")), "<>")
			if pmt == "" {
				pmt = "application/octet-stream"
			}
			*atts = append(*atts, cutAttachment{name: name, contentType: pmt, contentID: cid,
				inline: disp == "inline" && cid != "", data: data})
			continue
		}
		out.WriteString("--" + boundary + "\r\n")
		writeHeader(&out, h)
		out.Write(pbody)
		out.WriteString("\r\n")
		kept++
	}
	if kept == 0 {
		// A multipart needs a part: an empty text part stands in.
		out.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n\r\n")
	}
	out.WriteString("--" + boundary + "--\r\n")
	return out.Bytes(), nil
}

func partFileName(h textproto.MIMEHeader, ctParams map[string]string) string {
	if _, p, err := mime.ParseMediaType(h.Get("Content-Disposition")); err == nil && p["filename"] != "" {
		return p["filename"]
	}
	return ctParams["name"]
}

func writeHeader(w *bytes.Buffer, h textproto.MIMEHeader) {
	for k, vs := range h {
		for _, v := range vs {
			w.WriteString(k + ": " + v + "\r\n")
		}
	}
	w.WriteString("\r\n")
}

func decodeTransfer(b []byte, cte string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, b)
		if d, err := base64.StdEncoding.DecodeString(string(clean)); err == nil {
			return d, nil
		}
		return base64.RawStdEncoding.DecodeString(strings.TrimRight(string(clean), "="))
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(b)))
	}
	return b, nil
}
