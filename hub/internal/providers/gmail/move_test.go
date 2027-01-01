package gmail

import (
	"context"
	"testing"

	"postern/hub/internal/provider"
)

// "Move to folder" (the Hub names no source): out of the Inbox, Trash and
// Spam; other labels stay.
func TestMoveLeavesInboxTrashAndSpamKeepsLabels(t *testing.T) {
	for _, from := range []string{"INBOX", "TRASH", "SPAM"} {
		t.Run(from, func(t *testing.T) {
			f := newFakeGmail(t)
			a := f.adapter(f.server())
			m := f.seed(1)
			f.msgs[m[0].ID].Labels = []string{from, "Label_2"}
			op := provider.Operation{Kind: provider.OpMove, TargetFolderRemoteID: "Label_4", Refs: refs(m...)}
			if _, err := a.Apply(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			l := f.msgs[m[0].ID].Labels
			if hasLabel(l, from) || !hasLabel(l, "Label_2") || !hasLabel(l, "Label_4") {
				t.Errorf("labels after the move: %v", l)
			}
		})
	}
}
