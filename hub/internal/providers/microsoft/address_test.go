package microsoft

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/oauth2"
)

func TestMailboxAddress(t *testing.T) {
	for _, tc := range []struct {
		name string
		me   map[string]any
		sent []string // From addresses in Sent Items, newest first; nil = folder missing
		to   []string // recipients of inbox mail, newest first
		want string
	}{
		{"work account uses mail", map[string]any{"id": "6f1c2a9e-3b4d-4c5e-9f00-112233445566", "mail": "Alex@Example.org", "userPrincipalName": "alex@tenant.onmicrosoft.com"},
			[]string{"shared@example.org"}, nil, "alex@example.org"},
		{"work account without mail uses UPN", map[string]any{"id": "6f1c2a9e-3b4d-4c5e-9f00-112233445566", "userPrincipalName": "a@b.de"}, nil, nil, "a@b.de"},
		{"personal account uses sent address", map[string]any{"id": "0a1b2c3d4e5f6a7b", "mail": "me@gmail.com", "userPrincipalName": "me@gmail.com"},
			[]string{"Me.Outlook@outlook.com"}, nil, "me.outlook@outlook.com"},
		{"personal account: inbox recipient beats generated sent alias", map[string]any{"id": "0a1b2c3d4e5f6a7b", "userPrincipalName": "me@gmail.com"},
			[]string{"outlook_ef959a049f700fbf@outlook.com", "alex.b@outlook.com"},
			[]string{"Alex.B@outlook.com", "friend@gmx.de", "alex.b@outlook.com", "other@hotmail.com"}, "alex.b@outlook.com"},
		{"personal account: real sent address over generated alias", map[string]any{"id": "0a1b2c3d4e5f6a7b", "userPrincipalName": "me@gmail.com"},
			[]string{"outlook_ef959a049f700fbf@outlook.com", "alex.b@outlook.com"}, []string{"x@gmx.de"}, "alex.b@outlook.com"},
		{"personal account: only the generated alias is worse than the sign-in", map[string]any{"id": "0a1b2c3d4e5f6a7b", "userPrincipalName": "me@gmail.com"},
			[]string{"outlook_ef959a049f700fbf@outlook.com"}, nil, "me@gmail.com"},
		{"personal account that never sent", map[string]any{"id": "0a1b2c3d4e5f6a7b", "userPrincipalName": "me@gmail.com"}, []string{}, nil, "me@gmail.com"},
		{"personal account, sent folder unreadable", map[string]any{"id": "0a1b2c3d4e5f6a7b", "userPrincipalName": "me@outlook.com"}, nil, nil, "me@outlook.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer at" {
					w.WriteHeader(401)
					return
				}
				_ = json.NewEncoder(w).Encode(tc.me)
			})
			mux.HandleFunc("/me/mailFolders/sentitems/messages", func(w http.ResponseWriter, r *http.Request) {
				if tc.sent == nil {
					w.WriteHeader(404)
					return
				}
				if r.URL.Query().Get("$orderby") != "sentDateTime desc" {
					t.Errorf("query %v", r.URL.Query())
				}
				var v []any
				for _, a := range tc.sent {
					v = append(v, map[string]any{"from": map[string]any{"emailAddress": map[string]any{"address": a}}})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"value": v})
			})
			mux.HandleFunc("/me/mailFolders/inbox/messages", func(w http.ResponseWriter, r *http.Request) {
				var v []any
				for _, a := range tc.to {
					v = append(v, map[string]any{"toRecipients": []any{map[string]any{"emailAddress": map[string]any{"address": a}}}})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"value": v})
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			got, err := MailboxAddress(context.Background(), srv.Client(), &oauth2.Token{AccessToken: "at", TokenType: "Bearer"}, srv.URL+"/me")
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
