package mailmime

import (
	"errors"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // invites carry IANA zone names; the Hub may run without system zoneinfo

	ics "github.com/arran4/golang-ical"

	"postern/hub/internal/mail/mailapi"
)

const timeLayout = "2006-01-02T15:04:05.000Z"

// ParseInvite parses an iCalendar object (text/calendar part) into the
// protocol CalendarInvite. myEmails identifies the user's attendee entry.
func ParseInvite(icsText string, myEmails []string) (inv *mailapi.CalendarInvite, err error) {
	defer func() {
		if r := recover(); r != nil {
			inv, err = nil, errors.New("mailmime: malformed calendar")
		}
	}()
	icsText = strings.TrimSpace(strings.TrimPrefix(icsText, "\ufeff"))
	if icsText == "" {
		return nil, errors.New("mailmime: empty calendar")
	}
	// Normalize bare LF line endings (many generators emit them).
	icsText = strings.ReplaceAll(icsText, "\r\n", "\n")
	icsText = strings.ReplaceAll(icsText, "\n", "\r\n") + "\r\n"

	cal, err := ics.ParseCalendarWithOptions(strings.NewReader(icsText),
		ics.FallbackParser(ics.LooseParser))
	if err != nil {
		return nil, err
	}
	method := "PUBLISH"
	floating := time.UTC
	for _, p := range cal.CalendarProperties {
		switch strings.ToUpper(p.IANAToken) {
		case "METHOD":
			switch m := strings.ToUpper(strings.TrimSpace(p.Value)); m {
			case "REQUEST", "CANCEL", "REPLY", "PUBLISH", "COUNTER":
				method = m
			}
		case "X-WR-TIMEZONE":
			if loc := resolveTZ(p.Value); loc != nil {
				floating = loc
			}
		}
	}
	events := cal.Events()
	if len(events) == 0 {
		return nil, errors.New("mailmime: calendar has no event")
	}
	ev := events[0]
	// Prefer the master event (no RECURRENCE-ID) when several are present.
	for _, e := range events {
		if e.GetProperty(ics.ComponentPropertyRecurrenceId) == nil {
			ev = e
			break
		}
	}

	inv = &mailapi.CalendarInvite{Method: method, Attendees: []mailapi.InviteAttendee{}, Counter: method == "COUNTER"}
	if p := ev.GetProperty(ics.ComponentPropertyUniqueId); p != nil {
		inv.UID = strings.TrimSpace(p.Value)
	}
	if p := ev.GetProperty(ics.ComponentPropertySummary); p != nil {
		inv.Summary = strings.TrimSpace(p.Value)
	}
	if p := ev.GetProperty(ics.ComponentPropertyLocation); p != nil {
		inv.Location = strings.TrimSpace(p.Value)
	}

	if p := ev.GetProperty(ics.ComponentPropertyDescription); p != nil {
		inv.Description = strings.TrimSpace(ics.FromText(p.Value))
	}
	if p := ev.GetProperty(ics.ComponentPropertySequence); p != nil {
		inv.Sequence, _ = strconv.Atoi(strings.TrimSpace(p.Value))
	}
	if p := ev.GetProperty(ics.ComponentPropertyRrule); p != nil && strings.TrimSpace(p.Value) != "" {
		inv.Recurring, inv.RRule = true, strings.TrimSpace(p.Value)
	}
	if rid, _, ok := propTime(ev.GetProperty(ics.ComponentPropertyRecurrenceId), floating); ok {
		inv.RecurrenceID = rid.UTC().Format(timeLayout)
	}

	dtstart := ev.GetProperty(ics.ComponentPropertyDtStart)
	start, allDay, ok := propTime(dtstart, floating)
	if !ok {
		return nil, errors.New("mailmime: event has no valid DTSTART")
	}
	inv.TimeZone = ianaZone(dtstart, floating)
	inv.Start = start.UTC().Format(timeLayout)
	inv.AllDay = allDay
	if end, _, ok := propTime(ev.GetProperty(ics.ComponentPropertyDtEnd), floating); ok {
		inv.End = end.UTC().Format(timeLayout)
	} else if p := ev.GetProperty(ics.ComponentPropertyDuration); p != nil {
		if d, ok := parseDuration(p.Value); ok {
			inv.End = start.Add(d).UTC().Format(timeLayout)
		}
	}

	if p := ev.GetProperty(ics.ComponentPropertyOrganizer); p != nil {
		if email := mailtoAddr(p.Value); email != "" {
			inv.Organizer = &mailapi.Address{Email: email, Name: param(p.ICalParameters, "CN")}
		}
	}
	mine := map[string]bool{}
	for _, e := range myEmails {
		mine[strings.ToLower(strings.TrimSpace(e))] = true
	}
	for _, a := range ev.Attendees() {
		email := mailtoAddr(a.Value)
		if email == "" {
			continue
		}
		st := partStat(param(a.ICalParameters, "PARTSTAT"))
		inv.Attendees = append(inv.Attendees, mailapi.InviteAttendee{
			Email: email, Name: param(a.ICalParameters, "CN"), Status: st,
		})
		if inv.MyStatus == "" && mine[strings.ToLower(email)] {
			inv.MyStatus = st
		}
	}
	return inv, nil
}

func param(params map[string][]string, key string) string {
	for k, v := range params {
		if strings.EqualFold(k, key) && len(v) > 0 {
			return strings.Trim(strings.TrimSpace(v[0]), `"`)
		}
	}
	return ""
}

func mailtoAddr(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && strings.EqualFold(v[:7], "mailto:") {
		v = v[7:]
	}
	v = strings.Trim(strings.TrimSpace(v), "<>")
	if !strings.Contains(v, "@") {
		return ""
	}
	return v
}

func partStat(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "ACCEPTED":
		return "accepted"
	case "TENTATIVE":
		return "tentative"
	case "DECLINED":
		return "declined"
	default:
		return "needs-action"
	}
}

// propTime parses a DTSTART/DTEND property. allDay is true for DATE values.
func propTime(p *ics.IANAProperty, floating *time.Location) (t time.Time, allDay bool, ok bool) {
	if p == nil {
		return time.Time{}, false, false
	}
	v := strings.TrimSpace(p.Value)
	isDate := strings.EqualFold(param(p.ICalParameters, "VALUE"), "DATE") || (len(v) == 8 && !strings.Contains(v, "T"))
	if isDate {
		if len(v) < 8 {
			return time.Time{}, false, false
		}
		d, err := time.ParseInLocation("20060102", v[:8], time.UTC)
		if err != nil {
			return time.Time{}, false, false
		}
		return d, true, true
	}
	loc := floating
	utc := strings.HasSuffix(strings.ToUpper(v), "Z")
	if tz := param(p.ICalParameters, "TZID"); tz != "" && !utc {
		if l := resolveTZ(tz); l != nil {
			loc = l
		}
	}
	v = strings.TrimSuffix(strings.TrimSuffix(v, "Z"), "z")
	for _, layout := range []string{"20060102T150405", "20060102T1504"} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			if utc {
				t, _ = time.ParseInLocation(layout, v, time.UTC)
			}
			return t, false, true
		}
	}
	return time.Time{}, false, false
}

// ianaZone names the IANA zone of a DTSTART: its TZID, else the calendar's
// X-WR-TIMEZONE; "" for UTC, floating or unknown zones.
func ianaZone(p *ics.IANAProperty, floating *time.Location) string {
	if p == nil {
		return ""
	}
	loc := floating
	if tz := param(p.ICalParameters, "TZID"); tz != "" {
		loc = resolveTZ(tz)
	}
	if loc == nil || loc == time.UTC {
		return ""
	}
	name := loc.String()
	if name == "" || name == "UTC" || name == "Local" {
		return ""
	}
	if _, err := time.LoadLocation(name); err != nil {
		return "" // a fixed offset ("(UTC+01:00) ...")
	}
	return name
}

// windowsZones maps common Windows (Outlook/Exchange) zone names to IANA.
var windowsZones = map[string]string{
	"utc":                            "UTC",
	"gmt standard time":              "Europe/London",
	"greenwich standard time":        "Atlantic/Reykjavik",
	"w. europe standard time":        "Europe/Berlin",
	"central europe standard time":   "Europe/Budapest",
	"central european standard time": "Europe/Warsaw",
	"romance standard time":          "Europe/Paris",
	"e. europe standard time":        "Europe/Chisinau",
	"fle standard time":              "Europe/Kiev",
	"gtb standard time":              "Europe/Bucharest",
	"russian standard time":          "Europe/Moscow",
	"turkey standard time":           "Europe/Istanbul",
	"israel standard time":           "Asia/Jerusalem",
	"south africa standard time":     "Africa/Johannesburg",
	"arabian standard time":          "Asia/Dubai",
	"india standard time":            "Asia/Kolkata",
	"china standard time":            "Asia/Shanghai",
	"singapore standard time":        "Asia/Singapore",
	"tokyo standard time":            "Asia/Tokyo",
	"korea standard time":            "Asia/Seoul",
	"aus eastern standard time":      "Australia/Sydney",
	"e. australia standard time":     "Australia/Brisbane",
	"w. australia standard time":     "Australia/Perth",
	"new zealand standard time":      "Pacific/Auckland",
	"eastern standard time":          "America/New_York",
	"central standard time":          "America/Chicago",
	"mountain standard time":         "America/Denver",
	"us mountain standard time":      "America/Phoenix",
	"pacific standard time":          "America/Los_Angeles",
	"alaskan standard time":          "America/Anchorage",
	"hawaiian standard time":         "Pacific/Honolulu",
	"atlantic standard time":         "America/Halifax",
	"canada central standard time":   "America/Regina",
	"e. south america standard time": "America/Sao_Paulo",
	"sa pacific standard time":       "America/Bogota",
	"argentina standard time":        "America/Buenos_Aires",
	"mexico standard time":           "America/Mexico_City",
	"central standard time (mexico)": "America/Mexico_City",
}

var gmtOffset = regexp.MustCompile(`(?i)^(?:\(?(?:utc|gmt))\s*([+-])(\d{1,2}):?(\d{2})?`)

func resolveTZ(tz string) *time.Location {
	tz = strings.Trim(strings.TrimSpace(tz), `"`)
	if tz == "" {
		return nil
	}
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	if iana, ok := windowsZones[strings.ToLower(tz)]; ok {
		if l, err := time.LoadLocation(iana); err == nil {
			return l
		}
	}
	// "/mozilla.org/20050126_1/Europe/Berlin", "/softwarestudio.org/Olson_20011030_5/America/New_York"
	segs := strings.Split(strings.Trim(tz, "/"), "/")
	for i := 0; i < len(segs)-1; i++ {
		cand := strings.Join(segs[i:], "/")
		if l, err := time.LoadLocation(cand); err == nil {
			return l
		}
	}
	// "(UTC+01:00) Amsterdam, Berlin, ..." style names.
	if m := gmtOffset.FindStringSubmatch(tz); m != nil {
		h, _ := strconv.Atoi(m[2])
		mins, _ := strconv.Atoi(m[3])
		off := h*3600 + mins*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(tz, off)
	}
	return nil
}

var durRe = regexp.MustCompile(`^([+-])?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

func parseDuration(s string) (time.Duration, bool) {
	m := durRe.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(s)))
	if m == nil {
		return 0, false
	}
	n := func(i int) time.Duration {
		v, _ := strconv.Atoi(m[i])
		return time.Duration(v)
	}
	d := n(2)*7*24*time.Hour + n(3)*24*time.Hour + n(4)*time.Hour + n(5)*time.Minute + n(6)*time.Second
	if m[1] == "-" {
		d = -d
	}
	return d, true
}

// ParseListUnsubscribe extracts the RFC 2369 / RFC 8058 unsubscribe targets.
func ParseListUnsubscribe(h textproto.MIMEHeader) *mailapi.ListUnsubscribe {
	v := strings.Join(h.Values("List-Unsubscribe"), ",")
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var entries []string
	if strings.Contains(v, "<") {
		for {
			i := strings.IndexByte(v, '<')
			if i < 0 {
				break
			}
			j := strings.IndexByte(v[i:], '>')
			if j < 0 {
				entries = append(entries, v[i+1:])
				break
			}
			entries = append(entries, v[i+1:i+j])
			v = v[i+j+1:]
		}
	} else {
		entries = strings.Split(v, ",")
	}
	out := &mailapi.ListUnsubscribe{}
	var httpURL string
	for _, e := range entries {
		e = strings.Join(strings.Fields(e), "")
		le := strings.ToLower(e)
		switch {
		case strings.HasPrefix(le, "https://"):
			if out.URL == "" {
				out.URL = e
			}
		case strings.HasPrefix(le, "http://"):
			if httpURL == "" {
				httpURL = e
			}
		case strings.HasPrefix(le, "mailto:"):
			if out.Mailto == "" {
				out.Mailto = e
			}
		}
	}
	if out.URL == "" {
		out.URL = httpURL
	}
	if out.URL == "" && out.Mailto == "" {
		return nil
	}
	if out.URL != "" {
		for _, p := range h.Values("List-Unsubscribe-Post") {
			if strings.Contains(strings.ToLower(strings.ReplaceAll(p, " ", "")), "list-unsubscribe=one-click") {
				out.OneClick = true
			}
		}
	}
	return out
}

// ListID returns the lowercase list identifier of the List-Id header.
func ListID(h textproto.MIMEHeader) string {
	v := strings.TrimSpace(h.Get("List-Id"))
	if v == "" {
		return ""
	}
	if i := strings.LastIndexByte(v, '<'); i >= 0 {
		if j := strings.IndexByte(v[i:], '>'); j > 0 {
			return strings.ToLower(strings.TrimSpace(v[i+1 : i+j]))
		}
		return strings.ToLower(strings.TrimSpace(v[i+1:]))
	}
	return strings.ToLower(v)
}
