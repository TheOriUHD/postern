package gmail

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"postern/hub/internal/provider"
)

// Search implements provider.Searcher with messages.list?q= (Gmail's own
// search syntax), then reads the matches' metadata like the backfill does.
func (a *Adapter) Search(ctx context.Context, sq provider.SearchQuery, limit int, sink provider.Sink) ([]provider.MessageRef, error) {
	q := gmailQuery(sq)
	if q == "" {
		return nil, provider.ErrNotSupported
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	labels, err := a.listLabels(ctx)
	if err != nil {
		return nil, err
	}
	_, folders, _ := buildFolders(labels)
	var lr listResp
	if err := a.call(ctx, http.MethodGet, "/messages", url.Values{"q": {q}, "maxResults": {strconv.Itoa(limit)}}, nil, &lr); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(lr.Messages))
	for _, m := range lr.Messages {
		ids = append(ids, m.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	found, _, err := a.getMetadata(ctx, ids)
	if err != nil {
		return nil, err
	}
	var msgs []provider.Message
	var refs []provider.MessageRef
	for _, id := range ids {
		if m := found[id]; m != nil && !hasLabel(m.LabelIDs, labelChat) {
			pm := a.toMessage(m, folders)
			msgs = append(msgs, pm)
			refs = append(refs, pm.Ref)
		}
	}
	if len(msgs) > 0 {
		if err := sink.Upsert(ctx, msgs); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// gmailQuery writes a SearchQuery in Gmail's search syntax.
func gmailQuery(sq provider.SearchQuery) string {
	var parts []string
	quote := func(v string) string {
		v = strings.ReplaceAll(v, `"`, ``)
		if strings.ContainsAny(v, " \t()") {
			return `"` + v + `"`
		}
		return v
	}
	for _, t := range sq.Text {
		parts = append(parts, quote(t))
	}
	for _, f := range sq.From {
		parts = append(parts, "from:"+quote(f))
	}
	for _, f := range sq.To {
		parts = append(parts, "to:"+quote(f))
	}
	for _, f := range sq.Subject {
		parts = append(parts, "subject:"+quote(f))
	}
	if len(parts) == 0 {
		return ""
	}
	if !sq.After.IsZero() {
		parts = append(parts, "after:"+strconv.FormatInt(sq.After.Unix(), 10))
	}
	if !sq.Before.IsZero() {
		parts = append(parts, "before:"+strconv.FormatInt(sq.Before.Unix(), 10))
	}
	return strings.Join(parts, " ")
}
