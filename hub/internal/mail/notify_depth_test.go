package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

func TestNotifyDecisionDepth(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.Local)
	inbox := &msgRow{InInbox: true}
	newsletter := &msgRow{InInbox: true, Category: "newsletters"}
	inFolder := &msgRow{}
	thread := &threadRow{}
	all := userPrefs{NotifyMode: "all"}
	none := userPrefs{NotifyMode: "none"}
	people := userPrefs{NotifyMode: "people"}
	quiet := userPrefs{NotifyMode: "none", QuietHours: quietHours{Enabled: true, Start: "11:00", End: "13:00"}}
	muted := &threadRow{ThreadSummary: mailapi.ThreadSummary{Muted: true}}
	watched := notifyExtra{watched: true}
	folder := notifyExtra{folderNotify: true}
	cases := []struct {
		name string
		m    *msgRow
		t    *threadRow
		mbx  string
		p    userPrefs
		c    contactFlags
		x    notifyExtra
		want bool
	}{
		{"watched beats mode none", inbox, thread, "", none, contactFlags{}, watched, true},
		{"watched beats mailbox none", inbox, thread, "none", all, contactFlags{}, watched, true},
		{"watched outside the inbox", inFolder, thread, "", all, contactFlags{}, watched, true},
		{"watched but muted", inbox, muted, "", all, contactFlags{}, watched, false},
		{"watched in quiet hours", inbox, thread, "", quiet, contactFlags{}, watched, false},
		{"watched but seen", &msgRow{InInbox: true, Seen: true}, thread, "", all, contactFlags{}, watched, false},
		{"people: a person", inbox, thread, "", people, contactFlags{}, notifyExtra{}, true},
		{"people: a newsletter", newsletter, thread, "", people, contactFlags{}, notifyExtra{}, false},
		{"people: a VIP newsletter", newsletter, thread, "", people, contactFlags{vip: true}, notifyExtra{}, true},
		{"mailbox people", newsletter, thread, "people", all, contactFlags{}, notifyExtra{}, false},
		{"folder with notifications", inFolder, thread, "", all, contactFlags{}, folder, true},
		{"folder without", inFolder, thread, "", all, contactFlags{}, notifyExtra{}, false},
		{"folder, mode none", inFolder, thread, "", none, contactFlags{}, folder, false},
	}
	for _, c := range cases {
		if got := notifyDecisionFull(c.m, c.t, c.mbx, c.p, c.c, mailapi.RuleOutcome{}, now, c.x); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
