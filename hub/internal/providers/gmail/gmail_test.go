package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

var base = time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)

func hdrs(from, to, subject, msgid string, extra ...[2]string) [][2]string {
	h := [][2]string{
		{"Delivered-To", "you@gmail.com"},
		{"From", from},
		{"To", to},
		{"Subject", subject},
		{"Date", base.Format(time.RFC1123Z)},
		{"Message-ID", "<" + msgid + ">"},
	}
	return append(h, extra...)
}

// seed adds n messages, oldest first; msgs[n-1] is the newest.
func (f *fakeGmail) seed(n int) []*fakeMsg {
	var out []*fakeMsg
	for i := range n {
		out = append(out, f.add(&fakeMsg{
			Labels:   []string{"INBOX", "CATEGORY_PERSONAL"},
			Internal: base.Add(time.Duration(i) * time.Hour),
			Headers:  hdrs(fmt.Sprintf("Sender %d <s%d@example.com>", i, i), "you@gmail.com", fmt.Sprintf("Message %d", i), fmt.Sprintf("m%d@example.com", i)),
			Snippet:  fmt.Sprintf("Hello number %d", i),
			Raw:      []byte(fmt.Sprintf("From: s%d@example.com\r\nSubject: Message %d\r\n\r\nbody %d\r\n", i, i, i)),
		}))
	}
	return out
}

func syncAll(t *testing.T, a *Adapter, state []byte, sink *recSink, opts provider.SyncOptions) []byte {
	t.Helper()
	for i := 0; i < 100; i++ {
		res, err := a.Sync(context.Background(), state, sink, opts)
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		state = res.State
		if !res.More {
			return state
		}
	}
	t.Fatal("sync did not finish")
	return nil
}

func decodeState(t *testing.T, b []byte) syncState {
	t.Helper()
	var st syncState
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("state is not valid JSON: %v (%s)", err, b)
	}
	return st
}

func ids(msgs []provider.Message) []string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Ref.RemoteID)
	}
	return out
}

func TestCapsAndFactory(t *testing.T) {
	ad, err := New(provider.Config{Kind: provider.KindGmail, Email: "x@gmail.com"})
	if err != nil {
		t.Fatal(err)
	}
	if ad.Kind() != provider.KindGmail {
		t.Fatalf("kind %q", ad.Kind())
	}
	c := ad.Caps()
	if !c.Labels || !c.Threads || !c.ServerSavesSent || c.Watch || !c.FolderCreate || c.Keywords || c.PollInterval != pollInterval {
		t.Fatalf("caps %+v", c)
	}
	if err := ad.Watch(context.Background(), func() {}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("watch: %v", err)
	}
	if err := ad.Check(context.Background()); !provider.IsAuthError(err) {
		t.Fatalf("check without token source should be an auth error, got %v", err)
	}
	if len(Scopes) != 1 || Scopes[0] != "https://mail.google.com/" {
		t.Fatalf("scopes %v", Scopes)
	}
}

func TestFirstSyncBackfillNewestFirst(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	m := f.seed(5)
	f.modify(m[4].ID, []string{"UNREAD", "IMPORTANT"}, nil)
	f.modify(m[3].ID, []string{"STARRED", "Label_2"}, []string{"CATEGORY_PERSONAL"})
	f.modify(m[2].ID, []string{"SENT"}, []string{"INBOX"})
	f.modify(m[1].ID, []string{"SPAM", "UNREAD"}, []string{"INBOX"})
	f.modify(m[0].ID, []string{"TRASH"}, []string{"INBOX"})
	f.add(&fakeMsg{Labels: []string{"CHAT"}, Internal: base.Add(-time.Hour), Headers: hdrs("a@b.c", "you@gmail.com", "chat", "chat@x")})
	wantHistory := f.historyID

	a := f.adapter(srv)
	sink := &recSink{}
	res, err := a.Sync(context.Background(), nil, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.calls) < 2 || sink.calls[0] != "folders" || sink.calls[1] != "upsert" {
		t.Fatalf("first call order %v: folders must come before messages", sink.calls)
	}
	if got := ids(sink.upserts); !reflect.DeepEqual(got, []string{m[4].ID, m[3].ID}) {
		t.Fatalf("first page %v, want newest first %v", got, []string{m[4].ID, m[3].ID})
	}
	if !res.More || res.Progress <= 0 || res.Progress >= 1 {
		t.Fatalf("more=%v progress=%v", res.More, res.Progress)
	}
	st := decodeState(t, res.State)
	if st.HistoryID != fmt.Sprint(wantHistory) || st.Backfill == nil || st.Backfill.PageToken == "" {
		t.Fatalf("state %s", res.State)
	}

	// Folder mapping.
	folders := sink.folders[0]
	byID := map[string]provider.Folder{}
	var order []string
	for _, fo := range folders {
		byID[fo.RemoteID] = fo
		order = append(order, fo.RemoteID)
	}
	wantOrder := []string{"INBOX", "STARRED", "IMPORTANT", "SENT", "DRAFT", "SPAM", "TRASH", "Label_1", "Label_2", "Label_3", "Label_4"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("folders %v want %v", order, wantOrder)
	}
	if fo := byID["INBOX"]; fo.Role != provider.RoleInbox || fo.Name != "Inbox" || fo.Total != 2 || fo.Unread != 1 {
		t.Fatalf("inbox %+v", fo)
	}
	if fo := byID["DRAFT"]; fo.Role != provider.RoleDrafts || fo.Total != 0 {
		t.Fatalf("drafts %+v", fo)
	}
	if fo := byID["Label_2"]; fo.Name != "Acme" || fo.Path != "Clients/Acme" || fo.ParentRemoteID != "Label_1" || fo.Role != provider.RoleCustom || fo.Total != -1 {
		t.Fatalf("nested label %+v", fo)
	}
	if fo := byID["Label_3"]; fo.Name != "Receipts/2024" || fo.ParentRemoteID != "" {
		t.Fatalf("orphan nested label %+v", fo)
	}

	// Message mapping.
	m4 := sink.upserts[0]
	if m4.Seen || m4.Flagged || !reflect.DeepEqual(m4.FolderRemoteIDs, []string{"INBOX", "IMPORTANT"}) || m4.ProviderThreadID != m[4].ThreadID {
		t.Fatalf("m4 %+v", m4)
	}
	if m4.Subject != "Message 4" || m4.From == nil || m4.From.Email != "s4@example.com" || m4.From.Name != "Sender 4" || m4.MessageID != "m4@example.com" {
		t.Fatalf("m4 headers %+v", m4)
	}
	if m4.ReceivedAt != m[4].Internal || m4.Snippet != "Hello number 4" || m4.Size == 0 {
		t.Fatalf("m4 meta %+v", m4)
	}
	m3 := sink.upserts[1]
	if !m3.Seen || !m3.Flagged || !reflect.DeepEqual(m3.FolderRemoteIDs, []string{"INBOX", "STARRED", "Label_2"}) {
		t.Fatalf("m3 %+v", m3)
	}

	lists := f.requests(http.MethodGet, apiPrefix+"/messages")
	if q := lists[0].Query; q["includeSpamTrash"][0] != "true" || q["maxResults"][0] != "2" || !strings.Contains(q["q"][0], "-in:chats") {
		t.Fatalf("list query %v", q)
	}

	// Second page: folders unchanged → not reported again.
	sink.reset()
	res, err = a.Sync(context.Background(), res.State, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sink.calls, []string{"upsert"}) || !reflect.DeepEqual(ids(sink.upserts), []string{m[2].ID, m[1].ID}) || !res.More {
		t.Fatalf("page 2 calls=%v ids=%v more=%v", sink.calls, ids(sink.upserts), res.More)
	}
	if !hasLabel(sink.upserts[1].FolderRemoteIDs, "SPAM") {
		t.Fatalf("spam message folders %v", sink.upserts[1].FolderRemoteIDs)
	}

	sink.reset()
	res, err = a.Sync(context.Background(), res.State, sink, provider.SyncOptions{BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(sink.upserts), []string{m[0].ID}) || res.More || res.Progress != 1 {
		t.Fatalf("page 3 ids=%v more=%v progress=%v", ids(sink.upserts), res.More, res.Progress)
	}
	if st := decodeState(t, res.State); st.Backfill != nil || st.HistoryID != fmt.Sprint(wantHistory) {
		t.Fatalf("final state %s", res.State)
	}
	if f.batchRequests == 0 || f.innerGets != 5 {
		t.Fatalf("batch requests=%d inner gets=%d", f.batchRequests, f.innerGets)
	}
	if len(res.State) > 512 {
		t.Fatalf("state too large: %d bytes", len(res.State))
	}
}
