package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

var pngPixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

func richRaw() []byte {
	png := base64.StdEncoding.EncodeToString(pngPixel)
	return []byte("From: Newsletter <news@shop.example>\r\n" +
		"To: me@example.com\r\n" +
		"Subject: Big sale\r\n" +
		"Message-ID: <rich1@shop.example>\r\n" +
		"Date: Sun, 08 Nov 2026 09:00:00 +0000\r\n" +
		"Delivered-To: me@example.com\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"MIX\"\r\n\r\n" +
		"--MIX\r\n" +
		"Content-Type: multipart/related; boundary=\"REL\"\r\n\r\n" +
		"--REL\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><body><h1>Sale!</h1><p onclick=\"evil()\">Hello <b>friend</b></p>" +
		"<img src=\"https://cdn.shop.example/banner.png\" width=\"600\">" +
		"<img src=\"https://track.shop.example/open.gif\" width=\"1\" height=\"1\">" +
		"<img src=\"cid:logo@shop\">" +
		"<a href=\"https://paypa1-login.example/x\">https://www.paypal.com/login</a>" +
		"<script>alert(1)</script></body></html>\r\n" +
		"--REL\r\n" +
		"Content-Type: image/png\r\n" +
		"Content-ID: <logo@shop>\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n" +
		"--REL--\r\n" +
		"--MIX\r\n" +
		"Content-Type: application/pdf; name=\"invoice.pdf\"\r\n" +
		"Content-Disposition: attachment; filename=\"invoice.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 fake")) + "\r\n" +
		"--MIX\r\n" +
		"Content-Type: text/calendar; method=REQUEST; charset=utf-8\r\n\r\n" +
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:ev-1\r\nSUMMARY:Planning\r\n" +
		"DTSTART:20261110T100000Z\r\nDTEND:20261110T110000Z\r\nORGANIZER;CN=Shop:mailto:news@shop.example\r\n" +
		"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:me@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n" +
		"--MIX--\r\n")
}

func TestBodiesAttachmentsAndSanitizing(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	acct.Deliver("INBOX", msg("rich1@shop.example", "Big sale", addr("Newsletter", "news@shop.example"), e.clock.now(), func(m *provider.Message) {
		m.Raw = richRaw()
		m.Snippet = ""
		m.HasAttachments = true
	}))
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "rich1@shop.example")
	if m.BodyState != "available" || !m.HasInvite || !m.HasLink || m.Snippet == "" {
		t.Fatalf("message after body store: state=%s invite=%v link=%v snippet=%q", m.BodyState, m.HasInvite, m.HasLink, m.Snippet)
	}
	var msgAPI mailapi.Message
	if code := e.getJSON("/api/v1/messages/"+m.ID, userA, &msgAPI); code != 200 {
		t.Fatalf("GET message %d", code)
	}
	// The picture, the PDF and the invitation (listed so a forward carries it).
	if len(msgAPI.Attachments) != 3 || msgAPI.Attachments[2].Filename != "invite.ics" || msgAPI.Invite == nil || msgAPI.Invite.Summary != "Planning" || msgAPI.Invite.MyStatus != "needs-action" {
		t.Fatalf("message API: %s", jsonOf(msgAPI))
	}
	hasLinkWarn := false
	for _, w := range msgAPI.Warnings {
		if w.Kind == "link_mismatch" {
			hasLinkWarn = true
		}
	}
	if !hasLinkWarn {
		t.Fatalf("warnings: %+v", msgAPI.Warnings)
	}

	// Default ("known"): unknown sender → remote content blocked.
	var body MessageBody
	if code := e.getJSON("/api/v1/messages/"+m.ID+"/body", userA, &body); code != 200 {
		t.Fatalf("body %d", code)
	}
	if body.RemoteContent != "blocked" || strings.Contains(body.HTML, "cdn.shop.example") || strings.Contains(body.HTML, "<script") ||
		strings.Contains(body.HTML, "onclick") || body.TrackersBlocked != 1 {
		t.Fatalf("blocked body: %+v", body)
	}
	if !strings.Contains(body.HTML, "/api/v1/attachments/att_") {
		t.Fatalf("cid not rewritten: %s", body.HTML)
	}
	// remote=load → proxied images with a valid signature.
	if code := e.getJSON("/api/v1/messages/"+m.ID+"/body?remote=load", userA, &body); code != 200 {
		t.Fatal(code)
	}
	if body.RemoteContent != "loaded" || !strings.Contains(body.HTML, "/api/v1/proxy/image?url=") {
		t.Fatalf("loaded body: %+v", body)
	}
	i := strings.Index(body.HTML, "/api/v1/proxy/image?")
	j := strings.Index(body.HTML[i:], "\"")
	pu, _ := url.Parse(strings.ReplaceAll(body.HTML[i:i+j], "&amp;", "&"))
	if u, ok := e.s.signer.CheckUser(pu.Query(), e.clock.now()); !ok || u != userA {
		t.Fatalf("bad proxy signature in %s", pu)
	}
	// User-bound proxy URLs work without a session (native WebViews).
	if resp, _ := e.do("GET", pu.String(), "", nil); resp.StatusCode == 401 || resp.StatusCode == 403 {
		t.Fatalf("signed proxy URL rejected anonymously: %d", resp.StatusCode)
	}
	// Signed cid URLs work without a session; tampering or expiry is refused.
	ci := strings.Index(body.HTML, "/api/v1/attachments/att_")
	cj := strings.Index(body.HTML[ci:], "\"")
	cidURL := strings.ReplaceAll(body.HTML[ci:ci+cj], "&amp;", "&")
	if resp, b := e.do("GET", cidURL, "", nil); resp.StatusCode != 200 || string(b) != string(pngPixel) {
		t.Fatalf("signed attachment URL: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", strings.Replace(cidURL, "sig=", "sig=x", 1), "", nil); resp.StatusCode != 403 {
		t.Fatalf("tampered attachment URL: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", strings.SplitN(cidURL, "?", 2)[0], "", nil); resp.StatusCode != 401 {
		t.Fatalf("unsigned attachment URL without session: %d", resp.StatusCode)
	}
	e.clock.advance(8 * 24 * time.Hour)
	if resp, _ := e.do("GET", cidURL, "", nil); resp.StatusCode != 403 {
		t.Fatalf("expired attachment URL: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", pu.String(), "", nil); resp.StatusCode != 403 {
		t.Fatalf("expired proxy URL: %d", resp.StatusCode)
	}
	e.clock.advance(-8 * 24 * time.Hour)
	// Sender allowed → loaded by default.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "ai", Type: "sender.allowImages", Email: "news@shop.example", Allow: bp(true)}))
	if e.getJSON("/api/v1/messages/"+m.ID+"/body", userA, &body); body.RemoteContent != "loaded" {
		t.Fatalf("allowImages ignored: %s", body.RemoteContent)
	}
	e.settings.set(userA, "remoteImages", "block")
	if e.getJSON("/api/v1/messages/"+m.ID+"/body", userA, &body); body.RemoteContent != "blocked" {
		t.Fatal("remoteImages=block ignored")
	}

	// Attachments: inline image vs download.
	var png, pdf mailapi.Attachment
	for _, a := range msgAPI.Attachments {
		if a.ContentType == "image/png" {
			png = a
		} else {
			pdf = a
		}
	}
	resp, b := e.do("GET", "/api/v1/attachments/"+png.ID, userA, nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") ||
		string(b) != string(pngPixel) {
		t.Fatalf("png: %d %v", resp.StatusCode, resp.Header)
	}
	resp, _ = e.do("GET", "/api/v1/attachments/"+pdf.ID+"?download=1", userA, nil)
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") || resp.Header.Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("download headers: %v", resp.Header)
	}
	if resp, _ := e.do("GET", "/api/v1/attachments/"+pdf.ID, userB, nil); resp.StatusCode != 404 {
		t.Fatalf("other user's attachment: %d", resp.StatusCode)
	}
	resp, b = e.do("GET", "/api/v1/messages/"+m.ID+"/raw", userA, nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "message/rfc822" || !strings.Contains(string(b), "rich1@shop.example") {
		t.Fatalf("raw: %d %v", resp.StatusCode, resp.Header)
	}

	// Core.MessageContent for compose/automation.
	c, err := e.s.MessageContent(e.ctx, userA, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.ICS == "" || c.Headers.Get("Delivered-To") != "me@example.com" || c.MailboxEmail != "me@example.com" ||
		strings.Contains(c.HTML, "cdn.shop.example") || !strings.Contains(c.Text, "Sale") {
		t.Fatalf("content: ics=%v hdr=%v mbx=%s text=%q", c.ICS != "", c.Headers, c.MailboxEmail, c.Text)
	}
	if err := e.s.SetInviteStatus(e.ctx, userA, m.ID, "accepted"); err != nil {
		t.Fatal(err)
	}
	if mm, _ := e.s.Message(e.ctx, userA, m.ID); mm.Invite.MyStatus != "accepted" {
		t.Fatal("invite status")
	}
	// Full-text search reaches body text once fetched.
	p, err := e.s.listThreads(e.ctx, userA, listQuery{View: "search", Q: "friend"})
	if err != nil || len(p.Threads) != 1 {
		t.Fatalf("body search: %v %v", p, err)
	}
	if p, _ := e.s.listThreads(e.ctx, userA, listQuery{View: "search", Q: "filename:invoice has:invite"}); len(p.Threads) != 1 {
		t.Fatal("filename/has:invite search")
	}
}

func TestOnDemandBodyFetch(t *testing.T) {
	acct := gmailAccount("me@gmail.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	acct.Deliver("INBOX", msg("od1@x", "Plain", addr("P", "p@x.com"), e.clock.now().Add(-time.Hour)))
	acct.SetRaw("od1@x", []byte("From: p@x.com\r\nSubject: Plain\r\nMessage-ID: <od1@x>\r\nContent-Type: text/plain\r\n\r\nJust text here.\r\n"))
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "od1@x")
	if m.BodyState != "fetchable" {
		t.Fatalf("state %s", m.BodyState)
	}
	b, err := e.s.messageBody(e.ctx, userA, m.ID, "")
	if err != nil || !strings.Contains(b.Text, "Just text here") || b.HTML != "" || b.RemoteContent != "none" {
		t.Fatalf("body %+v %v", b, err)
	}
	if len(acct.Fetched) != 1 {
		t.Fatalf("fetches %d", len(acct.Fetched))
	}
	_, _ = e.s.messageBody(e.ctx, userA, m.ID, "")
	if len(acct.Fetched) != 1 {
		t.Fatal("body fetched twice")
	}
	// Prefetch of recent bodies while idle.
	acct.Deliver("INBOX", msg("od2@x", "Second", addr("P", "p@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	e.s.getWorker(mbx.ID, userA).prefetchBodies(e.ctx)
	if e.msgByHeader(userA, "od2@x").BodyState != "available" {
		t.Fatal("prefetch did not store the body")
	}
	// Permanent fetch failures mark the body unavailable.
	acct.Deliver("INBOX", msg("od3@x", "Third", addr("P", "p@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	acct.FetchErr = &provider.PermanentError{Err: errors.New("gone")}
	m3 := e.msgByHeader(userA, "od3@x")
	b, err = e.s.messageBody(e.ctx, userA, m3.ID, "")
	if err != nil || e.msgByHeader(userA, "od3@x").BodyState != "unavailable" {
		t.Fatalf("unavailable: %+v %v", b, err)
	}
}

func TestHTTPMailboxesAndOrganization(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)

	// Unauthenticated / CSRF.
	if resp, _ := e.do("GET", "/api/v1/mailboxes", "", nil); resp.StatusCode != 401 {
		t.Fatalf("anon: %d", resp.StatusCode)
	}
	// Discover falls back to guesses when autodiscovery fails.
	var dr DiscoverResult
	resp, b := e.do("POST", "/api/v1/mailboxes/discover", userA, map[string]string{"email": "me@example.com"})
	if resp.StatusCode != 200 || json.Unmarshal(b, &dr) != nil || dr.IMAP == nil || dr.IMAP.Host != "imap.example.com" ||
		strings.Join(dr.AuthMethods, ",") != "password" {
		t.Fatalf("discover: %d %s", resp.StatusCode, b)
	}
	// Discovery filters OAuth methods the Hub can't do.
	e.s.discover = func(ctx context.Context, email string) (provider.DiscoverResult, error) {
		return provider.DiscoverResult{Kind: provider.KindGmail, Label: "Gmail", AuthMethods: []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword},
			IMAP: &provider.ServerConfig{Host: "imap.gmail.com", Port: 993, Security: "tls"}}, nil
	}
	_, b = e.do("POST", "/api/v1/mailboxes/discover", userA, map[string]string{"email": "x@gmail.com"})
	_ = json.Unmarshal(b, &dr)
	if strings.Join(dr.AuthMethods, ",") != "password" || dr.Provider != "imap" || dr.ProviderLabel != "Gmail" {
		t.Fatalf("filtered discover: %s", b)
	}

	// Add a password mailbox (verifies the connection first).
	add := map[string]any{"kind": "password", "email": "me@example.com", "password": "pw", "displayName": "Me Myself",
		"imap": map[string]any{"host": "imap.example.com", "port": 993, "security": "tls"},
		"smtp": map[string]any{"host": "smtp.example.com", "port": 587, "security": "starttls"}}
	acct.CheckErr = &provider.AuthError{Err: errors.New("no")}
	resp, b = e.do("POST", "/api/v1/mailboxes", userA, add)
	if resp.StatusCode != 422 || !strings.Contains(string(b), "auth_failed") {
		t.Fatalf("bad credentials: %d %s", resp.StatusCode, b)
	}
	acct.CheckErr = nil
	var mbx Mailbox
	resp, b = e.do("POST", "/api/v1/mailboxes", userA, add)
	if resp.StatusCode != 200 || json.Unmarshal(b, &mbx) != nil || mbx.ProviderLabel != "IMAP" || mbx.Username != "me@example.com" {
		t.Fatalf("add: %d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), `"pw"`) { // quoted: random ids may contain the letters
		t.Fatal("password leaked in response")
	}
	if resp, _ := e.do("POST", "/api/v1/mailboxes", userA, add); resp.StatusCode != 409 {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}
	var raw []byte
	_ = e.d.Store.R.QueryRow(`SELECT credentials FROM mail_mailboxes WHERE id = ?`, mbx.ID).Scan(&raw)
	if strings.Contains(string(raw), "pw") || len(raw) < 20 {
		t.Fatal("credentials not sealed")
	}
	var ids struct{ Identities []mailapi.Identity }
	e.getJSON("/api/v1/identities", userA, &ids)
	if len(ids.Identities) != 1 || !ids.Identities[0].IsDefault || ids.Identities[0].Name != "Me Myself" {
		t.Fatalf("default identity: %+v", ids)
	}
	e.sync(mbx.ID)

	// Mailbox PATCH, pause.
	resp, b = e.do("PATCH", "/api/v1/mailboxes/"+mbx.ID, userA, map[string]any{"color": "#00ff00", "notify": "vip", "paused": true})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"status":"paused"`) || !strings.Contains(string(b), `"notify":"vip"`) {
		t.Fatalf("patch: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("PATCH", "/api/v1/mailboxes/"+mbx.ID, userB, map[string]any{"color": "#00ff00"}); resp.StatusCode != 404 {
		t.Fatal("other user patched mailbox")
	}
	e.do("PATCH", "/api/v1/mailboxes/"+mbx.ID, userA, map[string]any{"paused": false})

	// Identities CRUD.
	resp, b = e.do("POST", "/api/v1/identities", userA, map[string]any{"mailboxId": mbx.ID, "email": "alias@example.com", "name": "Alias",
		"signatureHtml": `<p>Cheers<script>x()</script></p>`, "isDefault": true})
	var ident mailapi.Identity
	if resp.StatusCode != 200 || json.Unmarshal(b, &ident) != nil || strings.Contains(ident.SignatureHTML, "script") || !ident.IsDefault {
		t.Fatalf("identity: %d %s", resp.StatusCode, b)
	}
	// Several signatures: the old single signature became "Signature" for new mail and replies.
	if len(ident.Signatures) != 1 || ident.SignatureNewID != ident.Signatures[0].ID || ident.SignatureReplyID != ident.SignatureNewID ||
		ident.SignatureReplyHTML != ident.SignatureHTML || ident.SignaturePlacement != "above" {
		t.Fatalf("legacy signature: %+v", ident)
	}
	resp, b = e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{
		"signatures": []map[string]any{{"id": "sig_long", "name": "Long", "html": "<p>Alias<br>ACME</p><img src=\"/api/v1/uploads/upl_01abc\" width=\"200\" height=\"50\">"},
			{"name": "  ", "html": "<p>– A.</p><script>x()</script>"}},
		"signatureNewId": "sig_long", "signaturePlacement": "below"})
	if resp.StatusCode != 400 { // the reply signature still names the removed sig_main
		t.Fatalf("dangling reply signature: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{
		"signatures": []map[string]any{{"id": "sig_long", "name": "Long", "html": "<p>Alias<br>ACME</p><img src=\"/api/v1/uploads/upl_01abc\" width=\"200\" height=\"50\">"},
			{"id": "sig_short", "name": "  ", "html": "<p>– A.</p><script>x()</script>"}},
		"signatureNewId": "sig_long", "signatureReplyId": "sig_short", "signaturePlacement": "below"})
	if resp.StatusCode != 200 || json.Unmarshal(b, &ident) != nil {
		t.Fatalf("patch signatures: %d %s", resp.StatusCode, b)
	}
	if len(ident.Signatures) != 2 || ident.Signatures[1].Name != "Signature 2" || strings.Contains(ident.SignatureReplyHTML, "script") ||
		!strings.Contains(ident.SignatureHTML, "/api/v1/uploads/upl_01abc") || !strings.Contains(ident.SignatureReplyHTML, "<p>– A.</p>") || ident.SignaturePlacement != "below" {
		t.Fatalf("signatures: %+v", ident)
	}
	// An older client writes signatureHtml: it edits the new-mail signature only.
	resp, b = e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{"signatureHtml": "<p>Old app</p>"})
	if resp.StatusCode != 200 || json.Unmarshal(b, &ident) != nil || !strings.Contains(ident.Signatures[0].HTML, "Old app") || !strings.Contains(ident.SignatureReplyHTML, "– A.") {
		t.Fatalf("legacy write: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("PATCH", "/api/v1/identities/"+ident.ID, userA, map[string]any{"signaturePlacement": "middle"}); resp.StatusCode != 400 {
		t.Fatal("bad placement accepted")
	}
	var again struct{ Identities []mailapi.Identity }
	e.getJSON("/api/v1/identities", userA, &again)
	for _, i := range again.Identities {
		if i.ID == ident.ID && (i.SignatureReplyID != "sig_short" || len(i.Signatures) != 2 || i.SignaturePlacement != "below") {
			t.Fatalf("not stored: %+v", i)
		}
	}
	e.getJSON("/api/v1/identities", userA, &ids)
	defaults := 0
	for _, i := range ids.Identities {
		if i.IsDefault {
			defaults++
		}
	}
	if len(ids.Identities) != 2 || defaults != 1 {
		t.Fatalf("identities: %+v", ids)
	}
	if resp, _ := e.do("DELETE", "/api/v1/identities/"+ident.ID, userA, nil); resp.StatusCode != 204 {
		t.Fatal("delete identity")
	}
	e.getJSON("/api/v1/identities", userA, &ids)
	if resp, _ := e.do("DELETE", "/api/v1/identities/"+ids.Identities[0].ID, userA, nil); resp.StatusCode != 400 {
		t.Fatal("last identity deleted")
	}

	// Spaces.
	resp, b = e.do("POST", "/api/v1/spaces", userA, map[string]any{"name": "Work", "color": "#123456", "mailboxIds": []string{mbx.ID}})
	var space Space
	if resp.StatusCode != 200 || json.Unmarshal(b, &space) != nil {
		t.Fatalf("space: %s", b)
	}
	if resp, _ := e.do("POST", "/api/v1/spaces", userA, map[string]any{"name": "Bad", "mailboxIds": []string{"mbx_other"}}); resp.StatusCode != 400 {
		t.Fatal("unknown mailbox in space")
	}
	resp, b = e.do("PATCH", "/api/v1/spaces/"+space.ID, userA, map[string]any{"name": "Job"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Job") {
		t.Fatal("patch space")
	}

	// Folders.
	var folders struct{ Folders []Folder }
	e.getJSON("/api/v1/folders", userA, &folders)
	if len(folders.Folders) != 6 {
		t.Fatalf("folders: %d", len(folders.Folders))
	}
	inboxID := ""
	for _, f := range folders.Folders {
		if f.Role == "inbox" {
			inboxID = f.ID
		}
	}
	resp, b = e.do("PATCH", "/api/v1/folders/"+inboxID, userA, map[string]any{"favorite": true, "sortOrder": 9})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"favorite":true`) {
		t.Fatalf("patch folder %s", b)
	}
	resp, b = e.do("POST", "/api/v1/folders", userA, map[string]any{"mailboxId": mbx.ID, "name": "Projects"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"name":"Projects"`) || len(acct.Created) != 1 {
		t.Fatalf("create folder: %d %s", resp.StatusCode, b)
	}

	// Tags.
	tag := createTag(t, e, "Urgent")
	if resp, _ := e.do("POST", "/api/v1/tags", userA, map[string]string{"name": "urgent"}); resp.StatusCode != 409 {
		t.Fatal("duplicate tag")
	}
	resp, b = e.do("PATCH", "/api/v1/tags/"+tag, userA, map[string]string{"name": "Very urgent"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Very urgent") {
		t.Fatal("patch tag")
	}

	// Splits.
	var splits struct{ Splits []Split }
	e.getJSON("/api/v1/splits", userA, &splits)
	if len(splits.Splits) != 3 || !splits.Splits[0].Builtin {
		t.Fatalf("splits %+v", splits)
	}
	resp, b = e.do("POST", "/api/v1/splits", userA, map[string]any{"name": "Team", "query": "from:@acme.com"})
	var sp Split
	if resp.StatusCode != 200 || json.Unmarshal(b, &sp) != nil {
		t.Fatalf("split: %s", b)
	}
	if resp, _ := e.do("POST", "/api/v1/splits", userA, map[string]any{"name": "Bad", "query": "before:notadate"}); resp.StatusCode != 400 {
		t.Fatal("invalid split query accepted")
	}
	if resp, _ := e.do("PATCH", "/api/v1/splits/people", userA, map[string]any{"enabled": false}); resp.StatusCode != 200 {
		t.Fatal("patch builtin split")
	}
	if resp, _ := e.do("DELETE", "/api/v1/splits/people", userA, nil); resp.StatusCode != 400 {
		t.Fatal("deleted builtin split")
	}
	e.getJSON("/api/v1/splits", userA, &splits)
	if len(splits.Splits) != 4 || splits.Splits[0].Enabled {
		t.Fatalf("splits after edits: %+v", splits.Splits)
	}

	// Bootstrap contributions.
	boot, err := e.srv.Bootstrap(e.ctx, principal(userA))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mailboxes", "folders", "identities", "spaces", "tags", "splits"} {
		if _, ok := boot[k]; !ok {
			t.Fatalf("bootstrap missing %s", k)
		}
	}
	bb, _ := json.Marshal(boot)
	if strings.Contains(string(bb), "null") {
		t.Fatalf("bootstrap has nulls: %s", bb)
	}

	// Credentials update re-verifies.
	acct.CheckErr = &provider.AuthError{Err: errors.New("no")}
	if resp, _ := e.do("PUT", "/api/v1/mailboxes/"+mbx.ID+"/credentials", userA, map[string]any{"password": "new"}); resp.StatusCode != 422 {
		t.Fatal("bad new credentials accepted")
	}
	acct.CheckErr = nil
	if resp, b := e.do("PUT", "/api/v1/mailboxes/"+mbx.ID+"/credentials", userA, map[string]any{"password": "new"}); resp.StatusCode != 200 {
		t.Fatalf("credentials: %s", b)
	}
	if resp, _ := e.do("POST", "/api/v1/mailboxes/"+mbx.ID+"/resync", userA, nil); resp.StatusCode != 204 {
		t.Fatal("resync")
	}
	e.sync(mbx.ID)

	// Delete removes local data only.
	acct.Deliver("INBOX", msg("del1@x", "Bye", addr("X", "x@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	if resp, _ := e.do("DELETE", "/api/v1/mailboxes/"+mbx.ID, userA, nil); resp.StatusCode != 204 {
		t.Fatal("delete mailbox")
	}
	var left int
	for _, q := range []string{`SELECT COUNT(*) FROM mail_messages`, `SELECT COUNT(*) FROM mail_folders`, `SELECT COUNT(*) FROM mail_threads`, `SELECT COUNT(*) FROM mail_identities`} {
		_ = e.d.Store.R.QueryRow(q).Scan(&left)
		if left != 0 {
			t.Fatalf("%s = %d after mailbox delete", q, left)
		}
	}
	if acct.Count() != 1 {
		t.Fatal("provider data touched")
	}
	e.getJSON("/api/v1/spaces", userA, &struct{}{})
}

func principal(u string) *corePrincipal { return &corePrincipal{UserID: u} }

func TestHTTPReadingAPI(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	var page ThreadPage
	if code := e.getJSON("/api/v1/threads?view=inbox", userA, &page); code != 200 || len(page.Threads) != 1 || page.NextCursor != nil {
		t.Fatalf("threads: %d %+v", code, page)
	}
	resp, b := e.do("GET", "/api/v1/threads?view=inbox", userA, nil)
	if !strings.Contains(string(b), `"nextCursor":null`) || !strings.Contains(string(b), `"tagIds":[]`) {
		t.Fatalf("JSON shape: %s", b)
	}
	if resp, _ := e.do("GET", "/api/v1/threads?view=bogus", userA, nil); resp.StatusCode != 400 {
		t.Fatal("bogus view")
	}
	if resp, _ := e.do("GET", "/api/v1/threads?view=search&q=before:xx", userA, nil); resp.StatusCode != 400 {
		t.Fatal("bad query")
	}
	var detail mailapi.ThreadDetail
	if code := e.getJSON("/api/v1/threads/"+f.thread, userA, &detail); code != 200 || len(detail.Messages) != 2 {
		t.Fatalf("detail %d", code)
	}
	if code := e.getJSON("/api/v1/threads/"+f.thread, userB, nil); code != 404 {
		t.Fatalf("other user's thread: %d", code)
	}
	var cnt Counts
	e.getJSON("/api/v1/counts", userA, &cnt)
	if cnt.Views["inbox"].Total != 1 || cnt.Views["inbox"].Unread != 1 || cnt.Splits["people"].Total != 1 || cnt.Mailboxes[f.mbx.ID].InboxUnread != 1 {
		t.Fatalf("counts %+v", cnt)
	}
	e.getJSON("/api/v1/counts?mailbox="+f.mbx.ID, userA, &cnt)
	if cnt.Views["inbox"].Total != 1 {
		t.Fatal("counts mailbox filter")
	}
	if code := e.getJSON("/api/v1/counts?mailbox=mbx_nope", userA, nil); code != 404 {
		t.Fatal("counts unknown mailbox")
	}
	// A set of mailboxes, joined by commas: every member has to be the user's own.
	var setPage ThreadPage
	if code := e.getJSON("/api/v1/threads?view=inbox&mailbox="+f.mbx.ID+","+f.mbx.ID, userA, &setPage); code != 200 || len(setPage.Threads) != 1 {
		t.Fatalf("mailbox set: %d, %d threads", code, len(setPage.Threads))
	}
	if code := e.getJSON("/api/v1/threads?view=inbox&mailbox="+f.mbx.ID+",mbx_nope", userA, nil); code != 404 {
		t.Fatalf("mailbox set with an unknown member: %d", code)
	}
	// Commands via HTTP.
	resp, b = e.do("POST", "/api/v1/commands", userA, map[string]any{"commands": []map[string]any{
		{"id": "h1", "type": "thread.markRead", "threadIds": []string{f.thread}, "read": true}}})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"ok":true`) {
		t.Fatalf("commands: %s", b)
	}
	resp, _ = e.do("POST", "/api/v1/commands", userA, map[string]any{"commands": []any{}}, "X-MC-Client", "")
	_ = resp
	// Contacts.
	var cl struct{ Contacts []Contact }
	e.getJSON("/api/v1/contacts?q=be", userA, &cl)
	if len(cl.Contacts) != 1 || cl.Contacts[0].Emails[0] != "ben@x.com" {
		t.Fatalf("contacts %+v", cl)
	}
	var cd struct {
		Contact       Contact
		RecentThreads []mailapi.ThreadSummary
	}
	e.getJSON("/api/v1/contacts/"+cl.Contacts[0].ID, userA, &cd)
	if len(cd.RecentThreads) != 1 {
		t.Fatalf("contact detail %+v", cd)
	}
	resp, b = e.do("PATCH", "/api/v1/contacts/"+cl.Contacts[0].ID, userA, map[string]any{"vip": true, "name": "Benjamin"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"vip":true`) {
		t.Fatalf("patch contact %s", b)
	}
	if code := e.getJSON("/api/v1/contacts/"+cl.Contacts[0].ID, userB, nil); code != 404 {
		t.Fatal("other user's contact")
	}
	// Suggestions.
	var sg struct{ Suggestions []SearchSuggestion }
	e.getJSON("/api/v1/search/suggest?q="+url.QueryEscape("from:be"), userA, &sg)
	if len(sg.Suggestions) == 0 || sg.Suggestions[0].Insert != "from:ben@x.com " {
		t.Fatalf("suggest %+v", sg)
	}
	e.getJSON("/api/v1/search/suggest?q="+url.QueryEscape("hello is:un"), userA, &sg)
	if len(sg.Suggestions) == 0 || sg.Suggestions[0].Insert != "hello is:unread " {
		t.Fatalf("operator suggest %+v", sg)
	}
	e.getJSON("/api/v1/search/suggest?q="+url.QueryEscape("in:arc"), userA, &sg)
	if len(sg.Suggestions) == 0 || sg.Suggestions[0].Insert != "in:archive " {
		t.Fatalf("folder suggest %+v", sg)
	}
	// Image proxy requires auth and a signature.
	if resp, _ := e.do("GET", "/api/v1/proxy/image?url=https://x/y.png&sig=bad", userA, nil); resp.StatusCode != 403 {
		t.Fatalf("proxy bad sig: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/api/v1/proxy/image?url=https://x/y.png&sig=bad", "", nil); resp.StatusCode != 401 {
		t.Fatalf("proxy anon: %d", resp.StatusCode)
	}
}

func TestAdminEndpoints(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	admin := []string{"X-Test-Admin", "1"}
	if resp, _ := e.do("GET", "/api/v1/admin/providers", userA, nil); resp.StatusCode != 403 {
		t.Fatal("member reached admin endpoint")
	}
	var apps ProviderApps
	resp, b := e.do("GET", "/api/v1/admin/providers", userA, nil, admin...)
	if resp.StatusCode != 200 || json.Unmarshal(b, &apps) != nil || apps.Google.Source != "none" ||
		!strings.HasSuffix(apps.Google.RedirectURI, "/api/v1/oauth/callback/google") {
		t.Fatalf("providers: %s", b)
	}
	resp, b = e.do("PUT", "/api/v1/admin/providers/google", userA, map[string]string{"clientId": "cid.apps.googleusercontent.com", "clientSecret": "s3cr3t"}, admin...)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"hasSecret":true`) || strings.Contains(string(b), "s3cr3t") {
		t.Fatalf("put google: %s", b)
	}
	if v, _ := e.d.Store.GetKV(e.ctx, "secret:google_client_secret"); v == "" || strings.Contains(v, "s3cr3t") {
		t.Fatal("secret not sealed in kv")
	}
	if g := e.s.googleApp(e.ctx); g.secret != "s3cr3t" || g.source != "admin" {
		t.Fatalf("google app %+v", g)
	}
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "env-id", "env-secret"
	if g := e.s.googleApp(e.ctx); g.source != "env" || g.clientID != "env-id" {
		t.Fatal("env must win")
	}
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "", ""
	resp, b = e.do("PUT", "/api/v1/admin/providers/microsoft", userA, map[string]string{"clientId": "ms-id", "tenant": "consumers"}, admin...)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"tenant":"consumers"`) {
		t.Fatalf("put microsoft: %s", b)
	}
	var health struct{ Mailboxes []SyncHealth }
	resp, b = e.do("GET", "/api/v1/admin/sync-health", userA, nil, admin...)
	if resp.StatusCode != 200 || json.Unmarshal(b, &health) != nil || len(health.Mailboxes) != 1 || health.Mailboxes[0].MessageCount != 2 {
		t.Fatalf("health: %s", b)
	}
}

func TestUserDeletion(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	m := e.msgByHeader(userA, "t1@x")
	if _, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Hooks.UserDeleted(e.ctx, userA); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"mail_mailboxes", "mail_messages", "mail_threads", "mail_contacts", "mail_folders", "mail_identities", "mail_thread_keys"} {
		var n int
		_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n)
		if n != 0 {
			t.Fatalf("%s has %d rows", tbl, n)
		}
	}
	var fts int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_fts WHERE mail_fts MATCH 'topic'`).Scan(&fts)
	if fts != 0 {
		t.Fatal("fts rows left")
	}
	if _, err := e.s.readBlob(e.ctx, userA, m.ID, "eml"); err == nil {
		t.Fatal("blob left")
	}
}

var _ = http.StatusOK
