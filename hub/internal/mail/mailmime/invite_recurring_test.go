package mailmime

import "testing"

const outlookSeries = "BEGIN:VCALENDAR\r\n" +
	"METHOD:REQUEST\r\n" +
	"VERSION:2.0\r\n" +
	"BEGIN:VTIMEZONE\r\nTZID:W. Europe Standard Time\r\nBEGIN:STANDARD\r\nDTSTART:16010101T030000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n" +
	"BEGIN:VEVENT\r\n" +
	"UID:040000008200E00074C5B7101A82E008\r\n" +
	"SEQUENCE:3\r\n" +
	"DTSTART;TZID=W. Europe Standard Time:20261102T090000\r\n" +
	"DTEND;TZID=W. Europe Standard Time:20261102T093000\r\n" +
	"RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=10\r\n" +
	"SUMMARY:Weekly sync\r\n" +
	"DESCRIPTION:Line one\\nLine two\\, with comma\r\n" +
	"ORGANIZER;CN=Olga:mailto:olga@corp.test\r\n" +
	"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:me@corp.test\r\n" +
	"END:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

const instanceCounter = "BEGIN:VCALENDAR\r\n" +
	"METHOD:COUNTER\r\n" +
	"VERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\n" +
	"UID:weekly@corp.test\r\n" +
	"RECURRENCE-ID:20261109T090000Z\r\n" +
	"DTSTART:20261109T140000Z\r\n" +
	"DTEND:20261109T150000Z\r\n" +
	"SUMMARY:Weekly sync\r\n" +
	"ORGANIZER:mailto:me@corp.test\r\n" +
	"ATTENDEE;PARTSTAT=TENTATIVE:mailto:dan@corp.test\r\n" +
	"COMMENT:Afternoon works better\r\n" +
	"END:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestParseInviteSeries(t *testing.T) {
	inv, err := ParseInvite(outlookSeries, []string{"me@corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !inv.Recurring || inv.RRule != "FREQ=WEEKLY;BYDAY=MO;COUNT=10" || inv.RecurrenceID != "" {
		t.Errorf("recurrence: %+v", inv)
	}
	if inv.TimeZone != "Europe/Berlin" || inv.Start != "2026-11-02T08:00:00.000Z" {
		t.Errorf("zone/start: %q %q", inv.TimeZone, inv.Start)
	}
	if inv.Description != "Line one\nLine two, with comma" {
		t.Errorf("description: %q", inv.Description)
	}
	if inv.Sequence != 3 || inv.Counter || inv.Method != "REQUEST" {
		t.Errorf("sequence/method: %+v", inv)
	}
}

func TestParseInviteInstanceCounter(t *testing.T) {
	inv, err := ParseInvite(instanceCounter, nil)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Method != "COUNTER" || !inv.Counter {
		t.Errorf("counter: %+v", inv)
	}
	if inv.RecurrenceID != "2026-11-09T09:00:00.000Z" || inv.Recurring {
		t.Errorf("instance: %+v", inv)
	}
	if inv.Start != "2026-11-09T14:00:00.000Z" || inv.TimeZone != "" {
		t.Errorf("proposed start / zone: %q %q", inv.Start, inv.TimeZone)
	}
}
