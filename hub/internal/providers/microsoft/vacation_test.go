package microsoft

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

type settingsGraph struct {
	replies map[string]any
	patches []map[string]any
	deny    bool
}

func (f *settingsGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if f.deny {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":"ErrorAccessDenied","message":"Access is denied. Check credentials and try again."}}`)
		return
	}
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/v1.0") {
	case "GET /me/mailboxSettings/automaticRepliesSetting":
		_ = json.NewEncoder(w).Encode(f.replies)
	case "PATCH /me/mailboxSettings":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.patches = append(f.patches, body)
		f.replies = body["automaticRepliesSetting"].(map[string]any)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	case "GET /me/mailFolders/inbox/messageRules":
		_, _ = io.WriteString(w, `{"value":[
			{"id":"r2","displayName":"Newsletters","sequence":2,"isEnabled":false,"conditions":{"senderContains":["news"]},"actions":{"delete":true}},
			{"id":"r1","displayName":"Boss","sequence":1,"isEnabled":true,"conditions":{"fromAddresses":[{"emailAddress":{"address":"boss@contoso.com"}}]},
			 "actions":{"moveToFolder":"AAMk-work","markImportance":"high","stopProcessingRules":true}}]}`)
	case "GET /me/mailFolders/AAMk-work":
		_, _ = io.WriteString(w, `{"displayName":"Work"}`)
	default:
		http.NotFound(w, r)
	}
}

func newSettingsAdapter(t *testing.T, f *settingsGraph) *Adapter {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a, err := newAdapter(provider.Config{Kind: provider.KindMicrosoft, Email: "you@contoso.com",
		Creds:      provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "t"})},
		HTTPClient: srv.Client(), Now: func() time.Time { return testNow }}, srv.URL+"/v1.0")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestGraphVacation(t *testing.T) {
	ctx := context.Background()
	f := &settingsGraph{replies: map[string]any{"status": "scheduled", "externalAudience": "contactsOnly",
		"scheduledStartDateTime": map[string]any{"dateTime": "2026-12-24T08:00:00.0000000", "timeZone": "UTC"},
		"scheduledEndDateTime":   map[string]any{"dateTime": "2027-01-04T10:00:00.0000000", "timeZone": "Europe/Berlin"},
		"internalReplyMessage":   "<html><body><div>Back on <b>Monday</b>.<br>Ask Anna.</div></body></html>",
		"externalReplyMessage":   "<html><body><div>Back on <b>Monday</b>.<br>Ask Anna.</div></body></html>"}}
	a := newSettingsAdapter(t, f)
	v, err := a.GetVacation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Enabled || v.Message != "Back on Monday.\nAsk Anna." || v.ExternalMessage != "" || v.ContactsOnly ||
		!v.Start.Equal(time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)) || !v.End.Equal(time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("get: %+v", v)
	}
	// An open end is written ten years out and read back as open; the
	// contactsOnly audience Postern has no switch for is kept.
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Message: "Away <until> 5", ExternalMessage: "Away.",
		Start: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	ar := f.patches[0]["automaticRepliesSetting"].(map[string]any)
	if ar["status"] != "scheduled" || ar["externalAudience"] != "contactsOnly" ||
		ar["internalReplyMessage"] != "<html><body><div>Away &lt;until&gt; 5</div></body></html>" ||
		ar["scheduledEndDateTime"].(map[string]any)["dateTime"] != "2037-02-01T00:00:00.0000000" {
		t.Fatalf("patch: %v", ar)
	}
	v, _ = a.GetVacation(ctx)
	if !v.End.IsZero() || v.ExternalMessage != "Away." || v.Message != "Away <until> 5" {
		t.Fatalf("round trip: %+v", v)
	}
	// Only my organisation; no range = always on; off = disabled.
	_ = a.SetVacation(ctx, provider.Vacation{Enabled: true, Message: "x", ContactsOnly: true})
	if ar := f.replies; ar["status"] != "alwaysEnabled" || ar["externalAudience"] != "none" {
		t.Fatalf("always: %v", ar)
	}
	_ = a.SetVacation(ctx, provider.Vacation{Message: "x"})
	if f.replies["status"] != "disabled" {
		t.Fatalf("off: %v", f.replies)
	}
	f.deny = true
	if _, err := a.GetVacation(ctx); !errors.Is(err, provider.ErrNeedsPermission) {
		t.Fatalf("denied: %v", err)
	}
}

func TestGraphServerFilters(t *testing.T) {
	f := &settingsGraph{}
	a := newSettingsAdapter(t, f)
	src, list, manage, err := a.ServerFilters(context.Background())
	if err != nil || src != "graph" || manage != rulesManageURL || len(list) != 2 {
		t.Fatalf("%s %v %s %v", src, list, manage, err)
	}
	if list[0].Name != "Boss" || !list[0].Enabled ||
		list[0].Summary != "From boss@contoso.com → move to Work, mark high importance, stop processing more rules" {
		t.Fatalf("first: %+v", list[0])
	}
	if list[1].Enabled || list[1].Summary != "Sender contains “news” → delete" {
		t.Fatalf("second: %+v", list[1])
	}
	f.deny = true
	if _, _, _, err := a.ServerFilters(context.Background()); !errors.Is(err, provider.ErrNeedsPermission) {
		t.Fatalf("denied: %v", err)
	}
}
