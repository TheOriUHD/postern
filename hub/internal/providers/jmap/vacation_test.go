package jmap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// vacFake is a small JMAP server with the vacationresponse and sieve
// capabilities (switchable).
type vacFake struct {
	srv      *httptest.Server
	vacation bool
	sieve    bool
	vr       obj
	sets     []obj
	scripts  map[string]string // blobId → script
}

func newVacFake(t *testing.T) *vacFake {
	f := &vacFake{vacation: true, sieve: true, vr: obj{"id": "singleton", "isEnabled": false, "fromDate": nil, "toDate": nil,
		"subject": nil, "textBody": nil, "htmlBody": nil}, scripts: map[string]string{
		"B1": "require \"fileinto\";\r\nif header :is \"x-spam\" \"yes\" { fileinto \"Junk\"; }\r\n",
		"B2": "keep;",
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /session", func(w http.ResponseWriter, r *http.Request) {
		caps := obj{"urn:ietf:params:jmap:core": obj{}, "urn:ietf:params:jmap:mail": obj{}}
		prim := obj{"urn:ietf:params:jmap:mail": "A1"}
		if f.vacation {
			caps[capVacation] = obj{}
			prim[capVacation] = "A1"
		}
		if f.sieve {
			caps[capSieve] = obj{}
		}
		_ = json.NewEncoder(w).Encode(obj{"capabilities": caps, "primaryAccounts": prim,
			"accounts": obj{"A1": obj{"name": "you", "accountCapabilities": obj{"urn:ietf:params:jmap:mail": obj{}}}},
			"apiUrl":   f.srv.URL + "/api", "downloadUrl": f.srv.URL + "/dl/{accountId}/{blobId}/{name}?type={type}",
			"uploadUrl": f.srv.URL + "/up/{accountId}", "eventSourceUrl": f.srv.URL + "/ev", "state": "s1"})
	})
	mux.HandleFunc("GET /dl/A1/{blob}/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(f.scripts[r.PathValue("blob")]))
	})
	mux.HandleFunc("POST /api", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			MethodCalls [][3]json.RawMessage `json:"methodCalls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var out []any
		for _, c := range req.MethodCalls {
			var name, id string
			var args obj
			_ = json.Unmarshal(c[0], &name)
			_ = json.Unmarshal(c[1], &args)
			_ = json.Unmarshal(c[2], &id)
			switch name {
			case "VacationResponse/get":
				out = append(out, []any{name, obj{"accountId": "A1", "state": "1", "list": []any{f.vr}, "notFound": []any{}}, id})
			case "VacationResponse/set":
				upd := args["update"].(map[string]any)["singleton"].(map[string]any)
				f.sets = append(f.sets, upd)
				if upd["textBody"] == "refuse" {
					out = append(out, []any{name, obj{"notUpdated": obj{"singleton": obj{"type": "invalidProperties", "description": "no"}}}, id})
					continue
				}
				for k, v := range upd {
					f.vr[k] = v
				}
				out = append(out, []any{name, obj{"updated": obj{"singleton": nil}}, id})
			case "SieveScript/get":
				out = append(out, []any{name, obj{"list": []any{
					obj{"id": "S2", "name": "old", "blobId": "B2", "isActive": false},
					obj{"id": "S1", "name": "main", "blobId": "B1", "isActive": true}}}, id})
			default:
				out = append(out, []any{"error", obj{"type": "unknownMethod"}, id})
			}
		}
		_ = json.NewEncoder(w).Encode(obj{"methodResponses": out, "sessionState": "s1"})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func newVacAdapter(t *testing.T, f *vacFake) *Adapter {
	ad, err := New(provider.Config{Kind: provider.KindJMAP, Email: "you@x.test", JMAPSessionURL: f.srv.URL + "/session",
		Creds: provider.Credentials{Token: "tok"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ad.Close() })
	return ad.(*Adapter)
}

func TestJMAPVacation(t *testing.T) {
	ctx := context.Background()
	f := newVacFake(t)
	a := newVacAdapter(t, f)
	v, err := a.GetVacation(ctx)
	if err != nil || v.Enabled || v.Message != "" {
		t.Fatalf("get: %+v %v", v, err)
	}
	from := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC)
	if err := a.SetVacation(ctx, provider.Vacation{Enabled: true, Start: from, Subject: "Away", Message: "Back soon"}); err != nil {
		t.Fatal(err)
	}
	if s := f.sets[0]; s["fromDate"] != "2027-01-02T08:00:00Z" || s["toDate"] != nil || s["isEnabled"] != true || s["htmlBody"] != nil {
		t.Fatalf("set: %v", s)
	}
	v, _ = a.GetVacation(ctx)
	if !v.Enabled || !v.Start.Equal(from) || !v.End.IsZero() || v.Subject != "Away" || v.Message != "Back soon" {
		t.Fatalf("round trip: %+v", v)
	}
	if err := a.SetVacation(ctx, provider.Vacation{Message: "refuse"}); err == nil || errors.Is(err, provider.ErrNeedsPermission) {
		t.Fatalf("refused: %v", err)
	}
	g := newVacFake(t)
	g.vacation, g.sieve = false, false
	b := newVacAdapter(t, g)
	if _, err := b.GetVacation(ctx); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("no capability: %v", err)
	}
	if src, list, _, err := b.ServerFilters(ctx); src != "none" || len(list) != 0 || err != nil {
		t.Fatalf("no sieve: %s %v %v", src, list, err)
	}
}

func TestJMAPServerFilters(t *testing.T) {
	f := newVacFake(t)
	a := newVacAdapter(t, f)
	src, list, _, err := a.ServerFilters(context.Background())
	if err != nil || src != "jmap" || len(list) != 2 {
		t.Fatalf("%s %v %v", src, list, err)
	}
	if list[0].Name != "main" || !list[0].Enabled || list[0].Summary != "1 rule; files into Junk" {
		t.Fatalf("active: %+v", list[0])
	}
	if list[1].Enabled || list[1].Summary != "keep;" {
		t.Fatalf("inactive: %+v", list[1])
	}
}
