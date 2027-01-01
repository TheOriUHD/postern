package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"postern/hub/internal/provider"
)

type modifyRequest struct {
	IDs            []string `json:"ids"`
	AddLabelIDs    []string `json:"addLabelIds,omitempty"`
	RemoveLabelIDs []string `json:"removeLabelIds,omitempty"`
}

// Apply implements provider.Adapter. Label changes use messages.batchModify,
// OpDelete uses messages.batchDelete (permanent). Message IDs never change,
// so the result's Moved map is always empty.
func (a *Adapter) Apply(ctx context.Context, op provider.Operation) (provider.OperationResult, error) {
	ids := make([]string, 0, len(op.Refs))
	seen := make(map[string]bool, len(op.Refs))
	for _, r := range op.Refs {
		if r.RemoteID != "" && !seen[r.RemoteID] {
			seen[r.RemoteID] = true
			ids = append(ids, r.RemoteID)
		}
	}
	if len(ids) == 0 {
		return provider.OperationResult{}, nil
	}
	var add, remove []string
	needTarget := func() error {
		if op.TargetFolderRemoteID == "" {
			return &provider.PermanentError{Err: fmt.Errorf("gmail: %s needs a target label", op.Kind)}
		}
		return nil
	}
	switch op.Kind {
	case provider.OpSetSeen:
		if op.Value {
			remove = []string{labelUnread}
		} else {
			add = []string{labelUnread}
		}
	case provider.OpSetFlagged:
		if op.Value {
			add = []string{labelStarred}
		} else {
			remove = []string{labelStarred}
		}
	case provider.OpSetAnswered:
		// Gmail has no answered state; nothing to do.
		return provider.OperationResult{}, nil
	case provider.OpArchive:
		remove = []string{labelInbox}
	case provider.OpMoveToInbox, provider.OpNotSpam:
		add = []string{labelInbox}
		remove = []string{labelTrash, labelSpam}
	case provider.OpTrash:
		add = []string{labelTrash}
		remove = []string{labelInbox, labelSpam}
	case provider.OpSpam:
		add = []string{labelSpam}
		remove = []string{labelInbox, labelTrash}
	case provider.OpMove:
		if err := needTarget(); err != nil {
			return provider.OperationResult{}, err
		}
		t := op.TargetFolderRemoteID
		add = []string{t}
		switch t {
		case labelTrash:
			remove = []string{labelInbox, labelSpam}
		case labelSpam:
			remove = []string{labelInbox, labelTrash}
		case labelInbox:
			remove = []string{labelTrash, labelSpam}
		}
		if op.SourceFolderRemoteID == "" && t != labelTrash && t != labelSpam && t != labelInbox {
			// A move into a user label: out of the Inbox, and out of Trash
			// and Spam (Gmail empties those after 30 days). Other user
			// labels stay.
			remove = []string{labelInbox, labelTrash, labelSpam}
		}
		if s := op.SourceFolderRemoteID; s != "" && s != t && !hasLabel(remove, s) {
			remove = append(remove, s)
		}
	case provider.OpAddLabel:
		if err := needTarget(); err != nil {
			return provider.OperationResult{}, err
		}
		add = []string{op.TargetFolderRemoteID}
	case provider.OpRemoveLabel:
		if err := needTarget(); err != nil {
			return provider.OperationResult{}, err
		}
		remove = []string{op.TargetFolderRemoteID}
	case provider.OpDelete:
		for start := 0; start < len(ids); start += modifyChunk {
			body := struct {
				IDs []string `json:"ids"`
			}{ids[start:min(start+modifyChunk, len(ids))]}
			if err := a.call(ctx, http.MethodPost, "/messages/batchDelete", nil, body, nil); err != nil {
				return provider.OperationResult{}, err
			}
		}
		return provider.OperationResult{}, nil
	case provider.OpAddKeyword, provider.OpRemoveKeyword:
		return provider.OperationResult{}, provider.ErrNotSupported
	default:
		return provider.OperationResult{}, provider.ErrNotSupported
	}
	for start := 0; start < len(ids); start += modifyChunk {
		req := modifyRequest{IDs: ids[start:min(start+modifyChunk, len(ids))], AddLabelIDs: add, RemoveLabelIDs: remove}
		if err := a.call(ctx, http.MethodPost, "/messages/batchModify", nil, req, nil); err != nil {
			return provider.OperationResult{}, err
		}
	}
	return provider.OperationResult{}, nil
}

// FetchRaw downloads the RFC 5322 message (format=raw).
func (a *Adapter) FetchRaw(ctx context.Context, ref provider.MessageRef) ([]byte, error) {
	if ref.RemoteID == "" {
		return nil, &provider.PermanentError{Err: errors.New("gmail: empty message id")}
	}
	var m apiMessage
	path := "/messages/" + url.PathEscape(ref.RemoteID)
	if err := a.do(ctx, http.MethodGet, a.apiURL(path, url.Values{"format": {"raw"}}), path, nil, "", &m, rawFetchTimeout); err != nil {
		return nil, err
	}
	raw, err := decodeBase64URL(m.Raw)
	if err != nil {
		return nil, fmt.Errorf("gmail: decode raw message: %w", err)
	}
	return raw, nil
}

func decodeBase64URL(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

type sendResp struct {
	ID       string   `json:"id"`
	ThreadID string   `json:"threadId"`
	LabelIDs []string `json:"labelIds"`
}

// Send submits msg.Raw with messages.send. Gmail derives the envelope
// recipients from the To/Cc/Bcc headers, and the engine builds Raw without a
// Bcc header, so envelope recipients missing from To/Cc are added as a Bcc
// header (Gmail strips it from the delivered copies and keeps it in Sent). Replies are attached to the
// existing Gmail thread (looked up by the In-Reply-To / References ids).
// Messages above 4 MiB use the multipart media upload endpoint (≤35 MB).
func (a *Adapter) Send(ctx context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	if len(msg.Raw) == 0 {
		return provider.SendResult{}, &provider.PermanentError{Err: errors.New("gmail: empty message")}
	}
	hdr, _ := textproto.NewReader(bufio.NewReader(bytes.NewReader(msg.Raw))).ReadMIMEHeader()
	threadID, err := a.findThreadID(ctx, hdr)
	if err != nil {
		return provider.SendResult{}, err
	}
	raw := a.withBcc(msg.Raw, hdr, msg.Recipients)
	var out sendResp
	if len(raw) <= inlineSendLimit {
		body := struct {
			Raw      string `json:"raw"`
			ThreadID string `json:"threadId,omitempty"`
		}{base64.URLEncoding.EncodeToString(raw), threadID}
		b, err := json.Marshal(body)
		if err != nil {
			return provider.SendResult{}, err
		}
		if err := a.do(ctx, http.MethodPost, a.apiURL("/messages/send", nil), "/messages/send", bytes.NewReader(b), "application/json; charset=UTF-8", &out, sendTimeout); err != nil {
			return provider.SendResult{}, sendError(err)
		}
	} else {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Type", "application/json; charset=UTF-8")
		pw, _ := w.CreatePart(h)
		meta := struct {
			ThreadID string `json:"threadId,omitempty"`
		}{threadID}
		if err := json.NewEncoder(pw).Encode(meta); err != nil {
			return provider.SendResult{}, err
		}
		h = make(textproto.MIMEHeader)
		h.Set("Content-Type", "message/rfc822")
		pw, _ = w.CreatePart(h)
		if _, err := pw.Write(raw); err != nil {
			return provider.SendResult{}, err
		}
		if err := w.Close(); err != nil {
			return provider.SendResult{}, err
		}
		u := a.baseURL + uploadSendPath + "?uploadType=multipart"
		if err := a.do(ctx, http.MethodPost, u, uploadSendPath, &buf, "multipart/related; boundary="+w.Boundary(), &out, sendTimeout); err != nil {
			return provider.SendResult{}, sendError(err)
		}
	}
	if out.ID == "" {
		return provider.SendResult{}, nil
	}
	return provider.SendResult{Ref: &provider.MessageRef{RemoteID: out.ID}}, nil
}

// sendError marks a failed submission Gmail may have accepted all the same
// (no answer, a server error) as such: it must not simply be repeated.
func sendError(err error) error {
	if provider.SendInDoubt(err) {
		return provider.MaybeSent(err)
	}
	return err
}

// findThreadID returns the Gmail thread of the message being replied to, or
// "" when it is not a reply or the parent is unknown. Lookup failures other
// than auth errors are ignored (the message is then sent without threadId).
func (a *Adapter) findThreadID(ctx context.Context, hdr textproto.MIMEHeader) (string, error) {
	var candidates []string
	if ids := parseMsgIDs(hdr.Get("In-Reply-To")); len(ids) > 0 {
		candidates = append(candidates, ids[0])
	}
	if refs := parseMsgIDs(strings.Join(hdr.Values("References"), " ")); len(refs) > 0 {
		last := refs[len(refs)-1]
		if len(candidates) == 0 || candidates[0] != last {
			candidates = append(candidates, last)
		}
	}
	for _, id := range candidates {
		q := url.Values{
			"q":                {"rfc822msgid:" + id},
			"maxResults":       {"1"},
			"includeSpamTrash": {"true"},
		}
		var lr listResp
		if err := a.call(ctx, http.MethodGet, "/messages", q, nil, &lr); err != nil {
			if provider.IsAuthError(err) {
				return "", err
			}
			a.log.Debug("gmail: thread lookup failed", "err", err)
			continue
		}
		if len(lr.Messages) > 0 && lr.Messages[0].ThreadID != "" {
			return lr.Messages[0].ThreadID, nil
		}
	}
	return "", nil
}

// withBcc prepends a Bcc header listing the envelope recipients that are not
// already named in To/Cc/Bcc.
func (a *Adapter) withBcc(raw []byte, hdr textproto.MIMEHeader, recipients []string) []byte {
	have := make(map[string]bool)
	for _, k := range []string{"To", "Cc", "Bcc"} {
		for _, ad := range a.parseAddressList(strings.Join(hdr.Values(k), ", ")) {
			have[strings.ToLower(provider.ASCIIAddress(ad.Email))] = true
		}
	}
	var bcc []string
	for _, r := range recipients {
		r = provider.ASCIIAddress(strings.Trim(strings.TrimSpace(r), "<>"))
		if r == "" || have[strings.ToLower(r)] {
			continue
		}
		have[strings.ToLower(r)] = true
		bcc = append(bcc, r)
	}
	if len(bcc) == 0 {
		return raw
	}
	eol := "\r\n"
	if i := bytes.IndexByte(raw, '\n'); i >= 0 && (i == 0 || raw[i-1] != '\r') {
		eol = "\n"
	}
	line := "Bcc: " + strings.Join(bcc, ","+eol+" ") + eol
	out := make([]byte, 0, len(line)+len(raw))
	out = append(out, line...)
	return append(out, raw...)
}

var _ provider.SentFinder = (*Adapter)(nil)

// FindSent implements provider.SentFinder: messages.list with
// rfc822msgid:<id>, then the labels of each hit. A message with the SENT
// label is a sent copy; one that also has INBOX or a user label is the same
// message as a delivered copy (sent to the user's own address), so it is
// Elsewhere and only its SENT label may be removed.
func (a *Adapter) FindSent(ctx context.Context, _ string, messageIDHeader string) ([]provider.SentMatch, error) {
	id := strings.Trim(strings.TrimSpace(messageIDHeader), "<>")
	if id == "" {
		return nil, nil
	}
	var lr listResp
	if err := a.call(ctx, http.MethodGet, "/messages", url.Values{"q": {"rfc822msgid:" + id}, "maxResults": {"20"}}, nil, &lr); err != nil {
		return nil, err
	}
	var out []provider.SentMatch
	for _, m := range lr.Messages {
		var got apiMessage
		path := "/messages/" + url.PathEscape(m.ID)
		if err := a.do(ctx, http.MethodGet, a.apiURL(path, url.Values{"format": {"minimal"}}), path, nil, "", &got, 0); err != nil {
			var pe *provider.PermanentError
			if errors.As(err, &pe) {
				continue // deleted meanwhile
			}
			return nil, err
		}
		if !hasLabel(got.LabelIDs, labelSent) {
			continue
		}
		out = append(out, provider.SentMatch{Ref: provider.MessageRef{RemoteID: m.ID, FolderRemoteID: labelSent},
			Elsewhere: labeledElsewhere(got.LabelIDs)})
	}
	return out, nil
}

// labeledElsewhere: the message has a label other than SENT that places it
// in a folder (INBOX, a user label, Trash, Spam). Flags and categories do
// not count.
func labeledElsewhere(labels []string) bool {
	for _, l := range labels {
		switch {
		case l == labelSent, l == labelUnread, l == "IMPORTANT", l == "STARRED", l == "DRAFT", strings.HasPrefix(l, "CATEGORY_"):
		default:
			return true
		}
	}
	return false
}
