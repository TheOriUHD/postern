package mail

import (
	"context"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
)

// offlineControl is a ControlPlane whose Hub is away (DIRECT-MODE.md §11):
// writes are queued (mailapi.ErrQueued), it reports how long the Hub has
// been unreachable and serves the mirrored rules.
type offlineControl struct {
	*fakeControl
	mu     sync.Mutex
	down   time.Duration
	rules  []mailapi.Rule
	queued [][]mailapi.MarkUpdate
}

func (o *offlineControl) HubUnreachableFor() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.down
}

func (o *offlineControl) MirroredRules(context.Context) ([]mailapi.Rule, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.rules, nil
}

func (o *offlineControl) PutMarks(_ context.Context, u []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.queued = append(o.queued, u)
	return nil, mailapi.ErrQueued
}

func (o *offlineControl) PutSender(context.Context, mailapi.SenderUpdate) (mailapi.Sender, error) {
	return mailapi.Sender{}, mailapi.ErrQueued
}

func (o *offlineControl) setDown(d time.Duration) {
	o.mu.Lock()
	o.down = d
	o.mu.Unlock()
}

func TestClientModeWhileHubAway(t *testing.T) {
	acct := imapAccount("me@example.com")
	at := time.Now().UTC().Add(-2 * time.Hour)
	acct.Deliver("INBOX", msg("t1@x", "Topic", addr("Ann", "ann@x.com"), at))
	hub := newTestEnv(t, acct)
	hm := hub.addMailbox(userA, acct)

	ctl := &offlineControl{fakeControl: &fakeControl{}, rules: []mailapi.Rule{{ID: "rul_1", Name: "Offrule", Enabled: true,
		Query: "subject:offrule", MailboxIDs: []string{}, Actions: mailapi.RuleActions{Archive: true}}}}
	creds := &fakeCreds{email: map[string]string{}}
	e := newTestEnvWith(t, mailapi.Options{Mode: mailapi.ModeClient, Control: ctl, Credentials: creds}, acct)
	c := &clientEnv{testEnv: e, ctl: ctl.fakeControl, creds: creds}
	c.mirrorMailbox(hm.api())
	c.sync(hm.ID)

	// Queued marks/senders are applied locally (the engine replays them).
	thread := c.threads(userA, "inbox")[0].ID
	until := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	c.mustOK(c.exec(userA, mailapi.Command{ID: "s1", Type: "thread.snooze", ThreadIDs: []string{thread}, Until: &until}))
	if len(c.threads(userA, "inbox")) != 0 || len(ctl.queued) != 1 {
		t.Fatalf("queued snooze not applied locally (queued %d)", len(ctl.queued))
	}
	c.mustOK(c.exec(userA, mailapi.Command{ID: "v1", Type: "sender.vip", Email: "ann@x.com", VIP: bp(true)}))
	if vip, _ := c.s.loadSenders(c.ctx, c.d.Store.R, userA, []string{"ann@x.com"}); vip["ann@x.com"] == nil || !vip["ann@x.com"].VIP {
		t.Fatal("queued sender update not applied locally")
	}

	// Hub reachable: new mail is the Hub's business (no notification, no rules).
	acct.Deliver("INBOX", msg("n1@x", "offrule one", addr("Bill", "bill@vendor.test"), time.Now().UTC()))
	c.sync(hm.ID)
	if len(c.notes.take()) != 0 || !c.msgByHeader(userA, "n1@x").InInbox {
		t.Fatal("the device acted while the Hub was reachable")
	}
	// Hub away < 2 min: the device notifies, rules wait.
	ctl.setDown(time.Minute)
	acct.Deliver("INBOX", msg("n2@x", "offrule two", addr("Bill", "bill@vendor.test"), time.Now().UTC()))
	c.sync(hm.ID)
	notes := c.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifyMail || notes[0].MessageIDHeader != "n2@x" {
		t.Fatalf("local notification: %+v", notes)
	}
	c.runOps(hm.ID)
	if !c.msgByHeader(userA, "n2@x").InInbox {
		t.Fatal("rules ran before 2 minutes")
	}
	// Hub away > 2 min: the device runs the mirrored rules.
	ctl.setDown(3 * time.Minute)
	acct.Deliver("INBOX", msg("n3@x", "offrule three", addr("Bill", "bill@vendor.test"), time.Now().UTC()))
	c.sync(hm.ID)
	c.runOps(hm.ID)
	if c.msgByHeader(userA, "n3@x").InInbox {
		t.Fatal("the device did not run the rule")
	}
	notes = c.notes.take()
	if len(notes) != 0 {
		t.Fatalf("an archived message must not notify: %+v", notes)
	}

	// Reminders: a due snooze wakes locally, notifies and the clear is queued.
	ctl.mu.Lock()
	ctl.queued = nil
	ctl.mu.Unlock()
	c.clock.advance(2 * time.Hour)
	c.s.fireClientTimers(c.ctx, userA)
	notes = c.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifySnooze || notes[0].ThreadID != thread {
		t.Fatalf("snooze reminder: %+v", notes)
	}
	if len(ctl.queued) != 1 || ctl.queued[0][0].SnoozedUntil == nil || *ctl.queued[0][0].SnoozedUntil != "" {
		t.Fatalf("queued clear: %+v", ctl.queued)
	}
	if in := c.threads(userA, "inbox"); len(in) == 0 {
		t.Fatal("woken thread not back in the inbox")
	}
}
