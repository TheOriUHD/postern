package gmail

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

func TestBackfillBeforeQuery(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(2)
	a := f.adapter(srv)
	before := time.Date(2026, 10, 1, 15, 0, 0, 0, time.UTC)
	syncAll(t, a, nil, &recSink{}, provider.SyncOptions{BackfillBefore: before})
	q := f.requests(http.MethodGet, apiPrefix+"/messages")[0].Query["q"][0]
	// SY-18: seconds since the epoch, not a (Pacific-time) date.
	if !strings.Contains(q, fmt.Sprintf("after:%d", before.Unix())) || !strings.Contains(q, "-in:chats") {
		t.Fatalf("query %q", q)
	}
}

func TestHistoryIncrements(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(4)
	// m[0] is archived (outside INBOX).
	f.modify(m[0].ID, nil, []string{"INBOX"})
	a := f.adapter(srv)
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{})

	// Remote changes.
	newMsg := f.add(&fakeMsg{
		ThreadID: m[3].ThreadID,
		Labels:   []string{"INBOX", "UNREAD"},
		Internal: base.Add(24 * time.Hour),
		Headers: hdrs("=?UTF-8?Q?J=C3=BCrgen?= <j@example.de>", "you@gmail.com", "=?UTF-8?B?UmU6IE1lc3NhZ2UgMyDwn5qA?=", "new@example.de",
			[2]string{"In-Reply-To", "<m3@example.com>"}, [2]string{"References", "<m2@example.com> <m3@example.com>"}),
	})
	f.modify(m[1].ID, []string{"STARRED"}, []string{"INBOX"}) // star + archive
	f.remove(m[2].ID)
	f.modify(m[0].ID, []string{"INBOX"}, nil) // old message moved back to inbox → fetched
	transient := f.add(&fakeMsg{Labels: []string{"INBOX"}, Internal: base.Add(25 * time.Hour), Headers: hdrs("a@b.c", "you@gmail.com", "gone", "gone@x")})
	f.remove(transient.ID)
	f.mu.Lock()
	f.labels = append(f.labels, apiLabel{ID: "Label_9", Name: "Projects", Type: "user"})
	f.mu.Unlock()
	// The label list is trusted for labelsTTL; a label nobody used yet shows
	// up once that has passed.
	a.now = func() time.Time { return time.Now().Add(labelsTTL + time.Second) }

	sink.reset()
	res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sink.calls, []string{"folders", "upsert", "flags", "delete"}) {
		t.Fatalf("calls %v", sink.calls)
	}
	if !reflect.DeepEqual(ids(sink.upserts), []string{newMsg.ID, m[0].ID}) {
		t.Fatalf("upserts %v", ids(sink.upserts))
	}
	nm := sink.upserts[0]
	if nm.Subject != "Re: Message 3 🚀" || nm.From.Name != "Jürgen" || nm.InReplyTo != "m3@example.com" ||
		!reflect.DeepEqual(nm.References, []string{"m2@example.com", "m3@example.com"}) || nm.Seen || nm.ProviderThreadID != m[3].ThreadID {
		t.Fatalf("new message %+v", nm)
	}
	if !reflect.DeepEqual(sink.upserts[1].FolderRemoteIDs, []string{"INBOX"}) {
		t.Fatalf("unarchived %+v", sink.upserts[1])
	}
	if len(sink.flags) != 1 {
		t.Fatalf("flags %+v", sink.flags)
	}
	fu := sink.flags[0]
	if fu.Ref.RemoteID != m[1].ID || !fu.Seen || !fu.Flagged || fu.FolderRemoteIDs == nil || !reflect.DeepEqual(fu.FolderRemoteIDs, []string{"STARRED"}) || fu.Keywords != nil {
		t.Fatalf("flag update %+v", fu)
	}
	gotDel := map[string]bool{}
	for _, r := range sink.deletes {
		gotDel[r.RemoteID] = true
	}
	if !gotDel[m[2].ID] || !gotDel[transient.ID] || len(gotDel) != 2 {
		t.Fatalf("deletes %v", sink.deletes)
	}
	foundProjects := false
	for _, fo := range sink.folders[0] {
		foundProjects = foundProjects || fo.RemoteID == "Label_9"
	}
	if !foundProjects {
		t.Fatal("new label not reported")
	}
	if st := decodeState(t, res.State); st.HistoryID != fmt.Sprint(f.historyID) || res.More || res.Progress != 1 {
		t.Fatalf("state %s more %v", res.State, res.More)
	}

	// Nothing changed → no sink calls, and no label listing either (D-037).
	listed := len(f.requests(http.MethodGet, apiPrefix+"/labels"))
	sink.reset()
	res, err = a.Sync(context.Background(), res.State, sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.calls) != 0 {
		t.Fatalf("idle sync produced %v", sink.calls)
	}
	if n := len(f.requests(http.MethodGet, apiPrefix+"/labels")); n != listed {
		t.Fatalf("idle sync listed labels again (%d calls, was %d)", n, listed)
	}

	// A message that carries a label the adapter has not seen makes the step
	// read the labels again, well inside the TTL, so nothing is stored
	// without its label.
	f.mu.Lock()
	f.labels = append(f.labels, apiLabel{ID: "Label_10", Name: "Urgent", Type: "user"})
	f.mu.Unlock()
	f.modify(m[1].ID, []string{"Label_10"}, nil)
	sink.reset()
	if _, err = a.Sync(context.Background(), res.State, sink, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	foundUrgent := false
	for _, list := range sink.folders {
		for _, fo := range list {
			foundUrgent = foundUrgent || fo.RemoteID == "Label_10"
		}
	}
	if !foundUrgent || len(sink.flags) == 0 {
		t.Fatalf("label used by a message was not reported: %v", sink.calls)
	}
	if last := sink.flags[len(sink.flags)-1]; last.Ref.RemoteID != m[1].ID || !reflect.DeepEqual(last.FolderRemoteIDs, []string{"STARRED", "Label_10"}) {
		t.Fatalf("message lost its new label: %+v", last)
	}
}

func TestHistoryPagingAcrossPages(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(2)
	a := f.adapter(srv)
	state := syncAll(t, a, nil, &recSink{}, provider.SyncOptions{})
	for i := 0; i < 600; i++ { // 1200 records → 3 history pages
		f.modify(m[0].ID, []string{"STARRED"}, nil)
		f.modify(m[0].ID, nil, []string{"STARRED"})
	}
	f.modify(m[1].ID, []string{"STARRED"}, nil)
	sink := &recSink{}
	res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(f.requests(http.MethodGet, apiPrefix+"/history")); n != 3 {
		t.Fatalf("history requests %d", n)
	}
	if len(sink.flags) != 2 {
		t.Fatalf("coalesced flags %+v", sink.flags)
	}
	for _, fu := range sink.flags {
		want := fu.Ref.RemoteID == m[1].ID
		if fu.Flagged != want {
			t.Fatalf("flag %+v", fu)
		}
	}
	if decodeState(t, res.State).HistoryID != fmt.Sprint(f.historyID) {
		t.Fatalf("state %s", res.State)
	}
}

func TestHistoryExpiredRestartsBackfillWithoutDeletes(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(5)
	a := f.adapter(srv)
	state := syncAll(t, a, nil, &recSink{}, provider.SyncOptions{BatchSize: 3})

	f.historyGone = true
	f.seed(1)
	sink := &recSink{}
	res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 3})
	if err != nil {
		t.Fatalf("expired history should resync, got %v", err)
	}
	st := decodeState(t, res.State)
	if !res.More || st.Backfill == nil || st.HistoryID != fmt.Sprint(f.historyID) {
		t.Fatalf("expected a restarted backfill, state %s more %v", res.State, res.More)
	}
	if len(sink.upserts) != 3 {
		t.Fatalf("first resync page %d messages", len(sink.upserts))
	}
	f.historyGone = false
	syncAll(t, a, res.State, sink, provider.SyncOptions{BatchSize: 3})
	if len(sink.deletes) != 0 || len(sink.resets) != 0 {
		t.Fatalf("resync must not delete: deletes=%v resets=%v", sink.deletes, sink.resets)
	}
	if len(sink.upserts) != 6 {
		t.Fatalf("resync upserted %d, want 6", len(sink.upserts))
	}
}

// SY-02: a listing restarted after the history expired reports a Relist
// (with the StartedAt of the step that began it) only on its last page.
func TestHistoryExpiredReportsRelist(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(5)
	a := f.adapter(srv)
	state := syncAll(t, a, nil, &recSink{}, provider.SyncOptions{BatchSize: 3})

	f.historyGone = true
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	res, err := a.Sync(context.Background(), state, &recSink{}, provider.SyncOptions{BatchSize: 3, StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if !res.More || len(res.Relisted) != 0 {
		t.Fatalf("relist reported mid-way: %+v more=%v", res.Relisted, res.More)
	}
	f.historyGone = false
	res, err = a.Sync(context.Background(), res.State, &recSink{}, provider.SyncOptions{BatchSize: 3, StartedAt: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if res.More || len(res.Relisted) != 1 || !res.Relisted[0].Since.Equal(t0) || res.Relisted[0].Folders != nil {
		t.Fatalf("want one account-wide relist since t0, got %+v more=%v", res.Relisted, res.More)
	}
	// The next incremental step reports nothing.
	res, err = a.Sync(context.Background(), res.State, &recSink{}, provider.SyncOptions{BatchSize: 3, StartedAt: t0.Add(2 * time.Minute)})
	if err != nil || len(res.Relisted) != 0 {
		t.Fatalf("incremental step: %+v %v", res.Relisted, err)
	}
}

func TestBackfillInterleavesHistory(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(4)
	a := f.adapter(srv)
	sink := &recSink{}
	res, err := a.Sync(context.Background(), nil, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	fresh := f.add(&fakeMsg{Labels: []string{"INBOX", "UNREAD"}, Internal: base.Add(48 * time.Hour), Headers: hdrs("n@x.y", "you@gmail.com", "fresh", "fresh@x")})
	sink.reset()
	if _, err = a.Sync(context.Background(), res.State, sink, provider.SyncOptions{BatchSize: 2}); err != nil {
		t.Fatal(err)
	}
	if len(sink.upserts) == 0 || sink.upserts[0].Ref.RemoteID != fresh.ID {
		t.Fatalf("new mail should arrive before the next backfill page, got %v", ids(sink.upserts))
	}
}

func TestBatchPartRateLimitRetried(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(3)
	f.partFail[m[1].ID] = 2
	a := f.adapter(srv)
	sink := &recSink{}
	t0 := f.clock.now()
	syncAll(t, a, nil, sink, provider.SyncOptions{})
	// Two pauses that start small (2 s, then 4 s, ±20 %), no fixed 30 s.
	waited := f.clock.now().Sub(t0)
	if len(sink.upserts) != 3 || f.budget.stats().throttles != 2 || waited < 4*time.Second || waited > 10*time.Second {
		t.Fatalf("upserts=%d throttles=%d waited=%v", len(sink.upserts), f.budget.stats().throttles, waited)
	}

	// Persistent part failures surface as a rate limit error.
	f2 := newFakeGmail(t)
	srv2 := f2.server()
	m2 := f2.seed(2)
	f2.partFail[m2[0].ID] = 1000
	a2 := f2.adapter(srv2)
	_, err := a2.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{})
	if _, ok := provider.RetryAfter(err); !ok {
		t.Fatalf("want RateLimitError, got %v", err)
	}
}

func TestSinkErrorAbortsStep(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(2)
	a := f.adapter(srv)
	res, err := a.Sync(context.Background(), nil, &recSink{failOn: "upsert"}, provider.SyncOptions{})
	if err == nil || res.State != nil {
		t.Fatalf("want error and no state, got %v %s", err, res.State)
	}
}

func TestStaleStateIsResynced(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(1)
	a := f.adapter(srv)
	sink := &recSink{}
	syncAll(t, a, []byte(`{"v":99,"whatever":true}`), sink, provider.SyncOptions{})
	if len(sink.upserts) != 1 || sink.calls[0] != "folders" {
		t.Fatalf("calls %v", sink.calls)
	}
}
