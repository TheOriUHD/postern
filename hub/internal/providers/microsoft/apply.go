package microsoft

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// Apply implements provider.Adapter. Multi-message operations go through
// JSON $batch (20 requests per call). Messages that no longer exist are
// ignored as long as at least one message was updated; if every message is
// gone the result is a *provider.PermanentError.
func (a *Adapter) Apply(ctx context.Context, op provider.Operation) (provider.OperationResult, error) {
	var res provider.OperationResult
	if len(op.Refs) == 0 {
		return res, nil
	}
	switch op.Kind {
	case provider.OpSetSeen:
		return res, a.patchAll(ctx, op.Refs, map[string]any{"isRead": op.Value})
	case provider.OpSetFlagged:
		status := "notFlagged"
		if op.Value {
			status = "flagged"
		}
		return res, a.patchAll(ctx, op.Refs, map[string]any{"flag": map[string]string{"flagStatus": status}})
	case provider.OpSetAnswered:
		// Graph v1.0 has no answered state.
		return res, provider.ErrNotSupported
	case provider.OpArchive:
		return a.moveAll(ctx, op.Refs, "archive")
	case provider.OpMoveToInbox, provider.OpNotSpam:
		return a.moveAll(ctx, op.Refs, "inbox")
	case provider.OpTrash:
		return a.moveAll(ctx, op.Refs, "deleteditems")
	case provider.OpSpam:
		if op.Value {
			// "Report phishing": Microsoft learns of it and moves it to Junk.
			return a.reportPhishing(ctx, op.Refs)
		}
		return a.moveAll(ctx, op.Refs, "junkemail")
	case provider.OpMove:
		if op.TargetFolderRemoteID == "" {
			return res, &provider.PermanentError{Err: errors.New("microsoft: move without target folder")}
		}
		return a.moveAll(ctx, op.Refs, op.TargetFolderRemoteID)
	case provider.OpAddKeyword, provider.OpRemoveKeyword:
		if strings.TrimSpace(op.Keyword) == "" {
			return res, &provider.PermanentError{Err: errors.New("microsoft: empty keyword")}
		}
		return res, a.updateCategories(ctx, op.Refs, op.Keyword, op.Kind == provider.OpAddKeyword)
	case provider.OpDelete:
		return res, a.deleteAll(ctx, op.Refs)
	case provider.OpAddLabel, provider.OpRemoveLabel:
		return res, provider.ErrNotSupported
	default:
		return res, provider.ErrNotSupported
	}
}

func msgPath(ref provider.MessageRef) string {
	return "/me/messages/" + url.PathEscape(ref.RemoteID)
}

// combine folds per-request outcomes into one error (see Apply).
func combine(results []batchResult, notFoundOK bool) error {
	var authErr, rateErr, retryErr, permErr error
	var maxWait time.Duration
	ok, notFound := 0, 0
	for _, r := range results {
		switch {
		case r.Err == nil:
			ok++
		case provider.IsAuthError(r.Err):
			if authErr == nil {
				authErr = r.Err
			}
		case isNotFound(r.Err):
			notFound++
		default:
			if d, isRate := provider.RetryAfter(r.Err); isRate {
				if rateErr == nil || d > maxWait {
					rateErr, maxWait = r.Err, d
				}
			} else if provider.IsPermanent(r.Err) {
				if permErr == nil {
					permErr = r.Err
				}
			} else if retryErr == nil {
				retryErr = r.Err
			}
		}
	}
	switch {
	case authErr != nil:
		return authErr
	case rateErr != nil:
		return rateErr
	case retryErr != nil:
		return retryErr
	case permErr != nil:
		return permErr
	case notFound > 0 && ok == 0 && !notFoundOK:
		return &provider.PermanentError{Err: fmt.Errorf("microsoft: %w", provider.ErrGone)}
	}
	return nil
}

func (a *Adapter) patchAll(ctx context.Context, refs []provider.MessageRef, body map[string]any) error {
	reqs := make([]batchRequest, len(refs))
	for i, r := range refs {
		reqs[i] = newBatchRequest(http.MethodPatch, msgPath(r), body)
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return err
	}
	return combine(res, false)
}

func (a *Adapter) moveAll(ctx context.Context, refs []provider.MessageRef, dest string) (provider.OperationResult, error) {
	var out provider.OperationResult
	reqs := make([]batchRequest, len(refs))
	for i, r := range refs {
		reqs[i] = newBatchRequest(http.MethodPost, msgPath(r)+"/move", map[string]string{"destinationId": dest})
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return out, err
	}
	for i, r := range res {
		if r.Err != nil {
			continue
		}
		var m struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(r.Body, &m) == nil && m.ID != "" && m.ID != refs[i].RemoteID {
			if out.Moved == nil {
				out.Moved = map[string]provider.MessageRef{}
			}
			out.Moved[refs[i].Key()] = provider.MessageRef{RemoteID: m.ID}
		}
	}
	return out, combine(res, false)
}

func (a *Adapter) updateCategories(ctx context.Context, refs []provider.MessageRef, keyword string, add bool) error {
	gets := make([]batchRequest, len(refs))
	for i, r := range refs {
		gets[i] = newBatchRequest(http.MethodGet, msgPath(r)+"?$select=id,categories", nil)
	}
	cur, err := a.batch(ctx, gets)
	if err != nil {
		return err
	}
	var patches []batchRequest
	var outcomes []batchResult
	for i, r := range cur {
		if r.Err != nil {
			outcomes = append(outcomes, r)
			continue
		}
		var m struct {
			Categories []string `json:"categories"`
		}
		if err := json.Unmarshal(r.Body, &m); err != nil {
			outcomes = append(outcomes, batchResult{Err: fmt.Errorf("microsoft: decoding categories: %w", err)})
			continue
		}
		next, changed := editCategories(m.Categories, keyword, add)
		if !changed {
			outcomes = append(outcomes, batchResult{Status: http.StatusOK})
			continue
		}
		patches = append(patches, newBatchRequest(http.MethodPatch, msgPath(refs[i]), map[string]any{"categories": next}))
	}
	if len(patches) > 0 {
		res, err := a.batch(ctx, patches)
		if err != nil {
			return err
		}
		outcomes = append(outcomes, res...)
	}
	return combine(outcomes, false)
}

// editCategories adds or removes keyword (case-insensitively, like Outlook).
func editCategories(cats []string, keyword string, add bool) ([]string, bool) {
	out := make([]string, 0, len(cats)+1)
	found := false
	for _, c := range cats {
		if strings.EqualFold(c, keyword) {
			found = true
			if !add {
				continue
			}
		}
		out = append(out, c)
	}
	if add {
		if found {
			return cats, false
		}
		return append(out, keyword), true
	}
	return out, found
}

// deleteAll permanently deletes messages (POST .../permanentDelete). If the
// endpoint is unavailable (400, e.g. older national clouds) it falls back to
// DELETE, which moves the item to Recoverable Items. Already-deleted
// messages count as success.
func (a *Adapter) deleteAll(ctx context.Context, refs []provider.MessageRef) error {
	reqs := make([]batchRequest, len(refs))
	for i, r := range refs {
		reqs[i] = newBatchRequest(http.MethodPost, msgPath(r)+"/permanentDelete", nil)
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return err
	}
	var fallback []batchRequest
	var fbIdx []int
	for i, r := range res {
		if r.Status == http.StatusBadRequest || r.Status == http.StatusMethodNotAllowed || r.Status == http.StatusNotImplemented {
			fallback = append(fallback, newBatchRequest(http.MethodDelete, msgPath(refs[i]), nil))
			fbIdx = append(fbIdx, i)
		}
	}
	if len(fallback) > 0 {
		fb, err := a.batch(ctx, fallback)
		if err != nil {
			return err
		}
		for j, i := range fbIdx {
			res[i] = fb[j]
		}
	}
	return combine(res, true)
}

// Send submits a pre-built MIME message with POST /me/sendMail. Graph files
// the sent copy itself.
func (a *Adapter) Send(ctx context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	if len(msg.Raw) == 0 {
		return provider.SendResult{}, &provider.PermanentError{Err: errors.New("microsoft: empty message")}
	}
	raw := addBcc(msg.Raw, msg.Recipients)
	enc := make([]byte, base64.StdEncoding.EncodedLen(len(raw)))
	base64.StdEncoding.Encode(enc, raw)
	root := a.sendRoot(msg)
	var err error
	if len(enc) > maxSendBase64 {
		_, err = a.sendLarge(ctx, root, raw)
	} else {
		_, _, err = a.request(ctx, http.MethodPost, root+"/sendMail", enc, "text/plain", 0)
	}
	if err != nil && root != "/me" && provider.IsAuthError(err) {
		// Not allowed to send for that address: a problem of this message, not of the sign-in.
		if st, _ := errCode(err); st == http.StatusForbidden {
			return provider.SendResult{}, &provider.PermanentError{Err: fmt.Errorf("microsoft: you may not send as %s: %v", msg.From.Email, err)}
		}
	}
	if provider.SendInDoubt(err) {
		// No answer, or a server error: Graph may have accepted it.
		err = provider.MaybeSent(err)
	}
	return provider.SendResult{}, err
}

// sendRoot is the mailbox a message is sent from (OutgoingMessage.Delegation):
// "on behalf of" goes through the signed-in user's own mailbox (Graph then
// keeps From and sets Sender), "send as" through the other address's mailbox.
func (a *Adapter) sendRoot(msg provider.OutgoingMessage) string {
	switch msg.Delegation {
	case "onBehalf":
		return "/~me"
	case "sendAs":
		from := strings.TrimSpace(msg.From.Email)
		if from != "" && !strings.EqualFold(from, a.cfg.Email) {
			return "/users/" + url.PathEscape(from)
		}
	}
	return "/me"
}

// addBcc adds a Bcc header for envelope recipients that are not listed in
// To/Cc/Bcc, because Graph derives recipients from the MIME headers.
func addBcc(raw []byte, recipients []string) []byte {
	if len(recipients) == 0 {
		return raw
	}
	headerEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		headerEnd = bytes.Index(raw, []byte("\n\n"))
	}
	if headerEnd < 0 {
		headerEnd = len(raw)
	}
	headerBlock := raw[:headerEnd]
	listed := map[string]bool{}
	parsedAll := true
	if m, err := mail.ReadMessage(bytes.NewReader(append(append([]byte{}, headerBlock...), "\r\n\r\n"...))); err == nil {
		for _, k := range []string{"To", "Cc", "Bcc"} {
			if m.Header.Get(k) == "" {
				continue
			}
			list, err := m.Header.AddressList(k)
			if err != nil {
				parsedAll = false
				continue
			}
			for _, ad := range list {
				listed[strings.ToLower(provider.ASCIIAddress(ad.Address))] = true
			}
		}
	} else {
		parsedAll = false
	}
	lowerHeader := strings.ToLower(string(headerBlock))
	var bcc []string
	seen := map[string]bool{}
	for _, r := range recipients {
		addr := provider.ASCIIAddress(strings.TrimSpace(r))
		la := strings.ToLower(addr)
		if addr == "" || listed[la] || seen[la] {
			continue
		}
		if !parsedAll && strings.Contains(lowerHeader, la) {
			continue // unparseable header that mentions the address: assume listed
		}
		seen[la] = true
		bcc = append(bcc, addr)
	}
	if len(bcc) == 0 {
		return raw
	}
	var b bytes.Buffer
	b.WriteString("Bcc: ")
	for i, addr := range bcc {
		if i > 0 {
			b.WriteString(",\r\n ")
		}
		b.WriteString((&mail.Address{Address: addr}).String())
	}
	b.WriteString("\r\n")
	b.Write(raw)
	return b.Bytes()
}

// FetchRaw downloads the MIME content of a message.
func (a *Adapter) FetchRaw(ctx context.Context, ref provider.MessageRef) ([]byte, error) {
	limit := int64(maxRawSize)
	capped := false
	if l := provider.FetchLimit(ctx); l > 0 && l < limit {
		limit, capped = l, true
	}
	data, _, err := a.request(ctx, http.MethodGet, msgPath(ref)+"/$value", nil, "", limit)
	if capped && errors.Is(err, errResponseTooLarge) {
		return nil, provider.ErrTooLarge
	}
	return data, err
}

// CreateFolder creates a mail folder (top level when parentRemoteID is "").
func (a *Adapter) CreateFolder(ctx context.Context, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("microsoft: empty folder name")}
	}
	p := "/me/mailFolders"
	if parentRemoteID != "" {
		p = "/me/mailFolders/" + url.PathEscape(parentRemoteID) + "/childFolders"
	}
	var g gFolder
	if err := a.sendJSON(ctx, http.MethodPost, p, map[string]any{"displayName": name}, &g); err != nil {
		return provider.Folder{}, err
	}
	f := provider.Folder{
		RemoteID:       g.ID,
		Name:           g.DisplayName,
		Path:           g.DisplayName,
		ParentRemoteID: parentRemoteID,
		Role:           provider.RoleCustom,
		Selectable:     true,
		Total:          g.TotalItemCount,
		Unread:         g.UnreadItemCount,
	}
	if f.Name == "" {
		f.Name, f.Path = name, name
	}
	if parentRemoteID != "" {
		parent, ok := a.cachedFolder(parentRemoteID)
		if !ok {
			if _, err := a.listFolders(ctx); err == nil {
				parent, ok = a.cachedFolder(parentRemoteID)
			}
		}
		if ok {
			f.Path = parent.Path + "/" + f.Name
		}
	}
	a.mu.Lock()
	if a.folders == nil {
		a.folders = map[string]folderInfo{}
	}
	a.folders[f.RemoteID] = folderInfo{Folder: f}
	a.mu.Unlock()
	return f, nil
}

// reportPhishing reports messages to Microsoft as phishing (Graph
// reportMessage, which also moves them to Junk Email). Messages the report
// fails for (an account or Graph version without it) are moved to Junk
// Email like spam.
func (a *Adapter) reportPhishing(ctx context.Context, refs []provider.MessageRef) (provider.OperationResult, error) {
	reqs := make([]batchRequest, len(refs))
	for i, r := range refs {
		reqs[i] = newBatchRequest(http.MethodPost, msgPath(r)+"/reportMessage",
			map[string]any{"IsMessageMoveRequested": true, "ReportAction": "phish"})
	}
	res, err := a.batch(ctx, reqs)
	if err != nil {
		return provider.OperationResult{}, err
	}
	var rest []provider.MessageRef
	for i, r := range res {
		if r.Err == nil {
			continue
		}
		if provider.IsAuthError(r.Err) {
			return provider.OperationResult{}, r.Err
		}
		rest = append(rest, refs[i])
	}
	if len(rest) == 0 {
		// Reported messages got new ids in Junk Email; the next sync finds them.
		return provider.OperationResult{}, nil
	}
	return a.moveAll(ctx, rest, "junkemail")
}
