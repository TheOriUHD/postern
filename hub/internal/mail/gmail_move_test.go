package mail

import (
	"slices"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// Gmail keeps showing a conversation in its Inbox while any message of it has
// the INBOX label, so moving one has to take that label off all of them.
func TestGmailMoveTakesTheConversationOutOfTheInbox(t *testing.T) {
	alice, me := addr("Alice", "alice@acme.com"), addr("Me", "me@gmail.com")
	base := time.Now().Add(-5 * time.Hour)
	labels := func(l ...string) func(*provider.Message) {
		return func(m *provider.Message) { m.FolderRemoteIDs = l }
	}
	first := func(l ...string) provider.Message { return msg("a@x", "Plan", alice, base, labels(l...)) }
	reply := func(from *provider.Address, l ...string) provider.Message {
		return msg("b@x", "Re: Plan", from, base.Add(time.Hour), replyTo("a@x"), labels(l...))
	}
	for name, mail := range map[string][]provider.Message{
		"one message":                         {first("INBOX")},
		"every message":                       {first("INBOX"), reply(alice, "INBOX")},
		"one already has the label":           {first("INBOX", "Label_1"), reply(alice, "INBOX")},
		"all already have the label":          {first("INBOX", "Label_1"), reply(alice, "INBOX", "Label_1")},
		"own reply that also went to oneself": {first("INBOX"), reply(me, "SENT", "INBOX")},
	} {
		t.Run(name, func(t *testing.T) {
			acct := gmailAccount("me@gmail.com")
			acct.AddFolder("Label_1", "Projects", provider.RoleCustom)
			a := newActionEnv(t, acct)
			for _, m := range mail {
				acct.Deliver(m.FolderRemoteIDs[0], m)
			}
			a.sync(a.mbx.ID)
			moved := a.do(mailapi.Command{Type: "thread.move", ThreadIDs: []string{a.thread("a@x")}, FolderID: FolderID(a.mbx.ID, "Label_1"), View: "inbox"})
			a.sync(a.mbx.ID)
			for _, m := range mail {
				if got := labelsOf(t, acct, m.MessageID); slices.Contains(got, "INBOX") {
					t.Errorf("%s is still in Gmail's Inbox: %v", m.MessageID, got)
				}
			}
			if got := labelsOf(t, acct, "a@x"); !slices.Contains(got, "Label_1") {
				t.Errorf("a@x did not get the label: %v", got)
			}
			if n := len(a.threads(userA, "inbox")); n != 0 {
				t.Errorf("%d conversations in Postern's Inbox, want 0", n)
			}

			a.restore(moved)
			a.sync(a.mbx.ID)
			for _, m := range mail {
				got, want := slices.Sorted(slices.Values(labelsOf(t, acct, m.MessageID))), slices.Sorted(slices.Values(m.FolderRemoteIDs))
				if !slices.Equal(got, want) {
					t.Errorf("%s after undo: %v, want %v", m.MessageID, got, want)
				}
			}
		})
	}
}
