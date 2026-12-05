package mail

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

func TestFixMicrosoftAddress(t *testing.T) {
	ms := imapAccount("me@gmail.com")
	ms.Kind = provider.KindMicrosoft
	e := newTestEnv(t, ms)
	e.d.Config.Microsoft.ClientID = "ms-client"
	mux := http.NewServeMux()
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "0a1b2c3d4e5f6a7b", "mail": nil, "userPrincipalName": "me@gmail.com"})
	})
	mux.HandleFunc("/me/mailFolders/inbox/messages", func(w http.ResponseWriter, r *http.Request) {
		to := func(a string) map[string]any {
			return map[string]any{"toRecipients": []any{map[string]any{"emailAddress": map[string]any{"address": a}}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{to("me.real@outlook.com"), to("me.real@outlook.com"), to("x@gmx.de")}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.s.oauthEP.GraphMeURL = srv.URL + "/me"
	fo := newFakeOAuth(t, "")
	e.s.oauthEP.Microsoft = func(string) oauth2.Endpoint { return oauth2.Endpoint{TokenURL: fo.URL + "/token"} }

	m, err := e.s.createMailbox(e.ctx, userA, newMailbox{Kind: provider.KindMicrosoft, Email: "me@gmail.com",
		Creds: mailboxCreds{OAuth: &oauth2.Token{AccessToken: "at", RefreshToken: "rt", Expiry: time.Now().Add(time.Hour)}}})
	if err != nil {
		t.Fatal(err)
	}
	w := &worker{s: e.s, id: m.ID, userID: userA}
	e.s.fixMicrosoftAddress(e.ctx, w)
	got, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if got.Email != "me.real@outlook.com" || got.ProviderLabel != "Outlook" {
		t.Fatalf("mailbox email %q label %q", got.Email, got.ProviderLabel)
	}
	ids, err := scanIdentities(e.ctx, e.d.Store.R, `mailbox_id = ?`, m.ID)
	if err != nil || len(ids) == 0 {
		t.Fatalf("identities %v %v", ids, err)
	}
	for _, id := range ids {
		if id.Email != "me.real@outlook.com" {
			t.Fatalf("identity email %q", id.Email)
		}
	}
	// The Graph token is refreshed with the Graph scopes named (a refresh
	// without scope can return a token for the IMAP resource).
	if sc, _ := fo.lastScope.Load().(string); !strings.Contains(sc, "graph.microsoft.com/Mail.ReadWrite") || strings.Contains(sc, "IMAP") {
		t.Fatalf("refresh scope %q", sc)
	}
	// Runs once per worker.
	if _, err := e.d.Store.W.Exec(`UPDATE mail_mailboxes SET email = 'me@gmail.com' WHERE id = ?`, m.ID); err != nil {
		t.Fatal(err)
	}
	e.s.fixMicrosoftAddress(e.ctx, w)
	if got, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID); got.Email != "me@gmail.com" {
		t.Fatalf("second run changed %q", got.Email)
	}
}

func TestDoorbellWakeReadsInboxFirst(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct) // no activity source: full sync mode
	now := e.clock.now()
	acct.Deliver("INBOX", msg("a@x", "A", addr("A", "a@x.com"), now.Add(-time.Hour)))
	acct.Deliver("Archive", msg("b@x", "B", addr("B", "b@x.com"), now.Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.SyncMode == modeWatch || !m.BackfillDone {
		t.Fatalf("want full mode, backfill done: %s %v", m.SyncMode, m.BackfillDone)
	}
	w := e.s.getWorker(mbx.ID, userA)
	w.mu.Lock()
	w.inboxFirst = true
	w.mu.Unlock()
	if _, err := w.step(e.ctx); err != nil {
		t.Fatal(err)
	}
	if last := acct.SyncOpts[len(acct.SyncOpts)-1]; len(last.Folders) != 1 || last.Folders[0] != "INBOX" {
		t.Fatalf("wake-up step folders %v", last.Folders)
	}
	if _, err := w.step(e.ctx); err != nil {
		t.Fatal(err)
	}
	if last := acct.SyncOpts[len(acct.SyncOpts)-1]; last.Folders != nil {
		t.Fatalf("next step must read every folder: %v", last.Folders)
	}
}
