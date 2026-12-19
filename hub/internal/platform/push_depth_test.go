package platform

import (
	"testing"

	"postern/hub/internal/core"
)

func TestPushSound(t *testing.T) {
	for _, c := range []struct {
		dev  bool
		mbx  string
		want string
	}{{true, "", "default"}, {true, "default", "default"}, {true, "chime", "chime.wav"}, {true, "none", "none"}, {false, "bell", "none"}} {
		if got := pushSound(c.dev, c.mbx); got != c.want {
			t.Errorf("%v %q: %q", c.dev, c.mbx, got)
		}
	}
}

func TestSummaryPayload(t *testing.T) {
	n := core.Notification{Kind: core.NotifyMail, Count: 12, Title: "New mail", Subject: "12 more new messages"}
	mn := toMailNotification(n)
	mn.Title = n.Subject
	pl := mobilePayload(n, mn, true)
	if pl.Count != 12 || pl.Title != "12 more new messages" || pl.Subtitle != "" || pl.SenderEmail != "" {
		t.Fatalf("%+v", pl)
	}
}
