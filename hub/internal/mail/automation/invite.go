package automation

import (
	"context"
	"errors"

	"strings"
	"time"

	ics "github.com/arran4/golang-ical"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

var partstat = map[string]ics.ParticipationStatus{
	"accepted":  ics.ParticipationStatusAccepted,
	"tentative": ics.ParticipationStatusTentative,
	"declined":  ics.ParticipationStatusDeclined,
}

var replyVerb = map[string]string{
	"accepted":  "Accepted",
	"tentative": "Tentatively accepted",
	"declined":  "Declined",
}

var replyText = map[string]string{
	"accepted":  "has accepted",
	"tentative": "has tentatively accepted",
	"declined":  "has declined",
}

// copiedProps are copied from the request into the REPLY (RFC 5546 §3.2.3).
var copiedProps = map[string]bool{
	"UID": true, "SEQUENCE": true, "RECURRENCE-ID": true, "DTSTART": true, "DTEND": true, "DURATION": true,
	"SUMMARY": true, "ORGANIZER": true, "LOCATION": true,
}

// InviteReply is the result of building an iTIP reply.
type InviteReply struct {
	ICS            []byte
	OrganizerEmail string
	OrganizerName  string
	AttendeeEmail  string
	Summary        string
}

// ReplyOptions shape an iTIP answer (BuildInviteAnswer).
type ReplyOptions struct {
	AttendeeEmail, AttendeeName string
	Response                    string // accepted | tentative | declined
	// Comment: a note to the organizer (COMMENT).
	Comment string
	// Counter: build a METHOD:COUNTER (RFC 5546 §3.2.7) proposing
	// ProposedStart..ProposedEnd instead of a REPLY.
	Counter                    bool
	ProposedStart, ProposedEnd time.Time
	Now                        time.Time
}

// BuildInviteReply builds an iTIP METHOD:REPLY for requestICS answering for
// attendeeEmail (matched against the ATTENDEE list, plus-addressing aware)
// with the given response.
func BuildInviteReply(requestICS string, attendeeEmail, attendeeName, response string, now time.Time) (*InviteReply, error) {
	return BuildInviteAnswer(requestICS, ReplyOptions{AttendeeEmail: attendeeEmail, AttendeeName: attendeeName, Response: response, Now: now})
}

// BuildInviteAnswer builds an iTIP METHOD:REPLY (RFC 5546 §3.2.3) or
// METHOD:COUNTER (§3.2.7) for the event of requestICS the invitation is
// about: the series (the VEVENT without RECURRENCE-ID) when there is one,
// else the one occurrence it carries — whose RECURRENCE-ID the answer
// repeats, so it answers only that occurrence.
func BuildInviteAnswer(requestICS string, o ReplyOptions) (*InviteReply, error) {
	ps, ok := partstat[o.Response]
	if !ok {
		return nil, httpx.BadRequest("response must be accepted, tentative or declined")
	}
	cal, err := ics.ParseCalendar(strings.NewReader(requestICS))
	if err != nil {
		return nil, httpx.BadRequest("The calendar invitation could not be read")
	}
	for _, p := range cal.CalendarProperties {
		if p.IANAToken == string(ics.PropertyMethod) {
			if m := strings.ToUpper(strings.TrimSpace(p.Value)); m != "" && m != "REQUEST" {
				return nil, httpx.BadRequest("Only invitations (METHOD:REQUEST) can be answered, this is %s", m)
			}
		}
	}
	ev := inviteEvent(cal)
	if ev == nil {
		return nil, httpx.BadRequest("The calendar invitation has no event")
	}
	uid := ev.Id()
	if uid == "" {
		return nil, httpx.BadRequest("The calendar invitation has no UID")
	}
	org := ev.GetProperty(ics.ComponentPropertyOrganizer)
	if org == nil {
		return nil, httpx.BadRequest("The calendar invitation has no organizer")
	}
	out := &InviteReply{OrganizerEmail: mailtoAddress(org.Value)}
	if cn := org.ICalParameters[string(ics.ParameterCn)]; len(cn) > 0 {
		out.OrganizerName = cn[0]
	}
	if p := ev.GetProperty(ics.ComponentPropertySummary); p != nil {
		out.Summary = ics.FromText(p.Value)
	}
	// Use the address exactly as listed among the attendees when it is ours.
	out.AttendeeEmail = o.AttendeeEmail
	want := compose.CanonicalAddress(o.AttendeeEmail)
	for _, a := range ev.Attendees() {
		if compose.CanonicalAddress(a.Email()) == want {
			out.AttendeeEmail = a.Email()
			break
		}
	}

	reply := ics.NewCalendar()
	reply.SetProductId("-//Postern//Postern Hub//EN")
	if o.Counter {
		if o.ProposedStart.IsZero() || !o.ProposedEnd.After(o.ProposedStart) {
			return nil, httpx.BadRequest("The proposed end must be after its start")
		}
		reply.SetMethod(ics.MethodCounter)
	} else {
		reply.SetMethod(ics.MethodReply)
	}
	copied := func(token string) bool {
		if o.Counter && (token == "DTSTART" || token == "DTEND" || token == "DURATION") {
			return false // the proposal replaces them
		}
		return copiedProps[token] || (o.Counter && counterProps[token])
	}
	usesTZ := false
	for _, p := range ev.Properties {
		if copied(p.IANAToken) && len(p.ICalParameters[string(ics.ParameterTzid)]) > 0 {
			usesTZ = true
		}
	}
	if usesTZ {
		for _, tz := range cal.Timezones() {
			reply.Components = append(reply.Components, tz)
		}
	}
	re := reply.AddEvent(uid)
	re.Properties = re.Properties[:0]
	hasSeq := false
	for _, p := range ev.Properties {
		if copied(p.IANAToken) {
			re.Properties = append(re.Properties, p)
			if p.IANAToken == "SEQUENCE" {
				hasSeq = true
			}
		}
	}
	if !hasSeq {
		re.SetSequence(0)
	}
	if o.Counter {
		re.SetStartAt(o.ProposedStart.UTC())
		re.SetEndAt(o.ProposedEnd.UTC())
	}
	re.SetDtStampTime(o.Now.UTC())
	params := []ics.PropertyParameter{ps}
	if o.AttendeeName != "" {
		params = append(params, ics.WithCN(o.AttendeeName))
	}
	re.AddAttendee("mailto:"+out.AttendeeEmail, params...)
	if c := strings.TrimSpace(o.Comment); c != "" {
		re.AddComment(c) // escaped when serialized
	}
	out.ICS = []byte(reply.Serialize(ics.WithNewLineWindows))
	return out, nil
}

// counterProps: a COUNTER repeats the event's description too (it is a
// proposed version of the whole event).
var counterProps = map[string]bool{"DESCRIPTION": true, "RRULE": true}

// inviteEvent is the VEVENT an invitation is about: the series master (no
// RECURRENCE-ID) when present, else the first (one occurrence).
func inviteEvent(cal *ics.Calendar) *ics.VEvent {
	events := cal.Events()
	if len(events) == 0 {
		return nil
	}
	for _, e := range events {
		if e.GetProperty(ics.ComponentPropertyRecurrenceId) == nil {
			return e
		}
	}
	return events[0]
}

func mailtoAddress(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && strings.EqualFold(v[:7], "mailto:") {
		v = v[7:]
	}
	return strings.TrimSpace(v)
}

// InviteActionResult is protocol InviteActionResult (data of invite.respond,
// invite.propose and invite.removeEvent).
type InviteActionResult struct {
	Status        string `json:"status,omitempty"`
	Sent          bool   `json:"sent"`
	Calendar      string `json:"calendar"`
	CalendarError string `json:"calendarError,omitempty"`
}

// inviteCtx is what answering one invitation needs.
type inviteCtx struct {
	content *mailapi.Content
	msg     mailapi.Message
	ident   *mailapi.Identity
	inv     *mailapi.CalendarInvite // parsed from the stored calendar part
	// organizerIsMe: the user organised it (nothing to send).
	organizerIsMe bool
}

func (s *Service) loadInvite(ctx context.Context, userID, messageID string) (*inviteCtx, error) {
	content, err := s.core.MessageContent(ctx, userID, messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.NotFound("Message")
		}
		return nil, httpx.Internal(err)
	}
	if strings.TrimSpace(content.ICS) == "" {
		return nil, httpx.BadRequest("This message has no calendar invitation")
	}
	ic := &inviteCtx{content: content, msg: content.Message}
	ident, err := compose.PickIdentity(ctx, s.d.Store, s.core, userID, compose.SmartFromInput{Original: &ic.msg, Headers: content.Headers})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if ident == nil {
		return nil, httpx.BadRequest("Add a mailbox before answering invitations")
	}
	ic.ident = ident
	inv, err := mailmime.ParseInvite(content.ICS, []string{ident.Email, content.MailboxEmail})
	if err != nil {
		return nil, httpx.BadRequest("The calendar invitation could not be read")
	}
	ic.inv = inv
	if inv.Organizer != nil {
		idents, err := s.core.Identities(ctx, userID)
		if err != nil {
			return nil, httpx.Internal(err)
		}
		ic.organizerIsMe = compose.IsOwnAddress(inv.Organizer.Email, idents, content.MailboxEmail)
	}
	return ic, nil
}

// respondInvite answers a calendar invitation (invite.respond): in the
// mailbox's provider calendar where it can (which then tells the organizer
// itself when sendResponse), else — or additionally, for a calendar that
// can't tell the organizer — with an iTIP REPLY mail from the identity that
// received the invite. Records the status either way.
func (s *Service) respondInvite(ctx context.Context, userID string, cmd mailapi.Command) (any, error) {
	response := cmd.Response
	if _, ok := partstat[response]; !ok {
		return nil, httpx.BadRequest("response must be accepted, tentative or declined")
	}
	sendResponse := cmd.SendResponse == nil || *cmd.SendResponse
	ic, err := s.loadInvite(ctx, userID, cmd.MessageID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	rep, err := BuildInviteAnswer(ic.content.ICS, ReplyOptions{AttendeeEmail: ic.ident.Email, AttendeeName: ic.ident.Name,
		Response: response, Comment: cmd.Comment, Now: now})
	if err != nil {
		return nil, err
	}
	if sendResponse && !ic.organizerIsMe && !strings.Contains(rep.OrganizerEmail, "@") {
		return nil, httpx.BadRequest("The invitation's organizer has no email address")
	}
	res := InviteActionResult{Status: response}
	providerSent := false
	res.Calendar, res.CalendarError = s.withCalendar(ctx, userID, ic.msg.MailboxID, func(cal provider.Calendar) (string, error) {
		ev, err := cal.FindCalendarEvent(ctx, ic.inv.UID, parseISO(ic.inv.RecurrenceID))
		if err != nil {
			return "", err
		}
		if ev == nil {
			if response == "declined" {
				return calNotFound, nil // nothing in the calendar to decline
			}
			if err := cal.ImportCalendarEvent(ctx, calendarImport(ic, rep.AttendeeEmail, response)); err != nil {
				if errors.Is(err, provider.ErrNotSupported) {
					return calNotFound, nil
				}
				return "", err
			}
			return calUpdated, nil // a private copy: the organizer hears from the Hub's mail
		}
		send := sendResponse && !ic.organizerIsMe
		if err := cal.RespondToCalendarEvent(ctx, ev, provider.CalendarResponse{Status: response, Comment: cmd.Comment, SendResponse: send}); err != nil {
			return "", err
		}
		providerSent = send
		return calUpdated, nil
	})
	if sendResponse && !ic.organizerIsMe && !providerSent {
		if err := s.sendInviteMail(ctx, userID, ic.ident, &ic.msg, rep, inviteMailReply, response, now); err != nil {
			return nil, err
		}
		res.Sent = true
	}
	res.Sent = res.Sent || providerSent
	if err := s.core.SetInviteStatus(ctx, userID, cmd.MessageID, response); err != nil {
		return nil, httpx.Internal(err)
	}
	return res, nil
}

// proposeInvite proposes a new time (invite.propose): Graph carries it with
// the answer (proposedNewTime); otherwise the calendar records the answer
// quietly and the Hub mails an iTIP COUNTER. The answer is "tentative"
// unless the command says "declined".
func (s *Service) proposeInvite(ctx context.Context, userID string, cmd mailapi.Command) (any, error) {
	response := cmd.Response
	if response == "" {
		response = "tentative"
	}
	if response != "tentative" && response != "declined" {
		return nil, httpx.BadRequest("response must be tentative or declined")
	}
	start, end := parseISO(cmd.Start), parseISO(cmd.End)
	if start.IsZero() || end.IsZero() {
		return nil, httpx.BadRequest("start and end must be ISO dates")
	}
	if !end.After(start) {
		return nil, httpx.BadRequest("The proposed end must be after its start")
	}
	ic, err := s.loadInvite(ctx, userID, cmd.MessageID)
	if err != nil {
		return nil, err
	}
	if ic.organizerIsMe {
		return nil, httpx.BadRequest("You organised this event; change its time in your calendar")
	}
	now := s.now()
	rep, err := BuildInviteAnswer(ic.content.ICS, ReplyOptions{AttendeeEmail: ic.ident.Email, AttendeeName: ic.ident.Name,
		Response: response, Comment: cmd.Comment, Counter: true, ProposedStart: start, ProposedEnd: end, Now: now})
	if err != nil {
		return nil, err
	}
	if !strings.Contains(rep.OrganizerEmail, "@") {
		return nil, httpx.BadRequest("The invitation's organizer has no email address")
	}
	res := InviteActionResult{Status: response}
	providerSent := false
	res.Calendar, res.CalendarError = s.withCalendar(ctx, userID, ic.msg.MailboxID, func(cal provider.Calendar) (string, error) {
		ev, err := cal.FindCalendarEvent(ctx, ic.inv.UID, parseISO(ic.inv.RecurrenceID))
		if err != nil {
			return "", err
		}
		if ev == nil {
			if response == "declined" {
				return calNotFound, nil
			}
			if err := cal.ImportCalendarEvent(ctx, calendarImport(ic, rep.AttendeeEmail, response)); err != nil {
				if errors.Is(err, provider.ErrNotSupported) {
					return calNotFound, nil
				}
				return "", err
			}
			return calUpdated, nil
		}
		r := provider.CalendarResponse{Status: response, Comment: cmd.Comment}
		if cal.CalendarProposesTimes() {
			r.SendResponse, r.ProposedStart, r.ProposedEnd = true, start, end
		}
		if err := cal.RespondToCalendarEvent(ctx, ev, r); err != nil {
			return "", err
		}
		providerSent = r.SendResponse
		return calUpdated, nil
	})
	if !providerSent {
		if err := s.sendInviteMail(ctx, userID, ic.ident, &ic.msg, rep, inviteMailCounter, response, now); err != nil {
			return nil, err
		}
	}
	res.Sent = true
	if err := s.core.SetInviteStatus(ctx, userID, cmd.MessageID, response); err != nil {
		return nil, httpx.Internal(err)
	}
	return res, nil
}

// removeInviteEvent removes a cancelled event (METHOD:CANCEL) from the
// mailbox's provider calendar (invite.removeEvent). Nothing is sent.
func (s *Service) removeInviteEvent(ctx context.Context, userID string, cmd mailapi.Command) (any, error) {
	content, err := s.core.MessageContent(ctx, userID, cmd.MessageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.NotFound("Message")
		}
		return nil, httpx.Internal(err)
	}
	if strings.TrimSpace(content.ICS) == "" {
		return nil, httpx.BadRequest("This message has no calendar invitation")
	}
	inv, err := mailmime.ParseInvite(content.ICS, nil)
	if err != nil {
		return nil, httpx.BadRequest("The calendar invitation could not be read")
	}
	if inv.Method != "CANCEL" {
		return nil, httpx.BadRequest("Only a cancelled event (METHOD:CANCEL) can be removed this way")
	}
	res := InviteActionResult{}
	res.Calendar, res.CalendarError = s.withCalendar(ctx, userID, content.Message.MailboxID, func(cal provider.Calendar) (string, error) {
		ev, err := cal.FindCalendarEvent(ctx, inv.UID, parseISO(inv.RecurrenceID))
		if err != nil {
			return "", err
		}
		if ev == nil {
			return calNotFound, nil
		}
		if err := cal.DeleteCalendarEvent(ctx, ev); err != nil {
			return "", err
		}
		return calUpdated, nil
	})
	return res, nil
}

// calendarImport is the invitation as provider.CalendarImport, with the
// user's answer.
func calendarImport(ic *inviteCtx, myEmail, response string) provider.CalendarImport {
	inv := ic.inv
	in := provider.CalendarImport{ICalUID: inv.UID, Sequence: inv.Sequence, Summary: inv.Summary, Description: inv.Description,
		Location: inv.Location, Start: parseISO(inv.Start), End: parseISO(inv.End), AllDay: inv.AllDay, TimeZone: inv.TimeZone,
		RRule: inv.RRule, RecurrenceID: parseISO(inv.RecurrenceID), MyEmail: myEmail, MyStatus: response}
	if inv.Organizer != nil {
		in.Organizer = provider.CalendarPerson{Email: inv.Organizer.Email, Name: inv.Organizer.Name}
	}
	for _, a := range inv.Attendees {
		in.Attendees = append(in.Attendees, provider.CalendarPerson{Email: a.Email, Name: a.Name, Status: a.Status})
	}
	return in
}

// parseISO reads a protocol ISODate (zero when empty or malformed).
func parseISO(v string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(v))
	if err != nil {
		return time.Time{}
	}
	return t
}

type inviteMailKind int

const (
	inviteMailReply inviteMailKind = iota
	inviteMailCounter
)

func (s *Service) sendInviteMail(ctx context.Context, userID string, ident *mailapi.Identity, orig *mailapi.Message, rep *InviteReply, kind inviteMailKind, response string, now time.Time) error {
	summary := rep.Summary
	if summary == "" {
		summary = orig.Subject
	}
	name := ident.Name
	if name == "" {
		name = rep.AttendeeEmail
	}
	subject := replyVerb[response] + ": " + summary
	text := name + " " + replyText[response] + " the invitation: " + summary + "\n"
	method := "REPLY"
	if kind == inviteMailCounter {
		subject = "New time proposed: " + summary
		text = name + " proposes a new time for: " + summary + "\n"
		method = "COUNTER"
	}
	if c := commentOf(rep.ICS); c != "" {
		text += "\n" + c + "\n"
	}
	m := &mimebuild.Message{
		From:      mailapi.Address{Name: ident.Name, Email: ident.Email},
		To:        []mailapi.Address{{Name: rep.OrganizerName, Email: rep.OrganizerEmail}},
		Subject:   subject,
		Date:      now,
		MessageID: s.newMessageID(domainOf(ident.Email)),
		UserAgent: s.userAgent,
		Text:      text,
		Calendar:  &mimebuild.Calendar{Method: method, Data: rep.ICS},
	}
	if id := strings.Trim(orig.MessageIDHeader, "<> "); id != "" {
		m.InReplyTo = id
		m.References = append(append([]string{}, orig.References...), id)
	}
	raw, err := mimebuild.Build(m)
	if err != nil {
		return httpx.Internal(err)
	}
	out := provider.OutgoingMessage{
		From:       mailapi.Address{Name: ident.Name, Email: ident.Email},
		Recipients: []string{rep.OrganizerEmail},
		Raw:        raw,
	}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err = s.core.WithAdapter(sctx, userID, ident.MailboxID, func(a provider.Adapter, _ provider.Caps) error {
		_, err := a.Send(sctx, out)
		return err
	})
	if err != nil {
		if provider.IsAuthError(err) {
			return httpx.E(422, httpx.CodeAuthFailed, "The mail provider rejected the mailbox credentials")
		}
		return httpx.E(502, httpx.CodeProviderError, "Your reply wasn't sent: the mail server didn't take it. Try again in a moment.").WithDetail(err)
	}
	return nil
}

// commentOf reads the COMMENT of a built answer back (for the mail's text).
func commentOf(icsData []byte) string {
	cal, err := ics.ParseCalendar(strings.NewReader(string(icsData)))
	if err != nil {
		return ""
	}
	for _, e := range cal.Events() {
		if p := e.GetProperty(ics.ComponentPropertyComment); p != nil {
			return ics.FromText(p.Value)
		}
	}
	return ""
}

func domainOf(email string) string {
	if i := strings.LastIndexByte(email, '@'); i >= 0 && i < len(email)-1 {
		return strings.ToLower(email[i+1:])
	}
	return "localhost"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n] + "…"
}
