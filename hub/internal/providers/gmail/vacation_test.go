package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// settingsFake serves the Gmail settings endpoints (vacation, filters,
// labels).
type settingsFake struct {
	vacation   map[string]any
	puts       []map[string]any
	denyWrites bool // 403 insufficientPermissions on PUT
	filters    string
}

func (f *settingsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, apiPrefix) {
	case "GET /settings/vacation":
		_ = json.NewEncoder(w).Encode(f.vacation)
	case "PUT /settings/vacation":
		if f.denyWrites {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":403,"message":"Request had insufficient authentication scopes.","status":"PERMISSION_DENIED","errors":[{"reason":"insufficientPermissions","domain":"global"}]}}`)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.puts = append(f.puts, body)
		f.vacation = body
		_ = json.NewEncoder(w).Encode(body)
	case "GET /settings/filters":
		_, _ = io.WriteString(w, f.filters)
	case "GET /labels":
		_, _ = io.WriteString(w, `{"labels":[{"id":"INBOX","name":"INBOX","type":"system"},{"id":"Label_7","name":"Work/Boss","type":"user"}]}`)
	default:
		http.NotFound(w, r)
	}
}

func newSettingsAdapter(t *testing.T, f *settingsFake) *Adapter {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return newAdapter(provider.Config{Email: "vac-" + t.Name() + "@gmail.com",
		Creds: provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: testToken})}}, srv.URL)
}

func TestGmailVacation(t *testing.T) {
	ctx := context.Background()
	f := &settingsFake{vacation: map[string]any{"enableAutoReply": true, "responseSubject": "Away",
		"responseBodyHtml": "<p>Back <b>Monday</b></p>", "restrictToContacts": true, "restrictToDomain": true,
		"startTime": "1766275200000", "endTime": "1766880000000"}}
	a := newSettingsAdapter(t, f)
	v, err := a.GetVacation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Enabled || v.Subject != "Away" || !strings.Contains(v.Message, "Back Monday") || !v.ContactsOnly ||
		v.Start.UnixMilli() != 1766275200000 || v.End.UnixMilli() != 1766880000000 {
		t.Fatalf("get: %+v", v)
	}
	start := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC)
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Subject: "Out", Message: "Gone fishing", Start: start}); err != nil {
		t.Fatal(err)
	}
	put := f.puts[0]
	if put["enableAutoReply"] != true || put["responseSubject"] != "Out" || put["responseBodyPlainText"] != "Gone fishing" ||
		put["restrictToContacts"] != false || put["restrictToDomain"] != true || put["startTime"] != "1798876800000" || put["endTime"] != nil {
		t.Fatalf("put: %v", put)
	}
	f.denyWrites = true
	if err := a.SetVacation(ctx, provider.Vacation{}); !errors.Is(err, provider.ErrNeedsPermission) {
		t.Fatalf("missing scope: %v", err)
	}
	if a.VacationVia() != "gmail" {
		t.Fatal(a.VacationVia())
	}
}

func TestGmailServerFilters(t *testing.T) {
	f := &settingsFake{filters: `{"filter":[
		{"id":"f1","criteria":{"from":"boss@x.com"},"action":{"addLabelIds":["Label_7"],"removeLabelIds":["INBOX","UNREAD"]}},
		{"id":"f2","criteria":{"subject":"invoice","hasAttachment":true},"action":{"forward":"books@y.de","addLabelIds":["TRASH"]}},
		{"id":"f3","criteria":{"size":2097152,"sizeComparison":"larger"},"action":{"addLabelIds":["CATEGORY_UPDATES"]}}]}`}
	a := newSettingsAdapter(t, f)
	src, list, manage, err := a.ServerFilters(context.Background())
	if err != nil || src != "gmail" || manage != filtersManageURL || len(list) != 3 {
		t.Fatalf("%s %v %s %v", src, list, manage, err)
	}
	want := []string{
		"From boss@x.com → label Work/Boss, skip Inbox, mark read",
		"Subject “invoice”, Has attachment → delete, forward to books@y.de",
		"Larger than 2 MB → category updates",
	}
	for i, w := range want {
		if list[i].Summary != w || !list[i].Enabled {
			t.Errorf("filter %d: %q, want %q", i, list[i].Summary, w)
		}
	}
	if list[0].Name != "From boss@x.com" {
		t.Errorf("name %q", list[0].Name)
	}
	// None at all: an empty list, no label lookup needed.
	f.filters = `{}`
	if _, list, _, err := a.ServerFilters(context.Background()); err != nil || len(list) != 0 {
		t.Fatalf("empty: %v %v", list, err)
	}
}
