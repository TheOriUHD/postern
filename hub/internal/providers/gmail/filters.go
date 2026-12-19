package gmail

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"

	"postern/hub/internal/provider"
)

// Gmail's own filters (users.settings.filters.list), shown read-only next to
// Postern's rules: they run before Postern sees the mail.

var _ provider.ServerFilterLister = (*Adapter)(nil)

// filtersManageURL is where the user changes Gmail filters.
const filtersManageURL = "https://mail.google.com/mail/u/0/#settings/filters"

type apiFilter struct {
	ID       string `json:"id"`
	Criteria struct {
		From           string `json:"from"`
		To             string `json:"to"`
		Subject        string `json:"subject"`
		Query          string `json:"query"`
		NegatedQuery   string `json:"negatedQuery"`
		HasAttachment  bool   `json:"hasAttachment"`
		ExcludeChats   bool   `json:"excludeChats"`
		Size           int64  `json:"size"`
		SizeComparison string `json:"sizeComparison"`
	} `json:"criteria"`
	Action struct {
		AddLabelIDs    []string `json:"addLabelIds"`
		RemoveLabelIDs []string `json:"removeLabelIds"`
		Forward        string   `json:"forward"`
	} `json:"action"`
}

// ServerFilters implements provider.ServerFilterLister.
func (a *Adapter) ServerFilters(ctx context.Context) (string, []provider.ServerFilter, string, error) {
	var resp struct {
		Filter []apiFilter `json:"filter"`
	}
	if err := a.call(ctx, http.MethodGet, "/settings/filters", nil, nil, &resp); err != nil {
		return "gmail", nil, filtersManageURL, settingsError(err)
	}
	names := map[string]string{}
	if len(resp.Filter) > 0 {
		if labels, err := a.listLabels(ctx); err == nil {
			for _, l := range labels {
				names[l.ID] = l.Name
			}
		}
	}
	out := make([]provider.ServerFilter, 0, len(resp.Filter))
	for _, f := range resp.Filter {
		crit := filterCriteria(&f)
		sum := crit
		if acts := filterActions(&f, names); acts != "" {
			sum += " → " + acts
		}
		out = append(out, provider.ServerFilter{ID: f.ID, Name: crit, Summary: sum, Enabled: true})
	}
	return "gmail", out, filtersManageURL, nil
}

func filterCriteria(f *apiFilter) string {
	c := &f.Criteria
	var parts []string
	add := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, label+" "+v)
		}
	}
	add("From", c.From)
	add("To", c.To)
	if s := strings.TrimSpace(c.Subject); s != "" {
		parts = append(parts, "Subject “"+s+"”")
	}
	add("Matches", c.Query)
	add("Doesn't match", c.NegatedQuery)
	if c.HasAttachment {
		parts = append(parts, "Has attachment")
	}
	if c.Size > 0 {
		cmp := "Larger than"
		if c.SizeComparison == "smaller" {
			cmp = "Smaller than"
		}
		parts = append(parts, cmp+" "+humanBytes(c.Size))
	}
	if len(parts) == 0 {
		return "All mail"
	}
	return strings.Join(parts, ", ")
}

func filterActions(f *apiFilter, names map[string]string) string {
	var parts []string
	for _, id := range f.Action.AddLabelIDs {
		switch id {
		case labelTrash:
			parts = append(parts, "delete")
		case labelStarred:
			parts = append(parts, "star")
		case labelImportant:
			parts = append(parts, "mark important")
		case labelSpam:
			parts = append(parts, "mark as spam")
		default:
			if cat, ok := strings.CutPrefix(id, "CATEGORY_"); ok {
				parts = append(parts, "category "+strings.ToLower(cat))
			} else if n := names[id]; n != "" {
				parts = append(parts, "label "+n)
			} else {
				parts = append(parts, "label "+id)
			}
		}
	}
	for _, id := range f.Action.RemoveLabelIDs {
		switch id {
		case labelInbox:
			parts = append(parts, "skip Inbox")
		case labelUnread:
			parts = append(parts, "mark read")
		case labelImportant:
			parts = append(parts, "never important")
		case labelSpam:
			parts = append(parts, "never spam")
		}
	}
	if fw := strings.TrimSpace(f.Action.Forward); fw != "" {
		parts = append(parts, "forward to "+fw)
	}
	return strings.Join(parts, ", ")
}

func humanBytes(n int64) string {
	const k = 1024
	switch {
	case n >= k*k:
		return oneDecimal(float64(n)/(k*k)) + " MB"
	case n >= k:
		return oneDecimal(float64(n)/k) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

func oneDecimal(x float64) string { return strconv.FormatFloat(math.Round(x*10)/10, 'f', -1, 64) }
