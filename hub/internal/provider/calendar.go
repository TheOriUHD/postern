package provider

import (
	"context"
	"time"
)

// Calendar is the mailbox's own provider calendar (batch 2J): Google
// Calendar for Gmail, the Outlook calendar (Graph) for Microsoft. Adapters
// that have one implement it; callers type-assert on the Adapter they get
// from Core.WithAdapter. Every method returns ErrNeedsPermission when the
// OAuth grant lacks the calendar scope (the "calendar" grant), so callers
// can offer "Connect calendar".
type Calendar interface {
	// FindCalendarEvent returns the event with this iCalendar UID in the
	// primary calendar. A non-zero recurrenceID asks for that occurrence of a
	// repeating event (its original start). (nil, nil) when there is none.
	FindCalendarEvent(ctx context.Context, uid string, recurrenceID time.Time) (*CalendarEvent, error)
	// RespondToCalendarEvent records the user's answer on an event found by
	// FindCalendarEvent. With r.SendResponse the provider tells the
	// organizer itself (Graph sends the reply mail, Google its update): the
	// caller must not send its own iTIP reply then. r.ProposedStart/End are
	// only honoured when CalendarProposesTimes is true.
	RespondToCalendarEvent(ctx context.Context, ev *CalendarEvent, r CalendarResponse) error
	// CalendarProposesTimes: RespondToCalendarEvent can carry a proposed new
	// time to the organizer (Graph proposedNewTime). Google cannot; the
	// caller sends an iTIP COUNTER mail instead.
	CalendarProposesTimes() bool
	// ImportCalendarEvent adds an invitation that is not in the calendar
	// yet, with the user's answer, without notifying anyone (Google
	// events.import). ErrNotSupported where the provider can't (Graph).
	ImportCalendarEvent(ctx context.Context, ev CalendarImport) error
	// DeleteCalendarEvent removes the event (or the one occurrence) from the
	// calendar without notifying anyone (a cancelled invitation).
	DeleteCalendarEvent(ctx context.Context, ev *CalendarEvent) error
	// CalendarEvents lists the events overlapping [from, to) in the primary
	// calendar, occurrences of repeating events expanded, at most max.
	CalendarEvents(ctx context.Context, from, to time.Time, max int) ([]CalendarEvent, error)
}

// CalendarEvent is one event (or occurrence) of a provider calendar.
type CalendarEvent struct {
	ID      string // provider event id (an occurrence has its own)
	ICalUID string
	Summary string
	Start   time.Time
	End     time.Time
	AllDay  bool
	// ShowAs: "busy" | "tentative" | "oof" | "free" (Graph showAs, Google
	// transparency / eventType / the user's own answer).
	ShowAs string
	// MyStatus: the user's answer as the calendar has it ("" when the user
	// is the organizer or not an attendee).
	MyStatus  string // needs-action | accepted | tentative | declined
	Cancelled bool
	// Data is the adapter's own (Google: the attendee list, needed to patch
	// one answer).
	Data any
}

// CalendarResponse is the answer RespondToCalendarEvent records.
type CalendarResponse struct {
	Status       string // accepted | tentative | declined
	Comment      string
	SendResponse bool
	// ProposedStart/End: a proposed new time (zero = none).
	ProposedStart, ProposedEnd time.Time
}

// CalendarImport is an invitation to add to the calendar
// (ImportCalendarEvent).
type CalendarImport struct {
	ICalUID     string
	Sequence    int
	Summary     string
	Description string
	Location    string
	Start, End  time.Time
	AllDay      bool
	TimeZone    string // IANA zone of the organizer's start/end ("" = UTC)
	RRule       string // RRULE value without "RRULE:" ("" = single event)
	// RecurrenceID: the invite is for this one occurrence (zero = series).
	RecurrenceID time.Time
	Organizer    CalendarPerson
	Attendees    []CalendarPerson
	// MyEmail and MyStatus: the user's own attendee entry and answer.
	MyEmail  string
	MyStatus string
}

// CalendarPerson is an organizer or attendee of CalendarImport.
type CalendarPerson struct {
	Email, Name string
	Status      string // needs-action | accepted | tentative | declined
}
