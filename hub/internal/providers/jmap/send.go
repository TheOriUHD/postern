package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

type identity struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Send implements provider.Adapter: upload → Email/import (Drafts) →
// EmailSubmission/set with onSuccessUpdateEmail (Drafts → Sent).
func (a *Adapter) Send(ctx context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	if len(msg.Raw) == 0 {
		return provider.SendResult{}, &provider.PermanentError{Err: errors.New("jmap: empty message")}
	}
	rcpts := make([]obj, 0, len(msg.Recipients))
	for _, r := range msg.Recipients {
		if r = strings.TrimSpace(r); r != "" {
			rcpts = append(rcpts, obj{"email": provider.ASCIIAddress(r)})
		}
	}
	if len(rcpts) == 0 {
		return provider.SendResult{}, &provider.PermanentError{Err: errors.New("jmap: no recipients")}
	}
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return provider.SendResult{}, err
	}
	if sess.SubmissionAccount == "" {
		return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("jmap: server does not offer submission: %w", provider.ErrNotSupported)}
	}
	if sess.MaxSizeUpload > 0 && int64(len(msg.Raw)) > sess.MaxSizeUpload {
		return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("jmap: message of %d bytes exceeds the server limit of %d", len(msg.Raw), sess.MaxSizeUpload)}
	}
	if err := a.ensureMailboxes(ctx); err != nil {
		return provider.SendResult{}, err
	}
	drafts, sent := a.roleMailbox("drafts"), a.roleMailbox("sent")
	home := drafts
	if home == "" {
		home = sent
	}
	if home == "" {
		home = a.roleMailbox("inbox")
	}
	if home == "" {
		return provider.SendResult{}, &provider.PermanentError{Err: errors.New("jmap: no drafts/sent mailbox to store the message")}
	}
	ident, err := a.pickIdentity(ctx, msg.From.Email)
	if err != nil {
		return provider.SendResult{}, err
	}

	blobID, err := a.upload(ctx, sess, sess.MailAccount, msg.Raw, "message/rfc822")
	if err != nil {
		return provider.SendResult{}, err
	}

	// 1. Import the message as a draft.
	rs, err := a.call(ctx, usingMail, invocation{"Email/import", obj{
		"accountId": accountPlaceholder,
		"emails": obj{"m0": obj{
			"blobId":     blobID,
			"mailboxIds": obj{home: true},
			"keywords":   obj{"$draft": true, "$seen": true},
		}},
	}, "i"})
	if err != nil {
		return provider.SendResult{}, err
	}
	var ir setResponse
	if err := rs.get("i", "Email/import", &ir); err != nil {
		return provider.SendResult{}, err
	}
	if se := ir.NotCreated["m0"]; se != nil {
		return provider.SendResult{}, mapSetError(se)
	}
	emailID, _ := ir.Created["m0"]["id"].(string)
	if emailID == "" {
		return provider.SendResult{}, errors.New("jmap: Email/import returned no id")
	}

	// 2. Submit it and move it to Sent on success.
	mailFrom := msg.From.Email
	if mailFrom == "" {
		mailFrom = ident.Email
	}
	onSuccess := obj{"keywords/$draft": nil}
	if sent != "" && sent != home {
		onSuccess[patchKey("mailboxIds", home)] = nil
		onSuccess[patchKey("mailboxIds", sent)] = true
	}
	rs, err = a.call(ctx, usingSubmit, invocation{"EmailSubmission/set", obj{
		"accountId": submissionPlaceholder,
		"create": obj{"s0": obj{
			"identityId": ident.ID,
			"emailId":    emailID,
			"envelope": obj{
				"mailFrom": obj{"email": mailFrom},
				"rcptTo":   rcpts,
			},
		}},
		"onSuccessUpdateEmail": obj{"#s0": onSuccess},
	}, "x"})
	if err != nil {
		// Unknown outcome (network error): keep the draft; the engine looks
		// at what became of it before it sends again.
		if provider.SendInDoubt(err) {
			err = provider.MaybeSent(err)
		}
		return provider.SendResult{}, err
	}
	var sr setResponse
	if err := rs.get("x", "EmailSubmission/set", &sr); err != nil {
		a.discardDraft(ctx, emailID)
		return provider.SendResult{}, err
	}
	if se := sr.NotCreated["s0"]; se != nil {
		a.discardDraft(ctx, emailID)
		return provider.SendResult{}, mapSetError(se)
	}
	var upd setResponse
	if err := rs.get("x", "Email/set", &upd); err == nil && len(upd.NotUpdated) > 0 {
		a.log.Warn("jmap: message sent but moving it to Sent failed")
	}
	return provider.SendResult{Ref: &provider.MessageRef{RemoteID: emailID}}, nil
}

// discardDraft removes an imported draft after a failed submission.
func (a *Adapter) discardDraft(ctx context.Context, id string) {
	if _, err := a.call(ctx, usingMail, invocation{"Email/set", obj{"accountId": accountPlaceholder, "destroy": []string{id}}, "d"}); err != nil {
		a.log.Warn("jmap: could not remove draft after failed submission", "err", err)
	}
}

// pickIdentity returns the sending identity for from: exact address match,
// then a "*@domain" wildcard identity, then the first identity.
func (a *Adapter) pickIdentity(ctx context.Context, from string) (identity, error) {
	if a.identities == nil {
		rs, err := a.call(ctx, usingSubmit, invocation{"Identity/get", obj{"accountId": submissionPlaceholder, "ids": nil}, "id"})
		if err != nil {
			return identity{}, err
		}
		var r struct {
			List []identity `json:"list"`
		}
		if err := rs.get("id", "Identity/get", &r); err != nil {
			return identity{}, err
		}
		a.identities = r.List
	}
	if len(a.identities) == 0 {
		return identity{}, &provider.PermanentError{Err: errors.New("jmap: account has no sending identity")}
	}
	from = strings.ToLower(strings.TrimSpace(from))
	for _, id := range a.identities {
		if strings.ToLower(id.Email) == from {
			return id, nil
		}
	}
	if at := strings.LastIndexByte(from, '@'); at >= 0 {
		domain := from[at:]
		for _, id := range a.identities {
			if strings.ToLower(id.Email) == "*"+domain {
				return id, nil
			}
		}
	}
	return a.identities[0], nil
}

// upload stores data as a blob and returns its id.
func (a *Adapter) upload(ctx context.Context, sess *session, accountID string, data []byte, contentType string) (string, error) {
	if sess.UploadURL == "" {
		return "", &provider.PermanentError{Err: errors.New("jmap: server has no uploadUrl")}
	}
	u := expandTemplate(sess.UploadURL, map[string]string{"accountId": accountID})
	ctx, cancel := restutil.WithTimeout(ctx, 0)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	if err := a.authorize(req); err != nil {
		return "", err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("jmap: upload: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", a.httpError(resp)
	}
	var r struct {
		BlobID string `json:"blobId"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUploadResult)).Decode(&r); err != nil {
		return "", fmt.Errorf("jmap: decode upload response: %w", err)
	}
	if r.BlobID == "" {
		return "", errors.New("jmap: upload returned no blobId")
	}
	return r.BlobID, nil
}

// FetchRaw implements provider.Adapter (Email/get blobId → download).
func (a *Adapter) FetchRaw(ctx context.Context, mref provider.MessageRef) ([]byte, error) {
	if mref.RemoteID == "" {
		return nil, &provider.PermanentError{Err: errors.New("jmap: empty message id")}
	}
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return nil, err
	}
	rs, err := a.call(ctx, usingMail, invocation{"Email/get", obj{"accountId": accountPlaceholder, "ids": []string{mref.RemoteID}, "properties": []string{"id", "blobId"}}, "g"})
	if err != nil {
		return nil, err
	}
	var r emailGetResponse
	if err := rs.get("g", "Email/get", &r); err != nil {
		return nil, err
	}
	if len(r.List) == 0 || r.List[0] == nil || r.List[0].BlobID == "" {
		return nil, &provider.PermanentError{Err: errors.New("jmap: message not found")}
	}
	return a.download(ctx, sess, r.List[0].BlobID, "message/rfc822", "message.eml")
}

func (a *Adapter) download(ctx context.Context, sess *session, blobID, typ, name string) ([]byte, error) {
	if sess.DownloadURL == "" {
		return nil, &provider.PermanentError{Err: errors.New("jmap: server has no downloadUrl")}
	}
	u := expandTemplate(sess.DownloadURL, map[string]string{
		"accountId": sess.MailAccount,
		"blobId":    blobID,
		"type":      typ,
		"name":      name,
	})
	ctx, cancel := restutil.WithTimeout(ctx, 0)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if err := a.authorize(req); err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jmap: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, a.httpError(resp)
	}
	limit := int64(maxRawMessage)
	capped := false
	if l := provider.FetchLimit(ctx); l > 0 && l < limit {
		limit, capped = l, true
	}
	if capped && resp.ContentLength > limit {
		return nil, provider.ErrTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("jmap: download: %w", err)
	}
	if int64(len(b)) > limit {
		if capped {
			return nil, provider.ErrTooLarge
		}
		return nil, &provider.PermanentError{Err: errors.New("jmap: message too large")}
	}
	return b, nil
}

var _ provider.SentFinder = (*Adapter)(nil)

// FindSent implements provider.SentFinder: Email/query on the Message-ID
// header, then the mailboxes and keywords of each hit. A message still
// marked $draft is Pending (Send imports it as a draft and moves it to Sent
// only when the submission succeeds); a message in Sent is a sent copy, and
// Elsewhere when it is in another mailbox too.
func (a *Adapter) FindSent(ctx context.Context, folder, messageIDHeader string) ([]provider.SentMatch, error) {
	id := strings.Trim(strings.TrimSpace(messageIDHeader), "<>")
	if id == "" {
		return nil, nil
	}
	if err := a.ensureMailboxes(ctx); err != nil {
		return nil, err
	}
	if folder == "" {
		folder = a.roleMailbox("sent")
	}
	rs, err := a.call(ctx, usingMail,
		invocation{"Email/query", obj{"accountId": accountPlaceholder, "filter": obj{"header": []string{"Message-ID", "<" + id + ">"}}, "limit": 20}, "q"},
		invocation{"Email/get", obj{"accountId": accountPlaceholder, "#ids": ref("q", "Email/query", "/ids"),
			"properties": []string{"id", "mailboxIds", "keywords", "messageId"}}, "g"})
	if err != nil {
		return nil, err
	}
	var r emailGetResponse
	if err := rs.get("g", "Email/get", &r); err != nil {
		return nil, err
	}
	var out []provider.SentMatch
	for _, e := range r.List {
		if e == nil {
			continue
		}
		match := false
		for _, m := range e.MessageID {
			if strings.EqualFold(strings.Trim(m, "<> "), id) {
				match = true
			}
		}
		if !match {
			continue
		}
		draft := e.Keywords["$draft"]
		inSent := folder != "" && e.MailboxIDs[folder]
		if !draft && !inSent {
			continue // a received copy
		}
		elsewhere := false
		for mb, on := range e.MailboxIDs {
			if on && mb != folder {
				elsewhere = true
			}
		}
		out = append(out, provider.SentMatch{Ref: provider.MessageRef{RemoteID: e.ID, FolderRemoteID: folder}, Pending: draft,
			Elsewhere: elsewhere && !draft})
	}
	return out, nil
}
