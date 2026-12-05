package mailmime

import (
	"net/textproto"
	"testing"
)

const googleInvite = `BEGIN:VCALENDAR
PRODID:-//Google Inc//Google Calendar 70.9054//EN
VERSION:2.0
CALSCALE:GREGORIAN
METHOD:REQUEST
BEGIN:VEVENT
DTSTART:20261110T150000Z
DTEND:20261110T160000Z
DTSTAMP:20261101T120000Z
ORGANIZER;CN=Alice Example:mailto:alice@example.com
UID:7kukuqrfedlm2f9t0vr42q2hkn@google.com
ATTENDEE;CUTYPE=INDIVIDUAL;ROLE=REQ-PARTICIPANT;PARTSTAT=ACCEPTED;CN=Alice
 Example;X-NUM-GUESTS=0:mailto:alice@example.com
ATTENDEE;CUTYPE=INDIVIDUAL;ROLE=REQ-PARTICIPANT;PARTSTAT=NEEDS-ACTION;RSVP=
 TRUE;CN=bob@example.org;X-NUM-GUESTS=0:mailto:Bob@Example.org
ATTENDEE;PARTSTAT=TENTATIVE;CN="Carol, C.":mailto:carol@example.net
DESCRIPTION:Quarterly planning\, bring notes
LOCATION:Room 4\, HQ
SEQUENCE:0
STATUS:CONFIRMED
SUMMARY:Planning\; Q4
TRANSP:OPAQUE
END:VEVENT
END:VCALENDAR
`

func TestParseInviteGoogle(t *testing.T) {
	inv, err := ParseInvite(googleInvite, []string{"bob@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Method != "REQUEST" || inv.UID != "7kukuqrfedlm2f9t0vr42q2hkn@google.com" {
		t.Fatalf("method/uid: %+v", inv)
	}
	if inv.Summary != "Planning; Q4" || inv.Location != "Room 4, HQ" {
		t.Fatalf("summary/location: %q %q", inv.Summary, inv.Location)
	}
	if inv.Start != "2026-11-10T15:00:00.000Z" || inv.End != "2026-11-10T16:00:00.000Z" || inv.AllDay {
		t.Fatalf("times: %+v", inv)
	}
	if inv.Organizer == nil || inv.Organizer.Email != "alice@example.com" || inv.Organizer.Name != "Alice Example" {
		t.Fatalf("organizer: %+v", inv.Organizer)
	}
	if len(inv.Attendees) != 3 {
		t.Fatalf("attendees: %+v", inv.Attendees)
	}
	if inv.Attendees[0].Status != "accepted" || inv.Attendees[1].Status != "needs-action" || inv.Attendees[2].Status != "tentative" {
		t.Fatalf("statuses: %+v", inv.Attendees)
	}
	if inv.Attendees[2].Name != "Carol, C." {
		t.Fatalf("quoted CN: %q", inv.Attendees[2].Name)
	}
	if inv.MyStatus != "needs-action" {
		t.Fatalf("myStatus = %q", inv.MyStatus)
	}
}

func TestParseInviteOutlookWindowsTZ(t *testing.T) {
	ics := "BEGIN:VCALENDAR\nMETHOD:REQUEST\nPRODID:Microsoft Exchange Server 2010\nVERSION:2.0\n" +
		"BEGIN:VTIMEZONE\nTZID:W. Europe Standard Time\nBEGIN:STANDARD\nDTSTART:16010101T030000\nTZOFFSETFROM:+0200\nTZOFFSETTO:+0100\nEND:STANDARD\nEND:VTIMEZONE\n" +
		"BEGIN:VEVENT\nORGANIZER;CN=Dana:MAILTO:dana@corp.example\n" +
		"ATTENDEE;ROLE=REQ-PARTICIPANT;PARTSTAT=NEEDS-ACTION;RSVP=TRUE;CN=Me:MAILTO:me@home.example\n" +
		"SUMMARY;LANGUAGE=en-US:Review\nDTSTART;TZID=W. Europe Standard Time:20260115T090000\n" +
		"DTEND;TZID=W. Europe Standard Time:20260115T093000\nUID:040000008200E00074C5B7101A82E008\nEND:VEVENT\nEND:VCALENDAR\n"
	inv, err := ParseInvite(ics, []string{"ME@home.example"})
	if err != nil {
		t.Fatal(err)
	}
	// 09:00 CET (winter, UTC+1) = 08:00Z
	if inv.Start != "2026-01-15T08:00:00.000Z" || inv.End != "2026-01-15T08:30:00.000Z" {
		t.Fatalf("times: %s %s", inv.Start, inv.End)
	}
	if inv.Organizer == nil || inv.Organizer.Email != "dana@corp.example" {
		t.Fatalf("organizer: %+v", inv.Organizer)
	}
	if inv.MyStatus != "needs-action" || inv.Summary != "Review" {
		t.Fatalf("%+v", inv)
	}
}

func TestParseInviteBerlinSummerTime(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:x1\r\nSUMMARY:Lunch\r\n" +
		"DTSTART;TZID=Europe/Berlin:20260710T120000\r\nDURATION:PT1H30M\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	inv, err := ParseInvite(ics, nil)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Method != "PUBLISH" {
		t.Fatalf("default method = %q", inv.Method)
	}
	if inv.Start != "2026-07-10T10:00:00.000Z" || inv.End != "2026-07-10T11:30:00.000Z" {
		t.Fatalf("times: %s %s", inv.Start, inv.End)
	}
	if inv.Attendees == nil || len(inv.Attendees) != 0 || inv.MyStatus != "" || inv.Organizer != nil {
		t.Fatalf("attendees: %+v", inv)
	}
}

func TestParseInviteAllDayAndCancel(t *testing.T) {
	ics := "BEGIN:VCALENDAR\nMETHOD:CANCEL\nBEGIN:VEVENT\nUID:day-1\nSUMMARY:Offsite\n" +
		"DTSTART;VALUE=DATE:20261224\nDTEND;VALUE=DATE:20261226\nSTATUS:CANCELLED\n" +
		"ATTENDEE;PARTSTAT=DECLINED:mailto:me@x.example\nEND:VEVENT\nEND:VCALENDAR\n"
	inv, err := ParseInvite(ics, []string{"me@x.example"})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Method != "CANCEL" || !inv.AllDay || inv.Start != "2026-12-24T00:00:00.000Z" || inv.End != "2026-12-26T00:00:00.000Z" {
		t.Fatalf("%+v", inv)
	}
	if inv.MyStatus != "declined" {
		t.Fatalf("myStatus = %q", inv.MyStatus)
	}
}

func TestParseInviteMisc(t *testing.T) {
	// Unknown method → PUBLISH; mozilla-style TZID; REPLY handled.
	ics := "BEGIN:VCALENDAR\nMETHOD:COUNTER\nBEGIN:VEVENT\nUID:m\nDTSTART;TZID=/mozilla.org/20050126_1/America/New_York:20260301T100000\nEND:VEVENT\nEND:VCALENDAR\n"
	inv, err := ParseInvite(ics, nil)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Method != "PUBLISH" || inv.Start != "2026-03-01T15:00:00.000Z" || inv.End != "" {
		t.Fatalf("%+v", inv)
	}
	ics = "BEGIN:VCALENDAR\nMETHOD:REPLY\nBEGIN:VEVENT\nUID:r\nDTSTART:20260301T100000Z\nATTENDEE;PARTSTAT=ACCEPTED:mailto:guest@x\nEND:VEVENT\nEND:VCALENDAR\n"
	if inv, err = ParseInvite(ics, nil); err != nil || inv.Method != "REPLY" || inv.Attendees[0].Status != "accepted" {
		t.Fatalf("%+v %v", inv, err)
	}
	for _, bad := range []string{"", "garbage", "BEGIN:VCALENDAR\nEND:VCALENDAR\n", "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:x\nEND:VEVENT\nEND:VCALENDAR\n"} {
		if _, err := ParseInvite(bad, nil); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestParseListUnsubscribe(t *testing.T) {
	h := textproto.MIMEHeader{}
	if ParseListUnsubscribe(h) != nil {
		t.Fatal("expected nil")
	}
	h.Set("List-Unsubscribe", "<mailto:unsub@list.example?subject=unsubscribe>, <http://plain.example/u>, <https://list.example/u?id=1>")
	h.Set("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	lu := ParseListUnsubscribe(h)
	if lu == nil || lu.URL != "https://list.example/u?id=1" || lu.Mailto != "mailto:unsub@list.example?subject=unsubscribe" || !lu.OneClick {
		t.Fatalf("%+v", lu)
	}
	h = textproto.MIMEHeader{}
	h.Set("List-Unsubscribe", "<mailto:a@b.example>")
	h.Set("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	if lu := ParseListUnsubscribe(h); lu == nil || lu.OneClick || lu.URL != "" || lu.Mailto == "" {
		t.Fatalf("%+v", lu)
	}
	h = textproto.MIMEHeader{}
	h.Set("List-Unsubscribe", "<http://only.example/x>")
	if lu := ParseListUnsubscribe(h); lu == nil || lu.URL != "http://only.example/x" || lu.OneClick {
		t.Fatalf("%+v", lu)
	}
	h.Set("List-Unsubscribe", "<ftp://nope>")
	if ParseListUnsubscribe(h) != nil {
		t.Fatal("expected nil for unusable entries")
	}
}

func TestListID(t *testing.T) {
	h := textproto.MIMEHeader{}
	if ListID(h) != "" {
		t.Fatal("empty")
	}
	h.Set("List-Id", `"Weekly News" <News.Example.COM>`)
	if got := ListID(h); got != "news.example.com" {
		t.Fatalf("ListID = %q", got)
	}
	h.Set("List-Id", " plain.list.example ")
	if got := ListID(h); got != "plain.list.example" {
		t.Fatalf("ListID = %q", got)
	}
}
