package jmap

import (
	"context"
	"time"

	"postern/hub/internal/provider"
)

// Search implements provider.Searcher with Email/query (RFC 8621 filter
// conditions, all AND-ed) and Email/get, like the backfill.
func (a *Adapter) Search(ctx context.Context, sq provider.SearchQuery, limit int, sink provider.Sink) ([]provider.MessageRef, error) {
	if sq.Empty() {
		return nil, provider.ErrNotSupported
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var conds []obj
	add := func(key string, vals []string) {
		for _, v := range vals {
			conds = append(conds, obj{key: v})
		}
	}
	add("text", sq.Text)
	add("from", sq.From)
	add("to", sq.To)
	add("subject", sq.Subject)
	if !sq.After.IsZero() {
		conds = append(conds, obj{"after": sq.After.UTC().Format(time.RFC3339)})
	}
	if !sq.Before.IsZero() {
		conds = append(conds, obj{"before": sq.Before.UTC().Format(time.RFC3339)})
	}
	var filter obj = conds[0]
	if len(conds) > 1 {
		filter = obj{"operator": "AND", "conditions": conds}
	}
	rs, err := a.call(ctx, usingMail,
		invocation{"Email/query", obj{"accountId": accountPlaceholder, "filter": filter, "limit": limit,
			"sort": []obj{{"property": "receivedAt", "isAscending": false}}}, "q"},
		invocation{"Email/get", obj{"accountId": accountPlaceholder, "#ids": ref("q", "Email/query", "/ids"), "properties": emailProps}, "g"},
	)
	if err != nil {
		return nil, err
	}
	var qr queryResponse
	if err := rs.get("q", "Email/query", &qr); err != nil {
		return nil, err
	}
	var gr emailGetResponse
	if err := rs.get("g", "Email/get", &gr); err != nil {
		return nil, err
	}
	list := orderByIDs(gr.List, qr.IDs)
	msgs := make([]provider.Message, 0, len(list))
	refs := make([]provider.MessageRef, 0, len(list))
	for _, e := range list {
		m := e.toMessage()
		msgs = append(msgs, m)
		refs = append(refs, m.Ref)
	}
	if len(msgs) > 0 {
		if err := sink.Upsert(ctx, msgs); err != nil {
			return nil, err
		}
	}
	return refs, nil
}
