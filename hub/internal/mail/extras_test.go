package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// fakeMSToken is a Microsoft token endpoint that grants what it's asked for,
// except scopes listed in refuse (consent withdrawn).
type fakeMSToken struct {
	*httptest.Server
	mu     sync.Mutex
	scopes []string // scope of each request, in order
	refuse string
}

func newFakeMSToken(t *testing.T) *fakeMSToken {
	f := &fakeMSToken{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"mail": "me@contoso.com"})
			return
		case "/token":
		default:
			w.WriteHeader(404)
			return
		}
		sc := r.Form.Get("scope")
		f.mu.Lock()
		f.scopes = append(f.scopes, sc)
		refuse := f.refuse
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if refuse != "" && strings.Contains(sc, refuse) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"AADSTS65001: The user or administrator has not consented."}`))
			return
		}
		// Microsoft lists Graph scopes without the resource prefix.
		var granted []string
		for _, s := range strings.Fields(sc) {
			if strings.HasPrefix(s, graphScope) {
				granted = append(granted, strings.TrimPrefix(s, graphScope))
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ms-at", "refresh_token": "ms-rt", "expires_in": 3600,
			"token_type": "Bearer", "scope": strings.Join(granted, " ")})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeMSToken) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.scopes) == 0 {
		return ""
	}
	return f.scopes[len(f.scopes)-1]
}

func TestMicrosoftExtrasConsentAndRefresh(t *testing.T) {
	e := newTestEnv(t, imapAccount("me@contoso.com"))
	fo := newFakeMSToken(t)
	e.s.oauthEP.Microsoft = func(string) oauth2.Endpoint {
		return oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token"}
	}
	e.s.oauthEP.GraphMeURL = fo.URL + "/me"
	e.d.Config.Microsoft.ClientID = "ms-client"

	start := func(body map[string]any) url.Values {
		t.Helper()
		resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, body)
		var out struct{ AuthURL string }
		if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil {
			t.Fatalf("start: %d %s", resp.StatusCode, b)
		}
		u, _ := url.Parse(out.AuthURL)
		return u.Query()
	}
	finish := func(q url.Values) *mailboxRow {
		t.Helper()
		resp, _ := e.do("GET", microsoftCallbackPath+"?state="+url.QueryEscape(q.Get("state"))+"&code=good", userA, nil)
		loc := resp.Header.Get("Location")
		if !strings.Contains(loc, "mailboxAdded=") {
			t.Fatalf("callback: %s", loc)
		}
		_, id, _ := strings.Cut(loc, "mailboxAdded=")
		m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, id)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	// A plain sign-in asks for mail only, exactly as before.
	q := start(map[string]any{"provider": "microsoft"})
	if strings.Contains(q.Get("scope"), "Contacts") || strings.Contains(q.Get("scope"), "Files") {
		t.Fatalf("plain consent asks for extras: %s", q.Get("scope"))
	}
	m := finish(q)
	api := m.api()
	if api.Grants == nil || !slices.Equal(api.Grants.Available, []string{"contacts", "cloudFiles", "sharedMailboxes"}) || len(api.Grants.Granted) != 0 || api.Contacts != nil {
		t.Fatalf("extras %+v contacts %+v", api.Grants, api.Contacts)
	}
	if got := strings.Join(microsoftScopesFor(m.Grants), " "); got != strings.Join(microsoftScopes, " ") {
		t.Fatalf("refresh scopes %s", got)
	}

	// Unknown extras are refused.
	if resp, _ := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]any{"provider": "gmail", "grants": []string{"sharedMailboxes"}}); resp.StatusCode != 400 {
		t.Fatalf("gmail shared mailboxes: %d", resp.StatusCode)
	}

	// Asking for contacts: the consent and the redemption name Contacts.Read.
	q = start(map[string]any{"provider": "microsoft", "mailboxId": m.ID, "grants": []string{"contacts"}})
	if !strings.Contains(q.Get("scope"), graphScope+"Contacts.Read") || !strings.Contains(q.Get("scope"), "IMAP.AccessAsUser.All") {
		t.Fatalf("consent scope %s", q.Get("scope"))
	}
	m = finish(q)
	if !strings.Contains(fo.last(), graphScope+"Contacts.Read") {
		t.Fatalf("redemption scope %s", fo.last())
	}
	if g := m.Grants; !slices.Equal(g, []string{"contacts"}) {
		t.Fatalf("granted %v (scopes %q)", g, m.Grants)
	}
	if api := m.api(); api.Contacts == nil {
		t.Fatal("contacts state missing")
	}

	// Signing in again without extras keeps contacts.
	q = start(map[string]any{"provider": "microsoft", "mailboxId": m.ID})
	if !strings.Contains(q.Get("scope"), "Contacts.Read") {
		t.Fatalf("re-auth drops contacts: %s", q.Get("scope"))
	}

	// Refreshes name the granted extra (Graph tokens carry only what's named).
	creds, _ := e.s.loadCreds(e.ctx, userA, m.ID)
	creds.OAuth.Expiry = time.Now().Add(-time.Hour)
	ts, err := e.s.tokenSource(e.ctx, m, creds.OAuth)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Token(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fo.last(), "Contacts.Read") {
		t.Fatalf("refresh scope %s", fo.last())
	}

	// An admin withdraws Contacts.Read: mail keeps working, contacts is no longer granted.
	fo.mu.Lock()
	fo.refuse = "Contacts.Read"
	fo.mu.Unlock()
	ts, _ = e.s.tokenSource(e.ctx, m, creds.OAuth)
	if tok, err := ts.Token(); err != nil || tok.AccessToken != "ms-at" {
		t.Fatalf("fallback refresh: %v", err)
	}
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if len(m.Grants) != 0 {
		t.Fatalf("still granted after withdrawal: %v", m.Grants)
	}
}

func TestGoogleExtrasConsent(t *testing.T) {
	e := newTestEnv(t)
	fo := newFakeOAuth(t, "user@gmail.com")
	e.s.oauthEP.Google = oauth2.Endpoint{AuthURL: fo.URL + "/auth", TokenURL: fo.URL + "/token"}
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "cid", "csecret"
	resp, b := e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]any{"provider": "gmail", "grants": []string{"contacts", "cloudFiles"}})
	var out struct{ AuthURL string }
	if resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil {
		t.Fatalf("start: %d %s", resp.StatusCode, b)
	}
	u, _ := url.Parse(out.AuthURL)
	sc := u.Query().Get("scope")
	for _, want := range []string{"https://mail.google.com/", "contacts.readonly", "contacts.other.readonly", "drive.file"} {
		if !strings.Contains(sc, want) {
			t.Fatalf("scope %q lacks %s", sc, want)
		}
	}
	resp, b = e.do("POST", "/api/v1/mailboxes/oauth/start", userA, map[string]any{"provider": "gmail"})
	_ = json.Unmarshal(b, &out)
	if strings.Contains(out.AuthURL, "contacts") || strings.Contains(out.AuthURL, "drive") {
		t.Fatalf("plain Google consent asks for extras: %s", out.AuthURL)
	}
	// Granted per scope: unticking one of the two contacts scopes means no contacts.
	if g := grantsOfScopes(provider.KindGmail, strings.Fields("https://mail.google.com/ https://www.googleapis.com/auth/contacts.readonly https://www.googleapis.com/auth/drive.file")); !slices.Equal(g, []string{"cloudFiles"}) {
		t.Fatalf("granted %v", g)
	}
}

// addOAuthMailbox stores a Google/Microsoft mailbox with a valid token and scopes.
func (e *testEnv) addOAuthMailbox(userID string, kind provider.Kind, email, scopes string) *mailboxRow {
	e.t.Helper()
	tok := &oauth2.Token{AccessToken: "at-1", RefreshToken: "rt-1", TokenType: "Bearer", Expiry: time.Now().Add(time.Hour)}
	m, err := e.s.createMailbox(e.ctx, userID, newMailbox{Kind: kind, Email: email, Creds: mailboxCreds{OAuth: tok},
		Caps: defaultCaps(kind)})
	if err != nil {
		e.t.Fatal(err)
	}
	if g := grantsOfScopes(kind, expandScopes(scopes)); len(g) > 0 {
		if err := e.s.setMailboxGrants(e.ctx, m, g); err != nil {
			e.t.Fatal(err)
		}
	}
	e.s.stopWorker(m.ID) // no adapter for these kinds in the fake registry
	return m
}

func TestGoogleContactsSyncAndPersonCard(t *testing.T) {
	e := newTestEnv(t)
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "cid", "csecret"
	var mu sync.Mutex
	full := 0
	people := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at-1" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/people/me/connections":
			if r.URL.Query().Get("syncToken") == "" {
				full++
				_ = json.NewEncoder(w).Encode(map[string]any{"nextSyncToken": "c1", "connections": []any{
					map[string]any{"resourceName": "people/c1", "names": []any{map[string]any{"displayName": "Ana Lima"}},
						"emailAddresses": []any{map[string]any{"value": "Ana@Example.com"}, map[string]any{"value": "ana@work.example"}},
						"phoneNumbers":   []any{map[string]any{"value": "+49 30 1234", "type": "mobile"}},
						"organizations":  []any{map[string]any{"name": "Acme", "title": "CTO"}},
						"birthdays":      []any{map[string]any{"date": map[string]any{"month": 4, "day": 2}}}},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"nextSyncToken": "c2", "connections": []any{
				map[string]any{"resourceName": "people/c1", "metadata": map[string]any{"deleted": true}},
			}})
		case "/v1/otherContacts":
			_ = json.NewEncoder(w).Encode(map[string]any{"nextSyncToken": "o1", "otherContacts": []any{
				map[string]any{"resourceName": "otherContacts/o1", "emailAddresses": []any{map[string]any{"value": "bo@example.org"}}},
			}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(people.Close)
	e.s.oauthEP.PeopleBase = people.URL

	all := "https://mail.google.com/ " + strings.Join(grantScopes[provider.KindGmail][provider.GrantContacts], " ")
	m := e.addOAuthMailbox(userA, provider.KindGmail, "me@gmail.com", all)

	// Someone known only from mail, who writes now and then (ranks below address-book people).
	if err := e.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		for i := 0; i < 10; i++ {
			if _, _, err := e.s.bumpContactReceived(e.ctx, tx, userA, mailapi.Address{Name: "Anaconda News", Email: "ana-news@example.net"}, store_fmt(time.Now())); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	e.s.syncContacts(e.ctx, m)
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if m.api().Contacts == nil || m.ContactsCount != 2 || m.ContactsError != "" || m.ContactsSyncedAt == "" {
		t.Fatalf("contacts state %+v", m.api().Contacts)
	}

	var list struct{ Contacts []Contact }
	e.getJSON("/api/v1/contacts?q=ana", userA, &list)
	if len(list.Contacts) < 2 || list.Contacts[0].Name != "Ana Lima" {
		t.Fatalf("autocomplete %+v", list.Contacts)
	}
	c := list.Contacts[0]
	if !slices.Contains(c.Emails, "ana@example.com") || !slices.Contains(c.Emails, "ana@work.example") ||
		!slices.Equal(c.Sources, []string{"google"}) || len(c.Phones) != 1 || c.Phones[0].Label != "mobile" ||
		c.Company != "Acme" || c.JobTitle != "CTO" || c.Birthday != "--04-02" || c.WebURL != "https://contacts.google.com/person/c1" {
		t.Fatalf("contact %+v", c)
	}

	var card PersonCard
	if code := e.getJSON("/api/v1/contacts/lookup?email=ana%40work.example", userA, &card); code != 200 || card.Contact == nil ||
		card.Contact.ID != c.ID || card.RecentFiles == nil || card.RecentThreads == nil {
		t.Fatalf("lookup %d %+v", code, card)
	}
	if code := e.getJSON("/api/v1/contacts/lookup?email=nobody%40example.com", userA, nil); code != 404 {
		t.Fatalf("unknown lookup %d", code)
	}
	if resp, _ := e.do("POST", "/api/v1/mailboxes/"+m.ID+"/contacts/sync", userA, nil); resp.StatusCode != 204 {
		t.Fatalf("sync now %d", resp.StatusCode)
	}

	// Incremental: the deletion arrives with the sync token.
	e.s.syncContacts(e.ctx, m)
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if m.ContactsCount != 1 || full != 1 {
		t.Fatalf("after delete: count %d, full syncs %d", m.ContactsCount, full)
	}
	list.Contacts = nil
	e.getJSON("/api/v1/contacts?q=ana%40work", userA, &list)
	if len(list.Contacts) != 1 || len(list.Contacts[0].Sources) != 0 || len(list.Contacts[0].Phones) != 0 {
		t.Fatalf("deleted card still shows: %+v", list.Contacts)
	}

	// Without the grant: 403 for sync now, nothing read.
	plain := e.addOAuthMailbox(userA, provider.KindGmail, "other@gmail.com", "https://mail.google.com/")
	if resp, _ := e.do("POST", "/api/v1/mailboxes/"+plain.ID+"/contacts/sync", userA, nil); resp.StatusCode != 403 {
		t.Fatalf("sync without grant %d", resp.StatusCode)
	}
}

func TestOutlookReactionEntries(t *testing.T) {
	r := outlookReactions(3, "heart")
	if len(r) != 2 || r[0].Emoji != "❤️" || !r[0].Mine || r[0].Count != 1 || r[1].Emoji != "👍" || r[1].Count != 2 || r[1].From == nil {
		t.Fatalf("reactions %+v", r)
	}
	r = outlookReactions(2, "like")
	if len(r) != 1 || r[0].Count != 2 || !r[0].Mine {
		t.Fatalf("like %+v", r)
	}
	if r = outlookReactions(0, ""); len(r) != 0 {
		t.Fatalf("none %+v", r)
	}
}

func TestSharedMailboxes(t *testing.T) {
	shared := imapAccount("sales@contoso.com")
	shared.Kind = provider.KindMicrosoft
	denied := imapAccount("ceo@contoso.com")
	denied.Kind = provider.KindMicrosoft
	denied.CheckErr = &provider.AuthError{Err: errTest("http 403 ErrorAccessDenied")}
	e := newTestEnv(t, shared, denied)
	e.d.Config.Microsoft.ClientID = "ms-client"
	plain := e.addOAuthMailbox(userA, provider.KindMicrosoft, "me@contoso.com", "Mail.ReadWrite Mail.Send")
	add := func(parent, email string) (*http.Response, []byte) {
		return e.do("POST", "/api/v1/mailboxes/"+parent+"/shared", userA, map[string]string{"email": email, "displayName": "Sales"})
	}
	if resp, b := add(plain.ID, "sales@contoso.com"); resp.StatusCode != 403 || !strings.Contains(string(b), "Allow shared mailboxes for me@contoso.com first.") {
		t.Fatalf("without the grant: %d %s", resp.StatusCode, b)
	}
	parent := e.addOAuthMailbox(userA, provider.KindMicrosoft, "boss@contoso.com", "Mail.ReadWrite Mail.Send Mail.ReadWrite.Shared Mail.Send.Shared")
	if resp, b := add(parent.ID, "ceo@contoso.com"); resp.StatusCode != 403 || !strings.Contains(string(b), "You don't have access to ceo@contoso.com.") {
		t.Fatalf("denied: %d %s", resp.StatusCode, b)
	}
	if resp, _ := add(parent.ID, "boss@contoso.com"); resp.StatusCode != 400 {
		t.Fatalf("own address: %d", resp.StatusCode)
	}
	resp, b := add(parent.ID, "Sales@Contoso.com")
	var mb Mailbox
	if resp.StatusCode != 200 || json.Unmarshal(b, &mb) != nil || mb.SharedVia != parent.ID || mb.Email != "sales@contoso.com" {
		t.Fatalf("add: %d %s", resp.StatusCode, b)
	}
	if mb.Grants == nil || len(mb.Grants.Available) != 0 {
		t.Fatalf("a shared mailbox offers no extras: %+v", mb.Grants)
	}
	if resp, _ := add(parent.ID, "sales@contoso.com"); resp.StatusCode != 409 {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}
	// Its default identity sends as the shared address.
	idents, err := scanIdentities(e.ctx, e.d.Store.R, `user_id = ? AND mailbox_id = ?`, userA, mb.ID)
	if err != nil || len(idents) != 1 || idents[0].Delegation != delegationSendAs {
		t.Fatalf("identities %+v %v", idents, err)
	}
	// Delegation is Microsoft only and validated.
	if resp, _ := e.do("PATCH", "/api/v1/identities/"+idents[0].ID, userA, map[string]string{"delegation": "boss"}); resp.StatusCode != 400 {
		t.Fatalf("bad delegation: %d", resp.StatusCode)
	}
	if resp, b := e.do("PATCH", "/api/v1/identities/"+idents[0].ID, userA, map[string]string{"delegation": "onBehalf"}); resp.StatusCode != 200 || !strings.Contains(string(b), `"delegation":"onBehalf"`) {
		t.Fatalf("on behalf: %d %s", resp.StatusCode, b)
	}
	// The vault hands engines the parent's sign-in, pointed at the shared mailbox.
	child, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mb.ID)
	if got := e.s.sharedAliasesFor(child); len(got) != 1 || got[0].Email != "sales@contoso.com" {
		t.Fatalf("aliases %+v", got)
	}
	// Deleting the parent removes the shared mailbox too.
	if resp, b := e.do("DELETE", "/api/v1/mailboxes/"+parent.ID, userA, nil); resp.StatusCode/100 != 2 {
		t.Fatalf("delete: %d %s", resp.StatusCode, b)
	}
	if _, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mb.ID); err == nil {
		t.Fatal("shared mailbox outlived its parent")
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

func (s *Service) sharedAliasesFor(m *mailboxRow) []DiscoveredAlias {
	out, _, _ := s.discoverAliases(context.Background(), m)
	return out
}

func TestAliasDiscovery(t *testing.T) {
	e := newTestEnv(t, imapAccount("me@example.com"))
	graph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me" || r.Header.Get("Authorization") != "Bearer ms-at" {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"mail": "Me@Contoso.com", "userPrincipalName": "me@contoso.onmicrosoft.com",
			"proxyAddresses": []string{"SMTP:me@contoso.com", "smtp:sales-alias@contoso.com", "X500:/o=Exchange", "smtp:me@contoso.com"}})
	}))
	t.Cleanup(graph.Close)
	e.s.oauthEP.GraphBase = graph.URL
	fo := newFakeMSToken(t) // Microsoft tokens are always refreshed (oauth.go)
	e.s.oauthEP.Microsoft = func(string) oauth2.Endpoint { return oauth2.Endpoint{TokenURL: fo.URL + "/token"} }
	e.d.Config.Microsoft.ClientID = "ms-client"
	ms := e.addOAuthMailbox(userA, provider.KindMicrosoft, "me@contoso.com", "Mail.ReadWrite")
	var out struct {
		Aliases   []DiscoveredAlias
		Supported bool
	}
	if resp, b := e.do("GET", "/api/v1/mailboxes/"+ms.ID+"/aliases", userA, nil); resp.StatusCode != 200 || json.Unmarshal(b, &out) != nil || !out.Supported {
		t.Fatalf("graph aliases %d %s", resp.StatusCode, b)
	}
	var emails []string
	for _, a := range out.Aliases {
		emails = append(emails, a.Email)
	}
	if !slices.Contains(emails, "me@contoso.com") || !slices.Contains(emails, "sales-alias@contoso.com") || slices.Contains(emails, "/o=exchange") {
		t.Fatalf("aliases %v", emails)
	}
	for _, a := range out.Aliases {
		if a.Email == "me@contoso.com" && (!a.Primary || !a.HasIdentity) {
			t.Fatalf("primary %+v", a)
		}
	}
	imap := e.addMailbox(userA, imapAccount("me@example.com"))
	out.Aliases, out.Supported = nil, true
	if code := e.getJSON("/api/v1/mailboxes/"+imap.ID+"/aliases", userA, &out); code != 200 || out.Supported || len(out.Aliases) != 0 {
		t.Fatalf("imap aliases %d %+v", code, out)
	}
}

func TestCloudLinkGoogleDrive(t *testing.T) {
	e := newTestEnv(t)
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "cid", "csecret"
	var mu sync.Mutex
	var got []byte
	shared := false
	var drive *httptest.Server
	drive = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at-1" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
			w.Header().Set("Location", drive.URL+"/upload/session/1")
			w.WriteHeader(200)
		case r.Method == "PUT" && r.URL.Path == "/upload/session/1":
			b, _ := io.ReadAll(r.Body)
			got = append(got, b...)
			if cr := r.Header.Get("Content-Range"); strings.HasSuffix(cr, "/*") {
				w.Header().Set("Range", "bytes=0-"+itoa(len(got)-1))
				w.WriteHeader(308)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "f1", "webViewLink": "https://drive.google.com/file/d/f1/view"})
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files/f1/permissions":
			shared = true
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "anyone"})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(drive.Close)
	e.s.oauthEP.DriveUploadBase, e.s.oauthEP.DriveBase = drive.URL, drive.URL

	plain := e.addOAuthMailbox(userA, provider.KindGmail, "me@gmail.com", "https://mail.google.com/")
	granted := e.addOAuthMailbox(userA, provider.KindGmail, "two@gmail.com", "https://mail.google.com/ https://www.googleapis.com/auth/drive.file")
	post := func(fields ...string) (*http.Response, []byte) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for i := 0; i+1 < len(fields); i += 2 {
			if fields[i] == "file" {
				fw, _ := mw.CreateFormFile("file", "big video.mov")
				_, _ = fw.Write([]byte(fields[i+1]))
			} else {
				_ = mw.WriteField(fields[i], fields[i+1])
			}
		}
		_ = mw.Close()
		req, _ := http.NewRequest("POST", e.http.URL+"/api/v1/cloud-links", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-Test-User", userA)
		req.Header.Set("X-MC-Client", "web")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	if resp, b := post("mailboxId", plain.ID, "file", "data"); resp.StatusCode != 403 {
		t.Fatalf("without the grant: %d %s", resp.StatusCode, b)
	}
	if resp, b := post("file", "data", "mailboxId", granted.ID); resp.StatusCode != 400 {
		t.Fatalf("file before mailboxId: %d %s", resp.StatusCode, b)
	}
	body := strings.Repeat("postern ", 1000)
	resp, b := post("mailboxId", granted.ID, "file", body)
	var link CloudLink
	if resp.StatusCode != 200 || json.Unmarshal(b, &link) != nil {
		t.Fatalf("upload: %d %s", resp.StatusCode, b)
	}
	if link.URL != "https://drive.google.com/file/d/f1/view" || link.Provider != "googledrive" || link.Filename != "big video.mov" ||
		link.Size != int64(len(body)) || link.Scope != "anyone" || string(got) != body || !shared {
		t.Fatalf("link %+v (uploaded %d bytes, shared %v)", link, len(got), shared)
	}
}

func TestSizedReaderSpoolsEncrypted(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), (cloudLinkSpoolChunk/16)+100)
	r, n, cleanup, err := sizedReader(bytes.NewReader(data), -1)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if n != int64(len(data)) {
		t.Fatalf("size %d", n)
	}
	out, _ := io.ReadAll(r)
	if !bytes.Equal(out, data) {
		t.Fatal("spooled data differs")
	}
	small, n, _, _ := sizedReader(strings.NewReader("hi"), -1)
	if b, _ := io.ReadAll(small); n != 2 || string(b) != "hi" {
		t.Fatalf("small %d %q", n, b)
	}
}

func TestOutlookReactionsThroughSync(t *testing.T) {
	acct := imapAccount("me@contoso.com")
	acct.Kind = provider.KindMicrosoft
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	now := time.Now().Add(-time.Hour)
	acct.Deliver("INBOX", msg("r1@x", "Lunch?", addr("Ana", "ana@example.com"), now, func(pm *provider.Message) {
		pm.Headers = map[string][]string{microsoft.ReactionsHeader: {"3;heart"}}
	}))
	e.sync(m.ID)
	row := e.msgByHeader(userA, "r1@x")
	d := e.detail(userA, row.ThreadID)
	if len(d.Messages) != 1 || len(d.Messages[0].Reactions) != 2 || d.Messages[0].Reactions[0].Emoji != "❤️" || !d.Messages[0].Reactions[0].Mine {
		t.Fatalf("reactions %+v", d.Messages)
	}
	// The owner takes the reaction back (the message comes again, with headers): the row goes.
	mrow, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, m.ID)
	if err := e.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		changed, err := e.s.storeOutlookReactions(tx, &mbxEnv{mbx: mrow}, &provider.Message{Headers: map[string][]string{}}, row)
		if err == nil && !changed {
			t.Error("removal not seen as a change")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if d = e.detail(userA, row.ThreadID); len(d.Messages[0].Reactions) != 0 {
		t.Fatalf("reactions after removal %+v", d.Messages[0].Reactions)
	}
}

// expandScopes: the test's space-separated scope list; Graph names without a
// resource get it.
func expandScopes(in string) []string {
	var out []string
	for _, sc := range strings.Fields(in) {
		if !strings.Contains(sc, "/") && !strings.HasPrefix(sc, "offline") {
			sc = graphScope + sc
		}
		out = append(out, sc)
	}
	return out
}
