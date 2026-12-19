package i18n

import (
	"strconv"
	"time"
)

var (
	deWeekdays = [...]string{"So.", "Mo.", "Di.", "Mi.", "Do.", "Fr.", "Sa."}
	deMonths   = [...]string{"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez."}
)

// DateTime writes a date and time the way a quoted message names it, in the
// locale's language and in loc (nil = the time's own zone):
//
//	en      Mon, 2 Jan 2006 at 15:04
//	en-US   Mon, Jan 2, 2006 at 3:04 PM
//	de      Mo., 2. Jan. 2006 um 15:04
func (l Locale) DateTime(t time.Time, loc *time.Location) string {
	if loc != nil {
		t = t.In(loc)
	}
	clock := t.Format("15:04")
	if l.Hour12 {
		clock = t.Format("3:04 PM")
	}
	switch {
	case l.Lang == DE:
		return deWeekdays[t.Weekday()] + ", " + strconv.Itoa(t.Day()) + ". " + deMonths[t.Month()-1] + " " + strconv.Itoa(t.Year()) + " um " + clock
	case l.Region == "US":
		return t.Format("Mon, Jan 2, 2006") + " at " + clock
	}
	return t.Format("Mon, 2 Jan 2006") + " at " + clock
}

// LoadZone returns the IANA zone name, or nil when it is empty or unknown.
func LoadZone(name string) *time.Location {
	if name == "" || name == "Local" {
		return nil
	}
	z, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return z
}
