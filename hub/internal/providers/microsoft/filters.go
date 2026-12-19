package microsoft

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"postern/hub/internal/provider"
)

// Outlook inbox rules (GET /me/mailFolders/inbox/messageRules), shown
// read-only next to Postern's rules. Needs MailboxSettings.Read (the
// "mailSettings" grant).

var _ provider.ServerFilterLister = (*Adapter)(nil)

const rulesManageURL = "https://outlook.office.com/mail/options/mail/rules"

type graphRecipient struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

type messageRule struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Sequence    int    `json:"sequence"`
	IsEnabled   bool   `json:"isEnabled"`
	HasError    bool   `json:"hasError"`
	Conditions  *struct {
		FromAddresses         []graphRecipient `json:"fromAddresses"`
		SentToAddresses       []graphRecipient `json:"sentToAddresses"`
		SubjectContains       []string         `json:"subjectContains"`
		BodyContains          []string         `json:"bodyContains"`
		BodyOrSubjectContains []string         `json:"bodyOrSubjectContains"`
		SenderContains        []string         `json:"senderContains"`
		HeaderContains        []string         `json:"headerContains"`
		HasAttachments        bool             `json:"hasAttachments"`
	} `json:"conditions"`
	Actions *struct {
		MoveToFolder        string           `json:"moveToFolder"`
		CopyToFolder        string           `json:"copyToFolder"`
		Delete              bool             `json:"delete"`
		PermanentDelete     bool             `json:"permanentDelete"`
		MarkAsRead          bool             `json:"markAsRead"`
		MarkImportance      string           `json:"markImportance"`
		AssignCategories    []string         `json:"assignCategories"`
		ForwardTo           []graphRecipient `json:"forwardTo"`
		ForwardAsAttachment []graphRecipient `json:"forwardAsAttachmentTo"`
		RedirectTo          []graphRecipient `json:"redirectTo"`
		StopProcessingRules bool             `json:"stopProcessingRules"`
	} `json:"actions"`
}

// maxFolderLookups bounds the folder-name lookups of one listing.
const maxFolderLookups = 20

// ServerFilters implements provider.ServerFilterLister.
func (a *Adapter) ServerFilters(ctx context.Context) (string, []provider.ServerFilter, string, error) {
	var resp struct {
		Value []messageRule `json:"value"`
	}
	if err := a.getJSON(ctx, "/me/mailFolders/inbox/messageRules", &resp); err != nil {
		return "graph", nil, rulesManageURL, settingsError(err)
	}
	sort.SliceStable(resp.Value, func(i, j int) bool { return resp.Value[i].Sequence < resp.Value[j].Sequence })
	folders := map[string]string{}
	folderName := func(id string) string {
		if id == "" {
			return ""
		}
		if n, ok := folders[id]; ok {
			return n
		}
		n := "a folder"
		if len(folders) < maxFolderLookups {
			var f struct {
				DisplayName string `json:"displayName"`
			}
			if err := a.getJSON(ctx, "/me/mailFolders/"+url.PathEscape(id)+"?$select=displayName", &f); err == nil && f.DisplayName != "" {
				n = f.DisplayName
			}
		}
		folders[id] = n
		return n
	}
	out := make([]provider.ServerFilter, 0, len(resp.Value))
	for _, r := range resp.Value {
		sum := ruleConditions(&r)
		if acts := ruleActions(&r, folderName); acts != "" {
			sum += " → " + acts
		}
		if r.HasError {
			sum += " (Outlook reports an error in this rule)"
		}
		name := strings.TrimSpace(r.DisplayName)
		if name == "" {
			name = "Rule"
		}
		out = append(out, provider.ServerFilter{ID: r.ID, Name: name, Summary: sum, Enabled: r.IsEnabled})
	}
	return "graph", out, rulesManageURL, nil
}

func addrList(rs []graphRecipient) string {
	var out []string
	for _, r := range rs {
		if a := strings.TrimSpace(r.EmailAddress.Address); a != "" {
			out = append(out, a)
		} else if n := strings.TrimSpace(r.EmailAddress.Name); n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " or ")
}

func quoted(words []string) string {
	var out []string
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, "“"+w+"”")
		}
	}
	return strings.Join(out, " or ")
}

func ruleConditions(r *messageRule) string {
	c := r.Conditions
	if c == nil {
		return "All mail"
	}
	var parts []string
	if s := addrList(c.FromAddresses); s != "" {
		parts = append(parts, "From "+s)
	}
	if s := addrList(c.SentToAddresses); s != "" {
		parts = append(parts, "To "+s)
	}
	if s := quoted(c.SenderContains); s != "" {
		parts = append(parts, "Sender contains "+s)
	}
	if s := quoted(c.SubjectContains); s != "" {
		parts = append(parts, "Subject contains "+s)
	}
	if s := quoted(c.BodyContains); s != "" {
		parts = append(parts, "Body contains "+s)
	}
	if s := quoted(c.BodyOrSubjectContains); s != "" {
		parts = append(parts, "Subject or body contains "+s)
	}
	if s := quoted(c.HeaderContains); s != "" {
		parts = append(parts, "Header contains "+s)
	}
	if c.HasAttachments {
		parts = append(parts, "Has attachment")
	}
	if len(parts) == 0 {
		return "All mail"
	}
	return strings.Join(parts, ", ")
}

func ruleActions(r *messageRule, folderName func(string) string) string {
	x := r.Actions
	if x == nil {
		return ""
	}
	var parts []string
	if x.MoveToFolder != "" {
		parts = append(parts, "move to "+folderName(x.MoveToFolder))
	}
	if x.CopyToFolder != "" {
		parts = append(parts, "copy to "+folderName(x.CopyToFolder))
	}
	if x.Delete {
		parts = append(parts, "delete")
	}
	if x.PermanentDelete {
		parts = append(parts, "delete permanently")
	}
	if x.MarkAsRead {
		parts = append(parts, "mark read")
	}
	if x.MarkImportance != "" {
		parts = append(parts, "mark "+strings.ToLower(x.MarkImportance)+" importance")
	}
	if len(x.AssignCategories) > 0 {
		parts = append(parts, "category "+strings.Join(x.AssignCategories, ", "))
	}
	if s := addrList(x.ForwardTo); s != "" {
		parts = append(parts, "forward to "+s)
	}
	if s := addrList(x.ForwardAsAttachment); s != "" {
		parts = append(parts, "forward as attachment to "+s)
	}
	if s := addrList(x.RedirectTo); s != "" {
		parts = append(parts, "redirect to "+s)
	}
	if x.StopProcessingRules {
		parts = append(parts, "stop processing more rules")
	}
	return strings.Join(parts, ", ")
}
