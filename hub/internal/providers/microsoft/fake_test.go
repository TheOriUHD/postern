package microsoft

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// recorded is one request seen by the fake (top-level or inside $batch).
type recorded struct {
	Method  string
	Path    string
	Query   string
	Prefer  string
	Auth    string
	CType   string
	Body    []byte
	InBatch bool
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, body []byte)

// fakeGraph is an httptest Graph endpoint with exact and prefix routes. It
// executes JSON $batch requests by dispatching each item to the same routes.
type fakeGraph struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	exact  map[string]handlerFunc
	prefix []struct {
		key string
		h   handlerFunc
	}
	reqs  []recorded
	token string
}

func newFakeGraph(t *testing.T) *fakeGraph {
	f := &fakeGraph{t: t, exact: map[string]handlerFunc{}, token: "test-token"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// base is the Graph v1.0 root URL of the fake.
func (f *fakeGraph) base() string { return f.srv.URL + "/v1.0" }

func (f *fakeGraph) handle(method, path string, h handlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exact[method+" "+path] = h
}

func (f *fakeGraph) handlePrefix(method, prefix string, h handlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefix = append(f.prefix, struct {
		key string
		h   handlerFunc
	}{method + " " + prefix, h})
}

func (f *fakeGraph) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

func (f *fakeGraph) reset() {
	f.mu.Lock()
	f.reqs = nil
	f.mu.Unlock()
}

// find returns recorded requests matching method and path prefix.
func (f *fakeGraph) find(method, pathPrefix string) []recorded {
	var out []recorded
	for _, r := range f.requests() {
		if r.Method == method && strings.HasPrefix(r.Path, pathPrefix) {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeGraph) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/v1.0")
	inBatch := r.Header.Get("X-Fake-Batch") == "1"
	f.mu.Lock()
	f.reqs = append(f.reqs, recorded{
		Method: r.Method, Path: path, Query: r.URL.RawQuery, Prefer: r.Header.Get("Prefer"),
		Auth: r.Header.Get("Authorization"), CType: r.Header.Get("Content-Type"), Body: body, InBatch: inBatch,
	})
	f.mu.Unlock()

	if !inBatch && r.Header.Get("Authorization") != "Bearer "+f.token {
		writeJSON(w, http.StatusUnauthorized, graphErr("InvalidAuthenticationToken", "Access token validation failure."))
		return
	}
	if !inBatch && !strings.Contains(r.Header.Get("Prefer"), `IdType="ImmutableId"`) {
		f.t.Errorf("%s %s: missing ImmutableId Prefer header: %q", r.Method, path, r.Header.Get("Prefer"))
	}
	if r.Method == http.MethodPost && path == "/$batch" {
		f.serveBatch(w, body)
		return
	}
	key := r.Method + " " + path
	f.mu.Lock()
	h := f.exact[key]
	if h == nil {
		for _, p := range f.prefix {
			if strings.HasPrefix(key, p.key) {
				h = p.h
				break
			}
		}
	}
	f.mu.Unlock()
	if h == nil {
		writeJSON(w, http.StatusNotFound, graphErr("ErrorItemNotFound", "The specified object was not found in the store."))
		return
	}
	h(w, r, body)
}

func (f *fakeGraph) serveBatch(w http.ResponseWriter, body []byte) {
	var in struct {
		Requests []struct {
			ID      string            `json:"id"`
			Method  string            `json:"method"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			Body    json.RawMessage   `json:"body"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, graphErr("BadRequest", "invalid batch"))
		return
	}
	if len(in.Requests) > 20 {
		f.t.Errorf("$batch with %d requests (limit 20)", len(in.Requests))
	}
	type resp struct {
		ID      string            `json:"id"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers,omitempty"`
		Body    json.RawMessage   `json:"body,omitempty"`
	}
	out := struct {
		Responses []resp `json:"responses"`
	}{}
	for _, item := range in.Requests {
		if !strings.Contains(item.Headers["Prefer"], `IdType="ImmutableId"`) {
			f.t.Errorf("batch item %s %s: missing ImmutableId Prefer header", item.Method, item.URL)
		}
		var rb io.Reader
		if len(item.Body) > 0 && string(item.Body) != "null" {
			rb = bytes.NewReader(item.Body)
		}
		req := httptest.NewRequest(item.Method, "/v1.0"+item.URL, rb)
		for k, v := range item.Headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("X-Fake-Batch", "1")
		rec := httptest.NewRecorder()
		f.serve(rec, req)
		r := resp{ID: item.ID, Status: rec.Code, Headers: map[string]string{}}
		for k := range rec.Header() {
			r.Headers[k] = rec.Header().Get(k)
		}
		b := rec.Body.Bytes()
		if len(b) > 0 {
			if json.Valid(b) {
				r.Body = b
			} else {
				enc, _ := json.Marshal(base64.StdEncoding.EncodeToString(b))
				r.Body = enc
			}
		}
		out.Responses = append(out.Responses, r)
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	switch b := v.(type) {
	case string:
		io.WriteString(w, b)
	case []byte:
		w.Write(b)
	default:
		json.NewEncoder(w).Encode(v)
	}
}

func graphErr(code, msg string) map[string]any {
	return map[string]any{"error": map[string]any{"code": code, "message": msg,
		"innerError": map[string]any{"date": "2026-11-08T12:00:00", "request-id": "9f2c1b7e-0000-4000-8000-000000000000"}}}
}

// --- recording sink --------------------------------------------------------

type event struct {
	Kind    string
	Folders []provider.Folder
	Msgs    []provider.Message
	Flags   []provider.FlagUpdate
	Refs    []provider.MessageRef
	Folder  string
}

type recSink struct {
	events []event
}

func (s *recSink) Folders(ctx context.Context, folders []provider.Folder, complete bool) error {
	if !complete {
		return fmt.Errorf("expected complete folder list")
	}
	s.events = append(s.events, event{Kind: "folders", Folders: folders})
	return nil
}
func (s *recSink) Upsert(ctx context.Context, msgs []provider.Message) error {
	s.events = append(s.events, event{Kind: "upsert", Msgs: append([]provider.Message(nil), msgs...)})
	return nil
}
func (s *recSink) Flags(ctx context.Context, u []provider.FlagUpdate) error {
	s.events = append(s.events, event{Kind: "flags", Flags: u})
	return nil
}
func (s *recSink) Delete(ctx context.Context, refs []provider.MessageRef) error {
	s.events = append(s.events, event{Kind: "delete", Refs: refs})
	return nil
}
func (s *recSink) ResetFolder(ctx context.Context, id string) error {
	s.events = append(s.events, event{Kind: "reset", Folder: id})
	return nil
}

func (s *recSink) upserts() []provider.Message {
	var out []provider.Message
	for _, e := range s.events {
		if e.Kind == "upsert" {
			out = append(out, e.Msgs...)
		}
	}
	return out
}

func (s *recSink) deletes() []string {
	var out []string
	for _, e := range s.events {
		if e.Kind == "delete" {
			for _, r := range e.Refs {
				out = append(out, r.RemoteID)
			}
		}
	}
	return out
}

func (s *recSink) count(kind string) int {
	n := 0
	for _, e := range s.events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// --- adapter helpers ---------------------------------------------------------

var testNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

func newTestAdapter(t *testing.T, f *fakeGraph, token string) *Adapter {
	t.Helper()
	a, err := newAdapter(provider.Config{
		Kind:       provider.KindMicrosoft,
		Email:      "you@contoso.com",
		Creds:      provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})},
		HTTPClient: f.srv.Client(),
		Now:        func() time.Time { return testNow },
	}, f.base())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// --- fixtures ----------------------------------------------------------------

// gmsg builds a realistic Graph message object.
func gmsg(id, folder, subject string, received time.Time, read bool) map[string]any {
	return map[string]any{
		"@odata.type":       "#microsoft.graph.message",
		"@odata.etag":       `W/"CQAAABYAAAAiIsqMbYjsT5e/T7KzowPTAAAJ` + id + `"`,
		"id":                id,
		"receivedDateTime":  received.UTC().Format(time.RFC3339),
		"sentDateTime":      received.Add(-3 * time.Second).UTC().Format(time.RFC3339),
		"hasAttachments":    false,
		"internetMessageId": "<" + id + "@mail.example.com>",
		"subject":           subject,
		"bodyPreview":       "Preview of " + subject,
		"conversationId":    "AAQkADAwATM0MDAAMS1-conv-" + subject,
		"isRead":            read,
		"isDraft":           false,
		"parentFolderId":    folder,
		"categories":        []string{},
		"flag":              map[string]any{"flagStatus": "notFlagged"},
		"from":              map[string]any{"emailAddress": map[string]any{"name": "Alice Example", "address": "alice@example.com"}},
		"sender":            map[string]any{"emailAddress": map[string]any{"name": "Alice Example", "address": "alice@example.com"}},
		"toRecipients":      []any{map[string]any{"emailAddress": map[string]any{"name": "You", "address": "you@contoso.com"}}},
		"ccRecipients":      []any{},
		"bccRecipients":     []any{},
		"replyTo":           []any{},
	}
}

func deltaResp(f *fakeGraph, value []any, next, delta string) map[string]any {
	m := map[string]any{
		"@odata.context": "https://graph.microsoft.com/v1.0/$metadata#Collection(message)",
		"value":          value,
	}
	if next != "" {
		m["@odata.nextLink"] = f.base() + next
	}
	if delta != "" {
		m["@odata.deltaLink"] = f.base() + delta
	}
	return m
}

func folderJSON(id, name, parent string, children, total, unread int) map[string]any {
	return map[string]any{
		"id": id, "displayName": name, "parentFolderId": parent, "childFolderCount": children,
		"unreadItemCount": unread, "totalItemCount": total, "sizeInBytes": 1024, "isHidden": false,
	}
}

// installFolders sets up well-known resolution and the folder tree:
//
//	Inbox, Sent Items, Drafts, Archive, Deleted Items, Junk Email, Outbox,
//	Conversation History (+Team Chat), Sync Issues (+Conflicts),
//	Clients (+Acme)
func installFolders(f *fakeGraph) {
	wk := map[string]string{
		"inbox": "inbox-id", "sentitems": "sent-id", "drafts": "drafts-id", "archive": "archive-id",
		"deleteditems": "trash-id", "junkemail": "junk-id", "outbox": "outbox-id",
		"conversationhistory": "convhist-id", "syncissues": "syncissues-id", "msgfolderroot": "root-id",
	}
	for name, id := range wk {
		id := id
		f.handle(http.MethodGet, "/me/mailFolders/"+name, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			writeJSON(w, 200, map[string]any{"@odata.context": "https://graph.microsoft.com/v1.0/$metadata#users('x')/mailFolders(id)/$entity", "id": id})
		})
	}
	f.handle(http.MethodGet, "/me/mailFolders", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Query().Get("$skiptoken") == "page2" {
			writeJSON(w, 200, map[string]any{"value": []any{
				folderJSON("outbox-id", "Outbox", "root-id", 0, 0, 0),
				folderJSON("convhist-id", "Conversation History", "root-id", 1, 0, 0),
				folderJSON("syncissues-id", "Sync Issues", "root-id", 1, 0, 0),
				folderJSON("clients-id", "Clients", "root-id", 1, 4, 1),
			}})
			return
		}
		writeJSON(w, 200, map[string]any{
			"@odata.context": "https://graph.microsoft.com/v1.0/$metadata#users('x')/mailFolders",
			"value": []any{
				folderJSON("archive-id", "Archive", "root-id", 0, 10, 0),
				folderJSON("trash-id", "Deleted Items", "root-id", 0, 2, 0),
				folderJSON("drafts-id", "Drafts", "root-id", 0, 1, 0),
				folderJSON("inbox-id", "Inbox", "root-id", 0, 3, 2),
				folderJSON("junk-id", "Junk Email", "root-id", 0, 0, 0),
				folderJSON("sent-id", "Sent Items", "root-id", 0, 5, 0),
			},
			"@odata.nextLink": f.base() + "/me/mailFolders?$top=250&$skiptoken=page2",
		})
	})
	f.handle(http.MethodGet, "/me/mailFolders/clients-id/childFolders", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{"value": []any{folderJSON("acme-id", "Acme", "clients-id", 0, 2, 0)}})
	})
	for _, id := range []string{"convhist-id", "syncissues-id"} {
		f.handle(http.MethodGet, "/me/mailFolders/"+id+"/childFolders", func(w http.ResponseWriter, r *http.Request, _ []byte) {
			f.t.Errorf("listed children of skipped folder %s", r.URL.Path)
			writeJSON(w, 200, map[string]any{"value": []any{}})
		})
	}
}

// installEmptyDeltas makes every folder except those in skip return an empty
// initial round with a deltaLink, and an empty incremental round after.
func installEmptyDeltas(f *fakeGraph, skip ...string) {
	sk := map[string]bool{}
	for _, s := range skip {
		sk[s] = true
	}
	for _, id := range []string{"sent-id", "drafts-id", "archive-id", "trash-id", "junk-id", "clients-id", "acme-id"} {
		if sk[id] {
			continue
		}
		id := id
		f.handle(http.MethodGet, "/me/mailFolders/"+id+"/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
			writeJSON(w, 200, deltaResp(f, []any{}, "", "/me/mailFolders/"+id+"/messages/delta?$deltatoken=empty-"+id))
		})
	}
}
