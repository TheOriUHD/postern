package microsoft

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// Graph's delta can return an item with only some of the selected properties;
// the adapter reads such items in full instead of reporting an empty sender,
// subject and received time.
func TestPartialDeltaItemsAreReadInFull(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f, "inbox-id")
	full := gmsg("AAMk-partial", "inbox-id", "Set-Deals und Flash Sales", testNow.Add(-time.Hour), false)
	full["from"] = map[string]any{"emailAddress": map[string]any{"name": "eufy", "address": "news@news.eufylife.com"}}
	normal := gmsg("AAMk-normal", "inbox-id", "Hello", testNow.Add(-2*time.Hour), false)
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, deltaResp(f, []any{
			map[string]any{"@odata.type": "#microsoft.graph.message", "id": "AAMk-partial", "isRead": false, "bodyPreview": "Set-Deals"},
			normal,
		}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d1"))
	})
	var fullReads int
	f.handlePrefix(http.MethodGet, "/me/messages/AAMk-", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if strings.HasSuffix(r.URL.Path, "AAMk-partial") && strings.Contains(r.URL.RawQuery, "subject") {
			fullReads++
			writeJSON(w, 200, full)
			return
		}
		writeJSON(w, 200, map[string]any{"id": "x", "internetMessageHeaders": []any{}})
	})
	a := newTestAdapter(t, f, "test-token")
	s := &recSink{}
	var state []byte
	for i := 0; i < 5; i++ {
		res, err := a.Sync(context.Background(), state, s, provider.SyncOptions{BatchSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		state = res.State
		if !res.More {
			break
		}
	}
	got := map[string]provider.Message{}
	for _, e := range s.events {
		for _, m := range e.Msgs {
			got[m.Ref.RemoteID] = m
		}
	}
	p, ok := got["AAMk-partial"]
	if !ok || fullReads == 0 {
		t.Fatalf("partial item not read in full (reads %d): %+v", fullReads, got)
	}
	if p.Subject != "Set-Deals und Flash Sales" || p.From == nil || p.From.Email != "news@news.eufylife.com" || p.ReceivedAt.IsZero() {
		t.Fatalf("partial item stored incomplete: %+v", p)
	}
	if n := got["AAMk-normal"]; n.Subject != "Hello" {
		t.Fatalf("normal item: %+v", n)
	}
}

// SY-04: a partial item whose full read fails (5xx) is stored as it is and
// read again on a later step; it is not dropped for good.
func TestPartialItemReadFailureIsRepairedLater(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f, "inbox-id")
	full := gmsg("AAMk-partial", "inbox-id", "Invoice", testNow.Add(-time.Hour), false)
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Query().Get("$deltatoken") != "" {
			writeJSON(w, 200, deltaResp(f, []any{}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d2"))
			return
		}
		writeJSON(w, 200, deltaResp(f, []any{
			map[string]any{"@odata.type": "#microsoft.graph.message", "id": "AAMk-partial", "isRead": false},
		}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d1"))
	})
	failing := true
	f.handlePrefix(http.MethodGet, "/me/messages/AAMk-", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if strings.Contains(r.URL.RawQuery, "subject") {
			if failing {
				writeJSON(w, 500, graphErr("InternalServerError", "boom"))
				return
			}
			writeJSON(w, 200, full)
			return
		}
		writeJSON(w, 200, map[string]any{"id": "x", "internetMessageHeaders": []any{}})
	})
	a := newTestAdapter(t, f, "test-token")
	s := &recSink{}
	res, err := a.Sync(context.Background(), nil, s, provider.SyncOptions{BatchSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if up := s.upserts(); len(up) != 1 || up[0].Ref.RemoteID != "AAMk-partial" {
		t.Fatalf("partial item not stored: %+v", up)
	}
	if !strings.Contains(string(res.State), `"repair":["AAMk-partial"]`) {
		t.Fatalf("not queued for repair: %s", res.State)
	}
	failing = false
	s = &recSink{}
	res, err = a.Sync(context.Background(), res.State, s, provider.SyncOptions{BatchSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	up := s.upserts()
	if len(up) != 1 || up[0].Subject != "Invoice" || up[0].ReceivedAt.IsZero() {
		t.Fatalf("repair did not store the full message: %+v", up)
	}
	if strings.Contains(string(res.State), `"repair"`) {
		t.Fatalf("repair list not cleared: %s", res.State)
	}
}

// SY-04: an item without any sender stays partial when read on its own: it
// is stored as read instead of being skipped.
func TestPartialItemWithoutSenderIsStored(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f, "inbox-id")
	full := gmsg("AAMk-nosender", "inbox-id", "System notice", testNow.Add(-time.Hour), false)
	delete(full, "from")
	delete(full, "sender")
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, deltaResp(f, []any{full}, "", "/me/mailFolders/inbox-id/messages/delta?$deltatoken=d1"))
	})
	f.handlePrefix(http.MethodGet, "/me/messages/AAMk-", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if strings.Contains(r.URL.RawQuery, "subject") {
			writeJSON(w, 200, full)
			return
		}
		writeJSON(w, 200, map[string]any{"id": "x", "internetMessageHeaders": []any{}})
	})
	a := newTestAdapter(t, f, "test-token")
	s := &recSink{}
	if _, err := a.Sync(context.Background(), nil, s, provider.SyncOptions{BatchSize: 10}); err != nil {
		t.Fatal(err)
	}
	if up := s.upserts(); len(up) != 1 || up[0].Subject != "System notice" {
		t.Fatalf("sender-less message not stored: %+v", up)
	}
}

// SY-02: a folder whose delta expired reports a Relist for that folder when
// the restarted round ends.
func TestDeltaResetReportsRelist(t *testing.T) {
	f := newFakeGraph(t)
	installFolders(f)
	installEmptyDeltas(f)
	f.handle(http.MethodGet, "/me/mailFolders/inbox-id/messages/delta", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.Query().Get("$deltatoken") == "expired" {
			writeJSON(w, http.StatusGone, graphErr("SyncStateNotFound", "The sync state generation is not found."))
			return
		}
		writeJSON(w, 200, deltaResp(f, []any{gmsg("AAMk-r1", "inbox-id", "Again", testNow.Add(-time.Hour), true)}, "",
			"/me/mailFolders/inbox-id/messages/delta?$deltatoken=fresh"))
	})
	f.handlePrefix(http.MethodGet, "/me/messages/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, map[string]any{"internetMessageHeaders": []any{}})
	})
	a := newTestAdapter(t, f, "test-token")
	state := `{"v":1,"foldersAt":"` + testNow.Format(time.RFC3339) + `","folders":{"inbox-id":{"role":"inbox","backfilled":true,"total":1,` +
		`"delta":"` + f.base() + `/me/mailFolders/inbox-id/messages/delta?$deltatoken=expired"}}}`
	t0 := testNow.Add(-time.Minute)
	res, err := a.Sync(context.Background(), []byte(state), &recSink{}, provider.SyncOptions{StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Relisted) != 1 || !res.Relisted[0].Since.Equal(t0) || len(res.Relisted[0].Folders) != 1 || res.Relisted[0].Folders[0] != "inbox-id" {
		t.Fatalf("relisted = %+v", res.Relisted)
	}
	// Without StartedAt nothing is reported.
	res, err = a.Sync(context.Background(), []byte(state), &recSink{}, provider.SyncOptions{})
	if err != nil || len(res.Relisted) != 0 {
		t.Fatalf("relisted without StartedAt: %+v %v", res.Relisted, err)
	}
}
