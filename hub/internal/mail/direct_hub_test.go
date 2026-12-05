package mail

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// ─── deterministic IDs ───

func TestDeterministicIDs(t *testing.T) {
	want := func(prefix, s string) string {
		h := sha256.Sum256([]byte(s))
		return prefix + "_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:]))[:26]
	}
	if got := FolderID("mbx_1", "INBOX"); got != want("fld", "mbx_1\x00INBOX") {
		t.Fatalf("folder id %s", got)
	}
	ref := provider.MessageRef{RemoteID: "7:42", FolderRemoteID: "INBOX"}
	if got := MessageID("mbx_1", ref); got != want("msg", "mbx_1\x00INBOX\x0042") && got != want("msg", "mbx_1\x00"+ref.Key()) {
		t.Fatalf("message id %s", got)
	}
	if MessageID("mbx_1", ref) != want("msg", "mbx_1\x00"+ref.Key()) {
		t.Fatal("message id must hash mailboxId + NUL + MessageRef.Key()")
	}
	if MarkID("abc@x") != want("mrk", "abc@x") || SenderID("Ann@X.com") != want("snd", "ann@x.com") {
		t.Fatal("mark / sender ids")
	}
	if !regexp.MustCompile(`^fld_[a-z2-7]{26}$`).MatchString(FolderID("a", "b")) {
		t.Fatal("format")
	}

	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	rows, err := e.s.listFolderRows(e.ctx, e.d.Store.R, userA, f.mbx.ID)
	if err != nil || len(rows) == 0 {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID != FolderID(f.mbx.ID, r.RemoteID) {
			t.Fatalf("folder %s has id %s", r.RemoteID, r.ID)
		}
	}
	m := e.msgByHeader(userA, "t1@x")
	if m.ID != MessageID(f.mbx.ID, m.ref()) {
		t.Fatalf("message id %s for ref %+v", m.ID, m.ref())
	}
	// A taken ID (a reconciled copy keeping its identity) falls back to a random one.
	if id, err := e.s.newMessageID(e.ctx, e.d.Store.R, f.mbx.ID, m.ref()); err != nil || id == m.ID || !strings.HasPrefix(id, "msg_") {
		t.Fatalf("fallback id %q %v", id, err)
	}
}

// ─── marks ───

func markCount(e *testEnv, userID string) int {
	var n int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_marks WHERE user_id = ?`, userID).Scan(&n)
	return n
}

func postMarks(e *testEnv, userID string, updates ...map[string]any) []mailapi.Mark {
	e.t.Helper()
	resp, b := e.do(http.MethodPost, "/api/v1/marks", userID, map[string]any{"updates": updates})
	if resp.StatusCode != 200 {
		e.t.Fatalf("POST /marks: %d %s", resp.StatusCode, b)
	}
	var out struct {
		Marks []mailapi.Mark `json:"marks"`
	}
	_ = json.Unmarshal(b, &out)
	return out.Marks
}

func TestMarksDriveThreadState(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	seq := e.head()
	e.mustOK(e.exec(userA, cmdPin("p1", true, f.thread)))
	if markCount(e, userA) != 2 {
		t.Fatalf("pin should mark both messages, marks=%d", markCount(e, userA))
	}
	cs := e.changesSince(userA, seq)
	if countEntity(cs, "mark", "upsert") != 2 || countEntity(cs, "thread", "upsert") == 0 {
		t.Fatalf("changes: %d marks, %d threads", countEntity(cs, "mark", "upsert"), countEntity(cs, "thread", "upsert"))
	}
	var list struct {
		Marks []mailapi.Mark `json:"marks"`
	}
	if e.getJSON("/api/v1/marks", userA, &list) != 200 || len(list.Marks) != 2 || !list.Marks[0].Pinned ||
		list.Marks[0].ID != MarkID(list.Marks[0].MessageIDHeader) {
		t.Fatalf("GET /marks %+v", list)
	}
	// Any message pinned → the thread is pinned.
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"<T1@X>"}, "pinned": false})
	if th := e.threads(userA, "inbox")[0]; !th.Pinned {
		t.Fatal("one pinned message keeps the thread pinned")
	}
	seq = e.head()
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"t2@x"}, "pinned": false})
	if th := e.threads(userA, "inbox")[0]; th.Pinned {
		t.Fatal("thread still pinned")
	}
	if markCount(e, userA) != 0 || countEntity(e.changesSince(userA, seq), "mark", "delete") != 1 {
		t.Fatal("empty marks must be deleted (with a change-log delete)")
	}
	// snoozedUntil / followUpAt are the max over the messages; null clears.
	t1, t3 := store_fmt(e.clock.now().Add(time.Hour)), store_fmt(e.clock.now().Add(3*time.Hour))
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"t1@x"}, "snoozedUntil": t1, "followUpAt": t3},
		map[string]any{"messageIdHeaders": []string{"t2@x"}, "snoozedUntil": t3, "followUpAt": t1})
	sn := e.threads(userA, "snoozed")
	if len(sn) != 1 || sn[0].SnoozedUntil != t3 || sn[0].FollowUpAt != t3 {
		t.Fatalf("aggregate: %s", jsonOf(sn))
	}
	marks := postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"t1@x", "t2@x"}, "snoozedUntil": nil})
	if len(marks) != 2 || marks[0].SnoozedUntil != "" || marks[0].FollowUpSetAt == "" {
		t.Fatalf("clear: %+v", marks)
	}
	if len(e.threads(userA, "inbox")) != 1 {
		t.Fatal("unsnoozed thread back in inbox")
	}
	// Mark keys of messages that aren't here are kept (other engines have them).
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"elsewhere@x"}, "muted": true})
	if markCount(e, userA) != 3 {
		t.Fatalf("marks = %d", markCount(e, userA))
	}
	// Validation and isolation.
	if r, _ := e.do(http.MethodPost, "/api/v1/marks", userA, map[string]any{"updates": []map[string]any{{"messageIdHeaders": []string{}}}}); r.StatusCode != 400 {
		t.Fatalf("empty ids: %d", r.StatusCode)
	}
	if r, _ := e.do(http.MethodPost, "/api/v1/marks", userA, map[string]any{"updates": []map[string]any{{"messageIdHeaders": []string{"a@b"}, "snoozedUntil": "soon"}}}); r.StatusCode != 400 {
		t.Fatalf("bad time: %d", r.StatusCode)
	}
	var other struct {
		Marks []mailapi.Mark `json:"marks"`
	}
	e.getJSON("/api/v1/marks", userB, &other)
	if len(other.Marks) != 0 {
		t.Fatal("marks leak across users")
	}
	boot, err := e.srv.Bootstrap(e.ctx, &core.Principal{UserID: userA})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"marks", "senders", "folderPrefs"} {
		if _, ok := boot[k]; !ok {
			t.Fatalf("bootstrap key %s missing", k)
		}
	}
}

func TestSchedulerRunsOnMarks(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	until := store_fmt(e.clock.now().Add(time.Hour))
	// Snoozed by another engine through POST /marks; a second mark has no local message.
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"t1@x", "t2@x"}, "snoozedUntil": until},
		map[string]any{"messageIdHeaders": []string{"remote-only@x"}, "snoozedUntil": until})
	if e.s.sched.len() != 1 {
		t.Fatalf("one timer per (user, time): %d", e.s.sched.len())
	}
	// Timers reload from the marks.
	e.s.sched = newScheduler(e.clock.now)
	if err := e.s.loadSchedule(e.ctx); err != nil || e.s.sched.len() != 1 {
		t.Fatalf("reload: %d %v", e.s.sched.len(), err)
	}
	e.clock.advance(time.Hour + time.Second)
	e.s.runDueTimers(e.ctx)
	if in := e.threads(userA, "inbox"); len(in) != 1 || in[0].SnoozedUntil != "" {
		t.Fatalf("not woken: %s", jsonOf(in))
	}
	notes := e.notes.take()
	if len(notes) != 2 {
		t.Fatalf("notifications: %+v", notes)
	}
	var local, remote *core.Notification
	for i := range notes {
		if notes[i].ThreadID != "" {
			local = &notes[i]
		} else {
			remote = &notes[i]
		}
	}
	if local == nil || local.Kind != core.NotifySnooze || local.ThreadID != f.thread || local.MessageIDHeader != "t2@x" {
		t.Fatalf("local wake-up: %+v", local)
	}
	if remote == nil || remote.Kind != core.NotifySnooze || remote.MessageIDHeader != "remote-only@x" {
		t.Fatalf("remote wake-up: %+v", remote)
	}
	if markCount(e, userA) != 0 {
		t.Fatal("snooze marks should be cleared")
	}

	// Follow-up set on sent mail the Hub never sees (watch mode): fires by Message-ID.
	at := e.clock.now().Add(time.Hour)
	if err := e.s.OnSent(e.ctx, userA, mailapi.SentInfo{MailboxID: f.mbx.ID, MessageIDHeader: "<out-x@me>", FollowUpAt: &at,
		To: []mailapi.Address{{Email: "pat@x.com"}}, SentAt: e.clock.now()}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(2 * time.Hour)
	e.s.runDueTimers(e.ctx)
	notes = e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifyFollowUp || notes[0].MessageIDHeader != "out-x@me" {
		t.Fatalf("follow-up: %+v", notes)
	}
	// A reply referencing a message with a follow-up mark cancels it (no local thread needed).
	at2 := e.clock.now().Add(time.Hour)
	if err := e.s.OnSent(e.ctx, userA, mailapi.SentInfo{MailboxID: f.mbx.ID, MessageIDHeader: "out-y@me", FollowUpAt: &at2, SentAt: e.clock.now()}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Minute)
	f.acct.Deliver("INBOX", msg("reply-y@x", "Re: hi", addr("Pat", "pat@x.com"), e.clock.now(), replyTo("out-y@me")))
	e.sync(f.mbx.ID)
	e.notes.take()
	e.clock.advance(2 * time.Hour)
	e.s.runDueTimers(e.ctx)
	for _, n := range e.notes.take() {
		if n.Kind == core.NotifyFollowUp {
			t.Fatal("follow-up fired despite a reply")
		}
	}
}

func TestMutedRepliesByMarks(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	// Muted on a device; the Hub (watch mode) doesn't have the original.
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"orig@x"}, "muted": true})
	acct.Deliver("INBOX", msg("r1@x", "Re: chatter", addr("Bob", "bob@x.com"), e.clock.now(), replyTo("orig@x")))
	e.sync(mbx.ID)
	if m := e.msgByHeader(userA, "r1@x"); m.InInbox {
		t.Fatal("reply to a muted message should be archived")
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("muted reply notified")
	}
	ms, _ := e.s.loadMarks(e.ctx, e.d.Store.R, userA, []string{"r1@x"})
	if ms["r1@x"] == nil || !ms["r1@x"].Muted {
		t.Fatal("the reply should be marked muted too")
	}
	// The next reply only references r1: still muted.
	acct.Deliver("INBOX", msg("r2@x", "Re: chatter", addr("Bob", "bob@x.com"), e.clock.now(), func(m *provider.Message) { m.InReplyTo = "r1@x" }))
	e.sync(mbx.ID)
	if m := e.msgByHeader(userA, "r2@x"); m.InInbox {
		t.Fatal("chain stays muted")
	}
}

func TestScreenerWithMarksAndSenders(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.settings.set(userA, "screener", true)
	seq := e.head()
	acct.Deliver("INBOX", msg("s1@x", "Hi", addr("New", "new@stranger.com"), e.clock.now()))
	e.sync(mbx.ID)
	if len(e.threads(userA, "screener")) != 1 || len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("first-time sender not screened")
	}
	ms, _ := e.s.loadMarks(e.ctx, e.d.Store.R, userA, []string{"s1@x"})
	if ms["s1@x"] == nil || !ms["s1@x"].Screened {
		t.Fatal("screened mark missing")
	}
	snd, _ := e.s.loadSenders(e.ctx, e.d.Store.R, userA, []string{"new@stranger.com"})
	if snd["new@stranger.com"] == nil || snd["new@stranger.com"].Screening != "pending" {
		t.Fatalf("sender %+v", snd)
	}
	cs := e.changesSince(userA, seq)
	if countEntity(cs, "mark", "upsert") == 0 || countEntity(cs, "sender", "upsert") == 0 {
		t.Fatal("mark/sender changes missing")
	}
	// A decision from any engine (POST /senders) releases the thread.
	resp, b := e.do(http.MethodPost, "/api/v1/senders", userA, map[string]any{"email": "New@Stranger.com", "screening": "allowed"})
	if resp.StatusCode != 200 {
		t.Fatalf("POST /senders %d %s", resp.StatusCode, b)
	}
	var sender mailapi.Sender
	_ = json.Unmarshal(b, &sender)
	if sender.ID != SenderID("new@stranger.com") || sender.Screening != "allowed" || sender.Email != "new@stranger.com" {
		t.Fatalf("sender %+v", sender)
	}
	if len(e.threads(userA, "inbox")) != 1 || len(e.threads(userA, "screener")) != 0 {
		t.Fatal("allowed sender still screened")
	}
	if ms, _ := e.s.loadMarks(e.ctx, e.d.Store.R, userA, []string{"s1@x"}); ms["s1@x"] != nil {
		t.Fatal("screened mark should be cleared")
	}
	// Known later senders are not screened.
	acct.Deliver("INBOX", msg("s2@x", "Again", addr("New", "new@stranger.com"), e.clock.now()))
	e.sync(mbx.ID)
	if len(e.threads(userA, "screener")) != 0 {
		t.Fatal("allowed sender screened again")
	}
}

func TestSendersSplitFromContacts(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	seq := e.head()
	e.mustOK(e.exec(userA, mailapi.Command{ID: "v1", Type: "sender.vip", Email: "Ann@X.com", VIP: bp(true)}))
	var list struct {
		Senders []mailapi.Sender `json:"senders"`
	}
	if e.getJSON("/api/v1/senders", userA, &list) != 200 || len(list.Senders) != 1 || !list.Senders[0].VIP ||
		list.Senders[0].Email != "ann@x.com" || list.Senders[0].Screening != "none" {
		t.Fatalf("senders %+v", list)
	}
	cs := e.changesSince(userA, seq)
	if countEntity(cs, "sender", "upsert") != 1 || countEntity(cs, "contact", "upsert") == 0 {
		t.Fatal("sender/contact changes")
	}
	if th := e.threads(userA, "inbox"); !th[0].IsVIP {
		t.Fatal("VIP thread")
	}
	var contacts struct {
		Contacts []Contact `json:"contacts"`
	}
	e.getJSON("/api/v1/contacts?q=ann", userA, &contacts)
	if len(contacts.Contacts) != 1 || !contacts.Contacts[0].VIP || contacts.Contacts[0].MessageCount != 1 {
		t.Fatalf("contact flags come from senders, stats stay: %+v", contacts)
	}
	// PATCH /contacts writes the sender decision.
	if r, b := e.do(http.MethodPatch, "/api/v1/contacts/"+contacts.Contacts[0].ID, userA, map[string]any{"allowImages": true, "name": "Ann A."}); r.StatusCode != 200 {
		t.Fatalf("patch contact %d %s", r.StatusCode, b)
	}
	snd, _ := e.s.loadSenders(e.ctx, e.d.Store.R, userA, []string{"ann@x.com"})
	if snd["ann@x.com"] == nil || !snd["ann@x.com"].AllowImages {
		t.Fatal("allowImages not stored as sender decision")
	}
	// Removing every decision deletes the sender row.
	seq = e.head()
	e.mustOK(e.exec(userA, mailapi.Command{ID: "v2", Type: "sender.vip", Email: "ann@x.com", VIP: bp(false)},
		mailapi.Command{ID: "v3", Type: "sender.allowImages", Email: "ann@x.com", Allow: bp(false)}))
	if snd, _ := e.s.loadSenders(e.ctx, e.d.Store.R, userA, []string{"ann@x.com"}); len(snd) != 0 {
		t.Fatal("empty sender kept")
	}
	if countEntity(e.changesSince(userA, seq), "sender", "delete") != 1 {
		t.Fatal("sender delete change")
	}
	if r, _ := e.do(http.MethodPost, "/api/v1/senders", userA, map[string]any{"email": "nope"}); r.StatusCode != 400 {
		t.Fatal("invalid email accepted")
	}
	if r, _ := e.do(http.MethodPost, "/api/v1/senders", userA, map[string]any{"email": "a@b.c", "screening": "maybe"}); r.StatusCode != 400 {
		t.Fatal("invalid screening accepted")
	}
}

// ─── folder prefs ───

func TestFolderPrefs(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	inbox := FolderID(mbx.ID, "INBOX")
	seq := e.head()
	resp, b := e.do(http.MethodPatch, "/api/v1/folders/"+inbox, userA, map[string]any{"favorite": true, "sortOrder": 7})
	if resp.StatusCode != 200 {
		t.Fatalf("patch %d %s", resp.StatusCode, b)
	}
	cs := e.changesSince(userA, seq)
	if countEntity(cs, "folderPref", "upsert") != 1 || countEntity(cs, "folder", "upsert") != 1 {
		t.Fatal("folderPref + folder changes")
	}
	var prefs struct {
		FolderPrefs []mailapi.FolderPref `json:"folderPrefs"`
	}
	e.getJSON("/api/v1/folder-prefs", userA, &prefs)
	if len(prefs.FolderPrefs) != 1 || prefs.FolderPrefs[0].ID != inbox || prefs.FolderPrefs[0].MailboxID != mbx.ID ||
		!prefs.FolderPrefs[0].Favorite || prefs.FolderPrefs[0].SortOrder != 7 {
		t.Fatalf("prefs %+v", prefs)
	}
	var folders struct {
		Folders []Folder `json:"folders"`
	}
	e.getJSON("/api/v1/folders", userA, &folders)
	for _, f := range folders.Folders {
		if f.ID == inbox && (!f.Favorite || f.SortOrder != 7) {
			t.Fatalf("listing ignores prefs: %+v", f)
		}
	}
	// A folder this Hub doesn't have yet (another engine's): stored by id.
	future := FolderID(mbx.ID, "Projects")
	if r, b := e.do(http.MethodPatch, "/api/v1/folders/"+future, userA, map[string]any{"hidden": true}); r.StatusCode != 200 {
		t.Fatalf("unknown folder pref %d %s", r.StatusCode, b)
	}
	acct.AddFolder("Projects", "Projects", provider.RoleCustom)
	e.sync(mbx.ID)
	e.getJSON("/api/v1/folders", userA, &folders)
	found := false
	for _, f := range folders.Folders {
		if f.ID == future {
			found = f.Hidden
		}
	}
	if !found {
		t.Fatal("pref not applied once the folder appeared")
	}
	ps, _ := e.s.loadFolderPrefs(e.ctx, e.d.Store.R, userA, []string{future})
	if ps[future] == nil || ps[future].MailboxID != mbx.ID {
		t.Fatal("pref mailbox filled in when the folder appeared")
	}
	if r, _ := e.do(http.MethodPatch, "/api/v1/folders/nope", userA, map[string]any{"hidden": true}); r.StatusCode != 404 {
		t.Fatal("non-folder id accepted")
	}
}

// ─── thread lookup & notifications ───

func TestThreadLookupAndNotificationHeader(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	var out ThreadLookup
	if code := e.getJSON("/api/v1/threads/lookup?messageIdHeader="+"%3CT2@X%3E", userA, &out); code != 200 {
		t.Fatalf("lookup %d", code)
	}
	if out.ThreadID != f.thread || out.MessageID != e.msgByHeader(userA, "t2@x").ID {
		t.Fatalf("lookup %+v", out)
	}
	if code := e.getJSON("/api/v1/threads/lookup?messageIdHeader=missing@x", userA, nil); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	if code := e.getJSON("/api/v1/threads/lookup?messageIdHeader=t2@x", userB, nil); code != 404 {
		t.Fatalf("other user: %d", code)
	}
	if code := e.getJSON("/api/v1/threads/lookup", userA, nil); code != 400 {
		t.Fatalf("no header: %d", code)
	}
	e.notes.take()
	f.acct.Deliver("INBOX", msg("<N1@x>", "News", addr("Cy", "cy@x.com"), e.clock.now()))
	e.sync(f.mbx.ID)
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].MessageIDHeader != "N1@x" {
		t.Fatalf("notification header: %+v", notes)
	}
}

// ─── vault ───

type recordingAuth struct {
	fakeAuth
	mu     sync.Mutex
	events []string
}

func (a *recordingAuth) RecordSecurityEvent(_ context.Context, r *http.Request, userID, kind, detail string) {
	a.mu.Lock()
	a.events = append(a.events, userID+"|"+kind+"|"+detail)
	a.mu.Unlock()
}

func TestVaultMailboxes(t *testing.T) {
	imapA, gm, ms := imapAccount("me@example.com"), gmailAccount("me@gmail.com"), imapAccount("me@outlook.com")
	ms.Kind = provider.KindMicrosoft
	e := newTestEnv(t, imapA, gm, ms)
	rec := &recordingAuth{}
	e.d.Auth = rec
	e.d.Config.Google.ClientID, e.d.Config.Google.ClientSecret = "gid", "gsecret"
	e.d.Config.Microsoft.ClientID, e.d.Config.Microsoft.Tenant = "mid", "common"
	e.addMailbox(userA, imapA)
	for _, a := range []struct {
		acct  string
		kind  provider.Kind
		token string
	}{{"me@gmail.com", provider.KindGmail, "rt-google"}, {"me@outlook.com", provider.KindMicrosoft, "rt-ms"}} {
		if _, err := e.s.createMailbox(e.ctx, userA, newMailbox{Kind: a.kind, Email: a.acct,
			Creds: mailboxCreds{OAuth: &oauth2.Token{AccessToken: "at", RefreshToken: a.token}}}); err != nil {
			t.Fatal(err)
		}
	}
	// Browser cookie sessions and web clients never get credentials.
	resp, _ := e.doCookie(http.MethodGet, "/api/v1/vault/mailboxes", userA)
	if resp.StatusCode != 403 {
		t.Fatalf("cookie session: %d", resp.StatusCode)
	}
	if r, _ := e.do(http.MethodGet, "/api/v1/vault/mailboxes", userA, nil); r.StatusCode != 403 {
		t.Fatalf("web bearer: %d", r.StatusCode)
	}
	if len(rec.events) != 0 {
		t.Fatal("refused requests must not count as access")
	}
	r, b := e.do(http.MethodGet, "/api/v1/vault/mailboxes", userA, nil, "X-Test-Client", core.ClientDesktop)
	if r.StatusCode != 200 {
		t.Fatalf("desktop: %d %s", r.StatusCode, b)
	}
	var out struct {
		Mailboxes []VaultMailbox `json:"mailboxes"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Mailboxes) != 3 {
		t.Fatalf("vault %s", b)
	}
	byProv := map[string]VaultMailbox{}
	for _, m := range out.Mailboxes {
		byProv[m.Provider] = m
		if m.UpdatedAt == "" || m.MailboxID == "" {
			t.Fatalf("vault entry %+v", m)
		}
	}
	if v := byProv["imap"]; v.Password != "secret" || v.IMAP == nil || v.Username != "me@example.com" || v.OAuth != nil {
		t.Fatalf("imap %+v", v)
	}
	g := byProv["gmail"].OAuth
	if g == nil || g.RefreshToken != "rt-google" || g.ClientID != "gid" || g.ClientSecret != "gsecret" ||
		!strings.Contains(g.TokenURL, "google") || !contains(g.Scopes, "https://mail.google.com/") || len(g.IMAPScopes) != 0 {
		t.Fatalf("gmail %+v", g)
	}
	m := byProv["microsoft"].OAuth
	if m == nil || m.RefreshToken != "rt-ms" || m.ClientID != "mid" || m.ClientSecret != "" || !strings.Contains(m.TokenURL, "login.microsoftonline.com/common") ||
		!contains(m.IMAPScopes, "https://outlook.office.com/IMAP.AccessAsUser.All") || !contains(m.IMAPScopes, "offline_access") {
		t.Fatalf("microsoft %+v", m)
	}
	if len(rec.events) != 1 || !strings.HasPrefix(rec.events[0], userA+"|vault_access|3 mailboxes") {
		t.Fatalf("security events %v", rec.events)
	}
	// Mobile clients too; other users see only their own (none).
	r, b = e.do(http.MethodGet, "/api/v1/vault/mailboxes", userB, nil, "X-Test-Client", core.ClientIOS)
	if r.StatusCode != 200 || !strings.Contains(string(b), `"mailboxes":[]`) {
		t.Fatalf("other user %d %s", r.StatusCode, b)
	}
}

// doCookie performs a request authenticated like a browser (session cookie).
func (e *testEnv) doCookie(method, path, userID string) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.http.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "test_user", Value: userID})
	if method != http.MethodGet {
		req.Header.Set("X-MC-Client", "web")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf [1 << 16]byte
	n, _ := resp.Body.Read(buf[:])
	return resp, buf[:n]
}
