package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

func TestConversationColor(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	acc.Deliver("INBOX", msg("a@x", "One", addr("Carol", "carol@x.org"), e.clock.now().Add(-time.Hour)))
	e.sync(mb.ID)
	th := e.threads(userA, "inbox")[0]
	if th.Color != nil {
		t.Fatalf("colored from the start: %+v", th)
	}
	set := func(id string, c *int) []mailapi.CommandResult {
		return e.exec(userA, mailapi.Command{ID: id, Type: "thread.color", ThreadIDs: []string{th.ID}, Color: mailapi.IntOpt(c)})
	}
	red, blue, bad := 0, 4, 7
	e.mustOK(set("c1", &blue))
	if th = e.threads(userA, "inbox")[0]; th.Color == nil || *th.Color != 4 || th.Flagged || th.FlagColor != nil {
		t.Fatalf("after blue: %+v", th)
	}
	// Flagging and unflagging leave the color alone; red is 0 and still a color.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f1", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(true)}))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f2", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(false)}))
	e.mustOK(set("c2", &red))
	if th = e.threads(userA, "inbox")[0]; th.Color == nil || *th.Color != 0 {
		t.Fatalf("after red: %+v", th)
	}
	var page ThreadPage
	if code := e.getJSON("/api/v1/threads?view=inbox&unit=message", userA, &page); code != 200 || len(page.Threads) != 1 || page.Threads[0].Color == nil {
		t.Fatalf("message list: %d %+v", code, page.Threads)
	}
	if r := set("c3", &bad); r[0].OK {
		t.Error("color 7 accepted")
	}
	if r := e.exec(userA, mailapi.Command{ID: "c4", Type: "thread.color", ThreadIDs: []string{th.ID}}); r[0].OK {
		t.Error("a command without a color accepted")
	}
	e.mustOK(set("c5", nil))
	if th = e.threads(userA, "inbox")[0]; th.Color != nil {
		t.Fatalf("after clearing: %+v", th)
	}
	var n int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_marks`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d marks left", n)
	}
}
