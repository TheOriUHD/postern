package jmap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// recSink records sink calls in order.
type recSink struct {
	events  []string
	folders [][]provider.Folder
	upserts []provider.Message
	flags   []provider.FlagUpdate
	deletes []provider.MessageRef
	resets  []string
	failOn  string
}

func (s *recSink) Folders(_ context.Context, f []provider.Folder, complete bool) error {
	if s.failOn == "folders" {
		return errors.New("sink failure")
	}
	if !complete {
		return errors.New("expected complete folder list")
	}
	s.events = append(s.events, "folders")
	s.folders = append(s.folders, f)
	return nil
}

func (s *recSink) Upsert(_ context.Context, m []provider.Message) error {
	if s.failOn == "upsert" {
		return errors.New("sink failure")
	}
	s.events = append(s.events, "upsert")
	s.upserts = append(s.upserts, m...)
	return nil
}

func (s *recSink) Flags(_ context.Context, u []provider.FlagUpdate) error {
	s.events = append(s.events, "flags")
	s.flags = append(s.flags, u...)
	return nil
}

func (s *recSink) Delete(_ context.Context, r []provider.MessageRef) error {
	s.events = append(s.events, "delete")
	s.deletes = append(s.deletes, r...)
	return nil
}

func (s *recSink) ResetFolder(_ context.Context, id string) error {
	s.events = append(s.events, "reset")
	s.resets = append(s.resets, id)
	return nil
}

func (s *recSink) upsertIDs() []string {
	var ids []string
	for _, m := range s.upserts {
		ids = append(ids, m.Ref.RemoteID)
	}
	return ids
}

func newTestAdapter(t *testing.T, f *fakeJMAP) *Adapter {
	t.Helper()
	ad, err := New(provider.Config{
		Kind:           provider.KindJMAP,
		Email:          "you@fastmail.test",
		JMAPSessionURL: f.sessionURL(),
		Creds:          provider.Credentials{Token: f.token},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ad.Close() })
	return ad.(*Adapter)
}

var t0 = time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)

// seed adds n emails, M0001 oldest ... newest last.
func seed(f *fakeJMAP, n int) []*fEmail {
	var out []*fEmail
	for i := 0; i < n; i++ {
		e := &fEmail{
			MailboxIDs: map[string]bool{"P-inbox": true},
			ReceivedAt: t0.Add(time.Duration(i) * time.Hour),
			Subject:    "Message " + string(rune('A'+i)),
			FromName:   "Alice Example", FromEmail: "alice@example.test",
			To:      "you@fastmail.test",
			Preview: "Hello there, preview text",
		}
		if i%2 == 0 {
			e.Keywords = map[string]bool{"$seen": true}
		}
		out = append(out, f.addEmail(e))
	}
	return out
}

func syncUntilDone(t *testing.T, ad *Adapter, state []byte, sink provider.Sink, opts provider.SyncOptions) []byte {
	t.Helper()
	for i := 0; i < 50; i++ {
		res, err := ad.Sync(context.Background(), state, sink, opts)
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		if !json.Valid(res.State) {
			t.Fatalf("invalid state JSON: %s", res.State)
		}
		state = res.State
		if !res.More {
			if res.Progress != 1 {
				t.Fatalf("progress = %v at end", res.Progress)
			}
			return state
		}
	}
	t.Fatal("sync never finished")
	return nil
}

func TestNewValidation(t *testing.T) {
	if _, err := New(provider.Config{Kind: Kind}); err == nil {
		t.Fatal("expected error without session URL")
	}
	if _, err := New(provider.Config{Kind: Kind, JMAPSessionURL: "http://jmap.example.com/session"}); err == nil {
		t.Fatal("expected plain http to a non-loopback host to be refused")
	}
	ad, err := New(provider.Config{Kind: Kind, JMAPSessionURL: "https://api.fastmail.com/jmap/session"})
	if err != nil {
		t.Fatal(err)
	}
	c := ad.Caps()
	if !c.Labels || !c.Threads || !c.ServerSavesSent || !c.Watch || !c.Keywords || !c.FolderCreate || c.PollInterval == 0 {
		t.Fatalf("unexpected caps %+v", c)
	}
	if ad.Kind() != provider.KindJMAP {
		t.Fatal("kind")
	}
}

func TestCheckAndSession(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	if err := ad.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	s, _ := ad.getSession(context.Background(), false)
	if s.MailAccount != "u1a2b3c4" || s.SubmissionAccount != "u1a2b3c4" || s.MaxObjectsInGet != 500 || s.MaxSizeUpload != 50000000 {
		t.Fatalf("session = %+v", s)
	}
	calls := f.callsNamed("Mailbox/get")
	if len(calls) != 1 || string(calls[0].Args["ids"]) != "[]" {
		t.Fatalf("expected Mailbox/get with ids [], got %+v", calls)
	}
	for _, h := range f.authHeader {
		if h != "Bearer "+f.token {
			t.Fatalf("auth header %q", h)
		}
	}
}

func TestSessionRefreshAndBasicAuth(t *testing.T) {
	f := newFakeJMAP(t)
	f.basicUser, f.basicPass = "you@fastmail.test", "app-password"
	ad, _ := New(provider.Config{Kind: Kind, Email: "you@fastmail.test", JMAPSessionURL: f.sessionURL(),
		Creds: provider.Credentials{Password: "app-password"}})
	defer ad.Close()
	ctx := context.Background()
	if err := ad.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if f.sessionFetches != 1 {
		t.Fatalf("session fetches = %d", f.sessionFetches)
	}
	if err := ad.Check(ctx); err != nil { // Check always refreshes
		t.Fatal(err)
	}
	f.mu.Lock()
	f.apiSessionState = "cyrus-0;p-6;vfs-0" // server says the session changed
	before := f.sessionFetches
	f.mu.Unlock()
	if _, err := ad.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.FetchRaw(ctx, provider.MessageRef{RemoteID: "x"}); !provider.IsPermanent(err) {
		t.Fatalf("FetchRaw: %v", err)
	}
	if f.sessionFetches != before+1 {
		t.Fatalf("stale session not re-fetched (%d → %d)", before, f.sessionFetches)
	}
	// The (lagging) session resource still reports p-5: no re-fetch loop.
	for i := 0; i < 3; i++ {
		_, _ = ad.FetchRaw(ctx, provider.MessageRef{RemoteID: "x"})
	}
	if f.sessionFetches != before+1 {
		t.Fatalf("session re-fetched in a loop: %d", f.sessionFetches-before)
	}
}

func TestAuthError(t *testing.T) {
	f := newFakeJMAP(t)
	ad, _ := New(provider.Config{Kind: Kind, JMAPSessionURL: f.sessionURL(), Creds: provider.Credentials{Token: "wrong"}})
	err := ad.Check(context.Background())
	if !provider.IsAuthError(err) {
		t.Fatalf("expected AuthError, got %v", err)
	}
	_, err = ad.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{})
	if !provider.IsAuthError(err) {
		t.Fatalf("expected AuthError from Sync, got %v", err)
	}
	if strings.Contains(err.Error(), "wrong") {
		t.Fatal("error leaks the token")
	}
	noCreds, _ := New(provider.Config{Kind: Kind, JMAPSessionURL: f.sessionURL()})
	if err := noCreds.Check(context.Background()); !provider.IsAuthError(err) {
		t.Fatalf("expected AuthError without credentials, got %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	if err := ad.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.failStatus, f.failRetryAfter = 429, "7"
	f.mu.Unlock()
	_, err := ad.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{})
	d, ok := provider.RetryAfter(err)
	if !ok || d != 7*time.Second {
		t.Fatalf("expected RateLimitError 7s, got %v (%v)", err, d)
	}
	f.mu.Lock()
	f.failStatus = 503
	f.mu.Unlock()
	if _, ok := provider.RetryAfter(ad.Check(context.Background())); !ok {
		t.Fatal("503 should be a RateLimitError")
	}
	f.mu.Lock()
	f.failStatus = 500
	f.mu.Unlock()
	err = ad.Check(context.Background())
	if err == nil || provider.IsPermanent(err) || provider.IsAuthError(err) {
		t.Fatalf("500 should be retryable, got %v", err)
	}
}

func TestFirstSyncFoldersThenNewestFirstPaged(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 5)
	f.updateEmail(emails[4].ID, func(e *fEmail) {
		e.Keywords = map[string]bool{"$flagged": true, "$forwarded": true, "work": true}
		e.MailboxIDs = map[string]bool{"P-inbox": true, "P-acme": true}
		e.ListUnsubscribe = "<https://news.example.test/unsub?u=1>, <mailto:unsub@example.test>"
		e.InReplyTo = "root@example.test"
		e.HasAttachment = true
		e.ThreadID = "Tthread1"
	})
	ad := newTestAdapter(t, f)
	sink := &recSink{}

	res, err := ad.Sync(context.Background(), nil, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.events) != 2 || sink.events[0] != "folders" || sink.events[1] != "upsert" {
		t.Fatalf("events = %v", sink.events)
	}
	if !res.More || res.Progress <= 0 || res.Progress >= 1 {
		t.Fatalf("first page result %+v", res)
	}

	// Folder mapping.
	byID := map[string]provider.Folder{}
	for _, fo := range sink.folders[0] {
		byID[fo.RemoteID] = fo
	}
	if len(byID) != 8 {
		t.Fatalf("folders = %d", len(byID))
	}
	if byID["P-inbox"].Role != provider.RoleInbox || byID["P-spam"].Role != provider.RoleSpam ||
		byID["P-archive"].Role != provider.RoleArchive || byID["P-clients"].Role != provider.RoleCustom {
		t.Fatalf("roles: %+v", byID)
	}
	if acme := byID["P-acme"]; acme.Path != "Clients/Acme" || acme.ParentRemoteID != "P-clients" || acme.Name != "Acme" || !acme.Selectable {
		t.Fatalf("acme = %+v", acme)
	}
	if inbox := byID["P-inbox"]; inbox.Total != 5 || inbox.Unread != 3 {
		t.Fatalf("inbox counts %+v", inbox)
	}

	state := syncUntilDone(t, ad, res.State, sink, provider.SyncOptions{BatchSize: 2})
	want := []string{emails[4].ID, emails[3].ID, emails[2].ID, emails[1].ID, emails[0].ID}
	if got := sink.upsertIDs(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("upsert order = %v, want %v", got, want)
	}

	m := sink.upserts[0]
	if !m.Flagged || m.Seen || m.ProviderThreadID != "Tthread1" || m.InReplyTo != "root@example.test" ||
		len(m.References) != 1 || !m.HasAttachments || m.Snippet == "" || m.From == nil || m.From.Email != "alice@example.test" {
		t.Fatalf("message mapping: %+v", m)
	}
	if strings.Join(m.FolderRemoteIDs, ",") != "P-acme,P-inbox" {
		t.Fatalf("folders %v", m.FolderRemoteIDs)
	}
	if strings.Join(m.Keywords, ",") != "$forwarded,work" {
		t.Fatalf("keywords %v", m.Keywords)
	}
	if got := m.Headers.Get("List-Unsubscribe"); !strings.HasPrefix(got, "<https://news.example.test/unsub") {
		t.Fatalf("List-Unsubscribe = %q", got)
	}
	if m.Headers.Get("Authentication-Results") == "" || m.Headers.Get("List-Id") != "" {
		t.Fatalf("headers %v", m.Headers)
	}
	if m.MessageID != strings.ToLower(emails[4].ID)+"@mail.example.test" {
		t.Fatalf("message id %q", m.MessageID)
	}
	if !m.Date.Equal(emails[4].ReceivedAt) || !m.ReceivedAt.Equal(emails[4].ReceivedAt) {
		t.Fatalf("dates %v %v", m.Date, m.ReceivedAt)
	}
	if !sink.upserts[2].Seen {
		t.Fatal("seen keyword not mapped")
	}

	// Query shape: newest first, paged by anchor after the first page.
	qs := f.callsNamed("Email/query")
	if len(qs) < 3 {
		t.Fatalf("queries = %d", len(qs))
	}
	if !strings.Contains(string(qs[0].Args["sort"]), `"isAscending":false`) || string(qs[0].Args["calculateTotal"]) != "true" {
		t.Fatalf("query args %v", qs[0].Args)
	}
	if str(qs[1].Args["anchor"]) == "" || string(qs[1].Args["anchorOffset"]) != "1" {
		t.Fatalf("second page should use anchor: %v", qs[1].Args)
	}

	// State round-trip: an idle sync reports nothing new.
	var st syncState
	if err := json.Unmarshal(state, &st); err != nil || st.EmailState == "" || st.MailboxState == "" || !st.Backfill.Done {
		t.Fatalf("state %s", state)
	}
	if len(state) > 512 {
		t.Fatalf("state too large: %d bytes", len(state))
	}
	idle := &recSink{}
	res, err = ad.Sync(context.Background(), state, idle, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(idle.events) != 0 || res.More || res.Progress != 1 {
		t.Fatalf("idle sync: events %v res %+v", idle.events, res)
	}
}

func TestBackfillBeforeAndExtension(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 6) // hourly from t0
	ad := newTestAdapter(t, f)
	sink := &recSink{}
	cut := t0.Add(3 * time.Hour) // only emails[3..5]
	state := syncUntilDone(t, ad, nil, sink, provider.SyncOptions{BatchSize: 2, BackfillBefore: cut})
	if got := sink.upsertIDs(); strings.Join(got, ",") != strings.Join([]string{emails[5].ID, emails[4].ID, emails[3].ID}, ",") {
		t.Fatalf("window upserts = %v", got)
	}
	// Extending the window resumes the backfill from where it stopped.
	sink2 := &recSink{}
	syncUntilDone(t, ad, state, sink2, provider.SyncOptions{BatchSize: 2})
	if got := sink2.upsertIDs(); strings.Join(got, ",") != strings.Join([]string{emails[2].ID, emails[1].ID, emails[0].ID}, ",") {
		t.Fatalf("extension upserts = %v", got)
	}
}

func TestIncrementalChanges(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 3)
	ad := newTestAdapter(t, f)
	state := syncUntilDone(t, ad, nil, &recSink{}, provider.SyncOptions{})

	// Remote changes: new mail, flag + label change, deletion, new folder.
	f.addMailbox("P-receipts", "Receipts", "", "")
	newMail := f.addEmail(&fEmail{MailboxIDs: map[string]bool{"P-inbox": true}, ReceivedAt: t0.Add(48 * time.Hour),
		Subject: "Fresh ✉️", FromName: "Bob", FromEmail: "bob@example.test", To: "you@fastmail.test"})
	f.updateEmail(emails[0].ID, func(e *fEmail) {
		e.Keywords = map[string]bool{"$seen": true, "$answered": true}
		e.MailboxIDs = map[string]bool{"P-archive": true}
	})
	f.updateEmail(emails[1].ID, func(e *fEmail) { e.Keywords = map[string]bool{} })
	f.destroyEmail(emails[2].ID)

	sink := &recSink{}
	f.resetCalls()
	res, err := ad.Sync(context.Background(), state, sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.More || res.Progress != 1 {
		t.Fatalf("res %+v", res)
	}
	if strings.Join(sink.events, ",") != "folders,upsert,flags,delete" {
		t.Fatalf("events = %v", sink.events)
	}
	found := false
	for _, fo := range sink.folders[0] {
		found = found || fo.RemoteID == "P-receipts"
	}
	if !found {
		t.Fatal("new folder missing")
	}
	if len(sink.upserts) != 1 || sink.upserts[0].Ref.RemoteID != newMail.ID || sink.upserts[0].Subject != "Fresh ✉️" {
		t.Fatalf("upserts %+v", sink.upserts)
	}
	if len(sink.flags) != 2 {
		t.Fatalf("flags %+v", sink.flags)
	}
	for _, u := range sink.flags {
		if u.FolderRemoteIDs == nil || u.Keywords == nil {
			t.Fatalf("flag update must carry complete sets: %+v", u)
		}
		switch u.Ref.RemoteID {
		case emails[0].ID:
			if !u.Seen || !u.Answered || strings.Join(u.FolderRemoteIDs, ",") != "P-archive" {
				t.Fatalf("update0 %+v", u)
			}
		case emails[1].ID:
			if u.Seen || len(u.Keywords) != 0 || strings.Join(u.FolderRemoteIDs, ",") != "P-inbox" {
				t.Fatalf("update1 %+v", u)
			}
		default:
			t.Fatalf("unexpected update %+v", u)
		}
	}
	if len(sink.deletes) != 1 || sink.deletes[0].RemoteID != emails[2].ID {
		t.Fatalf("deletes %+v", sink.deletes)
	}
	// The updated-email Email/get only asks for keywords and mailboxIds.
	gets := f.callsNamed("Email/get")
	if len(gets) != 2 || string(gets[1].Args["properties"]) != `["id","keywords","mailboxIds"]` {
		t.Fatalf("gets %v", gets)
	}
	if !strings.Contains(string(gets[0].Args["properties"]), "header:List-Unsubscribe:asText") {
		t.Fatalf("created get properties %s", gets[0].Args["properties"])
	}
}

func TestChangesPagingAndSinkFailureKeepsState(t *testing.T) {
	f := newFakeJMAP(t)
	seed(f, 1)
	ad := newTestAdapter(t, f)
	state := syncUntilDone(t, ad, nil, &recSink{}, provider.SyncOptions{})

	for i := 0; i < 12; i++ {
		f.addEmail(&fEmail{MailboxIDs: map[string]bool{"P-inbox": true}, ReceivedAt: t0.Add(time.Duration(100+i) * time.Hour),
			Subject: "bulk", FromEmail: "n@example.test", To: "you@fastmail.test"})
	}
	// A failing sink aborts the step; the old state stays valid.
	if _, err := ad.Sync(context.Background(), state, &recSink{failOn: "upsert"}, provider.SyncOptions{BatchSize: 2}); err == nil {
		t.Fatal("expected sink error")
	}
	sink := &recSink{}
	res, err := ad.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	// maxChangeRounds pages of 2 → 10 of 12, More=true.
	if !res.More || len(sink.upserts) != 2*maxChangeRounds {
		t.Fatalf("more=%v upserts=%d", res.More, len(sink.upserts))
	}
	sink2 := &recSink{}
	syncUntilDone(t, ad, res.State, sink2, provider.SyncOptions{BatchSize: 2})
	if len(sink2.upserts) != 2 {
		t.Fatalf("rest upserts = %d", len(sink2.upserts))
	}
}

func TestNewMailDuringBackfill(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 4)
	ad := newTestAdapter(t, f)
	sink := &recSink{}
	res, err := ad.Sync(context.Background(), nil, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	fresh := f.addEmail(&fEmail{MailboxIDs: map[string]bool{"P-inbox": true}, ReceivedAt: t0.Add(72 * time.Hour),
		Subject: "During backfill", FromEmail: "c@example.test", To: "you@fastmail.test"})
	syncUntilDone(t, ad, res.State, sink, provider.SyncOptions{BatchSize: 2})
	got := sink.upsertIDs()
	want := []string{emails[3].ID, emails[2].ID, fresh.ID, emails[1].ID, emails[0].ID}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("upserts = %v, want %v", got, want)
	}
}

func TestCannotCalculateChangesRestartsBackfill(t *testing.T) {
	f := newFakeJMAP(t)
	seed(f, 3)
	ad := newTestAdapter(t, f)
	state := syncUntilDone(t, ad, nil, &recSink{}, provider.SyncOptions{})
	f.mu.Lock()
	f.cannotCalcEmail = true
	f.cannotCalcMbox = true
	f.mu.Unlock()

	sink := &recSink{}
	res, err := ad.Sync(context.Background(), state, sink, provider.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.deletes) != 0 || len(sink.resets) != 0 {
		t.Fatal("must never mass-delete")
	}
	if len(sink.upserts) != 3 || sink.events[0] != "folders" {
		t.Fatalf("expected folders + full re-upsert, got %v (%d)", sink.events, len(sink.upserts))
	}
	var st syncState
	_ = json.Unmarshal(res.State, &st)
	if st.EmailState == "" || !st.Backfill.Done {
		t.Fatalf("state after restart %s", res.State)
	}
}

// SY-02: the restarted listing reports a Relist with the step's StartedAt.
func TestCannotCalculateChangesReportsRelist(t *testing.T) {
	f := newFakeJMAP(t)
	seed(f, 3)
	ad := newTestAdapter(t, f)
	state := syncUntilDone(t, ad, nil, &recSink{}, provider.SyncOptions{})
	f.mu.Lock()
	f.cannotCalcEmail = true
	f.mu.Unlock()
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	res, err := ad.Sync(context.Background(), state, &recSink{}, provider.SyncOptions{StartedAt: t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Relisted) != 1 || !res.Relisted[0].Since.Equal(t0) || res.Relisted[0].Folders != nil {
		t.Fatalf("relisted = %+v", res.Relisted)
	}
	f.mu.Lock()
	f.cannotCalcEmail = false
	f.mu.Unlock()
	res, err = ad.Sync(context.Background(), res.State, &recSink{}, provider.SyncOptions{StartedAt: t0.Add(time.Minute)})
	if err != nil || len(res.Relisted) != 0 {
		t.Fatalf("incremental step reported a relist: %+v %v", res.Relisted, err)
	}
}

func TestApplyRequestShapes(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 3)
	ad := newTestAdapter(t, f)
	ctx := context.Background()
	r0 := provider.MessageRef{RemoteID: emails[0].ID}
	r1 := provider.MessageRef{RemoteID: emails[1].ID}

	lastSet := func() map[string]json.RawMessage {
		t.Helper()
		sets := f.callsNamed("Email/set")
		if len(sets) == 0 {
			t.Fatal("no Email/set")
		}
		return sets[len(sets)-1].Args
	}
	patchOf := func(id string) map[string]any {
		t.Helper()
		var upd map[string]map[string]any
		if err := json.Unmarshal(lastSet()["update"], &upd); err != nil {
			t.Fatal(err)
		}
		return upd[id]
	}
	mustApply := func(op provider.Operation) {
		t.Helper()
		if _, err := ad.Apply(ctx, op); err != nil {
			t.Fatalf("%s: %v", op.Kind, err)
		}
	}

	mustApply(provider.Operation{Kind: provider.OpSetSeen, Refs: []provider.MessageRef{r0, r1}, Value: false})
	if p := patchOf(emails[1].ID); len(p) != 1 || p["keywords/$seen"] != nil {
		t.Fatalf("seen patch %v", p)
	} else if _, ok := p["keywords/$seen"]; !ok {
		t.Fatalf("seen patch %v", p)
	}
	mustApply(provider.Operation{Kind: provider.OpSetFlagged, Refs: []provider.MessageRef{r0}, Value: true})
	if p := patchOf(emails[0].ID); p["keywords/$flagged"] != true {
		t.Fatalf("flag patch %v", p)
	}
	mustApply(provider.Operation{Kind: provider.OpAddKeyword, Refs: []provider.MessageRef{r0}, Keyword: "a/b~c"})
	if p := patchOf(emails[0].ID); p["keywords/a~1b~0c"] != true {
		t.Fatalf("keyword patch %v", p)
	}
	if !f.emails[emails[0].ID].Keywords["a/b~c"] {
		t.Fatal("keyword not applied")
	}
	mustApply(provider.Operation{Kind: provider.OpArchive, Refs: []provider.MessageRef{r0}})
	if p := patchOf(emails[0].ID); p["mailboxIds/P-archive"] != true || len(p) != 2 {
		t.Fatalf("archive patch %v", p)
	} else if v, ok := p["mailboxIds/P-inbox"]; !ok || v != nil {
		t.Fatalf("archive patch %v", p)
	}
	if mb := f.emails[emails[0].ID].MailboxIDs; len(mb) != 1 || !mb["P-archive"] {
		t.Fatalf("archived mailboxes %v", mb)
	}
	mustApply(provider.Operation{Kind: provider.OpMoveToInbox, Refs: []provider.MessageRef{r0}})
	if mb := f.emails[emails[0].ID].MailboxIDs; len(mb) != 1 || !mb["P-inbox"] {
		t.Fatalf("unarchived mailboxes %v", mb)
	}
	mustApply(provider.Operation{Kind: provider.OpTrash, Refs: []provider.MessageRef{r1}})
	if p := patchOf(emails[1].ID); len(p) != 1 {
		t.Fatalf("trash patch %v", p)
	} else if mb, _ := p["mailboxIds"].(map[string]any); len(mb) != 1 || mb["P-trash"] != true {
		t.Fatalf("trash patch %v", p)
	}
	mustApply(provider.Operation{Kind: provider.OpSpam, Refs: []provider.MessageRef{r1}})
	if e := f.emails[emails[1].ID]; !e.MailboxIDs["P-spam"] || len(e.MailboxIDs) != 1 || !e.Keywords["$junk"] {
		t.Fatalf("spam result %+v", e)
	}
	mustApply(provider.Operation{Kind: provider.OpNotSpam, Refs: []provider.MessageRef{r1}})
	if e := f.emails[emails[1].ID]; !e.MailboxIDs["P-inbox"] || len(e.MailboxIDs) != 1 || e.Keywords["$junk"] || !e.Keywords["$notjunk"] {
		t.Fatalf("not-spam result %+v", e)
	}
	mustApply(provider.Operation{Kind: provider.OpMove, Refs: []provider.MessageRef{r1}, SourceFolderRemoteID: "P-inbox", TargetFolderRemoteID: "P-acme"})
	if p := patchOf(emails[1].ID); p["mailboxIds/P-acme"] != true || len(p) != 2 {
		t.Fatalf("move patch %v", p)
	}
	mustApply(provider.Operation{Kind: provider.OpMove, Refs: []provider.MessageRef{r1}, TargetFolderRemoteID: "P-clients"})
	if mb := f.emails[emails[1].ID].MailboxIDs; len(mb) != 1 || !mb["P-clients"] {
		t.Fatalf("move w/o source %v", mb)
	}
	mustApply(provider.Operation{Kind: provider.OpAddLabel, Refs: []provider.MessageRef{r1}, TargetFolderRemoteID: "P-acme"})
	mustApply(provider.Operation{Kind: provider.OpRemoveLabel, Refs: []provider.MessageRef{r1}, TargetFolderRemoteID: "P-clients"})
	if mb := f.emails[emails[1].ID].MailboxIDs; len(mb) != 1 || !mb["P-acme"] {
		t.Fatalf("labels %v", mb)
	}

	mustApply(provider.Operation{Kind: provider.OpDelete, Refs: []provider.MessageRef{{RemoteID: emails[2].ID}}})
	if string(lastSet()["destroy"]) != `["`+emails[2].ID+`"]` {
		t.Fatalf("destroy args %s", lastSet()["destroy"])
	}
	if _, ok := f.emails[emails[2].ID]; ok {
		t.Fatal("not destroyed")
	}

	// Gone messages → PermanentError; partially gone → success.
	_, err := ad.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "nope"}}})
	if !provider.IsPermanent(err) {
		t.Fatalf("expected PermanentError, got %v", err)
	}
	if _, err := ad.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: []provider.MessageRef{{RemoteID: "nope"}, r0}}); err != nil {
		t.Fatalf("partial notFound: %v", err)
	}
	if _, err := ad.Apply(ctx, provider.Operation{Kind: provider.OpDelete, Refs: []provider.MessageRef{{RemoteID: emails[2].ID}}}); !provider.IsPermanent(err) {
		t.Fatalf("deleting a gone message: %v", err)
	}
	if res, _ := ad.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Refs: []provider.MessageRef{r0}}); len(res.Moved) != 0 {
		t.Fatal("JMAP ids never move")
	}
}

func TestArchiveCreatesMissingMailbox(t *testing.T) {
	f := newFakeJMAP(t)
	f.mu.Lock()
	delete(f.mailboxes, "P-archive")
	f.rejectRoleCreate = true // server refuses roles → retry without
	f.mu.Unlock()
	emails := seed(f, 1)
	ad := newTestAdapter(t, f)
	if _, err := ad.Apply(context.Background(), provider.Operation{Kind: provider.OpArchive, Refs: []provider.MessageRef{{RemoteID: emails[0].ID}}}); err != nil {
		t.Fatal(err)
	}
	sets := f.callsNamed("Mailbox/set")
	if len(sets) != 2 || !strings.Contains(string(sets[0].Args["create"]), `"role":"archive"`) || strings.Contains(string(sets[1].Args["create"]), "role") {
		t.Fatalf("mailbox creates %v", sets)
	}
	var archiveID string
	for id, m := range f.mailboxes {
		if m.Name == "Archive" {
			archiveID = id
		}
	}
	if mb := f.emails[emails[0].ID].MailboxIDs; archiveID == "" || len(mb) != 1 || !mb[archiveID] {
		t.Fatalf("archived into %v (archive %q)", mb, archiveID)
	}
}

func TestCreateFolder(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	fo, err := ad.CreateFolder(context.Background(), "Invoices", "P-clients")
	if err != nil {
		t.Fatal(err)
	}
	if fo.RemoteID == "" || fo.Name != "Invoices" || fo.Path != "Clients/Invoices" || fo.ParentRemoteID != "P-clients" || fo.Role != provider.RoleCustom {
		t.Fatalf("folder %+v", fo)
	}
	if m := f.mailboxes[fo.RemoteID]; m == nil || m.ParentID != "P-clients" {
		t.Fatal("not created remotely")
	}
}

func TestSendFlow(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	raw := []byte("From: You <you@fastmail.test>\r\nTo: bob@example.test\r\nSubject: Lunch?\r\nMessage-ID: <x1@fastmail.test>\r\n\r\nNoon?\r\n")
	res, err := ad.Send(context.Background(), provider.OutgoingMessage{
		From:       provider.Address{Name: "You", Email: "You@Fastmail.test"},
		Recipients: []string{"bob@example.test", "carol@example.test"},
		Raw:        raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.uploads) != 1 || f.uploads[0].Account != "u1a2b3c4" || f.uploads[0].ContentType != "message/rfc822" || string(f.uploads[0].Body) != string(raw) {
		t.Fatalf("uploads %+v", f.uploads)
	}
	imp := f.callsNamed("Email/import")
	if len(imp) != 1 {
		t.Fatal("no import")
	}
	var emails map[string]struct {
		BlobID     string          `json:"blobId"`
		MailboxIDs map[string]bool `json:"mailboxIds"`
		Keywords   map[string]bool `json:"keywords"`
	}
	_ = json.Unmarshal(imp[0].Args["emails"], &emails)
	for _, e := range emails {
		if !e.MailboxIDs["P-drafts"] || len(e.MailboxIDs) != 1 || !e.Keywords["$draft"] || !e.Keywords["$seen"] {
			t.Fatalf("import %+v", e)
		}
	}
	subs := f.callsNamed("EmailSubmission/set")
	if len(subs) != 1 {
		t.Fatal("no submission")
	}
	var create map[string]struct {
		IdentityID string `json:"identityId"`
		EmailID    string `json:"emailId"`
		Envelope   struct {
			MailFrom struct{ Email string }   `json:"mailFrom"`
			RcptTo   []struct{ Email string } `json:"rcptTo"`
		} `json:"envelope"`
	}
	_ = json.Unmarshal(subs[0].Args["create"], &create)
	s0 := create["s0"]
	if s0.IdentityID != "I-you" || s0.EmailID != res.Ref.RemoteID || s0.Envelope.MailFrom.Email != "You@Fastmail.test" || len(s0.Envelope.RcptTo) != 2 {
		t.Fatalf("submission %+v", s0)
	}
	var onSuccess map[string]map[string]any
	_ = json.Unmarshal(subs[0].Args["onSuccessUpdateEmail"], &onSuccess)
	p := onSuccess["#s0"]
	if p["mailboxIds/P-sent"] != true {
		t.Fatalf("onSuccess %v", p)
	}
	for _, k := range []string{"mailboxIds/P-drafts", "keywords/$draft"} {
		if v, ok := p[k]; !ok || v != nil {
			t.Fatalf("onSuccess %v missing null %s", p, k)
		}
	}
	e := f.emails[res.Ref.RemoteID]
	if e == nil || !e.MailboxIDs["P-sent"] || e.MailboxIDs["P-drafts"] || e.Keywords["$draft"] || !e.Keywords["$seen"] {
		t.Fatalf("sent email %+v", e)
	}
}

func TestFetchRaw(t *testing.T) {
	f := newFakeJMAP(t)
	emails := seed(f, 1)
	ad := newTestAdapter(t, f)
	raw, err := ad.FetchRaw(context.Background(), provider.MessageRef{RemoteID: emails[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(f.blobs[emails[0].BlobID]) {
		t.Fatalf("raw = %q", raw)
	}
	if _, err := ad.FetchRaw(context.Background(), provider.MessageRef{RemoteID: "missing"}); !provider.IsPermanent(err) {
		t.Fatalf("expected PermanentError, got %v", err)
	}
	// Blob vanished between Email/get and download → 404 → PermanentError.
	f.mu.Lock()
	delete(f.blobs, emails[0].BlobID)
	f.mu.Unlock()
	if _, err := ad.FetchRaw(context.Background(), provider.MessageRef{RemoteID: emails[0].ID}); !provider.IsPermanent(err) {
		t.Fatalf("expected PermanentError for 404 blob, got %v", err)
	}
}

func TestWatchEventSource(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	var wakes atomic.Int32
	done := make(chan error, 1)
	go func() { done <- ad.Watch(ctx, func() { wakes.Add(1) }) }()

	waitFor := func(cond func() bool, what string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timeout waiting for %s", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitFor(func() bool { return f.subscribers() == 1 && wakes.Load() == 1 }, "connect + initial wake")

	f.push("event: ping\ndata: {\"interval\":60}\n\n")
	f.push("event: state\ndata: {\"@type\":\"StateChange\",\"changed\":{\"other-account\":{\"Email\":\"9\"}}}\n\n")
	f.push("event: state\ndata: {\"@type\":\"StateChange\",\n" +
		"data: \"changed\":{\"u1a2b3c4\":{\"Email\":\"10\",\"Mailbox\":\"4\"}}}\n\n")
	waitFor(func() bool { return wakes.Load() == 2 }, "state wake")
	time.Sleep(50 * time.Millisecond)
	if n := wakes.Load(); n != 2 {
		t.Fatalf("wakes = %d (ping / other account must not wake)", n)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watch returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not return after cancel")
	}
}

func TestWatchReturnsWhenStreamCloses(t *testing.T) {
	f := newFakeJMAP(t)
	ad := newTestAdapter(t, f)
	done := make(chan error, 1)
	go func() { done <- ad.Watch(context.Background(), func() {}) }()
	deadline := time.Now().Add(5 * time.Second)
	for f.subscribers() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no subscriber")
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	for _, c := range f.subs {
		close(c)
	}
	f.subs = nil
	f.mu.Unlock()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error when the stream ends")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not return")
	}
}

func TestMethodErrorMapping(t *testing.T) {
	cases := map[string]func(error) bool{
		"serverUnavailable":      func(e error) bool { return !provider.IsPermanent(e) && !provider.IsAuthError(e) },
		"accountNotFound":        provider.IsAuthError,
		"forbidden":              provider.IsAuthError,
		"invalidArguments":       provider.IsPermanent,
		"unknownMethod":          provider.IsPermanent,
		"cannotCalculateChanges": func(e error) bool { return isMethodError(e, "cannotCalculateChanges") },
	}
	for typ, check := range cases {
		err := mapMethodError(&MethodError{Type: typ})
		if !check(err) {
			t.Errorf("%s mapped to %v", typ, err)
		}
		if !isMethodError(err, typ) {
			t.Errorf("%s: MethodError not unwrappable", typ)
		}
	}
}

func TestTemplateExpansion(t *testing.T) {
	got := expandTemplate("https://h/dl/{accountId}/{blobId}/{name}?accept={type}", map[string]string{
		"accountId": "u1", "blobId": "G a/b", "name": "message.eml", "type": "message/rfc822",
	})
	want := "https://h/dl/u1/G%20a%2Fb/message.eml?accept=message%2Frfc822"
	if got != want {
		t.Fatalf("got %s", got)
	}
}
