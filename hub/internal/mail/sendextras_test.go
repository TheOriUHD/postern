package mail

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// rawMail builds a source; reaction != "" makes it a Gmail-format reaction.
func rawMail(id, from, to, subject, inReplyTo, extra, text, reaction string) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + id + ">\r\n")
	if inReplyTo != "" {
		b.WriteString("In-Reply-To: <" + inReplyTo + ">\r\nReferences: <" + inReplyTo + ">\r\n")
	}
	b.WriteString(extra)
	b.WriteString("MIME-Version: 1.0\r\n")
	if reaction == "" {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n" + strings.ReplaceAll(text, "\n", "\r\n") + "\r\n")
		return []byte(b.String())
	}
	b.WriteString("Content-Type: multipart/alternative; boundary=bb\r\n\r\n--bb\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text +
		"\r\n--bb\r\nContent-Type: text/vnd.google.email-reaction+json; charset=UTF-8\r\n\r\n{\"version\":1,\"emoji\":\"" + reaction + "\"}\r\n" +
		"--bb\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>" + text + "</p>\r\n--bb--\r\n")
	return []byte(b.String())
}

type delivery struct {
	folder, id, from, to, inReplyTo, extra, text, reaction string
	age                                                    time.Duration
	seen                                                   bool
}

func deliverAll(e *testEnv, acct *fakeprovider.Account, list []delivery) {
	for _, d := range list {
		fromAddr := d.from
		name, email := "", fromAddr
		if i := strings.Index(fromAddr, "<"); i >= 0 {
			name, email = strings.TrimSpace(fromAddr[:i]), strings.Trim(fromAddr[i:], "<>")
		}
		raw := rawMail(d.id, d.from, d.to, "Plan", d.inReplyTo, d.extra, d.text, d.reaction)
		opts := []func(*provider.Message){func(m *provider.Message) {
			m.Raw = raw
			m.Seen = d.seen
			m.To = []provider.Address{{Email: d.to}}
		}}
		if d.inReplyTo != "" {
			opts = append(opts, replyTo(d.inReplyTo))
		}
		acct.Deliver(d.folder, msg(d.id, "Plan", addr(name, email), e.clock.now().Add(-d.age), opts...))
	}
}

func (e *testEnv) storeBodies(ids ...string) {
	e.t.Helper()
	for _, id := range ids {
		m := e.msgByHeader(userA, id)
		if m == nil {
			e.t.Fatalf("no message %s", id)
		}
		if _, err := e.s.ensureBody(e.ctx, userA, m.ID); err != nil {
			e.t.Fatalf("body %s: %v", id, err)
		}
	}
}

func findMsg(d mailapi.ThreadDetail, id string) *mailapi.Message {
	for i := range d.Messages {
		if d.Messages[i].ID == id {
			return &d.Messages[i]
		}
	}
	return nil
}

func TestReactionMailsShowOnTheirMessage(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	deliverAll(e, acct, []delivery{
		{folder: "INBOX", id: "orig@x", from: "Bob <bob@x.test>", to: "me@example.com", text: "The plan", age: 3 * time.Hour},
	})
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	orig := e.msgByHeader(userA, "orig@x")
	seq := e.head()
	// New mail: stored bodies are announced, reactions with their message.
	deliverAll(e, acct, []delivery{
		{folder: "INBOX", id: "r1@x", from: "Carol <carol@x.test>", to: "bob@x.test", inReplyTo: "orig@x", text: "Carol reacted", reaction: "👍", age: 2 * time.Hour},
		{folder: "Sent", id: "r2@x", from: "Me <me@example.com>", to: "bob@x.test", inReplyTo: "orig@x", text: "I reacted", reaction: "👍", age: time.Hour},
		{folder: "INBOX", id: "r3@x", from: "Dave <dave@x.test>", to: "bob@x.test", inReplyTo: "orig@x", text: "Dave reacted", reaction: "🎉", age: 30 * time.Minute},
	})
	e.sync(mbx.ID)
	e.storeBodies("r1@x", "r2@x", "r3@x")

	d := e.detail(userA, orig.ThreadID)
	om := findMsg(d, orig.ID)
	if om == nil || len(om.Reactions) != 2 {
		t.Fatalf("reactions: %+v", om)
	}
	thumbs, party := om.Reactions[0], om.Reactions[1]
	if thumbs.Emoji != "👍" || thumbs.Count != 2 || !thumbs.Mine || len(thumbs.From) != 2 || thumbs.From[0].Email != "carol@x.test" {
		t.Errorf("👍: %+v", thumbs)
	}
	if party.Emoji != "🎉" || party.Count != 1 || party.Mine {
		t.Errorf("🎉: %+v", party)
	}
	r1 := findMsg(d, e.msgByHeader(userA, "r1@x").ID)
	if r1 == nil || !r1.IsReaction || len(r1.Attachments) != 0 {
		t.Errorf("r1: %+v", r1)
	}
	if om.IsReaction {
		t.Error("the original is no reaction")
	}
	// The feed brought the original with its reactions.
	found := false
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == entMessage && c.ID == orig.ID && strings.Contains(string(c.Data), `"reactions"`) {
			found = true
		}
	}
	if !found {
		t.Error("the original was not announced with its reactions")
	}
	// GET /messages/{id} has them too.
	var m mailapi.Message
	if c := e.getJSON("/api/v1/messages/"+orig.ID, userA, &m); c != 200 || len(m.Reactions) != 2 {
		t.Errorf("message: %d %+v", c, m.Reactions)
	}

	// The provider hook (Outlook reactions) adds to them.
	e.s.SetReactionsHook(func(_ context.Context, _ string, msgs []mailapi.Message) map[string][]mailapi.MessageReaction {
		return map[string][]mailapi.MessageReaction{orig.ID: {{Emoji: "👍", From: []mailapi.Address{}, Count: 3}, {Emoji: "❤️", Count: 1, Mine: true, From: []mailapi.Address{}}}}
	})
	d = e.detail(userA, orig.ThreadID)
	om = findMsg(d, orig.ID)
	if len(om.Reactions) != 3 || om.Reactions[0].Count != 5 || om.Reactions[2].Emoji != "❤️" || !om.Reactions[2].Mine {
		t.Errorf("with hook: %+v", om.Reactions)
	}
	e.s.SetReactionsHook(nil)

	// A reaction moved to Trash no longer counts.
	r3 := e.msgByHeader(userA, "r3@x")
	e.mustOK(e.exec(userA, mailapi.Command{ID: "t", Type: "message.trash", MessageIDs: []string{r3.ID}}))
	om = findMsg(e.detail(userA, orig.ThreadID), orig.ID)
	if len(om.Reactions) != 1 {
		t.Errorf("after trash: %+v", om.Reactions)
	}
}

func TestReadReceiptRequestInBody(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	dnt := "Disposition-Notification-To: Bob <bob@x.test>\r\n"
	deliverAll(e, acct, []delivery{
		{folder: "INBOX", id: "d1@x", from: "Bob <bob@x.test>", to: "me@example.com", extra: dnt, text: "Please confirm", age: time.Hour},
		{folder: "INBOX", id: "d2@x", from: "Bob <bob@x.test>", to: "me@example.com", text: "No request", age: time.Hour},
		{folder: "Sent", id: "d3@x", from: "Me <me@example.com>", to: "bob@x.test", extra: "Disposition-Notification-To: me@example.com\r\n", text: "Mine", age: time.Hour},
		{folder: "INBOX", id: "d4@x", from: "News <news@x.test>", to: "me@example.com", extra: dnt + "List-Id: <news.x.test>\r\n", text: "List", age: time.Hour},
	})
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	body := func(id string) MessageBody {
		var b MessageBody
		if c := e.getJSON("/api/v1/messages/"+e.msgByHeader(userA, id).ID+"/body", userA, &b); c != 200 {
			t.Fatalf("body %s: %d", id, c)
		}
		return b
	}
	b := body("d1@x")
	if b.ReadReceipt == nil || b.ReadReceipt.To != "bob@x.test" || b.ReadReceipt.State != "pending" {
		t.Fatalf("d1: %+v", b.ReadReceipt)
	}
	for _, id := range []string{"d2@x", "d3@x", "d4@x"} {
		if b := body(id); b.ReadReceipt != nil {
			t.Errorf("%s: %+v", id, b.ReadReceipt)
		}
	}
	// An answer shows (the body itself comes from the cache).
	id := e.msgByHeader(userA, "d1@x").ID
	if _, err := e.d.Store.W.Exec(`INSERT INTO mail_read_receipts(user_id, message_id, state, answered_at) VALUES (?, ?, 'declined', '')`, userA, id); err != nil {
		t.Fatal(err)
	}
	if b := body("d1@x"); b.ReadReceipt == nil || b.ReadReceipt.State != "declined" {
		t.Errorf("answered: %+v", b.ReadReceipt)
	}
	e.settings.set(userA, "readReceipts", "never")
	if b := body("d1@x"); b.ReadReceipt != nil {
		t.Errorf("never: %+v", b.ReadReceipt)
	}
	raw, _ := json.Marshal(MessageBody{MessageID: "x", RemoteContent: "none", ReadReceipt: &ReadReceipt{To: "a@b", State: "pending"}})
	if !strings.Contains(string(raw), `"readReceipt":{"to":"a@b","state":"pending"}`) {
		t.Errorf("json: %s", raw)
	}
}

func TestNudges(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	day := 24 * time.Hour
	deliverAll(e, acct, []delivery{
		{folder: "Sent", id: "n1@x", from: "Me <me@example.com>", to: "bob@x.test", text: "Any news?", age: 5 * day, seen: true},
		{folder: "Sent", id: "n2@x", from: "Me <me@example.com>", to: "no-reply@shop.test", text: "Order", age: 5 * day, seen: true},
		{folder: "Sent", id: "n3@x", from: "Me <me@example.com>", to: "carol@x.test", text: "Too new", age: day, seen: true},
		{folder: "Sent", id: "n4@x", from: "Me <me@example.com>", to: "dave@x.test", text: "Too old", age: 20 * day, seen: true},
		{folder: "Sent", id: "q@x", from: "Me <me@example.com>", to: "erin@x.test", text: "Question", age: 7 * day, seen: true},
		{folder: "INBOX", id: "qr@x", from: "Erin <erin@x.test>", to: "me@example.com", inReplyTo: "q@x", text: "Answer", age: 6 * day, seen: true},
		{folder: "Sent", id: "n5@x", from: "Me <me@example.com>", to: "frank@x.test", text: "Older nudge", age: 9 * day, seen: true},
	})
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	get := func() []Nudge {
		var out struct{ Nudges []Nudge }
		if c := e.getJSON("/api/v1/nudges", userA, &out); c != 200 {
			t.Fatalf("nudges: %d", c)
		}
		return out.Nudges
	}
	list := get()
	if len(list) != 2 || list[0].To[0].Email != "bob@x.test" || list[1].To[0].Email != "frank@x.test" {
		t.Fatalf("nudges: %s", jsonOf(list))
	}
	if list[0].SentAt == "" || list[0].Thread.ID == "" {
		t.Errorf("nudge: %+v", list[0])
	}
	// Dismissed: gone until someone writes again.
	tid := list[0].Thread.ID
	if resp, _ := e.do("POST", "/api/v1/nudges/"+tid+"/dismiss", userA, nil); resp.StatusCode != 204 {
		t.Fatalf("dismiss: %d", resp.StatusCode)
	}
	if l := get(); len(l) != 1 || l[0].Thread.ID == tid {
		t.Errorf("after dismiss: %s", jsonOf(l))
	}
	// The dismissal travels on a mark, so other devices get it too.
	var mk struct {
		Marks []mailapi.Mark `json:"marks"`
	}
	_, mkBody := e.do("GET", "/api/v1/marks", userA, nil)
	if err := json.Unmarshal(mkBody, &mk); err != nil {
		t.Fatal(err)
	}
	synced := false
	for _, m := range mk.Marks {
		synced = synced || m.NudgeDismissed
	}
	if !synced {
		t.Errorf("dismissal not on a mark: %+v", mk.Marks)
	}
	deliverAll(e, acct, []delivery{{folder: "Sent", id: "n1b@x", from: "Me <me@example.com>", to: "bob@x.test", inReplyTo: "n1@x",
		text: "Ping", age: 4 * day, seen: true}})
	e.sync(mbx.ID)
	if l := get(); len(l) != 2 || l[0].Thread.ID != tid {
		t.Errorf("a newer message brings it back: %s", jsonOf(l))
	}
	// A follow-up reminder replaces the suggestion.
	at := e.clock.now().Add(day).UTC().Format(time.RFC3339)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f", Type: "thread.followUp", ThreadIDs: []string{tid}, At: &at}))
	if l := get(); len(l) != 1 {
		t.Errorf("with follow-up: %s", jsonOf(l))
	}
	if resp, _ := e.do("POST", "/api/v1/nudges/thr_nope/dismiss", userA, nil); resp.StatusCode != 404 {
		t.Errorf("unknown thread: %d", resp.StatusCode)
	}
	e.settings.set(userA, "nudges", false)
	if l := get(); len(l) != 0 {
		t.Errorf("setting off: %s", jsonOf(l))
	}
}

func TestThreadCleanup(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	deliverAll(e, acct, []delivery{
		{folder: "INBOX", id: "c1@x", from: "Bob <bob@x.test>", to: "me@example.com", seen: true, age: 3 * time.Hour,
			text: "Hello, can we meet on Monday?\n\n-- \nBob"},
		{folder: "Sent", id: "c2@x", from: "Me <me@example.com>", to: "bob@x.test", inReplyTo: "c1@x", seen: true, age: 2 * time.Hour,
			text: "Yes, Monday   works.\n\nOn Mon, 7 Dec 2026, Bob <bob@x.test> wrote:\n> Hello, can we meet\n> on Monday?\n>\n> -- \n> Bob"},
		{folder: "INBOX", id: "c3@x", from: "Bob <bob@x.test>", to: "me@example.com", inReplyTo: "c2@x", seen: false, age: time.Hour,
			text: "Great, see you.\n\nAm 7.12.2026 schrieb Me <me@example.com>:\n> Yes, Monday works.\n>\n> On Mon, 7 Dec 2026, Bob <bob@x.test> wrote:\n>> Hello, can we meet on Monday?\n>> -- \n>> Bob"},
	})
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.storeBodies("c1@x", "c2@x", "c3@x")
	c1, c2 := e.msgByHeader(userA, "c1@x"), e.msgByHeader(userA, "c2@x")
	dry := func() []string {
		var out struct{ MessageIDs []string }
		resp, b := e.do("POST", "/api/v1/threads/"+c1.ThreadID+"/cleanup", userA, map[string]bool{"dryRun": true})
		if resp.StatusCode != 200 {
			t.Fatalf("cleanup: %d %s", resp.StatusCode, b)
		}
		_ = json.Unmarshal(b, &out)
		return out.MessageIDs
	}
	if got := dry(); len(got) != 2 || got[0] != c1.ID || got[1] != c2.ID {
		t.Fatalf("dry run: %v", got)
	}
	// Starred mail stays.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f", Type: "message.flag", MessageIDs: []string{c2.ID}, Flagged: mailapi.Bool(true)}))
	if got := dry(); len(got) != 1 || got[0] != c1.ID {
		t.Fatalf("with star: %v", got)
	}
	resp, b := e.do("POST", "/api/v1/threads/"+c1.ThreadID+"/cleanup", userA, map[string]bool{})
	if resp.StatusCode != 200 || !strings.Contains(string(b), c1.ID) {
		t.Fatalf("cleanup: %d %s", resp.StatusCode, b)
	}
	if m := e.msgByHeader(userA, "c1@x"); !m.InTrash {
		t.Error("c1 not in Trash")
	}
	if m := e.msgByHeader(userA, "c3@x"); m.InTrash {
		t.Error("the newest message went")
	}
	if got := dry(); len(got) != 0 {
		t.Errorf("after clean up: %v", got)
	}
	if resp, _ := e.do("POST", "/api/v1/threads/thr_nope/cleanup", userA, map[string]bool{"dryRun": true}); resp.StatusCode != 404 {
		t.Errorf("unknown thread: %d", resp.StatusCode)
	}
}

func TestOwnTextAndNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Hi\n\nOn Mon, Bob wrote:\n> old":                          "Hi",
		"Hi\nOn Mon, 7 Dec 2026 at 10:00, Bob <\nb@x> wrote:\n> x": "Hi",
		"Hi\n\n-----Original Message-----\nFrom: Bob":              "Hi",
		"Hi\n\nFrom: Bob\nSent: Monday":                            "Hi",
		"Just text":                                                "Just text",
	} {
		if got := strings.TrimSpace(ownText(in)); got != want {
			t.Errorf("ownText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := normalizeQuoted("> Hello\n>>  World\n> -- \n> Bob"); got != "hello world bob" {
		t.Errorf("normalize: %q", got)
	}
}
