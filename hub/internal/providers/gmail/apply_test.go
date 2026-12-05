package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

func refs(ms ...*fakeMsg) []provider.MessageRef {
	var out []provider.MessageRef
	for _, m := range ms {
		out = append(out, provider.MessageRef{RemoteID: m.ID})
	}
	return out
}

func TestApplyRequestShapes(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(2)
	a := f.adapter(srv)
	ctx := context.Background()

	cases := []struct {
		op          provider.Operation
		add, remove []string
	}{
		{provider.Operation{Kind: provider.OpSetSeen, Value: true}, nil, []string{"UNREAD"}},
		{provider.Operation{Kind: provider.OpSetSeen, Value: false}, []string{"UNREAD"}, nil},
		{provider.Operation{Kind: provider.OpSetFlagged, Value: true}, []string{"STARRED"}, nil},
		{provider.Operation{Kind: provider.OpSetFlagged, Value: false}, nil, []string{"STARRED"}},
		{provider.Operation{Kind: provider.OpArchive}, nil, []string{"INBOX"}},
		{provider.Operation{Kind: provider.OpMoveToInbox}, []string{"INBOX"}, []string{"TRASH", "SPAM"}},
		{provider.Operation{Kind: provider.OpTrash}, []string{"TRASH"}, []string{"INBOX", "SPAM"}},
		{provider.Operation{Kind: provider.OpSpam}, []string{"SPAM"}, []string{"INBOX", "TRASH"}},
		{provider.Operation{Kind: provider.OpNotSpam}, []string{"INBOX"}, []string{"TRASH", "SPAM"}},
		{provider.Operation{Kind: provider.OpMove, TargetFolderRemoteID: "Label_4", SourceFolderRemoteID: "INBOX"}, []string{"Label_4"}, []string{"INBOX"}},
		{provider.Operation{Kind: provider.OpMove, TargetFolderRemoteID: "TRASH", SourceFolderRemoteID: "Label_4"}, []string{"TRASH"}, []string{"INBOX", "SPAM", "Label_4"}},
		{provider.Operation{Kind: provider.OpAddLabel, TargetFolderRemoteID: "Label_2"}, []string{"Label_2"}, nil},
		{provider.Operation{Kind: provider.OpRemoveLabel, TargetFolderRemoteID: "Label_2"}, nil, []string{"Label_2"}},
	}
	for i, c := range cases {
		c.op.Refs = append(refs(m...), provider.MessageRef{RemoteID: m[0].ID}) // duplicate is collapsed
		res, err := a.Apply(ctx, c.op)
		if err != nil {
			t.Fatalf("case %d %s: %v", i, c.op.Kind, err)
		}
		if len(res.Moved) != 0 {
			t.Fatalf("Moved must be empty, got %v", res.Moved)
		}
		reqs := f.requests(http.MethodPost, apiPrefix+"/messages/batchModify")
		var body modifyRequest
		if err := json.Unmarshal(reqs[len(reqs)-1].Body, &body); err != nil {
			t.Fatal(err)
		}
		if len(reqs) != i+1 || !reflect.DeepEqual(body.IDs, []string{m[0].ID, m[1].ID}) ||
			!reflect.DeepEqual(body.AddLabelIDs, c.add) || !reflect.DeepEqual(body.RemoveLabelIDs, c.remove) {
			t.Fatalf("case %d %s: body %+v (requests %d)", i, c.op.Kind, body, len(reqs))
		}
	}
	// Fake applied the last ops: message is out of Label_2 and in TRASH.
	if !hasLabel(f.msgs[m[0].ID].Labels, "TRASH") || hasLabel(f.msgs[m[0].ID].Labels, "Label_2") {
		t.Fatalf("labels %v", f.msgs[m[0].ID].Labels)
	}

	before := len(f.requests(http.MethodPost, apiPrefix+"/messages/batchModify"))
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetAnswered, Value: true, Refs: refs(m[0])}); err != nil {
		t.Fatalf("set_answered should be a no-op: %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddKeyword, Keyword: "x", Refs: refs(m[0])}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("keywords: %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpMove, Refs: refs(m[0])}); !provider.IsPermanent(err) {
		t.Fatalf("move without target: %v", err)
	}
	if after := len(f.requests(http.MethodPost, apiPrefix+"/messages/batchModify")); after != before {
		t.Fatalf("unexpected batchModify calls")
	}

	// Unknown message → PermanentError.
	_, err := a.Apply(ctx, provider.Operation{Kind: provider.OpArchive, Refs: []provider.MessageRef{{RemoteID: "18c0000000000bad"}}})
	if !provider.IsPermanent(err) {
		t.Fatalf("unknown id: want PermanentError, got %v", err)
	}

	// Permanent delete uses batchDelete, chunked at 1000 ids.
	var many []provider.MessageRef
	for i := 0; i < 1500; i++ {
		many = append(many, provider.MessageRef{RemoteID: fmt.Sprintf("18c%013x", i)})
	}
	many = append(many, refs(m[1])...)
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpDelete, Refs: many}); err != nil {
		t.Fatal(err)
	}
	dels := f.requests(http.MethodPost, apiPrefix+"/messages/batchDelete")
	if len(dels) != 2 {
		t.Fatalf("batchDelete calls %d", len(dels))
	}
	var d1, d2 struct{ IDs []string }
	json.Unmarshal(dels[0].Body, &d1)
	json.Unmarshal(dels[1].Body, &d2)
	if len(d1.IDs) != 1000 || len(d2.IDs) != 501 || d2.IDs[500] != m[1].ID {
		t.Fatalf("batchDelete sizes %d %d", len(d1.IDs), len(d2.IDs))
	}
	if f.msgs[m[1].ID] != nil {
		t.Fatal("message not deleted")
	}
}

func TestSendThreadLookupAndBcc(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	orig := f.add(&fakeMsg{ThreadID: "18c0aaaabbbbcccc", Labels: []string{"INBOX"}, Internal: base,
		Headers: hdrs("Ann <ann@example.com>", "you@gmail.com", "Lunch?", "orig-123@mail.example.com")})
	a := f.adapter(srv)
	raw := []byte("From: You <you@gmail.com>\r\nTo: Ann <ann@example.com>\r\nCc: carl@example.com\r\n" +
		"Subject: Re: Lunch?\r\nMessage-ID: <reply-1@postern.local>\r\n" +
		"In-Reply-To: <orig-123@mail.example.com>\r\nReferences: <orig-123@mail.example.com>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nSure, 12:30 works.\r\n")
	res, err := a.Send(context.Background(), provider.OutgoingMessage{
		From:       provider.Address{Email: "you@gmail.com"},
		Recipients: []string{"ann@example.com", "Carl@Example.com", "secret@example.org"},
		Raw:        raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref == nil || res.Ref.RemoteID == "" || res.Ref.FolderRemoteID != "" {
		t.Fatalf("send result %+v", res)
	}
	if len(f.sent) != 1 {
		t.Fatalf("sent %d", len(f.sent))
	}
	if f.sent[0]["threadId"] != orig.ThreadID {
		t.Fatalf("threadId %v, want %s", f.sent[0]["threadId"], orig.ThreadID)
	}
	got, err := base64.URLEncoding.DecodeString(f.sent[0]["raw"].(string))
	if err != nil {
		t.Fatalf("raw is not base64url: %v", err)
	}
	if !bytes.Equal(got, append([]byte("Bcc: secret@example.org\r\n"), raw...)) {
		t.Fatalf("raw mismatch:\n%s", got)
	}
	lookups := f.requests(http.MethodGet, apiPrefix+"/messages")
	if len(lookups) != 1 || lookups[0].Query["q"][0] != "rfc822msgid:orig-123@mail.example.com" {
		t.Fatalf("lookup %+v", lookups)
	}

	// A new conversation: no lookup, no threadId, no Bcc header.
	plain := []byte("From: you@gmail.com\r\nTo: bob@example.com\r\nSubject: Hi\r\n\r\nHi Bob\r\n")
	if _, err := a.Send(context.Background(), provider.OutgoingMessage{Recipients: []string{"bob@example.com"}, Raw: plain}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.sent[1]["threadId"]; ok {
		t.Fatalf("unexpected threadId %v", f.sent[1])
	}
	if got, _ := base64.URLEncoding.DecodeString(f.sent[1]["raw"].(string)); !bytes.Equal(got, plain) {
		t.Fatalf("raw changed: %s", got)
	}
	if len(f.requests(http.MethodGet, apiPrefix+"/messages")) != 1 {
		t.Fatal("unexpected thread lookup")
	}
}

func TestSendLargeUsesUpload(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.add(&fakeMsg{ThreadID: "18c0ddddeeeeffff", Labels: []string{"INBOX"}, Internal: base,
		Headers: hdrs("a@example.com", "you@gmail.com", "Files", "files@example.com")})
	a := f.adapter(srv)
	raw := []byte("From: you@gmail.com\r\nTo: a@example.com\r\nSubject: Re: Files\r\nIn-Reply-To: <files@example.com>\r\n\r\n" +
		strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVo=\r\n", 130_000))
	if len(raw) <= inlineSendLimit {
		t.Fatal("test message too small")
	}
	res, err := a.Send(context.Background(), provider.OutgoingMessage{Recipients: []string{"a@example.com"}, Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref == nil || len(f.uploads) != 1 || len(f.sent) != 0 {
		t.Fatalf("uploads=%d sent=%d", len(f.uploads), len(f.sent))
	}
	var meta map[string]string
	json.Unmarshal(f.uploads[0].meta, &meta)
	if meta["threadId"] != "18c0ddddeeeeffff" || !bytes.Equal(f.uploads[0].raw, raw) {
		t.Fatalf("upload meta %v, raw equal %v", meta, bytes.Equal(f.uploads[0].raw, raw))
	}
}

func TestFetchRaw(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(1)[0]
	m.Raw = []byte("From: a@b.c\r\nSubject: =?ISO-8859-1?Q?Gr=FC=DFe?=\r\n\r\n\xff\xfe binary-ish body ~~~ ??? >>>\r\n")
	a := f.adapter(srv)
	got, err := a.FetchRaw(context.Background(), provider.MessageRef{RemoteID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, m.Raw) {
		t.Fatalf("raw mismatch %q", got)
	}
	if q := f.requests(http.MethodGet, apiPrefix+"/messages/"+m.ID)[0].Query; q["format"][0] != "raw" {
		t.Fatalf("query %v", q)
	}
	if _, err := a.FetchRaw(context.Background(), provider.MessageRef{RemoteID: "nope"}); !provider.IsPermanent(err) {
		t.Fatalf("missing message: %v", err)
	}
	// Unpadded base64url is accepted too.
	if b, err := decodeBase64URL(base64.RawURLEncoding.EncodeToString([]byte("hi?>"))); err != nil || string(b) != "hi?>" {
		t.Fatalf("decode %q %v", b, err)
	}
}

func TestCreateFolder(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	a := f.adapter(srv)
	ctx := context.Background()
	fo, err := a.CreateFolder(ctx, "NewCo", "Label_1")
	if err != nil {
		t.Fatal(err)
	}
	if fo.Path != "Clients/NewCo" || fo.Name != "NewCo" || fo.ParentRemoteID != "Label_1" || fo.Role != provider.RoleCustom || fo.RemoteID == "" || !fo.Selectable {
		t.Fatalf("folder %+v", fo)
	}
	reqs := f.requests(http.MethodPost, apiPrefix+"/labels")
	var body map[string]string
	json.Unmarshal(reqs[0].Body, &body)
	if body["name"] != "Clients/NewCo" || body["labelListVisibility"] != "labelShow" || body["messageListVisibility"] != "show" {
		t.Fatalf("create body %v", body)
	}
	// Existing name (409) → the existing label.
	fo, err = a.CreateFolder(ctx, "travel", "")
	if err != nil || fo.RemoteID != "Label_4" {
		t.Fatalf("duplicate: %+v %v", fo, err)
	}
	if _, err := a.CreateFolder(ctx, "x", "INBOX"); !provider.IsPermanent(err) {
		t.Fatalf("nesting under system label: %v", err)
	}
	if _, err := a.CreateFolder(ctx, "  ", ""); !provider.IsPermanent(err) {
		t.Fatalf("empty name: %v", err)
	}
}

func TestErrorMapping(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	a := f.adapter(srv)
	ctx := context.Background()
	labels := "GET " + apiPrefix + "/labels"

	// A rate limit is absorbed: the budget pauses for Retry-After and the
	// call is repeated.
	f.failNext(labels, 429, googleErr(429, "RESOURCE_EXHAUSTED", "rateLimitExceeded", "Resource has been exhausted (e.g. check quota)."), http.Header{"Retry-After": {"7"}}, 1)
	t0, n0 := f.clock.now(), f.budget.stats().throttles
	if _, err := a.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); err != nil {
		t.Fatalf("429 once: %v", err)
	}
	if f.budget.stats().throttles != n0+1 || f.clock.now().Sub(t0) < 7*time.Second {
		t.Fatalf("429 once: throttles %d, waited %v", f.budget.stats().throttles-n0, f.clock.now().Sub(t0))
	}
	// One that does not end surfaces as a RateLimitError.
	f.failNext(labels, 403, `{"error":{"code":403,"message":"User-rate limit exceeded.","errors":[{"message":"User-rate limit exceeded.","domain":"usageLimits","reason":"userRateLimitExceeded"}],"status":"PERMISSION_DENIED"}}`, nil, -1)
	a.labelsChanged()
	if _, err := a.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); !isRateLimit(err) {
		t.Fatalf("403 user rate: %v", err)
	}
	f.failNext(labels, 0, "", nil, 0)
	// Retry-After is taken as sent; without one there is no fixed guess.
	if d, _ := provider.RetryAfter(mapAPIError(&http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"7"}}},
		[]byte(googleErr(429, "RESOURCE_EXHAUSTED", "rateLimitExceeded", "x")), time.Now())); d != 7*time.Second {
		t.Fatalf("Retry-After: %v", d)
	}
	if d, ok := provider.RetryAfter(mapAPIError(&http.Response{StatusCode: 403, Header: http.Header{}},
		[]byte(googleQuotaBody), time.Now())); !ok || d != 0 {
		t.Fatalf("quota 403: %v %v", d, ok)
	}
	a.labelsChanged()

	f.failNext(labels, 403, `{"error":{"code":403,"message":"Request had insufficient authentication scopes.","errors":[{"message":"Insufficient Permission","domain":"global","reason":"insufficientPermissions"}],"status":"PERMISSION_DENIED"}}`, nil, 1)
	if _, err := a.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); !provider.IsAuthError(err) {
		t.Fatalf("403 scopes: %v", err)
	}

	f.failNext(labels, 500, googleErr(500, "INTERNAL", "backendError", "Backend Error"), nil, 1)
	_, err := a.Sync(ctx, nil, &recSink{}, provider.SyncOptions{})
	if err == nil || provider.IsAuthError(err) || provider.IsPermanent(err) || isRateLimit(err) {
		t.Fatalf("500 should be retryable: %v", err)
	}

	// Wrong token → 401 → AuthError.
	bad := newAdapter(provider.Config{Creds: provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "expired"})}}, srv.URL)
	if err := bad.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("401: %v", err)
	}
	if strings.Contains(fmt.Sprint(bad.Check(ctx)), "expired") {
		t.Fatal("token leaked into error")
	}

	// Token refresh rejected (revoked grant) → AuthError.
	tokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
	}))
	defer tokSrv.Close()
	conf := &oauth2.Config{ClientID: "id", ClientSecret: "s", Endpoint: oauth2.Endpoint{TokenURL: tokSrv.URL}}
	ts := conf.TokenSource(ctx, &oauth2.Token{RefreshToken: "r", Expiry: time.Now().Add(-time.Hour)})
	revoked := newAdapter(provider.Config{Creds: provider.Credentials{OAuth: ts}}, srv.URL)
	if err := revoked.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("revoked grant: %v", err)
	}

	if err := a.Check(ctx); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func isRateLimit(err error) bool {
	_, ok := provider.RetryAfter(err)
	return ok
}

// A realistic messages.get(format=metadata) response.
const fixtureNewsletter = `{
  "id": "18c2f3a9d7e1b4c5",
  "threadId": "18c2f3a9d7e1b4c5",
  "labelIds": ["UNREAD", "CATEGORY_PROMOTIONS", "INBOX", "Label_4"],
  "snippet": "Your weekly picks &amp; deals &#39;inside&#39; — don&#39;t miss out",
  "sizeEstimate": 48213,
  "historyId": "4187321",
  "internalDate": "1761210000000",
  "payload": {
    "partId": "",
    "mimeType": "multipart/mixed",
    "filename": "",
    "headers": [
      {"name": "From", "value": "=?ISO-8859-1?Q?Caf=E9_Cr=E8me?= <news@cafe.example>"},
      {"name": "To", "value": "you@gmail.com, \"Doe, Jane\" <jane@example.com>"},
      {"name": "Subject", "value": "=?UTF-8?Q?Wochenangebote_f=C3=BCr_Sie_=E2=98=95?="},
      {"name": "Date", "value": "Thu, 23 Oct 2025 09:00:00 +0000 (UTC)"},
      {"name": "Message-Id", "value": "<20251023090000.abc123@mailer.cafe.example>"},
      {"name": "References", "value": "<a@x> <b@y>"},
      {"name": "List-Unsubscribe", "value": "<https://cafe.example/u/abc>, <mailto:unsub@cafe.example?subject=unsubscribe>"},
      {"name": "List-Unsubscribe-Post", "value": "List-Unsubscribe=One-Click"},
      {"name": "List-ID", "value": "Cafe News <news.cafe.example>"},
      {"name": "Authentication-Results", "value": "mx.google.com; dkim=pass header.i=@cafe.example; spf=pass; dmarc=pass"},
      {"name": "Precedence", "value": "bulk"}
    ],
    "body": {"size": 0},
    "parts": [
      {"partId": "0", "mimeType": "multipart/alternative", "filename": "", "headers": [], "body": {"size": 0}},
      {"partId": "1", "mimeType": "application/pdf", "filename": "menu.pdf", "headers": [], "body": {"attachmentId": "ANGjdJ8", "size": 30211}}
    ]
  }
}`

func TestToMessageFixture(t *testing.T) {
	a := newAdapter(provider.Config{}, "http://unused")
	var m apiMessage
	if err := json.Unmarshal([]byte(fixtureNewsletter), &m); err != nil {
		t.Fatal(err)
	}
	folders := map[string]bool{"INBOX": true, "Label_4": true, "STARRED": true}
	msg := a.toMessage(&m, folders)
	if msg.Ref.RemoteID != "18c2f3a9d7e1b4c5" || msg.Ref.FolderRemoteID != "" || msg.ProviderThreadID != "18c2f3a9d7e1b4c5" {
		t.Fatalf("ids %+v", msg.Ref)
	}
	if !reflect.DeepEqual(msg.FolderRemoteIDs, []string{"INBOX", "Label_4"}) || msg.Seen || msg.Flagged || msg.Draft {
		t.Fatalf("labels %+v", msg)
	}
	if msg.Subject != "Wochenangebote für Sie ☕" {
		t.Fatalf("subject %q", msg.Subject)
	}
	if msg.From == nil || msg.From.Name != "Café Crème" || msg.From.Email != "news@cafe.example" {
		t.Fatalf("from %+v", msg.From)
	}
	if len(msg.To) != 2 || msg.To[1].Name != "Doe, Jane" || msg.To[1].Email != "jane@example.com" {
		t.Fatalf("to %+v", msg.To)
	}
	if msg.MessageID != "20251023090000.abc123@mailer.cafe.example" || !reflect.DeepEqual(msg.References, []string{"a@x", "b@y"}) {
		t.Fatalf("ids %q %v", msg.MessageID, msg.References)
	}
	if !msg.Date.Equal(time.Date(2025, 10, 23, 9, 0, 0, 0, time.UTC)) || !msg.ReceivedAt.Equal(time.UnixMilli(1761210000000)) {
		t.Fatalf("dates %v %v", msg.Date, msg.ReceivedAt)
	}
	if msg.Headers.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || msg.Headers.Get("List-Id") == "" || msg.Headers.Get("Precedence") != "bulk" {
		t.Fatalf("headers %v", msg.Headers)
	}
	if !msg.HasAttachments || msg.Size != 48213 {
		t.Fatalf("attachments %v size %d", msg.HasAttachments, msg.Size)
	}
	if msg.Snippet != "Your weekly picks & deals 'inside' — don't miss out" {
		t.Fatalf("snippet %q", msg.Snippet)
	}
}

func TestAddressParsingFallbacks(t *testing.T) {
	a := newAdapter(provider.Config{}, "http://unused")
	cases := []struct {
		in   string
		want []provider.Address
	}{
		{`"Ann" <ann@x.com>, bob@y.com (Bob)`, []provider.Address{{Name: "Ann", Email: "ann@x.com"}, {Name: "Bob", Email: "bob@y.com"}}},
		{`Doe, John <john@x.com>`, []provider.Address{{Name: "John", Email: "john@x.com"}}},
		{`Max Müller <max@x.de>`, []provider.Address{{Name: "Max Müller", Email: "max@x.de"}}},
		{`Support Team [ACME] <help@acme.test>`, []provider.Address{{Name: "Support Team [ACME]", Email: "help@acme.test"}}},
		{`undisclosed-recipients:;`, nil},
		{``, nil},
	}
	for _, c := range cases {
		got := a.parseAddressList(c.in)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q → %+v, want %+v", c.in, got, c.want)
		}
	}
	if got := parseMsgIDs("<a@b>\r\n <c@d>  <e@f>"); !reflect.DeepEqual(got, []string{"a@b", "c@d", "e@f"}) {
		t.Fatalf("msgids %v", got)
	}
	if got := parseMsgIDs("bare@id.example"); !reflect.DeepEqual(got, []string{"bare@id.example"}) {
		t.Fatalf("bare msgid %v", got)
	}
	if contentIndex("<response-item12>", 0) != 12 || contentIndex("", 3) != 3 {
		t.Fatal("contentIndex")
	}
}
