package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"

	"postern/hub/internal/provider"
)

const uploadImportPath = "/upload/gmail/v1/users/me/messages/import"

var _ provider.Importer = (*Adapter)(nil)

// Import implements provider.Importer with messages.import: the message
// gets the folder's label (INBOX when empty), UNREAD unless seen and STARRED
// when flagged. Gmail takes the received date from the Date header
// (internalDateSource=dateHeader) and never files it as spam.
func (a *Adapter) Import(ctx context.Context, folder string, raw []byte, opt provider.ImportOptions) (*provider.MessageRef, error) {
	if len(raw) == 0 {
		return nil, &provider.PermanentError{Err: errors.New("gmail: empty message")}
	}
	if folder == "" {
		folder = "INBOX"
	}
	labels := []string{folder}
	if !opt.Seen {
		labels = append(labels, "UNREAD")
	}
	if opt.Flagged {
		labels = append(labels, "STARRED")
	}
	q := url.Values{"internalDateSource": {"dateHeader"}, "neverMarkSpam": {"true"}}
	var out sendResp
	if len(raw) <= inlineSendLimit {
		body := struct {
			Raw      string   `json:"raw"`
			LabelIDs []string `json:"labelIds"`
		}{base64.URLEncoding.EncodeToString(raw), labels}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if err := a.do(ctx, http.MethodPost, a.apiURL("/messages/import", q), "/messages/import", bytes.NewReader(b), "application/json; charset=UTF-8", &out, sendTimeout); err != nil {
			return nil, err
		}
	} else {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Type", "application/json; charset=UTF-8")
		pw, _ := w.CreatePart(h)
		if err := json.NewEncoder(pw).Encode(struct {
			LabelIDs []string `json:"labelIds"`
		}{labels}); err != nil {
			return nil, err
		}
		h = make(textproto.MIMEHeader)
		h.Set("Content-Type", "message/rfc822")
		pw, _ = w.CreatePart(h)
		if _, err := pw.Write(raw); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		q.Set("uploadType", "multipart")
		u := a.baseURL + uploadImportPath + "?" + q.Encode()
		if err := a.do(ctx, http.MethodPost, u, uploadImportPath, &buf, "multipart/related; boundary="+w.Boundary(), &out, sendTimeout); err != nil {
			return nil, err
		}
	}
	if out.ID == "" {
		return nil, nil
	}
	return &provider.MessageRef{RemoteID: out.ID}, nil
}
