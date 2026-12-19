package mail

import (
	"encoding/json"
	"testing"

	"postern/hub/internal/mail/mailapi"
)

// Default compose font per identity (COMPOSE-HTML.md §5): stored, listed,
// patched; unknown keys and sizes are refused with 400.
func TestIdentityComposeFont(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailboxHTTP(map[string]any{"kind": "password", "email": "me@example.com", "password": "pw",
		"imap": map[string]any{"host": "imap.example.com", "port": 993, "security": "tls"},
		"smtp": map[string]any{"host": "smtp.example.com", "port": 587, "security": "starttls"}})

	resp, b := e.do("POST", "/api/v1/identities", userA, map[string]any{"mailboxId": mbx.ID, "email": "alias@example.com",
		"composeFont": "serif", "composeFontSize": 18})
	var ident mailapi.Identity
	if resp.StatusCode != 200 || json.Unmarshal(b, &ident) != nil || ident.ComposeFont != "serif" || ident.ComposeFontSize != 18 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	for _, bad := range []map[string]any{
		{"mailboxId": mbx.ID, "email": "b@example.com", "composeFont": "comic"},
		{"mailboxId": mbx.ID, "email": "b@example.com", "composeFontSize": 14},
	} {
		if resp, b := e.do("POST", "/api/v1/identities", userA, bad); resp.StatusCode != 400 {
			t.Fatalf("create with %v: %d %s", bad, resp.StatusCode, b)
		}
	}
	for _, bad := range []map[string]any{{"composeFont": "Serif"}, {"composeFontSize": 13}, {"composeFontSize": -1}} {
		if resp, b := e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, bad); resp.StatusCode != 400 {
			t.Fatalf("patch %v: %d %s", bad, resp.StatusCode, b)
		}
	}
	// A patch that leaves the font out keeps it.
	resp, b = e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{"name": "Alias"})
	if resp.StatusCode != 200 || json.Unmarshal(b, &ident) != nil || ident.ComposeFont != "serif" || ident.ComposeFontSize != 18 {
		t.Fatalf("patch name: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{"composeFont": "mono", "composeFontSize": 0})
	if resp.StatusCode != 200 {
		t.Fatalf("patch font: %d %s", resp.StatusCode, b)
	}
	var list struct{ Identities []mailapi.Identity }
	e.getJSON("/api/v1/identities", userA, &list)
	found := false
	for _, i := range list.Identities {
		if i.ID == ident.ID {
			found = true
			if i.ComposeFont != "mono" || i.ComposeFontSize != 0 {
				t.Fatalf("listed: %+v", i)
			}
		} else if i.ComposeFont != "" || i.ComposeFontSize != 0 {
			t.Fatalf("default identity got a font: %+v", i)
		}
	}
	if !found {
		t.Fatal("identity not listed")
	}
}
