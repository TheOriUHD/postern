package mail

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"postern/hub/internal/core"
	"postern/hub/internal/provider"
)

// Offline-first devices (DIRECT-MODE.md §11) on the Hub: client-generated
// ids, idempotent creates and deletes, credential upsync.

func TestClientIDsAndIdempotentCreates(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	cases := []struct {
		path, prefix string
		body         map[string]any
	}{
		{"/api/v1/tags", "tag", map[string]any{"name": "Offline"}},
		{"/api/v1/spaces", "spc", map[string]any{"name": "Work", "mailboxIds": []string{m.ID}}},
		{"/api/v1/identities", "idn", map[string]any{"mailboxId": m.ID, "email": "alias@example.com", "name": "Alias"}},
		{"/api/v1/splits", "spl", map[string]any{"name": "Team", "query": "from:team"}},
	}
	for _, c := range cases {
		id := c.prefix + "_01jclientgenerated00000000"
		body := map[string]any{"id": id}
		for k, v := range c.body {
			body[k] = v
		}
		resp, b := e.do("POST", c.path, userA, body)
		if resp.StatusCode != 200 || !strings.Contains(string(b), `"id":"`+id+`"`) {
			t.Fatalf("%s create: %d %s", c.path, resp.StatusCode, b)
		}
		// A replay of the same create returns the existing entity.
		body["name"] = "Changed"
		resp, b2 := e.do("POST", c.path, userA, body)
		if resp.StatusCode != 200 || string(b2) != string(b) {
			t.Fatalf("%s repeat: %d %s (first %s)", c.path, resp.StatusCode, b2, b)
		}
		if resp, _ := e.do("POST", c.path, userB, body); c.prefix != "spl" && resp.StatusCode != 409 && resp.StatusCode != 404 {
			t.Fatalf("%s: another user's id: %d", c.path, resp.StatusCode)
		}
		bad := map[string]any{"id": c.prefix + "_short"}
		for k, v := range c.body {
			bad[k] = v
		}
		if resp, _ := e.do("POST", c.path, userA, bad); resp.StatusCode != 400 {
			t.Fatalf("%s bad id: %d", c.path, resp.StatusCode)
		}
		for i := 0; i < 2; i++ { // deletes are idempotent
			if resp, b := e.do("DELETE", c.path+"/"+id, userA, nil); resp.StatusCode != 204 {
				t.Fatalf("%s delete #%d: %d %s", c.path, i, resp.StatusCode, b)
			}
		}
	}
	if resp, _ := e.do("DELETE", "/api/v1/mailboxes/mbx_01jmissing0000000000000000", userA, nil); resp.StatusCode != 204 {
		t.Fatalf("delete missing mailbox: %d", resp.StatusCode)
	}
}

func TestAddMailboxWithClientIDs(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	id, idn := "mbx_01jclientmailbox0000000000", "idn_01jclientidentity000000000"
	add := map[string]any{"id": id, "identityId": idn, "kind": "password", "email": "me@example.com", "password": "pw",
		"imap": map[string]any{"host": "imap.example.com", "port": 993, "security": "tls"},
		"smtp": map[string]any{"host": "smtp.example.com", "port": 587, "security": "starttls"}}
	for i := 0; i < 2; i++ { // the replay of a create is idempotent
		resp, b := e.do("POST", "/api/v1/mailboxes", userA, add)
		if resp.StatusCode != 200 || !strings.Contains(string(b), `"id":"`+id+`"`) {
			t.Fatalf("add #%d: %d %s", i, resp.StatusCode, b)
		}
	}
	var ids struct {
		Identities []struct{ ID, MailboxID string }
	}
	e.getJSON("/api/v1/identities", userA, &ids)
	if len(ids.Identities) != 1 || ids.Identities[0].ID != idn || ids.Identities[0].MailboxID != id {
		t.Fatalf("identities %+v", ids)
	}
}

func TestVaultCredentialsUpdate(t *testing.T) {
	imapA, ms := imapAccount("me@example.com"), imapAccount("me@outlook.com")
	ms.Kind = provider.KindMicrosoft
	e := newTestEnv(t, imapA, ms)
	rec := &recordingAuth{}
	e.d.Auth = rec
	m := e.addMailbox(userA, imapA)
	msm, err := e.s.createMailbox(e.ctx, userA, newMailbox{Kind: provider.KindMicrosoft, Email: "me@outlook.com",
		Creds: mailboxCreds{OAuth: &oauth2.Token{AccessToken: "at", RefreshToken: "rt-1"}}})
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string, body map[string]any, hdr ...string) int {
		t.Helper()
		resp, b := e.do("PUT", "/api/v1/vault/mailboxes/"+id, userA, body, hdr...)
		if resp.StatusCode >= 300 && resp.StatusCode != 403 && resp.StatusCode != 404 {
			t.Logf("PUT vault: %s", b)
		}
		return resp.StatusCode
	}
	desktop := []string{"X-Test-Client", core.ClientDesktop}
	if code := put(m.ID, map[string]any{"password": "new", "obtainedAt": "2026-11-08T10:00:00.000Z"}); code != 403 {
		t.Fatalf("web client: %d", code)
	}
	if code := put("mbx_nope", map[string]any{"password": "new", "obtainedAt": "2026-11-08T10:00:00.000Z"}, desktop...); code != 404 {
		t.Fatalf("missing mailbox: %d", code)
	}
	head := e.head()
	before, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if code := put(m.ID, map[string]any{"password": "pw-new", "obtainedAt": "2099-01-01T10:00:00.000Z"}, desktop...); code != 204 {
		t.Fatalf("update: %d", code)
	}
	creds, _ := e.s.loadCreds(e.ctx, userA, m.ID)
	after, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if creds.Password != "pw-new" || after.CredsVersion != before.CredsVersion+1 || after.Status != StatusConnecting {
		t.Fatalf("password update: %q v%d→%d %s", creds.Password, before.CredsVersion, after.CredsVersion, after.Status)
	}
	if countEntity(e.changesSince(userA, head), entMailbox, "upsert") == 0 {
		t.Fatal("no mailbox change for the devices")
	}
	if len(rec.events) == 0 || !strings.Contains(rec.events[len(rec.events)-1], "vault_update") {
		t.Fatalf("security events %v", rec.events)
	}
	// Older credentials don't replace newer ones.
	if code := put(m.ID, map[string]any{"password": "pw-old", "obtainedAt": "2098-01-01T10:00:00.000Z"}, desktop...); code != 204 {
		t.Fatalf("stale update: %d", code)
	}
	if creds, _ := e.s.loadCreds(e.ctx, userA, m.ID); creds.Password != "pw-new" {
		t.Fatalf("stale update applied: %q", creds.Password)
	}
	// A rotated refresh token is stored without rebuilding everything.
	v0, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, msm.ID)
	if code := put(msm.ID, map[string]any{"oauth": map[string]any{"refreshToken": "rt-2"}, "obtainedAt": "2099-01-01T10:00:00.000Z"}, desktop...); code != 204 {
		t.Fatalf("rotation: %d", code)
	}
	v1, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, msm.ID)
	c2, _ := e.s.loadCreds(e.ctx, userA, msm.ID)
	if c2.OAuth == nil || c2.OAuth.RefreshToken != "rt-2" || v1.CredsVersion != v0.CredsVersion {
		t.Fatalf("rotation stored %+v, creds version %d→%d", c2.OAuth, v0.CredsVersion, v1.CredsVersion)
	}
	r, b := e.do("GET", "/api/v1/vault/mailboxes", userA, nil, desktop...)
	var out struct {
		Mailboxes []VaultMailbox `json:"mailboxes"`
	}
	_ = json.Unmarshal(b, &out)
	got := map[string]string{}
	for _, vm := range out.Mailboxes {
		got[vm.Provider] = vm.Password
		if vm.OAuth != nil {
			got[vm.Provider] = vm.OAuth.RefreshToken
		}
	}
	if r.StatusCode != http.StatusOK || got["imap"] != "pw-new" || got["microsoft"] != "rt-2" {
		t.Fatalf("vault after updates: %v", got)
	}
}

func TestMessageSent(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	if e.s.MessageSent(e.ctx, userA, "<abc@example.com>") {
		t.Fatal("nothing sent yet")
	}
	_, _ = e.d.Store.W.Exec(`INSERT INTO mail_sent_log(user_id, message_id_header, created_at) VALUES (?, ?, ?)`, userA, "abc@example.com", "2026-01-01T00:00:00.000Z")
	if !e.s.MessageSent(e.ctx, userA, "<ABC@example.com>") || e.s.MessageSent(e.ctx, userB, "abc@example.com") {
		t.Fatal("sent log lookup")
	}
}
