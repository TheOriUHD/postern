package pcontacts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestMicrosoftPagingAndMapping(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.0/users/a@b.de/contacts" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`{"value":[
				{"id":"g2","givenName":"Gina","surname":"Graph","emailAddresses":[{"address":"GINA@x.com"}],"birthday":"1990-04-02T11:59:59Z"},
				{"id":"g3","displayName":"No Mail","emailAddresses":[]}
			]}`))
			return
		}
		if r.URL.Query().Get("$top") != "500" || !strings.Contains(r.URL.Query().Get("$select"), "businessAddress") {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"value":[
			{"id":"g1","displayName":"Max Muster","emailAddresses":[{"address":"max@firma.de","name":"Max"}],
			 "businessPhones":["+49 1"],"homePhones":["+49 2"],"mobilePhone":"+49 3",
			 "companyName":"Firma","jobTitle":"Chef",
			 "businessAddress":{"street":"Hauptstr. 1","postalCode":"10115","city":"Berlin","countryOrRegion":"Germany"},
			 "homeAddress":{}, "birthday":"1604-04-02T00:00:00Z"}
		],"@odata.nextLink":"` + srv.URL + `/v1.0/users/a@b.de/contacts?page=2"}`))
	}))
	defer srv.Close()
	res, err := Microsoft(context.Background(), srv.Client(), srv.URL+"/v1.0", "/users/a@b.de", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []Card{
		{RemoteID: "g1", Name: "Max Muster", Emails: []string{"max@firma.de"},
			Phones:  []Labeled{{"work", "+49 1"}, {"home", "+49 2"}, {"mobile", "+49 3"}},
			Company: "Firma", JobTitle: "Chef",
			Addresses: []Labeled{{"work", "Hauptstr. 1, 10115 Berlin, Germany"}},
			Birthday:  "--04-02"},
		{RemoteID: "g2", Name: "Gina Graph", Emails: []string{"gina@x.com"}, Birthday: "1990-04-02"},
	}
	if !res.Full || res.Cursor != "" || !reflect.DeepEqual(res.Cards, want) {
		t.Fatalf("got %+v\nwant %+v", res, want)
	}
}

func TestMicrosoftForeignNextLink(t *testing.T) {
	evilHit := false
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { evilHit = true }))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"value":[],"@odata.nextLink":"` + evil.URL + `/steal"}`))
	}))
	defer srv.Close()
	_, err := Microsoft(context.Background(), srv.Client(), srv.URL+"/v1.0", "/me", "")
	if err == nil || evilHit {
		t.Fatalf("foreign nextLink followed: err=%v hit=%v", err, evilHit)
	}
}

func TestMicrosoftAccessDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"error":{"code":"ErrorAccessDenied","message":"Access is denied."}}`))
	}))
	defer srv.Close()
	_, err := Microsoft(context.Background(), srv.Client(), srv.URL, "/me", "")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 403 || he.Code != "ErrorAccessDenied" || he.Message != "Access is denied." {
		t.Fatalf("got %v", err)
	}
}

func jmapServer(t *testing.T, caps string, cards string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/.well-known/jmap":
			_, _ = w.Write([]byte(`{"capabilities":{` + caps + `},"primaryAccounts":{"urn:ietf:params:jmap:contacts":"A1"},"apiUrl":"/api/"}`))
		case "/api/":
			b, _ := io.ReadAll(r.Body)
			var req struct {
				Using       []string `json:"using"`
				MethodCalls [][]any  `json:"methodCalls"`
			}
			if err := json.Unmarshal(b, &req); err != nil || len(req.MethodCalls) != 1 || req.MethodCalls[0][0] != "ContactCard/get" {
				t.Errorf("bad request %s", b)
			}
			if args := req.MethodCalls[0][1].(map[string]any); args["accountId"] != "A1" || args["ids"] != nil {
				t.Errorf("bad args %v", args)
			}
			_, _ = w.Write([]byte(`{"methodResponses":[["ContactCard/get",{"accountId":"A1","state":"s","list":` + cards + `,"notFound":[]},"0"]],"sessionState":"x"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	return srv
}

func TestJMAPNoContactsCapability(t *testing.T) {
	srv := jmapServer(t, `"urn:ietf:params:jmap:core":{},"urn:ietf:params:jmap:mail":{}`, `[]`)
	defer srv.Close()
	_, err := JMAP(context.Background(), srv.Client(), srv.URL+"/.well-known/jmap", "Bearer tok", "")
	if !errors.Is(err, ErrNoAddressBook) {
		t.Fatalf("got %v", err)
	}
}

func TestJMAPCards(t *testing.T) {
	cards := `[
	 {"@type":"Card","id":"k1","name":{"components":[{"kind":"given","value":"Jane"},{"kind":"surname","value":"Doe"}]},
	  "emails":{"e2":{"address":"Jane@Work.example"},"e1":{"address":"jane@home.example"}},
	  "phones":{"p1":{"number":"+1 555","features":{"mobile":true}},"p2":{"number":"tel:+1 556","contexts":{"work":true}}},
	  "organizations":{"o1":{"name":"Doe Inc"}},
	  "titles":{"t1":{"name":"Founder","kind":"title"}},
	  "addresses":{"a1":{"contexts":{"private":true},"components":[{"kind":"name","value":"Hauptstr."},{"kind":"number","value":"1"},{"kind":"postcode","value":"10115"},{"kind":"locality","value":"Berlin"},{"kind":"country","value":"Germany"}]},
	               "a2":{"full":"1 Main St\nSpringfield"}},
	  "anniversaries":{"b":{"kind":"birth","date":{"@type":"PartialDate","month":4,"day":2}}}},
	 {"@type":"Card","id":"k2","name":{"full":"John Roe"},"emails":{"e":{"address":"john@roe.example"}},
	  "anniversaries":{"x":{"kind":"wedding","date":"2001-01-01"},"b":{"kind":"birth","date":"1980-02-29"}}},
	 {"@type":"Card","id":"k3","name":{"full":"No Mail"}}
	]`
	srv := jmapServer(t, `"urn:ietf:params:jmap:core":{},"urn:ietf:params:jmap:contacts":{}`, cards)
	defer srv.Close()
	res, err := JMAP(context.Background(), srv.Client(), srv.URL+"/.well-known/jmap", "Bearer tok", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []Card{
		{RemoteID: "k1", Name: "Jane Doe", Emails: []string{"jane@work.example", "jane@home.example"},
			Phones:  []Labeled{{"mobile", "+1 555"}, {"work", "+1 556"}},
			Company: "Doe Inc", JobTitle: "Founder",
			Addresses: []Labeled{{"home", "Hauptstr. 1, 10115 Berlin, Germany"}, {"", "1 Main St, Springfield"}},
			Birthday:  "--04-02"},
		{RemoteID: "k2", Name: "John Roe", Emails: []string{"john@roe.example"}, Birthday: "1980-02-29"},
	}
	if !res.Full || !reflect.DeepEqual(res.Cards, want) {
		t.Fatalf("got %+v\nwant %+v", res.Cards, want)
	}
}

func TestJMAPForeignAPIURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"capabilities":{"urn:ietf:params:jmap:contacts":{}},"primaryAccounts":{"urn:ietf:params:jmap:contacts":"A"},"apiUrl":"https://evil.example/api"}`))
	}))
	defer srv.Close()
	if _, err := JMAP(context.Background(), srv.Client(), srv.URL, "Bearer tok", ""); err == nil || errors.Is(err, ErrNoAddressBook) {
		t.Fatalf("want refusal, got %v", err)
	}
}
