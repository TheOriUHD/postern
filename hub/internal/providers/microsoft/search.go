package microsoft

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"postern/hub/internal/provider"
)

// Search implements provider.Searcher with Graph's $search (KQL), then reads
// the matches like Refresh does.
func (a *Adapter) Search(ctx context.Context, sq provider.SearchQuery, limit int, sink provider.Sink) ([]provider.MessageRef, error) {
	kql := graphKQL(sq)
	if kql == "" {
		return nil, provider.ErrNotSupported
	}
	if limit <= 0 || limit > 250 {
		limit = 100
	}
	q := url.Values{}
	q.Set("$search", `"`+kql+`"`)
	q.Set("$top", strconv.Itoa(limit))
	q.Set("$select", "id")
	var resp struct {
		Value []struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := a.getJSON(ctx, "/me/messages?"+q.Encode(), &resp, preferImmutable); err != nil {
		return nil, err
	}
	refs := make([]provider.MessageRef, 0, len(resp.Value))
	for _, v := range resp.Value {
		if v.ID != "" {
			refs = append(refs, provider.MessageRef{RemoteID: v.ID})
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}
	if err := a.Refresh(ctx, refs, sink); err != nil {
		return nil, err
	}
	return refs, nil
}

// graphKQL writes a SearchQuery as the KQL that $search takes (without the
// surrounding quotes, which the caller adds).
func graphKQL(sq provider.SearchQuery) string {
	clean := func(v string) string {
		v = strings.NewReplacer(`"`, ``, `\`, ``).Replace(v)
		if strings.ContainsAny(v, " \t") {
			return "'" + strings.ReplaceAll(v, "'", "") + "'"
		}
		return v
	}
	var parts []string
	for _, t := range sq.Text {
		parts = append(parts, clean(t))
	}
	for _, f := range sq.From {
		parts = append(parts, "from:"+clean(f))
	}
	for _, f := range sq.To {
		parts = append(parts, "to:"+clean(f))
	}
	for _, f := range sq.Subject {
		parts = append(parts, "subject:"+clean(f))
	}
	if len(parts) == 0 {
		return ""
	}
	if !sq.After.IsZero() {
		parts = append(parts, "received>="+sq.After.UTC().Format("2006-01-02"))
	}
	if !sq.Before.IsZero() {
		parts = append(parts, "received<"+sq.Before.UTC().Format("2006-01-02"))
	}
	return strings.Join(parts, " AND ")
}
