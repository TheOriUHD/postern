package microsoft

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

func newSharedAdapter(t *testing.T, f *fakeGraph, graphUser string) *Adapter {
	t.Helper()
	a, err := newAdapter(provider.Config{
		Kind:       provider.KindMicrosoft,
		Email:      graphUser,
		GraphUser:  graphUser,
		Creds:      provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: f.token}), IMAPOAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "imap"})},
		HTTPClient: f.srv.Client(),
		Now:        func() time.Time { return testNow },
	}, f.base())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSharedMailboxUsesUserPath(t *testing.T) {
	f := newFakeGraph(t)
	f.handle("GET", "/users/sales@contoso.com/mailFolders/inbox", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{"id": "inbox"})
	})
	f.handle("GET", "/users/nope@contoso.com/mailFolders/inbox", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 403, graphErr("ErrorAccessDenied", "Access is denied."))
	})
	a := newSharedAdapter(t, f, "sales@contoso.com")
	if err := a.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if a.Caps().Watch {
		t.Fatal("a shared mailbox can't use the IMAP doorbell")
	}
	if err := a.Watch(context.Background(), func() {}); err != provider.ErrNotSupported {
		t.Fatalf("watch: %v", err)
	}
	if err := newSharedAdapter(t, f, "nope@contoso.com").Check(context.Background()); !provider.IsAuthError(err) {
		t.Fatalf("no access: %v", err)
	}
	// $batch items are rewritten too.
	f.handlePrefix("GET", "/users/sales@contoso.com/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{"internetMessageHeaders": []any{}})
	})
	m := &provider.Message{Ref: provider.MessageRef{RemoteID: "m1"}}
	if err := a.enrichHeaders(context.Background(), []*provider.Message{m}); err != nil {
		t.Fatal(err)
	}
	if got := f.find("GET", "/users/sales@contoso.com/messages/m1"); len(got) != 1 || !got[0].InBatch {
		t.Fatalf("batch path: %+v", f.requests())
	}
	if len(f.find("GET", "/me/")) != 0 {
		t.Fatal("a /me path was used for a shared mailbox")
	}
}

func TestSendDelegation(t *testing.T) {
	f := newFakeGraph(t)
	for _, p := range []string{"/me/sendMail", "/users/sales@contoso.com/sendMail", "/users/boss@contoso.com/sendMail"} {
		f.handle("POST", p, func(w http.ResponseWriter, r *http.Request, _ []byte) { w.WriteHeader(202) })
	}
	raw := []byte("From: x@contoso.com\r\nTo: a@b.c\r\nSubject: hi\r\n\r\nhello\r\n")
	send := func(a *Adapter, from, delegation string) {
		t.Helper()
		f.reset()
		if _, err := a.Send(context.Background(), provider.OutgoingMessage{From: provider.Address{Email: from}, Recipients: []string{"a@b.c"},
			Raw: raw, Delegation: delegation}); err != nil {
			t.Fatalf("send %s %s: %v", from, delegation, err)
		}
	}
	shared := newSharedAdapter(t, f, "sales@contoso.com")
	send(shared, "sales@contoso.com", "sendAs")
	if len(f.find("POST", "/users/sales@contoso.com/sendMail")) != 1 {
		t.Fatalf("send as: %+v", f.requests())
	}
	send(shared, "sales@contoso.com", "onBehalf")
	if len(f.find("POST", "/me/sendMail")) != 1 {
		t.Fatalf("on behalf: %+v", f.requests())
	}
	own := newTestAdapter(t, f, f.token)
	send(own, "you@contoso.com", "")
	if len(f.find("POST", "/me/sendMail")) != 1 {
		t.Fatalf("own: %+v", f.requests())
	}
	send(own, "boss@contoso.com", "sendAs")
	if len(f.find("POST", "/users/boss@contoso.com/sendMail")) != 1 {
		t.Fatalf("send as from own mailbox: %+v", f.requests())
	}
	// Not allowed to send as someone: the message fails, the sign-in is fine.
	f.handle("POST", "/users/ceo@contoso.com/sendMail", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 403, graphErr("ErrorAccessDenied", "Access is denied."))
	})
	_, err := own.Send(context.Background(), provider.OutgoingMessage{From: provider.Address{Email: "ceo@contoso.com"}, Raw: raw, Delegation: "sendAs"})
	var pe *provider.PermanentError
	if err == nil || provider.IsAuthError(err) || !errorsAs(err, &pe) {
		t.Fatalf("send as denied: %v", err)
	}
}

func errorsAs(err error, pe **provider.PermanentError) bool {
	for e := err; e != nil; {
		if p, ok := e.(*provider.PermanentError); ok {
			*pe = p
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

func TestOutlookReactions(t *testing.T) {
	f := newFakeGraph(t)
	f.handlePrefix("GET", "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if !strings.Contains(r.URL.RawQuery, "singleValueExtendedProperties") {
			t.Errorf("no $expand: %s", r.URL.RawQuery)
		}
		props := []any{}
		if strings.Contains(r.URL.Path, "m1") {
			props = []any{
				map[string]any{"id": "Integer {41f28f13-83f4-4114-a584-eedb5a6b0bff} Name ReactionsCount", "value": "3"},
				map[string]any{"id": "String {41f28f13-83f4-4114-a584-eedb5a6b0bff} Name OwnerReactionType", "value": "heart"},
			}
		}
		writeJSON(w, 200, map[string]any{"internetMessageHeaders": []any{map[string]any{"name": "X-Postern-Outlook-Reactions", "value": "99;like"}},
			"singleValueExtendedProperties": props})
	})
	a := newTestAdapter(t, f, f.token)
	m1 := &provider.Message{Ref: provider.MessageRef{RemoteID: "m1"}}
	m2 := &provider.Message{Ref: provider.MessageRef{RemoteID: "m2"}}
	if err := a.enrichHeaders(context.Background(), []*provider.Message{m1, m2}); err != nil {
		t.Fatal(err)
	}
	if c, own := ParseReactions(m1.Headers.Get(ReactionsHeader)); c != 3 || own != "heart" {
		t.Fatalf("m1 reactions %q", m1.Headers.Get(ReactionsHeader))
	}
	// A real header of that name is never taken from the message.
	if v := m2.Headers.Get(ReactionsHeader); v != "" {
		t.Fatalf("m2 reactions %q", v)
	}
}
