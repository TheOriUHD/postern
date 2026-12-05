package jmap

import (
	"context"
	"errors"
	"fmt"
	"time"

	"postern/hub/internal/provider"
)

var _ provider.Importer = (*Adapter)(nil)

// Import implements provider.Importer: upload → Email/import into the
// mailbox (the inbox when folder is empty) with $seen / $flagged /
// $answered and receivedAt.
func (a *Adapter) Import(ctx context.Context, folder string, raw []byte, opt provider.ImportOptions) (*provider.MessageRef, error) {
	if len(raw) == 0 {
		return nil, &provider.PermanentError{Err: errors.New("jmap: empty message")}
	}
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return nil, err
	}
	if sess.MaxSizeUpload > 0 && int64(len(raw)) > sess.MaxSizeUpload {
		return nil, &provider.PermanentError{Err: fmt.Errorf("jmap: message of %d bytes exceeds the server limit of %d", len(raw), sess.MaxSizeUpload)}
	}
	if folder == "" {
		if err := a.ensureMailboxes(ctx); err != nil {
			return nil, err
		}
		folder = a.roleMailbox("inbox")
		if folder == "" {
			return nil, &provider.PermanentError{Err: errors.New("jmap: no inbox")}
		}
	}
	blobID, err := a.upload(ctx, sess, sess.MailAccount, raw, "message/rfc822")
	if err != nil {
		return nil, err
	}
	kw := obj{}
	if opt.Seen {
		kw["$seen"] = true
	}
	if opt.Flagged {
		kw["$flagged"] = true
	}
	if opt.Answered {
		kw["$answered"] = true
	}
	em := obj{"blobId": blobID, "mailboxIds": obj{folder: true}, "keywords": kw}
	if !opt.Received.IsZero() {
		em["receivedAt"] = opt.Received.UTC().Format(time.RFC3339)
	}
	rs, err := a.call(ctx, usingMail, invocation{"Email/import", obj{
		"accountId": accountPlaceholder,
		"emails":    obj{"m0": em},
	}, "i"})
	if err != nil {
		return nil, err
	}
	var ir setResponse
	if err := rs.get("i", "Email/import", &ir); err != nil {
		return nil, err
	}
	if se := ir.NotCreated["m0"]; se != nil {
		return nil, mapSetError(se)
	}
	id, _ := ir.Created["m0"]["id"].(string)
	if id == "" {
		return nil, nil
	}
	return &provider.MessageRef{RemoteID: id}, nil
}
