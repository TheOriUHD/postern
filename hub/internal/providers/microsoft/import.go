package microsoft

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"postern/hub/internal/provider"
)

var _ provider.Importer = (*Adapter)(nil)

// Import implements provider.Importer: the MIME message is created in the
// folder (POST /me/mailFolders/{id}/messages), then read state and flag are
// set. Graph files a message created from MIME as a draft and stamps it with
// the time of the import; it cannot be told otherwise (known limitation,
// docs/dev/rules/PHASE-B.md). A message above Graph's 4 MB limit for MIME is
// created without its attachments, which are then added one by one (large
// ones through an upload session), as for a large send (largesend.go).
func (a *Adapter) Import(ctx context.Context, folder string, raw []byte, opt provider.ImportOptions) (*provider.MessageRef, error) {
	if len(raw) == 0 {
		return nil, &provider.PermanentError{Err: errors.New("microsoft: empty message")}
	}
	if folder == "" {
		folder = "inbox"
	}
	enc := make([]byte, base64.StdEncoding.EncodedLen(len(raw)))
	base64.StdEncoding.Encode(enc, raw)
	var atts []cutAttachment
	if len(enc) > maxSendBase64 {
		if len(raw) > maxLargeSend {
			return nil, &provider.PermanentError{Err: fmt.Errorf("microsoft: message too large to import (%d bytes, limit %d)", len(raw), maxLargeSend)}
		}
		rest, cut, err := cutAttachments(raw)
		if err != nil {
			return nil, &provider.PermanentError{Err: fmt.Errorf("microsoft: message too large to import through Graph and its attachments cannot be separated: %w", err)}
		}
		enc = []byte(base64.StdEncoding.EncodeToString(rest))
		if len(enc) > maxSendBase64 {
			return nil, &provider.PermanentError{Err: fmt.Errorf("microsoft: message text too large to import through Graph (%d bytes base64, limit %d)", len(enc), maxSendBase64)}
		}
		atts = cut
	}
	data, _, err := a.request(ctx, http.MethodPost, "/me/mailFolders/"+url.PathEscape(folder)+"/messages", enc, "text/plain", 0, preferImmutable)
	if err != nil {
		return nil, err
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
		if len(atts) > 0 {
			return nil, errors.New("microsoft: importing the message: no id in the response")
		}
		return nil, nil
	}
	base := "/me/messages/" + url.PathEscape(created.ID)
	for _, at := range atts {
		if err := a.addAttachment(ctx, base, at); err != nil {
			// Half a message is worse than none: the import is repeated.
			_, _, _ = a.request(context.WithoutCancel(ctx), http.MethodDelete, base, nil, "", 0)
			return nil, err
		}
	}
	patch := map[string]any{"isRead": opt.Seen}
	if opt.Flagged {
		patch["flag"] = map[string]any{"flagStatus": "flagged"}
	}
	if err := a.sendJSON(ctx, http.MethodPatch, base, patch, nil); err != nil {
		a.log.Warn("microsoft: imported message state could not be set", "err", err)
	}
	return &provider.MessageRef{RemoteID: created.ID}, nil
}

var _ provider.SentFinder = (*Adapter)(nil)

// FindSent implements provider.SentFinder: the messages of the Sent Items
// folder with this internetMessageId. Graph keeps one message per folder,
// so a delivered copy in the inbox is a different message and never returned.
func (a *Adapter) FindSent(ctx context.Context, folder, messageIDHeader string) ([]provider.SentMatch, error) {
	id := strings.Trim(strings.TrimSpace(messageIDHeader), "<>")
	if id == "" {
		return nil, nil
	}
	if folder == "" {
		folder = "sentitems"
	}
	q := url.Values{
		"$filter": {"internetMessageId eq '" + strings.ReplaceAll("<"+id+">", "'", "''") + "'"},
		"$select": {"id,internetMessageId,isDraft"},
		"$top":    {"20"},
	}
	var resp struct {
		Value []struct {
			ID                string `json:"id"`
			InternetMessageID string `json:"internetMessageId"`
			IsDraft           bool   `json:"isDraft"`
		} `json:"value"`
	}
	if err := a.getJSON(ctx, "/me/mailFolders/"+url.PathEscape(folder)+"/messages?"+q.Encode(), &resp, preferImmutable); err != nil {
		return nil, err
	}
	var out []provider.SentMatch
	for _, m := range resp.Value {
		if !strings.EqualFold(strings.Trim(m.InternetMessageID, "<> "), id) {
			continue
		}
		out = append(out, provider.SentMatch{Ref: provider.MessageRef{RemoteID: m.ID, FolderRemoteID: folder}, Pending: m.IsDraft})
	}
	return out, nil
}
