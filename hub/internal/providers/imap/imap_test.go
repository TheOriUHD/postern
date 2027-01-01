package imap

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

func TestFirstSyncFoldersFirstNewestFirstInBatches(t *testing.T) {
	e := newEnv(t, envOpts{})
	base := e.clock.Now().Add(-48 * time.Hour)
	for i := 0; i < 25; i++ {
		e.add("INBOX", "inbox "+string(rune('A'+i)), base.Add(time.Duration(i)*time.Hour))
	}
	for i := 0; i < 3; i++ {
		e.add("Sent", "sent", base.Add(time.Duration(i)*time.Hour), goimap.FlagSeen)
	}
	a := e.adapter()
	sink := &recSink{}
	res, err := a.Sync(context.Background(), nil, sink, provider.SyncOptions{BatchSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	calls := sink.take()
	if len(calls) == 0 || calls[0].kind != "folders" {
		t.Fatalf("first call must report folders, got %+v", calls)
	}
	roles := map[string]provider.FolderRole{}
	for _, f := range calls[0].folders {
		roles[f.RemoteID] = f.Role
	}
	for name, want := range map[string]provider.FolderRole{"INBOX": provider.RoleInbox, "Sent": provider.RoleSent, "Drafts": provider.RoleDrafts, "Trash": provider.RoleTrash, "Junk": provider.RoleSpam, "Archive": provider.RoleArchive} {
		if roles[name] != want {
			t.Errorf("role of %s = %q, want %q", name, roles[name], want)
		}
	}
	for _, c := range calls[1:] {
		if c.kind == "upsert" && len(c.msgs) > 10 {
			t.Errorf("batch of %d exceeds BatchSize", len(c.msgs))
		}
	}
	if !res.More || res.Progress <= 0 || res.Progress >= 1 {
		t.Fatalf("expected More with partial progress, got More=%v Progress=%v", res.More, res.Progress)
	}
	all := upserts(calls)
	state := res.State
	for res.More {
		res, err = a.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		state = res.State
		all = append(all, upserts(sink.take())...)
	}
	if res.Progress != 1 {
		t.Errorf("final progress %v", res.Progress)
	}
	var inbox []goimap.UID
	seen := map[string]bool{}
	for _, m := range all {
		if seen[m.Ref.Key()] {
			t.Fatalf("duplicate upsert %s", m.Ref.Key())
		}
		seen[m.Ref.Key()] = true
		if m.Ref.FolderRemoteID == "INBOX" {
			inbox = append(inbox, uidOf(t, m.Ref))
		}
	}
	if len(inbox) != 25 || len(all) != 28 {
		t.Fatalf("got %d inbox / %d total messages", len(inbox), len(all))
	}
	if !sort.SliceIsSorted(inbox, func(i, j int) bool { return inbox[i] > inbox[j] }) {
		t.Errorf("inbox not newest first: %v", inbox)
	}
	// Metadata.
	m := all[0]
	if m.From == nil || !strings.HasPrefix(m.From.Email, "sender") || m.Subject == "" || m.MessageID == "" || m.Size == 0 {
		t.Errorf("incomplete metadata: %+v", m)
	}
	if m.Headers.Get("List-Unsubscribe") == "" {
		t.Errorf("List-Unsubscribe header missing: %v", m.Headers)
	}
	if len(m.FolderRemoteIDs) != 1 || m.FolderRemoteIDs[0] != m.Ref.FolderRemoteID {
		t.Errorf("FolderRemoteIDs = %v", m.FolderRemoteIDs)
	}
	// Recent small messages carry Raw (saves FetchRaw round trips).
	if len(m.Raw) == 0 && m.Snippet == "" {
		t.Errorf("expected Raw or Snippet on recent message")
	}

	// A quiet second pass reports nothing new.
	if _, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if cs := sink.take(); len(upserts(cs)) != 0 || len(deletes(cs)) != 0 {
		t.Errorf("unexpected changes on idle sync: %+v", cs)
	}
}

func TestIncrementalNewMailFlagsAndExpunge(t *testing.T) {
	e := newEnv(t, envOpts{})
	base := e.clock.Now().Add(-10 * 24 * time.Hour)
	var uids []goimap.UID
	for i := 0; i < 150; i++ { // > 2 flag buckets
		uids = append(uids, e.add("INBOX", "m", base.Add(time.Duration(i)*time.Minute)))
	}
	a := e.adapter()
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{BatchSize: 50})
	sink.take()

	// New mail.
	n1 := e.add("INBOX", "fresh one", e.clock.Now())
	n2 := e.add("INBOX", "fresh two", e.clock.Now())
	state = syncAll(t, a, state, sink, provider.SyncOptions{Folders: []string{"INBOX"}})
	cs := sink.take()
	got := upserts(cs)
	if len(got) != 2 || uidOf(t, got[0].Ref) != n2 || uidOf(t, got[1].Ref) != n1 {
		t.Fatalf("new mail upserts (newest first) = %v", got)
	}
	if len(got[1].Raw) == 0 || !bytes.Contains(got[1].Raw, []byte("fresh one")) {
		t.Errorf("new mail should carry Raw")
	}
	if len(flagsOf(cs)) != 0 {
		t.Errorf("no flag changes expected yet, got %d", len(flagsOf(cs)))
	}

	// Flag change by another client on an old message (bucket of uid 3)
	// and a keyword on another.
	e.mbox("INBOX").SetFlags(uids[2], goimap.StoreFlagsAdd, goimap.FlagSeen, goimap.FlagFlagged)
	e.mbox("INBOX").SetFlags(uids[140], goimap.StoreFlagsAdd, goimap.Flag("$project"))
	e.clock.Advance(7 * time.Hour) // also triggers the full resync
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	ups := flagsOf(sink.take())
	var hit3, hit140 bool
	for _, u := range ups {
		switch uidOf(t, u.Ref) {
		case uids[2]:
			hit3 = u.Seen && u.Flagged
		case uids[140]:
			hit140 = len(u.Keywords) == 1 && strings.EqualFold(u.Keywords[0], "$project")
		}
		if u := uidOf(t, u.Ref); u >= 64 && u < 128 {
			t.Errorf("unchanged bucket reported (uid %d)", u)
		}
	}
	if !hit3 || !hit140 {
		t.Fatalf("flag updates missing: %+v", ups)
	}

	// Recent-window resync (no full resync): only due after a minute.
	e.mbox("INBOX").SetFlags(n2, goimap.StoreFlagsAdd, goimap.FlagAnswered)
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	if ups := flagsOf(sink.take()); len(ups) != 0 {
		t.Errorf("flag resync ran before it was due: %d", len(ups))
	}
	e.clock.Advance(2 * time.Minute)
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	found := false
	for _, u := range flagsOf(sink.take()) {
		if uidOf(t, u.Ref) == n2 && u.Answered {
			found = true
		}
	}
	if !found {
		t.Error("answered flag on new message not reported")
	}

	// Expunge by another client, outside and inside the recent window.
	e.mbox("INBOX").ExpungeUIDs(uids[4], n1)
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	del := deletes(sink.take())
	gone := map[goimap.UID]bool{}
	for _, r := range del {
		gone[uidOf(t, r)] = true
	}
	if !gone[uids[4]] || !gone[n1] || len(gone) != 2 {
		t.Fatalf("deletes = %v", del)
	}
	_ = state
}

func TestUIDValidityResetReportsResetFolder(t *testing.T) {
	e := newEnv(t, envOpts{})
	for i := 0; i < 5; i++ {
		e.add("INBOX", "m", e.clock.Now().Add(-time.Duration(i)*time.Hour))
	}
	a := e.adapter()
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{})
	sink.take()
	e.mbox("INBOX").ResetUIDValidity(e.mbox("INBOX").UIDValidity() + 1000)
	_ = a.Close() // real servers drop sessions on UIDVALIDITY changes
	a = e.adapter()
	syncAll(t, a, state, sink, provider.SyncOptions{})
	cs := sink.take()
	resetAt, firstUpsert := -1, -1
	for i, c := range cs {
		if c.kind == "reset" && c.folder == "INBOX" && resetAt < 0 {
			resetAt = i
		}
		if c.kind == "upsert" && firstUpsert < 0 {
			firstUpsert = i
		}
		if c.kind == "delete" {
			t.Errorf("UIDVALIDITY change must not mass-delete")
		}
	}
	if resetAt < 0 || firstUpsert < resetAt {
		t.Fatalf("expected ResetFolder before re-upserts, calls: %+v", cs)
	}
	if n := len(upserts(cs)); n != 5 {
		t.Errorf("re-upserted %d messages, want 5", n)
	}
}

func TestBackfillBeforeAndExtension(t *testing.T) {
	e := newEnv(t, envOpts{})
	now := e.clock.Now()
	for i := 0; i < 20; i++ {
		e.add("INBOX", "old", now.Add(-time.Duration(90-i)*24*time.Hour)) // 90..71 days ago
	}
	for i := 0; i < 10; i++ {
		e.add("INBOX", "recent", now.Add(-time.Duration(10-i)*24*time.Hour))
	}
	a := e.adapter()
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{BackfillBefore: now.Add(-30 * 24 * time.Hour)})
	if got := upserts(sink.take()); len(got) != 10 {
		t.Fatalf("windowed backfill fetched %d, want 10", len(got))
	}
	// The engine widens the window to the whole history.
	syncAll(t, a, state, sink, provider.SyncOptions{BatchSize: 7})
	got := upserts(sink.take())
	if len(got) != 20 {
		t.Fatalf("extended backfill fetched %d, want 20", len(got))
	}
	for _, m := range got {
		if m.Subject != "old" {
			t.Errorf("unexpected re-fetch of %q", m.Subject)
		}
	}
}

func TestMoveReturnsNewUIDsAndSyncAgrees(t *testing.T) {
	for _, tc := range []struct {
		name string
		caps goimap.CapSet
	}{
		{"MOVE", nil},
		{"COPY+UIDPLUS", capsWithout(goimap.CapMove)},
		{"COPY+EXPUNGE", capsWithout(goimap.CapMove, goimap.CapUIDPlus)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{caps: tc.caps})
			u1 := e.add("INBOX", "one", e.clock.Now())
			u2 := e.add("INBOX", "two", e.clock.Now())
			keep := e.add("INBOX", "keep", e.clock.Now(), goimap.FlagDeleted) // marked by another client
			a := e.adapter()
			sink := &recSink{}
			state := syncAll(t, a, nil, sink, provider.SyncOptions{})
			var refs []provider.MessageRef
			for _, m := range upserts(sink.take()) {
				if u := uidOf(t, m.Ref); u == u1 || u == u2 {
					refs = append(refs, m.Ref)
				}
			}
			res, err := a.Apply(context.Background(), provider.Operation{Kind: provider.OpMove, Refs: refs, TargetFolderRemoteID: "Archive"})
			if err != nil {
				t.Fatal(err)
			}
			if e.mbox("Archive").Len() != 2 || e.mbox("INBOX").Len() != 1 {
				t.Fatalf("after move: archive=%d inbox=%d", e.mbox("Archive").Len(), e.mbox("INBOX").Len())
			}
			if _, ok := e.mbox("INBOX").Raw(keep); !ok {
				t.Fatal("message \\Deleted by another client was expunged")
			}
			wantMoved := tc.caps == nil || tc.caps.Has(goimap.CapUIDPlus)
			if wantMoved && len(res.Moved) != 2 {
				t.Fatalf("Moved = %v", res.Moved)
			}
			for _, nr := range res.Moved {
				if nr.FolderRemoteID != "Archive" {
					t.Errorf("moved to %q", nr.FolderRemoteID)
				}
			}
			syncAll(t, a, state, sink, provider.SyncOptions{})
			cs := sink.take()
			if d := deletes(cs); len(d) != 2 {
				t.Errorf("source deletes = %v", d)
			}
			newRefs := map[string]bool{}
			for _, m := range upserts(cs) {
				newRefs[m.Ref.Key()] = true
			}
			for _, nr := range res.Moved {
				if !newRefs[nr.Key()] {
					t.Errorf("Moved ref %v not seen by the next sync", nr)
				}
			}
		})
	}
}

func capsWithout(remove ...goimap.Cap) goimap.CapSet {
	c := devmail.DefaultIMAPCaps()
	for _, r := range remove {
		delete(c, r)
	}
	return c
}

func refsIn(t *testing.T, a *Adapter, folder string) []provider.MessageRef {
	t.Helper()
	sink := &recSink{}
	syncAll(t, a, nil, sink, provider.SyncOptions{Folders: []string{folder}})
	var refs []provider.MessageRef
	for _, m := range upserts(sink.take()) {
		refs = append(refs, m.Ref)
	}
	return refs
}

func hasFlag(infos []devmail.MessageInfo, uid goimap.UID, flag string) bool {
	for _, m := range infos {
		if m.UID == uint32(uid) {
			for _, f := range m.Flags {
				if strings.EqualFold(f, flag) {
					return true
				}
			}
		}
	}
	return false
}

func TestApplyOperations(t *testing.T) {
	e := newEnv(t, envOpts{})
	u := e.add("INBOX", "target", e.clock.Now())
	a := e.adapter()
	ctx := context.Background()
	refs := refsIn(t, a, "INBOX")
	if len(refs) != 1 {
		t.Fatalf("refs = %v", refs)
	}
	apply := func(op provider.Operation) provider.OperationResult {
		t.Helper()
		op.Refs = refs
		res, err := a.Apply(ctx, op)
		if err != nil {
			t.Fatalf("%s: %v", op.Kind, err)
		}
		if nr, ok := res.Moved[refs[0].Key()]; ok {
			refs = []provider.MessageRef{nr}
		}
		return res
	}
	apply(provider.Operation{Kind: provider.OpSetSeen, Value: true})
	apply(provider.Operation{Kind: provider.OpSetFlagged, Value: true})
	apply(provider.Operation{Kind: provider.OpSetAnswered, Value: true})
	apply(provider.Operation{Kind: provider.OpAddKeyword, Keyword: "$work"})
	infos := e.mbox("INBOX").Messages()
	for _, f := range []string{`\Seen`, `\Flagged`, `\Answered`, "$work"} {
		if !hasFlag(infos, u, f) {
			t.Errorf("flag %s not set: %+v", f, infos)
		}
	}
	apply(provider.Operation{Kind: provider.OpSetSeen, Value: false})
	apply(provider.Operation{Kind: provider.OpRemoveKeyword, Keyword: "$work"})
	infos = e.mbox("INBOX").Messages()
	if hasFlag(infos, u, `\Seen`) || hasFlag(infos, u, "$work") {
		t.Errorf("flags not cleared: %+v", infos)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddKeyword, Keyword: "bad keyword", Refs: refs}); !provider.IsPermanent(err) {
		t.Errorf("invalid keyword: %v", err)
	}
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpAddLabel, Refs: refs}); !errors.Is(err, provider.ErrNotSupported) {
		t.Errorf("labels must be unsupported: %v", err)
	}

	steps := []struct {
		op     provider.Operation
		folder string
	}{
		{provider.Operation{Kind: provider.OpArchive}, "Archive"},
		{provider.Operation{Kind: provider.OpMoveToInbox}, "INBOX"},
		{provider.Operation{Kind: provider.OpTrash}, "Trash"},
		{provider.Operation{Kind: provider.OpMoveToInbox}, "INBOX"},
		{provider.Operation{Kind: provider.OpSpam}, "Junk"},
		{provider.Operation{Kind: provider.OpNotSpam}, "INBOX"},
	}
	for _, s := range steps {
		res := apply(s.op)
		if refs[0].FolderRemoteID != s.folder {
			t.Fatalf("%s: ref now in %q, want %q (moved=%v)", s.op.Kind, refs[0].FolderRemoteID, s.folder, res.Moved)
		}
		if e.mbox(s.folder).Len() != 1 {
			t.Fatalf("%s: %s has %d messages", s.op.Kind, s.folder, e.mbox(s.folder).Len())
		}
	}
	// Spam/not-spam training keywords.
	_, nu, _ := parseRemoteID(refs[0].RemoteID)
	if !hasFlag(e.mbox("INBOX").Messages(), nu, "$NotJunk") {
		t.Error("$NotJunk not set by not_spam")
	}
	apply(provider.Operation{Kind: provider.OpDelete})
	if e.mbox("INBOX").Len() != 0 {
		t.Fatal("permanent delete did not expunge")
	}
	// Gone message → PermanentError.
	if _, err := a.Apply(ctx, provider.Operation{Kind: provider.OpSetSeen, Value: true, Refs: refs}); !provider.IsPermanent(err) {
		t.Errorf("apply on deleted message: %v", err)
	}
}

func TestArchiveCreatesFolderWhenMissing(t *testing.T) {
	e := newEnv(t, envOpts{bare: true})
	e.add("INBOX", "x", e.clock.Now())
	a := e.adapter()
	refs := refsIn(t, a, "INBOX")
	res, err := a.Apply(context.Background(), provider.Operation{Kind: provider.OpArchive, Refs: refs})
	if err != nil {
		t.Fatal(err)
	}
	m, err := e.user.Mailbox("Archive")
	if err != nil || m.Len() != 1 {
		t.Fatalf("Archive not created/filled: %v", err)
	}
	if su := m.SpecialUse(); len(su) != 1 || su[0] != goimap.MailboxAttrArchive {
		t.Errorf("special use = %v", su)
	}
	if len(res.Moved) != 1 {
		t.Errorf("moved = %v", res.Moved)
	}
}

func TestSendSubmitsAndAppendsToSent(t *testing.T) {
	e := newEnv(t, envOpts{})
	a := e.adapter()
	raw := "From: Alice <alice@example.test>\r\nTo: Bob <bob@example.test>\r\nSubject: Hi Bob ✓\r\nMessage-ID: <out1@example.test>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nGrüße!\r\n"
	res, err := a.Send(context.Background(), provider.OutgoingMessage{
		From:               provider.Address{Email: testUser},
		Recipients:         []string{"bob@example.test", "carol@elsewhere.example"},
		Raw:                []byte(raw),
		SentFolderRemoteID: "Sent",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob := e.st.User("bob@example.test")
	inbox, _ := bob.Mailbox("INBOX")
	if inbox.Len() != 1 {
		t.Fatalf("bob inbox = %d", inbox.Len())
	}
	e.mu.Lock()
	d := e.deliveries
	e.mu.Unlock()
	if len(d) != 1 || len(d[0].External) != 1 || d[0].From != testUser {
		t.Fatalf("deliveries = %+v", d)
	}
	sent := e.mbox("Sent").Messages()
	if len(sent) != 1 || !hasFlag(sent, goimap.UID(sent[0].UID), `\Seen`) {
		t.Fatalf("sent copy = %+v", sent)
	}
	if res.Ref == nil || res.Ref.FolderRemoteID != "Sent" {
		t.Fatalf("send result ref = %+v", res.Ref)
	}
	got, err := a.FetchRaw(context.Background(), *res.Ref)
	if err != nil || !bytes.Equal(got, []byte("Bcc: <carol@elsewhere.example>\r\n"+raw)) {
		t.Fatalf("FetchRaw of sent copy: %v %q", err, got)
	}
}

func TestAuthFailureMapsToAuthError(t *testing.T) {
	e := newEnv(t, envOpts{})
	a := e.adapter(func(c *provider.Config) { c.Creds.Password = "wrong" })
	if err := a.Check(context.Background()); !provider.IsAuthError(err) {
		t.Fatalf("Check: %v", err)
	}
	if _, err := a.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{}); !provider.IsAuthError(err) {
		t.Fatalf("Sync: %v", err)
	}
	good := e.adapter()
	if err := good.Check(context.Background()); err != nil {
		t.Fatalf("Check with good credentials: %v", err)
	}
}

func TestXOAUTH2(t *testing.T) {
	e := newEnv(t, envOpts{})
	e.user.SetOAuthToken("good-token")
	ok := e.adapter(func(c *provider.Config) { c.Creds = provider.Credentials{OAuth: staticToken("good-token")} })
	if err := ok.Check(context.Background()); err != nil {
		t.Fatalf("XOAUTH2 with valid token: %v", err)
	}
	bad := e.adapter(func(c *provider.Config) { c.Creds = provider.Credentials{OAuth: staticToken("expired")} })
	if err := bad.Check(context.Background()); !provider.IsAuthError(err) {
		t.Fatalf("XOAUTH2 with bad token: %v", err)
	}
}

func TestFetchRawErrors(t *testing.T) {
	e := newEnv(t, envOpts{})
	e.add("INBOX", "raw", e.clock.Now())
	a := e.adapter()
	refs := refsIn(t, a, "INBOX")
	raw, err := a.FetchRaw(context.Background(), refs[0])
	if err != nil || !bytes.Contains(raw, []byte("Subject: raw")) {
		t.Fatalf("FetchRaw: %v", err)
	}
	stale := refs[0]
	stale.RemoteID = "1:1"
	if _, err := a.FetchRaw(context.Background(), stale); !provider.IsPermanent(err) {
		t.Errorf("stale uidvalidity: %v", err)
	}
	uv, _, _ := parseRemoteID(refs[0].RemoteID)
	missing := provider.MessageRef{RemoteID: remoteID(uv, 999), FolderRemoteID: "INBOX"}
	if _, err := a.FetchRaw(context.Background(), missing); !provider.IsPermanent(err) {
		t.Errorf("missing uid: %v", err)
	}
	if _, err := a.FetchRaw(context.Background(), provider.MessageRef{RemoteID: remoteID(uv, 1), FolderRemoteID: "Nope"}); !provider.IsPermanent(err) {
		t.Errorf("missing folder: %v", err)
	}
}

func TestCreateFolderAndUTF7Names(t *testing.T) {
	e := newEnv(t, envOpts{})
	e.user.EnsureMailbox("Ideen & Entwürfe")
	e.add("Ideen & Entwürfe", "utf7", e.clock.Now())
	a := e.adapter()
	f, err := a.CreateFolder(context.Background(), "Clients", "")
	if err != nil || f.RemoteID != "Clients" || !f.Selectable {
		t.Fatalf("create top-level: %+v %v", f, err)
	}
	child, err := a.CreateFolder(context.Background(), "Acme Ü", "Clients")
	if err != nil {
		t.Fatal(err)
	}
	if child.RemoteID != "Clients/Acme Ü" || child.ParentRemoteID != "Clients" || child.Path != "Clients/Acme Ü" || child.Name != "Acme Ü" {
		t.Fatalf("child folder = %+v", child)
	}
	if _, err := e.user.Mailbox("Clients/Acme Ü"); err != nil {
		t.Fatal("server has no child mailbox")
	}
	refs := refsIn(t, a, "Ideen & Entwürfe")
	if len(refs) != 1 {
		t.Fatalf("utf-7 folder sync: %v", refs)
	}
	if got := encodeUTF7("Ideen & Entwürfe"); got != "Ideen &- Entw&APw-rfe" {
		t.Errorf("encodeUTF7 = %q", got)
	}
}

func TestRoleHeuristicsWithoutSpecialUse(t *testing.T) {
	e := newEnv(t, envOpts{caps: capsWithout(goimap.CapSpecialUse, goimap.CapCreateSpecialUse), delim: '.', prefix: "INBOX.", bare: true})
	for _, n := range []string{"INBOX.Gesendete Objekte", "INBOX.Papierkorb", "INBOX.Entwürfe", "INBOX.Spam", "INBOX.Archiv", "INBOX.Kunden", "INBOX.Kunden.Acme"} {
		e.user.EnsureMailbox(n)
	}
	a := e.adapter()
	sink := &recSink{}
	if _, err := a.Sync(context.Background(), nil, sink, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	cs := sink.take()
	got := map[string]provider.Folder{}
	for _, f := range cs[0].folders {
		got[f.RemoteID] = f
	}
	want := map[string]provider.FolderRole{
		"INBOX": provider.RoleInbox, "INBOX.Gesendete Objekte": provider.RoleSent, "INBOX.Papierkorb": provider.RoleTrash,
		"INBOX.Entwürfe": provider.RoleDrafts, "INBOX.Spam": provider.RoleSpam, "INBOX.Archiv": provider.RoleArchive, "INBOX.Kunden": provider.RoleCustom,
	}
	for id, r := range want {
		if got[id].Role != r {
			t.Errorf("%s role = %q, want %q", id, got[id].Role, r)
		}
	}
	acme := got["INBOX.Kunden.Acme"]
	if acme.Path != "Kunden/Acme" || acme.ParentRemoteID != "INBOX.Kunden" || got["INBOX.Kunden"].ParentRemoteID != "" {
		t.Errorf("hierarchy: %+v / %+v", acme, got["INBOX.Kunden"])
	}
	// Creating a role folder honours the namespace prefix.
	f, err := a.CreateFolder(context.Background(), "Neu", "")
	if err != nil || f.RemoteID != "INBOX.Neu" {
		t.Fatalf("create under prefix: %+v %v", f, err)
	}
}

func TestIdleWakesOnNewMail(t *testing.T) {
	e := newEnv(t, envOpts{})
	a := e.adapter()
	ctx, cancel := context.WithCancel(context.Background())
	wakes := make(chan struct{}, 10)
	done := make(chan error, 1)
	go func() { done <- a.Watch(ctx, func() { wakes <- struct{}{} }) }()
	select {
	case <-wakes: // initial catch-up wake
	case err := <-done:
		t.Fatalf("watch ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no initial wake")
	}
	time.Sleep(300 * time.Millisecond)
	e.st.Deliver("bob@example.test", []string{testUser}, []byte("Subject: ping\r\n\r\nhi\r\n"), time.Now())
	select {
	case <-wakes:
	case err := <-done:
		t.Fatalf("watch ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("IDLE did not wake on new mail")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("watch returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop on cancel")
	}
	if !a.Caps().Watch {
		t.Error("Caps.Watch should stay true")
	}
}

func TestReIdle(t *testing.T) {
	old := reIdleEvery
	reIdleEvery = 200 * time.Millisecond
	defer func() { reIdleEvery = old }()
	e := newEnv(t, envOpts{})
	a := e.adapter()
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()
	wakes := 0
	err := a.Watch(ctx, func() { wakes++ })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("watch across re-IDLE cycles: %v", err)
	}
}

func TestSinkErrorAbortsStep(t *testing.T) {
	e := newEnv(t, envOpts{})
	e.add("INBOX", "x", e.clock.Now())
	a := e.adapter()
	boom := errors.New("disk full")
	_, err := a.Sync(context.Background(), nil, &recSink{failOn: "upsert", failErr: boom}, provider.SyncOptions{})
	if !errors.Is(err, boom) {
		t.Fatalf("sink error not propagated: %v", err)
	}
}

func TestReconnectAfterServerDrop(t *testing.T) {
	e := newEnv(t, envOpts{})
	e.add("INBOX", "x", e.clock.Now())
	a := e.adapter()
	state := syncAll(t, a, nil, &recSink{}, provider.SyncOptions{})
	a.mu.Lock()
	c := a.c
	a.mu.Unlock()
	_ = c.Close() // simulate a dropped connection
	e.add("INBOX", "y", e.clock.Now())
	sink := &recSink{}
	syncAll(t, a, state, sink, provider.SyncOptions{})
	if n := len(upserts(sink.take())); n != 1 {
		t.Fatalf("after reconnect got %d upserts", n)
	}
}

func TestSendErrors(t *testing.T) {
	e := newEnv(t, envOpts{})
	bad := e.adapter(func(c *provider.Config) { c.Creds.Password = "wrong" })
	msg := provider.OutgoingMessage{From: provider.Address{Email: testUser}, Recipients: []string{"bob@example.test"}, Raw: []byte("Subject: x\r\n\r\ny\r\n")}
	if _, err := bad.Send(context.Background(), msg); !provider.IsAuthError(err) {
		t.Fatalf("SMTP auth failure: %v", err)
	}
	a := e.adapter()
	msg.Recipients = []string{"not-an-address"}
	if _, err := a.Send(context.Background(), msg); !provider.IsPermanent(err) {
		t.Fatalf("rejected recipient: %v", err)
	}
	msg.Recipients = nil
	if _, err := a.Send(context.Background(), msg); !provider.IsPermanent(err) {
		t.Fatalf("no recipients: %v", err)
	}
}

func TestLargeInfluxIsSpreadOverSteps(t *testing.T) {
	e := newEnv(t, envOpts{})
	a := e.adapter()
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{BatchSize: 5})
	for i := 0; i < 50; i++ {
		e.add("INBOX", "influx", e.clock.Now())
	}
	res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	first := len(upserts(sink.take()))
	if !res.More || first == 0 || first >= 50 {
		t.Fatalf("first step fetched %d (More=%v)", first, res.More)
	}
	syncAll(t, a, res.State, sink, provider.SyncOptions{BatchSize: 5})
	if rest := len(upserts(sink.take())); first+rest != 50 {
		t.Fatalf("influx total %d+%d", first, rest)
	}
}
