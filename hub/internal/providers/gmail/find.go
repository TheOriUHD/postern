package gmail

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"postern/hub/internal/provider"
)

var _ provider.MessageFinder = (*Adapter)(nil)

// FindInFolder implements provider.MessageFinder (folder = label id).
func (a *Adapter) FindInFolder(ctx context.Context, label, messageIDHeader string) ([]provider.MessageRef, error) {
	id := strings.Trim(strings.TrimSpace(messageIDHeader), "<>")
	if id == "" || label == "" {
		return nil, nil
	}
	var lr listResp
	q := url.Values{"q": {"rfc822msgid:" + id}, "labelIds": {label}, "includeSpamTrash": {"true"}, "maxResults": {"20"}}
	if err := a.call(ctx, http.MethodGet, "/messages", q, nil, &lr); err != nil {
		return nil, err
	}
	var out []provider.MessageRef
	for _, m := range lr.Messages {
		out = append(out, provider.MessageRef{RemoteID: m.ID, FolderRemoteID: label})
	}
	return out, nil
}
