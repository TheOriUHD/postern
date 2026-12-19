package mail

import (
	"testing"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestNotifyRepliesAndReportPhishing(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	e.mustOK(e.exec(userA, mailapi.Command{ID: "n1", Type: "thread.notifyReplies", ThreadIDs: []string{f.thread}, NotifyReplies: bp(true)}))
	if th := e.threads(userA, "inbox")[0]; !th.NotifyReplies {
		t.Fatalf("notifyReplies not set: %s", jsonOf(th))
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "n2", Type: "thread.notifyReplies", ThreadIDs: []string{f.thread}, NotifyReplies: bp(false)}))
	if th := e.threads(userA, "inbox")[0]; th.NotifyReplies {
		t.Fatal("notifyReplies not cleared")
	}
	if r := e.exec(userA, mailapi.Command{ID: "n3", Type: "thread.notifyReplies", ThreadIDs: []string{f.thread}}); r[0].OK {
		t.Fatal("missing notifyReplies accepted")
	}

	res := e.exec(userA, mailapi.Command{ID: "p1", Type: "thread.reportPhishing", ThreadIDs: []string{f.thread}})
	e.mustOK(res)
	if len(e.threads(userA, "spam")) != 1 || len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("reported thread not in spam")
	}
	e.runOps(f.mbx.ID)
	if op := lastOp(t, f.acct); op.Kind != provider.OpSpam || !op.Value {
		t.Fatalf("report op = %+v", op)
	}
	if d := jsonOf(res[0].Data); d != `{"forwarded":0,"reported":0}` {
		t.Fatalf("data = %s", d)
	}
}
