package microsoft

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

func TestFactoryNoIO(t *testing.T) {
	_, err := New(provider.Config{Kind: provider.KindMicrosoft})
	if err == nil {
		t.Fatal("expected error without OAuth credentials")
	}
	a, err := New(provider.Config{Kind: provider.KindMicrosoft, Creds: provider.Credentials{
		OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "x"})}})
	if err != nil {
		t.Fatal(err)
	}
	c := a.Caps()
	if c.Labels || !c.ServerSavesSent || c.Watch || !c.Threads || !c.Keywords || !c.FolderCreate || c.PollInterval != 45*time.Second {
		t.Fatalf("unexpected caps %+v", c)
	}
	if a.Watch(context.Background(), func() {}) != provider.ErrNotSupported {
		t.Fatal("Watch must return ErrNotSupported")
	}
}

// TestSyncLifecycle covers the first sync (folders before messages, newest
// first, multi-page backfill spread over Sync calls, header enrichment) and
// an incremental delta round with changed, new, deleted and moved messages.
func TestSyncLifecycle(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f, "archive-id")

	day := 24 * time.Hour
	m1 := gmsg("AAMkAGI2-msg1", "inbox-id", "Newest", testNow.Add(-1*day), false)
	m1["hasAttachments"] = true
	m1["categories"] = []string{"Blue category"}
	m1["flag"] = map[string]any{"flagStatus": "flagged"}
	m2 := gmsg("AAMkAGI2-msg2", "inbox-id", "Middle", testNow.Add(-2*day), false)
	m3 := gmsg("AAMkAGI2-msg3", "inbox-id", "Oldest", testNow.Add(-90*day), true)

	inboxRound := 0
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		q := r.URL.Query()
		switch {
		case q.Get("$skiptoken") == "p2":
			writeJSON(w, 200, deltaResp(f, []any{m3}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d1"))
		case q.Get("$deltatoken") == "d1":
			inboxRound++
			changed := gmsg("AAMkAGI2-msg2", "inbox-id", "Middle", testNow.Add(-2*day), true)
			newer := gmsg("AAMkAGI2-msg4", "inbox-id", "Brand new", testNow.Add(-time.Minute), false)
			writeJSON(w, 200, deltaResp(f, []any{
				newer, changed,
				map[string]any{"@odata.type": "#microsoft.graph.message", "id": "AAMkAGI2-msg3", "@removed": map[string]any{"reason": "deleted"}},
				map[string]any{"@odata.type": "#microsoft.graph.message", "id": "AAMkAGI2-msg1", "@removed": map[string]any{"reason": "deleted"}},
			}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d2"))
		case q.Get("$deltatoken") == "d2":
			writeJSON(w, 200, deltaResp(f, []any{}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d2"))
		default:
			if got := q.Get("$orderby"); got != "receivedDateTime desc" {
				t.Errorf("initial delta $orderby = %q", got)
			}
			if !strings.Contains(q.Get("$select"), "conversationId") || !strings.Contains(q.Get("$select"), "parentFolderId") {
				t.Errorf("initial delta $select = %q", q.Get("$select"))
			}
			if !strings.Contains(r.Header.Get("Prefer"), "odata.maxpagesize=10") {
				t.Errorf("missing maxpagesize Prefer: %q", r.Header.Get("Prefer"))
			}
			writeJSON(w, 200, deltaResp(f, []any{m1, m2}, "/me/mailFolders/inbox-id/messages/delta?$skiptoken=p2", ""))
		}
	})
	archiveRound := 0
	f.handle(http.MethodGet, "/me/mailFolders/archive-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Query().Get("$deltatoken") == "a1" && inboxRound >= 1 {
			archiveRound++
			if archiveRound == 1 {
				moved := gmsg("AAMkAGI2-msg1", "archive-id", "Newest", testNow.Add(-1*day), true)
				writeJSON(w, 200, deltaResp(f, []any{moved}, "", "/me/mailFolders/archive-id/messages/delta?$deltatoken=a1"))
				return
			}
		}
		writeJSON(w, 200, deltaResp(f, []any{}, "", "/me/mailFolders/archive-id/messages/delta?$deltatoken=a1"))
	})
	// Header enrichment and removal verification.
	f.handle(http.MethodGet, "/me/messages/AAMkAGI2-msg1", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if strings.Contains(r.URL.RawQuery, "internetMessageHeaders") {
			writeJSON(w, 200, map[string]any{"id": "AAMkAGI2-msg1", "internetMessageHeaders": []any{
				map[string]any{"name": "Received", "value": "from mail.example.com"},
				map[string]any{"name": "List-Unsubscribe", "value": "<https://example.com/unsub?u=1>, <mailto:unsub@example.com>"},
				map[string]any{"name": "List-Unsubscribe-Post", "value": "List-Unsubscribe=One-Click"},
				map[string]any{"name": "In-Reply-To", "value": "<parent@mail.example.com>"},
				map[string]any{"name": "References", "value": "<root@mail.example.com> <parent@mail.example.com>"},
			}})
			return
		}
		writeJSON(w, 200, map[string]any{"id": "AAMkAGI2-msg1", "parentFolderId": "archive-id"})
	})
	f.handlePrefix(http.MethodGet, "/me/messages/AAMkAGI2-msg", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if strings.HasSuffix(r.URL.Path, "msg3") {
			writeJSON(w, 404, graphErr("ErrorItemNotFound", "The specified object was not found in the store."))
			return
		}
		writeJSON(w, 200, map[string]any{"id": "x", "internetMessageHeaders": []any{}})
	})

	a := newTestAdapter(t, f, "test-token")
	ctx := context.Background()
	opts := provider.SyncOptions{BatchSize: 10}

	// Step 1: folders, then inbox page 1 and empty rounds for other folders.
	s1 := &recSink{}
	res, err := a.Sync(ctx, nil, s1, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(s1.events) == 0 || s1.events[0].Kind != "folders" {
		t.Fatalf("first event must be folders, got %+v", s1.events)
	}
	folders := s1.events[0].Folders
	byID := map[string]provider.Folder{}
	for _, fo := range folders {
		byID[fo.RemoteID] = fo
	}
	for _, skipped := range []string{"outbox-id", "convhist-id", "syncissues-id"} {
		if _, ok := byID[skipped]; ok {
			t.Errorf("folder %s should be skipped", skipped)
		}
	}
	wantRoles := map[string]provider.FolderRole{
		"inbox-id": provider.RoleInbox, "sent-id": provider.RoleSent, "drafts-id": provider.RoleDrafts,
		"archive-id": provider.RoleArchive, "trash-id": provider.RoleTrash, "junk-id": provider.RoleSpam,
		"clients-id": provider.RoleCustom, "acme-id": provider.RoleCustom,
	}
	for id, role := range wantRoles {
		if byID[id].Role != role {
			t.Errorf("folder %s role = %q, want %q", id, byID[id].Role, role)
		}
	}
	if acme := byID["acme-id"]; acme.Path != "Clients/Acme" || acme.ParentRemoteID != "clients-id" || acme.Name != "Acme" || acme.Total != 2 {
		t.Errorf("child folder = %+v", acme)
	}
	if in := byID["inbox-id"]; in.ParentRemoteID != "" || in.Path != "Inbox" || in.Unread != 2 || !in.Selectable {
		t.Errorf("inbox = %+v", in)
	}
	if folders[0].RemoteID != "inbox-id" {
		t.Errorf("inbox should be first, got %s", folders[0].RemoteID)
	}
	up := s1.upserts()
	if len(up) != 2 || up[0].Ref.RemoteID != "AAMkAGI2-msg1" || up[1].Ref.RemoteID != "AAMkAGI2-msg2" {
		t.Fatalf("step 1 upserts = %+v", up)
	}
	m := up[0]
	if m.Ref.FolderRemoteID != "" || len(m.FolderRemoteIDs) != 1 || m.FolderRemoteIDs[0] != "inbox-id" {
		t.Errorf("ref/folders = %+v %v", m.Ref, m.FolderRemoteIDs)
	}
	if m.MessageID != "AAMkAGI2-msg1@mail.example.com" || m.ProviderThreadID != "AAQkADAwATM0MDAAMS1-conv-Newest" ||
		m.From == nil || m.From.Email != "alice@example.com" || len(m.To) != 1 || !m.Flagged || m.Seen ||
		!m.HasAttachments || len(m.Keywords) != 1 || m.Snippet != "Preview of Newest" || m.Subject != "Newest" {
		t.Errorf("mapped message = %+v", m)
	}
	if !m.Date.Before(m.ReceivedAt) {
		t.Errorf("Date should be sentDateTime: %v vs %v", m.Date, m.ReceivedAt)
	}
	if m.Headers.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || m.Headers.Get("Received") != "" {
		t.Errorf("headers = %v", m.Headers)
	}
	if m.InReplyTo != "parent@mail.example.com" || len(m.References) != 2 || m.References[0] != "root@mail.example.com" {
		t.Errorf("threading headers = %q %v", m.InReplyTo, m.References)
	}
	if !res.More || res.Progress <= 0 || res.Progress >= 1 {
		t.Errorf("step 1 result more=%v progress=%v", res.More, res.Progress)
	}
	var st syncState
	if err := json.Unmarshal(res.State, &st); err != nil {
		t.Fatalf("state is not JSON: %v", err)
	}
	if fs := st.Folders["inbox-id"]; fs == nil || !strings.Contains(fs.Next, "$skiptoken=p2") || fs.Backfilled {
		t.Fatalf("inbox state after step 1 = %+v", fs)
	}
	// Enrichment batch must not include the 90-day-old message (not fetched yet anyway).
	for _, r := range f.find(http.MethodGet, "/me/messages/") {
		if !r.InBatch {
			t.Errorf("message GET outside $batch: %s", r.Path)
		}
	}

	// Step 2: inbox page 2 → deltaLink; everything backfilled.
	f.reset()
	s2 := &recSink{}
	res, err = a.Sync(ctx, res.State, s2, opts)
	if err != nil {
		t.Fatal(err)
	}
	if s2.count("folders") != 0 {
		t.Errorf("folders re-listed within refresh interval")
	}
	up = s2.upserts()
	if len(up) != 1 || up[0].Ref.RemoteID != "AAMkAGI2-msg3" {
		t.Fatalf("step 2 upserts = %+v", up)
	}
	if up[0].Headers != nil {
		t.Errorf("old backfilled message should not be enriched: %v", up[0].Headers)
	}
	if res.More || res.Progress != 1 {
		t.Errorf("step 2 more=%v progress=%v", res.More, res.Progress)
	}
	if err := json.Unmarshal(res.State, &st); err != nil {
		t.Fatal(err)
	}
	if fs := st.Folders["inbox-id"]; !fs.Backfilled || !strings.Contains(fs.Delta, "$deltatoken=d1") || fs.Next != "" {
		t.Fatalf("inbox state after step 2 = %+v", fs)
	}

	// Step 3: incremental. msg4 new, msg2 changed, msg3 deleted, msg1 moved to archive.
	f.reset()
	s3 := &recSink{}
	res, err = a.Sync(ctx, res.State, s3, opts)
	if err != nil {
		t.Fatal(err)
	}
	if d := s3.deletes(); len(d) != 1 || d[0] != "AAMkAGI2-msg3" {
		t.Fatalf("deletes = %v (moved message must not be deleted)", d)
	}
	got := map[string]provider.Message{}
	for _, m := range s3.upserts() {
		got[m.Ref.RemoteID] = m
	}
	if m, ok := got["AAMkAGI2-msg4"]; !ok || m.FolderRemoteIDs[0] != "inbox-id" || m.Seen {
		t.Errorf("new message = %+v", m)
	}
	if m, ok := got["AAMkAGI2-msg2"]; !ok || !m.Seen {
		t.Errorf("changed message = %+v", m)
	}
	if m, ok := got["AAMkAGI2-msg1"]; !ok || m.FolderRemoteIDs[0] != "archive-id" {
		t.Errorf("moved message = %+v", m)
	}
	if res.More || res.Progress != 1 {
		t.Errorf("step 3 more=%v progress=%v", res.More, res.Progress)
	}
	if !strings.Contains(string(res.State), "deltatoken=d2") {
		t.Errorf("state lacks new deltaLink: %s", res.State)
	}
	if inboxRound != 1 {
		t.Errorf("inbox incremental rounds = %d", inboxRound)
	}

	// Step 4 with opts.Folders: only inbox is queried.
	f.reset()
	s4 := &recSink{}
	if _, err := a.Sync(ctx, res.State, s4, provider.SyncOptions{Folders: []string{"inbox-id"}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.requests() {
		if strings.Contains(r.Path, "/messages/delta") && !strings.Contains(r.Path, "inbox-id") {
			t.Errorf("opts.Folders ignored: %s", r.Path)
		}
	}
}

func TestBackfillBeforeFilter(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f)
	var filter string
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		filter = r.URL.Query().Get("$filter")
		writeJSON(w, 200, deltaResp(f, []any{}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=x"))
	})
	a := newTestAdapter(t, f, "test-token")
	before := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if _, err := a.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{BackfillBefore: before}); err != nil {
		t.Fatal(err)
	}
	if filter != "receivedDateTime ge 2026-09-01T00:00:00Z" {
		t.Errorf("$filter = %q", filter)
	}
}

func TestDeltaResetRestartsFolder(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f)
	initial := 0
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Query().Get("$deltatoken") == "expired" {
			writeJSON(w, http.StatusGone, graphErr("SyncStateNotFound", "The sync state generation is not found."))
			return
		}
		initial++
		writeJSON(w, 200, deltaResp(f, []any{gmsg("AAMk-r1", "inbox-id", "Again", testNow.Add(-time.Hour), true)}, "",
			"/me/mailFolders/inbox-id/messages/delta?$deltatoken=fresh"))
	})
	f.handlePrefix(http.MethodGet, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{"internetMessageHeaders": []any{}})
	})
	a := newTestAdapter(t, f, "test-token")
	state := `{"v":1,"foldersAt":"` + testNow.Format(time.RFC3339) + `","folders":{"inbox-id":{"role":"inbox","backfilled":true,"total":1,` +
		`"delta":"` + f.base() + `/me/mailFolders/inbox-id/messages/delta?$deltatoken=expired"}}}`
	sink := &recSink{}
	res, err := a.Sync(context.Background(), []byte(state), sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if initial != 1 {
		t.Fatalf("folder delta not restarted in the same step (initial rounds = %d)", initial)
	}
	if len(sink.deletes()) != 0 || sink.count("reset") != 0 {
		t.Fatalf("restart must not delete/reset: %+v", sink.events)
	}
	if up := sink.upserts(); len(up) != 1 || up[0].Ref.RemoteID != "AAMk-r1" {
		t.Fatalf("upserts = %+v", up)
	}
	if !strings.Contains(string(res.State), "deltatoken=fresh") || res.More {
		t.Fatalf("state after restart = %s more=%v", res.State, res.More)
	}
}

func TestRateLimit(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	f.handlePrefix(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("Retry-After", "120")
		writeJSON(w, http.StatusTooManyRequests, graphErr("ApplicationThrottled", "Application is over its MailboxConcurrency limit."))
	})
	a := newTestAdapter(t, f, "test-token")
	_, err := a.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{})
	d, ok := provider.RetryAfter(err)
	if !ok || d != 120*time.Second {
		t.Fatalf("want RateLimitError(120s), got %v", err)
	}

	// Inside $batch: a throttled item yields a RateLimitError for the op.
	f.handlePrefix(http.MethodPatch, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("Retry-After", "90")
		writeJSON(w, http.StatusTooManyRequests, graphErr("TooManyRequests", "Too many requests"))
	})
	_, err = a.Apply(context.Background(), provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "m1"}}})
	if d, ok := provider.RetryAfter(err); !ok || d != 90*time.Second {
		t.Fatalf("batch: want RateLimitError(90s), got %v", err)
	}

	// 403 with a throttling code is a rate limit, not an auth error.
	f.handle(http.MethodGet, "/me/mailFolders/inbox", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, http.StatusForbidden, graphErr("ErrorExceededMessageLimit-Throttled", "throttled"))
	})
	if err := a.Check(context.Background()); provider.IsAuthError(err) {
		t.Fatalf("throttling 403 mapped to auth error: %v", err)
	} else if _, ok := provider.RetryAfter(err); !ok {
		t.Fatalf("throttling 403: want RateLimitError, got %v", err)
	}
}

func TestBatchRetriesShortThrottle(t *testing.T) {
	f := newFakeGraph(t)
	calls := 0
	f.handlePrefix(http.MethodPatch, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			writeJSON(w, http.StatusTooManyRequests, graphErr("ApplicationThrottled", "MailboxConcurrency"))
			return
		}
		writeJSON(w, 200, map[string]any{"id": "m1"})
	})
	a := newTestAdapter(t, f, "test-token")
	if _, err := a.Apply(context.Background(), provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "m1"}}}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
}

type itemReq struct {
	Method string
	URL    string
	Body   json.RawMessage
}

// batchItems decodes the items of recorded $batch calls.
func batchItems(t *testing.T, f *fakeGraph) []itemReq {
	t.Helper()
	var out []itemReq
	for _, r := range f.find(http.MethodPost, "/$batch") {
		var in struct {
			Requests []itemReq `json:"requests"`
		}
		if err := json.Unmarshal(r.Body, &in); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Prefer, `IdType="ImmutableId"`) {
			t.Errorf("$batch Prefer = %q", r.Prefer)
		}
		out = append(out, in.Requests...)
	}
	return out
}

func TestApplyRequestShapes(t *testing.T) {
	f := newFakeGraph(t)
	cats := map[string][]string{"m1": {"Work"}, "m2": {}}
	f.handlePrefix(http.MethodPatch, "/me/messages/", func(w http.ResponseWriter, r *http.Request, body []byte) {
		id := strings.TrimPrefix(r.URL.Path, "/v1.0/me/messages/")
		if id == "gone" {
			writeJSON(w, 404, graphErr("ErrorItemNotFound", "not found"))
			return
		}
		var b struct {
			Categories []string `json:"categories"`
		}
		json.Unmarshal(body, &b)
		if b.Categories != nil {
			cats[id] = b.Categories
		}
		writeJSON(w, 200, map[string]any{"id": id})
	})
	f.handlePrefix(http.MethodGet, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		id := strings.TrimPrefix(r.URL.Path, "/v1.0/me/messages/")
		writeJSON(w, 200, map[string]any{"id": id, "categories": cats[id]})
	})
	f.handlePrefix(http.MethodPost, "/me/messages/", func(w http.ResponseWriter, r *http.Request, body []byte) {
		p := strings.TrimPrefix(r.URL.Path, "/v1.0/me/messages/")
		id, action, _ := strings.Cut(p, "/")
		switch action {
		case "move":
			newID := id
			if id == "m2" {
				newID = "m2-new"
			}
			writeJSON(w, 201, map[string]any{"id": newID, "parentFolderId": "dest"})
		case "permanentDelete":
			if id == "gone" {
				writeJSON(w, 404, graphErr("ErrorItemNotFound", "not found"))
				return
			}
			w.WriteHeader(204)
		default:
			writeJSON(w, 400, graphErr("BadRequest", "unknown"))
		}
	})
	a := newTestAdapter(t, f, "test-token")
	ctx := context.Background()
	refs := []provider.MessageRef{{RemoteID: "m1"}, {RemoteID: "m2"}}

	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: refs}); err != nil {
		t.Fatal(err)
	}
	items := batchItems(t, f)
	if len(items) != 2 || items[0].Method != "PATCH" || items[0].URL != "/me/messages/m1" || string(items[0].Body) != `{"isRead":true}` {
		t.Fatalf("set_seen items = %+v", items)
	}

	f.reset()
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetFlagged, Value: true, Refs: refs[:1]}); err != nil {
		t.Fatal(err)
	}
	if items := batchItems(t, f); len(items) != 1 || string(items[0].Body) != `{"flag":{"flagStatus":"flagged"}}` {
		t.Fatalf("set_flagged items = %+v", items)
	}

	moves := map[provider.OpKind]string{
		provider.OpArchive: "archive", provider.OpTrash: "deleteditems", provider.OpSpam: "junkemail",
		provider.OpNotSpam: "inbox", provider.OpMoveToInbox: "inbox",
	}
	for kind, dest := range moves {
		f.reset()
		res, err := a.Apply(ctx, provider.Operation{Kind: kind, Refs: refs})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		items := batchItems(t, f)
		if len(items) != 2 || items[1].Method != "POST" || items[1].URL != "/me/messages/m2/move" ||
			string(items[1].Body) != `{"destinationId":"`+dest+`"}` {
			t.Fatalf("%s items = %+v", kind, items)
		}
		if len(res.Moved) != 1 || res.Moved[refs[1].Key()].RemoteID != "m2-new" {
			t.Fatalf("%s moved = %+v", kind, res.Moved)
		}
	}
	f.reset()
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpMove, TargetFolderRemoteID: "clients-id", Refs: refs[:1]}); err != nil {
		t.Fatal(err)
	}
	if items := batchItems(t, f); string(items[0].Body) != `{"destinationId":"clients-id"}` {
		t.Fatalf("move items = %+v", items)
	}

	// Keywords: GET categories, then PATCH only what changes.
	f.reset()
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddKeyword, Keyword: "Work", Refs: refs}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cats["m2"], ","); got != "Work" {
		t.Fatalf("m2 categories = %q", got)
	}
	patches := 0
	for _, it := range batchItems(t, f) {
		if it.Method == "PATCH" {
			patches++
			if it.URL != "/me/messages/m2" || string(it.Body) != `{"categories":["Work"]}` {
				t.Errorf("keyword patch = %+v", it)
			}
		}
	}
	if patches != 1 {
		t.Fatalf("keyword patches = %d (m1 already had the category)", patches)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpRemoveKeyword, Keyword: "work", Refs: refs[:1]}); err != nil {
		t.Fatal(err)
	}
	if len(cats["m1"]) != 0 {
		t.Fatalf("m1 categories = %v", cats["m1"])
	}

	// Permanent delete; an already-gone message is fine.
	f.reset()
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpDelete, Refs: []provider.MessageRef{{RemoteID: "m1"}, {RemoteID: "gone"}}}); err != nil {
		t.Fatal(err)
	}
	if items := batchItems(t, f); len(items) != 2 || items[0].Method != "POST" || items[0].URL != "/me/messages/m1/permanentDelete" {
		t.Fatalf("delete items = %+v", items)
	}

	// Unsupported and permanent outcomes.
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetAnswered, Value: true, Refs: refs}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("set_answered: %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddLabel, TargetFolderRemoteID: "x", Refs: refs}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("add_label: %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "gone"}}}); !provider.IsPermanent(err) {
		t.Fatalf("all-missing op: want PermanentError, got %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "m1"}, {RemoteID: "gone"}}}); err != nil {
		t.Fatalf("partially missing op should succeed: %v", err)
	}
}

func TestApplyBatchesOf20(t *testing.T) {
	f := newFakeGraph(t)
	f.handlePrefix(http.MethodPatch, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{})
	})
	a := newTestAdapter(t, f, "test-token")
	var refs []provider.MessageRef
	for i := 0; i < 45; i++ {
		refs = append(refs, provider.MessageRef{RemoteID: "m" + string(rune('a'+i%26)) + string(rune('a'+i/26))})
	}
	if _, err := a.Apply(context.Background(), provider.Operation{Kind: provider.OpSetSeen, Refs: refs}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.find(http.MethodPost, "/$batch")); n != 3 {
		t.Fatalf("$batch calls = %d, want 3", n)
	}
	if n := len(batchItems(t, f)); n != 45 {
		t.Fatalf("items = %d", n)
	}
}

func TestSendMIME(t *testing.T) {
	f := newFakeGraph(t)
	var got []byte
	var ctype string
	f.handle(http.MethodPost, "/me/sendMail", func(w http.ResponseWriter, r *http.Request, body []byte) {
		got, ctype = body, r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusAccepted)
	})
	a := newTestAdapter(t, f, "test-token")
	raw := "From: You <you@contoso.com>\r\nTo: Bob <bob@example.com>\r\nCc: carol@example.com\r\nSubject: Hi\r\n" +
		"Message-ID: <abc@contoso.com>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello Bob\r\n"
	res, err := a.Send(context.Background(), provider.OutgoingMessage{
		From:       provider.Address{Email: "you@contoso.com"},
		Recipients: []string{"bob@example.com", "Carol@example.com", "secret@example.org"},
		Raw:        []byte(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref != nil {
		t.Errorf("unexpected ref %+v", res.Ref)
	}
	if !strings.HasPrefix(ctype, "text/plain") {
		t.Errorf("content type = %q", ctype)
	}
	dec, err := base64.StdEncoding.DecodeString(string(got))
	if err != nil {
		t.Fatalf("body is not base64: %v", err)
	}
	if !bytes.HasPrefix(dec, []byte("Bcc: <secret@example.org>\r\n")) || !bytes.HasSuffix(dec, []byte(raw)) {
		t.Fatalf("decoded MIME = %q", dec)
	}

	// No hidden recipients: MIME unchanged.
	if _, err := a.Send(context.Background(), provider.OutgoingMessage{Recipients: []string{"bob@example.com"}, Raw: []byte(raw)}); err != nil {
		t.Fatal(err)
	}
	dec, _ = base64.StdEncoding.DecodeString(string(got))
	if string(dec) != raw {
		t.Fatalf("MIME modified without Bcc: %q", dec)
	}
}

func TestFetchRawAndCreateFolder(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	const mime = "From: a@example.com\r\nSubject: raw\r\n\r\nbody\r\n"
	f.handle(http.MethodGet, "/me/messages/AAMk-raw/$value", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte(mime))
	})
	var created []string
	f.handle(http.MethodPost, "/me/mailFolders/clients-id/childFolders", func(w http.ResponseWriter, r *http.Request, body []byte) {
		created = append(created, string(body))
		writeJSON(w, 201, folderJSON("new-child-id", "Globex", "clients-id", 0, 0, 0))
	})
	f.handle(http.MethodPost, "/me/mailFolders", func(w http.ResponseWriter, r *http.Request, body []byte) {
		created = append(created, string(body))
		writeJSON(w, 201, folderJSON("new-top-id", "Receipts", "root-id", 0, 0, 0))
	})
	a := newTestAdapter(t, f, "test-token")
	ctx := context.Background()
	raw, err := a.FetchRaw(ctx, provider.MessageRef{RemoteID: "AAMk-raw"})
	if err != nil || string(raw) != mime {
		t.Fatalf("FetchRaw = %q, %v", raw, err)
	}
	if _, err := a.FetchRaw(ctx, provider.MessageRef{RemoteID: "missing"}); !provider.IsPermanent(err) {
		t.Fatalf("missing message: want PermanentError, got %v", err)
	}
	fo, err := a.CreateFolder(ctx, "Globex", "clients-id")
	if err != nil {
		t.Fatal(err)
	}
	if fo.RemoteID != "new-child-id" || fo.Path != "Clients/Globex" || fo.ParentRemoteID != "clients-id" || fo.Role != provider.RoleCustom {
		t.Fatalf("child folder = %+v", fo)
	}
	fo, err = a.CreateFolder(ctx, "Receipts", "")
	if err != nil {
		t.Fatal(err)
	}
	if fo.RemoteID != "new-top-id" || fo.Path != "Receipts" || fo.ParentRemoteID != "" {
		t.Fatalf("top folder = %+v", fo)
	}
	if len(created) != 2 || created[0] != `{"displayName":"Globex"}` {
		t.Fatalf("create bodies = %v", created)
	}
}

type failingTokenSource struct{}

func (failingTokenSource) Token() (*oauth2.Token, error) {
	return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant", Response: &http.Response{StatusCode: 400}}
}

func TestAuthErrors(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	ctx := context.Background()

	bad := newTestAdapter(t, f, "wrong-token")
	if err := bad.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("401: want AuthError, got %v", err)
	}
	if _, err := bad.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); !provider.IsAuthError(err) {
		t.Fatalf("Sync 401: want AuthError, got %v", err)
	}

	good := newTestAdapter(t, f, "test-token")
	if err := good.Check(ctx); err != nil {
		t.Fatalf("Check: %v", err)
	}
	f.handle(http.MethodGet, "/me/mailFolders/inbox", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, http.StatusForbidden, graphErr("ErrorAccessDenied", "Access is denied. Check credentials and try again."))
	})
	if err := good.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("403: want AuthError, got %v", err)
	}

	a, _ := newAdapter(provider.Config{Kind: provider.KindMicrosoft, Creds: provider.Credentials{OAuth: failingTokenSource{}},
		HTTPClient: f.srv.Client()}, f.base())
	if err := a.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("revoked refresh token: want AuthError, got %v", err)
	}
	if strings.Contains(a.Check(ctx).Error(), "wrong-token") {
		t.Fatal("token leaked into error")
	}
}

func TestStateLinkMustStayOnGraph(t *testing.T) {
	f := newFakeGraph(t)
	a := newTestAdapter(t, f, "test-token")
	evil := httpGuard(t)
	state := `{"v":1,"foldersAt":"` + testNow.Format(time.RFC3339) + `","folders":{"inbox-id":{"backfilled":true,` +
		`"delta":"` + evil + `/v1.0/me/mailFolders/inbox-id/messages/delta?$deltatoken=x"}}}`
	_, err := a.Sync(context.Background(), []byte(state), &recSink{}, provider.SyncOptions{})
	if err == nil {
		t.Fatal("expected error for off-origin delta link")
	}
}

// httpGuard returns the URL of a server that fails the test if contacted.
func httpGuard(t *testing.T) string {
	g := newFakeGraph(t)
	g.handlePrefix(http.MethodGet, "/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Errorf("token sent to foreign host: %s", r.URL)
	})
	u, _ := url.Parse(g.srv.URL)
	return "http://" + u.Host
}

func TestHelpers(t *testing.T) {
	if got := msgIDs("<a@b> <c@d>\r\n <e@f>"); strings.Join(got, ",") != "a@b,c@d,e@f" {
		t.Errorf("msgIDs = %v", got)
	}
	if got := msgIDs("bare@id"); len(got) != 1 || got[0] != "bare@id" {
		t.Errorf("msgIDs bare = %v", got)
	}
	if got := preferHeader("odata.maxpagesize=50"); got != `IdType="ImmutableId", odata.maxpagesize=50` {
		t.Errorf("prefer = %q", got)
	}
	raw := []byte("To: =?utf-8?q?B=C3=B6b?= <bob@example.com>\r\n\r\nx")
	out := addBcc(raw, []string{"bob@example.com", "x@example.com", "x@example.com"})
	if !bytes.HasPrefix(out, []byte("Bcc: <x@example.com>\r\nTo:")) {
		t.Errorf("addBcc = %q", out)
	}
	if next, changed := editCategories([]string{"A", "B"}, "a", false); !changed || len(next) != 1 || next[0] != "B" {
		t.Errorf("editCategories remove = %v %v", next, changed)
	}
}

// An object-specific refusal must not disable the entire mailbox. Graph can
// reject a move to Deleted Items or a permanent delete with this exact 403.
func TestCannotDeleteObjectIsPermanent(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind provider.OpKind
		path string
	}{
		{"trash", provider.OpTrash, "/me/messages/refused/move"},
		{"delete", provider.OpDelete, "/me/messages/refused/permanentDelete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeGraph(t)
			installFolders(f)
			f.handle(http.MethodPost, tc.path, func(w http.ResponseWriter, r *http.Request, _ []byte) {
				writeJSON(w, http.StatusForbidden, graphErr("ErrorCannotDeleteObject", "Object cannot be deleted."))
			})
			a := newTestAdapter(t, f, "test-token")
			ctx := context.Background()
			_, err := a.Apply(ctx, provider.Operation{Kind: tc.kind, Refs: []provider.MessageRef{{RemoteID: "refused"}}})
			if !provider.IsPermanent(err) || provider.IsAuthError(err) {
				t.Fatalf("object-specific refusal: want PermanentError, not AuthError, got %v", err)
			}
			if !strings.Contains(err.Error(), "ErrorCannotDeleteObject") {
				t.Fatalf("provider error code lost: %v", err)
			}
			if err := a.Check(ctx); err != nil {
				t.Fatalf("mailbox authentication should still work: %v", err)
			}
		})
	}
}
