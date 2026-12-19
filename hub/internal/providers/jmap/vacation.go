package jmap

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/sieve"
)

// The JMAP vacation responder (RFC 8621 §8, VacationResponse "singleton")
// and Sieve scripts (RFC 9661, SieveScript/get) for the read-only server
// filters list. Servers without the capability: provider.ErrNotSupported.

const (
	capVacation = "urn:ietf:params:jmap:vacationresponse"
	capSieve    = "urn:ietf:params:jmap:sieve"
)

var (
	_ provider.VacationResponder  = (*Adapter)(nil)
	_ provider.ServerFilterLister = (*Adapter)(nil)
)

// extraAccount is the account for an optional capability the server lists:
// the primary one, else the mail account ("" = the server lacks it).
func extraAccount(sj *sessionJSON, capURN, mailAccount string) string {
	if _, ok := sj.Capabilities[capURN]; !ok {
		return ""
	}
	if id := sj.PrimaryAccounts[capURN]; id != "" {
		return id
	}
	return mailAccount
}

type vacationResponse struct {
	ID        string  `json:"id"`
	IsEnabled bool    `json:"isEnabled"`
	FromDate  *string `json:"fromDate"`
	ToDate    *string `json:"toDate"`
	Subject   *string `json:"subject"`
	TextBody  *string `json:"textBody"`
	HTMLBody  *string `json:"htmlBody"`
}

// VacationVia implements provider.VacationResponder.
func (a *Adapter) VacationVia() string { return "jmap" }

func (a *Adapter) vacationAccount(ctx context.Context) (string, error) {
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return "", err
	}
	if sess.VacationAccount == "" {
		return "", provider.ErrNotSupported
	}
	return sess.VacationAccount, nil
}

// GetVacation implements provider.VacationResponder.
func (a *Adapter) GetVacation(ctx context.Context) (*provider.Vacation, error) {
	acct, err := a.vacationAccount(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := a.call(ctx, []string{capCore, capVacation},
		invocation{"VacationResponse/get", obj{"accountId": acct, "ids": []string{"singleton"}}, "v"})
	if err != nil {
		return nil, err
	}
	var resp struct {
		List []vacationResponse `json:"list"`
	}
	if err := rs.get("v", "VacationResponse/get", &resp); err != nil {
		return nil, err
	}
	v := &provider.Vacation{}
	if len(resp.List) == 0 {
		return v, nil
	}
	vr := resp.List[0]
	v.Enabled = vr.IsEnabled
	v.Start, v.End = utcDate(vr.FromDate), utcDate(vr.ToDate)
	if vr.Subject != nil {
		v.Subject = *vr.Subject
	}
	if vr.TextBody != nil {
		v.Message = *vr.TextBody
	}
	return v, nil
}

// SetVacation implements provider.VacationResponder.
func (a *Adapter) SetVacation(ctx context.Context, v provider.Vacation) error {
	acct, err := a.vacationAccount(ctx)
	if err != nil {
		return err
	}
	patch := obj{
		"isEnabled": v.Enabled,
		"fromDate":  jmapDate(v.Start),
		"toDate":    jmapDate(v.End),
		"subject":   nilIfEmpty(v.Subject),
		"textBody":  v.Message,
		"htmlBody":  nil,
	}
	rs, err := a.call(ctx, []string{capCore, capVacation},
		invocation{"VacationResponse/set", obj{"accountId": acct, "update": obj{"singleton": patch}}, "s"})
	if err != nil {
		return err
	}
	var resp struct {
		NotUpdated map[string]json.RawMessage `json:"notUpdated"`
	}
	if err := rs.get("s", "VacationResponse/set", &resp); err != nil {
		return err
	}
	if raw, ok := resp.NotUpdated["singleton"]; ok {
		var se MethodError
		_ = json.Unmarshal(raw, &se)
		if se.Type == "forbidden" {
			return provider.ErrNeedsPermission
		}
		return &provider.PermanentError{Err: fmt.Errorf("jmap: the server refused the vacation response: %w", &se)}
	}
	return nil
}

func utcDate(s *string) time.Time {
	if s == nil || *s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func jmapDate(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ServerFilters implements provider.ServerFilterLister: the account's Sieve
// scripts (name, active, a rough summary of the active one's rules).
func (a *Adapter) ServerFilters(ctx context.Context) (string, []provider.ServerFilter, string, error) {
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return "jmap", nil, "", err
	}
	if sess.SieveAccount == "" {
		return "none", nil, "", nil
	}
	rs, err := a.call(ctx, []string{capCore, capSieve},
		invocation{"SieveScript/get", obj{"accountId": sess.SieveAccount, "ids": nil}, "g"})
	if err != nil {
		return "jmap", nil, "", err
	}
	var resp struct {
		List []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			BlobID   string `json:"blobId"`
			IsActive bool   `json:"isActive"`
		} `json:"list"`
	}
	if err := rs.get("g", "SieveScript/get", &resp); err != nil {
		return "jmap", nil, "", err
	}
	sort.SliceStable(resp.List, func(i, j int) bool { return resp.List[i].IsActive && !resp.List[j].IsActive })
	dl := *sess
	dl.MailAccount = sess.SieveAccount
	out := make([]provider.ServerFilter, 0, len(resp.List))
	for _, sc := range resp.List {
		sum := "Sieve script"
		if sc.BlobID != "" {
			if body, err := a.download(ctx, &dl, sc.BlobID, "application/sieve", "script.siv"); err == nil {
				sum = sieve.Summary(string(body))
			}
		}
		name := sc.Name
		if name == "" {
			name = sc.ID
		}
		out = append(out, provider.ServerFilter{ID: sc.ID, Name: name, Summary: sum, Enabled: sc.IsActive})
	}
	return "jmap", out, "", nil
}
