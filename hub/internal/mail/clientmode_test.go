package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

// fakeControl stands in for the Hub (clientmode's ControlPlane).
type fakeControl struct {
	mu      sync.Mutex
	fail    bool
	marks   []mailapi.MarkUpdate
	senders []mailapi.SenderUpdate
	uploads []string
	calls   []string
	bodies  []map[string]any
	rules   []mailapi.Rule
	// hub, when set, answers GET /api/v1/message-source like a real Hub.
	hub *testEnv
}

var errOffline = errors.New("hub offline")

func (f *fakeControl) PutMarks(_ context.Context, updates []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return nil, errOffline
	}
	f.marks = append(f.marks, updates...)
	var out []mailapi.Mark
	for _, u := range updates {
		for _, k := range u.MessageIDHeaders {
			m := mailapi.Mark{ID: MarkID(k), MessageIDHeader: k, UpdatedAt: "2026-11-08T10:00:00.000Z"}
			if u.Pinned != nil {
				m.Pinned = *u.Pinned
			}
			if u.Muted != nil {
				m.Muted = *u.Muted
			}
			if u.SnoozedUntil != nil {
				m.SnoozedUntil = *u.SnoozedUntil
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeControl) PutSender(_ context.Context, u mailapi.SenderUpdate) (mailapi.Sender, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return mailapi.Sender{}, errOffline
	}
	f.senders = append(f.senders, u)
	s := mailapi.Sender{ID: SenderID(u.Email), Email: u.Email, Screening: "none", UpdatedAt: "2026-11-08T10:00:00.000Z"}
	if u.VIP != nil {
		s.VIP = *u.VIP
	}
	if u.Blocked != nil {
		s.Blocked = *u.Blocked
	}
	if u.Screening != nil {
		s.Screening = *u.Screening
	}
	return s, nil
}

func (f *fakeControl) Upload(_ context.Context, filename, contentType string, r io.Reader) (mailapi.Upload, error) {
	b, _ := io.ReadAll(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploads = append(f.uploads, filename)
	return mailapi.Upload{ID: "upl_hub_" + itoa(len(f.uploads)), Filename: filename, ContentType: contentType, Size: int64(len(b))}, nil
}

func (f *fakeControl) HubJSON(_ context.Context, method, path string, body, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method+" "+path)
	if m, ok := body.(map[string]any); ok {
		f.bodies = append(f.bodies, m)
	}
	if strings.HasPrefix(path, "/api/v1/message-source?") || strings.Contains(path, "/snapshot?") {
		if f.hub == nil {
			return errors.New("hub: not_found")
		}
		resp, b := f.hub.do("GET", path, userA, nil)
		if resp.StatusCode != 200 {
			return errors.New("hub: " + resp.Status)
		}
		return json.Unmarshal(b, out)
	}
	var resp any
	switch path {
	case "/api/v1/rules":
		resp = map[string]any{"rules": f.rules}
	case "/api/v1/ai/summarize":
		resp = map[string]any{"summary": "- from the hub"}
	default:
		return errors.New("unexpected hub call " + path)
	}
	b, _ := json.Marshal(resp)
	return json.Unmarshal(b, out)
}

type fakeCreds struct {
	mu    sync.Mutex
	email map[string]string
	calls int
}

func (f *fakeCreds) MailboxConfig(_ context.Context, mailboxID string) (provider.Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	e, ok := f.email[mailboxID]
	if !ok {
		return provider.Config{}, errors.New("no vault entry")
	}
	return provider.Config{Kind: provider.KindIMAP, Email: e}, nil
}

type clientEnv struct {
	*testEnv
	ctl   *fakeControl
	creds *fakeCreds
}

func newClientEnv(t *testing.T, accounts ...*fakeprovider.Account) *clientEnv {
	ctl, creds := &fakeControl{}, &fakeCreds{email: map[string]string{}}
	e := newTestEnvWith(t, mailapi.Options{Mode: mailapi.ModeClient, Control: ctl, Credentials: creds}, accounts...)
	return &clientEnv{testEnv: e, ctl: ctl, creds: creds}
}

// mirrorMailbox applies a Hub mailbox to the engine like clientmode does.
func (c *clientEnv) mirrorMailbox(m Mailbox) {
	c.t.Helper()
	c.creds.mu.Lock()
	c.creds.email[m.ID] = m.Email
	c.creds.mu.Unlock()
	b, _ := json.Marshal(m)
	if err := c.s.ApplyControl(c.ctx, userA, "mailbox", "upsert", m.ID, b); err != nil {
		c.t.Fatal(err)
	}
}

func (c *clientEnv) apply(entity, op, id string, v any) {
	c.t.Helper()
	var b []byte
	if v != nil {
		b, _ = json.Marshal(v)
	}
	if err := c.s.ApplyControl(c.ctx, userA, entity, op, id, b); err != nil {
		c.t.Fatalf("apply %s %s: %v", entity, id, err)
	}
}

func sortedIDs(e *testEnv, query string, args ...any) []string {
	ids, _ := queryStrings(e.ctx, e.d.Store.R, query, args...)
	sort.Strings(ids)
	return ids
}

func TestClientModeEngine(t *testing.T) {
	acct := imapAccount("me@example.com")
	at := time.Now().UTC().Add(-2 * time.Hour)
	acct.Deliver("INBOX", msg("t1@x", "Topic", addr("Ann", "ann@x.com"), at))
	acct.Deliver("INBOX", msg("t2@x", "Re: Topic", addr("Ben", "ben@x.com"), at.Add(time.Minute), replyTo("t1@x")))

	// The Hub has the mailbox (configuration + credentials).
	hub := newTestEnv(t, acct)
	hm := hub.addMailbox(userA, acct)
	hub.sync(hm.ID)

	c := newClientEnv(t, acct)
	seq := c.head()
	c.mirrorMailbox(hm.api())
	if countEntity(c.changesSince(userA, seq), "mailbox", "upsert") != 1 {
		t.Fatal("mirrored mailbox must be emitted locally")
	}
	c.sync(hm.ID)
	if c.creds.calls == 0 {
		t.Fatal("adapter not built from the credential source")
	}
	var creds []byte
	_ = c.d.Store.R.QueryRow(`SELECT credentials FROM mail_mailboxes WHERE id = ?`, hm.ID).Scan(&creds)
	if len(creds) != 0 {
		t.Fatal("no provider credentials may be stored on the device")
	}
	// Same folder and message IDs as the Hub (deterministic, §4).
	q := `SELECT id FROM mail_folders WHERE mailbox_id = ?`
	if a, b := sortedIDs(hub.testEnvPtr(), q, hm.ID), sortedIDs(c.testEnv, q, hm.ID); jsonOf(a) != jsonOf(b) || len(a) == 0 {
		t.Fatalf("folder ids differ:\n%v\n%v", a, b)
	}
	q = `SELECT id FROM mail_messages WHERE mailbox_id = ?`
	if a, b := sortedIDs(hub.testEnvPtr(), q, hm.ID), sortedIDs(c.testEnv, q, hm.ID); jsonOf(a) != jsonOf(b) || len(a) != 2 {
		t.Fatalf("message ids differ:\n%v\n%v", a, b)
	}

	// Only mail-plane routes are served; control-plane routes go to the Hub.
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/v1/mailboxes"}, {"PATCH", "/api/v1/mailboxes/" + hm.ID}, {"DELETE", "/api/v1/mailboxes/" + hm.ID},
		{"POST", "/api/v1/mailboxes/discover"}, {"GET", "/api/v1/identities"}, {"GET", "/api/v1/spaces"}, {"GET", "/api/v1/tags"},
		{"GET", "/api/v1/splits"}, {"PATCH", "/api/v1/folders/fld_x"}, {"POST", "/api/v1/folders"}, {"GET", "/api/v1/marks"},
		{"POST", "/api/v1/senders"}, {"GET", "/api/v1/vault/mailboxes"}, {"GET", "/api/v1/folder-prefs"}, {"GET", "/api/v1/drafts"},
		{"POST", "/api/v1/uploads"}, {"GET", "/api/v1/outbox"}, {"GET", "/api/v1/templates"}, {"GET", "/api/v1/rules"},
		{"PATCH", "/api/v1/rules/rul_1"}, {"GET", "/api/v1/ai/config"}, {"GET", "/api/v1/admin/providers"},
	} {
		if resp, _ := c.do(r.method, r.path, userA, map[string]any{}); resp.StatusCode != 404 && resp.StatusCode != 405 {
			t.Errorf("%s %s served locally: %d", r.method, r.path, resp.StatusCode)
		}
	}
	var mbs struct {
		Mailboxes []Mailbox `json:"mailboxes"`
	}
	if c.getJSON("/api/v1/mailboxes", userA, &mbs) != 200 || len(mbs.Mailboxes) != 1 || mbs.Mailboxes[0].Status != StatusLive {
		t.Fatalf("local mailboxes: %+v", mbs)
	}
	if r, b := c.do("POST", "/api/v1/rules/test", userA, map[string]any{"query": "from:ann", "mailboxIds": []string{}}); r.StatusCode != 200 {
		t.Fatalf("rules/test: %d %s", r.StatusCode, b)
	}
	if r, _ := c.do("POST", "/api/v1/compose/identity", userA, map[string]any{"to": []any{}}); r.StatusCode != 200 {
		t.Fatalf("compose/identity: %d", r.StatusCode)
	}
	boot, err := c.srv.Bootstrap(c.ctx, &core.Principal{UserID: userA})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mailboxes", "folders", "identities", "spaces", "tags", "splits", "marks", "senders", "folderPrefs"} {
		if _, ok := boot[k]; !ok {
			t.Errorf("bootstrap misses %s", k)
		}
	}
	for _, k := range []string{"rules", "templates", "drafts", "outbox"} {
		if _, ok := boot[k]; ok {
			t.Errorf("bootstrap key %s belongs to clientmode's mirror", k)
		}
	}

	// Mirrored control-plane entities land in the local tables and change log.
	seq = c.head()
	c.apply("identity", "upsert", "idn_hub", mailapi.Identity{ID: "idn_hub", MailboxID: hm.ID, Email: "me@example.com", Name: "Me", IsDefault: true})
	c.apply("tag", "upsert", "tag_hub", Tag{ID: "tag_hub", Name: "Clients", Color: "#ff0000"})
	c.apply("space", "upsert", "spc_hub", Space{ID: "spc_hub", Name: "Work", MailboxIDs: []string{hm.ID}})
	c.apply("split", "upsert", "spl_hub", Split{ID: "spl_hub", Name: "Bills", Query: "from:bank", Enabled: true})
	inbox := FolderID(hm.ID, "INBOX")
	c.apply("folderPref", "upsert", inbox, mailapi.FolderPref{ID: inbox, MailboxID: hm.ID, Favorite: true, SortOrder: 3})
	c.apply("mark", "upsert", MarkID("t1@x"), mailapi.Mark{ID: MarkID("t1@x"), MessageIDHeader: "t1@x", Pinned: true})
	c.apply("sender", "upsert", SenderID("ben@x.com"), mailapi.Sender{ID: SenderID("ben@x.com"), Email: "ben@x.com", VIP: true, Screening: "none"})
	cs := c.changesSince(userA, seq)
	for _, ent := range []string{"identity", "tag", "space", "split", "folderPref", "folder", "mark", "sender", "thread"} {
		if countEntity(cs, ent, "upsert") == 0 {
			t.Errorf("no local %s change", ent)
		}
	}
	th := c.threads(userA, "inbox")
	if len(th) != 1 || !th[0].Pinned || !th[0].IsVIP {
		t.Fatalf("mirrored marks/senders drive local threads: %s", jsonOf(th))
	}
	ids, _ := c.s.Identities(c.ctx, userA)
	if len(ids) != 1 || ids[0].ID != "idn_hub" {
		t.Fatalf("identities %+v", ids)
	}
	c.apply("mark", "delete", MarkID("t1@x"), nil)
	if th := c.threads(userA, "inbox"); th[0].Pinned {
		t.Fatal("mark delete not applied")
	}
	// A full snapshot replaces what was mirrored.
	seq = c.head()
	snap := map[string]json.RawMessage{"tags": json.RawMessage(`[]`), "senders": json.RawMessage(`[]`),
		"marks": json.RawMessage(`[{"id":"` + MarkID("t2@x") + `","messageIdHeader":"t2@x","pinned":false,"muted":true,"screened":false,"updatedAt":"x"}]`)}
	if err := c.s.ReplaceControl(c.ctx, userA, snap); err != nil {
		t.Fatal(err)
	}
	cs = c.changesSince(userA, seq)
	if countEntity(cs, "tag", "delete") != 1 || countEntity(cs, "sender", "delete") != 1 || countEntity(cs, "mark", "upsert") != 1 {
		t.Fatalf("snapshot changes: %s", jsonOf(cs))
	}
	if th := c.threads(userA, "inbox"); len(th) != 1 || th[0].IsVIP || !th[0].Muted {
		t.Fatalf("after snapshot: %s", jsonOf(th))
	}
	c.apply("mark", "upsert", MarkID("t2@x"), mailapi.Mark{ID: MarkID("t2@x"), MessageIDHeader: "t2@x"})

	// Mark and sender commands write through to the Hub.
	thread := c.threads(userA, "inbox")[0].ID
	c.mustOK(c.exec(userA, cmdPin("c1", true, thread)))
	if len(c.ctl.marks) != 1 || len(c.ctl.marks[0].MessageIDHeaders) != 2 || c.ctl.marks[0].Pinned == nil || !*c.ctl.marks[0].Pinned {
		t.Fatalf("PutMarks %+v", c.ctl.marks)
	}
	if th := c.threads(userA, "inbox"); !th[0].Pinned {
		t.Fatal("local mirror not updated")
	}
	if c.opCount(hm.ID) != 0 {
		t.Fatal("pin must not touch the provider")
	}
	c.mustOK(c.exec(userA, mailapi.Command{ID: "c2", Type: "sender.vip", Email: "ann@x.com", VIP: bp(true)}))
	if len(c.ctl.senders) != 1 || c.ctl.senders[0].Email != "ann@x.com" {
		t.Fatalf("PutSender %+v", c.ctl.senders)
	}
	c.mustOK(c.exec(userA, mailapi.Command{ID: "c3", Type: "thread.mute", ThreadIDs: []string{thread}, Muted: bp(true)}))
	if c.opCount(hm.ID) == 0 || len(c.threads(userA, "inbox")) != 0 {
		t.Fatal("mute archives at the provider from the engine")
	}
	// The Hub being unreachable fails the command without recording it.
	c.ctl.fail = true
	res := c.exec(userA, cmdPin("c4", false, thread))
	if res[0].OK || res[0].Error.Code != "provider_error" {
		t.Fatalf("offline: %+v", res[0])
	}
	c.ctl.fail = false
	c.mustOK(c.exec(userA, cmdPin("c4", false, thread)))

	// No rules, notifications, blocked-sender or screener handling on devices.
	c.settings.set(userA, "screener", true)
	c.apply("sender", "upsert", SenderID("spam@bad.com"), mailapi.Sender{ID: SenderID("spam@bad.com"), Email: "spam@bad.com", Blocked: true, Screening: "none"})
	c.runOps(hm.ID)
	ops := c.opCount(hm.ID)
	acct.Deliver("INBOX", msg("new@x", "New", addr("Stranger", "s@new.com"), time.Now().UTC()))
	acct.Deliver("INBOX", msg("sp@x", "Buy", addr("Spam", "spam@bad.com"), time.Now().UTC()))
	c.sync(hm.ID)
	if len(c.notes.take()) != 0 || len(c.auto.calls) != 0 {
		t.Fatal("device engines must not notify or run rules")
	}
	if m := c.msgByHeader(userA, "sp@x"); !m.InInbox || c.opCount(hm.ID) != ops {
		t.Fatal("blocked senders are handled by the Hub")
	}
	if len(c.threads(userA, "screener")) != 0 {
		t.Fatal("the screener is decided by the Hub")
	}
	var marks int
	_ = c.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_marks WHERE message_id_header IN ('new@x', 'sp@x')`).Scan(&marks)
	if marks != 0 {
		t.Fatal("engine must not create marks on its own")
	}

	// Rules apply: the definition comes from the Hub, the actions run locally.
	c.ctl.rules = []mailapi.Rule{{ID: "rul_1", Name: "flag", Enabled: true, Query: "from:stranger", MailboxIDs: []string{},
		Actions: mailapi.RuleActions{Flag: true}}}
	var applied struct {
		Matched int `json:"matched"`
	}
	if r, b := c.do("POST", "/api/v1/rules/rul_1/apply", userA, nil); r.StatusCode != 200 || json.Unmarshal(b, &applied) != nil || applied.Matched != 1 {
		t.Fatalf("rules apply: %d %s", r.StatusCode, b)
	}
	if m := c.msgByHeader(userA, "new@x"); !m.Flagged {
		t.Fatal("rule action not applied locally")
	}

	// AI: the engine collects the thread text and asks the Hub.
	newThread := c.msgByHeader(userA, "new@x").ThreadID
	var sum struct {
		Summary string `json:"summary"`
	}
	if r, b := c.do("POST", "/api/v1/ai/summarize", userA, map[string]any{"threadId": newThread}); r.StatusCode != 200 ||
		json.Unmarshal(b, &sum) != nil || sum.Summary != "- from the hub" {
		t.Fatalf("ai summarize: %d %s", r.StatusCode, b)
	}
	last := c.ctl.bodies[len(c.ctl.bodies)-1]
	if content, _ := last["content"].(string); last["threadId"] != newThread || len(content) == 0 {
		t.Fatalf("ai body %+v", last)
	}
}

func TestClientModePrefill(t *testing.T) {
	acct := imapAccount("me@example.com")
	raw := "From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Files\r\nMessage-ID: <files@x>\r\nReferences: <root@x>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"B\"\r\n\r\n--B\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		"see attached\r\n--B\r\nContent-Type: application/pdf; name=\"report.pdf\"\r\nContent-Disposition: attachment; filename=\"report.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQgZmFrZQ==\r\n--B--\r\n"
	acct.Deliver("INBOX", msg("files@x", "Files", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour), func(m *provider.Message) {
		m.HasAttachments = true
		m.References = []string{"root@x"}
	}))
	acct.SetRaw("files@x", []byte(raw))
	c := newClientEnv(t, acct)
	c.mirrorMailbox(Mailbox{ID: "mbx_hub1", Email: "me@example.com", Provider: "imap", DisplayName: "Me", Status: StatusLive})
	c.apply("identity", "upsert", "idn_1", mailapi.Identity{ID: "idn_1", MailboxID: "mbx_hub1", Email: "me@example.com", Name: "Me", IsDefault: true})
	c.sync("mbx_hub1")
	m := c.msgByHeader(userA, "files@x")

	var fwd mailapi.DraftInput
	r, b := c.do("POST", "/api/v1/compose/prefill", userA, map[string]any{"mode": "forward", "messageId": m.ID})
	if r.StatusCode != 200 || json.Unmarshal(b, &fwd) != nil {
		t.Fatalf("prefill forward: %d %s", r.StatusCode, b)
	}
	// The composer opens without uploading anything (D-018): the original's
	// files are attached by whoever sends the message (the device from its own
	// copy; the Hub after the files were copied at hand-over).
	if len(c.ctl.uploads) != 0 || len(fwd.AttachmentIDs) != 0 || !fwd.IncludeOriginalAttachments || fwd.ForwardOfMessageID != m.ID {
		t.Fatalf("forward attachments: %+v uploads=%v", fwd, c.ctl.uploads)
	}
	var rep mailapi.DraftInput
	r, b = c.do("POST", "/api/v1/compose/prefill", userA, map[string]any{"mode": "reply", "messageId": m.ID})
	if r.StatusCode != 200 || json.Unmarshal(b, &rep) != nil {
		t.Fatalf("prefill reply: %d %s", r.StatusCode, b)
	}
	if rep.InReplyToHeader != "files@x" || jsonOf(rep.ReferencesHeader) != `["root@x","files@x"]` || rep.InReplyToMessageID != m.ID {
		t.Fatalf("reply headers: %+v", rep)
	}
}

func TestClientModeForwardRemoteImage(t *testing.T) {
	const (
		messageID = "rich1@shop.example"
		bannerURL = "https://cdn.shop.example/banner.png"
	)
	for _, tc := range []struct{ setting, readStatus string }{
		{"allow", "loaded"},
		{"block", "blocked"},
	} {
		t.Run(tc.setting, func(t *testing.T) {
			acct := imapAccount("me@example.com")
			hub := newTestEnv(t, acct)
			mbx := hub.addMailbox(userA, acct)
			idents, err := hub.s.Identities(hub.ctx, userA)
			if err != nil || len(idents) != 1 {
				t.Fatalf("Hub identities: %v, %v", idents, err)
			}
			c := newClientEnv(t, acct)
			c.mirrorMailbox(mbx.api())
			c.apply("identity", "upsert", idents[0].ID, idents[0])
			c.settings.set(userA, "remoteImages", tc.setting)
			acct.Deliver("INBOX", msg(messageID, "Big sale", addr("Newsletter", "news@shop.example"), c.clock.now(), func(m *provider.Message) {
				m.Raw = bytes.Replace(richRaw(), []byte(`width="600"`), []byte(`width="600" alt="Banner"`), 1)
				m.HasAttachments = true
			}))
			c.sync(mbx.ID)
			m := c.msgByHeader(userA, messageID)
			if m == nil {
				t.Fatal("original message missing after sync")
			}
			var read MessageBody
			if status := c.getJSON("/api/v1/messages/"+m.ID+"/body", userA, &read); status != 200 || read.RemoteContent != tc.readStatus {
				t.Fatalf("reader body: %d, remote content = %q, want %q", status, read.RemoteContent, tc.readStatus)
			}

			// A reply quotes the pictures too, as inert as a forward does.
			var reply mailapi.DraftInput
			r, b := c.do("POST", "/api/v1/compose/prefill", userA, map[string]string{"mode": "reply", "messageId": m.ID})
			if r.StatusCode != 200 || json.Unmarshal(b, &reply) != nil || !strings.Contains(reply.HTML, `data-postern-image="`+bannerURL+`"`) ||
				strings.Contains(reply.HTML, `src="https://`) || strings.Contains(reply.HTML, "track.shop.example") {
				t.Fatalf("prefill reply: %d %s", r.StatusCode, reply.HTML)
			}

			var prefill mailapi.DraftInput
			r, b = c.do("POST", "/api/v1/compose/prefill", userA, map[string]string{"mode": "forward", "messageId": m.ID})
			if r.StatusCode != 200 || json.Unmarshal(b, &prefill) != nil {
				t.Fatalf("prefill forward: %d %s", r.StatusCode, b)
			}
			if strings.Contains(prefill.HTML, `src="https://`) || strings.Contains(prefill.HTML, "/api/v1/proxy/image") {
				t.Fatalf("draft can load a remote image: %s", prefill.HTML)
			}
			prefill.To = []mailapi.Address{{Email: "recipient@example.test"}}
			var draft mailapi.Draft
			r, b = hub.do("POST", "/api/v1/drafts", userA, prefill)
			if r.StatusCode != 200 || json.Unmarshal(b, &draft) != nil {
				t.Fatalf("save draft: %d %s", r.StatusCode, b)
			}
			composer := c.s.Compose()
			undoSeconds := 0
			if _, err := composer.QueueLocal(c.ctx, userA, "dev_"+userA, draft, compose.LocalSend{UndoSeconds: &undoSeconds}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(c.ctx)
			done := make(chan struct{})
			go func() { defer close(done); _ = composer.Run(ctx) }()
			defer func() { cancel(); <-done }()
			waitFor(t, func() bool {
				items, err := composer.LocalOutbox(c.ctx, userA)
				if err != nil || len(items) != 1 {
					t.Fatalf("local outbox: %v, %v", items, err)
				}
				if items[0].Status == "failed" {
					t.Fatalf("send failed: %s", items[0].Error)
				}
				return items[0].Status == "sent"
			})
			if len(acct.Sent) != 1 {
				t.Fatalf("provider received %d messages, want 1", len(acct.Sent))
			}
			wire := acct.Sent[0].Raw
			sent, err := mailmime.Parse(wire)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`src="` + bannerURL + `"`, `alt="Banner"`, `src="cid:logo@shop"`} {
				if !strings.Contains(sent.HTML, want) {
					t.Errorf("sent HTML missing %q: %s", want, sent.HTML)
				}
			}
			for _, unwanted := range []string{"data-postern-image", "track.shop.example", "/api/v1/"} {
				if strings.Contains(sent.HTML, unwanted) {
					t.Errorf("sent HTML contains %q: %s", unwanted, sent.HTML)
				}
			}
			if !bytes.Contains(wire, []byte("Content-Id: <logo@shop>")) {
				t.Error("sent MIME is missing the embedded logo")
			}
		})
	}
}

// Older engines persisted an IMAP connection limit as a rejected password.
// A check should include that mailbox and leave real sign-in failures alone.
func TestIMAPConnectionLimitRecovery(t *testing.T) {
	limited, rejected := imapAccount("limited@example.com"), imapAccount("rejected@example.com")
	c := newClientEnv(t, limited, rejected)
	failLogin := func(id string, a *fakeprovider.Account, reason string) {
		t.Helper()
		c.mirrorMailbox(Mailbox{ID: id, Email: a.Email, Provider: "imap", Status: StatusLive})
		c.sync(id)
		a.SyncErrs = []error{&provider.AuthError{Err: errors.New(reason)}}
		if err := c.s.syncNow(c.ctx, id); !provider.IsAuthError(err) {
			t.Fatalf("expected a stored sign-in failure, got %v", err)
		}
	}
	failLogin("mbx_limit", limited, "login rejected [ALERT]: Too many simultaneous connections. (Failure)")
	failLogin("mbx_bad", rejected, "login rejected [AUTHENTICATIONFAILED]: Invalid credentials")
	c.clock.advance(24 * time.Hour)
	limited.Deliver("INBOX", msg("later@x", "Later", addr("Ann", "ann@example.com"), c.clock.now()))
	r, body := c.do("POST", "/api/v1/mailboxes/check", userA, nil)
	var check struct{ MailboxIDs []string }
	if r.StatusCode != 200 || json.Unmarshal(body, &check) != nil || len(check.MailboxIDs) != 1 || check.MailboxIDs[0] != "mbx_limit" {
		t.Fatalf("check returned %d %s", r.StatusCode, body)
	}

	attempts := rejected.Syncs
	ctx, cancel := context.WithCancel(c.ctx)
	done := make(chan error, 1)
	go func() { done <- c.s.Run(ctx) }()
	defer func() {
		cancel()
		<-done
		if rejected.Syncs != attempts {
			t.Error("retried a rejected password")
		}
	}()
	waitFor(t, func() bool {
		m, err := c.s.loadMailbox(c.ctx, c.d.Store.R, userA, "mbx_limit")
		return err == nil && m.Status == StatusLive && c.msgByHeader(userA, "later@x") != nil
	})
}

// With Run active, a mirrored mailbox starts its worker; deleting it stops
// the worker and removes the local copy.
func TestClientModeMirrorStartsWorkers(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Deliver("INBOX", msg("w1@x", "Hi", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	c := newClientEnv(t, acct)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.s.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, func() bool {
		c.s.mu.Lock()
		defer c.s.mu.Unlock()
		return c.s.runCtx != nil
	})
	c.mirrorMailbox(Mailbox{ID: "mbx_hub2", Email: "me@example.com", Provider: "imap", Status: StatusLive})
	waitFor(t, func() bool { return c.msgByHeader(userA, "w1@x") != nil })
	if c.s.sched.len() != 0 {
		t.Fatal("no scheduler on devices")
	}
	seq := c.head()
	c.apply("mailbox", "delete", "mbx_hub2", nil)
	if c.msgByHeader(userA, "w1@x") != nil || countEntity(c.changesSince(userA, seq), "mailbox", "delete") != 1 {
		t.Fatal("mailbox delete")
	}
}

func (e *testEnv) testEnvPtr() *testEnv { return e }
