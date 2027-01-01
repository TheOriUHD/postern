package imap

import (
	"context"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
)

// A message marked \Deleted but not expunged was deleted by the person: it is
// not listed, goes when the mark is set and comes back when it is taken off.
func TestDeletedFlagHidesAndRestores(t *testing.T) {
	for name, caps := range map[string]goimap.CapSet{
		"CONDSTORE": nil,
		"plain":     capsWithout(goimap.CapCondStore),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, envOpts{caps: caps})
			e.add("INBOX", "deleted in Outlook", e.clock.Now(), goimap.FlagDeleted)
			later := e.add("INBOX", "deleted later", e.clock.Now())
			e.add("INBOX", "kept", e.clock.Now())
			a := e.adapter()
			sink := &recSink{}
			sync := func(st []byte) ([]byte, []call) {
				e.clock.Advance(recentEveryInbox * 2)
				st = syncAll(t, a, st, sink, provider.SyncOptions{})
				return st, sink.take()
			}
			state, calls := sync(nil)
			if n := len(upserts(calls)); n != 2 {
				t.Fatalf("listed %d messages, want 2", n)
			}

			e.mbox("INBOX").SetFlags(later, goimap.StoreFlagsAdd, goimap.FlagDeleted)
			state, calls = sync(state)
			if d := deletes(calls); len(d) != 1 || uidOf(t, d[0]) != later {
				t.Fatalf("after marking one deleted: removed %v", d)
			}

			e.mbox("INBOX").SetFlags(later, goimap.StoreFlagsDel, goimap.FlagDeleted)
			state, calls = sync(state)
			if u := upserts(calls); len(u) != 1 || uidOf(t, u[0].Ref) != later {
				t.Fatalf("after taking the mark off: added %v", u)
			}
			_ = state
		})
	}
}

// What was synced before the mark was looked at is taken out once.
func TestDeletedFlagHealsOlderState(t *testing.T) {
	e := newEnv(t, envOpts{})
	uid := e.add("INBOX", "one", e.clock.Now())
	a := e.adapter()
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{})
	sink.take()
	st, err := parseState(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, fs := range st.Folders {
		fs.HiddenChecked = false
		fs.HighestModSeq = 1 << 40 // the change is older than the cursor
	}
	e.mbox("INBOX").SetFlags(uid, goimap.StoreFlagsAdd, goimap.FlagDeleted)
	if _, err := a.Sync(context.Background(), st.marshal(), sink, provider.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if d := deletes(sink.take()); len(d) != 1 {
		t.Fatalf("removed %v", d)
	}
}
