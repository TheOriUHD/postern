package pcontacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// fakeGoogle serves connections/otherContacts keyed by syncToken+pageToken.
func fakeGoogle(t *testing.T) *httptest.Server {
	t.Helper()
	conn := map[string]string{
		"|": `{"connections":[
			{"resourceName":"people/c1","names":[{"displayName":"Al"},{"metadata":{"primary":true},"displayName":"Alice Adams"}],
			 "emailAddresses":[{"value":"  Alice@Example.COM "},{"value":"alice@example.com"},{"value":"nope"}],
			 "phoneNumbers":[{"value":"+49 30 1","type":"mobile","formattedType":"Mobile"},{"value":"+49 30 2","formattedType":"Work"}],
			 "organizations":[{"name":"ACME","title":"CEO"}],
			 "addresses":[{"formattedValue":"Hauptstr. 1\n10115 Berlin\nGermany","type":"home"}],
			 "birthdays":[{"date":{"month":4,"day":2}}]},
			{"resourceName":"people/c2","names":[{"displayName":"No Mail"}]}
		],"nextPageToken":"p2"}`,
		"|p2": `{"connections":[
			{"resourceName":"people/c3","names":[{"displayName":"Bob"}],"emailAddresses":[{"value":"bob@example.org"}],
			 "addresses":[{"streetAddress":"Main St 5","postalCode":"12345","city":"Town","country":"USA","type":"work"}],
			 "birthdays":[{"date":{"year":1990,"month":4,"day":2}}]}
		],"nextSyncToken":"cs1"}`,
		"cs1|": `{"connections":[
			{"resourceName":"people/c1","metadata":{"deleted":true}},
			{"resourceName":"people/c3","names":[{"displayName":"Bob"}]},
			{"resourceName":"people/c4","names":[{"displayName":"Carl"}],"emailAddresses":[{"value":"carl@example.net"}],"birthdays":[{"text":"1985-12-24"}]}
		],"nextSyncToken":"cs2"}`,
	}
	other := map[string]string{
		"|":    `{"otherContacts":[{"resourceName":"otherContacts/c9","names":[{"displayName":"Dora"}],"emailAddresses":[{"value":"dora@example.com"}]}],"nextSyncToken":"os1"}`,
		"os1|": `{"otherContacts":[{"resourceName":"otherContacts/c9","metadata":{"deleted":true}}],"nextSyncToken":"os2"}`,
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("pageSize") != "1000" || q.Get("requestSyncToken") != "true" {
			t.Errorf("missing paging params: %s", r.URL)
		}
		key := q.Get("syncToken") + "|" + q.Get("pageToken")
		var m map[string]string
		switch r.URL.Path {
		case "/v1/people/me/connections":
			if q.Get("personFields") != googlePersonFields {
				t.Errorf("personFields = %q", q.Get("personFields"))
			}
			m = conn
		case "/v1/otherContacts":
			if q.Get("readMask") != googleOtherMask {
				t.Errorf("readMask = %q", q.Get("readMask"))
			}
			m = other
		}
		if q.Get("syncToken") == "old" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Sync token is expired. Clear local cache and retry call without the sync token.","status":"FAILED_PRECONDITION"}}`))
			return
		}
		body, found := m[key]
		if !found {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"no such page","status":"NOT_FOUND"}}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
}

func TestGoogleFullAndIncremental(t *testing.T) {
	srv := fakeGoogle(t)
	defer srv.Close()
	ctx := context.Background()

	full, err := Google(ctx, srv.Client(), srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if !full.Full || len(full.Deleted) != 0 {
		t.Fatalf("want Full without deletions, got %+v", full)
	}
	want := []Card{
		{RemoteID: "people/c1", Name: "Alice Adams", Emails: []string{"alice@example.com"},
			Phones:  []Labeled{{"mobile", "+49 30 1"}, {"work", "+49 30 2"}},
			Company: "ACME", JobTitle: "CEO",
			Addresses: []Labeled{{"home", "Hauptstr. 1, 10115 Berlin, Germany"}},
			Birthday:  "--04-02", WebURL: "https://contacts.google.com/person/c1"},
		{RemoteID: "people/c3", Name: "Bob", Emails: []string{"bob@example.org"},
			Addresses: []Labeled{{"work", "Main St 5, 12345 Town, USA"}},
			Birthday:  "1990-04-02", WebURL: "https://contacts.google.com/person/c3"},
		{RemoteID: "otherContacts/c9", Name: "Dora", Emails: []string{"dora@example.com"}, Other: true},
	}
	if !reflect.DeepEqual(full.Cards, want) {
		t.Fatalf("cards:\n got %+v\nwant %+v", full.Cards, want)
	}
	var cur googleCursor
	if err := json.Unmarshal([]byte(full.Cursor), &cur); err != nil || cur.C != "cs1" || cur.O != "os1" {
		t.Fatalf("cursor %q", full.Cursor)
	}

	inc, err := Google(ctx, srv.Client(), srv.URL, full.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	if inc.Full {
		t.Fatal("incremental result marked Full")
	}
	if want := []string{"people/c1", "people/c3", "otherContacts/c9"}; !reflect.DeepEqual(inc.Deleted, want) {
		t.Fatalf("deleted %v, want %v", inc.Deleted, want)
	}
	if len(inc.Cards) != 1 || inc.Cards[0].RemoteID != "people/c4" || inc.Cards[0].Birthday != "1985-12-24" {
		t.Fatalf("cards %+v", inc.Cards)
	}
	if json.Unmarshal([]byte(inc.Cursor), &cur); cur.C != "cs2" || cur.O != "os2" {
		t.Fatalf("cursor %q", inc.Cursor)
	}
}

func TestGoogleExpiredToken(t *testing.T) {
	srv := fakeGoogle(t)
	defer srv.Close()
	res, err := Google(context.Background(), srv.Client(), srv.URL, `{"c":"old","o":"os1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Full || len(res.Cards) != 3 || len(res.Deleted) != 0 {
		t.Fatalf("want full restart, got Full=%v cards=%d deleted=%v", res.Full, len(res.Cards), res.Deleted)
	}
}

func TestGoogleErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		code   string
	}{
		{403, `{"error":{"code":403,"message":"Request had insufficient authentication scopes.","status":"PERMISSION_DENIED"}}`, "PERMISSION_DENIED"},
		{429, `{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}`, "RESOURCE_EXHAUSTED"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := Google(context.Background(), srv.Client(), srv.URL, "")
		srv.Close()
		var he *HTTPError
		if !errors.As(err, &he) || he.Status != tc.status || he.Code != tc.code || he.Message == "" {
			t.Errorf("status %d: got %v", tc.status, err)
		}
	}
}
